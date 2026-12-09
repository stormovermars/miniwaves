package mw

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Token usage per row (STR-194). A usage record is a "cost" event on the row (Event.Tokens, Event.Model); no
// schema change. mw sums the records per row and rolls them up through parents and, for a wave, its members.

const maxTokens = 10_000_000_000

var tokensRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)([kKmM]?)$`)

// parseTokens reads 48211, 48k, 1.2M (k = 1000, M = 1 000 000, any case) as a whole number of tokens > 0.
func parseTokens(s string) (int, error) {
	m := tokensRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, coded("USAGE", fmt.Errorf("--tokens %q: want a number like 48211, 48k or 1.2M", s))
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, coded("USAGE", fmt.Errorf("--tokens %q: not a number", s))
	}
	switch strings.ToLower(m[2]) {
	case "k":
		f *= 1000
	case "m":
		f *= 1_000_000
	}
	f = math.Round(f)
	if f < 1 {
		return 0, coded("USAGE", fmt.Errorf("--tokens %q: must be greater than 0", s))
	}
	if f > maxTokens {
		return 0, coded("USAGE", fmt.Errorf("--tokens %q: more than %d tokens", s, int64(maxTokens)))
	}
	return int(f), nil
}

// fmtTokens: 950, 48.2k (one decimal, ".0" dropped), 1.84M (two decimals, trailing zeros dropped).
func fmtTokens(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 999_950:
		return strings.TrimSuffix(strconv.FormatFloat(float64(n)/1000, 'f', 1, 64), ".0") + "k"
	}
	s := strconv.FormatFloat(float64(n)/1_000_000, 'f', 2, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s + "M"
}

// costFlags is the validated --tokens/--model/--note of a command; has is false when --tokens was not given.
type costFlags struct {
	tokens      int
	model, note string
	has         bool
}

// costFlagsOf validates the usage options. args are the command's raw arguments (to refuse a repeated --tokens).
func costFlagsOf(o map[string]string, args []string) (costFlags, error) {
	var c costFlags
	_, hasT := o["tokens"]
	if !hasT {
		if _, hasM := o["model"]; hasM {
			return c, coded("USAGE", errors.New("--model needs --tokens"))
		}
		return c, nil
	}
	n := 0
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--tokens" {
			n++
		}
	}
	if n > 1 {
		return c, coded("USAGE", errors.New("--tokens may be given once per command"))
	}
	t, err := parseTokens(o["tokens"])
	if err != nil {
		return c, err
	}
	c.tokens, c.has, c.note = t, true, strings.TrimSpace(o["note"])
	c.model = strings.TrimSpace(o["model"])
	if utf8.RuneCountInString(c.model) > 40 || strings.ContainsAny(c.model, " \t\n") {
		return c, coded("USAGE", errors.New("--model: at most 40 characters, no spaces"))
	}
	return c, nil
}

// archivedCostErr is the "ID is archived" refusal for a command that records usage on an archived row. It is nil
// when --tokens was not given (the command keeps its own not-found error) or the row is not archived.
func archivedCostErr(path, slug, id string, c costFlags) error {
	if !c.has {
		return nil
	}
	if _, ok := archivedItem(path, slug, id); ok {
		id = strings.ToUpper(id)
		return fmt.Errorf("%s is archived: mw restore %s first", id, id)
	}
	return nil
}

// addCostEvent appends a cost event to the row. It never touches Updated or the session.
func addCostEvent(it *Item, by, note string, c costFlags) {
	at := time.Now().UTC().Format(time.RFC3339Nano)
	it.Events = append(it.Events, Event{At: at, Action: "cost", By: by, Note: strings.TrimSpace(note), Tokens: c.tokens, Model: c.model})
}

// eventText is the note column of an event: a cost event reads "+48.2k sonnet NOTE".
func eventText(e Event) string {
	if e.Action != "cost" || e.Tokens == 0 {
		return e.Note
	}
	s := "+" + fmtTokens(e.Tokens)
	if e.Model != "" {
		s += " " + e.Model
	}
	if e.Note != "" {
		s += " " + e.Note
	}
	return s
}

// ---- rollup ----

type costNode struct {
	it       Item
	archived bool
	own      int
	records  int
	models   map[string]int
}

type costIndex struct {
	tenant string
	nodes  map[string]*costNode
	order  []string // board order, then archive
}

// costIndexOf reads the tenant's board rows and, when it has one, its archive file (archived usage was spent).
func costIndexOf(path string, t *Tenant) (*costIndex, error) {
	x := &costIndex{tenant: t.Slug, nodes: map[string]*costNode{}}
	add := func(it Item, archived bool) {
		if _, dup := x.nodes[it.ID]; dup {
			return // a stale archive copy of a row that is back on the board
		}
		n := &costNode{it: it, archived: archived, models: map[string]int{}}
		for _, e := range it.Events {
			if e.Action == "cost" && e.Tokens > 0 {
				n.own += e.Tokens
				n.records++
				m := e.Model
				if m == "" {
					m = "unspecified"
				}
				n.models[m] += e.Tokens
			}
		}
		x.nodes[it.ID] = n
		x.order = append(x.order, it.ID)
	}
	for _, it := range t.Items {
		add(it, false)
	}
	a, err := loadArchive(path, t.Slug)
	if err != nil {
		return nil, err
	}
	for _, it := range a.Items {
		add(it, true)
	}
	return x, nil
}

// children are the rows under id: its parent-children, plus (for a wave, withWave) its members.
func (x *costIndex) children(id string, withWave bool) []string {
	var out []string
	for _, cid := range x.order {
		c := x.nodes[cid].it
		if c.Parent == id || (withWave && c.Wave == id && c.Kind != "wave") {
			out = append(out, cid)
		}
	}
	return out
}

type costTree struct {
	id       string
	total    int
	kids     []*costTree
	models   map[string]int // the subtree's usage by model
	rows     int            // descendants with their own usage
	records  int            // own records of this row only
	own      int
	archived bool
}

// treeOf rolls usage up from id. Each row is counted once (first reach wins), cycles are guarded; the kids of
// every level are sorted by total, biggest first. Only a wave root follows wave membership.
func (x *costIndex) treeOf(id string) *costTree {
	seen := map[string]bool{}
	var walk func(id string, wave bool) *costTree
	walk = func(id string, wave bool) *costTree {
		seen[id] = true
		n := x.nodes[id]
		t := &costTree{id: id, own: n.own, total: n.own, records: n.records, archived: n.archived, models: map[string]int{}}
		for m, v := range n.models {
			t.models[m] += v
		}
		for _, cid := range x.children(id, wave) {
			if seen[cid] {
				continue
			}
			k := walk(cid, false)
			t.kids = append(t.kids, k)
			t.total += k.total
			if k.own > 0 {
				t.rows++
			}
			t.rows += k.rows
			for m, v := range k.models {
				t.models[m] += v
			}
		}
		sort.SliceStable(t.kids, func(i, j int) bool { return t.kids[i].total > t.kids[j].total })
		return t
	}
	return walk(id, x.nodes[id].it.Kind == "wave")
}

// topLevel lists the rows no other row on the board or in the archive is the parent of.
func (x *costIndex) topLevel() []string {
	var out []string
	for _, id := range x.order {
		p := x.nodes[id].it.Parent
		if _, ok := x.nodes[p]; p == "" || !ok {
			out = append(out, id)
		}
	}
	return out
}

// parentTotal is a top-level row's total through parent links only (the totals and the top list never count
// a wave's members twice).
func (x *costIndex) parentTotal(id string) int {
	seen := map[string]bool{id: true}
	total := x.nodes[id].own
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range x.children(cur, false) {
			if !seen[c] {
				seen[c] = true
				total += x.nodes[c].own
				queue = append(queue, c)
			}
		}
	}
	return total
}

func modelLine(models map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var l []kv
	for k, v := range models {
		l = append(l, kv{k, v})
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].v != l[j].v {
			return l[i].v > l[j].v
		}
		return l[i].k < l[j].k
	})
	var parts []string
	for _, e := range l {
		parts = append(parts, e.k+" "+fmtTokens(e.v))
	}
	return strings.Join(parts, " · ")
}

// ---- mw cost ----

type costRowJSON struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	Own      int    `json:"own"`
	Total    int    `json:"total"`
	Archived bool   `json:"archived"`
}

type costDoc struct {
	Tenant   string         `json:"tenant"`
	ID       string         `json:"id"`
	Own      int            `json:"own"`
	Children int            `json:"children"`
	Total    int            `json:"total"`
	Estimate int            `json:"estimate,omitempty"`
	Records  int            `json:"records"`
	ByModel  map[string]int `json:"by_model"`
	Rows     []costRowJSON  `json:"rows"`
}

// costDocOf builds the document of row id; tree is its rolled-up tree (x.treeOf(id)), nil to build it here.
func costDocOf(x *costIndex, id string, tree *costTree) costDoc {
	t := tree
	if t == nil {
		t = x.treeOf(id)
	}
	n := x.nodes[id]
	d := costDoc{Tenant: x.tenant, ID: id, Own: t.own, Children: t.total - t.own, Total: t.total, Records: t.records, ByModel: t.models, Rows: []costRowJSON{}}
	if n.it.Cost > 0 {
		d.Estimate = n.it.Cost * 1000
	}
	var add func(k *costTree)
	add = func(k *costTree) {
		for _, c := range k.kids {
			if c.total > 0 {
				it := x.nodes[c.id].it
				d.Rows = append(d.Rows, costRowJSON{it.ID, it.Kind, it.Status, compactText(it.Title, 72), c.own, c.total, c.archived})
				add(c)
			}
		}
	}
	add(t)
	return d
}

func costCommand(path string, w *Workspace, args []string) error {
	o, pos, err := options(args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return coded("USAGE", fmt.Errorf("usage: mw cost [-t SLUG|-A] [ID] [-j] | mw cost ID --tokens N [--model M] [--note TEXT]"))
	}
	_, hasTokens := o["tokens"]
	_, hasModel := o["model"]
	_, hasNote := o["note"]
	if hasTokens || hasModel || hasNote {
		return recordCost(path, w, o, pos, args)
	}
	if len(pos) == 1 {
		if err := allowOptions(o, "tenant", "session", "json", "all"); err != nil {
			return coded("USAGE", err)
		}
		if o["all"] == "true" {
			return coded("USAGE", errors.New("mw cost ID takes -t, not -A"))
		}
		t, err := selectTenant(w, o)
		if err != nil {
			return err
		}
		x, err := costIndexOf(path, t)
		if err != nil {
			return err
		}
		id := strings.ToUpper(pos[0])
		if _, ok := x.nodes[id]; !ok {
			return fmt.Errorf("item %s not found", id)
		}
		tr := x.treeOf(id)
		d := costDocOf(x, id, tr)
		if o["json"] == "true" {
			return printJSON(d)
		}
		printCostTree(x, id, d, tr)
		return nil
	}
	if err := allowOptions(o, "tenant", "session", "json", "all", "limit", "full"); err != nil {
		return err
	}
	return costTop(path, w, o)
}

func printCostTree(x *costIndex, id string, d costDoc, t *costTree) {
	n := x.nodes[id]
	head := fmt.Sprintf("%s  %s  %s  %s", id, n.it.Kind, n.it.Status, compactText(n.it.Title, 72))
	if n.archived {
		head += " (archived)"
	}
	fmt.Println(head)
	rec := "records"
	if d.Records == 1 {
		rec = "record"
	}
	rows := "rows"
	if t.rows == 1 {
		rows = "row"
	}
	wv := max(len(fmtTokens(d.Own)), len(fmtTokens(d.Children)), len(fmtTokens(d.Total)))
	fmt.Printf("  %-9s %*s   (%d %s)\n", "own", wv, fmtTokens(d.Own), d.Records, rec)
	fmt.Printf("  %-9s %*s   (%d %s)\n", "children", wv, fmtTokens(d.Children), t.rows, rows)
	line := fmt.Sprintf("  %-9s %*s", "total", wv, fmtTokens(d.Total))
	if d.Estimate > 0 {
		line += "   estimate " + fmtTokens(d.Estimate)
	}
	fmt.Println(line)
	if len(t.models) > 0 {
		fmt.Printf("  %-9s %s\n", "by model", modelLine(t.models))
	}
	var walk func(k *costTree, depth int)
	walk = func(k *costTree, depth int) {
		for _, c := range k.kids {
			if c.total == 0 {
				continue
			}
			it := x.nodes[c.id].it
			s := fmt.Sprintf("%s%s  %s  %s  %s  %s", strings.Repeat("  ", depth), it.ID, it.Kind, it.Status, fmtTokens(c.total), compactText(it.Title, 60))
			if c.archived {
				s += " (archived)"
			}
			fmt.Println(s)
			walk(c, depth+1)
		}
	}
	walk(t, 0)
}

type costTopRow struct {
	Tenant string `json:"tenant"`
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Title  string `json:"title"`
	Total  int    `json:"total"`
}

type costTopDoc struct {
	Total       int            `json:"total"`
	RowsWithUse int            `json:"rows_with_usage"`
	ByTenant    map[string]int `json:"by_tenant"`
	ByModel     map[string]int `json:"by_model"`
	Top         []costTopRow   `json:"top"`
}

// costTopOf sums the tenant's usage and ranks its top-level rows by rolled-up total (rows with 0 are left out).
func costTopOf(x *costIndex) (total, rows int, models map[string]int, top []costTopRow) {
	models = map[string]int{}
	for _, id := range x.order {
		n := x.nodes[id]
		total += n.own
		if n.own > 0 {
			rows++
		}
		for m, v := range n.models {
			models[m] += v
		}
	}
	for _, id := range x.topLevel() {
		if tt := x.parentTotal(id); tt > 0 {
			it := x.nodes[id].it
			top = append(top, costTopRow{x.tenant, id, it.Kind, it.Status, compactText(it.Title, 72), tt})
		}
	}
	return
}

func costTop(path string, w *Workspace, o map[string]string) error {
	var tenants []*Tenant
	if o["all"] == "true" {
		if o["tenant"] != "" || o["session"] != "" {
			return errors.New("mw cost -A cannot be combined with -t or -s")
		}
		for _, t := range shown(w, o) {
			announceTenant(w, t)
			tenants = append(tenants, t)
		}
	} else {
		t, err := selectTenant(w, o)
		if err != nil {
			return err
		}
		tenants = []*Tenant{t}
	}
	limit := 15
	if o["limit"] != "" {
		n, e := strconv.Atoi(o["limit"])
		if e != nil || n < 1 {
			return coded("USAGE", errors.New("-n needs a positive number"))
		}
		limit = n
	}
	if o["full"] == "true" {
		limit = 0
	}
	d := costTopDoc{ByTenant: map[string]int{}, ByModel: map[string]int{}, Top: []costTopRow{}}
	var order []string
	for _, t := range tenants {
		x, err := costIndexOf(path, t)
		if err != nil {
			return err
		}
		tot, rows, models, top := costTopOf(x)
		if tot == 0 {
			continue
		}
		d.Total += tot
		d.RowsWithUse += rows
		d.ByTenant[t.Slug] = tot
		order = append(order, t.Slug)
		for m, v := range models {
			d.ByModel[m] += v
		}
		d.Top = append(d.Top, top...)
	}
	sort.SliceStable(d.Top, func(i, j int) bool {
		if d.Top[i].Total != d.Top[j].Total {
			return d.Top[i].Total > d.Top[j].Total
		}
		if d.Top[i].Tenant != d.Top[j].Tenant {
			return d.Top[i].Tenant < d.Top[j].Tenant
		}
		return d.Top[i].ID < d.Top[j].ID
	})
	if limit > 0 && len(d.Top) > limit {
		d.Top = d.Top[:limit]
	}
	if o["json"] == "true" {
		return printJSON(d)
	}
	if d.Total == 0 {
		fmt.Println("no token usage recorded")
		return nil
	}
	sort.SliceStable(order, func(i, j int) bool { return d.ByTenant[order[i]] > d.ByTenant[order[j]] })
	head := fmt.Sprintf("tokens recorded: %s in %d rows", fmtTokens(d.Total), d.RowsWithUse)
	if o["all"] == "true" {
		var parts []string
		for _, s := range order {
			parts = append(parts, s+" "+fmtTokens(d.ByTenant[s]))
		}
		head += " (" + strings.Join(parts, ", ") + ")"
	}
	fmt.Println(head)
	wi, wt, wn := 0, 0, 0
	for _, r := range d.Top {
		wi, wt, wn = max(wi, len(r.ID)), max(wt, len(r.Tenant)), max(wn, len(fmtTokens(r.Total)))
	}
	for _, r := range d.Top {
		fmt.Printf("%-*s  %-*s  %-7s  %*s  %s\n", wi, r.ID, wt, r.Tenant, r.Kind, wn, fmtTokens(r.Total), compactText(r.Title, 60))
	}
	return nil
}

// recordCost is mw cost ID --tokens N [--model M] [--note TEXT]: one cost event; status, owner, judgement and
// Updated stay as they are, and no session is touched.
func recordCost(path string, w *Workspace, o map[string]string, pos []string, args []string) error {
	if err := allowOptions(o, "tenant", "session", "json", "tokens", "model", "note"); err != nil {
		return err
	}
	c, err := costFlagsOf(o, args)
	if err != nil {
		return err
	}
	if !c.has {
		return coded("USAGE", errors.New("--note needs --tokens"))
	}
	if len(pos) != 1 {
		return coded("USAGE", errors.New("usage: mw cost ID --tokens N [--model M] [--note TEXT] [-t SLUG] [-s NAME]"))
	}
	t, err := selectTenant(w, o)
	if err != nil {
		return err
	}
	it, err := itemByID(t, pos[0])
	if err != nil {
		if e := archivedCostErr(path, t.Slug, pos[0], costFlags{has: true}); e != nil {
			return e
		}
		return err
	}
	addCostEvent(it, value(o, "session", os.Getenv("MW_SESSION")), c.note, c)
	if err := save(path, w); err != nil {
		return err
	}
	x, err := costIndexOf(path, t)
	if err != nil {
		return err
	}
	if o["json"] == "true" {
		return printJSON(costDocOf(x, it.ID, nil))
	}
	fmt.Printf("[%s] %s cost +%s tokens (row %s)\n", t.Slug, it.ID, fmtTokens(c.tokens), fmtTokens(x.nodes[it.ID].own))
	return nil
}

// ---- other views ----

// boardTokensLine is the extra mw board line "tokens: 1.84M · top STR-194 420k, ...", empty with no usage.
func boardTokensLine(t *Tenant) string {
	if t.board == "" {
		return ""
	}
	x, err := costIndexOf(t.board, t)
	if err != nil {
		return ""
	}
	total, _, _, top := costTopOf(x)
	if total == 0 {
		return ""
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].Total > top[j].Total })
	var parts []string
	for i, r := range top {
		if i == 3 {
			break
		}
		parts = append(parts, r.ID+" "+fmtTokens(r.Total))
	}
	if len(parts) == 0 { // a parent cycle leaves no top-level row
		return "tokens: " + fmtTokens(total)
	}
	return "tokens: " + fmtTokens(total) + " · top " + strings.Join(parts, ", ")
}

// showTokens returns the row's own and rolled-up usage for mw show (0, 0 when nothing is recorded).
func showTokens(path string, t *Tenant, it Item) (own, total int) {
	x, err := costIndexOf(path, t)
	if err != nil {
		return 0, 0
	}
	if _, ok := x.nodes[it.ID]; !ok { // an archived row read from the archive but absent from the index cannot happen; be safe
		return 0, 0
	}
	tr := x.treeOf(it.ID)
	return tr.own, tr.total
}
