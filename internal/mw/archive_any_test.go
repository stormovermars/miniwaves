package mw

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func archBoard(t *testing.T) string {
	path := inTempDir(t)
	t.Setenv("MW_SESSION", "")
	t.Setenv("MW_TENANT", "")
	runAll(t, []string{"init", "App"}, []string{"gate", "evidence", "off", "--by", "t"})
	return path
}

func archived(t *testing.T, path, id string) Item {
	t.Helper()
	it, ok := archivedItem(path, "app", id)
	if !ok {
		t.Fatalf("%s is not in the archive", id)
	}
	return it
}

func boardHas(t *testing.T, path, id string) *Item {
	t.Helper()
	w, _ := load(path)
	it, err := itemByID(&w.Tenants[0], id)
	if err != nil {
		return nil
	}
	return it
}

func TestArchiveItemFromEachState(t *testing.T) {
	path := archBoard(t)
	runAll(t,
		[]string{"add", "task", "inbox one"},                // TSK-001 inbox
		[]string{"add", "task", "ready one", "-S", "ready"}, // TSK-002
		[]string{"add", "task", "doing one", "-S", "ready"}, // TSK-003
		[]string{"start", "TSK-003"},
		[]string{"add", "task", "blocked one", "-S", "ready"}, // TSK-004
		[]string{"block", "TSK-004", "waiting"},
		[]string{"add", "task", "done one", "-S", "ready"}, // TSK-005
		[]string{"start", "TSK-005"}, []string{"done", "TSK-005", "ok"},
	)
	want := map[string]string{"TSK-001": "inbox", "TSK-002": "ready", "TSK-003": "doing", "TSK-004": "blocked", "TSK-005": "done"}
	for id, st := range want {
		runAll(t, []string{"archive", "-t", "app", id, "--reason", "cleanup " + id})
		if boardHas(t, path, id) != nil {
			t.Fatalf("%s still on the board", id)
		}
		a := archived(t, path, id)
		if a.ArchivedFrom != st || a.ArchivedAt == "" {
			t.Fatalf("%s: from=%q at=%q", id, a.ArchivedFrom, a.ArchivedAt)
		}
		e := a.Events[len(a.Events)-1]
		if e.Action != "archive" || e.By == "" || !strings.Contains(e.Note, "was: "+st) || archiveReasonOf(a) != "cleanup "+id {
			t.Fatalf("%s event: %+v", id, e)
		}
	}
	// board totals: only the done one counts as archived
	w, _ := load(path)
	if w.Tenants[0].Archived != 1 {
		t.Fatalf("archived counter %d", w.Tenants[0].Archived)
	}
	// show says where it was; JSON carries the fields
	out := captureOutput(t, func() { runAll(t, []string{"show", "TSK-004", "-t", "app"}) })
	if !strings.Contains(out, "archived (was: blocked)") {
		t.Fatalf("show: %s", out)
	}
	m := jsonOut(t, "show", "TSK-004", "-t", "app", "-j")
	if m["archived"] != true || m["archived_from"] != "blocked" || m["archived_at"] == "" || m["state"] != "blocked" {
		t.Fatalf("show -j: %v", m)
	}
}

func TestArchiveListArchived(t *testing.T) {
	archBoard(t)
	runAll(t, []string{"add", "task", "one", "-S", "ready"}, []string{"add", "task", "two"},
		[]string{"archive", "-t", "app", "TSK-001", "--reason", "stale"}, []string{"archive", "-t", "app", "TSK-002"})
	out := captureOutput(t, func() { runAll(t, []string{"list", "-t", "app", "--archived"}) })
	if !strings.Contains(out, "TSK-001") || !strings.Contains(out, "stale") || !strings.Contains(out, "TSK-002") {
		t.Fatalf("list --archived: %s", out)
	}
	plain := captureOutput(t, func() { runAll(t, []string{"list", "-t", "app"}) })
	if strings.Contains(plain, "TSK-001") {
		t.Fatalf("plain list shows archived rows: %s", plain)
	}
	var rows []map[string]any
	js := captureOutput(t, func() { runAll(t, []string{"list", "-t", "app", "--archived", "-j"}) })
	if err := json.Unmarshal([]byte(js), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("json: %v %s", err, js)
	}
	for _, r := range rows {
		if r["archived"] != true || r["archived_from"] == "" || r["archived_at"] == "" {
			t.Fatalf("row: %v", r)
		}
	}
	if k := captureOutput(t, func() { runAll(t, []string{"list", "-t", "app", "--archived", "-S", "inbox"}) }); strings.Contains(k, "TSK-001") || !strings.Contains(k, "TSK-002") {
		t.Fatalf("status filter: %s", k)
	}
}

func TestArchiveParentRefusedAndWithChildren(t *testing.T) {
	path := archBoard(t)
	runAll(t, []string{"add", "story", "parent", "-S", "ready"}, []string{"add", "task", "kid", "-p", "STR-001", "-S", "ready"})
	err := run([]string{"archive", "-t", "app", "STR-001"})
	if err == nil || !strings.Contains(err.Error(), "child") || !strings.Contains(err.Error(), "TSK-001") {
		t.Fatalf("parent not refused: %v", err)
	}
	if boardHas(t, path, "STR-001") == nil {
		t.Fatal("refusal still archived")
	}
	if err := run([]string{"archive", "-t", "app", "STR-001", "TSK-001"}); err != nil { // both named: fine
		t.Fatal(err)
	}
	runAll(t, []string{"restore", "-t", "app", "STR-001", "TSK-001"})
	runAll(t, []string{"archive", "-t", "app", "STR-001", "--with-children"})
	if boardHas(t, path, "STR-001") != nil || boardHas(t, path, "TSK-001") != nil {
		t.Fatal("--with-children left rows behind")
	}
	archived(t, path, "TSK-001")
}

func TestArchiveWaveWithMembers(t *testing.T) {
	path := archBoard(t)
	runAll(t, []string{"wave", "create", "Mile"}, []string{"add", "task", "A"}, []string{"wave", "add", "WAV-001", "TSK-001"})
	if err := run([]string{"archive", "-t", "app", "WAV-001"}); err == nil {
		t.Fatal("wave with members archived")
	}
	runAll(t, []string{"archive", "-t", "app", "WAV-001", "--with-children"})
	if boardHas(t, path, "WAV-001") != nil || boardHas(t, path, "TSK-001") != nil {
		t.Fatal("wave or member left")
	}
}

func TestArchiveClaimedDoingClearsClaim(t *testing.T) {
	path := archBoard(t)
	runAll(t, []string{"add", "task", "work", "-S", "ready"}, []string{"start", "TSK-001", "-s", "bot", "-a", "builder"})
	var runErr error
	errOut := captureStderr(t, func() { runErr = run([]string{"archive", "-t", "app", "TSK-001"}) })
	if runErr != nil {
		t.Fatal(runErr)
	}
	if !strings.Contains(errOut, "warning") || !strings.Contains(errOut, "bot") {
		t.Fatalf("no warning naming the session: %q", errOut)
	}
	a := archived(t, path, "TSK-001")
	if a.Assignee != "" || a.ArchivedFrom != "doing" {
		t.Fatalf("claim kept: %+v", a)
	}
	w, _ := load(path)
	for _, s := range w.Sessions {
		if s.ID == "bot" && s.Item != "" {
			t.Fatalf("session still holds the item: %+v", s)
		}
	}
	runAll(t, []string{"restore", "-t", "app", "TSK-001"})
	it := boardHas(t, path, "TSK-001")
	if it == nil || it.Status != "ready" || it.Assignee != "" {
		t.Fatalf("doing must come back ready, unclaimed: %+v", it)
	}
}

func TestRestoreKeepsPreviousState(t *testing.T) {
	path := archBoard(t)
	runAll(t, []string{"add", "task", "a"}, []string{"add", "task", "b", "-S", "ready"}, []string{"add", "task", "c", "-S", "ready"},
		[]string{"start", "TSK-003"}, []string{"done", "TSK-003", "ok"},
		[]string{"archive", "-t", "app", "TSK-001", "TSK-002", "TSK-003"})
	w, _ := load(path)
	if w.Tenants[0].Archived != 1 {
		t.Fatalf("counter %d", w.Tenants[0].Archived)
	}
	runAll(t, []string{"restore", "-t", "app", "TSK-001"}, []string{"unarchive", "-t", "app", "TSK-002"}, []string{"restore", "-t", "app", "TSK-003"})
	for id, st := range map[string]string{"TSK-001": "inbox", "TSK-002": "ready", "TSK-003": "done"} {
		it := boardHas(t, path, id)
		if it == nil || it.Status != st || it.ArchivedFrom != "" || it.ArchivedAt != "" {
			t.Fatalf("%s: %+v", id, it)
		}
		if e := it.Events[len(it.Events)-1]; e.Action != "restore" {
			t.Fatalf("%s last event %+v", id, e)
		}
	}
	w, _ = load(path)
	if w.Tenants[0].Archived != 0 {
		t.Fatalf("counter after restore %d", w.Tenants[0].Archived)
	}
	if a, _ := loadArchive(path, "app"); len(a.Items) != 0 {
		t.Fatalf("archive not emptied: %d", len(a.Items))
	}
	if err := run([]string{"restore", "-t", "app", "TSK-001"}); err == nil {
		t.Fatal("restored a row that is on the board")
	}
	if err := run([]string{"restore", "-t", "app", "TSK-099"}); err == nil {
		t.Fatal("restored a row that does not exist")
	}
}

func TestRestoreBulkArchivedItem(t *testing.T) {
	path := archBoard(t)
	runAll(t, []string{"add", "task", "old", "-S", "ready"}, []string{"start", "TSK-001"}, []string{"done", "TSK-001", "ok"})
	w, _ := load(path)
	it, _ := itemByID(&w.Tenants[0], "TSK-001")
	it.Updated = time.Now().Add(-40 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
	runAll(t, []string{"archive", "--days", "30"})
	if a := archived(t, path, "TSK-001"); a.ArchivedFrom != "" {
		t.Fatalf("bulk archive must not change the format: %+v", a)
	}
	// legacy file: no archived_from -> shows and lists as done
	if m := jsonOut(t, "show", "TSK-001", "-t", "app", "-j"); m["archived"] != true || m["archived_from"] != "done" || m["archived_at"] == "" {
		t.Fatalf("legacy show: %v", m)
	}
	if out := captureOutput(t, func() { runAll(t, []string{"list", "-t", "app", "--archived"}) }); !strings.Contains(out, "TSK-001") || !strings.Contains(out, "done") {
		t.Fatalf("legacy list: %s", out)
	}
	runAll(t, []string{"restore", "-t", "app", "TSK-001"})
	back := boardHas(t, path, "TSK-001")
	if back == nil || back.Status != "done" {
		t.Fatalf("restored: %+v", back)
	}
	w, _ = load(path)
	if w.Tenants[0].Archived != 0 {
		t.Fatalf("counter %d", w.Tenants[0].Archived)
	}
}

// An archive file written before per-item archive (schema 9, no archived_* fields) still reads, and an archive file
// with the new fields round-trips through the unknown-field keeper of an older reader (modelled by extra).
func TestArchiveFileBackwardCompatible(t *testing.T) {
	path := archBoard(t)
	legacy := `{"version":9,"items":[{"id":"TSK-001","kind":"task","title":"legacy","status":"done","created":"2026-01-01T00:00:00Z","updated":"2026-01-02T00:00:00Z"}]}`
	if err := os.MkdirAll(filepath.Dir(archivePath(path, "x")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archivePath(path, "app"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := loadArchive(path, "app")
	if err != nil || len(a.Items) != 1 || a.Version != 9 {
		t.Fatalf("%v %+v", err, a)
	}
	if archivedFromOf(a.Items[0]) != "done" || archivedAtOf(a.Items[0]) != "2026-01-02T00:00:00Z" {
		t.Fatalf("defaults: %+v", a.Items[0])
	}
	runAll(t, []string{"add", "task", "new", "-S", "ready"}, []string{"archive", "-t", "app", "TSK-002"})
	b, _ := os.ReadFile(archivePath(path, "app"))
	if !strings.Contains(string(b), `"archived_from":"ready"`) || !strings.Contains(string(b), `"legacy"`) || !strings.Contains(string(b), `"version":9`) {
		t.Fatalf("file: %s", b)
	}
}

func TestArchiveRefusals(t *testing.T) {
	archBoard(t)
	runAll(t, []string{"add", "task", "x"})
	if err := run([]string{"archive", "TSK-001"}); err == nil || !strings.Contains(err.Error(), "-t") {
		t.Fatalf("no -t: %v", err)
	}
	if err := run([]string{"archive", "-t", "app", "TSK-009"}); err == nil {
		t.Fatal("archived a missing item")
	}
	if err := run([]string{"archive", "-t", "app", "TSK-001", "--days", "3"}); err == nil {
		t.Fatal("--days with IDs accepted")
	}
	runAll(t, []string{"archive", "-t", "app", "TSK-001"})
	if err := run([]string{"archive", "-t", "app", "TSK-001"}); err == nil || !strings.Contains(err.Error(), "already archived") {
		t.Fatalf("twice: %v", err)
	}
}

// Parallel per-item archives from separate processes: the tenant lock serialises them, nothing is lost or doubled.
func TestArchiveConcurrentWriters(t *testing.T) {
	path := archBoard(t)
	for i := 0; i < 12; i++ {
		runAll(t, []string{"add", "task", fmt.Sprintf("job %d", i), "-S", "ready"})
	}
	bin := filepath.Join(t.TempDir(), "mw")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	_, thisFile, _, _ := runtime.Caller(0)
	build := exec.Command("go", "build", "-o", bin, "github.com/stormovermars/miniwaves/cmd/mw")
	build.Dir = filepath.Dir(thisFile)
	build.Env = append(os.Environ(), "HOME="+origHome)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	dir := filepath.Dir(path)
	var wg sync.WaitGroup
	errs := make([]string, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := exec.Command(bin, "archive", "-t", "app", fmt.Sprintf("TSK-%03d", i+1), "--reason", "parallel")
			c.Dir = dir
			h := t.TempDir()
			c.Env = append(os.Environ(), "HOME="+h, "USERPROFILE="+h)
			if out, err := c.CombinedOutput(); err != nil {
				errs[i] = string(out)
			}
		}(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != "" {
			t.Fatalf("a writer failed: %s", e)
		}
	}
	a, _ := loadArchive(path, "app")
	w, _ := load(path)
	if len(a.Items) != 12 || len(w.Tenants[0].Items) != 0 {
		t.Fatalf("archive %d, board %d", len(a.Items), len(w.Tenants[0].Items))
	}
}

// A copy on both sides (a crash between the two writes, or a merge): the newer board copy replaces the archive entry.
func TestArchiveDuplicateKeepsNewerBoardCopy(t *testing.T) {
	path := archBoard(t)
	runAll(t, []string{"add", "task", "work", "-S", "ready"}, []string{"archive", "-t", "app", "TSK-001"})
	stale, err := os.ReadFile(archivePath(path, "app"))
	if err != nil {
		t.Fatal(err)
	}
	runAll(t, []string{"restore", "-t", "app", "TSK-001"})
	if err := os.WriteFile(archivePath(path, "app"), stale, 0o600); err != nil { // the crash: archive file still has it
		t.Fatal(err)
	}
	runAll(t, []string{"note", "TSK-001", "IMPORTANT EDIT", "-t", "app"}, []string{"archive", "-t", "app", "TSK-001", "--reason", "again"})
	a := archived(t, path, "TSK-001")
	if !strings.Contains(strings.Join(a.Notes, "\n"), "IMPORTANT EDIT") || archiveReasonOf(a) != "again" {
		t.Fatalf("newer copy lost: %+v", a)
	}
	if f, _ := loadArchive(path, "app"); len(f.Items) != 1 {
		t.Fatalf("duplicate entries: %d", len(f.Items))
	}
}
