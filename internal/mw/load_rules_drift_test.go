package mw

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The 7 machine-load rules are copied by hand into several places; each must carry every rule (one key phrase per rule).
func TestMachineLoadRulesDrift(t *testing.T) {
	keys := []string{
		"never cap background workers inside a session; use load control",
		"one machine-wide lock",
		"never while holding it",
		"only inside a test run",
		"no faster than once per 60 s",
		".metadata_never_index",
		"never \"still waiting\"",
	}
	_, self, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(self), "..", "..")
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	section := func(s string) string {
		i := strings.Index(s, "## Machine load")
		if i < 0 {
			t.Fatal("no Machine load section")
		}
		s = s[i:]
		if j := strings.Index(s[3:], "\n## "); j >= 0 {
			s = s[:3+j]
		}
		return s
	}
	places := map[string]string{
		"SKILL.md":     section(read("plugins/mw/skills/mw/SKILL.md")),
		"USAGE.md":     section(read("USAGE.md")),
		"PLAN.md":      section(read("internal/content/kit/PLAN.md")),
		"NEWSDESK.md":  section(read("internal/content/kit/NEWSDESK.md")),
		"mw help load": helpOf(t, "load"),
	}
	for name, text := range places {
		low := strings.ToLower(text)
		for i, k := range keys {
			if !strings.Contains(low, strings.ToLower(k)) {
				t.Errorf("%s: rule %d (%q) missing", name, i+1, k)
			}
		}
	}
}
