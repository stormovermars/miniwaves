package mw

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// writeAtomic replaces path through a temp file and rename, so a concurrent reader never sees it empty.
func writeAtomic(t *testing.T, path, content string) {
	t.Helper()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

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
	writeAtomic(t, loadFile, "{ 1.50 8.00 7.00 }\n")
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

// Invalid MW_LOAD_MAX, MW_LOAD_POLL and BUILDLOCK_TIMEOUT exit 2 at once and never run the command.
func TestKitBuildlockLoadGateInvalid(t *testing.T) {
	script := loadGateScript(t)
	ran := filepath.Join(t.TempDir(), "ran")
	t.Setenv("MW_LOAD_CMD", "echo 99")
	for _, c := range []struct{ max, poll, to string }{
		{"abc", "1", ""}, {"0", "1", ""}, {"8x", "1", ""}, {"1.2.3", "1", ""},
		{"10", "0", ""}, {"10", "abc", ""}, {"10", "0.5", ""}, {"10", "-1", ""},
		{"", "", "abc"},
	} {
		t.Setenv("MW_LOAD_MAX", c.max)
		t.Setenv("MW_LOAD_POLL", c.poll)
		if c.to != "" {
			t.Setenv("BUILDLOCK_TIMEOUT", c.to)
		}
		if code := runShell(t, script, "touch", ran); code != 2 {
			t.Errorf("%+v: exit %d", c, code)
		}
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("%+v: command ran", c)
		}
	}
}

// A busy lock is waited for without reading the load; once it looks free the load is read before the lock is taken, and a high load holds the waiter back.
func TestKitBuildlockLoadGateRecheckAfterBusyLock(t *testing.T) {
	script := loadGateScript(t)
	dir := t.TempDir()
	log, ran, loadFile := filepath.Join(dir, "checks"), filepath.Join(dir, "ran"), filepath.Join(dir, "load")
	lock := os.Getenv("BUILDLOCK_DIR")
	writeAtomic(t, loadFile, "1.0\n")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MW_LOAD_CMD", `echo check >> `+log+`; cat `+loadFile)
	t.Setenv("MW_LOAD_MAX", "10")
	t.Setenv("MW_LOAD_POLL", "1")
	var stderr strings.Builder
	cmd := exec.Command("sh", script, "touch", ran)
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	checks := func() int { b, _ := os.ReadFile(log); return strings.Count(string(b), "check") }
	// waitChecks waits (generous bound: each check spawns several processes) until at least n checks were logged
	waitChecks := func(n int) {
		deadline := time.Now().Add(60 * time.Second)
		for checks() < n {
			if time.Now().After(deadline) {
				_ = cmd.Process.Kill()
				t.Fatalf("only %d load checks in 60 s, want %d", checks(), n)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// while the lock looks busy the load is not read at all
	time.Sleep(2500 * time.Millisecond)
	if n := checks(); n != 0 {
		t.Fatalf("load read %d times while the lock was busy", n)
	}
	// the owner leaves with the load high: wait for a NEW check that sees it, then the waiter must not have taken the lock
	writeAtomic(t, loadFile, "50.0\n")
	os.RemoveAll(lock)
	waitChecks(1)
	waitChecks(2)
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("took the lock under high load")
	}
	writeAtomic(t, loadFile, "1.0\n")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("did not proceed")
	}
	if !strings.Contains(stderr.String(), "lock busy") || !strings.Contains(stderr.String(), "waiting") || !strings.Contains(stderr.String(), "load 50.0 >= 10") {
		t.Fatalf("stderr: %q", stderr.String())
	}
}

// One overall timeout covers the load wait and the lock wait; a leading "--" is accepted.
func TestKitBuildlockDashDashAndTotalTimeout(t *testing.T) {
	script := loadGateScript(t)
	ran := filepath.Join(t.TempDir(), "ran")
	if code := runShell(t, script, "--", "touch", ran); code != 0 {
		t.Fatalf("--: exit %d", code)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("command after -- did not run")
	}
	t.Setenv("MW_LOAD_CMD", "echo 99")
	t.Setenv("MW_LOAD_MAX", "10")
	t.Setenv("MW_LOAD_POLL", "1")
	t.Setenv("BUILDLOCK_TIMEOUT", "2")
	start := time.Now()
	if code := runShell(t, script, "--", "true"); code != 75 {
		t.Fatalf("timeout: exit %d", code)
	}
	if time.Since(start) > 6*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
}

// N3: with the gate on and a long MW_LOAD_POLL, a freed lock is taken within about 2 s, not a full poll.
func TestKitBuildlockLoadGateFreedLockTakenSoon(t *testing.T) {
	script := loadGateScript(t)
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	lock := os.Getenv("BUILDLOCK_DIR")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MW_LOAD_CMD", "echo 1.0")
	t.Setenv("MW_LOAD_MAX", "10")
	t.Setenv("MW_LOAD_POLL", "60")
	cmd := exec.Command("sh", script, "touch", ran)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	time.Sleep(1500 * time.Millisecond)
	os.RemoveAll(lock)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(20 * time.Second): // far below the 60 s poll, generous for a loaded machine
		_ = cmd.Process.Kill()
		t.Fatal("a freed lock sat idle for a poll")
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("command did not run")
	}
}

// N4: the total timeout is not overshot by a poll: TIMEOUT=3 with POLL=60 gives up after about 3 s, on a high load and on a busy lock.
func TestKitBuildlockTimeoutNotOvershot(t *testing.T) {
	script := loadGateScript(t)
	ran := filepath.Join(t.TempDir(), "ran")
	t.Setenv("MW_LOAD_MAX", "10")
	t.Setenv("MW_LOAD_POLL", "60")
	t.Setenv("BUILDLOCK_TIMEOUT", "3")
	t.Setenv("MW_LOAD_CMD", "echo 99")
	start := time.Now()
	if code := runShell(t, script, "touch", ran); code != 75 {
		t.Fatalf("high load: exit %d", code)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("high load: took %v", d)
	}
	lock := os.Getenv("BUILDLOCK_DIR")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MW_LOAD_CMD", "echo 1.0")
	start = time.Now()
	if code := runShell(t, script, "touch", ran); code != 75 {
		t.Fatalf("busy lock: exit %d", code)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("busy lock: took %v", d)
	}
}

// L1: a leading-zero BUILDLOCK_TIMEOUT is decimal (09 is 9, not an octal error); the wait loop must run for it.
func TestKitBuildlockTimeoutLeadingZero(t *testing.T) {
	script := loadGateScript(t)
	lock := os.Getenv("BUILDLOCK_DIR")
	for _, to := range []string{"09", "010"} {
		ran := filepath.Join(t.TempDir(), "ran")
		if err := os.Mkdir(lock, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("BUILDLOCK_TIMEOUT", to)
		go func() { time.Sleep(1500 * time.Millisecond); os.RemoveAll(lock) }()
		if code := runShell(t, script, "touch", ran); code != 0 {
			t.Fatalf("timeout %s: exit %d", to, code)
		}
	}
}
