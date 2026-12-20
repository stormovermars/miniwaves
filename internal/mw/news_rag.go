package mw

import (
	"errors"
	"fmt"
	"os"
	"sort"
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
	Node   string // the node that last touched the item, "?" when the board does not know
}

// ragOpts says what the RAG list covers. With explicit false, "done since" is the news window (the previous
// edition); with true it is sinceT (a date) or, when doneKeys is set, the events a mw log cursor delivers.
type ragOpts struct {
	explicit bool
	sinceT   time.Time
	doneKeys map[string]bool // tenant/item of the done events a cursor delivers; nil for a date
	archived bool            // also read the archive files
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
func (o *ragOpts) doneSince(tenant string, it Item, window time.Time) bool {
	if o.explicit && o.doneKeys != nil {
		return o.doneKeys[tenant+"/"+it.ID]
	}
	since := window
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

// ragTitle strips the "app | platform |" prefix of a title ("Alpha | iOS | Crash on launch" is "Crash on launch").
func ragTitle(title string) string {
	parts := strings.Split(strings.TrimSpace(title), ragProseSep)
	if len(parts) >= 3 {
		if rest := strings.TrimSpace(strings.Join(parts[2:], ragProseSep)); rest != "" {
			return rest
		}
	}
	return strings.TrimSpace(title)
}

func ragShort(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n") || len([]rune(s)) > ragTextMax {
		return ""
	}
	return compactText(s, ragTextMax)
}

// ragText is the line text: a short state note (the block reason, the reject note, the done verification),
// else a short item note or body, else the stripped title.
func ragText(it Item, actions ...string) string {
	for _, a := range actions {
		if e, ok := lastEvent(it, a); ok {
			if s := ragShort(e.Note); s != "" {
				return s
			}
		}
	}
	if s := ragShort(it.Note); s != "" {
		return s
	}
	if s := ragShort(it.Body); s != "" {
		return s
	}
	return compactText(ragTitle(it.Title), newsItemText)
}

// ragOf classifies one item; ok is false for items that are not part of the list.
func ragOf(t *Tenant, it Item, o *ragOpts, window time.Time) (r newsRag, ok bool) {
	if it.Kind == "wave" || it.Status == "inbox" {
		return r, false
	}
	r = newsRag{Tenant: t.Slug, ID: it.ID, Node: itemNode(t, it)}
	if r.Node == "" {
		r.Node = unknownNode
	}
	redo := 0
	for _, e := range it.Events {
		if e.Action == "reject" || e.Action == "reopen" {
			redo++
		}
	}
	lastReject := len(it.Events) > 0 && it.Events[len(it.Events)-1].Action == "reject"
	switch it.Status {
	case "done":
		if !o.doneSince(t.Slug, it, window) {
			return r, false
		}
		r.Rag, r.Done, r.Text = ragGreen, true, ragText(it, "done")
		return r, true
	case "blocked":
		r.Rag, r.Text = ragRed, ragText(it, "block")
	case "doing", "ready":
		if it.Status == "ready" && (it.Kind == "prompt" || it.Kind == "story") {
			return r, false
		}
		switch {
		case lastReject:
			r.Rag, r.Text = ragRed, ragText(it, "reject")
		case redo > 0:
			r.Rag, r.Text = ragAmber, ragText(it, "reject", "reopen")
		case it.Status == "doing" && ragStalled(it, o.now):
			r.Rag, r.Text = ragAmber, ragText(it, "start")
		default:
			r.Rag, r.Text = ragGreen, ragText(it, "start")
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
func buildRag(w *Workspace, tenants []*Tenant, o *ragOpts, window time.Time) []newsRag {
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
			if r, ok := ragOf(t, it, o, window); ok {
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
		return a.ID < b.ID
	})
	return out
}

// ragBLUF is the bottom-line sentence: the overall mood, the counts, the worst item.
func ragBLUF(rag []newsRag) string {
	var red, amber, green int
	var worst *newsRag
	for i := range rag {
		switch rag[i].Rag {
		case ragRed:
			red++
		case ragAmber:
			amber++
		default:
			green++
		}
		if worst == nil && rag[i].Rag != ragGreen {
			worst = &rag[i] // the list is sorted: the first red, else the first amber
		}
	}
	switch {
	case len(rag) == 0:
		return "Nothing to report."
	case worst == nil:
		return fmt.Sprintf("All on track; %d green.", green)
	}
	var counts []string
	if red > 0 {
		counts = append(counts, fmt.Sprintf("%d red", red))
	}
	if amber > 0 {
		counts = append(counts, fmt.Sprintf("%d amber", amber))
	}
	mood := "Mostly on track"
	if red*2 > len(rag) {
		mood = "Off track"
	}
	return fmt.Sprintf("%s; %s: %s.", mood, strings.Join(counts, ", "), strings.TrimRight(worst.Text, ".!"))
}

// renderRag draws the list: style bluf puts the BLUF line first, style rag is the list alone.
func renderRag(m *newsModel, style, format string) string {
	var b strings.Builder
	if style == "bluf" {
		line := ragBLUF(m.Rag)
		if format == "md" {
			line = "**" + line + "**"
		}
		b.WriteString(line + "\n")
		if len(m.Rag) > 0 {
			b.WriteString("\n")
		}
	}
	for _, r := range m.Rag {
		if format == "md" {
			b.WriteString("- ")
		}
		b.WriteString(ragMarker[r.Rag] + " ")
		if r.Done {
			b.WriteString("Done: ")
		}
		fmt.Fprintf(&b, "%s [%s]\n", r.Text, r.Node)
	}
	return b.String()
}

// newsStyleCommand is mw news --style bluf|rag: one list over the chosen tenants, to stdout (md or text).
func newsStyleCommand(path string, w *Workspace, o map[string]string) error {
	style := o["style"]
	if style != "bluf" && style != "rag" {
		return fmt.Errorf("--style %q: use bluf or rag", style)
	}
	format := value(o, "format", "md")
	if format != "md" && format != "text" {
		return fmt.Errorf("--style %s supports --format md or text for now (not %s)", style, format)
	}
	for _, k := range []string{"out", "release", "force", "full", "width"} {
		if o[k] != "" && o[k] != "false" {
			return fmt.Errorf("--%s cannot be combined with --style (the style prints to stdout)", k)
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
		tenants = newsJobTenants(w, o["job"])
	default: // -A or nothing: every visible tenant (hidden ones only with --archived, as in mw log)
		tenants = shown(w, o)
	}
	opts, err := ragSinceOpts(tenants, o["since"], time.Local)
	if err != nil {
		return err
	}
	opts.archived = o["archived"] == "true"
	m := buildNewsModel(w, newsPart{title: w.Name, tenants: tenants}, nil, newsWindow{rag: opts})
	fmt.Print(renderRag(m, style, format))
	return nil
}
