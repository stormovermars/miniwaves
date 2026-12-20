package mw

import (
	"os"
	"strings"
	"testing"
)

func plainItem(t *testing.T, path, tenant, id string) Item {
	t.Helper()
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range w.Tenants {
		if w.Tenants[i].Slug == tenant {
			it, err := itemByID(&w.Tenants[i], id)
			if err != nil {
				t.Fatal(err)
			}
			return *it
		}
	}
	t.Fatalf("no tenant %s", tenant)
	return Item{}
}

func TestEditSetsAndClearsPlain(t *testing.T) {
	path := inTempDir(t)
	runAll(t, []string{"init", "Shop"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"},
		[]string{"add", "task", "Alpha | Android | jargon title"})
	runAll(t, []string{"edit", "TSK-001", "plain=Alpha app crashes on launch"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Plain != "Alpha app crashes on launch" {
		t.Fatalf("plain %q", it.Plain)
	}
	out := captureOutput(t, func() { runAll(t, []string{"show", "TSK-001"}) })
	if !strings.Contains(out, "plain: Alpha app crashes on launch") {
		t.Fatalf("show lacks plain:\n%s", out)
	}
	runAll(t, []string{"edit", "TSK-001", "outcome=Alpha 1.0 is live"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "Alpha 1.0 is live" {
		t.Fatalf("outcome %q", it.Outcome)
	}
	for _, clear := range []string{"plain=-", "plain="} {
		runAll(t, []string{"edit", "TSK-001", "plain=again"})
		runAll(t, []string{"edit", "TSK-001", clear})
		if it := plainItem(t, path, "shop", "TSK-001"); it.Plain != "" {
			t.Fatalf("%s left %q", clear, it.Plain)
		}
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), `"plain"`) {
		t.Fatalf("cleared plain is still written")
	}
}

func TestDoneSaysSetsOutcome(t *testing.T) {
	path := inTempDir(t)
	runAll(t, []string{"init", "Shop"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"},
		[]string{"add", "task", "Alpha | Android | jargon"}, []string{"add", "task", "Beta | iOS | other"})
	runAll(t, []string{"start", "TSK-001"}, []string{"done", "TSK-001", "ran unit tests", "--says", "Alpha 1.0 is live"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "Alpha 1.0 is live" || it.Status != "done" {
		t.Fatalf("%+v", it)
	}
	runAll(t, []string{"start", "TSK-002"}, []string{"done", "TSK-002", "ran unit tests"})
	if it := plainItem(t, path, "shop", "TSK-002"); it.Outcome != "" {
		t.Fatalf("outcome without --says: %q", it.Outcome)
	}
}

func TestRagLinesUsePlainAndOutcome(t *testing.T) {
	path := ragBoard(t)
	runAll(t,
		[]string{"edit", "-t", "shop", "TSK-001", "plain=Checkout crashes when the app opens"},
		[]string{"edit", "-t", "shop", "TSK-007", "outcome=The new home page is live"},
		[]string{"edit", "-t", "shop", "TSK-004", "plain=Dark mode is being added"},
	)
	_ = path
	got := ragOut(t, "--style", "bluf", "--since", "2026-10-20", "-t", "shop")
	ragGolden(t, "news-style-bluf-plain.txt", got)
	if !strings.HasPrefix(got, "**Needs a decision: 2 red, 2 amber: Checkout crashes when the app opens.**") {
		t.Fatalf("BLUF first: %q", strings.SplitN(got, "\n", 2)[0])
	}
	if strings.Contains(got, "Ship the new home page") {
		t.Fatalf("outcome should replace title+verification:\n%s", got)
	}
	// fields empty: the phase-1 lines (golden unchanged)
	ragBoard(t)
	ragGolden(t, "news-style-bluf.txt", ragOut(t, "--style", "bluf", "--since", "2026-10-20", "-t", "shop"))
}

func TestBoardWithoutNewFieldsRoundTrips(t *testing.T) {
	path := inTempDir(t)
	runAll(t, []string{"init", "Shop"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"},
		[]string{"add", "task", "Alpha"}, []string{"edit", "TSK-001", "cost=5"})
	before, _ := os.ReadFile(path)
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatalf("round trip changed the file:\n%s\n---\n%s", before, after)
	}
	if strings.Contains(string(after), `"plain"`) || strings.Contains(string(after), `"outcome"`) {
		t.Fatal("new keys written for an item without them")
	}
}

func TestMergePlainAndOutcomeBothSurvive(t *testing.T) {
	e0 := ev("2026-01-01T00:00:00Z", "created", "")
	withField := func(field, updated, events string) string {
		it := item("TSK-001", "A", "done", updated, events)
		return strings.Replace(it, `"events"`, field+`,"events"`, 1)
	}
	base := doc("1", item("TSK-001", "A", "done", "2026-01-01T00:00:00Z", e0))
	ours := doc("1", withField(`"plain":"Alpha app crashes"`, "2026-01-01T01:00:00Z", e0+","+ev("2026-01-01T01:00:00Z", "edit", "plain")))
	theirs := doc("1", withField(`"outcome":"Alpha 1.0 is live"`, "2026-01-01T02:00:00Z", e0+","+ev("2026-01-01T02:00:00Z", "edit", "outcome")))
	for _, c := range [][2]string{{ours, theirs}, {theirs, ours}} {
		it := mrg(t, base, c[0], c[1]).Items[0]
		if it.Plain != "Alpha app crashes" || it.Outcome != "Alpha 1.0 is live" {
			t.Fatalf("lost a field: %+v", it)
		}
	}
}
