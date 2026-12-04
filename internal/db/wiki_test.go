package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/blob"
	"heliosian/internal/store"
)

func TestTheLoadRefusesWikiPagesInALoopOrUnderOtherDocuments(t *testing.T) {
	s := sample(t)
	loop := []Edit{
		{Insert: "DOCUMENT", As: "one", Row: map[string]any{"kind": "wiki", "name": "One"}},
		{Insert: "DOCUMENT", As: "two", Row: map[string]any{"kind": "wiki", "name": "Two", "parent": "@one"}},
		{Set: "@one", Cells: map[string]any{"parent": "@two"}},
	}
	if _, err := applyErr(s, loop); err == nil {
		t.Fatal("two wiki pages under each other loaded")
	}
	mail := s.Model().Table("DOCUMENT").All()[0]
	if _, err := applyErr(s, []Edit{{Insert: "DOCUMENT", Row: map[string]any{"kind": "wiki", "name": "Three", "parent": mail["id"]}}}); err == nil {
		t.Fatalf("a wiki page under %s %s loaded", mail["kind"], mail["id"])
	}
}

func TestWikiSideCards(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	save := func(page wikiPage) string {
		t.Helper()
		id, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, page)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	cards := func(id string) []store.Row {
		out := []store.Row{}
		for _, row := range s.Model().Table("DOCUMENT").Referencing("parent", id) {
			if row["relation"] == "side" {
				out = append(out, row)
			}
		}
		slices.SortFunc(out, func(a, b store.Row) int { return store.CompareKeys(a["order"], b["order"]) })
		return out
	}
	id := save(wikiPage{Name: "Pickup", Body: "At the gate.", Sides: []wikiSide{{Name: "Contacts", Body: "Ask the office."}, {Name: "Times", Body: "3:15"}}})
	got := cards(id)
	if len(got) != 2 || got[0]["name"] != "Contacts" || got[1]["name"] != "Times" {
		t.Fatalf("the cards read %v", got)
	}
	save(wikiPage{Document: id, Name: "Pickup", Body: "At the gate.", Sides: []wikiSide{{ID: got[1]["id"], Name: "Times", Body: "3:30"}}})
	after := cards(id)
	if len(after) != 1 || after[0]["id"] != got[1]["id"] {
		t.Fatalf("after dropping one the cards read %v", after)
	}
	if content, _ := s.Model().Table("CONTENT").Get(after[0]["content"]); content["size"] != "4" {
		t.Fatalf("the rewritten card's content reads %v", content)
	}
	save(wikiPage{Document: id, Name: "Pickup again", Body: "At the gate."})
	if len(cards(id)) != 1 {
		t.Fatal("a save sending no cards changed them")
	}
	if _, err := Write(ctx, s, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, Batch{Batch: []Edit{{Delete: after[0]["id"]}, {Delete: id}}}); err != nil {
		t.Fatalf("deleting the page and its card: %v", err)
	}
}

func TestTheImportStartsWikiPages(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	save := func(page wikiPage) (string, error) {
		id, _, err := saveWiki(ctx, s, pics, access.System(setupEnv.System), setupEnv, page)
		return id, err
	}
	top, err := save(wikiPage{Name: "Academics", Body: "How the school teaches."})
	if err != nil {
		t.Fatalf("the import's page: %v", err)
	}
	sub, err := save(wikiPage{Parent: top, Name: "Reading", Body: "Every day.", Sides: []wikiSide{{Name: "Common Questions", Body: "- When does it start?"}}})
	if err != nil {
		t.Fatalf("the import's sub-page with a card: %v", err)
	}
	if row, _ := s.Model().Table("DOCUMENT").Get(sub); row["parent"] != top || row["author"] != "" || len(s.Model().Table("DOCUMENT").Referencing("parent", sub)) != 1 {
		t.Fatalf("the imported sub-page reads %v", row)
	}
}

func TestWikiSlugs(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	save := func(viewer string, page wikiPage) (string, error) {
		id, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: viewer, Now: testNow}, page)
		return id, err
	}
	slugOf := func(id string) string {
		row, _ := s.Model().Table("DOCUMENT").Get(id)
		return row["slug"]
	}
	id, err := save(student, wikiPage{Name: "Pickup", Slug: "pickup", Body: "At the gate."})
	if err != nil || slugOf(id) != "pickup" {
		t.Fatalf("the author's new page with a slug: %v %q", err, slugOf(id))
	}
	if _, err := save(staff, wikiPage{Document: id, Name: "Pickup", Slug: "pickup", Body: "At the side gate."}); err != nil {
		t.Fatalf("someone else's edit keeping the slug: %v", err)
	}
	for _, bad := range []string{"Pickup", "pick--up", "-pickup", "pick up", "doc00000000101", strings.Repeat("a", 41)} {
		if _, err := save(student, wikiPage{Document: id, Name: "Pickup", Slug: bad, Body: "At the side gate."}); err == nil {
			t.Errorf("the slug %q was taken", bad)
		}
	}
	if _, err := save(student, wikiPage{Name: "Another", Slug: "getting-started", Body: "x"}); err == nil {
		t.Fatal("a second page took a slug another page has")
	}
	if _, err := save(student, wikiPage{Document: id, Name: "Pickup", Slug: "pickup-times", Body: "At the side gate."}); err != nil {
		t.Fatalf("the author's change of slug: %v", err)
	}
	m := s.Model()
	if redirect, ok := m.Table("REDIRECT").Find("wiki", "/p/pickup"); !ok || redirect["new"] != "/p/"+id {
		t.Fatalf("the old slug's redirect reads %v", redirect)
	}
	if seen := as(t, s, student, `(from REDIRECT (where (= app "wiki")))`); len(seen) != 1 {
		t.Fatalf("a student reads %d of the wiki's redirects", len(seen))
	}
	for _, key := range []string{id, "pickup-times", "pickup"} {
		if got := m.wikiPageAt(key); got != id {
			t.Errorf("%s finds %q", key, got)
		}
	}
	if got := m.wikiPageAt("doc00000000001"); got != "" {
		t.Errorf("a newsletter's id finds %q", got)
	}
	if _, err := save(parent, wikiPage{Document: id, Name: "Pickup", Slug: "", Body: "At the side gate."}); err != nil || slugOf(id) != "" {
		t.Fatalf("a wiki admin's removal of the slug: %v %q", err, slugOf(id))
	}
	imported, _, err := saveWiki(ctx, s, pics, access.System(setupEnv.System), setupEnv, wikiPage{Name: "Imported", Body: "From the doc."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := save(student, wikiPage{Document: imported, Name: "Imported", Slug: "imported", Body: "From the doc."}); err == nil {
		t.Fatal("someone gave a page with no author a slug")
	}
	if _, err := save(parent, wikiPage{Document: imported, Name: "Imported", Slug: "imported", Body: "From the doc."}); err != nil {
		t.Fatalf("a wiki admin's slug on a page with no author: %v", err)
	}
}

func TestWikiAddresses(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	save := func(page wikiPage) (string, error) {
		id, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, page)
		return id, err
	}
	pathOf := func(id string) string {
		row, _ := s.Model().Table("DOCUMENT").Get(id)
		return s.Model().WikiPath(row)
	}
	top, err := save(wikiPage{Name: "School Tours", Slug: "tours", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := save(wikiPage{Parent: top, Name: "Getting Started!", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got := pathOf(sub); got != "/p/tours/Getting-Started" {
		t.Fatalf("the sub-page's address is %s", got)
	}
	if _, err := save(wikiPage{Parent: top, Name: "getting started", Body: "x"}); err == nil {
		t.Fatal("a second page under the same parent took the same address")
	}
	if _, err := save(wikiPage{Name: "Getting started", Body: "x"}); err == nil {
		t.Fatal("a page at the top took the address the slug getting-started has")
	}
	if _, err := save(wikiPage{Parent: "doc00000000105", Name: "Getting Started", Body: "x"}); err != nil {
		t.Fatalf("a page with the same title under another parent: %v", err)
	}
	for _, key := range []string{"tours/Getting-Started", "TOURS/getting-started", sub} {
		if got := s.Model().wikiPageAt(key); got != sub {
			t.Errorf("%s finds %q", key, got)
		}
	}
	if _, err := save(wikiPage{Document: top, Name: "School Tours", Slug: "visits", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := save(wikiPage{Document: sub, Parent: top, Name: "Getting Started", Slug: "start", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := pathOf(sub); got != "/p/visits/start" {
		t.Fatalf("the sub-page's address after its slug and its parent's is %s", got)
	}
	for _, key := range []string{"tours/Getting-Started", "visits/Getting-Started", "tours/start", "visits/start"} {
		if got := s.Model().wikiPageAt(key); got != sub {
			t.Errorf("%s finds %q after the moves", key, got)
		}
	}
	if _, err := save(wikiPage{Document: sub, Name: "Getting Started", Slug: "start", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Model().wikiPageAt("visits/start"); got != sub || pathOf(sub) != "/p/start" {
		t.Errorf("after moving to the top the old address finds %q and the page is at %s", got, pathOf(sub))
	}
	if got := s.Model().wikiPageAt("visits/nothing"); got != "" {
		t.Errorf("a missing sub-page finds %q", got)
	}
}

func TestWikiHiddenPages(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	id, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: student, Now: testNow}, wikiPage{Name: "Pickup", Body: "At the gate."})
	if err != nil {
		t.Fatal(err)
	}
	hide := func(viewer string, hidden bool) error {
		_, err := Write(ctx, s, access.Actor{Email: "test"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: []Edit{{Set: id, Cells: map[string]any{"hidden": hidden}}}})
		return err
	}
	hiddenOf := func() string {
		row, _ := s.Model().Table("DOCUMENT").Get(id)
		return row["hidden"]
	}
	if err := hide(student, true); err != nil || hiddenOf() != "Yes" {
		t.Fatalf("the author hiding their page: %v %q", err, hiddenOf())
	}
	if err := hide(guest, false); err == nil {
		t.Fatal("someone else showed the author's page again")
	}
	if err := hide(parent, false); err != nil || hiddenOf() != "No" {
		t.Fatalf("a wiki admin showing the page again: %v %q", err, hiddenOf())
	}
	if _, err := applyErr(s, []Edit{{Insert: "DOCUMENT", Row: map[string]any{"kind": "newsletter", "name": "News", "hidden": "Yes"}}}); err == nil {
		t.Fatal("a hidden newsletter loaded")
	}
}

func TestWikiPicturesArePhotosOfThePage(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	page, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, wikiPage{Name: "Field trips", Body: "Trips."})
	if err != nil {
		t.Fatal(err)
	}
	picture := pngOf(t, 4)
	rec := postFile(t, s, pics, "rowan.ashdown@example.org", "photo", map[string]string{"document": page}, "photo", picture)
	if rec.Code != http.StatusOK {
		t.Fatalf("a parent adds a picture to a wiki page: %d %s", rec.Code, rec.Body.String())
	}
	var out stored
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	photo := out.Result[0]
	again := postFile(t, s, pics, "rowan.ashdown@example.org", "photo", map[string]string{"document": page}, "photo", picture)
	var second stored
	if err := json.Unmarshal(again.Body.Bytes(), &second); again.Code != http.StatusOK || err != nil || len(second.Result) != 1 || second.Result[0] != photo {
		t.Fatalf("the same picture placed on the page again, from a side card or a retried save: %d %s, want %s", again.Code, again.Body.String(), photo)
	}
	row := made(t, s, "PHOTO", photo, "ready")
	if row["document"] != page || hashOf(s, row["original"]) != blob.Hash(picture) || row["image"] == "" {
		t.Fatalf("the page's picture reads %v", row)
	}
	mux := http.NewServeMux()
	Register(mux, s, pics, testTokens)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		serveAs(mux, rec, httptest.NewRequest(http.MethodGet, path, nil), "maya.lindqvist@example.org")
		return rec
	}
	if rec := get("/api/blob/" + photo + "/image"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("the picture's re-encode answered %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := get("/api/blob/" + photo + "/original"); rec.Code != http.StatusNotFound {
		t.Fatalf("the picture as uploaded answered %d", rec.Code)
	}
	if rec := postFile(t, s, pics, "rowan.ashdown@example.org", "photo", map[string]string{"document": "doc00000000001"}, "photo", pngOf(t, 5)); rec.Code != http.StatusForbidden {
		t.Fatalf("a picture of a document that is no wiki page: %d %s", rec.Code, rec.Body.String())
	}
	keep := func(body string) {
		t.Helper()
		if _, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, wikiPage{Document: page, Name: "Field trips", Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	other, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, wikiPage{Name: "Museums", Body: "Downtown."})
	if err != nil {
		t.Fatal(err)
	}
	copied := "![](/api/blob/" + photo + "/image)"
	for _, borrowed := range []wikiPage{{Document: other, Name: "Museums", Body: copied}, {Name: "Zoo", Body: copied}, {Document: other, Name: "Museums", Body: "Downtown.", Sides: []wikiSide{{Name: "Card", Body: copied}}}} {
		if _, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, borrowed); err == nil {
			t.Fatalf("a page borrowed another page's picture: %+v", borrowed)
		}
	}
	keep("---\nheader_image: /api/blob/" + photo + "/image\n---\nTrips.")
	if _, ok := s.Model().Table("PHOTO").Get(photo); !ok {
		t.Fatal("a picture the page names was deleted")
	}
	keep("Trips.")
	if _, ok := s.Model().Table("PHOTO").Get(photo); !ok {
		t.Fatal("a picture an earlier version names was deleted")
	}
}

func TestWikiPages(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	save := func(viewer string, page wikiPage) (string, error) {
		id, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: viewer, Now: testNow}, page)
		return id, err
	}
	written := func(viewer string, e Edit) error {
		_, err := Write(ctx, s, access.Actor{Email: "test"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: []Edit{e}})
		return err
	}
	bodyOf := func(id string) string {
		t.Helper()
		row, _ := s.Model().Table("DOCUMENT").Get(id)
		content, ok := s.Model().Table("CONTENT").Get(row["content"])
		if !ok || content["mime"] != wikiMime {
			t.Fatalf("the page's content reads %v", content)
		}
		raw, _, err := pics.bucket.Get(ctx, content["blob"])
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	id, err := save(parent, wikiPage{Name: " Aftercare tips ", Body: "# Pickup\nBe early."})
	if err != nil {
		t.Fatal(err)
	}
	row, _ := s.Model().Table("DOCUMENT").Get(id)
	if row["kind"] != "wiki" || row["name"] != "Aftercare tips" || row["author"] != parent || row["published"] == "" || bodyOf(id) != "# Pickup\nBe early." {
		t.Fatalf("a new page reads %v", row)
	}
	if again, err := save(staff, wikiPage{Document: id, Name: "Aftercare", Body: "Be on time."}); err != nil || again != id {
		t.Fatalf("another person's edit: %v %v", again, err)
	}
	if row, _ := s.Model().Table("DOCUMENT").Get(id); row["name"] != "Aftercare" || row["author"] != parent || bodyOf(id) != "Be on time." {
		t.Fatalf("the edited page reads %v", row)
	}
	if pages := as(t, s, student, `(from DOCUMENT (where (= id "`+id+`")))`); len(pages) != 1 {
		t.Fatalf("a student reads %d of the new page", len(pages))
	}

	var refusal *access.Refusal
	if _, err := save(guest, wikiPage{Name: "From outside", Body: "a guest's words"}); !errors.As(err, &refusal) || refusal.Status != http.StatusForbidden {
		t.Fatalf("a guest's page: %v", err)
	}
	sum := sha256.Sum256([]byte("a guest's words"))
	if _, err := (&sweeper{s: s, bucket: pics.bucket}).sweepObjects(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if found, _ := pics.bucket.Exists(ctx, "content/"+hex.EncodeToString(sum[:])); found {
		t.Fatal("a refused page's bytes outlived the sweep")
	}
	if _, err := save(parent, wikiPage{Name: "  ", Body: "no title"}); err == nil {
		t.Fatal("a page with no title was saved")
	}
	if err := written(parent, Edit{Insert: "CONTENT", Row: map[string]any{"hash": "abc", "blob": "content/abc", "mime": wikiMime, "size": "3"}}); err == nil {
		t.Fatal("a person inserted content of their own naming")
	}
	if err := written(student, Edit{Delete: id}); err == nil {
		t.Fatal("someone else deleted the page")
	}

	first, err := save(parent, wikiPage{Parent: id, Name: "Pickup", Body: "At the gate."})
	if err != nil {
		t.Fatalf("a sub-page: %v", err)
	}
	second, err := save(parent, wikiPage{Parent: id, Name: "Snacks", Body: "Nut-free."})
	if err != nil {
		t.Fatalf("a second sub-page: %v", err)
	}
	a, _ := s.Model().Table("DOCUMENT").Get(first)
	b, _ := s.Model().Table("DOCUMENT").Get(second)
	if a["parent"] != id || a["kind"] != "wiki" || store.CompareKeys(a["order"], b["order"]) >= 0 {
		t.Fatalf("the sub-pages read %v and %v", a, b)
	}
	if _, err := save(parent, wikiPage{Document: id, Parent: first, Name: "Aftercare", Body: "Be on time."}); err == nil {
		t.Fatal("a page went under its own sub-page")
	}
	if _, err := save(parent, wikiPage{Parent: "doc00000000001", Name: "Under mail", Body: "no"}); err == nil {
		t.Fatal("a page went under a document that is no wiki page")
	}
	if err := written(parent, Edit{Delete: id}); err == nil {
		t.Fatal("a page with sub-pages was deleted")
	}
	if _, err := save(staff, wikiPage{Document: second, Name: "Snacks", Body: "Nut-free."}); err != nil {
		t.Fatalf("moving a sub-page to the top: %v", err)
	}
	if moved, _ := s.Model().Table("DOCUMENT").Get(second); moved["parent"] != "" || moved["order"] == "" {
		t.Fatalf("the moved page reads %v", moved)
	}
	for _, gone := range []string{first, id} {
		if err := written(parent, Edit{Delete: gone}); err != nil {
			t.Fatalf("the author's delete of %s: %v", gone, err)
		}
	}
}

func TestWikiPagesKeepTheirVersions(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ctx := context.Background()
	save := func(viewer string, page wikiPage) string {
		t.Helper()
		id, _, err := saveWiki(ctx, s, pics, access.Actor{Email: "test"}, Env{Viewer: viewer, Now: testNow}, page)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	written := func(viewer string, edits ...Edit) error {
		_, err := Write(ctx, s, access.Actor{Email: "test"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: edits})
		return err
	}
	type kept struct {
		name, author string
		sides        []string
	}
	versions := func(id string) []kept {
		t.Helper()
		m := s.Model()
		out := []kept{}
		for _, row := range m.wikiVersions(id) {
			k := kept{name: row["name"], author: row["author"], sides: []string{}}
			for _, side := range m.wikiSides(row["id"]) {
				k.sides = append(k.sides, side["name"])
			}
			if row["parent"] != "" || row["url"] == "" || (row["author"] != "" && row["published"] == "") || !strings.Contains(row["href"], "/p/") || !strings.Contains(row["href"], wikiHistory+row["id"]) {
				t.Fatalf("a kept version reads %v", row)
			}
			out = append(out, k)
		}
		return out
	}
	id := save(parent, wikiPage{Name: "Pickup", Body: "At the gate.", Sides: []wikiSide{{Name: "Times", Body: "3:15"}}})
	if got := versions(id); len(got) != 1 || got[0].name != "Pickup" || got[0].author != parent || !slices.Equal(got[0].sides, []string{"Times"}) {
		t.Fatalf("a new page's versions read %+v", got)
	}
	save(staff, wikiPage{Document: id, Name: "Pickup", Body: "At the gate."})
	if got := versions(id); len(got) != 1 {
		t.Fatalf("a save that changed nothing kept %+v", got)
	}
	cards := s.Model().wikiSides(id)
	save(staff, wikiPage{Document: id, Name: "Pickup", Body: "At the gate.", Sides: []wikiSide{{ID: cards[0]["id"], Name: "Times", Body: "3:30"}, {Name: "Contacts", Body: "The office."}}})
	if err := written(student, Edit{Set: id, Cells: map[string]any{"name": "Pickup and drop-off"}}); err != nil {
		t.Fatal(err)
	}
	got := versions(id)
	want := []kept{{"Pickup", parent, []string{"Times"}}, {"Pickup", staff, []string{"Times", "Contacts"}}, {"Pickup and drop-off", student, []string{"Times", "Contacts"}}}
	if len(got) != len(want) {
		t.Fatalf("the versions read %+v", got)
	}
	for i := range want {
		if got[i].name != want[i].name || got[i].author != want[i].author || !slices.Equal(got[i].sides, want[i].sides) {
			t.Fatalf("version %d reads %+v, want %+v", i, got[i], want[i])
		}
	}
	if pages := s.Model().wikiChildren(""); slices.ContainsFunc(pages, func(row store.Row) bool { return row["superseded_by"] != "" }) {
		t.Fatal("a kept version was listed as a page")
	}
	if s.Model().markdownDocument(s.Model().wikiVersions(id)[0]) {
		t.Fatal("a kept version is searched")
	}
	first := s.Model().wikiVersions(id)[0]
	for _, e := range []Edit{
		{Set: first["id"], Cells: map[string]any{"name": "Rewritten"}},
		{Delete: first["id"]},
		{Delete: s.Model().wikiSides(first["id"])[0]["id"]},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "wiki", "name": "Forged", "author": parent, "content": first["content"], "superseded_by": id}},
	} {
		if err := written(parent, e); err == nil {
			t.Fatalf("a person wrote a kept version: %+v", e)
		}
	}

	old := apply(t, s, []Edit{{Insert: "DOCUMENT", Row: map[string]any{"kind": "wiki", "name": "Before history", "content": first["content"]}}})[0]
	for _, row := range s.Model().wikiVersions(old) {
		apply(t, s, []Edit{{Delete: row["id"]}})
	}
	apply(t, s, []Edit{{Set: old, Cells: map[string]any{"hidden": true}}})
	if got := versions(old); len(got) != 1 || got[0].name != "Before history" || got[0].author != "" {
		t.Fatalf("hiding a page from before history keeps %+v", got)
	}
	if err := written(staff, Edit{Set: old, Cells: map[string]any{"name": "With history"}}); err != nil {
		t.Fatal(err)
	}
	if got := versions(old); len(got) != 2 || got[0].name != "Before history" || got[0].author != "" || got[1].name != "With history" || got[1].author != staff {
		t.Fatalf("a page from before history keeps %+v", got)
	}

	sub := save(staff, wikiPage{Parent: id, Name: "Gate codes", Body: "Ask the office."})
	if err := written(parent, Edit{Set: id, Cells: map[string]any{"name": "Arrivals"}}); err != nil {
		t.Fatal(err)
	}
	subVersions := s.Model().wikiVersions(sub)
	live, _ := s.Model().Table("DOCUMENT").Get(sub)
	if len(subVersions) != 2 || subVersions[1]["url"] != live["href"] || subVersions[1]["author"] != parent || !strings.Contains(live["href"], "/Arrivals/") {
		t.Fatalf("after its parent was renamed, a sub-page at %s keeps %v", live["href"], subVersions)
	}
	if err := written(parent, Edit{Delete: sub}, Edit{Delete: id}); err != nil {
		t.Fatalf("deleting the page: %v", err)
	}
	if n := len(s.Model().Table("DOCUMENT").Referencing("superseded_by", id)); n != 0 {
		t.Fatalf("%d versions outlived their page", n)
	}
}
