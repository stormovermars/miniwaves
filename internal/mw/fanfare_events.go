package mw

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Fanfare events: besides the wave-close milestone and the tenant-finished finale, a coordinator can fire
// needs-you, done, finale, failed, released or online. The events apply to every set. A pair folder may hold
// one file per event (needs-you.<ext>, failed.<ext>, ...); what it lacks falls back: done is the fanfare slot
// (milestone is an alias of done, and done.<ext> / milestone.<ext> may stand in for fanfare.<ext>), finale is the
// finale slot, every other event plays the fanfare slot. Nothing changes for anyone who sets no per-event
// set, no quiet hours and never runs "mw fanfare play".

var fanfareEventNames = []string{"needs-you", "done", "finale", "failed", "released", "online"}

// canonEvent maps the alias milestone to done; ok is false for an unknown name.
func canonEvent(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "milestone" {
		return "done", true
	}
	for _, e := range fanfareEventNames {
		if e == s {
			return e, true
		}
	}
	return s, false
}

func isFanfareEvent(s string) bool { _, ok := canonEvent(s); return ok }

// eventRank orders events inside one coalescing window: needs-you > failed > released > done > online, and
// finale sits between released and done: it outranks the routine done and online that usually come with it, but
// never a question, a failure or a release (so a finale plays unless something higher is pending).
var eventRank = map[string]int{"needs-you": 60, "failed": 50, "released": 40, "finale": 35, "done": 30, "online": 20}

// eventOnlyPairs are bring-your-own pairs made of event sounds; "use: all" (random choice) never picks them,
// only a set or a fanfare.use.<event> key that names them does.
var eventOnlyPairs = map[string]bool{"im": true}

const coalesceWindow = 10 * time.Second

// ---- own files of a pair folder ----

// fanfareSlot is the done slot of a pair folder: fanfare.<ext>, else done.<ext>, else milestone.<ext>.
func fanfareSlot(folder string) string {
	for _, k := range []string{"fanfare", "done", "milestone"} {
		if f := findTrack(folder, k); f != "" {
			return f
		}
	}
	return ""
}

// pairCoverage describes the events a pair covers: the ones it has its own file for, and the fallback.
func pairCoverage(p pairInfo) string {
	var own []string
	for _, e := range fanfareEventNames {
		switch e {
		case "done":
			if p.Fanfare != "" {
				own = append(own, e)
			}
		case "finale":
			if p.Finale != "" {
				own = append(own, e)
			}
		default:
			if findTrack(p.dir, e) != "" {
				own = append(own, e)
			}
		}
	}
	if len(own) == 0 {
		return ""
	}
	s := strings.Join(own, ",")
	if len(own) < len(fanfareEventNames) {
		s += " (others play done)"
	}
	return s
}

// setEventsNote is the "[events: ...]" suffix of one line of mw fanfare sets.
func setEventsNote(names []string, pairs []pairInfo) string {
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	var parts []string
	for _, p := range pairs {
		if have[p.Name] && p.Events != "" {
			parts = append(parts, p.Name+": "+p.Events)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "  [events " + strings.Join(parts, "; ") + "]"
}

// eventTrack is the file and clip length for ev in pair p.
func eventTrack(p pairInfo, ev string, c FanfareConfig) (string, int) {
	switch ev {
	case "finale":
		return p.Finale, c.FinaleSeconds
	case "done":
		return p.Fanfare, c.MilestoneSeconds
	}
	if p.dir != "" {
		if f := findTrack(p.dir, ev); f != "" {
			return f, c.MilestoneSeconds
		}
	}
	return p.Fanfare, c.MilestoneSeconds
}

// ---- user settings: per-event set, volume, quiet hours ----

func fanfareUserSetting(name string) string {
	u, _, _, err := readUserConfig()
	if err != nil {
		return ""
	}
	if v, ok := u.Settings[name]; ok {
		return v
	}
	if k := userKeyByName(name); k != nil {
		return k.Default
	}
	return ""
}

// userEventUse is the per-event set overrides (fanfare.use.<event>); empty when the user set none.
func userEventUse() map[string]string {
	out := map[string]string{}
	u, _, _, err := readUserConfig()
	if err != nil {
		return out
	}
	for _, e := range fanfareEventNames {
		if v := u.Settings["fanfare.use."+e]; v != "" {
			out[e] = v
		}
	}
	return out
}

func eventVolume() float64 {
	if v, err := strconv.ParseFloat(fanfareUserSetting("fanfare.event_volume"), 64); err == nil && v > 0 && v <= 4 {
		return v
	}
	return 0.3
}

// parseQuiet reads "HH:MM-HH:MM" as minutes after midnight.
func parseQuiet(s string) (from, to int, err error) {
	a, b, ok := strings.Cut(strings.TrimSpace(s), "-")
	hm := func(x string) (int, bool) {
		h, m, ok := strings.Cut(strings.TrimSpace(x), ":")
		if !ok || len(h) != 2 || len(m) != 2 {
			return 0, false
		}
		hh, e1 := strconv.Atoi(h)
		mm, e2 := strconv.Atoi(m)
		if e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
			return 0, false
		}
		return hh*60 + mm, true
	}
	f, ok1 := hm(a)
	t, ok2 := hm(b)
	if !ok || !ok1 || !ok2 {
		return 0, 0, fmt.Errorf("%q is not quiet hours: write HH:MM-HH:MM, for example 22:00-08:00", s)
	}
	return f, t, nil
}

// inQuiet reports whether t falls in the quiet-hours spec (empty or invalid: never; from == to: never).
func inQuiet(spec string, t time.Time) bool {
	if strings.TrimSpace(spec) == "" {
		return false
	}
	from, to, err := parseQuiet(spec)
	if err != nil || from == to {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

func quietNow(t time.Time) bool { return inQuiet(fanfareUserSetting("fanfare.quiet"), t) }

// ---- coalescing ----

type coalesceState struct {
	Start int64  `json:"start"` // unix nanoseconds of the first event of the window
	Best  string `json:"best"`  // the highest-ranked event of the window so far
}

// eventStatePath is the state file shared by all boards (a var so tests can point it elsewhere).
var eventStatePath = func() string {
	d, err := os.UserCacheDir()
	if err != nil || d == "" {
		return ""
	}
	return filepath.Join(d, "miniwaves", "fanfare-events.json")
}

// coalesce decides whether ev plays: the first event of a 10 s window plays; a later one in the window plays
// only when it outranks the best so far (it then replaces the clip). The state is written atomically.
func coalesce(ev string, now time.Time) bool {
	p := eventStatePath()
	if p == "" {
		return true
	}
	if unlock, err := lockFile(p+".lock", time.Now().Add(2*time.Second)); err == nil { // read-modify-write under a lock
		defer unlock()
	}
	var st coalesceState
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	write := func(s coalesceState) {
		if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
			b, _ := json.Marshal(s)
			_ = writeFileAtomic(p, b)
		}
	}
	age := now.Sub(time.Unix(0, st.Start))
	if st.Best == "" || age < 0 || age >= coalesceWindow {
		write(coalesceState{now.UnixNano(), ev})
		return true
	}
	if eventRank[ev] > eventRank[st.Best] {
		write(coalesceState{st.Start, ev})
		return true
	}
	return false
}

// ---- firing ----

type eventFire struct {
	test bool // mw fanfare test: no enabled check, no quiet hours, no coalescing
}

var nowFunc = time.Now

// fireEvent plays ev: enabled, quiet hours and coalescing for a real event, then the set of the event
// (fanfare.use.<event>, else the active set) picks the pair and the file. It returns a one-line report.
func fireEvent(w *Workspace, ev string, f eventFire) (string, error) {
	ev, ok := canonEvent(ev)
	if !ok {
		return "", fmt.Errorf("unknown event %q (%s; milestone is an alias of done)", ev, strings.Join(fanfareEventNames, ", "))
	}
	c := fanfareEffective(w)
	if !f.test {
		now := nowFunc()
		// fanfare.enabled gates the automatic wave-close and finale sounds, not an explicit "mw fanfare play"
		dir := expandHome(c.Dir)
		switch {
		case !fanfareOn(c) && len(userEventUse()) == 0: // choosing an event set is the opt-in; otherwise off means silent
			return "fanfare is off: no sound (mw fanfare on)", nil
		case quietNow(now):
			return "quiet hours: no sound", nil
		case runningFinaleBeats(dir, ev):
			return "a finale is playing: " + ev + " skipped", nil
		case !coalesce(ev, now):
			return "coalesced: a higher or equal event played within " + coalesceWindow.String(), nil
		}
	}
	dir := expandHome(c.Dir)
	set := userEventUse()[ev]
	if set == "all" {
		c.Use = ""
	} else if set != "" {
		c.Use = set
	}
	p, err := pickPairOrBuiltin(c, dir, rand.Intn)
	if err != nil {
		return "", err
	}
	file, secs := eventTrack(*p, ev, c)
	if file == "" {
		return "", fmt.Errorf("pair %s has no sound for %s", p.Name, ev)
	}
	vol := c.Volume // movie clips keep their volume; event-only sets play at the low event volume
	if eventOnlyPairs[p.Name] {
		vol = eventVolume()
	}
	kind := "milestone"
	if ev == "finale" {
		kind = "finale"
	}
	if _, err := startPlayer(dir, file, secs, vol, kind); err != nil {
		return "", err
	}
	return fmt.Sprintf("playing %s %s (%ds, volume %g): %s", p.Name, ev, secs, vol, file), nil
}

// runningFinaleBeats: a finale clip still playing is never cut by a lower-ranked event (done, online).
func runningFinaleBeats(dir, ev string) bool {
	_, finale := playingState(dir)
	return finale && eventRank[ev] < eventRank["finale"]
}

func fanfarePlayCommand(path string, w *Workspace, pos []string) error {
	if len(pos) != 1 || !isFanfareEvent(pos[0]) {
		return errors.New("usage: mw fanfare play " + strings.Join(fanfareEventNames, "|") + "  (milestone = done)")
	}
	if !soundAllowed(path) {
		fmt.Println("no sound for a board under the temp directory")
		return nil
	}
	r, err := fireEvent(w, pos[0], eventFire{})
	if err != nil {
		return err
	}
	fmt.Println(r)
	return nil
}

// fanfareUseEvents is mw fanfare use NAME --event E,...: it sets fanfare.use.<event> in the per-user config.
func fanfareUseEvents(w *Workspace, name, events string) error {
	var evs []string
	for _, e := range strings.Split(events, ",") {
		ev, ok := canonEvent(e)
		if !ok {
			return fmt.Errorf("--event: unknown event %q (%s)", e, strings.Join(fanfareEventNames, ", "))
		}
		evs = append(evs, ev)
	}
	if name != "all" {
		c := fanfareCfg(w)
		_, defined := c.Sets[name]
		found := false
		for _, p := range scanPairs(expandHome(c.Dir)) {
			found = found || p.Name == name
		}
		if !defined && !found {
			return fmt.Errorf("unknown set %q (mw fanfare sets; a pair folder name also works)", name)
		}
	}
	_, p, _, err := readUserConfig()
	if err != nil {
		return err
	}
	if err := updateUserConfig(p, func(u *UserConfig) (bool, error) {
		for _, ev := range evs {
			if err := setUserKey(u, "fanfare.use."+ev, name); err != nil {
				return false, err
			}
		}
		return true, nil
	}); err != nil {
		return err
	}
	fmt.Printf("fanfare use: %s for %s (per user)\n", name, strings.Join(evs, ", "))
	return nil
}

func imReadme() string {
	return "Bring your own: Instant messenger (im)\n\nmw never downloads this set (the sounds are copyrighted). Put one file per event here, named after the event, from sounds you own (a symlink works):\n\n" +
		"  needs-you.<ext>  a question for you\n  done.<ext>       a task is done (the same slot as fanfare.<ext>)\n  finale.<ext>     a tenant or job is finished\n  failed.<ext>     something failed\n  released.<ext>   a release went out\n  online.<ext>     a session came online\n\n" +
		"An event without a file plays done. Both done and finale must exist before the pair counts as ready. Use it with: mw fanfare use im --event needs-you,done,failed,released,online (or mw user set fanfare.use=im for everything).\n"
}
