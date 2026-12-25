package db

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/blob"
	"heliosian/internal/store"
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
	for _, slug := range []string{"sponsors", "photos", "money", "admin", "optin", "signin", "host", "g", "celebrations", "open", "Parking", "two--dashes", "-x", "a/b", strings.Repeat("a", 41)} {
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
	if _, err := write(student, Edit{Set: made[0], Cells: map[string]any{"slug": "volunteer"}}); err == nil || !strings.Contains(err.Error(), "already has a page at /volunteer") {
		t.Errorf("a page given the address another page of its celebration has answered %v", err)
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

func TestWhoeverRunsACelebrationSetsItsMenuButtons(t *testing.T) {
	s, write := celebrateSample(t)
	button := func(slug, audience string) Edit {
		row := map[string]any{"group": celebration, "slug": slug, "title": "Pictures", "order": "z"}
		if audience != "" {
			row["audience"] = audience
		}
		return Edit{Insert: "CELEBRATION_PAGE", Row: row}
	}
	if _, err := write(parent, button("_photos", "")); err == nil {
		t.Error("someone who doesn't run the celebration set a menu button")
	}
	if _, err := write(student, button("_photos", "private")); err != nil {
		t.Fatalf("a Celebrate admin can't set a menu button: %v", err)
	}
	if got := as(t, s, parent, `(from CELEBRATION_PAGE (where (= slug "_photos")) (columns slug title))`); len(got) != 1 || got[0]["title"] != "" {
		t.Errorf("a parent reads a private button as %v", got)
	}
	for _, slug := range []string{"_other", "_photos"} {
		if _, err := write(student, button(slug, "")); err == nil {
			t.Errorf("a menu button took the slug %q", slug)
		}
	}
	if _, err := write(student, button("_invite-ipg00000000001", "")); err != nil {
		t.Errorf("a Celebrate admin can't set an invitation page's row: %v", err)
	}
	added := func(slug, link string) Edit {
		return Edit{Insert: "CELEBRATION_PAGE", Row: map[string]any{"group": celebration, "slug": slug, "title": "Get tickets", "body": link, "order": "z"}}
	}
	if _, err := write(student, added("_button-abc123", "https://example.com/tickets")); err != nil {
		t.Errorf("a Celebrate admin can't add a button: %v", err)
	}
	if _, err := write(student, added("_button-def456", "/host")); err != nil {
		t.Errorf("a button can't go to a path: %v", err)
	}
	for _, link := range []string{"", "javascript:alert(1)", "//example.com", "/\\example.com", "tickets"} {
		if _, err := write(student, added("_button-ghi789", link)); err == nil {
			t.Errorf("a button took the link %q", link)
		}
	}
	if s.Model().celebrationPageAt("_photos", func(store.Row) bool { return true }) {
		t.Error("a menu button's row serves a page")
	}
}

func TestMarkdownButtonsUseTheSitePath(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "public", "common", "markdown.js"))
	if err != nil {
		t.Fatal(err)
	}
	const marker = "const sitePath = /^"
	i := strings.Index(string(src), marker)
	if i < 0 || !strings.Contains(string(src), "if (siteButton(href))") {
		t.Fatal("markdown buttons no longer keep a path on this site")
	}
	rest := string(src)[i+len(marker):]
	end := strings.Index(rest, "$/;")
	if end < 0 {
		t.Fatal("site path pattern is not closed")
	}
	re, err := regexp.Compile("^" + rest[:end] + "$")
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"", "javascript:alert(1)", "//example.com", `/\\example.com`, `/\\/example.com`, `/\.evil.com`, "tickets", "https://example.com/tickets"} {
		if re.MatchString(link) {
			t.Errorf("a markdown button path took %q", link)
		}
	}
	for _, link := range []string{"/", "/host", "/celebrations/spring/faq"} {
		if !re.MatchString(link) {
			t.Errorf("a markdown button path refused %q", link)
		}
	}
}

func TestACelebrationPageLeavesTheSidebarKeepingItsPlace(t *testing.T) {
	_, write := celebrateSample(t)
	made, err := write(student, Edit{Insert: "CELEBRATION_PAGE", Row: map[string]any{"group": celebration, "slug": "parking", "title": "Parking", "order": "r"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write(student, Edit{Set: made[0], Cells: map[string]any{"order": "-r"}}); err != nil {
		t.Errorf("a page can't leave the sidebar: %v", err)
	}
	for _, order := range []string{"-", "--r", "r-", "-1.5", "-r0", "R"} {
		if _, err := write(student, Edit{Set: made[0], Cells: map[string]any{"order": order}}); err == nil {
			t.Errorf("a page took the order %q", order)
		}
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
	apply(t, s, []Edit{{Set: "cpg00000000002", Cells: map[string]any{"audience": "helios"}}})
	if got := get(pages.VisitorPages(), "/volunteer"); got != http.StatusOK {
		t.Errorf("a visitor's link to a Helios Only page answers %d, not the page that asks them to sign in", got)
	}
	if slices.Contains(s.Model().visitorAnswer().Results["celebrationPages"], "cpg00000000002") {
		t.Error("the visitor model carries a Helios Only page")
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

func TestAPagesAudienceSaysWhoReadsIt(t *testing.T) {
	s, write := celebrateSample(t)
	const sponsors = "cpg00000000001"
	reads := func(viewer string) bool {
		got := as(t, s, viewer, `(from CELEBRATION_PAGE (where (= id "cpg00000000001")) (columns slug title body))`)
		if len(got) != 1 || got[0]["slug"] != "sponsors" {
			t.Fatalf("%s doesn't see where the page sits: %v", viewer, got)
		}
		return got[0]["title"] != ""
	}
	if _, err := write(parent, Edit{Set: sponsors, Cells: map[string]any{"audience": "private"}}); err == nil {
		t.Error("someone who doesn't run the celebration changed a page's audience")
	}
	if _, err := write(student, Edit{Set: sponsors, Cells: map[string]any{"audience": "everyone"}}); err == nil {
		t.Error("a page took an audience that isn't one")
	}
	for audience, want := range map[string]bool{"": true, "helios": true, "private": false} {
		if _, err := write(student, Edit{Set: sponsors, Cells: map[string]any{"audience": audience}}); err != nil {
			t.Fatalf("a Celebrate admin can't set the audience %q: %v", audience, err)
		}
		if got := reads(parent); got != want {
			t.Errorf("with audience %q a parent reads the page: %v, want %v", audience, got, want)
		}
		if !reads(student) {
			t.Errorf("with audience %q the admin can't read the page", audience)
		}
		a := s.Model().visitorAnswer()
		public := slices.Contains(a.Results["celebrationPages"], sponsors)
		if public != (audience == "") {
			t.Errorf("with audience %q visitors see the page: %v", audience, public)
		}
		if locked := slices.Contains(a.Results["lockedPages"], sponsors); locked == (audience == "") {
			t.Errorf("with audience %q visitors are told the address is held: %v", audience, locked)
		}
		if row := a.Resources["CELEBRATION_PAGE"][sponsors]; audience != "" && (row["title"] != "" || row["body"] != "") {
			t.Errorf("with audience %q the visitor model carries the page's words: %v", audience, row)
		}
	}
	if _, err := write(student, Edit{Set: sponsors, Cells: map[string]any{"audience": "invited"}}); err != nil {
		t.Fatal(err)
	}
	listed := as(t, s, student, `(from EFFECTIVE_MEMBER (where (= group "`+gala+`")) (columns person))`)
	if len(listed) == 0 {
		t.Fatal("the gala's guest list is empty")
	}
	guest := listed[0]["person"]
	if !reads(guest) {
		t.Errorf("%s, on the gala's guest list, can't read an invited-only page", guest)
	}
	const outsider = "per00000020050"
	if reads(outsider) {
		t.Errorf("%s, off the gala's guest list, reads an invited-only page", outsider)
	}
}
