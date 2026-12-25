package db

import (
	"fmt"
	"strings"
	"testing"

	"heliosian/internal/cells"
	"heliosian/internal/store"
)

func newPage(as, name, parent string) Edit {
	return Edit{Insert: "DOCUMENT", As: as, Row: map[string]any{"kind": "wiki", "name": name, "parent": parent, "content": "cnt00000000101", "author": student}}
}

func TestAWikiPagesAddressIsAsLongAsALinkMayBe(t *testing.T) {
	s := sample(t)
	long := strings.Repeat("学", store.CellLimit)
	refused := func(what string, edits ...Edit) {
		t.Helper()
		if _, err := writeAs(s, student, edits...); err == nil || !strings.Contains(err.Error(), "address") || len(err.Error()) > 500 {
			t.Errorf("%s: %.200v", what, err)
		}
	}
	refused("a page with a long title", newPage("", long, ""))
	title := strings.Repeat("Trips and camps ", 10)
	chain := []Edit{newPage("p0", title, "")}
	for i := range nestMost - 1 {
		chain = append(chain, newPage(fmt.Sprint("p", i+1), title, fmt.Sprint("@p", i)))
	}
	refused("pages nested past the limit", chain...)
	ids, err := writeAs(s, student, newPage("top", "Trips", ""), newPage("sub", "Camps", "@top"), newPage("deep", "What to bring", "@sub"), newPage("wide", strings.Repeat("a", 900), ""))
	if err != nil {
		t.Fatalf("ordinary pages: %v", err)
	}
	refused("a long title above other pages", Edit{Set: ids[0], Cells: map[string]any{"name": long}})
	top, _ := s.Model().Table("DOCUMENT").Get(ids[0])
	room := cells.MaxURLLength - len(strings.TrimSuffix(top["href"], "Trips")) - len("/Camps")
	refused("a title too long only for the page two under it", Edit{Set: ids[0], Cells: map[string]any{"name": strings.Repeat("b", room)}})
	refused("a page moved under a long address", Edit{Set: ids[1], Cells: map[string]any{"parent": ids[3], "name": strings.Repeat("c", 90)}})
	if _, err := writeAs(s, student, Edit{Set: ids[0], Cells: map[string]any{"name": "Field trips"}}); err != nil {
		t.Errorf("an ordinary new title: %v", err)
	}
	if deep, _ := s.Model().Table("DOCUMENT").Get(ids[2]); deep["path"] != "/p/Field-trips/Camps/What-to-bring" {
		t.Errorf("the page two under it is at %q", deep["path"])
	}
}

func TestAnAddressPastTheLimitIsNeverHeldWhole(t *testing.T) {
	above := store.Row{"id": "doc00000000201", "kind": "wiki", "name": strings.Repeat("学", store.CellLimit)}
	row := store.Row{"id": "doc00000000202", "kind": "wiki", "name": "Under it", "parent": above["id"]}
	documentLinks(row, func(id string) store.Row { return map[string]store.Row{above["id"]: above}[id] }, func(string) string { return "" })
	if n := len(row["href"]); n <= cells.MaxURLLength || n > 4*cells.MaxURLLength {
		t.Errorf("the address of a page under a long title is kept at %d bytes", n)
	}
}
