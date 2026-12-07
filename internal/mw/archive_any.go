package mw

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Per-item archive and restore. The archive file format is unchanged (schema 9): an item archived one by one
// carries archived_from and archived_at, a bulk-archived item does not (no field = it was done). Readers that
// do not know the fields keep them (Item.extra), so an older mw round-trips the file.

// archivedFromOf is the state an archived item had before it was archived.
func archivedFromOf(it Item) string {
	if it.ArchivedFrom == "" {
		return "done"
	}
	return it.ArchivedFrom
}

// archivedAtOf is when an item was archived; the bulk form recorded no time, so its last update stands in.
func archivedAtOf(it Item) string {
	if it.ArchivedAt != "" {
		return it.ArchivedAt
	}
	return it.Updated
}

// archiveReasonOf reads the reason from the item's last archive event (note "was: STATE[; reason: TEXT]").
func archiveReasonOf(it Item) string {
	e, ok := lastEvent(it, "archive")
	if !ok {
		return ""
	}
	if _, r, found := strings.Cut(e.Note, "; reason: "); found {
		return r
	}
	return ""
}

// childrenOf lists the items on the board that hang under id (parent, or a wave's members).
func archChildIDs(t *Tenant, id string) []string {
	var out []string
	for _, c := range t.Items {
		if c.Parent == id || (c.Wave == id && c.Kind != "wave") {
			out = append(out, c.ID)
		}
	}
	return out
}

func writeArchive(path, slug string, a *archiveDoc) error {
	if err := os.MkdirAll(filepath.Dir(archivePath(path, "x")), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return writeFileAtomic(archivePath(path, slug), append(b, '\n'))
}

// archiveItems is mw archive -t T ID...: any state, with an event, atomic (every refusal comes before any write).
func archiveItems(path string, w *Workspace, o map[string]string, ids []string) error {
	if err := allowOptions(o, "tenant", "session", "reason", "with-children"); err != nil {
		return err
	}
	if o["tenant"] == "" {
		return errors.New("mw archive ID needs -t SLUG")
	}
	t, err := selectTenant(w, o)
	if err != nil {
		return err
	}
	at, err := loadArchive(path, t.Slug)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	var order []string
	for _, id := range ids {
		id = strings.ToUpper(id)
		if _, e := itemByID(t, id); e != nil {
			for _, a := range at.Items {
				if a.ID == id {
					return fmt.Errorf("%s is already archived", id)
				}
			}
			return e
		}
		if !set[id] {
			set[id] = true
			order = append(order, id)
		}
	}
	if o["with-children"] == "true" {
		for grew := true; grew; {
			grew = false
			for id := range set {
				for _, c := range archChildIDs(t, id) {
					if !set[c] {
						set[c], grew = true, true
					}
				}
			}
		}
	}
	for _, id := range order {
		var left []string
		for _, c := range archChildIDs(t, id) {
			if !set[c] {
				left = append(left, c)
			}
		}
		if len(left) > 0 {
			return fmt.Errorf("%s has %d child item(s) on the board (%s): archive them too or use --with-children", id, len(left), strings.Join(left, ", "))
		}
	}
	sessionID := value(o, "session", os.Getenv("MW_SESSION"))
	actor := displayName(sessionID)
	if sessionID == "" {
		actor = localName
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	reason := strings.TrimSpace(o["reason"])
	pos := map[string]int{}
	for i, a := range at.Items {
		pos[a.ID] = i
	}
	var kept []Item
	moved := 0
	for i := range t.Items {
		it := t.Items[i]
		if !set[it.ID] {
			kept = append(kept, it)
			continue
		}
		prev := it.Status
		if it.Assignee != "" {
			fmt.Fprintf(os.Stderr, "warning: %s was claimed by session %s: claim cleared\n", it.ID, displayName(it.Assignee))
			releaseOwner(w, &it)
		}
		for _, d := range t.Items {
			if d.Status == "blocked" && !set[d.ID] {
				if e, ok := lastEvent(d, "block"); ok && e.On == it.ID {
					fmt.Fprintf(os.Stderr, "warning: %s is blocked on %s, which is now archived\n", d.ID, it.ID)
				}
			}
		}
		note := "was: " + prev
		if reason != "" {
			note += "; reason: " + reason
		}
		emit(&it, stamp, "archive", actor, note)
		it.ArchivedFrom, it.ArchivedAt = prev, stamp
		if prev == "done" {
			t.Archived++
		}
		if i, dup := pos[it.ID]; dup { // a copy on both sides (crash or merge): the board copy is the newer one
			at.Items[i] = it
		} else {
			at.Items = append(at.Items, it)
		}
		moved++
	}
	t.Items = kept
	if err := writeArchive(path, t.Slug, at); err != nil { // archive first: a crash leaves a copy on both sides, never a loss
		return err
	}
	if err := save(path, w); err != nil {
		return err
	}
	fmt.Printf("archived %d item(s) in %s (%s)\n", moved, t.Slug, strings.Join(order, ", "))
	return nil
}

// restoreCommand is mw restore|unarchive -t T ID...
func restoreCommand(path string, w *Workspace, args []string) error {
	o, pos, err := options(args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: mw restore ID... [-t SLUG]")
	}
	if err := allowOptions(o, "tenant", "session"); err != nil {
		return err
	}
	t, err := selectTenant(w, o)
	if err != nil {
		return err
	}
	at, err := loadArchive(path, t.Slug)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	var order []string
	for _, id := range pos {
		id = strings.ToUpper(id)
		if want[id] {
			continue
		}
		if _, e := itemByID(t, id); e == nil {
			return fmt.Errorf("%s is not archived", id)
		}
		found := false
		for _, a := range at.Items {
			if a.ID == id {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("item %s not found in the archive of %s", id, t.Slug)
		}
		want[id] = true
		order = append(order, id)
	}
	sessionID := value(o, "session", os.Getenv("MW_SESSION"))
	actor := displayName(sessionID)
	if sessionID == "" {
		actor = localName
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	var rest []Item
	var back []string
	for _, a := range at.Items {
		if !want[a.ID] {
			rest = append(rest, a)
			continue
		}
		prev := archivedFromOf(a)
		to := prev
		if to == "doing" {
			to = "ready"
		}
		a.Status, a.Updated, a.Assignee, a.ArchivedFrom, a.ArchivedAt = to, stamp, "", "", ""
		if prev == "doing" {
			a.StartedOn = ""
		}
		emit(&a, stamp, "restore", actor, "back to: "+to)
		if prev == "done" && t.Archived > 0 {
			t.Archived--
		}
		for _, up := range []string{a.Parent, a.Wave} {
			if up == "" {
				continue
			}
			if _, e := itemByID(t, up); e != nil && !want[up] {
				fmt.Fprintf(os.Stderr, "warning: %s hangs under %s, which is still archived\n", a.ID, up)
			}
		}
		t.Items = append(t.Items, a)
		back = append(back, a.ID+" -> "+to)
	}
	at.Items = rest
	if err := save(path, w); err != nil { // board first: a crash leaves a copy on both sides, never a loss
		return err
	}
	if err := writeArchive(path, t.Slug, at); err != nil {
		return err
	}
	fmt.Printf("restored %d item(s) in %s (%s)\n", len(back), t.Slug, strings.Join(back, ", "))
	return nil
}

type archivedRow struct {
	Tenant       string `json:"tenant" toon:"tenant"`
	ID           string `json:"id" toon:"id"`
	Type         string `json:"type" toon:"type"`
	State        string `json:"state" toon:"state"` // the state it had before it was archived
	Title        string `json:"title" toon:"title"`
	Ticket       string `json:"ticket,omitempty" toon:"ticket,omitempty"`
	Archived     bool   `json:"archived" toon:"-"`
	ArchivedFrom string `json:"archived_from" toon:"archived_from"`
	ArchivedAt   string `json:"archived_at" toon:"archived_at"`
	Reason       string `json:"archived_reason,omitempty" toon:"archived_reason,omitempty"`
}

// listArchived is mw list -t T --archived: every archived item, all kinds, newest archive first. --kind keeps one kind,
// --status keeps the previous state.
func listArchived(t *Tenant, o map[string]string, limit int) error {
	at, err := loadArchive(t.board, t.Slug)
	if err != nil {
		return err
	}
	rows := []archivedRow{}
	for _, it := range at.Items {
		if o["kind"] != "" && it.Kind != o["kind"] {
			continue
		}
		if o["status"] != "" && archivedFromOf(it) != o["status"] {
			continue
		}
		rows = append(rows, archivedRow{t.Slug, it.ID, it.Kind, archivedFromOf(it), compactText(it.Title, 72), it.Ticket, true,
			archivedFromOf(it), archivedAtOf(it), archiveReasonOf(it)})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ArchivedAt > rows[j].ArchivedAt })
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return printData(rows, o)
}
