package mw

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoneEvidenceInPlace(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"gate", "evidence", "on", "--by", "t"}, []string{"start", "TSK-001"})
	w, _ := load(path)
	dir := filepath.Join(home, "ev", w.Tenants[0].Slug, "TSK-001")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("b"), 0644)
	// a subfolder of the evidence dir is accepted in place: no copy up into the root
	if err := run([]string{"done", "TSK-001", "ok", "--evidence", filepath.Join(dir, "sub")}); err != nil {
		t.Fatalf("in-place subdir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err == nil {
		t.Fatal("subdir files were copied up into the evidence root")
	}
	runAll(t, []string{"reopen", "TSK-001"}, []string{"start", "TSK-001"})
	// the evidence dir itself, and via a symlinked path
	link := filepath.Join(home, "link")
	if err := os.Symlink(filepath.Join(home, "ev"), link); err == nil {
		if err := run([]string{"done", "TSK-001", "ok", "--evidence", filepath.Join(link, w.Tenants[0].Slug, "TSK-001")}); err != nil {
			t.Fatalf("in-place via symlink: %v", err)
		}
	}
}

func TestAddDryRun(t *testing.T) {
	path, _, _ := contractBoard(t)
	before, _ := os.ReadFile(path)
	out := captureOutput(t, func() {
		runAll(t, []string{"add", "task", "Hello", "-c", "chk", "-b", "body", "--cost", "3", "--dry-run"})
	})
	for _, want := range []string{"dry-run", "id: TSK-002", "title: Hello", "acceptance: chk", "body: body", "cost: 3"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("dry-run wrote the board")
	}
	runAll(t, []string{"add", "task", "Real"})
	w, _ := load(path)
	if it, err := itemByID(&w.Tenants[0], "TSK-002"); err != nil || it.Title != "Real" {
		t.Fatalf("dry-run consumed the id: %v %+v", err, it)
	}
}

func TestDoneOnDoneIsRefusedAndChangesNothing(t *testing.T) {
	path, _, _ := contractBoard(t)
	runAll(t, []string{"start", "TSK-001"}, []string{"done", "TSK-001", "first"})
	before, _ := os.ReadFile(path)
	err := run([]string{"done", "TSK-001", "second"})
	if err == nil || !strings.Contains(err.Error(), "already done") {
		t.Fatalf("done on done: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("refused done changed the board")
	}
}

func TestRefusedDoneLeavesNoCopiedEvidence(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"gate", "evidence", "on", "--by", "t"}, []string{"start", "TSK-001"})
	w, _ := load(path)
	empty := filepath.Join(home, "empty.txt") // zero-byte proof does not count
	os.WriteFile(empty, nil, 0644)
	if err := run([]string{"done", "TSK-001", "ok", "--evidence", empty}); err == nil {
		t.Fatal("empty evidence accepted")
	}
	if _, err := os.Stat(filepath.Join(home, "ev", w.Tenants[0].Slug, "TSK-001", "empty.txt")); err == nil {
		t.Fatal("refused done left the copied file behind")
	}
	w, _ = load(path)
	if it, _ := itemByID(&w.Tenants[0], "TSK-001"); it.Status != "doing" {
		t.Fatalf("status %s after refusal", it.Status)
	}
}

func evDir(t *testing.T, path, home, id string) string {
	w, _ := load(path)
	return filepath.Join(home, "ev", w.Tenants[0].Slug, id)
}

func TestRefusedDoneKeepsExistingEvidence(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"gate", "evidence", "on", "--by", "t"}, []string{"start", "TSK-001"})
	dir := evDir(t, path, home, "TSK-001")
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "p.txt"), []byte("old"), 0644)
	src := filepath.Join(home, "p.txt")
	os.WriteFile(src, []byte("new"), 0644)
	if err := run([]string{"done", "TSK-001", "ok", "--evidence", src}); err == nil || !strings.Contains(err.Error(), "not overwriting") {
		t.Fatalf("want overwrite refusal, got %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "p.txt")); string(b) != "old" {
		t.Fatalf("existing evidence changed: %q", b)
	}
}

func TestCaseVariantPathNeverTruncates(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"gate", "evidence", "on", "--by", "t"}, []string{"start", "TSK-001"})
	dir := evDir(t, path, home, "TSK-001")
	os.MkdirAll(dir, 0755)
	f := filepath.Join(dir, "p.txt")
	os.WriteFile(f, []byte("proof"), 0644)
	variant := filepath.Join(filepath.Dir(dir), "tsk-001", "p.txt")
	if _, err := os.Stat(variant); err != nil {
		t.Skip("case-sensitive filesystem")
	}
	if err := run([]string{"done", "TSK-001", "ok", "--evidence", variant}); err != nil {
		t.Fatalf("case variant: %v", err)
	}
	if b, _ := os.ReadFile(f); string(b) != "proof" {
		t.Fatalf("file damaged: %q", b)
	}
}

func TestFailedBatchCopyLeavesNothing(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"gate", "evidence", "on", "--by", "t"}, []string{"start", "TSK-001"})
	dir := evDir(t, path, home, "TSK-001")
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("old"), 0644)
	src := filepath.Join(home, "src")
	os.MkdirAll(src, 0755)
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(src, "b.txt"), []byte("b"), 0644)
	if err := run([]string{"done", "TSK-001", "ok", "--evidence", src}); err == nil {
		t.Fatal("expected refusal")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err == nil {
		t.Fatal("partial copy left a.txt behind")
	}
}

func TestRefusedDoneRollbackThroughSymlinkedEvidence(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"gate", "evidence", "on", "--by", "t"}, []string{"start", "TSK-001"})
	dir := evDir(t, path, home, "TSK-001")
	real := filepath.Join(home, "real")
	os.MkdirAll(real, 0755)
	os.MkdirAll(filepath.Dir(dir), 0755)
	if err := os.Symlink(real, dir); err != nil {
		t.Skip("no symlinks")
	}
	empty := filepath.Join(home, "e.txt")
	os.WriteFile(empty, nil, 0644)
	if err := run([]string{"done", "TSK-001", "ok", "--evidence", empty}); err == nil {
		t.Fatal("empty evidence accepted")
	}
	if _, err := os.Stat(filepath.Join(real, "e.txt")); err == nil {
		t.Fatal("copy left behind in symlinked evidence dir")
	}
}

func TestDoneOnDoneEvidenceOnlyAttaches(t *testing.T) {
	path, home, _ := contractBoard(t)
	runAll(t, []string{"start", "TSK-001"}, []string{"done", "TSK-001", "first"})
	w, _ := load(path)
	it, _ := itemByID(&w.Tenants[0], "TSK-001")
	events, judged := len(it.Events), it.Judged
	src := filepath.Join(home, "late.txt")
	os.WriteFile(src, []byte("late"), 0644)
	if err := run([]string{"done", "TSK-001", "again", "--evidence", src}); err != nil {
		t.Fatal(err)
	}
	w, _ = load(path)
	it, _ = itemByID(&w.Tenants[0], "TSK-001")
	if len(it.Events) != events || it.Judged != judged || it.Status != "done" {
		t.Fatalf("re-closed: events %d->%d judged %q->%q status %s", events, len(it.Events), judged, it.Judged, it.Status)
	}
	if _, err := os.Stat(filepath.Join(evDir(t, path, home, "TSK-001"), "late.txt")); err != nil {
		t.Fatal("evidence not attached")
	}
}
