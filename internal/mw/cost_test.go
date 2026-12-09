package mw

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseTokens(t *testing.T) {
	good := map[string]int{"48211": 48211, "48k": 48000, "48K": 48000, "1.2M": 1200000, "1.25m": 1250000, "950": 950, "0.5k": 500, "10000000000": 10000000000, "1.0005k": 1001}
	for in, want := range good {
		if got, err := parseTokens(in); err != nil || got != want {
			t.Errorf("parseTokens(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "0k", "-5", "abc", "1e3", "", " ", "10000000001", "11000M", "k", "1.2.3", "1 000"} {
		if got, err := parseTokens(in); err == nil {
			t.Errorf("parseTokens(%q) = %d, want an error", in, got)
		} else if errCode(err) != "USAGE" {
			t.Errorf("parseTokens(%q) code %s, want USAGE", in, errCode(err))
		}
	}
}

func TestFmtTokens(t *testing.T) {
	for in, want := range map[int]string{0: "0", 950: "950", 1000: "1k", 12000: "12k", 48211: "48.2k", 420500: "420.5k", 999940: "999.9k", 999950: "1M", 1000000: "1M", 1840000: "1.84M", 1200000: "1.2M", 12345678: "12.35M"} {
		if got := fmtTokens(in); got != want {
			t.Errorf("fmtTokens(%d) = %q, want %q", in, got, want)
		}
	}
}

func costBoard(t *testing.T) string {
	path := inTempDir(t)
	t.Setenv("MW_SESSION", "")
	t.Setenv("MW_TENANT", "")
	runAll(t, []string{"init", "Mac"}, []string{"gate", "evidence", "off", "--by", "t"},
		[]string{"add", "task", "inbox row"},                // TSK-001
		[]string{"add", "task", "doing row", "-S", "ready"}, // TSK-002
		[]string{"add", "task", "done row", "-S", "ready"},  // TSK-003
		[]string{"start", "TSK-002"},
		[]string{"start", "TSK-003"}, []string{"done", "TSK-003", "ok"})
	return path
}

func rowEvents(t *testing.T, path, id string) []Event {
	t.Helper()
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	it, err := itemByID(&w.Tenants[0], id)
	if err != nil {
		t.Fatal(err)
	}
	return it.Events
}

func rowOf(t *testing.T, path, id string) Item {
	t.Helper()
	w, _ := load(path)
	it, err := itemByID(&w.Tenants[0], id)
	if err != nil {
		t.Fatal(err)
	}
	return *it
}

func TestCostRecordAnyState(t *testing.T) {
	path := costBoard(t)
	for _, id := range []string{"TSK-001", "TSK-002", "TSK-003"} {
		before := rowOf(t, path, id)
		runAll(t, []string{"cost", id, "--tokens", "48k", "--model", "sonnet", "--note", "worker run"})
		after := rowOf(t, path, id)
		if after.Updated != before.Updated || after.Status != before.Status || after.Assignee != before.Assignee || after.Judged != before.Judged {
			t.Errorf("%s: recording usage changed the row: %+v -> %+v", id, before, after)
		}
		if len(after.Events) != len(before.Events)+1 {
			t.Fatalf("%s: want one more event, got %d -> %d", id, len(before.Events), len(after.Events))
		}
		e := after.Events[len(after.Events)-1]
		if e.Action != "cost" || e.Tokens != 48000 || e.Model != "sonnet" || e.Note != "worker run" {
			t.Errorf("%s: bad cost event %+v", id, e)
		}
	}
	out := captureOutput(t, func() { runAll(t, []string{"cost", "TSK-001", "--tokens", "1.2M"}) })
	if out != "[mac] TSK-001 cost +1.2M tokens (row 1.25M)\n" {
		t.Errorf("record line: %q", out)
	}
	j := captureOutput(t, func() { runAll(t, []string{"cost", "TSK-001", "--tokens", "100", "-j"}) })
	var d costDoc
	if err := json.Unmarshal([]byte(j), &d); err != nil || d.ID != "TSK-001" || d.Own != 1248100 || d.Records != 3 {
		t.Errorf("record -j: %v %+v", err, d)
	}
}

func TestCostRecordRefusals(t *testing.T) {
	path := costBoard(t)
	runAll(t, []string{"archive", "-t", "mac", "TSK-001"})
	snap := func() string { b, _ := os.ReadFile(path); return string(b) }
	before := snap()
	for name, args := range map[string][]string{
		"archived":     {"cost", "-t", "mac", "TSK-001", "--tokens", "5k"},
		"model alone":  {"cost", "TSK-002", "--model", "opus"},
		"zero":         {"cost", "TSK-002", "--tokens", "0"},
		"negative":     {"cost", "TSK-002", "--tokens", "-5"},
		"text":         {"cost", "TSK-002", "--tokens", "abc"},
		"too big":      {"cost", "TSK-002", "--tokens", "20000M"},
		"twice":        {"cost", "TSK-002", "--tokens", "5", "--tokens", "6"},
		"model spaces": {"cost", "TSK-002", "--tokens", "5", "--model", "a b"},
		"done model":   {"done", "TSK-002", "ok", "--model", "opus"},
		"done zero":    {"done", "TSK-002", "ok", "--tokens", "0"},
		"note twice":   {"note", "TSK-002", "hi", "--tokens", "5", "--tokens", "6"},
		"note model":   {"note", "TSK-002", "hi", "--model", "opus"},
		"ready tokens": {"ready", "TSK-002", "--tokens", "5"},
	} {
		err := run(args)
		if err == nil {
			t.Errorf("%s: want an error", name)
			continue
		}
		if name != "archived" && name != "ready tokens" && errCode(err) != "USAGE" {
			t.Errorf("%s: code %s (%v), want USAGE", name, errCode(err), err)
		}
		if name == "archived" && !strings.Contains(err.Error(), "TSK-001 is archived: mw restore TSK-001 first") {
			t.Errorf("archived: %v", err)
		}
	}
	if snap() != before {
		t.Error("a refused command wrote the board")
	}
}

func TestDoneAndNoteTokens(t *testing.T) {
	path := costBoard(t)
	runAll(t, []string{"done", "TSK-002", "verified", "--tokens", "21k", "--model", "haiku"})
	ev := rowEvents(t, path, "TSK-002")
	n := len(ev)
	if n < 2 || ev[n-2].Action != "done" || ev[n-1].Action != "cost" || ev[n-1].Tokens != 21000 || ev[n-1].Model != "haiku" || ev[n-1].By != ev[n-2].By {
		t.Errorf("done events: %+v", ev)
	}
	cost := 0
	for _, e := range ev {
		if e.Action == "cost" {
			cost++
		}
	}
	if cost != 1 {
		t.Errorf("want exactly one cost event, got %d", cost)
	}
	runAll(t, []string{"note", "TSK-001", "reviewed it", "--tokens", "3.5k"})
	ev = rowEvents(t, path, "TSK-001")
	n = len(ev)
	if ev[n-2].Action != "note" || ev[n-1].Action != "cost" || ev[n-1].Tokens != 3500 || ev[n-1].Note != "reviewed it" {
		t.Errorf("note events: %+v", ev)
	}
	// done on a done row stays refused, also with --tokens
	if err := run([]string{"done", "TSK-003", "again", "--tokens", "5k"}); err == nil {
		t.Error("done on a done row with --tokens must still fail")
	}
}

func TestEventTokensSurviveRoundTrip(t *testing.T) {
	raw := `{"at":"2026-12-09T10:00:00Z","action":"cost","by":"w","tokens":48211,"model":"sonnet","note":"n","future":1}`
	var e Event
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	if e.Tokens != 48211 || e.Model != "sonnet" {
		t.Fatalf("not read: %+v", e)
	}
	if _, kept := e.extra["tokens"]; kept {
		t.Error("tokens must be a known key, not passthrough")
	}
	b, _ := json.Marshal(e)
	for _, want := range []string{`"tokens":48211`, `"model":"sonnet"`, `"future":1`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing from %s", want, b)
		}
	}
}

// costFixture: PRM-001 (parent) over STR-001 and STR-002; TSK-001 (grandchild) under STR-001; TSK-002 under STR-002,
// a member of WAV-001; TSK-003 under STR-001, archived. A second tenant for -A.
func costFixture(t *testing.T) string {
	path := inTempDir(t)
	t.Setenv("MW_SESSION", "")
	t.Setenv("MW_TENANT", "")
	runAll(t, []string{"init", "Mac"}, []string{"gate", "evidence", "off", "--by", "t"},
		[]string{"add", "prompt", "Token cost per row"},
		[]string{"add", "story", "Record usage", "-p", "PRM-001", "-S", "ready"},
		[]string{"add", "story", "Roll it up", "-p", "PRM-001", "-S", "ready"},
		[]string{"add", "task", "Parse N", "-p", "STR-001", "-S", "ready"},
		[]string{"add", "task", "Print tree", "-p", "STR-002", "-S", "ready"},
		[]string{"add", "task", "Old spike work", "-p", "STR-001", "-S", "ready"},
		[]string{"edit", "PRM-001", "cost=300"},
		[]string{"wave", "create", "First milestone"},
		[]string{"wave", "add", "WAV-001", "TSK-002"},
		[]string{"cost", "PRM-001", "--tokens", "12k", "--model", "opus"},
		[]string{"cost", "PRM-001", "--tokens", "500", "--model", "opus"},
		[]string{"cost", "STR-001", "--tokens", "100k", "--model", "sonnet"},
		[]string{"cost", "TSK-001", "--tokens", "250.5k", "--model", "sonnet"},
		[]string{"cost", "STR-002", "--tokens", "8k"},
		[]string{"cost", "TSK-002", "--tokens", "21k", "--model", "haiku"},
		[]string{"cost", "TSK-003", "--tokens", "17k", "--model", "sonnet"},
		[]string{"archive", "-t", "mac", "TSK-003"},
	)
	return path
}

func TestCostGoldens(t *testing.T) {
	costFixture(t)
	cap := func(args ...string) string { return captureOutput(t, func() { runAll(t, args) }) }
	checkGolden(t, "cost-id", cap("cost", "-t", "mac", "PRM-001"))
	checkGolden(t, "cost-top", cap("cost", "-t", "mac"))
	checkGolden(t, "cost-id-j", cap("cost", "-t", "mac", "STR-001", "-j"))
}

func TestCostRollup(t *testing.T) {
	path := costFixture(t)
	w, _ := load(path)
	x, err := costIndexOf(path, &w.Tenants[0])
	if err != nil {
		t.Fatal(err)
	}
	d := costDocOf(x, "PRM-001", nil)
	// 12.5k own + STR-001 100k + TSK-001 250.5k + archived TSK-003 17k + STR-002 8k + TSK-002 21k
	if d.Own != 12500 || d.Total != 409000 || d.Children != 396500 || d.Estimate != 300000 || d.Records != 2 {
		t.Errorf("PRM-001: %+v", d)
	}
	if d.ByModel["opus"] != 12500 || d.ByModel["sonnet"] != 367500 || d.ByModel["haiku"] != 21000 || d.ByModel["unspecified"] != 8000 {
		t.Errorf("by model: %v", d.ByModel)
	}
	archivedSeen := false
	for _, r := range d.Rows {
		if r.ID == "TSK-003" && r.Archived {
			archivedSeen = true
		}
	}
	if !archivedSeen {
		t.Errorf("archived child missing from rows: %+v", d.Rows)
	}
	// a wave rolls up its members; each row is counted once
	wv := costDocOf(x, "WAV-001", nil)
	if wv.Total != 21000 || wv.Children != 21000 {
		t.Errorf("WAV-001: %+v", wv)
	}
	// a cycle of parent links cannot hang or double count
	x.nodes["PRM-001"].it.Parent = "TSK-001"
	if got := costDocOf(x, "PRM-001", nil).Total; got != 409000 {
		t.Errorf("cycle total %d", got)
	}
}

func TestCostTopAndAllTenants(t *testing.T) {
	costFixture(t)
	runAll(t, []string{"tenant", "add", "android", "Android"},
		[]string{"add", "story", "Port it", "-t", "android"},
		[]string{"cost", "STR-001", "-t", "android", "--tokens", "300k", "--model", "opus"})
	out := captureOutput(t, func() { runAll(t, []string{"cost", "-A"}) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[0] != "tokens recorded: 709k in 7 rows (mac 409k, android 300k)" {
		t.Errorf("head: %q", lines[0])
	}
	if len(lines) != 3 || !strings.Contains(lines[1], "PRM-001") || !strings.Contains(lines[1], "mac") || !strings.Contains(lines[2], "STR-001") || !strings.Contains(lines[2], "android") {
		t.Errorf("top list:\n%s", out)
	}
	j := captureOutput(t, func() { runAll(t, []string{"cost", "-A", "-j"}) })
	var d costTopDoc
	if err := json.Unmarshal([]byte(j), &d); err != nil {
		t.Fatal(err)
	}
	if d.Total != 709000 || d.RowsWithUse != 7 || d.ByTenant["android"] != 300000 || d.ByTenant["mac"] != 409000 || d.ByModel["opus"] != 312500 || len(d.Top) != 2 {
		t.Errorf("top json: %+v", d)
	}
	// without -A only the current tenant
	one := captureOutput(t, func() { runAll(t, []string{"cost", "-t", "android"}) })
	if !strings.HasPrefix(one, "tokens recorded: 300k in 1 rows\n") {
		t.Errorf("one tenant: %q", one)
	}
}

func TestCostNothingRecorded(t *testing.T) {
	costBoard(t)
	if out := captureOutput(t, func() { runAll(t, []string{"cost"}) }); out != "no token usage recorded\n" {
		t.Errorf("got %q", out)
	}
	if out := captureOutput(t, func() { runAll(t, []string{"cost", "TSK-001"}) }); !strings.Contains(out, "total     0") {
		t.Errorf("row without usage: %q", out)
	}
	// the board has no tokens line, and show no tokens line
	if out := captureOutput(t, func() { runAll(t, []string{"board"}) }); strings.Contains(out, "tokens:") {
		t.Errorf("board shows tokens with none recorded:\n%s", out)
	}
	if out := captureOutput(t, func() { runAll(t, []string{"show", "TSK-001"}) }); strings.Contains(out, "tokens:") {
		t.Errorf("show shows tokens with none recorded:\n%s", out)
	}
	if out := captureOutput(t, func() { runAll(t, []string{"show", "TSK-001", "-j"}) }); strings.Contains(out, "tokens_") {
		t.Errorf("show -j has tokens fields with none recorded")
	}
}

func TestCostInBoardShowLog(t *testing.T) {
	costFixture(t)
	b := captureOutput(t, func() { runAll(t, []string{"board"}) })
	if !strings.Contains(b, "tokens: 409k · top PRM-001 409k\n") {
		t.Errorf("board line:\n%s", b)
	}
	s := captureOutput(t, func() { runAll(t, []string{"show", "PRM-001"}) })
	if !strings.Contains(s, "tokens: 409k (own 12.5k) estimate 300k\n") {
		t.Errorf("show line:\n%s", s)
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(captureOutput(t, func() { runAll(t, []string{"show", "PRM-001", "-j"}) })), &d); err != nil || d["tokens_total"] != float64(409000) || d["tokens_own"] != float64(12500) {
		t.Errorf("show -j: %v %v", err, d)
	}
	l := captureOutput(t, func() { runAll(t, []string{"log", "--action", "cost", "-n", "50"}) })
	if !strings.Contains(l, "+12k opus") || !strings.Contains(l, "+100k sonnet") || !strings.Contains(l, "+8k") {
		t.Errorf("log cost text:\n%s", l)
	}
}

// ---- review fixes (STR-194) ----

// ageEvents moves every event of the row back by d and saves.
func ageEvents(t *testing.T, path, id string, d time.Duration) {
	t.Helper()
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	it, err := itemByID(&w.Tenants[0], id)
	if err != nil {
		t.Fatal(err)
	}
	for i := range it.Events {
		it.Events[i].At = parseTS(it.Events[i].At).Add(-d).UTC().Format(time.RFC3339Nano)
	}
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
}

func TestCostIsNotActivity(t *testing.T) {
	path := inTempDir(t)
	t.Setenv("MW_SESSION", "")
	t.Setenv("MW_TENANT", "")
	runAll(t, []string{"init", "Mac"}, []string{"gate", "evidence", "off", "--by", "t"},
		[]string{"add", "task", "stalled row", "-S", "ready"}, // TSK-001
		[]string{"node", "set", "alpha"}, []string{"start", "TSK-001", "-s", "sa"}, []string{"node", "beat"},
		[]string{"user", "set", "node.stall=60"})
	ageEvents(t, path, "TSK-001", 3*time.Hour)
	w, _ := load(path)
	beforeAt, beforeID, beforeAct := lastActivity(&w.Tenants[0])
	beforeLast, _ := lastLogEvent(w.Tenants[0].Items[0])
	runAll(t, []string{"cost", "TSK-001", "--tokens", "5k"})
	w, _ = load(path)
	at, id, act := lastActivity(&w.Tenants[0])
	if at != beforeAt || id != beforeID || act != beforeAct || act == "cost" {
		t.Errorf("lastActivity moved: %s %s %s -> %s %s %s", beforeAt, beforeID, beforeAct, at, id, act)
	}
	if e, ok := lastLogEvent(w.Tenants[0].Items[0]); !ok || e.Action == "cost" || e.At != beforeLast.At {
		t.Errorf("lastLogEvent: %+v", e)
	}
	// the stall detector still sees the silence
	a := fleetNodeOf(fleetJSON(t), "alpha")
	if len(a.Stalled) != 1 || !strings.Contains(a.Stalled[0].Why, "no log entry") || len(a.InFlight) != 0 {
		t.Errorf("stall hidden by a cost record: %+v", a)
	}
	// the board line, and a row with only cost events has no last event
	if b := captureOutput(t, func() { runAll(t, []string{"board"}) }); !strings.Contains(b, "last: 3h ago TSK-001 start") && !strings.Contains(b, "TSK-001 start") {
		t.Errorf("board last line moved:\n%s", b)
	}
	if _, ok := lastLogEvent(Item{Events: []Event{{Action: "cost", Tokens: 1}}}); ok {
		t.Error("a row with only cost events has no log event")
	}
	// news and board -A derive from lastActivity: same value
	if x, _, _ := lastActivity(&w.Tenants[0]); x != beforeAt {
		t.Error("news LastChange input moved")
	}
	if st := itemStamp(w.Tenants[0].Items[0]); st != beforeLast.At {
		t.Errorf("news itemStamp moved to %s", st)
	}
	// mw log still shows the cost event
	if l := captureOutput(t, func() { runAll(t, []string{"log", "--action", "cost"}) }); !strings.Contains(l, "+5k") {
		t.Errorf("log lost the cost event:\n%s", l)
	}
}

func TestCostBoardAOrderUnaffected(t *testing.T) {
	path := inTempDir(t)
	t.Setenv("MW_SESSION", "")
	t.Setenv("MW_TENANT", "")
	runAll(t, []string{"init", "One"}, []string{"add", "task", "a"},
		[]string{"tenant", "add", "two", "Two"}, []string{"add", "task", "b", "-t", "two"})
	runAll(t, []string{"cost", "TSK-001", "-t", "one", "--tokens", "9k"}) // later than everything on tenant two
	w, _ := load(path)
	at := map[string]string{}
	for i := range w.Tenants {
		at[w.Tenants[i].Slug], _, _ = lastActivity(&w.Tenants[i])
	}
	if parseTS(at["one"]).After(parseTS(at["two"])) {
		t.Errorf("a cost record made tenant one the most recently active: %v", at)
	}
}

func TestArchivedNoteDoneTokens(t *testing.T) {
	path := costBoard(t)
	runAll(t, []string{"archive", "-t", "mac", "TSK-001"}, []string{"archive", "-t", "mac", "TSK-003"})
	snap := func() string { b, _ := os.ReadFile(path); return string(b) }
	before := snap()
	for _, args := range [][]string{
		{"note", "-t", "mac", "TSK-001", "hi", "--tokens", "5k"},
		{"done", "-t", "mac", "TSK-003", "ok", "--tokens", "5k"},
	} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "is archived: mw restore") {
			t.Errorf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{
		{"note", "-t", "mac", "TSK-001", "hi"},
		{"done", "-t", "mac", "TSK-003", "ok"},
	} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "archived") {
			t.Errorf("%v without --tokens: %v", args, err)
		}
	}
	if snap() != before {
		t.Error("a refused command wrote the board")
	}
}

func TestCostIDRefusesLimitFull(t *testing.T) {
	costBoard(t)
	for _, args := range [][]string{{"cost", "TSK-001", "-n", "3"}, {"cost", "TSK-001", "--full"}} {
		err := run(args)
		if err == nil || errCode(err) != "USAGE" {
			t.Errorf("%v: %v", args, err)
		}
	}
	runAll(t, []string{"cost", "-n", "3"}, []string{"cost", "--full"}) // the top list keeps them
}

func TestContextHasNoTokensLine(t *testing.T) {
	costFixture(t)
	if b := captureOutput(t, func() { runAll(t, []string{"board"}) }); !strings.Contains(b, "tokens:") {
		t.Fatalf("board lost its tokens line:\n%s", b)
	}
	if c := captureOutput(t, func() { runAll(t, []string{"context"}) }); strings.Contains(c, "tokens:") {
		t.Errorf("context shows the tokens line:\n%s", c)
	}
}

func TestCostTreeAlignAndSingular(t *testing.T) {
	costFixture(t)
	out := captureOutput(t, func() { runAll(t, []string{"cost", "-t", "mac", "STR-002"}) })
	if !strings.Contains(out, "(1 row)") || strings.Contains(out, "(1 rows)") {
		t.Errorf("singular:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	var cols []int
	for _, l := range lines {
		for _, k := range []string{"  own ", "  children ", "  total "} {
			if strings.HasPrefix(l, k) {
				rest := strings.TrimLeft(strings.TrimPrefix(l, strings.TrimRight(k, " ")), " ")
				_ = rest
				i := strings.IndexAny(l, "0123456789")
				j := i + strings.IndexAny(l[i:], " ")
				if j < i {
					j = len(l)
				}
				cols = append(cols, j) // end column of the value
			}
		}
	}
	if len(cols) != 3 || cols[0] != cols[1] || cols[1] != cols[2] {
		t.Errorf("values not right-aligned: %v\n%s", cols, out)
	}
}

func TestBoardTokensLineCycle(t *testing.T) {
	path := costFixture(t)
	w, _ := load(path)
	// a parent cycle between the only rows leaves no top-level row
	for i := range w.Tenants[0].Items {
		w.Tenants[0].Items[i].Parent = "PRM-001"
	}
	w.Tenants[0].Items[0].Parent = "STR-001"
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
	w, _ = load(path)
	line := boardTokensLine(&w.Tenants[0])
	if !strings.HasPrefix(line, "tokens: ") || strings.Contains(line, "top") {
		t.Errorf("cycle line: %q", line)
	}
}

func TestModelValidation(t *testing.T) {
	costBoard(t)
	for _, args := range [][]string{
		{"cost", "TSK-002", "--model", ""},
		{"note", "TSK-002", "hi", "--model", ""},
		{"done", "TSK-002", "ok", "--model", ""},
		{"cost", "TSK-002", "--tokens", "5", "--model", strings.Repeat("é", 41)},
	} {
		if err := run(args); err == nil || errCode(err) != "USAGE" {
			t.Errorf("%v: %v", args, err)
		}
	}
	runAll(t, []string{"cost", "TSK-002", "--tokens", "5", "--model", strings.Repeat("é", 40)}) // 80 bytes, 40 characters
}

func TestDoneAttachOnlyCostActor(t *testing.T) {
	path := costBoard(t)
	src := filepath.Join(t.TempDir(), "late.txt")
	os.WriteFile(src, []byte("late"), 0644)
	runAll(t, []string{"add", "task", "worker row", "-S", "ready"}, // TSK-004
		[]string{"start", "TSK-004", "-s", "worker"},
		[]string{"done", "TSK-004", "ok", "--tokens", "1k", "-s", "worker"}) // main path
	main := rowEvents(t, path, "TSK-004")
	mainBy := main[len(main)-1].By
	runAll(t, []string{"done", "TSK-004", "again", "--tokens", "5k", "-s", "worker", "--evidence", src}) // attach-only
	ev := rowEvents(t, path, "TSK-004")
	if e := ev[len(ev)-1]; e.Action != "cost" || e.By != mainBy || mainBy == "" {
		t.Errorf("attach-only cost by %q, main path %q", e.By, mainBy)
	}
}
