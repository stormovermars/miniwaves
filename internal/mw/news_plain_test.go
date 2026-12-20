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
	out := captureOutput(t, func() { runAll(t, []string{"news", "--style", "bluf", "--since", "2000-01-01"}) })
	if !strings.Contains(out, "Done: Alpha 1.0 is live") {
		t.Fatalf("rendered line:\n%s", out)
	}
	if it := plainItem(t, path, "shop", "TSK-001"); !strings.HasSuffix(it.Events[len(it.Events)-1].Note, "; says: Alpha 1.0 is live") || it.Events[len(it.Events)-1].Action != "done" {
		t.Fatalf("done event lacks says: %+v", it.Events)
	}
	runAll(t, []string{"start", "TSK-002"}, []string{"done", "TSK-002", "ran unit tests"})
	if it := plainItem(t, path, "shop", "TSK-002"); it.Outcome != "" {
		t.Fatalf("outcome without --says: %q", it.Outcome)
	}
}

func TestRagLinesUsePlainAndOutcome(t *testing.T) {
	ragBoard(t)
	runAll(t,
		[]string{"edit", "-t", "shop", "TSK-001", "plain=Checkout crashes when the app opens"},
		[]string{"edit", "-t", "shop", "TSK-007", "outcome=The new home page is live"},
		[]string{"edit", "-t", "shop", "TSK-004", "plain=Dark mode is being added"},
	)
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

func TestSaysDashClears(t *testing.T) {
	path := inTempDir(t)
	runAll(t, []string{"init", "Shop"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"},
		[]string{"add", "task", "Alpha"}, []string{"edit", "TSK-001", "outcome=old"})
	runAll(t, []string{"start", "TSK-001"}, []string{"edit", "TSK-001", "outcome=Old news"},
		[]string{"done", "TSK-001", "checked", "--says", "-"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "" {
		t.Fatalf("--says - left %q", it.Outcome)
	}
}

func withOutcome(t *testing.T, path, status string, evs ...Event) {
	t.Helper()
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	it, _ := itemByID(&w.Tenants[0], "TSK-001")
	it.Status, it.Outcome, it.Events = status, "Alpha 1.0 is live", evs
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
}

func plainBoard(t *testing.T) string {
	path := inTempDir(t)
	runAll(t, []string{"init", "Shop"}, []string{"gate", "level", "trust", "--workspace", "--by", "t"},
		[]string{"add", "task", "Alpha"})
	return path
}

func TestReopenRejectReleaseClearOutcome(t *testing.T) {
	path := plainBoard(t)
	d := Event{At: "2026-01-01T00:00:00Z", Action: "done", By: "s"}
	withOutcome(t, path, "done", d)
	runAll(t, []string{"reopen", "TSK-001"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "" {
		t.Fatalf("reopen kept %q", it.Outcome)
	}
	withOutcome(t, path, "done", d)
	runAll(t, []string{"reject", "TSK-001", "not right", "--by", "me"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "" {
		t.Fatalf("reject kept %q", it.Outcome)
	}
	withOutcome(t, path, "doing", d)
	w, _ := load(path)
	it, _ := itemByID(&w.Tenants[0], "TSK-001")
	it.Assignee = "s1"
	s := &Session{ID: "s1", Tenant: w.Tenants[0].Slug}
	releaseSession(w, s, "stopped", "t")
	if it.Outcome != "" || it.Status != "ready" {
		t.Fatalf("release kept %q", it.Outcome)
	}
}

func TestDoneWithoutSaysDropsStaleOutcome(t *testing.T) {
	path := plainBoard(t)
	set := Event{At: "2026-01-01T01:00:00Z", Action: "edit", By: "b", Note: "outcome=Alpha 1.0 is live"}
	reopen := Event{At: "2026-01-01T02:00:00Z", Action: "reopen", By: "a"}
	// machine A reopened after machine B set the outcome: the merged row keeps the outcome but it is stale
	withOutcome(t, path, "doing", set, reopen)
	runAll(t, []string{"done", "TSK-001", "checked"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "" {
		t.Fatalf("stale outcome kept: %q", it.Outcome)
	}
	// outcome set after the last state event: kept
	withOutcome(t, path, "doing", reopen, Event{At: "2026-01-01T03:00:00Z", Action: "edit", By: "b", Note: "outcome=Alpha 1.0 is live"})
	runAll(t, []string{"done", "TSK-001", "checked"})
	if it := plainItem(t, path, "shop", "TSK-001"); it.Outcome != "Alpha 1.0 is live" {
		t.Fatalf("fresh outcome dropped: %q", it.Outcome)
	}
}

func TestMergeSameFieldLaterWins(t *testing.T) {
	e0 := ev("2026-01-01T00:00:00Z", "created", "")
	mk := func(val, updated string) string {
		return strings.Replace(item("TSK-001", "A", "done", updated, e0+","+ev(updated, "edit", "plain")), `"events"`, `"plain":"`+val+`","events"`, 1)
	}
	base := doc("1", item("TSK-001", "A", "done", "2026-01-01T00:00:00Z", e0))
	ours := doc("1", mk("ours", "2026-01-01T03:00:00Z"))
	theirs := doc("1", mk("theirs", "2026-01-01T04:00:00Z"))
	for _, c := range [][2]string{{ours, theirs}, {theirs, ours}} {
		if it := mrg(t, base, c[0], c[1]).Items[0]; it.Plain != "theirs" {
			t.Fatalf("later writer lost: %q", it.Plain)
		}
	}
}

func TestRagMultiTenantKeepsApp(t *testing.T) {
	ragBoard(t)
	runAll(t,
		[]string{"edit", "-t", "shop", "TSK-001", "plain=Checkout crashes when the app opens"},
		[]string{"edit", "-t", "shop", "TSK-007", "outcome=The new home page is live"},
		[]string{"edit", "-t", "shop", "TSK-008", "outcome=Shop typo is fixed"},
		[]string{"edit", "-t", "beta", "TSK-001", "plain=Beta totals are wrong"},
	)
	got := ragOut(t, "--style", "rag", "--format", "text", "--since", "2026-10-20", "-A")
	ragGolden(t, "news-style-rag-plain-multi.txt", got)
	if strings.Count(got, "Beta Beta") > 0 || !strings.Contains(got, "Beta totals are wrong") || strings.Contains(got, "Beta: Beta totals") {
		t.Fatalf("prefix rule:\n%s", got)
	}
}
