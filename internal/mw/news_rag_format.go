package mw

import (
	"encoding/json"
	"fmt"
	"html"
	"sort"
	"strings"
)

// Report sections of mw news --style. Every RAG line belongs to exactly one:
//
//	done      a green line for an item done since the cursor
//	problems  red and amber lines
//	next      the other green lines (doing before ready)
const (
	ragSecDone     = "done"
	ragSecProblems = "problems"
	ragSecNext     = "next"
)

var ragSecHeads = []struct{ key, head string }{{ragSecDone, "Done"}, {ragSecProblems, "Problems"}, {ragSecNext, "Next"}}

// mdEscape makes user text safe in CommonMark: backslash before \\ * _ ` [ ], entities for < > &.
func mdEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '*', '_', '`', '[', ']':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func ragSection(r newsRag) string {
	switch {
	case r.Done:
		return ragSecDone
	case r.Rag == ragGreen:
		return ragSecNext
	}
	return ragSecProblems
}

// ragSections groups the list by section. The list order (red, amber, green, then tenant and id) is kept
// inside a group; in "next" the doing items come before the ready ones.
func ragSections(rag []newsRag) map[string][]newsRag {
	g := map[string][]newsRag{}
	for _, r := range rag {
		s := ragSection(r)
		g[s] = append(g[s], r)
	}
	// tenants do not interleave; inside one: red before amber, doing before ready, then the numeric id
	rank := func(r newsRag) int {
		if r.Rag == ragRed || (r.Rag == ragGreen && r.State == "doing") {
			return 0
		}
		return 1 // amber; a ready item
	}
	for _, k := range []string{ragSecProblems, ragSecNext} {
		l := g[k]
		sort.SliceStable(l, func(i, j int) bool {
			a, b := l[i], l[j]
			if a.Tenant != b.Tenant {
				return a.Tenant < b.Tenant
			}
			if rank(a) != rank(b) {
				return rank(a) < rank(b)
			}
			return ragIDLess(a.ID, b.ID)
		})
	}
	return g
}

// ragLine is the text of one line, the node tag included; style bluf and rag prefix a done line with "Done: ".
func ragLine(r newsRag, doneLabel bool) string {
	return ragLineEsc(r, doneLabel, func(s string) string { return s })
}

// ragLineEsc is ragLine with esc applied to the user text and the node name (the brackets stay literal).
func ragLineEsc(r newsRag, doneLabel bool, esc func(string) string) string {
	s := esc(r.Text)
	if r.Done && doneLabel {
		s = "Done: " + s
	}
	if r.Node != "" {
		s += " [" + esc(r.Node) + "]"
	}
	return s
}

// ragCounts: red, amber, green (active) and done lines.
func ragCounts(rag []newsRag) (red, amber, green, done int) {
	for _, r := range rag {
		switch {
		case r.Done:
			done++
		case r.Rag == ragRed:
			red++
		case r.Rag == ragAmber:
			amber++
		default:
			green++
		}
	}
	return
}

// ragReport is the json of mw news --style (the stable schema):
//
//	{"style": "bluf|rag|ppp", "bluf": "...",
//	 "counts": {"red": n, "amber": n, "green": n, "done": n},
//	 "items": [{"tenant", "id", "rag": "red|amber|green", "section": "done|problems|next",
//	            "text", "node", "state": "doing|ready|blocked|done"}]}
//
// green counts the active green items only; done counts the items done since the cursor (rag green, section
// done). items follow the printed order: red, amber, green for bluf and rag; Done, Problems, Next for ppp.
// node is "" when no node is known. The keys never change order.
type ragReport struct {
	Style  string        `json:"style"`
	BLUF   string        `json:"bluf"`
	Counts ragCountsJSON `json:"counts"`
	Items  []ragItemJSON `json:"items"`
}

type ragCountsJSON struct {
	Red   int `json:"red"`
	Amber int `json:"amber"`
	Green int `json:"green"`
	Done  int `json:"done"`
}

type ragItemJSON struct {
	Tenant  string `json:"tenant"`
	ID      string `json:"id"`
	Rag     string `json:"rag"`
	Section string `json:"section"`
	Text    string `json:"text"`
	Node    string `json:"node"`
	State   string `json:"state"`
}

// ragOrdered is the list in printed order.
func ragOrdered(rag []newsRag, style string) []newsRag {
	if style != "ppp" {
		return rag
	}
	g := ragSections(rag)
	var out []newsRag
	for _, s := range ragSecHeads {
		out = append(out, g[s.key]...)
	}
	return out
}

func ragJSON(rag []newsRag, style string) (string, error) {
	rep := ragReport{Style: style, BLUF: ragBLUF(rag), Items: []ragItemJSON{}}
	rep.Counts.Red, rep.Counts.Amber, rep.Counts.Green, rep.Counts.Done = ragCounts(rag)
	for _, r := range ragOrdered(rag, style) {
		rep.Items = append(rep.Items, ragItemJSON{r.Tenant, r.ID, r.Rag, ragSection(r), r.Text, r.Node, r.State})
	}
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// renderRag draws the report: style bluf puts the BLUF line first, rag is the list alone, ppp is the BLUF
// line and the sections Done, Problems and Next. Formats: md, text, html, json.
func renderRag(m *newsModel, style, format string) (string, error) {
	if format == "json" {
		return ragJSON(m.Rag, style)
	}
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	esc := html.EscapeString
	withBLUF := style != "rag"
	if format == "html" {
		w("<article>\n")
	}
	if withBLUF {
		line := ragBLUF(m.Rag)
		switch format {
		case "md":
			w("**%s**\n", mdEscape(line))
		case "html":
			w("<p><strong>%s</strong></p>\n", esc(line))
		default:
			w("%s\n", line)
		}
	}
	item := func(r newsRag, doneLabel bool) {
		switch format {
		case "md":
			w("- %s %s\n", ragMarker[r.Rag], ragLineEsc(r, doneLabel, mdEscape))
		case "html":
			w("<li>%s %s</li>\n", ragMarker[r.Rag], esc(ragLine(r, doneLabel)))
		default:
			w("%s %s\n", ragMarker[r.Rag], ragLine(r, doneLabel))
		}
	}
	if style == "ppp" {
		g := ragSections(m.Rag)
		for _, s := range ragSecHeads {
			switch format {
			case "md":
				w("\n## %s\n\n", s.head)
			case "html":
				w("<h2>%s</h2>\n", s.head)
			default:
				w("\n%s\n", s.head)
			}
			if len(g[s.key]) == 0 {
				switch format {
				case "html":
					w("<p>Nothing.</p>\n")
				default:
					w("Nothing.\n")
				}
				continue
			}
			if format == "html" {
				w("<ul>\n")
			}
			for _, r := range g[s.key] {
				item(r, false)
			}
			if format == "html" {
				w("</ul>\n")
			}
		}
	} else if len(m.Rag) > 0 {
		switch format {
		case "html":
			w("<ul>\n")
		default:
			if withBLUF {
				w("\n")
			}
		}
		for _, r := range m.Rag {
			item(r, true)
		}
		if format == "html" {
			w("</ul>\n")
		}
	}
	if format == "html" {
		w("</article>\n")
	}
	return b.String(), nil
}
