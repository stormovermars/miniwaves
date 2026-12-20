package mw

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RAG for mw news --style: a red, amber or green label per item, derived from data the board already has
// (state, events, the stalled threshold of the jobs panel). No board field, no override.
//
//	red    blocked, or the item's last event is a reject
//	amber  reopened or rejected at least once, or doing and stalled (mdStalled)
//	green  other active items (doing, ready), and items done since the cursor (shown as "Done")

const (
	ragRed   = "red"
	ragAmber = "amber"
	ragGreen = "green"

	ragTextMax = 80 // a note, body or verification text is used as the line only when this short
)

var ragMarker = map[string]string{ragRed: "🔴", ragAmber: "🟠", ragGreen: "🟢"}

// newsRag is one line of the RAG list.
type newsRag struct {
	Tenant string
	ID     string
	Rag    string // red, amber or green
	Done   bool   // a green line for an item done since the cursor
	Text   string // plain-language line text, no "app | platform |" prefix
	Node   string // the node that last touched the item, "" when the board does not know
	State  string // the item's state: doing, ready, blocked or done
}

// ragOpts says what the RAG list covers. With explicit false, "done since" is the news window (the previous
// edition); with true it is sinceT (a date) or, when doneKeys is set, the events a mw log cursor delivers.
type ragOpts struct {
	explicit bool
	window   time.Time // done since this when not explicit: the latest release of the job, else 24h ago
	sinceT   time.Time
	doneKeys map[string]bool // tenant/item of the done events a cursor delivers; nil for a date
	archived bool            // also read the archive files
	multi    bool            // more than one tenant is listed: plain and outcome lines name the app
	now      time.Time
}

// ragNow is the clock of the stalled check (a test replaces it).
var ragNow = time.Now

// parseSinceDate reads --since DATE as a local time in loc and returns it in UTC. Accepted: YYYY-MM-DD (local
// midnight), YYYY-MM-DDTHH:MM or YYYY-MM-DD HH:MM (local), and RFC 3339 with an explicit offset. ok is false
// for anything else (a cursor).
func parseSinceDate(s string, loc *time.Location) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.UTC(), true
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// ragSinceOpts resolves --since: a DATE (local time), a CURSOR as mw log takes it, or "start". Empty keeps
// the news window.
func ragSinceOpts(tenants []*Tenant, arg string, loc *time.Location) (*ragOpts, error) {
	o := &ragOpts{now: ragNow()}
	o.window = o.now.Add(-24 * time.Hour)
	if strings.TrimSpace(arg) == "" {
		return o, nil
	}
	o.explicit = true
	if t, ok := parseSinceDate(arg, loc); ok {
		o.sinceT = t
		return o, nil
	}
	if _, err := decodeCursor(arg); err != nil {
		return nil, errors.New("invalid --since (use a date such as 2026-10-26 or 2026-10-26T08:30 in local time, a cursor from mw log --since, or start)")
	}
	rows, _, err := logSince(tenants, arg, 0)
	if err != nil {
		return nil, err
	}
	o.doneKeys = map[string]bool{}
	for _, r := range rows {
		if r.Action == "done" {
			o.doneKeys[r.Tenant+"/"+r.Item] = true
		}
	}
	return o, nil
}

// doneSince reports whether the item was done after the cursor.
func (o *ragOpts) doneSince(tenant string, it Item) bool {
	if o.explicit && o.doneKeys != nil {
		return o.doneKeys[tenant+"/"+it.ID]
	}
	since := o.window
	if o.explicit {
		since = o.sinceT
	}
	at := parseTS(it.Updated)
	if e, ok := lastEvent(it, "done"); ok {
		at = parseTS(e.At)
	}
	return !at.IsZero() && at.After(since)
}

var ragProseSep = " | "

// ragApp splits "App | platform | Title" into the app and the title; a title without that prefix keeps the
// whole title and the tenant's name stands for the app.
func ragApp(t *Tenant, title string) (app, rest string) {
	parts := strings.Split(strings.TrimSpace(title), ragProseSep)
	if len(parts) >= 3 {
		if rest = strings.TrimSpace(strings.Join(parts[2:], ragProseSep)); rest != "" {
			return strings.TrimSpace(parts[0]), rest
		}
	}
	app = t.Name
	if app == "" {
		app = t.Slug
	}
	return app, strings.TrimSpace(title)
}

// ragUpper upper-cases the first letter, so a note reads as a sentence after the ". " join.
func ragUpper(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func ragShort(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n") || len([]rune(s)) > ragTextMax {
		return ""
	}
	return compactText(s, ragTextMax)
}

// ragNoteLabels name the event whose note is shown; "" shows the note as it is.
var ragNoteLabels = map[string]string{"reject": "Sent back: ", "block": "Blocked: ", "reopen": "Reopened: ", "done": "", "start": ""}

// ragText is one self-contained line: "App: title", then ". note" when a short note exists (the state
// event's note, else the item's Note, else its Body).
func ragText(t *Tenant, it Item, multi bool, actions ...string) string {
	// withApp names the app in front of a plain or outcome text when several tenants are listed, unless the text already starts with it
	withApp := func(s string) string {
		s = compactText(strings.TrimRight(s, ".!"), newsItemText)
		if !multi {
			return s
		}
		app, _ := ragApp(t, it.Title)
		if strings.HasPrefix(strings.ToLower(s), strings.ToLower(app)) {
			return s
		}
		return app + ": " + s
	}
	if o := strings.TrimSpace(it.Outcome); o != "" && it.Status == "done" {
		return withApp(o) // what the row meant, as written
	}
	var line string
	if p := strings.TrimSpace(it.Plain); p != "" {
		line = withApp(p) // as written; the app only when several tenants are listed
	} else {
		app, title := ragApp(t, it.Title)
		line = app + ": " + compactText(strings.TrimRight(title, ".!"), newsItemText)
	}
	for _, a := range actions {
		if e, ok := lastEvent(it, a); ok {
			if n := ragShort(e.Note); n != "" {
				return line + ". " + ragUpper(ragNoteLabels[a]+n)
			}
		}
	}
	if n := ragShort(it.Note); n != "" {
		return line + ". " + ragUpper(n)
	}
	if n := ragShort(it.Body); n != "" {
		return line + ". " + ragUpper(n)
	}
	return line
}

// ragLastEvent is the last event that is activity: usage records and bookkeeping (cost, note, claims) are not.
func ragLastEvent(it Item) (Event, bool) {
	for i := len(it.Events) - 1; i >= 0; i-- {
		switch it.Events[i].Action {
		case "cost", "note", "claim", "unclaim":
			continue
		}
		return it.Events[i], true
	}
	return Event{}, false
}

// ragOf classifies one item; ok is false for items that are not part of the list.
func ragOf(t *Tenant, it Item, o *ragOpts) (r newsRag, ok bool) {
	if it.Kind == "wave" || it.Status == "inbox" {
		return r, false
	}
	r = newsRag{Tenant: t.Slug, ID: it.ID, Node: itemNode(t, it), State: it.Status}
	redo := 0
	for _, e := range it.Events {
		if e.Action == "reject" || e.Action == "reopen" {
			redo++
		}
	}
	last, _ := ragLastEvent(it)
	lastReject := last.Action == "reject"
	switch it.Status {
	case "done":
		if !o.doneSince(t.Slug, it) {
			return r, false
		}
		r.Rag, r.Done, r.Text = ragGreen, true, ragText(t, it, o.multi, "done")
		return r, true
	case "blocked":
		r.Rag, r.Text = ragRed, ragText(t, it, o.multi, "block")
	case "doing", "ready":
		if it.Status == "ready" && (it.Kind == "prompt" || it.Kind == "story") {
			return r, false
		}
		switch {
		case lastReject:
			r.Rag, r.Text = ragRed, ragText(t, it, o.multi, "reject")
		case redo > 0:
			r.Rag, r.Text = ragAmber, ragText(t, it, o.multi, "reject", "reopen")
		case it.Status == "doing" && ragStalled(it, o.now):
			r.Rag, r.Text = ragAmber, ragText(t, it, o.multi, "start")
		default:
			r.Rag, r.Text = ragGreen, ragText(t, it, o.multi, "start")
		}
	default:
		return r, false
	}
	return r, true
}

// ragStalled: a doing item whose start is older than the jobs panel's stalled threshold.
func ragStalled(it Item, now time.Time) bool {
	since := it.Updated
	if e, ok := lastEvent(it, "start"); ok {
		since = e.At
	}
	return mdStalled(newsItem{Since: since}, now)
}

// buildRag derives the list for tenants (archive files too with o.archived), red first, then amber, then
// green, each group by tenant and id.
func buildRag(w *Workspace, tenants []*Tenant, o *ragOpts) []newsRag {
	var out []newsRag
	for _, t := range tenants {
		items := t.Items
		if o.archived && w.path != "" {
			if a, err := loadArchive(w.path, t.Slug); err != nil {
				fmt.Fprintf(os.Stderr, "warning: archive of %s not read: %v\n", t.Slug, err)
			} else {
				items = append(append([]Item(nil), items...), a.Items...)
			}
		}
		for _, it := range items {
			if r, ok := ragOf(t, it, o); ok {
				out = append(out, r)
			}
		}
	}
	order := map[string]int{ragRed: 0, ragAmber: 1, ragGreen: 2}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if order[a.Rag] != order[b.Rag] {
			return order[a.Rag] < order[b.Rag]
		}
		if a.Tenant != b.Tenant {
			return a.Tenant < b.Tenant
		}
		return ragIDLess(a.ID, b.ID)
	})
	return out
}

// ragIDLess orders ids by prefix, then number (TSK-200 before TSK-1000).
func ragIDLess(a, b string) bool {
	split := func(id string) (string, int) {
		i := strings.LastIndex(id, "-")
		if i < 0 {
			return id, -1
		}
		n, err := strconv.Atoi(id[i+1:])
		if err != nil {
			return id, -1
		}
		return id[:i], n
	}
	pa, na := split(a)
	pb, nb := split(b)
	if pa != pb {
		return pa < pb
	}
	if na != nb {
		return na < nb
	}
	return a < b
}

// ragBLUF is the bottom-line sentence: the overall mood, the counts, the worst item.
func ragBLUF(rag []newsRag) string {
	red, amber, green, done := ragCounts(rag)
	var worst *newsRag
	for i := range rag {
		if rag[i].Rag != ragGreen {
			worst = &rag[i] // the list is sorted: the first red, else the first amber
			break
		}
	}
	switch {
	case len(rag) == 0:
		return "Nothing to report."
	case worst == nil:
		var parts []string
		if green > 0 {
			parts = append(parts, fmt.Sprintf("%d green", green))
		}
		if done > 0 {
			parts = append(parts, fmt.Sprintf("%d done", done))
		}
		return "All on track; " + strings.Join(parts, ", ") + "."
	}
	var counts []string
	if red > 0 {
		counts = append(counts, fmt.Sprintf("%d red", red))
	}
	if amber > 0 {
		counts = append(counts, fmt.Sprintf("%d amber", amber))
	}
	text := strings.TrimRight(worst.Text, ".!")
	if red > 0 {
		return fmt.Sprintf("Needs a decision: %s: %s.", strings.Join(counts, ", "), text)
	}
	return fmt.Sprintf("On track with risks: %s: %s.", strings.Join(counts, ", "), text)
}

// newsStyleCommand is mw news --style bluf|rag|ppp: one report over the chosen tenants, to stdout or -o PATH.
func newsStyleCommand(path string, w *Workspace, o map[string]string) error {
	style := o["style"]
	if style != "bluf" && style != "rag" && style != "ppp" {
		return fmt.Errorf("--style %q: use bluf, rag or ppp", style)
	}
	format := value(o, "format", "md")
	if format != "md" && format != "text" && format != "html" && format != "json" {
		return fmt.Errorf("--format %q: use md, text, html or json", format)
	}
	for _, k := range []string{"release", "force", "full", "width"} {
		if o[k] != "" && o[k] != "false" {
			return fmt.Errorf("--%s cannot be combined with --style (use -o PATH or stdout)", k)
		}
	}
	if o["json"] == "true" {
		return errors.New("-j cannot be combined with --style")
	}
	var tenants []*Tenant
	switch {
	case o["all"] == "true" && o["tenant"] != "":
		return errors.New("mw news -A cannot be combined with -t")
	case o["tenant"] != "":
		t, err := selectTenant(w, o)
		if err != nil {
			return err
		}
		tenants = []*Tenant{t}
	case o["job"] != "":
		if _, ok := w.Jobs[o["job"]]; !ok {
			return fmt.Errorf("job %s not found (mw jobs show)", o["job"])
		}
		for _, t := range shown(w, o) { // hidden tenants follow --archived here too, as with -A
			if t.Job == o["job"] {
				tenants = append(tenants, t)
			}
		}
	default: // -A or nothing: every visible tenant (hidden ones only with --archived, as in mw log)
		tenants = shown(w, o)
	}
	archived := o["archived"] == "true"
	feed := tenants // the events a cursor is read from: archived items too with --archived
	if archived {
		for _, t := range tenants {
			if a, err := loadArchive(w.path, t.Slug); err == nil {
				feed = append(append([]*Tenant(nil), feed...), &Tenant{Slug: t.Slug, Items: a.Items})
			}
		}
	}
	opts, err := ragSinceOpts(feed, o["since"], time.Local)
	if err != nil {
		return err
	}
	opts.archived = archived
	opts.multi = len(tenants) > 1
	if !opts.explicit {
		opts.window = ragWindow(path, w, o["job"], opts.now)
	}
	m := buildNewsModel(w, newsPart{title: w.Name, tenants: tenants}, nil, newsWindow{rag: opts})
	content, err := renderRag(m, style, format)
	if err != nil {
		return err
	}
	if o["out"] == "" || o["out"] == "-" {
		fmt.Print(content)
		return nil
	}
	out, err := newsOutPath(path, filepath.Dir(path), o["out"])
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	if err := writeFileAtomicMode(out, []byte(content), 0644); err != nil {
		return err
	}
	fmt.Println("wrote", out)
	return nil
}

// ragWindow is the default "done since": the latest release of the job (the one --job names, else the only
// job), as plain news takes it; without a release, the last 24 hours.
func ragWindow(path string, w *Workspace, job string, now time.Time) time.Time {
	if job == "" && len(w.Jobs) == 1 {
		for id := range w.Jobs {
			job = id
		}
	}
	if job != "" {
		if dir, err := newsReleaseDir(filepath.Dir(path), jobView(w, job)); err == nil && dir != "" {
			if prev, _, _, _ := newsPreviousRelease(dir, false); prev != nil {
				if t := parseTS(prev.Release.At); !t.IsZero() {
					return t
				}
			}
		}
	}
	return now.Add(-24 * time.Hour)
}
