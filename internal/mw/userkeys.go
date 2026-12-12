package mw

import (
	"fmt"
	"strconv"
	"strings"
)

// The per-user settings table: the one place that names every key, its group, allowed values, default
// and help. The CLI (user get/set, configure), the validation and USAGE.md all come from it.
// The keys are per user and never stored on a board. fanfare.enabled and fanfare.use are the existing
// UserFanfare fields; every other key lives in UserConfig.Settings as a canonical string.

type userKey struct {
	Labels  map[string]string // plain-words text of a choice, shown by mw configure
	Name    string
	Group   string   // group id: fanfare, status, discover
	Kind    string   // enum, bool, int, list, text
	Choices []string // allowed values (enum, bool, int range, list members); nil for free text
	Default string
	Help    string
	lo, hi  int
}

var userGroups = []struct{ ID, Label string }{
	{"fanfare", "Fanfare"}, {"status", "Chat bar"}, {"discover", "Discovery"}, {"wip", "Work in progress"}, {"node", "Fleet"}, {"leave", "Leave-alone cue"},
}

var userKeys = []userKey{
	{Name: "fanfare.enabled", Group: "fanfare", Kind: "bool", Default: "false", Help: "Play fanfares on wave close; overrides the board's fanfare.enabled when set."},
	{Name: "fanfare.use", Group: "fanfare", Kind: "text", Default: "all", Help: "The fanfare set to play: a set name or all."},
	{Name: "fanfare.use.needs-you", Group: "fanfare", Kind: "set", Default: "", Help: "Set for the needs-you event (a question for you); empty follows fanfare.use."},
	{Name: "fanfare.use.done", Group: "fanfare", Kind: "set", Default: "", Help: "Set for the done event (milestone is an alias); empty follows fanfare.use."},
	{Name: "fanfare.use.finale", Group: "fanfare", Kind: "set", Default: "", Help: "Set for the finale event; empty follows fanfare.use."},
	{Name: "fanfare.use.failed", Group: "fanfare", Kind: "set", Default: "", Help: "Set for the failed event; empty follows fanfare.use."},
	{Name: "fanfare.use.released", Group: "fanfare", Kind: "set", Default: "", Help: "Set for the released event; empty follows fanfare.use."},
	{Name: "fanfare.use.online", Group: "fanfare", Kind: "set", Default: "", Help: "Set for the online event; empty follows fanfare.use."},
	{Name: "fanfare.event_volume", Group: "fanfare", Kind: "volume", Default: "0.3", Help: "Volume (0 to 4, 1 = full) of mw fanfare play and of the events of a per-event set."},
	{Name: "fanfare.schedule", Group: "fanfare", Kind: "enum", Choices: []string{"work-hours", "do-not-disturb", "always", "custom"}, Default: "work-hours",
		Labels: map[string]string{"work-hours": "Play sounds only during work hours (fanfare.hours, minus fanfare.lunch)", "do-not-disturb": "Play sounds except during do-not-disturb hours (fanfare.quiet)", "always": "Always", "custom": "Custom (my own rules, fanfare.custom), e.g. allow Mon-Fri 09:00-17:00; quiet Mon-Fri 12:00-13:00"},
		Help:   "When sounds may play. Unset with an explicit fanfare.quiet behaves as do-not-disturb (older setups keep working)."},
	{Name: "fanfare.hours", Group: "fanfare", Kind: "hours", Default: defaultHours, Help: "Work hours (schedule work-hours): days and a range, for example Mon-Fri 09:00-17:00 (workdays = your region's working days; several entries with ;), always or never. Default workdays 08:00-18:00."},
	{Name: "fanfare.lunch", Group: "fanfare", Kind: "lunch", Default: defaultLunch, Help: "Lunch break, quiet on workdays inside the work-hours schedule only (do-not-disturb, custom and always ignore it): HH:MM-HH:MM or off. Default 12:00-13:00 (Spain is nearer 14:00-16:00, China 12:00-14:00)."},
	{Name: "fanfare.quiet", Group: "fanfare", Kind: "quiet", Default: defaultQuiet, Help: "Do-not-disturb hours (schedule do-not-disturb): same days and times syntax as fanfare.hours, for example Mon-Fri 22:00-08:00; Sat,Sun, or weekend, or never. Default 22:00-08:00. A plain HH:MM-HH:MM stays valid. Under work-hours an explicit value still silences on top."},
	{Name: "fanfare.custom", Group: "fanfare", Kind: "custom", Default: "", Help: "Your own rules (schedule custom): allow/quiet entries separated by ;, for example allow Mon-Fri 09:00-17:00; allow Sat 10:00-12:00; quiet Mon-Fri 12:00-13:00. Allowed = matches an allow and no quiet; with no allow entries everything not quiet is allowed. An invalid value plays nothing."},
	{Name: "status.show", Group: "status", Kind: "bool", Default: "true", Help: "Show the mw line in the chat status bar."},
	{Name: "discover.home", Group: "discover", Kind: "bool", Default: "true", Help: "Also look for boards under your home folder."},
	{Name: "discover.depth", Group: "discover", Kind: "int", lo: 1, hi: 6, Default: "4", Help: "How many folder levels deep to look for boards."},
	{Name: "wip.session", Group: "wip", Kind: "bool", Default: "false", Help: "Refuse mw start by a session that already has a doing item (one task per session)."},
	{Name: "node.name", Group: "node", Kind: "name", Default: "", Help: "This computer's node name on a shared board (mw node set NAME)."},
	{Name: "node.silent", Group: "node", Kind: "int", lo: 5, hi: 1440, Default: "120", Help: "Minutes without a node beat before the node counts as silent."},
	{Name: "node.stall", Group: "node", Kind: "int", lo: 5, hi: 1440, Default: "240", Help: "Minutes without a log entry before a row in progress counts as stalled."},
	{Name: "leave.mode", Group: "leave", Kind: "enum", Choices: []string{"off", "audio", "video", "text", "cover"}, Default: "audio", Help: "How the leave-alone cue is delivered when enough planned work is ready (mw leave)."},
	{Name: "leave.pick", Group: "leave", Kind: "enum", Choices: []string{"random", "man", "woman", "child"}, Default: "random", Help: "Which imported goodbye video or soundtrack to use."},
	{Name: "leave.min_rows", Group: "leave", Kind: "count", hi: 1000, Default: "6", Help: "Ready rows with an acceptance and an estimate that trigger the cue (0 disables this half)."},
	{Name: "leave.min_tokens", Group: "leave", Kind: "count", hi: 1000000000, Default: "1000000", Help: "Summed estimate in tokens of those rows that triggers the cue (0 disables this half)."},
	{Name: "leave.now_cooldown", Group: "leave", Kind: "count", hi: 1440, Default: "30", Help: "Minutes after a cue given by mw leave now during which another mw leave now stays silent (0 = no cooldown)."},
	{Name: "leave.lock", Group: "leave", Kind: "enum", Choices: []string{"off", "on"}, Default: "off", Help: "With mode=cover: lock the Mac screen when the cover is dismissed."},
}

func init() {
	for i := range userKeys {
		k := &userKeys[i]
		switch k.Kind {
		case "bool":
			k.Choices = []string{"true", "false"}
		case "int":
			k.Choices = nil
			for n := k.lo; n <= k.hi; n++ {
				k.Choices = append(k.Choices, strconv.Itoa(n))
			}
		}
	}
}

func userKeyByName(name string) *userKey {
	for i := range userKeys {
		if userKeys[i].Name == name {
			return &userKeys[i]
		}
	}
	return nil
}

func userKeyNames() []string {
	var n []string
	for _, k := range userKeys {
		n = append(n, k.Name)
	}
	return n
}

func (k *userKey) allowed() string {
	switch k.Kind {
	case "int":
		return fmt.Sprintf("%d..%d", k.lo, k.hi)
	case "count":
		return fmt.Sprintf("a whole number, %d..%d", k.lo, k.hi)
	case "list":
		return "a comma list of " + strings.Join(k.Choices, ", ") + ", all, or none"
	case "text", "set":
		return "a set name or all"
	case "volume":
		return "a number above 0 up to 4"
	case "quiet":
		return "days and HH:MM-HH:MM such as 22:00-08:00 or Mon-Fri 22:00-08:00; Sat,Sun, weekend, or never"
	case "lunch":
		return "HH:MM-HH:MM such as 12:00-13:00, or off"
	case "custom":
		return "allow/quiet entries separated by ;, e.g. allow Mon-Fri 09:00-17:00; quiet Mon-Fri 12:00-13:00"
	case "hours":
		return "days and HH:MM-HH:MM such as Mon-Fri 09:00-17:00, workdays 08:00-18:00, several separated by ;, always or never"
	case "name":
		return "at most 64 lowercase letters, numbers and single dashes"
	}
	return strings.Join(k.Choices, ", ")
}

// normalize validates val and returns its canonical form.
func (k *userKey) normalize(val string) (string, error) {
	v := strings.TrimSpace(val)
	bad := func() (string, error) {
		return "", fmt.Errorf("%s: %q is not valid (allowed: %s)", k.Name, val, k.allowed())
	}
	switch k.Kind {
	case "enum", "bool":
		v = strings.ToLower(v)
		for _, c := range k.Choices {
			if v == c {
				return v, nil
			}
		}
		return bad()
	case "int":
		n, err := strconv.Atoi(strings.TrimPrefix(v, "+"))
		if err != nil || n < k.lo || n > k.hi {
			return bad()
		}
		return strconv.Itoa(n), nil
	case "count":
		n, err := strconv.Atoi(strings.TrimPrefix(v, "+"))
		if err != nil || n < k.lo || n > k.hi {
			return bad()
		}
		return strconv.Itoa(n), nil
	case "set":
		if v != "all" && !setNameRe.MatchString(v) {
			return bad()
		}
		return v, nil
	case "volume":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || !(f > 0) || f > 4 {
			return bad()
		}
		return strconv.FormatFloat(f, 'g', -1, 64), nil
	case "quiet":
		if _, err := parseQuietHours(v, localeRegion()); err != nil {
			return bad()
		}
		return v, nil
	case "lunch":
		if _, _, err := parseLunch(v); err != nil {
			return bad()
		}
		return strings.ToLower(v), nil
	case "custom":
		if _, err := parseCustom(v, localeRegion()); err != nil {
			return bad()
		}
		return v, nil
	case "hours":
		if _, err := parseHours(v, localeRegion()); err != nil {
			return bad()
		}
		return v, nil
	case "name":
		if !validID(v) || v == "any" {
			return bad()
		}
		return v, nil
	case "list":
		if strings.ToLower(v) == "all" {
			return k.Default, nil
		}
		if strings.ToLower(v) == "none" {
			return "", nil // the empty set: no event alerts
		}
		seen := map[string]bool{}
		for _, p := range strings.Split(v, ",") {
			p = strings.ToLower(strings.TrimSpace(p))
			ok := false
			for _, c := range k.Choices {
				ok = ok || p == c
			}
			if !ok {
				return bad()
			}
			seen[p] = true
		}
		var out []string
		for _, c := range k.Choices { // canonical order
			if seen[c] {
				out = append(out, c)
			}
		}
		return strings.Join(out, ","), nil
	}
	return bad()
}

// userValue is the effective value of key and where it came from ("user" or "default").
func userValue(c UserConfig, k *userKey) (string, string) {
	switch k.Name {
	case "fanfare.enabled":
		if c.Fanfare.Enabled != nil {
			return strconv.FormatBool(*c.Fanfare.Enabled), "user"
		}
	case "fanfare.use":
		if c.Fanfare.Use != "" {
			return c.Fanfare.Use, "user"
		}
	default:
		if k.Name == "fanfare.schedule" { // the same resolution as the gate (scheduleModeFrom)
			m := scheduleModeFrom(c.Settings)
			if v, ok := c.Settings[k.Name]; ok && strings.TrimSpace(v) != "" {
				if strings.TrimSpace(v) == m {
					return m, "user"
				}
				return m, "user (invalid " + v + ", plays as " + m + ")"
			}
			if m != k.Default {
				return m, "default (fanfare.quiet is set)"
			}
			break
		}
		if v, ok := c.Settings[k.Name]; ok {
			return v, "user"
		}
	}
	v, src := effectiveDefault(k)
	return v, src
}

// effectiveDefault is the default in force: for fanfare.hours and fanfare.lunch the region's typical value where
// the table has one (source "default for HU"), otherwise the key's static default.
func effectiveDefault(k *userKey) (string, string) {
	if defaultHoursOverride == "" {
		r := strings.ToUpper(localeRegion())
		if h, l, ok := regionDefault(r); ok {
			switch k.Name {
			case "fanfare.hours":
				return h, "default for " + r
			case "fanfare.lunch":
				if l != "" {
					return l, "default for " + r
				}
			}
		}
	}
	return k.Default, "default"
}

// userGetJSON is the stable -j shape of mw user get: {"keys":[{key,value,default,source,group,choices}]}.
type userGetKey struct {
	Key     string   `json:"key"`
	Value   string   `json:"value"`
	Default string   `json:"default"`
	Source  string   `json:"source"`
	Group   string   `json:"group"`
	Choices []string `json:"choices"`
}

// boardWorkspace is the nearest board's index (for the fanfare block), or nil when there is none.
func boardWorkspace() *Workspace {
	if path, err := findWorkspace(); err == nil {
		if w, err := loadScoped(path, false); err == nil {
			return w
		}
	}
	return nil
}

// userGetKeys lists the keys; run inside a board whose fanfare is explicitly off, fanfare.enabled is
// "false" with source "board", because the board's off wins over the user layer.
func userGetKeys(c UserConfig, only string, w *Workspace) []userGetKey {
	out := []userGetKey{}
	for i := range userKeys {
		k := &userKeys[i]
		if only != "" && k.Name != only {
			continue
		}
		v, src := userValue(c, k)
		if k.Name == "fanfare.enabled" && boardFanfareOff(w) {
			v, src = "false", "board"
		}
		ch := k.Choices
		if ch == nil {
			ch = []string{}
		}
		dv, _ := effectiveDefault(k)
		out = append(out, userGetKey{k.Name, v, dv, src, k.Group, ch})
	}
	return out
}

func printUserSettings(c UserConfig, only string, asJSON bool, bw *Workspace) error {
	keys := userGetKeys(c, only, bw)
	if asJSON {
		return printJSON(map[string]any{"keys": keys})
	}
	w := 0
	for _, k := range keys {
		w = max(w, len(k.Key))
	}
	for _, k := range keys {
		fmt.Printf("%-*s  %s  (%s)\n", w, k.Key, k.Value, k.Source)
	}
	return nil
}
