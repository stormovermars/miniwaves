package mw

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func leaveItem(id, status, acc string, cost int) Item {
	return Item{ID: id, Kind: "task", Status: status, Acceptance: acc, Cost: cost}
}

func TestLeaveCount(t *testing.T) {
	ts := []Tenant{
		{Slug: "a", Items: []Item{
			leaveItem("T1", "ready", "ok", 100),
			leaveItem("T2", "ready", "", 100),   // no acceptance
			leaveItem("T3", "ready", "ok", 0),   // no estimate
			leaveItem("T4", "doing", "ok", 100), // not ready
			{ID: "W1", Kind: "wave", Status: "ready", Acceptance: "ok", Cost: 500},
		}},
		{Slug: "b", Items: []Item{leaveItem("T1", "ready", "ok", 250)}},
		{Slug: "c", Hidden: true, Items: []Item{leaveItem("T1", "ready", "ok", 999)}},
	}
	rows, toks := leaveCount(ts)
	if rows != 2 || toks != 350000 {
		t.Fatalf("rows=%d tokens=%d", rows, toks)
	}
}

func TestLeaveCondition(t *testing.T) {
	cases := []struct {
		rows, toks, mr, mt int
		want               bool
	}{
		{6, 0, 6, 1000000, true},       // tie on rows
		{5, 0, 6, 1000000, false},      // below both
		{0, 1000000, 6, 1000000, true}, // tie on tokens
		{0, 999999, 6, 1000000, false},
		{50, 0, 0, 1000000, false}, // rows half disabled
		{1, 5000000, 6, 0, false},  // tokens half disabled
		{1, 1, 0, 0, false},        // both disabled
	}
	for _, c := range cases {
		if got := leaveCondition(c.rows, c.toks, c.mr, c.mt); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestLeaveStep(t *testing.T) {
	armed, fires := true, 0
	for _, cond := range []bool{false, true, true, true, false, false, true} {
		var f bool
		f, armed = leaveStep(armed, cond)
		if f {
			fires++
		}
	}
	if fires != 2 {
		t.Fatalf("fired %d times, want 2 (fill, drop, refill)", fires)
	}
}

func TestExtractCommand(t *testing.T) {
	has := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, x := range names {
				if x == n {
					return n, nil
				}
			}
			return "", os.ErrNotExist
		}
	}
	n, a, err := extractCommand("darwin", "in.mov", "out.m4a", has("afconvert", "ffmpeg"))
	if err != nil || n != "afconvert" || strings.Join(a, " ") != "-f m4af -d aac in.mov out.m4a" {
		t.Fatalf("%s %v %v", n, a, err)
	}
	n, a, _ = extractCommand("darwin", "in.mov", "out.m4a", has("ffmpeg"))
	if n != "ffmpeg" || !strings.Contains(strings.Join(a, " "), "-vn -c:a aac out.m4a") {
		t.Fatalf("%s %v", n, a)
	}
	if _, _, err := extractCommand("linux", "i", "o", has("afconvert")); err == nil {
		t.Fatal("linux with only afconvert must fail")
	}
}

func TestLeaveAssign(t *testing.T) {
	m, err := leaveAssign([]string{"/d/b.mov", "/d/c.mov", "/d/a.mov"}, nil)
	if err != nil || m["man"] != "/d/a.mov" || m["woman"] != "/d/b.mov" || m["child"] != "/d/c.mov" {
		t.Fatalf("sorted order: %v %v", m, err)
	}
	m, _ = leaveAssign([]string{"/d/child.mp4", "/d/young-woman.mp4", "/d/old man.mp4"}, nil)
	if m["man"] != "/d/old man.mp4" || m["woman"] != "/d/young-woman.mp4" || m["child"] != "/d/child.mp4" {
		t.Fatalf("by name: %v", m)
	}
	m, err = leaveAssign([]string{"/d/a.mov", "/d/b.mov"}, map[string]string{"child": "a.mov"})
	if err != nil || len(m) != 1 || m["child"] != "/d/a.mov" {
		t.Fatalf("as: %v %v", m, err)
	}
}

// leaveEnv points the media dir and state at temp folders and injects recording players.
func leaveEnv(t *testing.T) (calls *[]string, errBuf *bytes.Buffer) {
	t.Helper()
	d := t.TempDir()
	oldDir, oldState, oa, oo, os_, oe, og, oh, ov := leaveDir, leaveStatePath, leavePlayAudio, leaveOpen, leaveSay, leaveErr, leaveGOOS, leaveHasVLC, leaveVLC
	leaveDir = func() string { return filepath.Join(d, "media") }
	leaveStatePath = func() string { return filepath.Join(d, "state.json") }
	var cs []string
	buf := &bytes.Buffer{}
	leavePlayAudio = func(f string) error { cs = append(cs, "audio:"+filepath.Base(f)); return nil }
	leaveOpen = func(f string) error { cs = append(cs, "open:"+f); return nil }
	leaveSay = func(l string) error { cs = append(cs, "say"); return nil }
	leaveErr = buf
	leaveGOOS, leaveHasVLC = "linux", func() bool { return false } // nothing real is launched
	leaveVLC = func(string) error { return errors.New("VLC must not run in tests") }
	t.Cleanup(func() {
		leaveDir, leaveStatePath, leavePlayAudio, leaveOpen, leaveSay, leaveErr = oldDir, oldState, oa, oo, os_, oe
		leaveGOOS, leaveHasVLC, leaveVLC = og, oh, ov
	})
	return &cs, buf
}

func putMedia(t *testing.T, names ...string) {
	t.Helper()
	os.MkdirAll(leaveDir(), 0o755)
	for _, n := range names {
		os.WriteFile(filepath.Join(leaveDir(), n), []byte("x"), 0o644)
	}
}

func TestLeaveURL(t *testing.T) {
	u := leaveURL("cover", "a b & c=d é", "/x y/man.mov", true)
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "mwkanban" || p.Host != "leave" {
		t.Fatalf("%s %v", u, err)
	}
	q := p.Query()
	if q.Get("mode") != "cover" || q.Get("text") != "a b & c=d é" || q.Get("media") != "/x y/man.mov" || q.Get("lock") != "1" {
		t.Fatalf("%s", u)
	}
	if strings.ContainsAny(strings.SplitN(u, "?", 2)[1], " é") || !strings.Contains(u, "text=a+b+%26+c%3Dd+%C3%A9") {
		t.Fatalf("not encoded: %s", u)
	}
	if e := leaveURL("text", "x", "", false); !strings.Contains(e, "media=&") || !strings.Contains(e, "lock=0") {
		t.Fatalf("%s", e)
	}
}

func TestLeaveCueModes(t *testing.T) {
	calls, buf := leaveEnv(t)
	zero := func(int) int { return 0 }
	s := leaveSettings{Mode: "audio", Pick: "random"}
	if m := leaveCue(s, "audio", zero); m != "say" || strings.Join(*calls, ",") != "say" || !strings.Contains(buf.String(), "mw leave import") {
		t.Fatalf("audio, no media: %s %v %q", m, *calls, buf.String())
	}
	putMedia(t, "man.mov", "man.m4a", "woman.mov", "woman.m4a")
	*calls = nil
	leaveCue(leaveSettings{Pick: "woman"}, "audio", zero)
	if (*calls)[0] != "audio:woman.m4a" {
		t.Fatalf("%v", *calls)
	}
	*calls = nil
	leaveCue(leaveSettings{Pick: "random"}, "video", zero)
	if len(*calls) != 1 || !strings.HasSuffix((*calls)[0], "man.mov") || !strings.HasPrefix((*calls)[0], "open:") {
		t.Fatalf("video: %v", *calls)
	}
	*calls = nil
	leaveCue(leaveSettings{Pick: "child"}, "video", zero) // missing: say
	if strings.Join(*calls, ",") != "say" {
		t.Fatalf("video no media: %v", *calls)
	}
	*calls = nil
	buf.Reset()
	if m := leaveCue(s, "text", zero); m != "text" || len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "open:mwkanban://leave?") || !strings.Contains((*calls)[0], "mode=text") || buf.Len() != 0 {
		t.Fatalf("text: %s %v %q", m, *calls, buf.String())
	}
	*calls = nil
	leaveCue(leaveSettings{Pick: "man", Lock: true}, "cover", zero)
	p, _ := url.Parse(strings.TrimPrefix((*calls)[0], "open:"))
	q := p.Query()
	if q.Get("mode") != "cover" || q.Get("lock") != "1" || !strings.HasSuffix(q.Get("media"), "man.mov") || q.Get("text") != leaveLines[0] {
		t.Fatalf("cover: %v", *calls)
	}
	leaveOpen = func(string) error { return errors.New("no handler") }
	*calls = nil
	buf.Reset()
	if m := leaveCue(s, "text", zero); m != "say" || strings.Join(*calls, ",") != "say" || !strings.Contains(buf.String(), "-----") {
		t.Fatalf("fallback: %s %v %q", m, *calls, buf.String())
	}
}

func leaveFill(t *testing.T, n int, prefix string) {
	t.Helper()
	for i := 0; i < n; i++ {
		runAll(t, []string{"add", "task", prefix, "--status", "ready", "--acceptance", "ok", "--cost", "10"})
	}
}

func leaveAudioCalls(calls []string) int {
	c := 0
	for _, x := range calls {
		if strings.HasPrefix(x, "audio:") {
			c++
		}
	}
	return c
}

func TestLeaveFiresOnceThroughCommands(t *testing.T) {
	inTempDir(t)
	calls, _ := leaveEnv(t)
	putMedia(t, "man.mov", "man.m4a")
	t.Setenv("MW_FANFARE_PLAYER", "/usr/bin/true")
	// fanfare is not switched on: the cue gates on leave.mode only
	runAll(t, []string{"init", "L"}, []string{"leave", "set", "min_rows=3", "min_tokens=0", "mode=audio"})
	n := func() int { return leaveAudioCalls(*calls) }
	leaveFill(t, 2, "a")
	if n() != 0 {
		t.Fatal("fired below the threshold")
	}
	leaveFill(t, 1, "c")
	if n() != 1 {
		t.Fatalf("want 1 cue at the threshold, got %d", n())
	}
	leaveFill(t, 1, "d")
	runAll(t, []string{"note", "TSK-001", "hello"})
	if n() != 1 {
		t.Fatalf("fired again without dropping: %d", n())
	}
	runAll(t, []string{"start", "TSK-001"}, []string{"start", "TSK-002"}, []string{"start", "TSK-003"}) // 1 ready left: re-arms
	leaveFill(t, 2, "e")
	if n() != 2 {
		t.Fatalf("want a second cue after refill, got %d", n())
	}
	runAll(t, []string{"leave", "set", "mode=off"})
	runAll(t, []string{"start", "TSK-004"}, []string{"start", "TSK-005"}, []string{"start", "TSK-006"})
	leaveFill(t, 3, "f")
	if n() != 2 {
		t.Fatalf("mode off still fired: %d", n())
	}
}

func TestLeaveTwoWorkspaces(t *testing.T) {
	aFile := inTempDir(t)
	calls, _ := leaveEnv(t)
	putMedia(t, "man.mov", "man.m4a")
	t.Setenv("MW_FANFARE_PLAYER", "/usr/bin/true")
	runAll(t, []string{"init", "A"}, []string{"leave", "set", "min_rows=2", "min_tokens=0"})
	aDir := filepath.Dir(aFile)
	bDir := t.TempDir()
	if err := os.Chdir(bDir); err != nil {
		t.Fatal(err)
	}
	runAll(t, []string{"init", "B"})
	for i := 0; i < 3; i++ { // alternate writes; each board fills once and stays filled
		os.Chdir(aDir)
		leaveFill(t, 1, "x")
		os.Chdir(bDir)
		leaveFill(t, 1, "y")
	}
	os.Chdir(aDir)
	runAll(t, []string{"note", "TSK-001", "n"})
	os.Chdir(bDir)
	runAll(t, []string{"note", "TSK-001", "n"})
	os.Chdir(aDir)
	runAll(t, []string{"note", "TSK-001", "n"})
	if got := leaveAudioCalls(*calls); got != 2 {
		t.Fatalf("want exactly one cue per workspace (2), got %d: %v", got, *calls)
	}
}

func TestLeaveStateCorruptAndAtomic(t *testing.T) {
	leaveEnv(t)
	p := leaveStatePath()
	os.WriteFile(p, []byte("{not json"), 0o600)
	if st := readLeaveState(); len(st.Fired) != 0 {
		t.Fatal("corrupt state must read as armed")
	}
	writeLeaveState(leaveState{Fired: map[string]bool{"/b": true}})
	if st := readLeaveState(); !st.Fired["/b"] {
		t.Fatal("rewrite failed")
	}
	if es, _ := os.ReadDir(filepath.Dir(p)); len(es) != 1 {
		t.Fatalf("temp file left behind: %v", es)
	}
}

func TestLeaveSettingsAndStatus(t *testing.T) {
	inTempDir(t)
	leaveEnv(t)
	runAll(t, []string{"init", "S"}, []string{"leave", "set", "pick=child", "lock=on", "min_tokens=2500000"})
	s := userLeaveSettings()
	if s.Pick != "child" || !s.Lock || s.MinToks != 2500000 || s.Mode != "audio" || s.MinRows != 6 {
		t.Fatalf("%+v", s)
	}
	wantErr(t, "leave.mode", "leave", "set", "mode=loud")
	out := captureOutput(t, func() { runAll(t, []string{"leave", "status"}) })
	if !strings.Contains(out, "pick: child") || !strings.Contains(out, "armed: true") {
		t.Fatalf("status: %s", out)
	}
}

func TestLeaveImport(t *testing.T) {
	leaveEnv(t)
	src := t.TempDir()
	for _, n := range []string{"b.mov", "a.mov", "c.mp4"} {
		os.WriteFile(filepath.Join(src, n), []byte("v"), 0o644)
	}
	var cmds []string
	old := leaveExtract
	leaveExtract = func(in, out string) error { // the import extracts under temporary ".NAME.new" names
		un := func(p string) string {
			return strings.Replace(strings.TrimPrefix(filepath.Base(p), "."), ".new", "", 1)
		}
		cmds = append(cmds, un(in)+">"+un(out))
		return os.WriteFile(out, []byte("a"), 0o644)
	}
	defer func() { leaveExtract = old }()
	var b bytes.Buffer
	if err := leaveImport(src, nil, &b); err != nil {
		t.Fatal(err)
	}
	if strings.Join(cmds, ",") != "man.mov>man.m4a,woman.mov>woman.m4a,child.mp4>child.m4a" {
		t.Fatalf("%v\n%s", cmds, b.String())
	}
	if v, _ := leaveMedia("woman"); v == "" {
		t.Fatal("video not copied")
	}
}

func TestLeaveNow(t *testing.T) {
	calls, _ := leaveEnv(t)
	t.Setenv("MW_USER_CONFIG", filepath.Join(t.TempDir(), "mw-user.json"))
	putMedia(t, "man.m4a")
	runAll(t, []string{"user", "set", "leave.mode=audio", "leave.pick=man"})
	t0 := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	rnd := func(int) int { return 0 }
	var out bytes.Buffer
	leaveNow("status questions", t0, rnd, &out)
	if len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "audio:") {
		t.Fatalf("first call must cue once: %v %s", *calls, out.String())
	}
	// inside the default 30 minute cooldown: silent
	out.Reset()
	leaveNow("again", t0.Add(29*time.Minute), rnd, &out)
	if len(*calls) != 1 || !strings.Contains(out.String(), "cooldown") {
		t.Fatalf("cooldown: %v %s", *calls, out.String())
	}
	// after it: cues again
	leaveNow("later", t0.Add(30*time.Minute), rnd, &out)
	if len(*calls) != 2 {
		t.Fatalf("after cooldown: %v", *calls)
	}
	// reason, time and outcome are logged to the leave state
	st := readLeaveState()
	if len(st.NowLog) != 3 || st.NowLog[0].Reason != "status questions" || st.NowLog[0].Outcome != "cue" || st.NowLog[1].Outcome != "cooldown" || st.NowLog[0].At != t0.Format(time.RFC3339) {
		t.Fatalf("%+v", st.NowLog)
	}
	// cooldown 0: every call cues
	runAll(t, []string{"user", "set", "leave.now_cooldown=0"})
	leaveNow("a", t0.Add(31*time.Minute), rnd, &out)
	leaveNow("b", t0.Add(31*time.Minute), rnd, &out)
	if len(*calls) != 4 {
		t.Fatalf("no cooldown: %v", *calls)
	}
	// mode off: nothing plays, the call is logged
	runAll(t, []string{"user", "set", "leave.mode=off"})
	out.Reset()
	leaveNow("c", t0.Add(2*time.Hour), rnd, &out)
	if len(*calls) != 4 || !strings.Contains(out.String(), "off") || readLeaveState().NowLog[len(readLeaveState().NowLog)-1].Outcome != "off" {
		t.Fatalf("mode off: %v %s", *calls, out.String())
	}
}

func TestLeaveNowCommandAndKey(t *testing.T) {
	leaveEnv(t)
	t.Setenv("MW_USER_CONFIG", filepath.Join(t.TempDir(), "mw-user.json"))
	runAll(t, []string{"user", "set", "leave.mode=text"})
	captureOutput(t, func() { runAll(t, []string{"leave", "now", "--reason", "x"}) })
	wantErr(t, "usage", "leave", "now", "--bogus")
	wantErr(t, "not valid", "user", "set", "leave.now_cooldown=-1")
	if got := userValue2(t, "leave.now_cooldown"); got != "30" {
		t.Fatalf("default %q", got)
	}
	if st := readLeaveState(); len(st.NowLog) != 1 || st.NowLog[0].Reason != "x" {
		t.Fatalf("%+v", st.NowLog)
	}
}

func userValue2(t *testing.T, key string) string {
	t.Helper()
	c, _, _, _ := readUserConfig()
	v, _ := userValue(c, userKeyByName(key))
	return v
}

func TestMwSkillHasLeaveNowRule(t *testing.T) {
	b, err := os.ReadFile("../../plugins/mw/skills/mw/SKILL.md")
	if err != nil {
		t.Skip("no source tree")
	}
	s := string(b)
	for _, want := range []string{"mw leave now", "Coordinators only", "never while a question", "leave.now_cooldown"} {
		if !strings.Contains(strings.ToLower(s), strings.ToLower(want)) {
			t.Errorf("skill lacks %q", want)
		}
	}
}

func TestLeaveNowClockBackAndQuiet(t *testing.T) {
	calls, _ := leaveEnv(t)
	t.Setenv("MW_USER_CONFIG", filepath.Join(t.TempDir(), "mw-user.json"))
	putMedia(t, "man.m4a")
	runAll(t, []string{"user", "set", "leave.mode=audio", "leave.pick=man"})
	t0 := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	rnd := func(int) int { return 0 }
	var out bytes.Buffer
	leaveNow("a", t0, rnd, &out)
	// the clock stepped back a little: the stored time is in the future, within the cooldown, so it is inside it
	out.Reset()
	leaveNow("b", t0.Add(-10*time.Minute), rnd, &out)
	if len(*calls) != 1 || !strings.Contains(out.String(), "cooldown") {
		t.Fatalf("clock back: %v %s", *calls, out.String())
	}
	// CHR-031: a stored time further ahead than now+cooldown is stale, so the call cues again
	leaveNow("b2", t0.Add(-2*time.Hour), rnd, &out)
	if len(*calls) != 2 {
		t.Fatalf("far-future timestamp must be stale: %v", *calls)
	}
	// quiet hours silence the cue and are logged
	runAll(t, []string{"user", "set", "fanfare.quiet=00:00-23:59", "leave.now_cooldown=0"})
	out.Reset()
	leaveNow("c", t0.Add(3*time.Hour), rnd, &out) // 15:00 UTC, inside 00:00-23:59
	log := readLeaveState().NowLog
	if len(*calls) != 2 || !strings.Contains(out.String(), "quiet") || log[len(log)-1].Outcome != "quiet" {
		t.Fatalf("quiet: %v %s %+v", *calls, out.String(), log)
	}
}

func TestLeaveVideoDarwinChain(t *testing.T) {
	calls, buf := leaveEnv(t)
	putMedia(t, "man.mov", "man.m4a")
	s := leaveSettings{Pick: "man"}
	zero := func(int) int { return 0 }
	leaveGOOS = "darwin"
	leaveVLC = func(f string) error { *calls = append(*calls, "vlc:"+filepath.Base(f)); return nil }

	leaveHasVLC = func() bool { return true }
	if m := leaveCue(s, "video", zero); m != "video" || strings.Join(*calls, ",") != "vlc:man.mov" {
		t.Fatalf("vlc present: %s %v", m, *calls)
	}

	// No VLC: page written, opened, soundtrack played.
	*calls = nil
	leaveHasVLC = func() bool { return false }
	page := filepath.Join(leaveDir(), "leave-play.html")
	if m := leaveCue(s, "video", zero); m != "video" || strings.Join(*calls, ",") != "open:"+page+",audio:man.m4a" {
		t.Fatalf("no vlc: %s %v", m, *calls)
	}
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"autoplay", "muted", "background:#000", `src="` + (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(leaveDir(), "man.mov"))}).String() + `"`} {
		if !strings.Contains(string(b), w) {
			t.Fatalf("page lacks %q: %s", w, b)
		}
	}

	// VLC installed but its launch fails: noted, nothing else plays (it may have started).
	*calls = nil
	buf.Reset()
	leaveHasVLC = func() bool { return true }
	leaveVLC = func(string) error { return errors.New("launch failed") }
	if m := leaveCue(s, "video", zero); m != "video" || len(*calls) != 0 || !strings.Contains(buf.String(), "launch failed") {
		t.Fatalf("vlc fails: %s %v %q", m, *calls, buf.String())
	}

	// Soundtrack missing: the page still opens.
	*calls = nil
	leaveHasVLC = func() bool { return false }
	os.Remove(filepath.Join(leaveDir(), "man.m4a"))
	if m := leaveCue(s, "video", zero); m != "video" || strings.Join(*calls, ",") != "open:"+page {
		t.Fatalf("no audio: %s %v", m, *calls)
	}

	// open fails: noted, not spoken (ambiguous).
	*calls = nil
	buf.Reset()
	leaveOpen = func(string) error { return errors.New("no handler") }
	if m := leaveCue(s, "video", zero); m != "video" || len(*calls) != 0 || !strings.Contains(buf.String(), "no handler") {
		t.Fatalf("open fails: %s %v %q", m, *calls, buf.String())
	}

	// The page cannot be written: say.
	*calls = nil
	os.Remove(page)
	os.Mkdir(page, 0o755)
	if m := leaveCue(s, "video", zero); m != "say" || strings.Join(*calls, ",") != "say" {
		t.Fatalf("page unwritable: %s %v", m, *calls)
	}
}

// A VLC cue goes through fanfare's player record: a newer cue stops the previous one, mw fanfare stop stops it.
func TestLeaveVLCSingleRecordedPlayer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	real := leaveVLC // before leaveEnv stubs it
	oldBin := leaveVLCBin
	leaveEnv(t)
	t.Cleanup(func() { leaveVLCBin = oldBin })
	bin := filepath.Join(t.TempDir(), "VLC")
	os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	leaveVLCBin = func() string { return bin }
	os.MkdirAll(leaveDir(), 0o755)
	t.Cleanup(func() { stopPlayers(leaveDir()) })
	if err := real("x.mov"); err != nil {
		t.Fatal(err)
	}
	first := readPlayers(leaveDir())
	if len(first) != 1 {
		t.Fatalf("records: %v", first)
	}
	if err := real("y.mov"); err != nil {
		t.Fatal(err)
	}
	second := readPlayers(leaveDir())
	if len(second) != 1 || second[0].PID == first[0].PID {
		t.Fatalf("second cue must replace the first: %v %v", first, second)
	}
	time.Sleep(300 * time.Millisecond)
	// killed (a zombie child of the test process counts as gone)
	if st, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(first[0].PID)).Output(); len(st) > 0 && st[0] != 'Z' {
		t.Fatalf("first VLC still running: %q", st)
	}
	inTempDir(t)
	// the real command path: a fanfare player in the fanfare dir and the leave cue's player are both stopped
	fdir := filepath.Join(t.TempDir(), "songs")
	os.MkdirAll(fdir, 0o755)
	t.Setenv("MW_FANFARE_PLAYER", bin)
	if err := playFile(fdir, "/x/f.mp3", 5, 1); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopPlayers(fdir) })
	runAll(t, []string{"init", "Ws"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"}, []string{"fanfare", "set", "dir=" + fdir})
	st := captureOutput(t, func() { runAll(t, []string{"fanfare", "--json"}) })
	if !strings.Contains(st, `"playing": 2`) && !strings.Contains(st, `"playing":2`) {
		t.Fatalf("playing count must cover both dirs: %s", st)
	}
	got := captureOutput(t, func() { runAll(t, []string{"fanfare", "stop"}) })
	if !strings.Contains(got, "stopped 2 player(s)") {
		t.Fatalf("fanfare stop: %q", got)
	}
	if len(readPlayers(fdir)) != 0 || len(readPlayers(leaveDir())) != 0 {
		t.Fatal("records kept")
	}
}

func TestLeavePageEscapes(t *testing.T) {
	p := leavePage(`/tmp/a b/"x"&<y>.mov`)
	if strings.Contains(p, `"x"`) || strings.Contains(p, "<y>") || !strings.Contains(p, "a%20b") || !strings.Contains(p, "&amp;") {
		t.Fatal(p)
	}
}

func TestLeaveVideoNonDarwinSkipsVLC(t *testing.T) {
	calls, _ := leaveEnv(t)
	putMedia(t, "man.mov", "man.m4a")
	leaveHasVLC = func() bool { t.Fatal("VLC probed off macOS"); return true }
	for _, g := range []string{"linux", "windows"} {
		*calls = nil
		leaveGOOS = g
		if m := leaveCue(leaveSettings{Pick: "man"}, "video", func(int) int { return 0 }); m != "video" || len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "open:") {
			t.Fatalf("%s: %s %v", g, m, *calls)
		}
	}
}
