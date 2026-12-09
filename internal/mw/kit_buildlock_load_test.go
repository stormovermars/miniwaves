package mw

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func loadGateScript(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("sh lock")
	}
	path := inTempDir(t)
	runAll(t, []string{"init", "Kit app"}, []string{"init", "--kit", "coordinated", "--job", "tiny"})
	t.Setenv("BUILDLOCK_DIR", filepath.Join(t.TempDir(), "lock"))
	t.Setenv("BUILDLOCK_TIMEOUT", "30")
	return filepath.Join(filepath.Dir(path), "buildlock.sh")
}

// With MW_LOAD_MAX set the lock waits while the load is high, takes the lock only once it is low, and never checks load while holding it.
func TestKitBuildlockLoadGate(t *testing.T) {
	script := loadGateScript(t)
	dir := t.TempDir()
	loadFile, ran, log := filepath.Join(dir, "load"), filepath.Join(dir, "ran"), filepath.Join(dir, "checks")
	if err := os.WriteFile(loadFile, []byte("{ 99.50 80.00 70.00 }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// the fake source logs whether the lock folder exists at each check
	fake := `if [ -d "$BUILDLOCK_DIR" ]; then echo held >> ` + log + `; else echo free >> ` + log + `; fi; cat ` + loadFile
	t.Setenv("MW_LOAD_CMD", fake)
	t.Setenv("MW_LOAD_MAX", "10")
	t.Setenv("MW_LOAD_POLL", "1")
	cmd := exec.Command("sh", script, "touch", ran)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		t.Fatalf("ran while the load was high: %v", err)
	case <-time.After(2500 * time.Millisecond):
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("command ran under high load")
	}
	if err := os.WriteFile(loadFile, []byte("{ 1.50 8.00 7.00 }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("did not proceed after the load dropped")
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("command did not run")
	}
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), "held") || strings.Count(string(b), "free") < 2 {
		t.Fatalf("load checks: %q", b)
	}
}

// A decimal-comma locale must read "16,95" as 16.95, not 1695; the source is run with LC_ALL=C.
func TestKitBuildlockLoadGateLocale(t *testing.T) {
	script := loadGateScript(t)
	ran := filepath.Join(t.TempDir(), "ran")
	t.Setenv("MW_LOAD_MAX", "50")
	t.Setenv("MW_LOAD_POLL", "1")
	t.Setenv("BUILDLOCK_TIMEOUT", "3")
	// a source that prints a comma unless asked in the C locale
	t.Setenv("MW_LOAD_CMD", `if [ "$LC_ALL" = C ]; then echo "{ 16.95 9.00 5.00 }"; else echo "{ 16,95 9,00 5,00 }"; fi`)
	if code := runShell(t, script, "touch", ran); code != 0 {
		t.Fatalf("C locale: exit %d", code)
	}
	os.Remove(ran)
	// the comma form itself is still 16.95 (below 50), not 1695 (which would wait and time out)
	t.Setenv("MW_LOAD_CMD", `echo "16,95 9,00 5,00 1/200 1234"`)
	if code := runShell(t, script, "touch", ran); code != 0 {
		t.Fatalf("comma: exit %d", code)
	}
	// a load above the limit times out with 75 instead of running
	os.Remove(ran)
	t.Setenv("MW_LOAD_MAX", "10")
	if code := runShell(t, script, "touch", ran); code != 75 {
		t.Fatalf("high load: exit %d", code)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("ran under high load")
	}
}
