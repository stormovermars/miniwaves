package mw

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ragTestdata is absolute: the fixtures chdir into a temp dir.
var ragTestdata, _ = filepath.Abs("testdata")

// ragBase is the fixed "now" of the RAG fixtures (the stalled check reads ragNow).
var ragBase = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

func ragStamp(d time.Duration) string { return ragBase.Add(d).Format(time.RFC3339) }

func ragEv(d time.Duration, action, note string) Event {
	return Event{At: ragStamp(d), Action: action, By: "s", Note: note}
}

func ragItem(id, title, status string, evs ...Event) Item {
	it := Item{ID: id, Kind: "task", Title: title, Status: status, Created: ragStamp(-72 * time.Hour), Updated: ragStamp(-time.Hour), Events: evs}
	if len(evs) > 0 {
		it.Updated = evs[len(evs)-1].At
	}
	return it
}

// ragBoard builds a board with two visible tenants and one archived tenant, every state of the RAG rules,
// and one item of "beta" moved to the archive file.
func ragBoard(t *testing.T) string {
	t.Helper()
	old := ragNow
	ragNow = func() time.Time { return ragBase }
	t.Cleanup(func() { ragNow = old })
	oldLocal := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = oldLocal })
	path := inTempDir(t)
	t.Setenv("MW_SESSION", "")
	t.Setenv("MW_TENANT", "")
	runAll(t, []string{"init", "Shop"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"},
		[]string{"tenant", "add", "beta", "Beta"}, []string{"tenant", "add", "old", "Old"})
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := time.Hour
	m := time.Minute
	for i := range w.Tenants {
		tn := &w.Tenants[i]
		tn.Items = nil
		switch tn.Slug {
		case "beta":
			tn.Items = []Item{
				ragItem("TSK-001", "Cart | Android | Totals are rounded wrong", "ready", ragEv(-5*h, "created", ""), ragEv(-4*h, "ready", "")),
				ragItem("TSK-002", "Search | iOS | Results load slowly", "done", ragEv(-6*h, "created", ""), ragEv(-3*h, "start", ""), ragEv(-2*h, "done", "profiled, 40% faster")),
			}
		case "old":
			tn.Items = []Item{ragItem("TSK-001", "Legacy | Web | Old page broken", "blocked", ragEv(-90*h, "created", ""), ragEv(-80*h, "block", ""))}
		default:
			tn.Items = []Item{
				ragItem("TSK-001", "Shop | Android | Checkout crashes on launch", "blocked", ragEv(-9*h, "created", ""), ragEv(-8*h, "start", ""), ragEv(-7*h, "block", "")),
				ragItem("TSK-002", "Shop | iOS | Login screen flickers", "doing", ragEv(-30*h, "created", ""), ragEv(-29*h, "start", ""), ragEv(-28*h, "done", "first try"), ragEv(-27*h, "reject", "still flickers"), ragEv(-26*h, "reopen", ""), ragEv(-10*m, "start", "")),
				ragItem("TSK-003", "Shop | iOS | Receipt email is empty", "ready", ragEv(-20*h, "created", ""), ragEv(-19*h, "start", ""), ragEv(-18*h, "done", ""), ragEv(-17*h, "reject", "")),
				ragItem("TSK-004", "Shop | Web | Add dark mode", "doing", ragEv(-2*h, "created", ""), ragEv(-5*m, "start", "")),
				ragItem("TSK-005", "Shop | Web | Migrate the settings page", "doing", ragEv(-9*h, "created", ""), ragEv(-3*h, "start", "")),
				ragItem("TSK-006", "Shop | iOS | Show order history", "ready", ragEv(-9*h, "created", ""), ragEv(-8*h, "ready", "")),
				ragItem("TSK-007", "Shop | Web | Ship the new home page", "done", ragEv(-9*h, "created", ""), ragEv(-4*h, "start", ""), ragEv(-1*h, "done", "live on all regions, checked by hand and by test run")),
				ragItem("TSK-008", "Shop | Web | Fix old typo", "done", ragEv(-400*h, "created", ""), ragEv(-390*h, "done", "fixed")),
				ragItem("TSK-009", "Shop | Web | Idea for later", "inbox", ragEv(-1*h, "created", "")),
			}
			tn.Items[0].StartedOn = "node-a"
			tn.Items[1].StartedOn = "node-b"
		}
		tn.Next = map[string]int{"TSK": 20}
	}
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
	runAll(t, []string{"archive", "-t", "beta", "TSK-002"}, []string{"tenant", "archive", "old"})
	return path
}

func ragOut(t *testing.T, args ...string) string {
	t.Helper()
	return captureOutput(t, func() { runAll(t, append([]string{"news"}, args...)) })
}

func ragGolden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join(ragTestdata, "golden", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil || string(want) != got {
		t.Fatalf("%s differs:\n--- got\n%s--- want\n%s", p, got, want)
	}
}

func ragFind(rag []newsRag, tenant, id string) *newsRag {
	for i := range rag {
		if rag[i].Tenant == tenant && rag[i].ID == id {
			return &rag[i]
		}
	}
	return nil
}

func ragModel(t *testing.T, path string, o *ragOpts) *newsModel {
	t.Helper()
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	return buildNewsModel(w, newsPart{title: w.Name, tenants: shown(w, map[string]string{})}, nil, newsWindow{rag: o})
}

func TestRagRules(t *testing.T) {
	path := ragBoard(t)
	o, err := ragSinceOpts(nil, "2026-10-20", time.UTC) // local midnight of the base day
	if err != nil {
		t.Fatal(err)
	}
	o.now = ragBase
	m := ragModel(t, path, o)
	want := map[string]string{
		"shop/TSK-001": ragRed,   // blocked
		"shop/TSK-002": ragAmber, // rejected, reopened, started again: amber, not red (the last event is start)
		"shop/TSK-003": ragRed,   // the last event is a reject
		"shop/TSK-004": ragGreen, // fresh doing
		"shop/TSK-005": ragAmber, // doing for 9h: stalled
		"shop/TSK-006": ragGreen, // ready
		"shop/TSK-007": ragGreen, // done since the cursor
	}
	for k, rag := range want {
		p := strings.SplitN(k, "/", 2)
		r := ragFind(m.Rag, p[0], p[1])
		if r == nil || r.Rag != rag {
			t.Errorf("%s: want %s, got %+v", k, rag, r)
		}
	}
	for _, k := range []string{"shop/TSK-008", "shop/TSK-009", "beta/TSK-002", "old/TSK-001"} {
		p := strings.SplitN(k, "/", 2)
		if r := ragFind(m.Rag, p[0], p[1]); r != nil {
			t.Errorf("%s must not be listed: %+v", k, r)
		}
	}
	if r := ragFind(m.Rag, "shop", "TSK-007"); r == nil || !r.Done {
		t.Errorf("a done item is shown as Done: %+v", r)
	}
	// the order: red, amber, green, each by tenant and id
	var ids []string
	for _, r := range m.Rag {
		ids = append(ids, r.Tenant+"/"+r.ID)
	}
	if got := strings.Join(ids, " "); got != "shop/TSK-001 shop/TSK-003 shop/TSK-002 shop/TSK-005 beta/TSK-001 shop/TSK-004 shop/TSK-006 shop/TSK-007" {
		t.Errorf("order: %s", got)
	}
}

func TestRagRejectReopenStartIsAmber(t *testing.T) {
	path := ragBoard(t)
	o, _ := ragSinceOpts(nil, "", time.UTC)
	o.now = ragBase
	r := ragFind(ragModel(t, path, o).Rag, "shop", "TSK-002")
	if r == nil || r.Rag != ragAmber || r.Text != "still flickers" {
		t.Fatalf("reject, reopen, start: %+v", r)
	}
}

func TestRagBlockedAndLastRejectAreRed(t *testing.T) {
	path := ragBoard(t)
	o, _ := ragSinceOpts(nil, "", time.UTC)
	o.now = ragBase
	m := ragModel(t, path, o)
	for _, id := range []string{"TSK-001", "TSK-003"} {
		if r := ragFind(m.Rag, "shop", id); r == nil || r.Rag != ragRed {
			t.Errorf("%s: %+v", id, r)
		}
	}
}

func TestRagArchivedExcluded(t *testing.T) {
	path := ragBoard(t)
	_ = path
	def := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-A")
	if strings.Contains(def, "Results load slowly") || strings.Contains(def, "Old page broken") {
		t.Fatalf("archived item or tenant listed without --archived:\n%s", def)
	}
	arch := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-A", "--archived")
	if !strings.Contains(arch, "profiled, 40% faster") || !strings.Contains(arch, "Old page broken") {
		t.Fatalf("--archived must include the archived item and tenant:\n%s", arch)
	}
	// a single tenant (-t) with --archived: its archive file only
	one := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-t", "beta", "--archived")
	if !strings.Contains(one, "profiled, 40% faster") || strings.Contains(one, "Old page broken") || strings.Contains(one, "Checkout") {
		t.Fatalf("-t beta --archived:\n%s", one)
	}
}

func TestRagSinceDSTBoundary(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Skip("no tz database: ", err)
	}
	// 2026-10-25 is the 25-hour day: clocks go back from 04:00 EEST to 03:00 EET
	cases := map[string]string{
		"2026-10-25":       "2026-10-24T21:00:00Z", // midnight still EEST (+03)
		"2026-10-26":       "2026-10-25T22:00:00Z", // midnight is EET (+02)
		"2026-10-26T08:30": "2026-10-26T06:30:00Z",
		"2026-10-25T03:30": "2026-10-25T01:30:00Z", // the repeated hour: the first (EEST) reading
	}
	for in, want := range cases {
		got, ok := parseSinceDate(in, loc)
		if !ok || got.Format(time.RFC3339) != want {
			t.Errorf("%s: got %v %v, want %s", in, got, ok, want)
		}
	}
	if _, ok := parseSinceDate("start", loc); ok {
		t.Error("start is a cursor, not a date")
	}
	// the day after the change starts at 22:00Z: a done at 21:59Z is before it, one at 22:01Z after
	o, err := ragSinceOpts(nil, "2026-10-26", loc)
	if err != nil {
		t.Fatal(err)
	}
	before := ragItem("TSK-001", "x", "done", Event{At: "2026-10-25T21:59:00Z", Action: "done"})
	after := ragItem("TSK-002", "x", "done", Event{At: "2026-10-25T22:01:00Z", Action: "done"})
	if o.doneSince("t", before, time.Time{}) || !o.doneSince("t", after, time.Time{}) {
		t.Fatal("--since 2026-10-26 in Europe/Bucharest must cut at 22:00Z")
	}
}

func TestRagSinceCursor(t *testing.T) {
	path := ragBoard(t)
	w, _ := load(path)
	// the cursor a full read returns delivers nothing newer: no item is "done since"
	_, cur, err := logSince(shown(w, map[string]string{}), "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	o, err := ragSinceOpts(shown(w, map[string]string{}), cur, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if o.doneKeys["shop/TSK-007"] {
		t.Fatalf("cursor after the done event still lists it: %v", o.doneKeys)
	}
	if _, err := ragSinceOpts(nil, "not-a-cursor!", time.UTC); err == nil {
		t.Fatal("a bad --since must fail")
	}
	// "start": every done item
	o, _ = ragSinceOpts(shown(w, map[string]string{}), "start", time.UTC)
	if !o.doneKeys["shop/TSK-007"] || !o.doneKeys["shop/TSK-008"] {
		t.Fatalf("start: %v", o.doneKeys)
	}
}

func TestNewsStyleBLUFGolden(t *testing.T) {
	ragBoard(t)
	got := ragOut(t, "--style", "bluf", "--since", "2026-10-20", "-t", "shop")
	ragGolden(t, "news-style-bluf.txt", got)
	lines := strings.Split(got, "\n")
	if !strings.HasPrefix(lines[0], "**Mostly on track; 2 red, 2 amber:") {
		t.Fatalf("BLUF first: %q", lines[0])
	}
}

func TestNewsStyleRagGolden(t *testing.T) {
	ragBoard(t)
	ragGolden(t, "news-style-rag.txt", ragOut(t, "--style", "rag", "--format", "text", "--since", "2026-10-20", "-A"))
}

func TestNewsStyleBLUFLine(t *testing.T) {
	cases := []struct {
		rag  []newsRag
		want string
	}{
		{nil, "Nothing to report."},
		{[]newsRag{{Rag: ragGreen, Text: "a"}}, "All on track; 1 green."},
		{[]newsRag{{Rag: ragRed, Text: "Alpha app crashes on launch"}, {Rag: ragGreen}, {Rag: ragGreen}}, "Mostly on track; 1 red: Alpha app crashes on launch."},
		{[]newsRag{{Rag: ragAmber, Text: "Slow"}, {Rag: ragGreen}}, "Mostly on track; 1 amber: Slow."},
		{[]newsRag{{Rag: ragRed, Text: "A"}, {Rag: ragRed, Text: "B"}, {Rag: ragGreen}}, "Off track; 2 red: A."},
	}
	for _, c := range cases {
		if got := ragBLUF(c.rag); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestNewsStyleErrors(t *testing.T) {
	ragBoard(t)
	for _, args := range [][]string{
		{"--style", "loud"},
		{"--style", "rag", "--format", "json"},
		{"--style", "rag", "--format", "html"},
		{"--style", "rag", "-o", "x.md"},
		{"--style", "rag", "--release"},
		{"--style", "rag", "-A", "-t", "shop"},
		{"--since", "2026-10-20"},
		{"-A"},
		{"--archived"},
	} {
		if err := run(append([]string{"news"}, args...)); err == nil {
			t.Errorf("mw news %v must fail", args)
		}
	}
}

// the model without --style carries no RAG list, and the json model never does
func TestNewsDefaultUnchangedByRag(t *testing.T) {
	newsBoard(t)
	if m := decodeModel(t, newsOut(t, "--job", "tiny", "--format", "json")); m.Rag != nil {
		t.Fatal("rag leaked into the json model")
	}
	if out := newsOut(t, "--job", "tiny", "--format", "json"); strings.Contains(out, "\"rag\"") || strings.Contains(out, "Rag") {
		t.Fatal("rag field in json")
	}
}
