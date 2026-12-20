package mw

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// every style x format on the RAG fixture board: one golden each
func TestNewsStyleFormatsGolden(t *testing.T) {
	ragBoard(t)
	for _, style := range []string{"bluf", "rag", "ppp"} {
		for _, format := range []string{"md", "text", "html", "json"} {
			got := ragOut(t, "--style", style, "--format", format, "--since", "2026-10-20", "-A")
			ragGolden(t, "news-fmt-"+style+"-"+format+".txt", got)
		}
	}
}

func TestNewsStylePPPSections(t *testing.T) {
	ragBoard(t)
	out := ragOut(t, "--style", "ppp", "--format", "text", "--since", "2026-10-20", "-t", "shop")
	for _, want := range []string{"Done\n🟢 Shop: Ship the new home page", "Problems\n🔴 Shop: Checkout crashes", "Next\n🟢 Shop: Add dark mode"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// next: doing before ready (dark mode is doing, order history is ready)
	if strings.Index(out, "Add dark mode") > strings.Index(out, "Show order history") {
		t.Errorf("doing must come before ready:\n%s", out)
	}
	if strings.Contains(out, "**") || strings.Contains(out, "## ") || strings.Contains(out, "- ") {
		t.Errorf("text format has markdown:\n%s", out)
	}
}

// a board with no problems: the Problems section still prints, as "Nothing."
func TestNewsStylePPPEmptySection(t *testing.T) {
	ragBoard(t)
	out := ragOut(t, "--style", "ppp", "--format", "md", "--since", "2026-10-20", "-t", "beta", "--archived")
	if !strings.Contains(out, "## Problems\n\nNothing.\n") {
		t.Fatalf("empty Problems section:\n%s", out)
	}
	if !strings.Contains(out, "## Done\n\n- 🟢 Search: Results") {
		t.Fatalf("Done section:\n%s", out)
	}
	h := ragOut(t, "--style", "ppp", "--format", "html", "--since", "2026-10-20", "-t", "beta", "--archived")
	if !strings.Contains(h, "<h2>Problems</h2>\n<p>Nothing.</p>") {
		t.Fatalf("html empty section:\n%s", h)
	}
}

func TestNewsStyleHTMLEscapes(t *testing.T) {
	path := ragBoard(t)
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range w.Tenants {
		if w.Tenants[i].Slug == "shop" {
			for j := range w.Tenants[i].Items {
				if w.Tenants[i].Items[j].ID == "TSK-004" {
					w.Tenants[i].Items[j].Plain = `Dark <script>alert(1)</script> & "mode"`
				}
			}
		}
	}
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
	for _, style := range []string{"bluf", "rag", "ppp"} {
		out := ragOut(t, "--style", style, "--format", "html", "--since", "2026-10-20", "-t", "shop")
		if strings.Contains(out, "<script>") || !strings.Contains(out, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;mode&#34;") {
			t.Errorf("%s: not escaped:\n%s", style, out)
		}
	}
}

func TestNewsStyleMDEscapes(t *testing.T) {
	path := ragBoard(t)
	w, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range w.Tenants {
		if w.Tenants[i].Slug == "shop" {
			for j := range w.Tenants[i].Items {
				if w.Tenants[i].Items[j].ID == "TSK-004" {
					w.Tenants[i].Items[j].Plain = "Dark <script>alert(1)</script> **bold** [x](javascript:alert(1)) a_b `c` \\ &"
				}
			}
		}
	}
	if err := save(path, w); err != nil {
		t.Fatal(err)
	}
	for _, style := range []string{"bluf", "rag", "ppp"} {
		out := ragOut(t, "--style", style, "--format", "md", "--since", "2026-10-20", "-t", "shop")
		want := "Dark &lt;script&gt;alert(1)&lt;/script&gt; \\*\\*bold\\*\\* \\[x\\](javascript:alert(1)) a\\_b \\`c\\` \\\\ &amp;"
		if strings.Contains(out, "<script>") || strings.Contains(out, "**bold") || !strings.Contains(out, want) {
			t.Errorf("%s: md not escaped (want %q):\n%s", style, want, out)
		}
	}
}

func TestNewsStyleBLUFMatchesCounts(t *testing.T) {
	ragBoard(t)
	out := ragOut(t, "--style", "bluf", "--format", "json", "--since", "2026-10-20", "-t", "shop")
	var rep ragReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if want := "Needs a decision: 2 red, 2 amber: Shop: Checkout crashes on launch."; rep.BLUF != want {
		t.Fatalf("bluf %q", rep.BLUF)
	}
	c := ragCountsJSON{}
	c.Red, c.Amber, c.Green, c.Done = ragCounts([]newsRag{{Rag: ragGreen}, {Rag: ragGreen}, {Rag: ragGreen, Done: true}})
	if got := ragBLUF([]newsRag{{Rag: ragGreen}, {Rag: ragGreen}, {Rag: ragGreen, Done: true}}); got != "All on track; 2 green, 1 done." {
		t.Fatalf("got %q", got)
	}
	if got := ragBLUF([]newsRag{{Rag: ragGreen, Done: true}}); got != "All on track; 1 done." {
		t.Fatalf("got %q", got)
	}
}

func TestNewsStylePPPGrouping(t *testing.T) {
	rag := []newsRag{
		{Tenant: "a", ID: "TSK-10", Rag: ragRed}, {Tenant: "b", ID: "TSK-1", Rag: ragRed}, {Tenant: "a", ID: "TSK-2", Rag: ragAmber},
		{Tenant: "a", ID: "TSK-9", Rag: ragGreen, State: "ready"}, {Tenant: "b", ID: "TSK-3", Rag: ragGreen, State: "doing"},
		{Tenant: "a", ID: "TSK-5", Rag: ragGreen, State: "doing"}, {Tenant: "a", ID: "TSK-4", Rag: ragGreen, State: "doing"},
	}
	var ids []string
	for _, r := range ragOrdered(rag, "ppp") {
		ids = append(ids, r.Tenant+"/"+r.ID)
	}
	if got := strings.Join(ids, " "); got != "a/TSK-10 a/TSK-2 b/TSK-1 a/TSK-4 a/TSK-5 a/TSK-9 b/TSK-3" {
		t.Fatalf("order: %s", got)
	}
}

func TestNewsStyleNoteCapital(t *testing.T) {
	if got := ragOut(t); got == "" && false {
		t.Log(got)
	}
	ragBoard(t)
	out := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-t", "shop")
	if !strings.Contains(out, "Ship the new home page. Live on all regions") {
		t.Fatalf("note not capitalised:\n%s", out)
	}
}

func TestNewsStyleJSONSchema(t *testing.T) {
	ragBoard(t)
	out := ragOut(t, "--style", "ppp", "--format", "json", "--since", "2026-10-20", "-t", "shop")
	var rep ragReport
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rep); err != nil {
		t.Fatal(err)
	}
	if rep.Style != "ppp" || rep.Counts.Red != 2 || rep.Counts.Amber != 2 || rep.Counts.Green != 2 || rep.Counts.Done != 1 || len(rep.Items) != 7 {
		t.Fatalf("report: %+v", rep)
	}
	if rep.Items[0].Section != "done" || rep.Items[1].Section != "problems" || rep.Items[6].Section != "next" {
		t.Fatalf("ppp order: %+v", rep.Items)
	}
	// a round trip gives the same bytes: stable keys and order
	b, _ := json.MarshalIndent(rep, "", "  ")
	if string(b)+"\n" != out {
		t.Fatalf("round trip differs:\n%s\n%s", b, out)
	}
	// key order of the top level and of an item
	var keys []string
	d := json.NewDecoder(strings.NewReader(out))
	d.Token()
	for d.More() {
		k, _ := d.Token()
		keys = append(keys, k.(string))
		var skip json.RawMessage
		d.Decode(&skip)
	}
	if strings.Join(keys, ",") != "style,bluf,counts,items" {
		t.Fatalf("top keys: %v", keys)
	}
	if !strings.Contains(out, `"tenant": "shop",
      "id": "TSK-007",
      "rag": "green",
      "section": "done",
      "text":`) {
		t.Fatalf("item key order:\n%s", out)
	}
	// nothing to report: items is [], not null
	e, _ := ragJSON(nil, "bluf")
	if !strings.Contains(e, `"items": []`) {
		t.Fatalf("empty items:\n%s", e)
	}
}

func TestNewsStyleOutFile(t *testing.T) {
	ragBoard(t)
	if out := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-t", "shop", "-o", "rep/r.md"); !strings.HasPrefix(out, "wrote ") {
		t.Fatalf("out: %q", out)
	}
	got, err := os.ReadFile(filepath.Join("rep", "r.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-t", "shop"); string(got) != want {
		t.Fatalf("file differs from stdout:\n%s\n%s", got, want)
	}
	if bytes.Contains(got, []byte("wrote")) {
		t.Fatal("file holds status text")
	}
	if err := run([]string{"news", "--style", "rag", "-o", ".miniwaves.json"}); err == nil {
		t.Fatal("-o onto the board file must fail")
	}
	if err := os.Symlink(".miniwaves.json", "link.md"); err != nil {
		t.Skip("no symlinks")
	}
	if err := run([]string{"news", "--style", "rag", "-o", "link.md"}); err == nil {
		t.Fatal("-o through a symlink to the board file must fail")
	}
	// a symlink to some other file is replaced, not written through
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("keep"), 0o644)
	if err := os.Symlink(outside, "other.md"); err != nil {
		t.Fatal(err)
	}
	ragOut(t, "--style", "rag", "--since", "2026-10-20", "-t", "shop", "-o", "other.md")
	if b, _ := os.ReadFile(outside); string(b) != "keep" {
		t.Fatalf("wrote through the symlink: %q", b)
	}
	if fi, err := os.Lstat("other.md"); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("symlink not replaced: %v", err)
	}
	// -o - is stdout
	if out := ragOut(t, "--style", "rag", "--since", "2026-10-20", "-t", "shop", "-o", "-"); !strings.Contains(out, "🔴 Shop: Checkout") || strings.HasPrefix(out, "wrote") {
		t.Fatalf("-o -: %q", out)
	}
}
