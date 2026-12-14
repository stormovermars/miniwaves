package mw

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stormovermars/miniwaves/internal/content"
)

// Fanfare: a short clip when a wave closes, a longer finale when a tenant has nothing left.
// The collection lives outside the board (default ~/fanfare-finale-songs): one folder per pair
// with fanfare.<ext>, finale.<ext> and LICENSE.txt. Playback is a detached child process and
// never fails a board command.

const (
	defaultFanfareDir = "~/fanfare-finale-songs"
	manifestName      = "manifest.json"
)

// FanfareConfig is the "fanfare" object of .miniwaves.json. Missing or zero fields take the defaults.
type FanfareConfig struct {
	Enabled          *bool               `json:"enabled,omitempty"` // nil = the board does not decide (reads as off; the user layer may switch it)
	Dir              string              `json:"dir"`
	MilestoneSeconds int                 `json:"milestone_seconds"`
	FinaleSeconds    int                 `json:"finale_seconds"`
	Volume           float64             `json:"volume"`
	TaskBeep         *bool               `json:"task_beep,omitempty"` // beep on every done; nil = true
	Sets             map[string][]string `json:"sets,omitempty"`      // named sets of pair folders (fanfare_sets.go)
	Use              string              `json:"use,omitempty"`       // active set; "" or "all" = every playable pair
}

// fanfareBoardOffHint is shown by mw fanfare when an explicit board "enabled": false beats the user's own
// fanfare.enabled=true. Boards written before 0.3.4 stored enabled:false for "never set" (a plain bool), which
// reads the same as a deliberate off, so mw cannot clear it on its own (TSK-058): it says so instead.
const fanfareBoardOffHint = "board says off; mw fanfare set enabled=true to follow your setting"

// fanfareBoardSilencesUser is true when the user layer says on and the board's explicit off wins.
func fanfareBoardSilencesUser(w *Workspace) bool {
	if !boardFanfareOff(w) {
		return false
	}
	u, _, _, err := readUserConfig()
	return err == nil && u.Fanfare.Enabled != nil && *u.Fanfare.Enabled
}

func fanfareCfg(w *Workspace) FanfareConfig {
	c := FanfareConfig{}
	if w != nil && w.Fanfare != nil {
		c = *w.Fanfare
	}
	if c.Dir == "" || strings.HasPrefix(c.Dir, "-") { // a dash-leading dir would reach the player as an option
		c.Dir = defaultFanfareDir
	}
	// the same ranges as `mw fanfare set`; hand-edited values are clamped
	if c.MilestoneSeconds <= 0 {
		c.MilestoneSeconds = 15
	}
	if c.FinaleSeconds <= 0 {
		c.FinaleSeconds = 60
	}
	c.MilestoneSeconds = min(c.MilestoneSeconds, 3600)
	c.FinaleSeconds = min(c.FinaleSeconds, 3600)
	if !(c.Volume > 0) {
		c.Volume = 1
	}
	c.Volume = math.Min(c.Volume, 4)
	return c
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

// ---- collection ----

type (
	fanfareTrack = content.FanfareTrack
	fanfarePair  = content.FanfarePair
)

// builtinPairs is the generated catalogue (internal/content/fanfare_sources.go).
var builtinPairs = content.FanfarePairs

// byoSlots are pair folders the user fills from copies they own; mw downloads only the im pair, on request (mw fanfare fetch im).
var byoSlots = []struct{ Name, Label, Fanfare, Finale string }{
	{"star-wars", "Star Wars", "Main Title", "Throne Room and End Title"},
	{"rocky", "Rocky", "Fanfare for Rocky (Gonna Fly Now intro)", "Gonna Fly Now"},
	{"indiana-jones", "Indiana Jones", "Raiders March (opening)", "Raiders March (full)"},
	{"top-gun", "Top Gun", "Top Gun Anthem (intro)", "Top Gun Anthem (full)"},
	{"chariots-of-fire", "Chariots of Fire", "Titles (intro)", "Titles (full)"},
	{"the-good-the-bad-and-the-ugly", "The Good, the Bad and the Ugly", "Main Title (intro)", "The Ecstasy of Gold"},
	{"im", "Instant messenger", "done.<ext> (a short alert)", "finale.<ext>"},
}

func byoReadme(label, fanfare, finale string) string {
	return "Bring your own: " + label + "\n\nmw never downloads this pair (the music is copyrighted). Drop tracks from your own purchased copy here:\n\n" +
		"  fanfare.<ext>  e.g. \"" + fanfare + "\" (played for the first milestone_seconds when a wave closes)\n" +
		"  finale.<ext>   e.g. \"" + finale + "\" (played for the first finale_seconds when a tenant is finished)\n\n" +
		"Any of mp3, m4a, aac, wav, flac, aiff, ogg, opus works (macOS afplay plays mp3, m4a, aac, wav, flac, aiff; others need ffplay). Until both files exist this pair is skipped.\n"
}

var audioExts = map[string]bool{"mp3": true, "m4a": true, "aac": true, "wav": true, "flac": true, "aif": true, "aiff": true, "caf": true, "ogg": true, "oga": true, "opus": true, "webm": true}

type pairInfo struct {
	Name    string `json:"name" toon:"name"`
	State   string `json:"state" toon:"state"`
	Label   string `json:"label,omitempty" toon:"label,omitempty"`
	Fanfare string `json:"fanfare,omitempty" toon:"fanfare,omitempty"`
	Finale  string `json:"finale,omitempty" toon:"finale,omitempty"`
	License string `json:"license,omitempty" toon:"license,omitempty"`
	Events  string `json:"events,omitempty" toon:"events,omitempty"` // the events the folder covers (fanfare_events.go)
	dir     string // the pair folder
}

type manifestTrack struct {
	Kind        string `json:"kind"`
	File        string `json:"file"`
	URL         string `json:"url,omitempty"`
	Source      string `json:"source,omitempty"`
	License     string `json:"license,omitempty"`
	Attribution string `json:"attribution,omitempty"`
	Title       string `json:"title,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

type manifestPair struct {
	Name   string          `json:"name"`
	Label  string          `json:"label,omitempty"`
	Source string          `json:"source"` // commons | user
	Tracks []manifestTrack `json:"tracks,omitempty"`
}

type fanfareManifest struct {
	Pairs []manifestPair `json:"pairs"`
}

func readManifest(dir string) fanfareManifest {
	var m fanfareManifest
	if b, err := os.ReadFile(filepath.Join(dir, manifestName)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (m fanfareManifest) pair(name string) *manifestPair {
	for i := range m.Pairs {
		if m.Pairs[i].Name == name {
			return &m.Pairs[i]
		}
	}
	return nil
}

func findTrack(folder, kind string) string {
	es, err := os.ReadDir(folder)
	if err != nil {
		return ""
	}
	for _, e := range es {
		n := e.Name()
		if e.IsDir() || strings.HasPrefix(n, ".") {
			continue
		}
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(n)), ".")
		if strings.EqualFold(strings.TrimSuffix(n, filepath.Ext(n)), kind) && audioExts[ext] {
			return filepath.Join(folder, n)
		}
	}
	return ""
}

func licenseOf(folder string) string {
	b, err := os.ReadFile(filepath.Join(folder, "LICENSE.txt"))
	if err != nil {
		return ""
	}
	var ls []string
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "license") {
			if v = strings.TrimSpace(v); v != "" && !contains(ls, v) {
				ls = append(ls, v)
			}
		}
	}
	return strings.Join(ls, ", ")
}

// scanPairs lists the pair folders of dir: "ready" when both tracks exist and the player here can
// play both, "unplayable here" when both exist but not, "incomplete" with one track, else "empty (bring your own)".
func scanPairs(dir string) []pairInfo {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	m := readManifest(dir)
	var out []pairInfo
	for _, e := range es {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		f := filepath.Join(dir, e.Name())
		p := pairInfo{Name: e.Name(), Fanfare: fanfareSlot(f), Finale: findTrack(f, "finale"), License: licenseOf(f), dir: f}
		p.Events = pairCoverage(p)
		if mp := m.pair(e.Name()); mp != nil {
			p.Label = mp.Label
		}
		switch {
		case p.Fanfare != "" && p.Finale != "":
			p.State = "ready"
			if !canPlay(p.Fanfare) || !canPlay(p.Finale) {
				p.State = "unplayable here"
			}
		case p.Fanfare != "" || p.Finale != "":
			p.State = "incomplete"
		default:
			p.State = "empty (bring your own)"
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// lookPath finds players; tests replace it.
var lookPath = exec.LookPath

// canPlay reports whether a player available here can play file's format.
func canPlay(file string) bool {
	_, _, err := playerCommand(runtime.GOOS, file, 1, 1, lookPath)
	return err == nil
}

// pickPair chooses a random ready pair (pairs this machine cannot play are skipped); pick(n) returns an index in [0,n).
func pickPair(dir string, pick func(int) int) (*pairInfo, error) {
	var ready []pairInfo
	for _, p := range scanPairs(dir) {
		if p.State == "ready" && !eventOnlyPairs[p.Name] { // "all" never includes event-only pairs such as im
			ready = append(ready, p)
		}
	}
	if len(ready) == 0 {
		return nil, fmt.Errorf("no playable fanfare pairs in %s (mw fanfare fetch downloads the public-domain collection; mw fanfare list shows what is unplayable here)", dir)
	}
	p := ready[pick(len(ready))]
	return &p, nil
}

// ---- playback ----

var afplayExts = map[string]bool{"mp3": true, "m4a": true, "aac": true, "wav": true, "flac": true, "aif": true, "aiff": true, "caf": true}

func pct(v float64, max int) int {
	n := int(math.Round(v * 100))
	if n > max {
		n = max
	}
	return n
}

// playerCommand builds the player command for goos. MW_FANFARE_PLAYER (a stub script, used by
// tests) is called as: STUB FILE SECONDS VOLUME.
func playerCommand(goos, file string, secs int, vol float64, look func(string) (string, error)) (string, []string, error) {
	if stub := os.Getenv("MW_FANFARE_PLAYER"); stub != "" {
		return stub, []string{file, strconv.Itoa(secs), strconv.FormatFloat(vol, 'g', -1, 64)}, nil
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(file)), ".")
	has := func(n string) bool { _, err := look(n); return err == nil }
	s := strconv.Itoa(secs)
	ffplay := func() (string, []string) {
		a := []string{"-nodisp", "-autoexit", "-loglevel", "quiet", "-t", s}
		if vol != 1 {
			a = append(a, "-volume", strconv.Itoa(pct(vol, 100)))
		}
		return "ffplay", append(a, file)
	}
	mpv := func() (string, []string) {
		a := []string{"--no-video", "--really-quiet", "--length=" + s}
		if vol != 1 {
			a = append(a, "--volume="+strconv.Itoa(pct(vol, 130)))
		}
		return "mpv", append(a, file)
	}
	switch goos {
	case "darwin":
		if afplayExts[ext] && has("afplay") {
			a := []string{"-t", s}
			if vol != 1 {
				a = append(a, "-v", strconv.FormatFloat(vol, 'g', -1, 64))
			}
			return "afplay", append(a, file), nil
		}
		if has("ffplay") {
			n, a := ffplay()
			return n, a, nil
		}
		if has("mpv") {
			n, a := mpv()
			return n, a, nil
		}
		return "", nil, fmt.Errorf("afplay cannot play .%s and neither ffplay nor mpv is installed (brew install ffmpeg)", ext)
	case "linux":
		if has("ffplay") {
			n, a := ffplay()
			return n, a, nil
		}
		if has("mpv") {
			n, a := mpv()
			return n, a, nil
		}
		if has("paplay") && (ext == "wav" || ext == "ogg" || ext == "oga" || ext == "flac") { // no trim: plays the whole file
			a := []string{}
			if vol != 1 {
				a = append(a, "--volume="+strconv.Itoa(int(math.Round(math.Min(vol, 4)*65536))))
			}
			return "paplay", append(a, file), nil
		}
		return "", nil, fmt.Errorf("no player for .%s found (install ffmpeg or mpv)", ext)
	case "windows":
		if ext != "wav" {
			return "", nil, fmt.Errorf("on Windows only .wav plays (got .%s)", ext)
		}
		return "powershell", []string{"-NoProfile", "-c", "(New-Object Media.SoundPlayer '" + strings.ReplaceAll(file, "'", "''") + "').PlaySync()"}, nil
	}
	return "", nil, fmt.Errorf("fanfare playback is not supported on %s", goos)
}

// playFile starts the player detached, records its pid for `mw fanfare stop` and returns at once.
func playFile(dir, file string, secs int, vol float64) error {
	_, err := startPlayer(dir, file, secs, vol, "milestone")
	return err
}

// playFinale starts the finale player; sound only, no dialog.
func playFinale(dir, file string, secs int, vol float64) error {
	_, err := startPlayer(dir, file, secs, vol, "finale")
	return err
}

// doneAt is the time of the item's last "done" event ("" when it has none).
func doneAt(it *Item) string {
	for i := len(it.Events) - 1; i >= 0; i-- {
		if it.Events[i].Action == "done" {
			return it.Events[i].At
		}
	}
	return ""
}

// beepCommand builds the short per-task beep for goos. MW_FANFARE_BEEP (test stub) is called as STUB;
// MW_FANFARE_PLAYER alone disables the beep. Windows and unknown systems have none.
func beepCommand(goos string, look func(string) (string, error), exists func(string) bool) (string, []string, bool) {
	if stub := os.Getenv("MW_FANFARE_BEEP"); stub != "" {
		return stub, nil, true
	}
	if os.Getenv("MW_FANFARE_PLAYER") != "" {
		return "", nil, false
	}
	switch goos {
	case "darwin":
		const f = "/System/Library/Sounds/Glass.aiff"
		if exists(f) {
			return "afplay", []string{f}, true
		}
	case "linux":
		const f = "/usr/share/sounds/freedesktop/stereo/complete.oga"
		if _, err := look("paplay"); err == nil && exists(f) {
			return "paplay", []string{f}, true
		}
	}
	return "", nil, false
}

// taskBeepOn: task_beep unset reads as on.
func taskBeepOn(c FanfareConfig) bool { return c.TaskBeep == nil || *c.TaskBeep }

// soundAllowed: mw never plays anything for a board file under os.TempDir() (scratch boards of tests
// and experiments), unless a player or beep stub is set through MW_FANFARE_PLAYER / MW_FANFARE_BEEP.
func soundAllowed(boardPath string) bool {
	if os.Getenv("MW_FANFARE_PLAYER") != "" || os.Getenv("MW_FANFARE_BEEP") != "" {
		return true
	}
	abs, err := filepath.Abs(boardPath)
	if err != nil {
		return true
	}
	if r, e := filepath.EvalSymlinks(filepath.Dir(abs)); e == nil {
		abs = filepath.Join(r, filepath.Base(abs))
	}
	tmp := os.TempDir()
	if r, e := filepath.EvalSymlinks(tmp); e == nil {
		tmp = r
	}
	rel, err := filepath.Rel(tmp, abs)
	return err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// beepInterval: the task beep sounds at most once per this long across all boards.
const beepInterval = time.Second

// beepStampPath is the timestamp file shared by all boards (var so tests can point it elsewhere).
var beepStampPath = func() string {
	d, err := os.UserCacheDir()
	if err != nil || d == "" {
		return ""
	}
	return filepath.Join(d, "miniwaves", "last-beep")
}

// beepDue: true when no beep sounded within beepInterval; it then records now. A stamp that cannot be
// read or written just means "beep".
func beepDue(now time.Time) bool {
	p := beepStampPath()
	if p == "" {
		return true
	}
	if b, err := os.ReadFile(p); err == nil {
		if ns, e := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); e == nil {
			if d := now.Sub(time.Unix(0, ns)); d >= 0 && d < beepInterval {
				return false
			}
		}
	}
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		_ = os.WriteFile(p, []byte(strconv.FormatInt(now.UnixNano(), 10)), 0o600)
	}
	return true
}

// beepTask plays the short task beep; coalesce skips it when one sounded within beepInterval.
func beepTask(coalesce bool) bool {
	name, args, ok := beepCommand(runtime.GOOS, lookPath, fileExists)
	if !ok || coalesce && !beepDue(time.Now()) {
		return ok
	}
	startDetached(name, args, nil)
	return true
}

// startPlayer starts a milestone or finale clip. One clip at a time: a clip still playing is stopped first
// (the newest wins). Task beeps are not recorded, so they never stop a clip.
func startPlayer(dir, file string, secs int, vol float64, kind string) (int, error) {
	name, args, err := playerCommand(runtime.GOOS, file, secs, vol, lookPath)
	if err != nil {
		return 0, err
	}
	stopPlayers(dir)
	pid, err := startDetached(name, args, nil)
	if err != nil {
		return 0, err
	}
	recordPlayer(dir, pid, kind)
	return pid, nil
}

func startDetached(name string, args, env []string) (int, error) {
	cmd := exec.Command(name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	detach(cmd, true)
	if err := cmd.Start(); err != nil {
		if runtime.GOOS != "windows" {
			return 0, err
		}
		cmd = exec.Command(name, args...) // a job object may refuse the breakaway: retry with the plain flags
		if len(env) > 0 {
			cmd.Env = append(os.Environ(), env...)
		}
		detach(cmd, false)
		if err := cmd.Start(); err != nil {
			return 0, err
		}
	}
	pid := cmd.Process.Pid
	cmd.Process.Release()
	return pid, nil
}

// ---- players started by mw (mw fanfare stop) ----

type playerRec struct {
	PID   int    `json:"pid"`
	Stamp string `json:"stamp"`          // identifies the process so a reused pid is never killed
	Kind  string `json:"kind,omitempty"` // "milestone" or "finale" ("control" in old files)
}

func playersPath(dir string) string { return filepath.Join(dir, ".players.json") }

func readPlayers(dir string) []playerRec {
	var rs []playerRec
	if b, err := os.ReadFile(playersPath(dir)); err == nil {
		_ = json.Unmarshal(b, &rs)
	}
	return rs
}

func writePlayers(dir string, rs []playerRec) {
	if len(rs) == 0 {
		os.Remove(playersPath(dir))
		return
	}
	b, _ := json.Marshal(rs)
	_ = os.WriteFile(playersPath(dir), b, 0o644)
}

// recordPlayer remembers pid (best effort) and drops entries that are no longer running.
func recordPlayer(dir string, pid int, kind string) {
	stamp := procStamp(pid)
	if stamp == "" {
		return // already finished
	}
	var keep []playerRec
	for _, r := range readPlayers(dir) {
		if r.PID != pid && procStamp(r.PID) == r.Stamp {
			keep = append(keep, r)
		}
	}
	writePlayers(dir, append(keep, playerRec{pid, stamp, kind}))
}

// playingState counts the recorded players still running (verified by procStamp, the file is not rewritten;
// an old "control" record is not a player) and says whether one of them is a finale.
func playingState(dir string) (n int, finale bool) {
	for _, r := range readPlayers(dir) {
		if st := procStamp(r.PID); st != "" && st == r.Stamp && r.Kind != "control" {
			n++
			finale = finale || r.Kind == "finale"
		}
	}
	return n, finale
}

// stopPlayers kills the players mw started that are still running and returns how many.
func stopPlayers(dir string) int {
	n := 0
	for _, r := range readPlayers(dir) {
		if st := procStamp(r.PID); st != "" && st == r.Stamp {
			killPlayer(r.PID)
			n++
		}
	}
	writePlayers(dir, nil)
	return n
}

// otherPlayerDirs are the player-record folders besides dir: the leave cue keeps its own (so a leave cue
// never cuts off a fanfare finale), but fanfare stop and the playing count cover it.
func playerDirs(dir string) []string {
	dirs := []string{dir}
	if l := leaveDir(); l != "" && l != dir {
		dirs = append(dirs, l)
	}
	return dirs
}

// stopAllPlayers stops the fanfare players and the leave cue's player.
func stopAllPlayers(dir string) int {
	n := 0
	for _, d := range playerDirs(dir) {
		n += stopPlayers(d)
	}
	return n
}

// playingStateAll is playingState over the fanfare and leave records.
func playingStateAll(dir string) (n int, finale bool) {
	for _, d := range playerDirs(dir) {
		k, f := playingState(d)
		n += k
		finale = finale || f
	}
	return n, finale
}

// ---- triggers ----

type fanfareEvent struct{ kind string }

var fanfarePending *fanfareEvent

// tenantFinished: at least one item and none in inbox, ready, doing or blocked (a wave is an item too).
func tenantFinished(t *Tenant) bool {
	if len(t.Items) == 0 {
		return false
	}
	for _, it := range t.Items {
		switch it.Status {
		case "inbox", "ready", "doing", "blocked":
			return false
		}
	}
	return true
}

// fanfareAfterChange runs inside a done / wave close, before the save: it stamps fanfare_finale_at
// on the first finished transition and queues the clip to play once the command succeeded.
// A close that also finishes the tenant plays the finale only.
func fanfareAfterChange(w *Workspace, t *Tenant, it *Item, waveClosed bool, now string) {
	if !fanfareOn(fanfareEffective(w)) { // the per-user fanfare.enabled wins over the board
		return
	}
	if tenantFinished(t) && t.FanfareFinaleAt == "" {
		batch := finishedBatch(t)
		t.FanfareFinaleAt = now
		t.FanfareLastFinale = now
		if batch >= 2 {
			fanfarePending = &fanfareEvent{"finale"}
			return
		}
		// a lone task (or a lone-task wave close) is not a batch: it gets the task beep only
		waveClosed = false
	}
	if waveClosed && fanfarePending == nil && it != nil && len(waveMembers(t, it.ID)) >= 2 {
		fanfarePending = &fanfareEvent{"milestone"}
		return
	}
	// task level: a plain done (neither milestone nor finale) gets the short beep
	if it != nil && fanfarePending == nil && taskBeepOn(fanfareCfg(w)) {
		fanfarePending = &fanfareEvent{"task"}
	}
}

// finishedBatch counts the non-wave items done since the tenant was last finished
// (fanfare_last_finale; all of them when it is empty).
func finishedBatch(t *Tenant) int {
	n := 0
	for i := range t.Items {
		it := &t.Items[i]
		if it.Kind == "wave" || it.Status != "done" {
			continue
		}
		if at := doneAt(it); at != "" && at > t.FanfareLastFinale {
			n++
		}
	}
	return n
}

// resetFinale clears the finished stamp of tenants that have work again (called by save).
func resetFinale(w *Workspace) {
	for i := range w.Tenants {
		if t := &w.Tenants[i]; t.loaded && t.FanfareFinaleAt != "" && !tenantFinished(t) {
			t.FanfareFinaleAt = ""
		}
	}
}

// playPendingFanfare plays the queued clip; a failure is a stderr note, never an error.
func playPendingFanfare(path string, w *Workspace) {
	ev := fanfarePending
	fanfarePending = nil
	if ev == nil || !soundAllowed(path) || quietNow(nowFunc()) {
		return
	}
	if err := playClip(w, ev.kind); err != nil {
		fmt.Fprintln(os.Stderr, "mw: fanfare:", err)
	}
}

var defaultFanfareWAV = content.FanfareWAV

// pickPairOrBuiltin is pickPairFor; with no playable pair at all it falls back to the built-in WAV
// (a short synthesized fanfare, played for both milestone and finale), so a fresh user hears something.
func pickPairOrBuiltin(c FanfareConfig, dir string, pick func(int) int) (*pairInfo, error) {
	p, err := pickPairFor(c, dir, pick)
	if err == nil {
		return p, nil
	}
	file, werr := builtinFanfareFile()
	if werr != nil {
		return nil, err
	}
	if !canPlay(file) {
		return nil, fmt.Errorf("%v; the built-in sound cannot play either (no audio player found)", err)
	}
	return &pairInfo{Name: "built-in", Fanfare: file, Finale: file, State: "ready"}, nil
}

// builtinFanfareFile extracts the embedded WAV to os.UserCacheDir()/miniwaves/fanfare-default-<sha256[:12]>.wav
// (os.TempDir only when there is no cache dir) and returns its path. A file with the right size is reused;
// the write is a temp file plus rename.
func builtinFanfareFile() (string, error) {
	sum := sha256.Sum256(defaultFanfareWAV)
	name := "fanfare-default-" + hex.EncodeToString(sum[:])[:12] + ".wav"
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "miniwaves")
	if os.MkdirAll(dir, 0o700) != nil {
		dir = os.TempDir()
	}
	file := filepath.Join(dir, name)
	if st, serr := os.Stat(file); serr == nil && st.Size() == int64(len(defaultFanfareWAV)) {
		if b, rerr := os.ReadFile(file); rerr == nil && sha256.Sum256(b) == sum {
			return file, nil
		}
	}
	if err := writeFileAtomic(file, defaultFanfareWAV); err != nil {
		return "", err
	}
	return file, nil
}

func playClip(w *Workspace, kind string) error {
	if kind == "task" { // one short beep, coalesced across boards; no clip
		beepTask(true)
		return nil
	}
	c := fanfareEffective(w)
	ev := "done"
	if kind == "finale" {
		ev = "finale"
	}
	if userEventUse()[ev] != "" { // only an event with its own fanfare.use.<event> leaves the old path; the others are untouched
		_, err := fireEvent(w, ev, eventFire{})
		return err
	}
	p, err := pickPairOrBuiltin(c, expandHome(c.Dir), rand.Intn)
	if err != nil {
		return err
	}
	file, secs := p.Fanfare, c.MilestoneSeconds
	if kind == "finale" {
		file, secs = p.Finale, c.FinaleSeconds
		return playFinale(expandHome(c.Dir), file, secs, c.Volume)
	}
	return playFile(expandHome(c.Dir), file, secs, c.Volume)
}

// ---- fetch ----

var fanfareBackoff = 5 * time.Second

// licenceURLs: written to LICENSE.txt so CC attribution carries a link to the licence.
var licenceURLs = map[string]string{
	"CC0":       "https://creativecommons.org/publicdomain/zero/1.0/",
	"CC BY 3.0": "https://creativecommons.org/licenses/by/3.0/",
	"CC BY 4.0": "https://creativecommons.org/licenses/by/4.0/",
}

const fanfareHost = "upload.wikimedia.org"

// maxDownload bounds one track.
var maxDownload int64 = 64 << 20

// fanfareRedirect allows only https redirects within the Commons upload host.
func fanfareRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" || req.URL.Hostname() != fanfareHost {
		return fmt.Errorf("refusing redirect to %s", req.URL.Redacted())
	}
	return nil
}

// fanfareHTTP: 30 s for the response headers, 600 s for the whole transfer (the largest track is a few MB).
var fanfareHTTP = &http.Client{
	Timeout:       600 * time.Second,
	CheckRedirect: fanfareRedirect,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	},
}

func sha256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// download streams url to dest+".part", checks the sha256 against want (when set) and only then renames.
func download(client *http.Client, url, dest, want string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "mw-fanfare/"+version+" (https://github.com/stormovermars/miniwaves)")
	var resp *http.Response
	for try := 0; ; try++ {
		if resp, err = client.Do(req); err != nil {
			return "", err
		}
		if resp.StatusCode != 429 && resp.StatusCode != 503 || try >= 3 {
			break
		}
		wait := fanfareBackoff * time.Duration(try+1) // the Commons CDN rate-limits bursts
		if ra, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil && ra > 0 && ra <= 60 {
			wait = time.Duration(ra) * time.Second
		}
		resp.Body.Close()
		time.Sleep(wait)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxDownload+1))
	if err == nil && n > maxDownload {
		err = fmt.Errorf("larger than %d bytes", maxDownload)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if want != "" && sum != want {
		os.Remove(tmp)
		return sum, fmt.Errorf("sha256 mismatch (got %.12s, want %.12s)", sum, want)
	}
	return sum, os.Rename(tmp, dest)
}

// fanfareFetch downloads pairs into dir, writes LICENSE.txt, README.txt for the bring-your-own
// slots and manifest.json, and prints ok/fail per pair. It returns the number of failed pairs.
func fanfareFetch(dir string, pairs []fanfarePair, client *http.Client, out io.Writer) int {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(out, "fail %s: %v\n", dir, err)
		return 1
	}
	m := fanfareManifest{}
	failed := 0
	for _, p := range pairs {
		folder := filepath.Join(dir, p.Name)
		mp := manifestPair{Name: p.Name, Label: p.Label, Source: "commons"}
		var errs []string
		var lic strings.Builder
		fmt.Fprintf(&lic, "Pair: %s (%s)\nCollection fetched by mw fanfare fetch; every track is public domain, CC0 or CC-BY.\n", p.Name, p.Label)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			errs = append(errs, err.Error())
		}
		cached := true
		for _, tr := range p.Tracks {
			file := tr.Kind + "." + tr.Ext
			dest := filepath.Join(folder, file)
			want := tr.SHA256
			if len(want) != 64 {
				errs = append(errs, tr.Kind+": no sha256 pin, refusing to download")
				continue
			}
			sum, err := sha256File(dest)
			if err != nil || sum != want {
				cached = false
				if sum, err = download(client, tr.URL, dest, want); err != nil {
					errs = append(errs, tr.Kind+": "+err.Error())
					continue
				}
			}
			mp.Tracks = append(mp.Tracks, manifestTrack{tr.Kind, file, tr.URL, tr.Source, tr.License, tr.Attribution, tr.Title, sum})
			fmt.Fprintf(&lic, "\n%s: %s\nSource: %s\nDownload: %s\nLicense: %s\n%sAttribution: %s\nSHA-256: %s\n", tr.Kind, tr.Title, tr.Source, tr.URL, tr.License, licenseLine(tr.License), tr.Attribution, sum)
		}
		if len(errs) == 0 {
			if err := os.WriteFile(filepath.Join(folder, "LICENSE.txt"), []byte(lic.String()), 0o644); err != nil {
				errs = append(errs, err.Error())
			}
		}
		m.Pairs = append(m.Pairs, mp)
		if len(errs) > 0 {
			failed++
			fmt.Fprintf(out, "fail %s: %s\n", p.Name, strings.Join(errs, "; "))
		} else if cached {
			fmt.Fprintf(out, "ok   %s (present)\n", p.Name)
		} else {
			fmt.Fprintf(out, "ok   %s\n", p.Name)
		}
	}
	for _, s := range byoSlots {
		folder := filepath.Join(dir, s.Name)
		err := os.MkdirAll(folder, 0o755)
		if err == nil {
			readme := byoReadme(s.Label, s.Fanfare, s.Finale)
			if s.Name == "im" {
				readme = imReadme()
			}
			err = os.WriteFile(filepath.Join(folder, "README.txt"), []byte(readme), 0o644)
		}
		if err != nil {
			fmt.Fprintf(out, "fail %s: %v\n", s.Name, err)
			failed++
		}
		m.Pairs = append(m.Pairs, manifestPair{Name: s.Name, Label: s.Label, Source: "user"})
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, manifestName), append(b, '\n'), 0o644); err != nil {
		fmt.Fprintf(out, "fail manifest: %v\n", err)
		failed++
	}
	ready, unplayable := 0, 0
	for _, p := range scanPairs(dir) {
		switch p.State {
		case "ready":
			ready++
		case "unplayable here":
			unplayable++
		}
	}
	if ready == 0 && unplayable > 0 {
		fmt.Fprintf(out, "warning: none of the %d downloaded pair(s) can be played with the player available here (macOS afplay: mp3/m4a/aac/wav/aiff; Linux paplay: wav/ogg/flac; Windows: wav); install ffmpeg (ffplay) or mpv\n", unplayable)
	}
	return failed
}

// ---- command ----

func fanfareCommand(path string, w *Workspace, args []string) error {
	o, pos, err := options(args)
	if err != nil {
		return err
	}
	if err := allowOptions(o, "json", "event", "force"); err != nil {
		return err
	}
	sub := ""
	if len(pos) > 0 {
		sub, pos = pos[0], pos[1:]
	}
	if o["force"] == "true" && sub != "fetch" {
		return errors.New("--force only goes with: mw fanfare fetch im --force")
	}
	if o["event"] != "" && sub != "use" {
		return errors.New("--event only goes with: mw fanfare use NAME --event E,...")
	}
	if sub == "on" || sub == "off" { // short for: set enabled=true|false
		if len(pos) != 0 {
			return fmt.Errorf("usage: mw fanfare %s", sub)
		}
		sub, pos = "set", []string{"enabled=" + map[string]string{"on": "true", "off": "false"}[sub]}
	}
	c := fanfareCfg(w)
	dir := expandHome(c.Dir)
	switch sub {
	case "":
		if len(pos) != 0 {
			return errors.New("usage: mw fanfare [on | off | set K=V... | sets | use NAME|all [--event E,...] | play EVENT | test [task|milestone|EVENT] | fetch [im [--force]] | events | list | stop]")
		}
		pairs := scanPairs(dir)
		ready, unplayable, incomplete, empty := 0, 0, 0, 0
		for _, p := range pairs {
			switch p.State {
			case "ready":
				ready++
			case "unplayable here":
				unplayable++
			case "incomplete":
				incomplete++
			default:
				empty++
			}
		}
		_, merr := os.Stat(filepath.Join(dir, manifestName))
		eff, src := fanfareEffectiveSrc(w) // config stays the board's; enabled/use are what a play would do
		if o["json"] == "true" {
			playing, playingFinale := playingStateAll(dir)
			base := map[string]any{"playing": playing, "playing_finale": playingFinale, "config": c, "dir": dir, "ready": ready, "unplayable": unplayable, "incomplete": incomplete, "empty": empty, "manifest": merr == nil, "source": src}
			if fanfareBoardSilencesUser(w) {
				base["hint"] = fanfareBoardOffHint
			}
			return fanfareStatusJSON(base, eff, pairs)
		}
		onOff := func(b bool) string { return map[bool]string{true: "enabled", false: "disabled"}[b] }
		state := onOff(fanfareOn(eff))
		boardState := "unset"
		if c.Enabled != nil {
			boardState = onOff(*c.Enabled)
		}
		if src["enabled"] == "user" {
			state += " (user; board: " + boardState + ")"
		}
		fmt.Printf("fanfare: %s\ndir: %s\nmilestone_seconds: %d\nfinale_seconds: %d\nvolume: %g\ntask_beep: %v\n", state, c.Dir, c.MilestoneSeconds, c.FinaleSeconds, c.Volume, taskBeepOn(c))
		if src["use"] == "user" {
			fmt.Printf("use: %s (user; board: %s)\n", activeSet(eff), activeSet(c))
		} else {
			fmt.Printf("use: %s\n", activeSet(c))
		}
		if fanfareBoardSilencesUser(w) {
			fmt.Println("hint: " + fanfareBoardOffHint)
		}
		man := "manifest present"
		if merr != nil {
			man = "no manifest (mw fanfare fetch)"
		}
		fmt.Println(scheduleDescribe())
		fmt.Println("hours: " + hoursDescribe() + hoursSource())
		fmt.Printf("collection: %d ready, %d unplayable here, %d incomplete, %d empty (bring your own); %s\n", ready, unplayable, incomplete, empty, man)
		return nil
	case "sets":
		return fanfareSetsCommand(path, w, o, pos, dir)
	case "use":
		return fanfareUseCommand(path, w, pos, o["event"])
	case "play":
		return fanfarePlayCommand(path, w, pos)
	case "events":
		if len(pos) != 0 {
			return errors.New("usage: mw fanfare events")
		}
		fmt.Print(fanfareEventsTable)
		return nil
	case "list":
		if o["json"] != "true" {
			fmt.Fprintln(os.Stderr, scheduleDescribe())
			fmt.Fprintln(os.Stderr, "hours: "+hoursDescribe()+hoursSource())
		}
		if o["json"] != "true" {
			defer fmt.Fprint(os.Stderr, "\nevents (mw fanfare events):\n"+fanfareEventsTable)
		}
		return printData(append([]pairInfo{}, scanPairs(dir)...), o)
	case "set":
		if len(pos) == 0 {
			return errors.New("usage: mw fanfare set enabled=true milestone_seconds=N finale_seconds=N volume=V task_beep=true dir=PATH hours=SPEC lunch=HH:MM-HH:MM|off schedule=work-hours|do-not-disturb|always|custom quiet=SPEC custom=RULES")
		}
		userSets, boardSet := map[string]string{}, false
		for _, kv := range pos {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				return fmt.Errorf("%q: expected KEY=VALUE", kv)
			}
			if k != "hours" && k != "quiet" && k != "schedule" && k != "lunch" && k != "custom" {
				boardSet = true
			}
			switch k {
			case "hours", "quiet", "schedule", "lunch", "custom": // per-user keys fanfare.<name>
				userSets["fanfare."+k] = v
			case "enabled":
				b, e := strconv.ParseBool(v)
				if e != nil {
					return fmt.Errorf("enabled: want true or false, got %q", v)
				}
				c.Enabled = &b
			case "dir":
				if strings.TrimSpace(v) == "" {
					return errors.New("dir: empty")
				}
				if strings.HasPrefix(strings.TrimSpace(v), "-") {
					return fmt.Errorf("dir: %q starts with '-'", v)
				}
				abs, e := filepath.Abs(expandHome(strings.TrimSpace(v)))
				if e != nil {
					return fmt.Errorf("dir: %v", e)
				}
				c.Dir = abs
			case "milestone_seconds", "finale_seconds":
				n, e := strconv.Atoi(v)
				if e != nil || n < 1 || n > 3600 {
					return fmt.Errorf("%s: want 1..3600, got %q", k, v)
				}
				if k == "milestone_seconds" {
					c.MilestoneSeconds = n
				} else {
					c.FinaleSeconds = n
				}
			case "task_beep":
				b, e := strconv.ParseBool(v)
				if e != nil {
					return fmt.Errorf("task_beep: want true or false, got %q", v)
				}
				c.TaskBeep = &b
			case "volume":
				f, e := strconv.ParseFloat(v, 64)
				if e != nil || f <= 0 || f > 4 {
					return fmt.Errorf("volume: want a number above 0 up to 4, got %q", v)
				}
				c.Volume = f
			default:
				return fmt.Errorf("unknown setting %q (enabled, dir, milestone_seconds, finale_seconds, volume, task_beep, hours, quiet)", k)
			}
		}
		if len(userSets) > 0 {
			up, e := userConfigPath()
			if e != nil {
				return e
			}
			if e := updateUserConfig(up, func(uc *UserConfig) (bool, error) {
				for k, v := range userSets {
					if e := setUserKey(uc, k, v); e != nil {
						return false, e
					}
				}
				return true, nil
			}); e != nil {
				return e
			}
			if !boardSet {
				fmt.Println("fanfare " + scheduleDescribe())
				fmt.Println("fanfare hours: " + hoursDescribe() + hoursSource())
				return nil
			}
		}
		w.Fanfare = &c
		if err := save(path, w); err != nil {
			return err
		}
		fmt.Printf("fanfare saved: enabled=%v dir=%s milestone_seconds=%d finale_seconds=%d volume=%g task_beep=%v\n", fanfareOn(c), c.Dir, c.MilestoneSeconds, c.FinaleSeconds, c.Volume, taskBeepOn(c))
		return nil
	case "test":
		if !soundAllowed(path) {
			fmt.Println("no sound for a board under the temp directory")
			return nil
		}
		kind := "milestone"
		if len(pos) > 1 || len(pos) == 1 && pos[0] != "task" && !isFanfareEvent(pos[0]) {
			return errors.New("usage: mw fanfare test [task|milestone|" + strings.Join(fanfareEventNames, "|") + "]")
		}
		if len(pos) == 1 {
			kind = pos[0]
		}
		if ev, _ := canonEvent(kind); kind != "task" && (userEventUse()[ev] != "" || ev != "done" && ev != "finale") {
			r, err := fireEvent(w, ev, eventFire{test: true})
			if err != nil {
				return err
			}
			fmt.Println(r)
			return nil
		}
		if kind == "task" {
			if !beepTask(false) {
				fmt.Println("no task beep on this system")
				return nil
			}
			fmt.Println("playing task beep")
			return nil
		}
		p, err := pickPairOrBuiltin(fanfareEffective(w), dir, rand.Intn)
		if err != nil {
			return err
		}
		file, secs := p.Fanfare, c.MilestoneSeconds
		var perr error
		if kind == "finale" {
			file, secs = p.Finale, c.FinaleSeconds
			perr = playFinale(dir, file, secs, c.Volume)
		} else {
			perr = playFile(dir, file, secs, c.Volume)
		}
		if perr != nil {
			return perr
		}
		fmt.Printf("playing %s %s (%ds): %s\n", p.Name, kind, secs, file)
		return nil
	case "stop":
		if len(pos) != 0 {
			return errors.New("usage: mw fanfare stop")
		}
		fmt.Printf("stopped %d player(s)\n", stopAllPlayers(dir))
		return nil
	case "fetch":
		if len(pos) == 1 && pos[0] == "im" {
			return imFetch(dir, o["force"] == "true", os.Stdout)
		}
		if len(pos) != 0 || o["force"] == "true" {
			return errors.New("usage: mw fanfare fetch | mw fanfare fetch im [--force]")
		}
		if n := fanfareFetch(dir, builtinPairs, fanfareHTTP, os.Stdout); n > 0 {
			return fmt.Errorf("%d fetch step(s) failed", n)
		}
		return nil
	}
	return fmt.Errorf("unknown fanfare command %q (set, sets, use, play, test, fetch, events, list, stop)", sub)
}

func licenseLine(l string) string {
	if u := licenceURLs[l]; u != "" {
		return "License URL: " + u + "\n"
	}
	return ""
}

// hoursSource says where the active hours come from, for mw fanfare.
func hoursSource() string {
	_, user := hoursSettingSpec()
	src := " (default; mw fanfare set hours=always plays at any time)"
	if r := strings.ToUpper(localeRegion()); defaultHoursOverride == "" {
		if _, ok := regionWork[r]; ok {
			src = " (default for " + r + "; mw fanfare set hours=always plays at any time)"
		}
	}
	if user {
		src = " (fanfare.hours, set by you)"
	}
	if q, ok := explicitSetting("fanfare.quiet"); ok {
		src += "; quiet " + q + " (fanfare.quiet) applies per the schedule"
	}
	return src
}
