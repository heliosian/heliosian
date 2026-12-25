package db

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"heliosian/internal/blob"
	"heliosian/internal/store"
)

func nested(as, name, parent string) Edit {
	return Edit{Insert: "GROUP", As: as, Row: map[string]any{"kind": "group", "name": name, "status": "open", "added_by": student, "parent": parent, "posting": "none", "replying": "none"}}
}

func nestedUnder(top, name string, n int) []Edit {
	edits := []Edit{}
	for i := range n {
		parent := top
		if i > 0 {
			parent = fmt.Sprint("@n", i-1)
		}
		edits = append(edits, nested(fmt.Sprint("n", i), name, parent))
	}
	return edits
}

func tooDeep(err error) bool {
	return err != nil && strings.Contains(err.Error(), "nothing sits under more than")
}

func TestGroupsNestOnlySoDeep(t *testing.T) {
	s := sample(t)
	list := writeListOf(t, s, student)
	if _, err := writeAs(s, student, nestedUnder(list, "In", nestMost+1)...); !tooDeep(err) {
		t.Errorf("%d groups inside a list: %v", nestMost+1, err)
	}
	deep, err := writeAs(s, student, nestedUnder(list, "In", nestMost)...)
	if err != nil {
		t.Fatalf("%d groups inside a list: %v", nestMost, err)
	}
	if _, err := writeAs(s, student, nested("", "One more", deep[nestMost-1])); !tooDeep(err) {
		t.Errorf("one group more: %v", err)
	}
	if _, err := writeAs(s, student, nested("", "Beside", deep[nestMost-2])); err != nil {
		t.Errorf("a group beside the deepest: %v", err)
	}
	pair, err := writeAs(s, student, nested("up", "Up", list), nested("", "Down", "@up"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeAs(s, student, Edit{Set: pair[0], Cells: map[string]any{"parent": deep[nestMost-2]}}); !tooDeep(err) {
		t.Errorf("a group moved where what is under it is too deep: %v", err)
	}
	if _, err := writeAs(s, student, Edit{Set: pair[0], Cells: map[string]any{"parent": deep[nestMost-3]}}); err != nil {
		t.Errorf("the same group moved one higher: %v", err)
	}
	if _, err := writeAs(s, student, Edit{Set: deep[0], Cells: map[string]any{"name": "Renamed"}}); err != nil {
		t.Errorf("a new name above the deepest: %v", err)
	}
}

func TestWikiPagesNestOnlySoDeep(t *testing.T) {
	s := sample(t)
	pages := []Edit{newPage("p0", "p", "")}
	for i := range nestMost + 1 {
		pages = append(pages, newPage(fmt.Sprint("p", i+1), "p", fmt.Sprint("@p", i)))
	}
	if _, err := writeAs(s, student, pages...); !tooDeep(err) {
		t.Errorf("a page under %d others: %v", nestMost+1, err)
	}
	if _, err := writeAs(s, student, pages[:nestMost+1]...); err != nil {
		t.Errorf("a page under %d others: %v", nestMost, err)
	}
}

func TestAGroupsSearchTextRepeatsOnlySoMuchOfWhatItIsUnder(t *testing.T) {
	s := sample(t)
	list := writeListOf(t, s, student)
	ids, err := writeAs(s, student, nestedUnder(list, strings.Repeat("学", store.CellLimit), nestMost)...)
	if err != nil {
		t.Fatal(err)
	}
	small, err := writeAs(s, student, nested("", "Tide pools", ids[nestMost-2]))
	if err != nil {
		t.Fatal(err)
	}
	m := s.Model()
	g, _ := m.Table("GROUP").Get(small[0])
	if n := utf8.RuneCountInString(m.searchInput("GROUP", g)); n > searchHeadLine+100 {
		t.Errorf("a group of two words under long names has %d characters to search", n)
	}
	sub, err := writeAs(s, student, nested("a", "Field trips", list), nested("b", "Coast", "@a"), nested("", "Tide pools", "@b"))
	if err != nil {
		t.Fatal(err)
	}
	g, _ = s.Model().Table("GROUP").Get(sub[2])
	if got := s.Model().searchInput("GROUP", g); !strings.Contains(got, "Under: Mine › Field trips › Coast\n") && !strings.HasSuffix(got, "Under: Mine › Field trips › Coast") {
		t.Errorf("an ordinary group's search text reads %q", got)
	}
}

func TestAnEmailInsideEmailsIsReadOnlySoDeep(t *testing.T) {
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	x := &Extractor{s: s, bucket: bucket, asked: map[string]int{}}
	raw := "Subject: The last\r\nContent-Type: text/plain\r\n\r\nTide pools on Friday.\r\n"
	for i := range nestMost + 5 {
		raw = fmt.Sprintf("Subject: Forward %d\r\nContent-Type: multipart/mixed; boundary=b%d\r\n\r\n--b%d\r\nContent-Type: message/rfc822\r\n\r\n%s\r\n--b%d--\r\n", i, i, i, raw, i)
	}
	if _, err := bucket.Put(t.Context(), "content/m", mailType, []byte(raw), 0); err != nil {
		t.Fatal(err)
	}
	ids := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "m", Row: map[string]any{"hash": "m", "blob": "content/m", "mime": mailType, "size": fmt.Sprint(len(raw))}},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "mail", "content": "@m"}},
	})
	at, depth := ids[1], 0
	for {
		if err := x.read(at); err != nil {
			t.Fatalf("reading the email %d deep: %v", depth, err)
		}
		if row, _ := s.Model().Table("DOCUMENT").Get(at); row["extracted"] == "" {
			t.Fatalf("the email %d deep is still to be read, so every start reads it again", depth)
		}
		under := children(s, at)
		if len(under) == 0 {
			break
		}
		at, depth = under[0]["id"], depth+1
	}
	if depth != nestMost {
		t.Errorf("the emails were read %d deep, want %d", depth, nestMost)
	}
}
