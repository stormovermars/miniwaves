package mw

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// hoursEnv gives a test the real default (not the TestMain "always"), a fixed region, a fresh user file.
func hoursEnv(t *testing.T, region string) {
	t.Helper()
	userCfgPath(t)
	old, oldRegion, oldLunch := defaultHoursOverride, localeRegion, defaultLunchOverride
	defaultHoursOverride, defaultLunchOverride = "", ""
	localeRegion = func() string { return region }
	t.Cleanup(func() { defaultHoursOverride, localeRegion, defaultLunchOverride = old, oldRegion, oldLunch })
}

// 2026-12-11 is a Friday; 12 Sat, 13 Sun, 14 Mon.
func hat(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.UTC) }

func TestHoursSpecs(t *testing.T) {
	cases := []struct {
		spec, region string
		t            time.Time
		want         bool
	}{
		{"Mon-Fri 09:00-17:00", "RO", hat(11, 12, 0), true},
		{"Mon-Fri 09:00-17:00", "RO", hat(11, 8, 59), false},
		{"Mon-Fri 09:00-17:00", "RO", hat(11, 17, 0), false},
		{"Mon-Fri 09:00-17:00", "RO", hat(12, 12, 0), false}, // Saturday
		{"Mon-Fri 09:00-17:00", "RO", hat(13, 12, 0), false}, // Sunday
		{"Mon-Fri 09:00-17:00", "RO", hat(14, 9, 0), true},
		{"Sat 22:00-02:00", "RO", hat(12, 23, 0), true}, // crosses midnight, Saturday evening
		{"Sat 22:00-02:00", "RO", hat(13, 1, 0), true},  // Sunday early belongs to Saturday
		{"Sat 22:00-02:00", "RO", hat(13, 2, 0), false},
		{"Sat 22:00-02:00", "RO", hat(12, 1, 0), false}, // Friday night is not Saturday
		{"22:00-06:00", "RO", hat(13, 3, 0), true},
		{"Mon,Wed 09:00-17:00", "RO", hat(14, 10, 0), true},
		{"Mon,Wed 09:00-17:00", "RO", hat(11, 10, 0), false},
		{"Mon-Fri 09:00-12:00; Sat 10:00-14:00", "RO", hat(12, 11, 0), true},
		{"Mon-Fri 09:00-12:00; Sat 10:00-14:00", "RO", hat(11, 13, 0), false},
		{"Mon-Fri 09:00-12:00, Sat 10:00-14:00", "RO", hat(12, 13, 59), true},
		{"Mon,Sat 10:00-11:00, Fri 08:00-09:00", "RO", hat(11, 8, 30), true},
		{"always", "RO", hat(13, 3, 0), true},
		{"ALWAYS", "RO", hat(13, 3, 0), true},
		{"never", "RO", hat(11, 12, 0), false},
		{"workdays 08:00-18:00", "RO", hat(11, 12, 0), true},
		{"workdays 08:00-18:00", "SA", hat(11, 12, 0), false}, // Friday is weekend in SA
		{"workdays 08:00-18:00", "SA", hat(13, 12, 0), true},  // Sunday works in SA
		{"workdays 08:00-18:00", "IR", hat(12, 12, 0), true},  // IR: Saturday works
		{"workdays 08:00-18:00", "IR", hat(11, 12, 0), false},
		{"weekend 10:00-12:00", "IL", hat(11, 11, 0), true},
		{"Sun-Thu 09:00-17:00", "RO", hat(13, 10, 0), true},
		{"Sun-Thu 09:00-17:00", "RO", hat(11, 10, 0), false},
	}
	for _, c := range cases {
		h, err := parseHours(c.spec, c.region)
		if err != nil {
			t.Fatalf("%q: %v", c.spec, err)
		}
		if got := h.allows(c.t); got != c.want {
			t.Errorf("%q %s at %s: %v want %v", c.spec, c.region, c.t.Format("Mon 15:04"), got, c.want)
		}
	}
	for _, bad := range []string{"", "junk", "Mon-Fri", "Mon-Fri 25:00-17:00", "Foo 09:00-17:00", "09:00-09:00", "Mon-Fri 9:00-17:00", "Mon,", "09:00-17:00;"} {
		if _, err := parseHours(bad, "RO"); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestRegionWeekends(t *testing.T) {
	cases := map[string]string{"RO": "Mon-Fri", "HU": "Mon-Fri", "SA": "Sun-Thu", "IL": "Sun-Thu", "IR": "Sat-Thu", "": "Mon-Fri", "ZZ": "Mon-Fri", "AF": "Sat-Wed", "IN": "Mon-Sat", "ro": "Mon-Fri"}
	for r, want := range cases {
		if got := daysLabel(workdaysOf(r)); got != want {
			t.Errorf("%q workdays %s want %s", r, got, want)
		}
	}
}

func TestRegionFromLocale(t *testing.T) {
	cases := map[string]string{
		"en_RO": "RO", "hu_HU": "HU", "hu_HU.UTF-8": "HU", "en_RO@calendar=gregorian": "RO", "de_DE.UTF-8@euro": "DE",
		"en-GB": "GB", "zh-Hans-CN": "CN", "ar_SA": "SA", "he_IL.UTF-8": "IL", "C": "", "POSIX": "", "en": "", "": "", "C.UTF-8": "",
		"en_US@rg=huzzzz": "HU", "en_US@rg=sazzzz": "SA", "en-US-u-rg-sazzzz": "SA", "en-US-u-ca-gregory-rg-ilzzzz": "IL", "en_US@rg=zz": "ZZ", "en_US@rg=": "US",
	}
	for in, want := range cases {
		if got := regionFromLocale(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

func TestHoursDefaultAndOverride(t *testing.T) {
	hoursEnv(t, "RO")
	// a fresh HOME gets the default: workdays 08:00-18:00 for the region
	if spec, user := hoursSettingSpec(); spec != "workdays 08:00-18:00" || user {
		t.Fatalf("%q %v", spec, user)
	}
	if !activeHours().allows(hat(11, 8, 0)) || activeHours().allows(hat(11, 18, 0)) || activeHours().allows(hat(12, 12, 0)) || activeHours().allows(hat(11, 7, 59)) {
		t.Fatal("default hours wrong")
	}
	if got := hoursDescribe(); got != "workdays (Mon-Fri for RO) 08:00-18:00" {
		t.Fatal(got)
	}
	localeRegion = func() string { return "SA" }
	if activeHours().allows(hat(11, 12, 0)) || !activeHours().allows(hat(13, 12, 0)) {
		t.Fatal("SA default wrong")
	}
	localeRegion = func() string { return "RO" }
	// an explicit value overrides the default
	runAll(t, []string{"user", "set", "fanfare.hours=Mon-Fri 09:00-17:00"})
	if activeHours().allows(hat(11, 8, 30)) || !activeHours().allows(hat(11, 9, 0)) {
		t.Fatal("explicit hours ignored")
	}
	runAll(t, []string{"init", "Ws"}, []string{"fanfare", "set", "hours=always"})
	if quietNow(hat(13, 3, 0)) {
		t.Fatal("hours=always must allow any time")
	}
	wantErr(t, "not valid", "user", "set", "fanfare.hours=junk")
	wantErr(t, "not valid", "fanfare", "set", "hours=Mon-Fri")
}

func TestHoursInvalidFallsBack(t *testing.T) {
	hoursEnv(t, "RO")
	runAll(t, []string{"user", "set", "fanfare.hours=always"})
	// a hand-edited invalid value: warn and use the default
	updateUserConfigForTest(t, "fanfare.hours", "gibberish")
	if reason := silentReason(hat(13, 12, 0)); !strings.Contains(reason, "fanfare.hours") { // Sunday, default blocks
		t.Fatalf("%q", reason)
	}
	if silentReason(hat(11, 10, 0)) != "" {
		t.Fatal("weekday morning must be allowed by the default")
	}
}

func updateUserConfigForTest(t *testing.T, key, val string) {
	t.Helper()
	p, _ := userConfigPath()
	if err := updateUserConfig(p, func(c *UserConfig) (bool, error) {
		if c.Settings == nil {
			c.Settings = map[string]string{}
		}
		c.Settings[key] = val
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHoursQuietPrecedence(t *testing.T) {
	hoursEnv(t, "RO")
	runAll(t, []string{"user", "set", "fanfare.hours=always", "fanfare.quiet=12:00-13:00"})
	if r := silentReason(hat(11, 12, 30)); !strings.Contains(r, "quiet") {
		t.Fatalf("explicit quiet must win: %q", r)
	}
	if silentReason(hat(11, 14, 0)) != "" {
		t.Fatal("outside quiet and hours=always is allowed")
	}
	runAll(t, []string{"user", "set", "fanfare.hours=Mon-Fri 09:00-17:00"})
	if r := silentReason(hat(11, 12, 30)); !strings.Contains(r, "quiet") {
		t.Fatalf("%q", r)
	}
	if r := silentReason(hat(11, 18, 0)); !strings.Contains(r, "fanfare.hours") {
		t.Fatalf("hours decide outside quiet: %q", r)
	}
	if silentReason(hat(11, 10, 0)) != "" {
		t.Fatal("allowed")
	}
}

func TestHoursGateEventsLeaveAndTest(t *testing.T) {
	hoursEnv(t, "RO")
	dir, log := imFixture(t)
	w := evWorkspace(dir)
	runAll(t, []string{"user", "set", "fanfare.use.needs-you=im"}) // default hours stay in force
	nowFunc = func() time.Time { return hat(13, 12, 0) }           // Sunday
	t.Cleanup(func() { nowFunc = time.Now })
	if r, _ := fireEvent(w, "needs-you", eventFire{}); !strings.Contains(r, "outside fanfare.hours") {
		t.Fatalf("%q", r)
	}
	if r, err := fireEvent(w, "needs-you", eventFire{test: true}); err != nil || !strings.Contains(r, "playing") {
		t.Fatalf("test must ignore hours: %q %v", r, err)
	}
	if ls := plays(t, log, 1); len(ls) != 1 {
		t.Fatalf("%q", ls)
	}
	nowFunc = func() time.Time { return hat(14, 12, 0).Add(time.Hour) }
	if r, err := fireEvent(w, "needs-you", eventFire{}); err != nil || !strings.HasPrefix(r, "playing") {
		t.Fatalf("weekday: %q %v", r, err)
	}
	// leave now honours the hours and logs "quiet"
	var out bytes.Buffer
	rnd := func(int) int { return 0 }
	leaveNow("x", hat(13, 12, 0), rnd, &out)
	log2 := readLeaveState().NowLog
	if !strings.Contains(out.String(), "outside fanfare.hours") || log2[len(log2)-1].Outcome != "quiet" {
		t.Fatalf("%s %+v", out.String(), log2)
	}
}
