package mw

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	oldDir, oldState, oa, ov, oc, oi, oe := leaveDir, leaveStatePath, leavePlayAudio, leaveOpenVideo, leaveStartCover, leaveAppInstalled, leaveErr
	leaveDir = func() string { return filepath.Join(d, "media") }
	leaveStatePath = func() string { return filepath.Join(d, "state.json") }
	var cs []string
	buf := &bytes.Buffer{}
	leavePlayAudio = func(f string) error { cs = append(cs, "audio:"+filepath.Base(f)); return nil }
	leaveOpenVideo = func(f string) error { cs = append(cs, "video:"+filepath.Base(f)); return nil }
	leaveStartCover = func(a []string) error { cs = append(cs, "cover:"+strings.Join(a[:3], " ")); return nil }
	leaveAppInstalled = func() bool { return false }
	leaveErr = buf
	t.Cleanup(func() {
		leaveDir, leaveStatePath, leavePlayAudio, leaveOpenVideo, leaveStartCover, leaveAppInstalled, leaveErr = oldDir, oldState, oa, ov, oc, oi, oe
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

func TestLeaveCueModes(t *testing.T) {
	calls, buf := leaveEnv(t)
	zero := func(int) int { return 0 }
	s := leaveSettings{Mode: "audio", Pick: "random"}
	if m := leaveCue(s, "audio", zero); m != "text" || !strings.Contains(buf.String(), "mw leave import") || len(*calls) != 0 {
		t.Fatalf("no media must fall back to text with a hint: %s %v %q", m, *calls, buf.String())
	}
	putMedia(t, "man.mov", "man.m4a", "woman.mov", "woman.m4a")
	buf.Reset()
	leaveCue(leaveSettings{Pick: "woman"}, "audio", zero)
	leaveCue(leaveSettings{Pick: "random"}, "video", zero)
	leaveCue(leaveSettings{Pick: "child"}, "audio", zero) // child missing: text fallback
	if strings.Join(*calls, ",") != "audio:woman.m4a,video:man.mov" {
		t.Fatalf("calls %v", *calls)
	}
	buf.Reset()
	leaveCue(s, "text", zero)
	if !strings.Contains(buf.String(), "-----") || !strings.Contains(buf.String(), "see you later") {
		t.Fatalf("text: %q", buf.String())
	}
	*calls = nil
	if m := leaveCue(leaveSettings{Pick: "man"}, "cover", zero); m != "audio+text" || len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "audio:") {
		t.Fatalf("cover without app: %s %v", m, *calls)
	}
	*calls = nil
	leaveAppInstalled = func() bool { return true }
	leaveCue(leaveSettings{Pick: "man", Lock: true}, "cover", zero)
	if len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "cover:--leave-cover --leave-media ") {
		t.Fatalf("cover: %v", *calls)
	}
}

func TestLeaveFiresOnceThroughCommands(t *testing.T) {
	inTempDir(t)
	calls, _ := leaveEnv(t)
	putMedia(t, "man.mov", "man.m4a")
	t.Setenv("MW_FANFARE_PLAYER", "/usr/bin/true")
	runAll(t, []string{"init", "L"}, []string{"fanfare", "on"}, []string{"leave", "set", "min_rows=3", "min_tokens=0", "mode=audio"})
	add := func(title string) {
		runAll(t, []string{"add", "task", title, "--status", "ready", "--acceptance", "done when ok", "--cost", "10"})
	}
	n := func() int {
		c := 0
		for _, x := range *calls {
			if strings.HasPrefix(x, "audio:") {
				c++
			}
		}
		return c
	}
	add("a")
	add("b")
	if n() != 0 {
		t.Fatal("fired below the threshold")
	}
	add("c")
	if n() != 1 {
		t.Fatalf("want 1 cue at the threshold, got %d", n())
	}
	add("d")
	runAll(t, []string{"note", "TSK-001", "hello"})
	if n() != 1 {
		t.Fatalf("fired again without dropping: %d", n())
	}
	runAll(t, []string{"start", "TSK-001"}, []string{"start", "TSK-002"}) // 2 ready left: re-arms
	if n() != 1 {
		t.Fatalf("fired on drop: %d", n())
	}
	add("e")
	if n() != 2 {
		t.Fatalf("want a second cue after refill, got %d", n())
	}
	runAll(t, []string{"leave", "set", "mode=off"})
	runAll(t, []string{"start", "TSK-003"}, []string{"start", "TSK-004"}, []string{"start", "TSK-005"})
	add("f")
	add("g")
	add("h")
	if n() != 2 {
		t.Fatalf("mode off still fired: %d", n())
	}
}

func TestLeaveSettingsAndStatus(t *testing.T) {
	inTempDir(t)
	leaveEnv(t)
	runAll(t, []string{"leave", "set", "pick=child", "lock=on", "min_tokens=2500000"})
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
	leaveExtract = func(in, out string) error { cmds = append(cmds, filepath.Base(in)+">"+filepath.Base(out)); return nil }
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
