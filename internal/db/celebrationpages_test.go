package db

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/blob"
)

func TestWhoeverRunsACelebrationKeepsItsPages(t *testing.T) {
	s, write := celebrateSample(t)
	page := func(slug string) Edit {
		return Edit{Insert: "CELEBRATION_PAGE", Row: map[string]any{"group": celebration, "slug": slug, "title": "Parking", "body": "On **the street**.", "order": "z"}}
	}
	if _, err := write(parent, page("parking")); err == nil {
		t.Error("someone who doesn't run the celebration added a page to it")
	}
	made, err := write(student, page("parking"))
	if err != nil {
		t.Fatalf("a Celebrate admin can't add a page: %v", err)
	}
	if got := as(t, s, parent, `(from CELEBRATION_PAGE (where (= slug "parking")) (columns title body))`); len(got) != 1 || got[0]["body"] != "On **the street**." {
		t.Errorf("a parent who sees the celebration reads %v", got)
	}
	for _, slug := range []string{"sponsors", "photos", "admin", "optin", "signin", "g", "celebrations", "open", "Parking", "two--dashes", "-x", "a/b", strings.Repeat("a", 41)} {
		if _, err := write(student, page(slug)); err == nil {
			t.Errorf("a page took the address %q", slug)
		}
	}
	if _, err := write(parent, Edit{Set: made[0], Cells: map[string]any{"title": "Mine"}}); err == nil {
		t.Error("someone who doesn't run the celebration edited its page")
	}
	if _, err := write(student, Edit{Set: made[0], Cells: map[string]any{"slug": "getting-there", "title": "Getting there"}}); err != nil {
		t.Errorf("a Celebrate admin can't move and rename a page: %v", err)
	}
	if _, err := write(student, Edit{Set: made[0], Cells: map[string]any{"slug": "volunteer"}}); err == nil {
		t.Error("a page took the address another page of its celebration has")
	}
	if _, err := write(student, Edit{Insert: "CELEBRATION_PAGE", Row: map[string]any{"group": tacoNight, "slug": "menu", "title": "Menu", "order": "a"}}); err == nil {
		t.Error("a party took a celebration page")
	}
	if _, err := write(parent, Edit{Delete: made[0]}); err == nil {
		t.Error("someone who doesn't run the celebration deleted its page")
	}
	if _, err := write(student, Edit{Delete: made[0]}); err != nil {
		t.Errorf("a Celebrate admin can't delete a page: %v", err)
	}
}

func TestACelebrationPagesAddressServesCelebrate(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	s := sample(t)
	t.Chdir(root)
	pages := partyPagesOf(s, blob.NewMemoryBucket())
	signedIn := http.NewServeMux()
	pages.Register(signedIn)
	get := func(h http.Handler, path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code
	}
	for path, want := range map[string]int{"/sponsors": http.StatusOK, "/Volunteer": http.StatusOK, "/nothing-here": http.StatusNotFound, "/celebrations/sc-2025/anything": http.StatusOK} {
		if got := get(signedIn, path); got != want {
			t.Errorf("signed in, %s answers %d, want %d", path, got, want)
		}
	}
	if got := get(pages.VisitorPages(), "/sponsors"); got != http.StatusOK {
		t.Errorf("a visitor's /sponsors answers %d", got)
	}
	a := s.Model().visitorAnswer()
	if !slices.Contains(a.Results["celebrationPages"], "cpg00000000001") {
		t.Errorf("the visitor model lacks the public celebration's page: %v", a.Results["celebrationPages"])
	}
	apply(t, s, []Edit{{Set: celebration, Cells: map[string]any{"visible_to": ""}}})
	if got := get(pages.VisitorPages(), "/volunteer"); got != http.StatusNotFound {
		t.Errorf("a hidden celebration's page answers a visitor %d", got)
	}
	if slices.Contains(s.Model().visitorAnswer().Results["celebrationPages"], "cpg00000000002") {
		t.Error("the visitor model carries a hidden celebration's page")
	}
	if _, err := os.Stat(partiesShell); err != nil {
		t.Fatal(err)
	}
}
