package mw

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func notesServer(t *testing.T) {
	t.Helper()
	old := notesAPI
	t.Cleanup(func() { notesAPI = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[
{"tag_name":"v0.3.29","body":"---\nversion: 0.3.29\n---\n\nNotes 29\n"},
{"tag_name":"v0.3.27","body":"Notes 27"},
{"tag_name":"v0.3.28","body":"Notes 28"},
{"tag_name":"v0.3.26","body":"Notes 26"},
{"tag_name":"v0.3.30","body":"Notes 30"}]`))
	}))
	t.Cleanup(srv.Close)
	notesAPI = srv.URL
}

func TestUpdateNotesRangeGolden(t *testing.T) {
	notesServer(t)
	got := out(t, "update", "--notes", "0.3.27..0.3.29")
	want := "## 0.3.27\n\nNotes 27\n\n## 0.3.28\n\nNotes 28\n\n## 0.3.29\n\nNotes 29\n\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if got := out(t, "update", "--notes", "v0.3.30"); got != "## 0.3.30\n\nNotes 30\n\n" {
		t.Fatalf("single: %q", got)
	}
	// default range: newer than the installed version
	old := version
	version = "0.3.28"
	t.Cleanup(func() { version = old })
	if got := out(t, "update", "--notes"); got != "## 0.3.29\n\nNotes 29\n\n## 0.3.30\n\nNotes 30\n\n" {
		t.Fatalf("default: %q", got)
	}
	wantErr(t, "no release notes", "update", "--notes", "0.1.0..0.1.2")
}

func TestHelpAgentsMatchesSkill(t *testing.T) {
	got := out(t, "help", "agents")
	if got != agentsHelp || !strings.Contains(got, "## Fire events") {
		t.Fatalf("help agents differs from the embedded text")
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "plugins", "mw", "skills", "mw", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i, j := strings.Index(s, "<!-- mw-help-agents:begin -->\n"), strings.Index(s, "\n<!-- mw-help-agents:end -->")
	if i < 0 || j < i {
		t.Fatal("skill lacks the mw-help-agents block")
	}
	block := s[i+len("<!-- mw-help-agents:begin -->\n") : j]
	if strings.TrimSpace(block) != strings.TrimSpace(agentsHelp) {
		t.Fatal("the mw skill's agent block differs from `mw help agents`; copy internal/mw/agents.md into it")
	}
	for _, k := range []string{"fanfare.schedule", "fanfare.custom", "fanfare.lunch", "--exit-code"} {
		if !strings.Contains(agentsHelp, k) {
			t.Errorf("help agents lacks %s", k)
		}
	}
}

func TestCheckReleaseTemplate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	board := filepath.Join(dir, ".miniwaves.json")
	os.WriteFile(board, []byte(`{"items":[{"id":"STR-001"}]}`), 0o644)
	os.MkdirAll(filepath.Join(dir, ".miniwaves"), 0o755)
	os.WriteFile(filepath.Join(dir, ".miniwaves", "other.json"), []byte(`{"id":"CHR-009"}`), 0o644)
	script, _ := filepath.Abs(filepath.Join("..", "..", "scripts", "check-release.sh"))
	fm := func(v string) string {
		return "---\nversion: " + v + "\ndate: 2026-12-11\nbuild: b\ntested: [ok]\nitems: [STR-001, CHR-009, OTH-777]\n---\n\n"
	}
	good := "## Restart needed?\nNo.\n\n## Defaults after upgrading\nNone.\n\n## Side effects\nNone.\n\n## Features by audience\n\n### Coordinator\n- x. Example: `mw board -A`\n\n### Worker\n- y. Example: `mw next -j`\n\n### Human\n- z. Example: `mw update --notes`\n"
	run := func(name, text string, env ...string) (string, error) {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o644)
		c := exec.Command("sh", script, p, board)
		c.Env = append(os.Environ(), env...)
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if o, err := run("0.3.30.md", fm("0.3.30")+good); err != nil {
		t.Fatalf("good release refused: %v %s", err, o) // OTH-777 on another board is only a note
	} else if !strings.Contains(o, "note: OTH-777") {
		t.Fatalf("no note: %s", o)
	}
	if o, err := run("0.3.30.md", fm("0.3.30")+good, "CHECK_RELEASE_STRICT=1"); err == nil || !strings.Contains(o, "item not in board: OTH-777") {
		t.Fatalf("strict: %v %s", err, o)
	}
	if o, err := run("0.3.31.md", fm("0.3.31")+strings.Replace(good, "## Side effects\nNone.\n\n", "", 1)); err == nil || !strings.Contains(o, "missing section: ## Side effects") {
		t.Fatalf("missing section: %v %s", err, o)
	}
	if o, err := run("0.3.31.md", fm("0.3.31")+strings.Replace(good, "`mw next -j`", "nothing", 1)); err == nil || !strings.Contains(o, "under: ### Worker") {
		t.Fatalf("no example: %v %s", err, o)
	}
	if o, err := run("0.3.29.md", fm("0.3.29")+"old style notes\n"); err != nil {
		t.Fatalf("old releases need no template: %v %s", err, o)
	}
}

func sat(t *testing.T, region string, kv ...string) {
	t.Helper()
	hoursEnv(t, region)
	if len(kv) > 0 {
		runAll(t, append([]string{"user", "set"}, kv...))
	}
}

func TestScheduleModes(t *testing.T) {
	sat(t, "RO", "fanfare.schedule=work-hours", "fanfare.hours=Mon-Fri 09:00-17:00")
	if silentReason(hat(11, 10, 0)) != "" || silentReason(hat(11, 18, 0)) == "" || silentReason(hat(12, 10, 0)) == "" {
		t.Fatal("work-hours")
	}
	sat(t, "RO", "fanfare.schedule=do-not-disturb", "fanfare.hours=Mon-Fri 09:00-17:00")
	if silentReason(hat(11, 3, 0)) == "" || silentReason(hat(11, 23, 0)) == "" { // default quiet 22:00-08:00
		t.Fatal("dnd quiet by default")
	}
	if silentReason(hat(11, 12, 30)) != "" || silentReason(hat(12, 12, 0)) != "" { // hours and lunch ignored
		t.Fatal("dnd allows outside quiet")
	}
	sat(t, "RO", "fanfare.schedule=do-not-disturb", "fanfare.quiet=Mon-Fri 22:00-08:00; Sat,Sun")
	if silentReason(hat(12, 15, 0)) == "" || silentReason(hat(13, 15, 0)) == "" || silentReason(hat(11, 15, 0)) != "" || silentReason(hat(11, 23, 0)) == "" {
		t.Fatal("quiet with days")
	}
	sat(t, "RO", "fanfare.schedule=always", "fanfare.hours=never", "fanfare.quiet=00:00-23:59")
	if silentReason(hat(13, 3, 0)) != "" {
		t.Fatal("always")
	}
}

func TestScheduleBackwardCompat(t *testing.T) {
	sat(t, "RO", "fanfare.quiet=12:00-13:00") // explicit quiet, no schedule
	if scheduleMode() != "do-not-disturb" {
		t.Fatalf("mode %s", scheduleMode())
	}
	if silentReason(hat(13, 3, 0)) != "" || silentReason(hat(11, 12, 30)) == "" { // Sunday 03:00 allowed under dnd
		t.Fatal("compat")
	}
	sat(t, "RO", "fanfare.quiet=12:00-13:00", "fanfare.schedule=work-hours")
	if scheduleMode() != "work-hours" {
		t.Fatal("explicit schedule wins")
	}
	sat(t, "RO")
	if scheduleMode() != "work-hours" {
		t.Fatal("default")
	}
}

func TestScheduleCustom(t *testing.T) {
	sat(t, "RO", "fanfare.schedule=custom", "fanfare.custom=allow Mon-Fri 09:00-17:00; allow Sat 10:00-12:00; quiet Mon-Fri 12:00-13:00")
	cases := []struct {
		t    time.Time
		want bool
	}{
		{hat(11, 10, 0), true}, {hat(11, 12, 30), false}, {hat(11, 13, 0), true}, {hat(11, 18, 0), false},
		{hat(12, 11, 0), true}, {hat(12, 13, 0), false}, {hat(13, 11, 0), false},
	}
	for _, c := range cases {
		if got := silentReason(c.t) == ""; got != c.want {
			t.Errorf("%s: allowed %v want %v", c.t.Format("Mon 15:04"), got, c.want)
		}
	}
	sat(t, "RO", "fanfare.schedule=custom", "fanfare.custom=quiet Mon-Fri 12:00-13:00") // quiet only: all else allowed
	if silentReason(hat(11, 12, 30)) == "" || silentReason(hat(11, 3, 0)) != "" || silentReason(hat(13, 12, 30)) != "" {
		t.Fatal("quiet only")
	}
	sat(t, "RO", "fanfare.schedule=custom", "fanfare.custom=allow Sat 22:00-02:00") // midnight crossing
	if silentReason(hat(12, 23, 0)) != "" || silentReason(hat(13, 1, 0)) != "" || silentReason(hat(13, 3, 0)) == "" {
		t.Fatal("midnight")
	}
	wantErr(t, "not valid", "user", "set", "fanfare.custom=allow banana")
	// a hand-edited invalid spec plays nothing (never falls back to always-on)
	updateUserConfigForTest(t, "fanfare.custom", "allow banana")
	if r := silentReason(hat(11, 10, 0)); !strings.Contains(r, "invalid fanfare.custom") {
		t.Fatalf("%q", r)
	}
	updateUserConfigForTest(t, "fanfare.custom", "")
	if r := silentReason(hat(11, 10, 0)); r == "" {
		t.Fatal("empty custom must play nothing")
	}
}

func TestScheduleLunch(t *testing.T) {
	sat(t, "RO", "fanfare.hours=always")
	if r := silentReason(hat(11, 12, 30)); !strings.Contains(r, "lunch") { // Friday
		t.Fatalf("workday lunch: %q", r)
	}
	if silentReason(hat(12, 12, 30)) != "" { // Saturday: not a workday, hours=always
		t.Fatal("weekend unaffected")
	}
	if silentReason(hat(11, 13, 0)) != "" || silentReason(hat(11, 11, 59)) != "" {
		t.Fatal("edges")
	}
	runAll(t, []string{"user", "set", "fanfare.lunch=off"})
	if silentReason(hat(11, 12, 30)) != "" {
		t.Fatal("off")
	}
	runAll(t, []string{"user", "set", "fanfare.lunch=14:00-16:00"})
	if silentReason(hat(11, 12, 30)) != "" || silentReason(hat(11, 15, 0)) == "" {
		t.Fatal("custom lunch")
	}
	wantErr(t, "not valid", "user", "set", "fanfare.lunch=noonish")
	updateUserConfigForTest(t, "fanfare.lunch", "noonish") // invalid: warn, use the default
	if silentReason(hat(11, 12, 30)) == "" {
		t.Fatal("invalid lunch must use the default")
	}
	sat(t, "RO", "fanfare.schedule=do-not-disturb", "fanfare.quiet=never")
	if silentReason(hat(11, 12, 30)) != "" {
		t.Fatal("dnd ignores lunch")
	}
}

func TestWeekendTable(t *testing.T) {
	if got := daysLabel(workdaysOf("SA")); got != "Sun-Thu" {
		t.Fatalf("SA %s", got)
	}
	if got := daysLabel(workdaysOf("UG")); got != "Mon-Sat" {
		t.Fatalf("UG %s", got)
	}
	for _, r := range []string{"MV", "NP"} { // not in CLDR 48: Sat-Sun
		if got := daysLabel(workdaysOf(r)); got != "Mon-Fri" {
			t.Fatalf("%s %s", r, got)
		}
	}
}

func TestLocaleRegionPosixAndCache(t *testing.T) {
	old := osLocaleFn
	osLocaleFn = func() string { return "" }
	t.Cleanup(func() { osLocaleFn = old })
	t.Setenv("LC_TIME", "en_HU")
	t.Setenv("LANG", "en_HU")
	t.Setenv("LC_ALL", "C")
	if got := lookupRegion(); got != "" {
		t.Fatalf("LC_ALL=C must stop the search: %q", got)
	}
	t.Setenv("LC_ALL", "")
	if got := lookupRegion(); got != "HU" {
		t.Fatalf("%q", got)
	}
}

// The wave-close, finale and task-beep path gates on fanfare.hours through the injectable clock.
func TestPendingFanfareHonoursHours(t *testing.T) {
	dir, log := imFixture(t)
	hoursEnv(t, "RO")
	runAll(t, []string{"user", "set", "fanfare.hours=workdays 08:00-18:00"})
	w := evWorkspace(dir)
	old := nowFunc
	t.Cleanup(func() { nowFunc = old })
	nowFunc = func() time.Time { return hat(13, 12, 0) } // Sunday noon
	fanfarePending = &fanfareEvent{"milestone"}
	playPendingFanfare(filepath.Join(t.TempDir(), ".miniwaves.json"), w)
	time.Sleep(300 * time.Millisecond)
	if b, _ := os.ReadFile(log); len(b) != 0 {
		t.Fatalf("played on Sunday: %q", b)
	}
	nowFunc = func() time.Time { return hat(14, 10, 0) } // Monday morning
	fanfarePending = &fanfareEvent{"milestone"}
	playPendingFanfare(filepath.Join(t.TempDir(), ".miniwaves.json"), w)
	plays(t, log, 1)
}

// The leave cue after a board change gates on fanfare.hours through the injectable clock.
func TestLeaveCueHonoursHours(t *testing.T) {
	for _, c := range []struct {
		name string
		now  time.Time
		want int
	}{{"sunday", hat(13, 12, 0), 0}, {"monday", hat(14, 10, 0), 1}} {
		t.Run(c.name, func(t *testing.T) {
			inTempDir(t)
			calls, _ := leaveEnv(t)
			putMedia(t, "man.mov", "man.m4a")
			t.Setenv("MW_FANFARE_PLAYER", "/usr/bin/true")
			hoursEnv(t, "RO")
			old := nowFunc
			t.Cleanup(func() { nowFunc = old })
			nowFunc = func() time.Time { return c.now }
			runAll(t, []string{"init", "L"}, []string{"leave", "set", "min_rows=3", "min_tokens=0", "mode=audio"})
			leaveFill(t, 3, "a")
			if n := leaveAudioCalls(*calls); n != c.want {
				t.Fatalf("%s: %d cues, want %d", c.name, n, c.want)
			}
		})
	}
}

func TestRegionDefaults(t *testing.T) {
	cases := []struct {
		region, hours, lunch string
	}{
		{"HU", "workdays 09:00-17:00", "off"}, // works through lunch
		{"ES", "workdays 09:00-18:00", "14:00-16:00"},
		{"CN", "workdays 09:00-18:00", "12:00-13:30"},
		{"US", "workdays 09:00-17:00", "12:00-13:00"}, // lunch time unknown: global default
		{"RO", "workdays 08:00-18:00", "12:00-13:00"}, // no data
		{"ZZ", "workdays 08:00-18:00", "12:00-13:00"}, // unknown region
		{"AT", "workdays 08:00-18:00", "12:00-13:00"}, // low confidence: not used
	}
	for _, c := range cases {
		hoursEnv(t, c.region)
		if spec, user := hoursSettingSpec(); spec != c.hours || user {
			t.Errorf("%s hours %q %v want %q", c.region, spec, user, c.hours)
		}
		if got := lunchSetting(); got != c.lunch {
			t.Errorf("%s lunch %q want %q", c.region, got, c.lunch)
		}
	}
	// the Spanish lunch gap is quiet, the Hungarian noon is not
	hoursEnv(t, "ES")
	if silentReason(hat(11, 15, 0)) == "" || silentReason(hat(11, 12, 30)) != "" {
		t.Fatal("ES lunch gap")
	}
	hoursEnv(t, "HU")
	if silentReason(hat(11, 12, 30)) != "" {
		t.Fatal("HU works through lunch")
	}
	if s := scheduleDescribe(); !strings.Contains(s, "work hours: 09:00-17:00 (default for HU)") {
		t.Fatalf("%s", s)
	}
	// explicit settings always win
	runAll(t, []string{"user", "set", "fanfare.hours=workdays 10:00-12:00", "fanfare.lunch=12:30-13:00"})
	if silentReason(hat(11, 9, 30)) == "" || silentReason(hat(11, 11, 0)) != "" || silentReason(hat(11, 12, 45)) == "" {
		t.Fatal("explicit override")
	}
	if s := scheduleDescribe(); strings.Contains(s, "default for") {
		t.Fatalf("explicit hours shown as default: %s", s)
	}
}

// Regenerating the table from the TSV gives no diff.
func TestWorkHoursTableUpToDate(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	script := filepath.Join("..", "..", "scripts", "gen_work_hours.py")
	b, err := exec.Command("python3", "-I", script, "--check").Output()
	if err != nil {
		t.Fatal(err)
	}
	have, _ := os.ReadFile("workhours_gen.go")
	if strings.ReplaceAll(string(have), "\r\n", "\n") != string(b) {
		t.Fatal("internal/mw/workhours_gen.go is stale: run scripts/gen_work_hours.py")
	}
}

func TestCompatNeedsQuietAlone(t *testing.T) {
	sat(t, "RO", "fanfare.hours=Mon-Fri 09:00-17:00", "fanfare.quiet=22:00-07:00") // no schedule: work-hours plus quiet
	if scheduleMode() != "work-hours" {
		t.Fatalf("mode %s", scheduleMode())
	}
	if silentReason(hat(13, 12, 0)) == "" { // Sunday noon: outside the hours
		t.Fatal("Sunday noon must be silent")
	}
	if silentReason(hat(14, 20, 0)) == "" || silentReason(hat(14, 23, 0)) == "" { // Monday evening and quiet night
		t.Fatal("outside hours / inside quiet must be silent")
	}
	if silentReason(hat(14, 10, 0)) != "" {
		t.Fatal("Monday morning plays")
	}
}

func TestInvalidQuietPlaysNothing(t *testing.T) {
	for _, mode := range []string{"fanfare.schedule=do-not-disturb", "fanfare.schedule=work-hours"} {
		sat(t, "RO", mode, "fanfare.hours=always")
		updateUserConfigForTest(t, "fanfare.quiet", "garbage")
		if r := silentReason(hat(14, 3, 0)); !strings.Contains(r, "invalid fanfare.quiet") {
			t.Fatalf("%s: %q", mode, r)
		}
	}
	sat(t, "RO") // compat path
	updateUserConfigForTest(t, "fanfare.quiet", "garbage")
	if silentReason(hat(14, 3, 0)) == "" {
		t.Fatal("compat path plays on an invalid quiet")
	}
}

func TestUserShowsRegionDefaults(t *testing.T) {
	hoursEnv(t, "HU")
	c, _, _, _ := readUserConfig()
	if v, src := userValue(c, userKeyByName("fanfare.hours")); v != "workdays 09:00-17:00" || src != "default for HU" {
		t.Fatalf("%q %q", v, src)
	}
	hoursEnv(t, "RO")
	c, _, _, _ = readUserConfig()
	if v, src := userValue(c, userKeyByName("fanfare.hours")); v != "workdays 08:00-18:00" || src != "default" {
		t.Fatalf("%q %q", v, src)
	}
}

// CHR-033: mw user shows the schedule actually in force for a quiet-only config.
func TestUserShowsDoNotDisturbForQuietOnly(t *testing.T) {
	k := userKeyByName("fanfare.schedule")
	c := UserConfig{Settings: map[string]string{"fanfare.quiet": "22:00-07:00"}}
	if v, _ := userValue(c, k); v != "do-not-disturb" {
		t.Fatalf("quiet only: %q", v)
	}
	c.Settings["fanfare.hours"] = "Mon-Fri 09:00-17:00"
	if v, _ := userValue(c, k); v != "work-hours" {
		t.Fatalf("quiet+hours: %q", v)
	}
	c = UserConfig{Settings: map[string]string{"fanfare.quiet": "22:00-07:00", "fanfare.schedule": "always"}}
	if v, src := userValue(c, k); v != "always" || src != "user" {
		t.Fatalf("explicit: %q %q", v, src)
	}
}

func TestUserScheduleMatchesGate(t *testing.T) {
	k := userKeyByName("fanfare.schedule")
	c := UserConfig{Settings: map[string]string{"fanfare.schedule": "bogus", "fanfare.quiet": "22:00-07:00"}}
	if v, _ := userValue(c, k); v != scheduleModeFrom(c.Settings) || v != "work-hours" {
		t.Fatalf("invalid schedule shows %q", v)
	}
}
