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
			w.Tenants[i].Items[3].Plain = `Dark <script>alert(1)</script> & "mode"`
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
}
