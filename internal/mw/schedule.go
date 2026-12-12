package mw

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// fanfare.schedule picks when sounds may play: work-hours (default), do-not-disturb, always or custom.
const (
	defaultLunch = "12:00-13:00"
	defaultQuiet = "22:00-08:00"
)

var scheduleModes = []string{"work-hours", "do-not-disturb", "always", "custom"}

func explicitSetting(name string) (string, bool) {
	u, _, _, err := readUserConfig()
	if err != nil {
		return "", false
	}
	v, ok := u.Settings[name]
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}

// scheduleMode is the active schedule. Without an explicit fanfare.schedule, an explicit fanfare.quiet (and no
// explicit fanfare.hours or fanfare.lunch) means do-not-disturb (setups from 0.3.28-0.3.30 keep working); otherwise work-hours.
func scheduleMode() string {
	u, _, _, err := readUserConfig()
	if err != nil {
		return "work-hours"
	}
	return scheduleModeFrom(u.Settings)
}

// scheduleModeFrom resolves the schedule from user settings; the gate and mw user both use it.
func scheduleModeFrom(settings map[string]string) string {
	has := func(k string) (string, bool) {
		v := strings.TrimSpace(settings[k])
		return v, v != ""
	}
	sched, hasSched := has("fanfare.schedule")
	if hasSched {
		for _, m := range scheduleModes {
			if sched == m {
				return m
			}
		}
	}
	// compat: an explicit quiet alone (no schedule, no hours, no lunch) is do-not-disturb; with explicit hours it
	// stays work-hours plus quiet on top
	if !hasSched {
		_, q := has("fanfare.quiet")
		_, h := has("fanfare.hours")
		_, l := has("fanfare.lunch")
		if q && !h && !l {
			return "do-not-disturb"
		}
	}
	return "work-hours"
}

func quietSetting() string {
	if v, ok := explicitSetting("fanfare.quiet"); ok {
		return v
	}
	return defaultQuiet
}

// parseLunch reads HH:MM-HH:MM or off ("" and "off": no lunch).
func parseLunch(s string) (from, to int, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "off" {
		return 0, 0, nil
	}
	from, to, err = parseQuiet(s)
	if err == nil && from == to {
		err = fmt.Errorf("empty range")
	}
	if err != nil {
		return 0, 0, fmt.Errorf("%q is not a lunch break: write HH:MM-HH:MM (for example 12:00-13:00) or off", s)
	}
	return from, to, nil
}

var lunchWarned sync.Map

// lunchSetting is the active lunch text; an invalid value warns once and uses the default.
// defaultLunchOverride replaces the default lunch for a user who set nothing; only tests set it (TestMain: off).
var defaultLunchOverride string

// defaultLunchNow is the lunch for a user who set none: the test override, else the region's lunch where known
// ("off" where people work through lunch), else 12:00-13:00.
func defaultLunchNow() string {
	if defaultLunchOverride != "" {
		return defaultLunchOverride
	}
	if _, l, ok := regionDefault(localeRegion()); ok && l != "" {
		return l
	}
	return defaultLunch
}

func lunchSetting() string {
	v, ok := explicitSetting("fanfare.lunch")
	if !ok {
		return defaultLunchNow()
	}
	if _, _, err := parseLunch(v); err != nil {
		if _, seen := lunchWarned.LoadOrStore(v, true); !seen {
			fmt.Fprintln(os.Stderr, "mw: fanfare.lunch:", err, "- using the default", defaultLunchNow())
		}
		return defaultLunchNow()
	}
	return strings.ToLower(v)
}

// lunchNow: t is on a workday (of the user's region) inside the lunch break.
func lunchNow(t time.Time) bool {
	v := lunchSetting()
	if v == "off" {
		return false
	}
	from, to, _ := parseLunch(v)
	work := false
	for _, d := range workdaysOf(localeRegion()) {
		if d == t.Weekday() {
			work = true
		}
	}
	m := t.Hour()*60 + t.Minute()
	in := m >= from && m < to
	if from > to {
		in = m >= from || m < to
	}
	return work && in
}

// customSpec is fanfare.custom: allowed = matches an allow entry and no quiet entry; no allow entries = all but quiet.
type customSpec struct {
	allow, quiet []hoursSpec
	text         []string
}

func parseCustom(spec, region string) (customSpec, error) {
	var c customSpec
	bad := func(why string) (customSpec, error) {
		return c, fmt.Errorf("%q is not valid custom rules (%s): write allow/quiet entries separated by ;, for example \"allow Mon-Fri 09:00-17:00; quiet Mon-Fri 12:00-13:00\"", spec, why)
	}
	if strings.TrimSpace(spec) == "" {
		return bad("empty")
	}
	for _, seg := range strings.Split(spec, ";") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return bad("empty entry")
		}
		kind, rest, _ := strings.Cut(seg, " ")
		kind = strings.ToLower(kind)
		if kind != "allow" && kind != "quiet" {
			return bad("an entry starts with allow or quiet")
		}
		h, err := parseQuietHours(strings.TrimSpace(rest), region)
		if err != nil {
			return bad(err.Error())
		}
		if kind == "allow" {
			c.allow = append(c.allow, h)
		} else {
			c.quiet = append(c.quiet, h)
		}
		c.text = append(c.text, kind+" "+strings.TrimSpace(rest))
	}
	return c, nil
}

func (c customSpec) allows(t time.Time) bool {
	for _, q := range c.quiet {
		if q.allows(t) { // for a quiet entry "matches" means inside it
			return false
		}
	}
	if len(c.allow) == 0 {
		return true
	}
	for _, a := range c.allow {
		if a.allows(t) {
			return true
		}
	}
	return false
}

var customWarned sync.Map

// customReason is "" when fanfare.custom allows t; an invalid or empty spec warns once and plays nothing.
func customReason(t time.Time) string {
	v, _ := explicitSetting("fanfare.custom")
	c, err := parseCustom(v, localeRegion())
	if err != nil {
		if _, seen := customWarned.LoadOrStore(v, true); !seen {
			fmt.Fprintln(os.Stderr, "mw: fanfare.custom:", err, "- nothing plays")
		}
		return "invalid fanfare.custom: nothing plays"
	}
	if !c.allows(t) {
		return "not allowed by fanfare.custom (" + strings.Join(c.text, "; ") + ")"
	}
	return ""
}

// scheduleDescribe is the line mw fanfare and mw fanfare list show: the schedule and its resolved window.
func scheduleDescribe() string {
	switch m := scheduleMode(); m {
	case "always":
		return "schedule: always (no gate)"
	case "do-not-disturb":
		return "schedule: do-not-disturb (any time except fanfare.quiet " + quietSetting() + ")"
	case "custom":
		v, _ := explicitSetting("fanfare.custom")
		c, err := parseCustom(v, localeRegion())
		if err != nil {
			return "schedule: custom, INVALID: " + err.Error() + " (nothing plays)"
		}
		return "schedule: custom (rules: " + strings.Join(c.text, "; ") + ")"
	default:
		l := lunchSetting()
		if l == "off" {
			l = "no lunch break"
		} else {
			l = "lunch " + l + " on workdays is quiet"
		}
		return "schedule: work-hours (" + hoursDescribe() + "; " + l + ")" + workHoursNote()
	}
}

// workHoursNote says "work hours: 09:00-17:00 (default for HU)" when the hours come from the region table.
func workHoursNote() string {
	if _, user := hoursSettingSpec(); user || defaultHoursOverride != "" {
		return ""
	}
	r := strings.ToUpper(localeRegion())
	if w, ok := regionWork[r]; ok {
		return "\nwork hours: " + w.start + "-" + w.end + " (default for " + r + ")"
	}
	return ""
}

var quietWarned sync.Map

// invalidQuiet is "" when fanfare.quiet is unset or valid; a hand-edited invalid value warns once and plays nothing.
func invalidQuiet() string {
	q, ok := explicitSetting("fanfare.quiet")
	if !ok {
		return ""
	}
	if _, err := parseQuietHours(q, localeRegion()); err != nil {
		if _, seen := quietWarned.LoadOrStore(q, true); !seen {
			fmt.Fprintln(os.Stderr, "mw: fanfare.quiet:", err, "- nothing plays")
		}
		return "invalid fanfare.quiet: nothing plays"
	}
	return ""
}
