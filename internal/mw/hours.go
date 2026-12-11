package mw

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// fanfare.hours: when sounds MAY play. Syntax: entries separated by ";" (or by "," between entries),
// each "[DAYS] HH:MM-HH:MM"; DAYS is a list of Mon, Tue, ..., ranges such as Mon-Fri or Sun-Thu, or the keywords
// "workdays" and "weekend" (from the user's region). "always" and "never" stand alone.
// A range that crosses midnight belongs to the day it starts on. Examples: "workdays 08:00-18:00",
// "Mon,Wed 09:00-12:00; Sat 10:00-14:00", "always".

// defaultHours is the default for every install. CLDR has no work-hours data and the normal working day differs
// by country (08-16 in much of Central Europe, 09-18 in Japan and China, 08-17 in the US), so the default is the
// wide window 08:00-18:00 that covers the working day in most countries; users narrow it with fanfare.hours.
const defaultHours = "workdays 08:00-18:00"

// defaultHoursOverride replaces defaultHours for a user who set nothing; only tests set it (TestMain: always).
var defaultHoursOverride string

// weekendByRegion lists the regions whose weekend is not Saturday-Sunday. Source: Unicode CLDR
// common/supplemental/supplementalData.xml, <weekData> weekendStart/weekendEnd, as shipped in CLDR 48 (ICU 78;
// checked against Intl.Locale.getWeekInfo). Abridged to the regions that differ. Regions absent here use Sat-Sun.
var weekendByRegion = map[string][]time.Weekday{
	"BH": {time.Friday, time.Saturday}, "DZ": {time.Friday, time.Saturday}, "EG": {time.Friday, time.Saturday},
	"IL": {time.Friday, time.Saturday}, "IQ": {time.Friday, time.Saturday}, "JO": {time.Friday, time.Saturday},
	"KW": {time.Friday, time.Saturday}, "LY": {time.Friday, time.Saturday},
	"OM": {time.Friday, time.Saturday}, "QA": {time.Friday, time.Saturday}, "SA": {time.Friday, time.Saturday},
	"SD": {time.Friday, time.Saturday}, "SY": {time.Friday, time.Saturday}, "YE": {time.Friday, time.Saturday},
	"AF": {time.Thursday, time.Friday},
	"IR": {time.Friday},
	"IN": {time.Sunday},
	"UG": {time.Sunday},
}

func regionWeekend(region string) []time.Weekday {
	if w, ok := weekendByRegion[strings.ToUpper(region)]; ok {
		return w
	}
	return []time.Weekday{time.Saturday, time.Sunday}
}

// regionFromLocale extracts the region of a locale string: en_RO, hu_HU.UTF-8, de-DE, en_RO@calendar=gregorian,
// zh-Hans-CN. A region override wins over the language's region: macOS writes en_US@rg=huzzzz when the Region
// setting differs, and BCP 47 has en-US-u-rg-huzzzz. "C", "POSIX" and strings without a region give "".
func regionFromLocale(s string) string {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	for _, key := range []string{"rg=", "-rg-"} {
		if i := strings.Index(low, key); i >= 0 {
			if v := low[i+len(key):]; len(v) >= 2 && isLetters(v[:2]) {
				return strings.ToUpper(v[:2])
			}
		}
	}
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	for i := len(parts) - 1; i >= 1; i-- {
		p := parts[i]
		if len(p) == 2 && p == strings.ToUpper(p) && p[0] >= 'A' && p[0] <= 'Z' && p[1] >= 'A' && p[1] <= 'Z' {
			return p
		}
	}
	return ""
}

func isLetters(s string) bool {
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// localeRegion is the user's region from the OS (macOS AppleLocale, Windows user locale), then LC_ALL, LC_TIME, LANG.
// A set LC_ALL of C or POSIX means "no region" and stops the search. The lookup runs once per process (it execs
// `defaults` on macOS). A var so tests set it.
var localeRegion = func() string {
	regionOnce.Do(func() { regionCached = lookupRegion() })
	return regionCached
}

var (
	regionOnce   sync.Once
	regionCached string
)

// osLocaleFn is the OS locale lookup; tests replace it.
var osLocaleFn = osLocale

func lookupRegion() string {
	if r := regionFromLocale(osLocaleFn()); r != "" {
		return r
	}
	for _, k := range []string{"LC_ALL", "LC_TIME", "LANG"} {
		v := strings.TrimSpace(os.Getenv(k))
		if k == "LC_ALL" && v != "" && regionFromLocale(v) == "" { // POSIX: a set LC_ALL overrides the rest
			return ""
		}
		if r := regionFromLocale(v); r != "" {
			return r
		}
	}
	return ""
}

func runOut(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type hourEntry struct {
	days     [7]bool // indexed by time.Weekday
	from, to int     // minutes after midnight; from > to crosses midnight
}

type hoursSpec struct {
	always, never bool
	entries       []hourEntry
}

var dayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func dayIndex(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	for i, n := range dayNames {
		if s == n || len(s) > 3 && strings.HasPrefix(s, n) && strings.HasPrefix([]string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}[i], s) {
			return i
		}
	}
	return -1
}

func hoursErr(s string) error {
	return fmt.Errorf("%q is not valid hours: write days and a range such as \"Mon-Fri 09:00-17:00\" (days: Mon..Sun, a range Mon-Fri, workdays, weekend), several separated by ; , or always / never", s)
}

// addDays parses one day token (Mon, Mon-Fri, Sat-Mon, workdays, weekend) into set; false when it is not one.
func addDays(tok string, set *[7]bool, region string) bool {
	tok = strings.ToLower(strings.TrimSpace(tok))
	switch tok {
	case "workdays", "weekend":
		we := regionWeekend(region)
		for d := 0; d < 7; d++ {
			isWe := false
			for _, w := range we {
				if int(w) == d {
					isWe = true
				}
			}
			if isWe == (tok == "weekend") {
				set[d] = true
			}
		}
		return true
	case "daily", "everyday":
		for d := range set {
			set[d] = true
		}
		return true
	}
	if a, b, ok := strings.Cut(tok, "-"); ok {
		i, j := dayIndex(a), dayIndex(b)
		if i < 0 || j < 0 {
			return false
		}
		for d := i; ; d = (d + 1) % 7 {
			set[d] = true
			if d == j {
				break
			}
		}
		return true
	}
	if i := dayIndex(tok); i >= 0 {
		set[i] = true
		return true
	}
	return false
}

func parseHM(x string) (int, bool) {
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

// parseHours reads a fanfare.hours spec; region resolves "workdays" and "weekend".
func parseHours(spec, region string) (hoursSpec, error) { return parseHoursOpt(spec, region, false) }

// parseQuietHours is parseHours where an entry may be days only ("Sat,Sun", "weekend"): the whole day.
func parseQuietHours(spec, region string) (hoursSpec, error) {
	return parseHoursOpt(spec, region, true)
}

func parseHoursOpt(spec, region string, daysOnly bool) (hoursSpec, error) {
	var hs hoursSpec
	s := strings.TrimSpace(spec)
	switch strings.ToLower(s) {
	case "always":
		hs.always = true
		return hs, nil
	case "never":
		hs.never = true
		return hs, nil
	case "":
		return hs, hoursErr(spec)
	}
	for _, seg := range strings.Split(s, ";") {
		if t := strings.TrimSpace(seg); daysOnly && t != "" && !strings.Contains(t, ":") { // days only: the whole day
			e := hourEntry{from: 0, to: 24 * 60}
			for _, tok := range strings.Split(t, ",") {
				if !addDays(strings.TrimSpace(tok), &e.days, region) {
					return hs, hoursErr(spec)
				}
			}
			hs.entries = append(hs.entries, e)
			continue
		}
		var pending [7]bool
		hasPending := false
		for _, piece := range strings.Split(seg, ",") {
			piece = strings.TrimSpace(piece)
			if piece == "" {
				return hs, hoursErr(spec)
			}
			if !strings.Contains(piece, ":") { // days only: belongs to the next piece with a time
				if !addDays(piece, &pending, region) {
					return hs, hoursErr(spec)
				}
				hasPending = true
				continue
			}
			e := hourEntry{days: pending}
			own := false
			rng := piece
			if i := strings.LastIndexAny(piece, " \t"); i >= 0 {
				rng = piece[i+1:]
				for _, tok := range strings.Fields(piece[:i]) {
					if !addDays(tok, &e.days, region) {
						return hs, hoursErr(spec)
					}
					own = true
				}
			}
			if !own && !hasPending {
				for d := range e.days {
					e.days[d] = true
				}
			}
			a, b, ok := strings.Cut(rng, "-")
			f, ok1 := parseHM(a)
			t, ok2 := parseHM(b)
			if !ok || !ok1 || !ok2 || f == t {
				return hs, hoursErr(spec)
			}
			e.from, e.to = f, t
			hs.entries = append(hs.entries, e)
			pending, hasPending = [7]bool{}, false
		}
		if hasPending {
			return hs, hoursErr(spec)
		}
	}
	return hs, nil
}

// allows reports whether sounds may play at t (t's own location decides the day and the clock).
func (h hoursSpec) allows(t time.Time) bool {
	if h.always {
		return true
	}
	if h.never {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	d := int(t.Weekday())
	prev := (d + 6) % 7
	for _, e := range h.entries {
		if e.from < e.to {
			if e.days[d] && m >= e.from && m < e.to {
				return true
			}
		} else if e.days[d] && m >= e.from || e.days[prev] && m < e.to {
			return true
		}
	}
	return false
}

// daysLabel writes a day set as Mon-Fri, Sun-Thu, Sat or Mon,Wed.
func daysLabel(days []time.Weekday) string {
	var set [7]bool
	for _, d := range days {
		set[d] = true
	}
	order := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}
	name := func(d time.Weekday) string { return strings.Title(dayNames[d]) }
	var parts []string
	for i := 0; i < 7; i++ {
		d := order[i]
		if !set[d] || set[order[(i+6)%7]] && !allSet(set) {
			continue
		}
		n := 1
		for j := 1; j < 7 && set[order[(i+j)%7]]; j++ {
			n++
		}
		switch {
		case n == 7:
			return "every day"
		case n >= 3:
			parts = append(parts, name(d)+"-"+name(order[(i+n-1)%7]))
		case n == 2:
			parts = append(parts, name(d)+","+name(order[(i+1)%7]))
		default:
			parts = append(parts, name(d))
		}
	}
	return strings.Join(parts, ",")
}

func allSet(s [7]bool) bool {
	for _, b := range s {
		if !b {
			return false
		}
	}
	return true
}

func workdaysOf(region string) []time.Weekday {
	we := map[time.Weekday]bool{}
	for _, w := range regionWeekend(region) {
		we[w] = true
	}
	var out []time.Weekday
	for d := time.Sunday; d <= time.Saturday; d++ {
		if !we[d] {
			out = append(out, d)
		}
	}
	return out
}

// hoursSettingSpec is the active fanfare.hours text and whether the user set it.
func hoursSettingSpec() (string, bool) {
	u, _, _, err := readUserConfig()
	if err == nil {
		if v, ok := u.Settings["fanfare.hours"]; ok && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	return defaultHoursNow(), false
}

// regionDefault is the per-region default hours and lunch (workhours_gen.go: high and medium confidence only).
// ok is false for a region without a row.
func regionDefault(region string) (hours, lunch string, ok bool) {
	w, ok := regionWork[strings.ToUpper(region)]
	if !ok {
		return "", "", false
	}
	return "workdays " + w.start + "-" + w.end, w.lunch, true
}

// defaultHoursNow is the default fanfare.hours for a user who set none: the test override, else the region's
// typical office hours, else the global workdays 08:00-18:00.
func defaultHoursNow() string {
	if defaultHoursOverride != "" {
		return defaultHoursOverride
	}
	if h, _, ok := regionDefault(localeRegion()); ok {
		return h
	}
	return defaultHours
}

var hoursWarned sync.Map

// activeHours parses the active spec; an invalid one warns once on stderr and falls back to the default.
func activeHours() hoursSpec {
	spec, _ := hoursSettingSpec()
	region := localeRegion()
	h, err := parseHours(spec, region)
	if err != nil {
		if _, seen := hoursWarned.LoadOrStore(spec, true); !seen {
			fmt.Fprintln(os.Stderr, "mw: fanfare.hours:", err, "- using the default", defaultHoursNow())
		}
		fb := defaultHoursNow()
		h, _ = parseHours(fb, region)
	}
	return h
}

// hoursDescribe is the text shown by mw fanfare: the active spec with workdays resolved, e.g.
// "workdays (Mon-Fri for RO) 08:00-18:00".
func hoursDescribe() string {
	spec, _ := hoursSettingSpec()
	region := localeRegion()
	if _, err := parseHours(spec, region); err != nil {
		spec = defaultHoursNow()
	}
	where := region
	if where == "" {
		where = "unknown region"
	}
	out := spec
	for _, w := range []string{"workdays", "Workdays", "WORKDAYS"} {
		out = strings.ReplaceAll(out, w, w+" ("+daysLabel(workdaysOf(region))+" for "+where+")")
	}
	for _, w := range []string{"weekend", "Weekend", "WEEKEND"} {
		out = strings.ReplaceAll(out, w, w+" ("+daysLabel(regionWeekend(region))+" for "+where+")")
	}
	return out
}

// silentReason is "" when a sound may play at t, otherwise why not. fanfare.schedule picks the rule:
// work-hours (default): fanfare.hours minus the workday lunch, and an explicit fanfare.quiet still wins;
// do-not-disturb: any time except fanfare.quiet; always: no gate; custom: fanfare.custom.
func silentReason(t time.Time) string {
	switch scheduleMode() {
	case "always":
		return ""
	case "do-not-disturb":
		if r := invalidQuiet(); r != "" {
			return r
		}
		if q := quietSetting(); inQuiet(q, t) {
			return "quiet hours (fanfare.quiet " + q + ")"
		}
		return ""
	case "custom":
		return customReason(t)
	}
	if r := invalidQuiet(); r != "" {
		return r
	}
	if q, ok := explicitSetting("fanfare.quiet"); ok && inQuiet(q, t) {
		return "quiet hours (fanfare.quiet)"
	}
	if !activeHours().allows(t) {
		return "outside fanfare.hours (" + hoursDescribe() + ")"
	}
	if lunchNow(t) {
		return "lunch break (fanfare.lunch " + lunchSetting() + ")"
	}
	return ""
}

func quietNow(t time.Time) bool { return silentReason(t) != "" }
