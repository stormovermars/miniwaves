package mw

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math/rand"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Leave-alone cue (STR-028): when the board holds enough ready, planned work, mw tells the user once to
// leave the agents alone and go do something else. The trigger is pure board data (ready rows with an
// acceptance and a cost estimate, summed over all tenants); delivery reuses fanfare's detached player.
// Settings are per-user keys (leave.*, userkeys.go). Playback never blocks or fails a board command.

const (
	leaveClipSecs = 120
)

var leaveNames = []string{"man", "woman", "child"}

var leaveVideoExts = map[string]bool{"mov": true, "mp4": true, "m4v": true, "webm": true, "mkv": true}

// leaveBaseLines are the three base lines (Sir's meaning); leaveVariants rephrase them.
var leaveLines = []string{
	"The agents have plenty of ready work. Leave them to it and go do something else — see you later, I'll tell you everything that happened.",
	"The board is full of planned work. Don't disturb the coding assistant: go and do something else, and I'll tell you everything when you are back.",
	"Everything is lined up and the agents are busy. Step away, do something else — see you later, I'll tell you everything that happened.",
	"Plenty of ready work with plans. Let the agents run, take a break from the screen — I'll tell you everything that happened.",
	"The queue is filled and planned. Leave the assistant alone to do its work; go outside, do something else, and come back to the full story.",
	"There is a lot of work ready for the agents. Don't interrupt them — see you later, I'll tell you all about it.",
	"The plans are ready and the agents are on it. Go and do something else; I'll tell you everything that happened when you return.",
	"Nothing needs you right now. Leave the coding assistant working, and do something else for a while — see you later.",
	"All set: the board is filled with planned work. Let the agents work undisturbed, and I'll report everything afterwards.",
}

// ---- trigger (pure) ----

// leaveCount is the number of ready, planned rows (a non-empty acceptance and a cost estimate) of the
// visible tenants and the sum of their estimates in tokens (the cost field is in thousands of tokens).
func leaveCount(ts []Tenant) (rows, tokens int) {
	for i := range ts {
		t := &ts[i]
		if t.Hidden {
			continue
		}
		for _, it := range t.Items {
			if it.Status != "ready" || it.Kind == "wave" || it.Cost <= 0 || strings.TrimSpace(effectiveAcceptance(t, it)) == "" {
				continue
			}
			rows++
			tokens += it.Cost * 1000
		}
	}
	return rows, tokens
}

// leaveCondition: rows >= minRows or tokens >= minTokens; a limit of 0 disables its half.
func leaveCondition(rows, tokens, minRows, minTokens int) bool {
	return minRows > 0 && rows >= minRows || minTokens > 0 && tokens >= minTokens
}

// leaveStep is the once-per-state rule: fire when the condition is true while armed (then disarm);
// the condition being false re-arms.
func leaveStep(armed, cond bool) (fire, nowArmed bool) {
	if cond && armed {
		return true, false
	}
	if !cond {
		return false, true
	}
	return false, armed
}

// ---- settings and state ----

type leaveSettings struct {
	Mode, Pick       string
	MinRows, MinToks int
	Lock             bool
	NowCooldown      int // minutes; mw leave now stays silent that long after a cue it gave
}

func leaveSettingsOf(c UserConfig) leaveSettings {
	get := func(n string) string {
		v, _ := userValue(c, userKeyByName(n))
		return v
	}
	num := func(n string) int { v, _ := strconv.Atoi(get(n)); return v }
	return leaveSettings{Mode: get("leave.mode"), Pick: get("leave.pick"), MinRows: num("leave.min_rows"), MinToks: num("leave.min_tokens"), Lock: get("leave.lock") == "on", NowCooldown: num("leave.now_cooldown")}
}

func userLeaveSettings() leaveSettings {
	c, _, _, _ := readUserConfig()
	return leaveSettingsOf(c)
}

// leaveDir holds the imported videos and extracted soundtracks (var so tests can move it).
var leaveDir = func() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "miniwaves", "leave")
}

// leaveStatePath is the armed flag, next to fanfare's other per-user state (the user cache dir).
var leaveStatePath = func() string {
	d, err := os.UserCacheDir()
	if err != nil || d == "" {
		return ""
	}
	return filepath.Join(d, "miniwaves", "leave-state.json")
}

// leaveState: per workspace (absolute board path), true = disarmed (the cue fired and the condition has
// not dropped since). A missing or corrupt file reads as everything armed.
type leaveState struct {
	Fired   map[string]bool `json:"fired"`
	LastNow string          `json:"last_now,omitempty"` // RFC 3339 time of the last cue given by mw leave now (the cooldown clock)
	NowLog  []leaveNowEntry `json:"now_log,omitempty"`  // the last leaveNowKeep calls of mw leave now
}

// leaveNowEntry is one call of mw leave now: when, why, and what came of it (cue, off or cooldown).
type leaveNowEntry struct {
	At      string `json:"at"`
	Reason  string `json:"reason,omitempty"`
	Outcome string `json:"outcome"`
}

const leaveNowKeep = 20

func readLeaveState() leaveState {
	var s leaveState
	if p := leaveStatePath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			if json.Unmarshal(b, &s) != nil {
				s = leaveState{}
			}
		}
	}
	if s.Fired == nil {
		s.Fired = map[string]bool{}
	}
	return s
}

func writeLeaveState(s leaveState) {
	p := leaveStatePath()
	if p == "" {
		return
	}
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		b, _ := json.Marshal(s)
		_ = writeFileAtomic(p, b)
	}
}

func leaveBoardKey(path string) string {
	if a, err := filepath.Abs(path); err == nil {
		path = a
	}
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	return path
}

// ---- media ----

// leaveMedia returns the video and audio files that exist for name ("" when missing).
func leaveMedia(name string) (video, audio string) {
	dir := leaveDir()
	es, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}
	for _, e := range es {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(e.Name())), ".")
		if strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())) != name || e.IsDir() {
			continue
		}
		if ext == "m4a" {
			audio = filepath.Join(dir, e.Name())
		} else if leaveVideoExts[ext] {
			video = filepath.Join(dir, e.Name())
		}
	}
	return video, audio
}

// leavePickName chooses which of the three to use: the pick setting, or a random one among those that
// have the wanted file (audio or video); "" when none has.
func leavePickName(pick string, audio bool, rnd func(int) int) string {
	var have []string
	for _, n := range leaveNames {
		v, a := leaveMedia(n)
		f := v
		if audio {
			f = a
		}
		if f != "" && (pick == "random" || pick == n) {
			have = append(have, n)
		}
	}
	if len(have) == 0 {
		return ""
	}
	return have[rnd(len(have))]
}

// extractCommand builds the command that writes the soundtrack of in to out (.m4a):
// afconvert on macOS, else ffmpeg.
func extractCommand(goos, in, out string, look func(string) (string, error)) (string, []string, error) {
	if goos == "darwin" {
		if _, err := look("afconvert"); err == nil {
			return "afconvert", []string{"-f", "m4af", "-d", "aac", in, out}, nil
		}
	}
	if _, err := look("ffmpeg"); err == nil {
		return "ffmpeg", []string{"-y", "-loglevel", "error", "-i", in, "-vn", "-c:a", "aac", out}, nil
	}
	return "", nil, errors.New("no audio extractor found (macOS has afconvert; otherwise install ffmpeg)")
}

// leaveNameOf guesses man, woman or child from a file name ("" when ambiguous).
func leaveNameOf(file string) string {
	n := strings.ToLower(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)))
	has := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("woman", "girl", "female", "young"):
		return "woman"
	case has("child", "kid", "boy"):
		return "child"
	case has("man", "male"):
		return "man"
	}
	return ""
}

// leaveAssign maps the video files to man/woman/child: by name when each file names a different one,
// else the files in sorted order. as overrides (NAME=FILE base names or paths).
func leaveAssign(files []string, as map[string]string) (map[string]string, error) {
	sort.Strings(files)
	out := map[string]string{}
	if len(as) > 0 {
		for n, f := range as {
			found := ""
			for _, x := range files {
				if x == f || filepath.Base(x) == f {
					found = x
				}
			}
			if found == "" {
				return nil, fmt.Errorf("--as %s=%s: no such video in the folder", n, f)
			}
			out[n] = found
		}
		return out, nil
	}
	if len(files) > len(leaveNames) {
		return nil, fmt.Errorf("found %d videos, expected %d: use --as man=FILE woman=FILE child=FILE", len(files), len(leaveNames))
	}
	byName := map[string]string{}
	ok := true
	for _, f := range files {
		n := leaveNameOf(f)
		if n == "" || byName[n] != "" {
			ok = false
			break
		}
		byName[n] = f
	}
	if ok {
		return byName, nil
	}
	for i, f := range files {
		out[leaveNames[i]] = f
	}
	return out, nil
}

var leaveExtract = func(in, out string) error {
	name, args, err := extractCommand(runtime.GOOS, in, out, lookPath)
	if err != nil {
		return err
	}
	if b, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", name, err, strings.TrimSpace(string(b)))
	}
	return nil
}

func leaveImport(src string, as map[string]string, out io.Writer) error {
	return leaveImportHint(src, as, out, true)
}

// leaveImportHint is leaveImport; hint says whether to end with the "wrong mapping?" line (not after a fetch).
func leaveImportHint(src string, as map[string]string, out io.Writer, hint bool) error {
	es, err := os.ReadDir(expandHome(src))
	if err != nil {
		return err
	}
	var files []string
	for _, e := range es {
		if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(e.Name())), "."); !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && leaveVideoExts[ext] {
			files = append(files, filepath.Join(expandHome(src), e.Name()))
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("no videos (%s) in %s", strings.Join(leaveExtList(), ", "), src)
	}
	m, err := leaveAssign(files, as)
	if err != nil {
		return err
	}
	dst := leaveDir()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	failed := 0
	for _, n := range leaveNames {
		f := m[n]
		if f == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f))
		vid := filepath.Join(dst, n+ext)
		// copy and extract under temporary names first: a failure leaves the old video and audio untouched
		vidTmp, audTmp := filepath.Join(dst, "."+n+".new"+ext), filepath.Join(dst, "."+n+".new.m4a")
		cleanup := func() { os.Remove(vidTmp); os.Remove(audTmp) }
		if err := copyFileStream(f, vidTmp); err != nil {
			cleanup()
			fmt.Fprintf(out, "fail %s: %v\n", n, err)
			failed++
			continue
		}
		if err := leaveExtract(vidTmp, audTmp); err != nil {
			cleanup()
			fmt.Fprintf(out, "fail %s audio: %v\n", n, err)
			failed++
			continue
		}
		for e := range leaveVideoExts { // a re-import with another extension must not leave the old video behind
			os.Remove(filepath.Join(dst, n+"."+e))
		}
		if err := os.Rename(vidTmp, vid); err != nil {
			cleanup()
			fmt.Fprintf(out, "fail %s: %v\n", n, err)
			failed++
			continue
		}
		if err := os.Rename(audTmp, filepath.Join(dst, n+".m4a")); err != nil {
			cleanup()
			fmt.Fprintf(out, "fail %s audio: %v\n", n, err)
			failed++
			continue
		}
		fmt.Fprintf(out, "ok   %s <- %s\n", n, filepath.Base(f))
	}
	if failed > 0 {
		return fmt.Errorf("%d import step(s) failed", failed)
	}
	if hint {
		fmt.Fprintln(out, "wrong mapping? mw leave import DIR --as man=FILE woman=FILE child=FILE")
	}
	return nil
}

// ---- delivery ----

// Injection points (tests replace them; nothing plays in tests).
var (
	leavePlayAudio = func(file string) error {
		_, err := startPlayer(leaveDir(), file, leaveClipSecs, 1, "milestone")
		return err
	}
	// leaveOpen runs the platform opener on a file or URL; it fails when there is no handler.
	leaveOpen = func(target string) error {
		name, args := "xdg-open", []string{target}
		switch runtime.GOOS {
		case "darwin":
			name = "open"
		case "windows":
			name, args = "cmd", []string{"/c", "start", "", target}
		}
		if _, err := lookPath(name); err != nil {
			return err
		}
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %v %s", name, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	// leaveGOOS is the OS the video path is chosen for (tests set it).
	leaveGOOS = runtime.GOOS
	// leaveVLCBin is the VLC executable inside an installed VLC.app (macOS), or "".
	leaveVLCBin = func() string {
		home, _ := os.UserHomeDir()
		for _, app := range []string{"/Applications/VLC.app", filepath.Join(home, "Applications", "VLC.app")} {
			bin := filepath.Join(app, "Contents", "MacOS", "VLC")
			if st, err := os.Stat(bin); err == nil && !st.IsDir() {
				return bin
			}
		}
		return ""
	}
	// leaveHasVLC reports whether VLC is installed.
	leaveHasVLC = func() bool { return leaveVLCBin() != "" }
	// leaveVLC plays a file in VLC. VLC plays on open and --play-and-exit quits it at the end. It starts through
	// fanfare's detached player and pid record: a newer cue (or clip) stops it, and mw fanfare stop does too.
	leaveVLC = func(file string) error {
		bin := leaveVLCBin()
		if bin == "" {
			return errors.New("VLC not found")
		}
		dir := leaveDir()
		stopPlayers(dir)
		pid, err := startDetached(bin, []string{"--play-and-exit", file}, nil)
		if err != nil {
			return err
		}
		recordPlayer(dir, pid, "milestone")
		return nil
	}
	leaveSay = func(line string) error {
		if _, err := lookPath("say"); err != nil {
			return err
		}
		_, err := startDetached("say", []string{"--", line}, nil)
		return err
	}
	leaveErr io.Writer = os.Stderr
)

// leavePlayVideo opens a goodbye video (v) with its soundtrack (a, may be empty). The default MP4 app on macOS
// (QuickTime Player) opens it paused, so on macOS: VLC when installed (it plays on open; a launch error is noted
// and never retried elsewhere, so nothing plays twice); else a tiny page with a muted autoplay <video> in the
// default browser while the soundtrack plays through the audio player. On other systems the default opener.
// The error is returned only when the cue could not be started at all (the caller then speaks the line).
func leavePlayVideo(v, a string) error {
	if leaveGOOS != "darwin" {
		return leaveOpen(v)
	}
	if leaveHasVLC() {
		if err := leaveVLC(v); err != nil {
			fmt.Fprintln(leaveErr, "mw: leave:", err)
		}
		return nil
	}
	page := filepath.Join(filepath.Dir(v), "leave-play.html")
	if err := os.WriteFile(page, []byte(leavePage(v)), 0o644); err != nil {
		return err
	}
	if err := leaveOpen(page); err != nil { // ambiguous (the browser may have started): note, do not speak
		fmt.Fprintln(leaveErr, "mw: leave:", err)
		return nil
	}
	if a != "" {
		if err := leavePlayAudio(a); err != nil {
			fmt.Fprintln(leaveErr, "mw: leave:", err)
		}
	}
	return nil
}

// leavePage is a full-window black page that autoplays the (muted, as browsers require) video.
func leavePage(video string) string {
	src := html.EscapeString((&url.URL{Scheme: "file", Path: filepath.ToSlash(video)}).String())
	return `<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>mw leave</title>
<style>html,body{margin:0;height:100%;background:#000}video{width:100%;height:100%;object-fit:contain}</style></head>
<body><video src="` + src + `" autoplay muted playsinline></video></body></html>
`
}

func leaveLine(rnd func(int) int) string { return leaveLines[rnd(len(leaveLines))] }

// leaveURL is the mwkanban://leave URL the kanban app handles (it works whether or not the app runs).
func leaveURL(mode, text, media string, lock bool) string {
	q := url.Values{}
	q.Set("mode", mode)
	q.Set("text", text)
	q.Set("media", media)
	q.Set("lock", map[bool]string{true: "1", false: "0"}[lock])
	return (&url.URL{Scheme: "mwkanban", Host: "leave", RawQuery: q.Encode()}).String()
}

func leaveFrame(line string) string {
	bar := strings.Repeat("-", 72)
	var b strings.Builder
	b.WriteString("\n" + bar + "\n")
	cur := "  "
	for _, w := range strings.Fields(line) {
		if len(cur)+len(w) > 70 && strings.TrimSpace(cur) != "" {
			b.WriteString(cur + "\n")
			cur = "  "
		}
		cur += w + " "
	}
	b.WriteString(cur + "\n" + bar + "\n")
	return b.String()
}

// leaveCue delivers the cue in mode and returns what was used. The user must see or hear it, not the agent:
// text and cover go to the kanban app through its URL scheme; when that fails the line is printed on stderr
// and spoken with say. Missing media falls back to say. Failures are notes, never errors.
func leaveCue(s leaveSettings, mode string, rnd func(int) int) string {
	line := leaveLine(rnd)
	note := func(err error) {
		if err != nil {
			fmt.Fprintln(leaveErr, "mw: leave:", err)
		}
	}
	spoken := func(why string) string {
		fmt.Fprint(leaveErr, leaveFrame(line))
		if why != "" {
			fmt.Fprintln(leaveErr, "mw: leave:", why)
		}
		note(leaveSay(line))
		return "say"
	}
	switch mode {
	case "audio":
		n := leavePickName(s.Pick, true, rnd)
		if n == "" {
			return spoken("no media yet; mw leave fetch downloads them (or mw leave import DIR)")
		}
		_, a := leaveMedia(n)
		note(leavePlayAudio(a))
	case "video":
		n := leavePickName(s.Pick, false, rnd)
		if n == "" {
			return spoken("no media yet; mw leave fetch downloads them (or mw leave import DIR)")
		}
		v, a := leaveMedia(n)
		if err := leavePlayVideo(v, a); err != nil {
			note(err)
			return spoken("")
		}
	case "text", "cover":
		media := ""
		if mode == "cover" {
			if n := leavePickName(s.Pick, false, rnd); n != "" {
				media, _ = leaveMedia(n)
			}
		}
		if err := leaveOpen(leaveURL(mode, line, media, mode == "cover" && s.Lock)); err != nil {
			return spoken("kanban app not reachable (" + err.Error() + ")")
		}
	}
	return mode
}

// leaveAfterChange runs after a command that wrote the board: it evaluates the trigger and fires the cue
// once per state. No network; it reads the tenant files only when fanfare and the cue are on.
func leaveAfterChange(path string, w *Workspace) {
	s := userLeaveSettings()
	if s.Mode == "off" || !soundAllowed(path) {
		return
	}
	all, err := load(path)
	if err != nil {
		return
	}
	key := leaveBoardKey(path)
	rows, toks := leaveCount(all.Tenants)
	unlock := leaveLock()
	st := readLeaveState()
	fire, armed := leaveStep(!st.Fired[key], leaveCondition(rows, toks, s.MinRows, s.MinToks))
	if armed != !st.Fired[key] {
		if armed {
			delete(st.Fired, key)
		} else {
			st.Fired[key] = true
		}
		writeLeaveState(st)
	}
	unlock()
	if fire && !quietNow(nowFunc()) { // fanfare.quiet and fanfare.hours silence the cue too
		leaveCue(s, s.Mode, rand.Intn)
	}
}

// leaveLock serializes read-modify-write of the leave state across mw processes; without a lock it runs anyway.
func leaveLock() func() {
	p := leaveStatePath()
	if p == "" {
		return func() {}
	}
	if unlock, err := lockFile(p+".lock", time.Now().Add(2*time.Second)); err == nil {
		return unlock
	}
	return func() {}
}

// leaveNow is "mw leave now": an agent (a coordinator) cues the user on demand. It honours leave.mode=off and
// the cooldown leave.now_cooldown (a call inside it is silent), and logs time, reason and outcome to the leave state.
func leaveNow(reason string, now time.Time, rnd func(int) int, out io.Writer) {
	s := userLeaveSettings()
	unlock := leaveLock()
	st := readLeaveState()
	outcome, why := "cue", ""
	switch {
	case s.Mode == "off":
		outcome = "off"
	case silentReason(now) != "":
		outcome = "quiet"
		why = silentReason(now)
	case s.NowCooldown > 0 && st.LastNow != "":
		// a timestamp in the future (the clock stepped back) counts as inside the cooldown...
		// ...but one further ahead than the cooldown itself is stale (a bad clock once), not a lockout
		cd := time.Duration(s.NowCooldown) * time.Minute
		if last, err := time.Parse(time.RFC3339, st.LastNow); err == nil && now.Sub(last) < cd && now.Sub(last) >= -cd {
			outcome = "cooldown"
		}
	}
	if outcome == "cue" {
		st.LastNow = now.Format(time.RFC3339)
	}
	st.NowLog = append(st.NowLog, leaveNowEntry{At: now.Format(time.RFC3339), Reason: reason, Outcome: outcome})
	if len(st.NowLog) > leaveNowKeep {
		st.NowLog = st.NowLog[len(st.NowLog)-leaveNowKeep:]
	}
	writeLeaveState(st)
	unlock() // the lock also serializes concurrent calls: the second one sees LastNow and stays silent
	switch outcome {
	case "quiet":
		fmt.Fprintln(out, "leave now: "+why+", no cue")
	case "off":
		fmt.Fprintln(out, "leave now: leave.mode is off, no cue")
	case "cooldown":
		fmt.Fprintf(out, "leave now: silent, inside the %d-minute cooldown (leave.now_cooldown)\n", s.NowCooldown)
	default:
		fmt.Fprintln(out, "leave cue:", leaveCue(s, s.Mode, rnd))
	}
}

// ---- command ----

const leaveUsage = "usage: mw leave [status] | mw leave now [--reason TEXT] | mw leave test [audio|video|text|cover] | mw leave set mode=audio pick=random min_rows=6 min_tokens=1000000 lock=off | mw leave import DIR [--as man=FILE woman=FILE child=FILE] | mw leave fetch"

func leaveCommand(args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "status":
		if len(args) != 0 {
			return errors.New(leaveUsage)
		}
		return leaveStatus(os.Stdout)
	case "now":
		reason := ""
		if len(args) == 2 && args[0] == "--reason" {
			reason = strings.TrimSpace(args[1])
		} else if len(args) != 0 {
			return errors.New(leaveUsage)
		}
		if len(reason) > 200 || !noControl(reason) {
			return errors.New("leave now: --reason is at most 200 characters, no control characters")
		}
		leaveNow(reason, time.Now(), rand.Intn, os.Stdout)
		return nil
	case "test":
		s := userLeaveSettings()
		mode := s.Mode
		if len(args) > 1 {
			return errors.New(leaveUsage)
		}
		if len(args) == 1 {
			mode = args[0]
		}
		if mode == "off" {
			mode = "audio"
		}
		if k := userKeyByName("leave.mode"); k == nil || func() bool { _, err := k.normalize(mode); return err != nil }() {
			return errors.New(leaveUsage)
		}
		fmt.Println("leave cue:", leaveCue(s, mode, rand.Intn))
		return nil
	case "set":
		if len(args) == 0 {
			return errors.New(leaveUsage)
		}
		_, p, _, err := readUserConfig()
		if err != nil {
			return err
		}
		if err := updateUserConfig(p, func(c *UserConfig) (bool, error) {
			for _, kv := range args {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return false, fmt.Errorf("%q: expected KEY=VALUE", kv)
				}
				if !strings.HasPrefix(k, "leave.") {
					k = "leave." + k
				}
				if err := setUserKey(c, k, v); err != nil {
					return false, err
				}
			}
			return true, nil
		}); err != nil {
			return err
		}
		fmt.Println("saved", p)
		return nil
	case "fetch":
		if len(args) != 0 {
			return errors.New(leaveUsage)
		}
		return leaveFetch(os.Stdout)
	case "import":
		if len(args) == 0 {
			return errors.New(leaveUsage + "\nno folder given; mw leave fetch downloads the three videos from the GitHub release")
		}
		dir, as := args[0], map[string]string{}
		rest := args[1:]
		if len(rest) > 0 {
			if rest[0] != "--as" || len(rest) == 1 {
				return errors.New(leaveUsage)
			}
			for _, kv := range rest[1:] {
				n, f, ok := strings.Cut(kv, "=")
				if !ok || !contains(leaveNames, n) || f == "" {
					return errors.New(leaveUsage)
				}
				as[n] = f
			}
		}
		return leaveImport(dir, as, os.Stdout)
	}
	return errors.New(leaveUsage)
}

func leaveStatus(out io.Writer) error {
	c, _, _, err := readUserConfig()
	if err != nil {
		return err
	}
	s := leaveSettingsOf(c)
	fmt.Fprintf(out, "mode: %s\npick: %s\nmin_rows: %d\nmin_tokens: %d\nlock: %v\nnow_cooldown: %d min\n", s.Mode, s.Pick, s.MinRows, s.MinToks, s.Lock, s.NowCooldown)
	if st := readLeaveState(); len(st.NowLog) > 0 {
		l := st.NowLog[len(st.NowLog)-1]
		fmt.Fprintf(out, "last now: %s %s %s\n", l.At, l.Outcome, l.Reason)
	}
	for _, n := range leaveNames {
		v, a := leaveMedia(n)
		fmt.Fprintf(out, "media %s: video %s, audio %s\n", n, map[bool]string{true: "yes", false: "no"}[v != ""], map[bool]string{true: "yes", false: "no"}[a != ""])
	}
	if path, err := findWorkspace(); err == nil {
		if all, err := load(path); err == nil {
			rows, toks := leaveCount(all.Tenants)
			fmt.Fprintf(out, "ready with plan: %d rows, estimate %s; condition %v\n", rows, fmtTokens(toks), leaveCondition(rows, toks, s.MinRows, s.MinToks))
			fmt.Fprintf(out, "fanfare: %v\n", fanfareOn(fanfareEffective(all)))
		}
	}
	if path, err := findWorkspace(); err == nil {
		fmt.Fprintf(out, "armed: %v\n", !readLeaveState().Fired[leaveBoardKey(path)])
	}
	return nil
}

func leaveExtList() []string {
	var k []string
	for x := range leaveVideoExts {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

func copyFileStream(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
