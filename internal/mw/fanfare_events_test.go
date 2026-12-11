package mw

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// imFixture: a collection with the movie pair "a" (fanfare.mp3, finale.ogg) and the pair "im" with a file per event.
func imFixture(t *testing.T) (dir, log string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "songs")
	for n, files := range map[string][]string{
		"a":  {"fanfare.mp3", "finale.ogg"},
		"im": {"needs-you.mp3", "done.wav", "finale.wav", "failed.wav", "released.wav", "online.wav"},
	} {
		os.MkdirAll(filepath.Join(dir, n), 0o755)
		for _, f := range files {
			os.WriteFile(filepath.Join(dir, n, f), []byte(n+f), 0o644)
		}
	}
	log = stubPlayer(t)
	t.Setenv("MW_USER_CONFIG", filepath.Join(t.TempDir(), "mw-user.json"))
	state := filepath.Join(t.TempDir(), "state.json")
	old := eventStatePath
	eventStatePath = func() string { return state }
	t.Cleanup(func() { eventStatePath = old })
	return dir, log
}

func evWorkspace(dir string) *Workspace {
	on := true
	return &Workspace{Fanfare: &FanfareConfig{Enabled: &on, Dir: dir}}
}

func TestEventAlias(t *testing.T) {
	for in, want := range map[string]string{"milestone": "done", "done": "done", "NEEDS-YOU": "needs-you", "finale": "finale", "online": "online"} {
		if got, ok := canonEvent(in); !ok || got != want {
			t.Errorf("%s: %s %v", in, got, ok)
		}
	}
	if _, ok := canonEvent("bogus"); ok {
		t.Error("bogus accepted")
	}
}

func TestEventResolutionAndFallback(t *testing.T) {
	dir, _ := imFixture(t)
	w := evWorkspace(dir)
	// the set im for every event but finale; finale and anything else follow use=all (only pair a has no per-event files)
	for _, ev := range []string{"needs-you", "done", "failed", "released", "online"} {
		runAll(t, []string{"user", "set", "fanfare.use." + ev + "=im"})
	}
	want := map[string]string{"needs-you": "im/needs-you.mp3", "done": "im/done.wav", "milestone": "im/done.wav", "failed": "im/failed.wav", "released": "im/released.wav", "online": "im/online.wav"}
	for ev, f := range want {
		r, err := fireEvent(w, ev, eventFire{test: true})
		if err != nil || !strings.Contains(r, f) || !strings.Contains(r, "volume 0.3") { // the event volume default is low
			t.Fatalf("%s: %q %v", ev, r, err)
		}
	}
	// finale has no override: random pair of "all"; either way the finale slot of that pair is used
	r, err := fireEvent(w, "finale", eventFire{test: true})
	if err != nil || !(strings.Contains(r, "a/finale.ogg") || strings.Contains(r, "im/finale.wav")) {
		t.Fatalf("finale: %q %v", r, err)
	}
	// a movie pair has no needs-you file: it plays the fanfare slot
	runAll(t, []string{"user", "set", "fanfare.use.needs-you=a"})
	r, err = fireEvent(w, "needs-you", eventFire{test: true})
	if err != nil || !strings.Contains(r, "a/fanfare.mp3") || !strings.Contains(r, "(15s") {
		t.Fatalf("fallback: %q %v", r, err)
	}
	if _, err := fireEvent(w, "bogus", eventFire{test: true}); err == nil {
		t.Fatal("unknown event accepted")
	}
}

func TestUseEventCommand(t *testing.T) {
	dir, _ := imFixture(t)
	path := inTempDir(t)
	runAll(t, []string{"init", "F"})
	runAll(t, []string{"fanfare", "set", "dir=" + dir})
	runAll(t, []string{"fanfare", "use", "im", "--event", "needs-you,milestone"})
	if got := userEventUse(); got["needs-you"] != "im" || got["done"] != "im" || len(got) != 2 {
		t.Fatalf("%v", got)
	}
	wantErr(t, "unknown set", "fanfare", "use", "nope", "--event", "failed")
	wantErr(t, "unknown event", "fanfare", "use", "im", "--event", "bogus")
	w, _ := load(path)
	if fanfareCfg(w).Use != "" {
		t.Fatal("--event must not change the active set")
	}
	out := captureOutput(t, func() { runAll(t, []string{"fanfare", "list"}) })
	if !strings.Contains(out, "needs-you,done,finale,failed,released,online") || !strings.Contains(out, "others play done") {
		t.Fatalf("list lacks events:\n%s", out)
	}
}

func TestLegacyBehaviourUnchanged(t *testing.T) {
	inTempDir(t) // never touch a real board: a worktree resolves to the shared checkout's board
	runAll(t, []string{"init", "F"})
	dir, log := imFixture(t)
	w := evWorkspace(dir)
	w.Fanfare.Volume, w.Fanfare.MilestoneSeconds, w.Fanfare.FinaleSeconds = 0.8, 15, 300
	w.Fanfare.Use = "a"
	// no per-event set: playClip is the old path (random pair of the set, board volume, 15 s / 300 s, no coalescing)
	if err := playClip(w, "milestone"); err != nil {
		t.Fatal(err)
	}
	if ls := plays(t, log, 1); len(ls) != 1 || !strings.Contains(ls[0], "a/fanfare.mp3 15 0.8") {
		t.Fatalf("%q", ls)
	}
	if err := playClip(w, "finale"); err != nil {
		t.Fatal(err)
	}
	if ls := plays(t, log, 2); len(ls) != 2 || !strings.Contains(ls[1], "a/finale.ogg 300 0.8") {
		t.Fatalf("%q", ls)
	}
	// use: all still picks at random among the ready pairs (both pairs are ready here)
	w.Fanfare.Use = ""
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		p, err := pickPairFor(fanfareCfg(w), dir, func(n int) int {
			if n != 1 { // im is event-only: "all" never includes it
				t.Fatalf("ready pairs %d", n)
			}
			return i % n
		})
		if err != nil {
			t.Fatal(err)
		}
		seen[p.Name] = true
	}
	if !seen["a"] || seen["im"] {
		t.Fatalf("%v", seen)
	}
	// ... but a set that names it, or a per-event key, still reaches it
	w.Fanfare.Use = "im"
	if p, err := pickPairFor(fanfareCfg(w), dir, func(int) int { return 0 }); err != nil || p.Name != "im" {
		t.Fatalf("%v %v", p, err)
	}
	// one per-event key leaves the other events on the old path (board volume, no coalescing)
	w.Fanfare.Use = "a"
	runAll(t, []string{"user", "set", "fanfare.use.needs-you=im"})
	if err := playClip(w, "finale"); err != nil {
		t.Fatal(err)
	}
	if ls := plays(t, log, 3); len(ls) != 3 || !strings.Contains(ls[2], "a/finale.ogg 300 0.8") {
		t.Fatalf("%q", ls)
	}
	// the old test syntax still works
	runAll(t, []string{"fanfare", "set", "dir=" + dir})
	wantErr(t, "usage", "fanfare", "test", "bogus")
}

func TestCoalescePriority(t *testing.T) {
	imFixture(t)
	t0 := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	steps := []struct {
		ev   string
		sec  int
		play bool
	}{
		{"online", 0, true},     // opens the window
		{"online", 1, false},    // equal: suppressed
		{"done", 2, true},       // outranks online
		{"online", 3, false},    // lower
		{"finale", 4, true},     // finale beats done and online
		{"done", 5, false},      // ... and stays when a done follows
		{"released", 6, true},   // released > finale
		{"failed", 7, true},     // failed > released
		{"released", 8, false},  // lower than failed
		{"needs-you", 9, true},  // top
		{"failed", 9, false},    // lower than needs-you
		{"online", 9, false},    // still inside the window (it opened at 0)
		{"online", 10, true},    // 10 s after the first event: a new window
		{"finale", 12, true},    // finale alone is never dropped by lower events
		{"needs-you", 12, true}, // but a question outranks it
		{"finale", 13, false},   // and finale does not beat a question
	}
	for i, s := range steps {
		if got := coalesce(s.ev, at(s.sec)); got != s.play {
			t.Fatalf("step %d %s@%ds: play=%v want %v", i, s.ev, s.sec, got, s.play)
		}
	}
}

func TestFirePathCoalescesAndRespectsOff(t *testing.T) {
	dir, _ := imFixture(t)
	w := evWorkspace(dir)
	var got []string
	for _, ev := range []string{"online", "needs-you", "done"} {
		r, err := fireEvent(w, ev, eventFire{})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	// online plays, needs-you outranks it and replaces it, done is suppressed
	if !strings.HasPrefix(got[0], "playing") || !strings.HasPrefix(got[1], "playing") || !strings.HasPrefix(got[2], "coalesced") {
		t.Fatalf("%q", got)
	}
	// fanfare off and no per-event set: silent
	off := false
	w.Fanfare.Enabled = &off
	nowFunc = func() time.Time { return time.Now().Add(time.Minute) }
	t.Cleanup(func() { nowFunc = time.Now })
	if r, err := fireEvent(w, "needs-you", eventFire{}); err != nil || !strings.Contains(r, "off") {
		t.Fatalf("%q %v", r, err)
	}
	// choosing an event set is the opt-in: it plays although fanfare.enabled is off
	runAll(t, []string{"user", "set", "fanfare.use.needs-you=im"})
	if r, err := fireEvent(w, "needs-you", eventFire{}); err != nil || !strings.HasPrefix(r, "playing") {
		t.Fatalf("%q %v", r, err)
	}
}

func TestQuietHours(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, time.UTC) }
	cases := []struct {
		spec string
		t    time.Time
		want bool
	}{
		{"22:00-08:00", at(23, 0), true}, {"22:00-08:00", at(3, 30), true}, {"22:00-08:00", at(8, 0), false},
		{"22:00-08:00", at(21, 59), false}, {"22:00-08:00", at(22, 0), true}, {"13:00-14:00", at(13, 30), true},
		{"13:00-14:00", at(14, 0), false}, {"13:00-14:00", at(12, 59), false}, {"", at(3, 0), false},
		{"10:00-10:00", at(10, 0), false}, {"junk", at(3, 0), false},
	}
	for _, c := range cases {
		if got := inQuiet(c.spec, c.t); got != c.want {
			t.Errorf("%q at %s: %v want %v", c.spec, c.t.Format("15:04"), got, c.want)
		}
	}
	dir, log := imFixture(t)
	w := evWorkspace(dir)
	runAll(t, []string{"user", "set", "fanfare.quiet=00:00-23:59"})
	nowFunc = func() time.Time { return at(12, 0) }
	t.Cleanup(func() { nowFunc = time.Now })
	if r, _ := fireEvent(w, "needs-you", eventFire{}); !strings.Contains(r, "quiet") {
		t.Fatalf("%q", r)
	}
	if r, err := fireEvent(w, "needs-you", eventFire{test: true}); err != nil || !strings.Contains(r, "playing") { // test ignores quiet hours
		t.Fatalf("%q %v", r, err)
	}
	if ls := plays(t, log, 1); len(ls) != 1 {
		t.Fatalf("%q", ls)
	}
	wantErr(t, "not valid", "user", "set", "fanfare.quiet=25:00-08:00")
	wantErr(t, "not valid", "user", "set", "fanfare.event_volume=0")
}

// TestNoAudioTracked: the proprietary sounds stay out of the repository, and no code or doc names a download for them.
func TestNoAudioTracked(t *testing.T) {
	out, err := exec.Command("git", "ls-files").Output()
	if err != nil {
		t.Skip("no git checkout")
	}
	for _, f := range strings.Split(string(out), "\n") {
		ext := strings.ToLower(filepath.Ext(f))
		if f == "internal/content/assets/fanfare-default.wav" { // the synthesized built-in default, generated by scripts/gen_fanfare_default.py
			continue
		}
		if audioExts[strings.TrimPrefix(ext, ".")] {
			t.Errorf("audio file tracked: %s", f)
		}
	}
}

func TestTestCommandEvents(t *testing.T) {
	inTempDir(t)
	runAll(t, []string{"init", "F"})
	dir, log := imFixture(t)
	runAll(t, []string{"fanfare", "set", "dir=" + dir})
	runAll(t, []string{"fanfare", "use", "im", "--event", "needs-you,done"})
	out := captureOutput(t, func() { runAll(t, []string{"fanfare", "test", "needs-you"}) })
	if !strings.Contains(out, "im/needs-you.mp3") {
		t.Fatal(out)
	}
	if ls := plays(t, log, 1); len(ls) != 1 || !strings.Contains(ls[0], "needs-you.mp3 15 0.3") {
		t.Fatalf("%q", ls)
	}
	out = captureOutput(t, func() { runAll(t, []string{"fanfare", "test", "milestone"}) }) // alias of done, follows the override
	if !strings.Contains(out, "im/done.wav") {
		t.Fatal(out)
	}
	wantErr(t, "usage", "fanfare", "test", "bogus")
}

func TestFinaleNotCutByLowerEvent(t *testing.T) {
	dir, _ := imFixture(t)
	w := evWorkspace(dir)
	for _, ev := range []string{"needs-you", "done", "online"} {
		runAll(t, []string{"user", "set", "fanfare.use." + ev + "=im"})
	}
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	recordPlayer(dir, cmd.Process.Pid, "finale")
	for _, ev := range []string{"done", "online"} {
		if r, _ := fireEvent(w, ev, eventFire{}); !strings.Contains(r, "finale is playing") {
			t.Fatalf("%s: %q", ev, r)
		}
	}
	if r, err := fireEvent(w, "needs-you", eventFire{}); err != nil || !strings.HasPrefix(r, "playing") { // a question still comes through
		t.Fatalf("%q %v", r, err)
	}
}

func TestEventVolumeOnlyForEventOnlyPairs(t *testing.T) {
	dir, _ := imFixture(t)
	w := evWorkspace(dir)
	w.Fanfare.Volume = 0.8
	runAll(t, []string{"user", "set", "fanfare.use.needs-you=im", "fanfare.use.done=a"})
	if r, err := fireEvent(w, "needs-you", eventFire{test: true}); err != nil || !strings.Contains(r, "volume 0.3") {
		t.Fatalf("%q %v", r, err)
	}
	if r, err := fireEvent(w, "done", eventFire{test: true}); err != nil || !strings.Contains(r, "volume 0.8") { // a movie clip keeps its volume
		t.Fatalf("%q %v", r, err)
	}
}

func TestEventOptionOnlyWithUse(t *testing.T) {
	inTempDir(t)
	runAll(t, []string{"init", "F"})
	wantErr(t, "--event only", "fanfare", "play", "done", "--event", "x")
}

func TestImSlotReadme(t *testing.T) {
	if !strings.Contains(imReadme(), "needs-you.<ext>") {
		t.Fatal("im readme")
	}
}
