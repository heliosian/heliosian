package db

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAThemeIsAnsweredOnceHoweverOftenItIsAsked(t *testing.T) {
	s := sample(t)
	first, second := s.Model().Table("THEME").All()[0]["id"], s.Model().Table("THEME").All()[1]["id"]
	open := http.NewServeMux()
	NewInvitationArt(newPictures(s)).RegisterThemes(open)
	rec := httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/open/themes?ids="+second+strings.Repeat(","+first+","+second, 100), nil))
	var out struct {
		Themes []shownTheme `json:"themes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("the themes answer %d: %v", rec.Code, err)
	}
	got := []any{}
	for _, theme := range out.Themes {
		got = append(got, theme.Design["id"])
	}
	if len(got) != 2 || got[0] != second || got[1] != first {
		t.Errorf("two themes asked for a hundred times answer %d designs: %v", len(got), got)
	}
}

func TestAnOutsideGuestsNotesToTheHostsAreLimited(t *testing.T) {
	h := newInviteHarness(t)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone from outside: %d %s", rec.Code, rec.Body)
	}
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"auto_invite": true}}})
	h.mailTo("coach@example.net", "You're invited")
	path := "/open/ext/" + h.copyOf(h.s.Model().personAt("coach@example.net"))["token"]
	note := func(text string) int {
		return h.do("", http.MethodPost, path+"/comment", map[string]string{"text": text}).Code
	}
	if got := note(""); got != http.StatusBadRequest {
		t.Errorf("a blank note answers %d", got)
	}
	for range visitorPerAddress {
		if got := note("Can I bring the banner?"); got != http.StatusNoContent {
			t.Fatalf("a note within the limit answers %d", got)
		}
	}
	if got := note("And again"); got != http.StatusTooManyRequests {
		t.Errorf("a note past the limit answers %d", got)
	}
	if got := len(h.s.Model().Table("COMMENT").Referencing("group", h.event)); got != visitorPerAddress {
		t.Errorf("the event holds %d notes, want %d", got, visitorPerAddress)
	}
	if rec := h.do("", http.MethodPost, path, map[string]string{"answer": "yes"}); rec.Code != http.StatusNoContent {
		t.Errorf("the guest's own answer after too many notes: %d %s", rec.Code, rec.Body)
	}
}

func TestAnOutsideGuestsLinkMakesOnlySoManyPeople(t *testing.T) {
	h := newInviteHarness(t)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone from outside: %d %s", rec.Code, rec.Body)
	}
	linkOf := func(address string) string {
		return "/open/ext/" + h.copyOf(h.s.Model().personAt(address))["token"] + "/guest"
	}
	coach := linkOf("coach@example.net")
	said := ""
	bring := func(link, name, email string) int {
		rec := h.do("", http.MethodPost, link, map[string]string{"name": name, "email": email})
		said = rec.Body.String()
		return rec.Code
	}
	people := h.s.Model().Table("PERSON").Len()
	if got := bring(coach, "Kim", "kim@example.net"); got != http.StatusNoContent {
		t.Fatalf("the first guest answers %d", got)
	}
	if got := bring(linkOf("kim@example.net"), "Lee", "lee@example.net"); got != http.StatusNoContent {
		t.Fatalf("a brought guest's own guest answers %d", got)
	}
	links := []string{coach, linkOf("kim@example.net"), linkOf("lee@example.net")}
	for i := 2; i < visitorPeople; i++ {
		if got := bring(links[i%2], fmt.Sprintf("Friend %d", i), ""); got != http.StatusNoContent {
			t.Fatalf("guest %d within the limit answers %d", i, got)
		}
	}
	for i, link := range links {
		if got := bring(link, "One more", ""); got != http.StatusForbidden || !strings.Contains(said, "you and the guests you came with have already added 20 people") {
			t.Errorf("a guest past the limit through link %d, the last of which brought nobody, answers %d %s", i, got, said)
		}
	}
	lee := h.s.Model().personAt("lee@example.net")
	if rec := h.do("", http.MethodDelete, links[1], map[string]string{"key": lee}); rec.Code != http.StatusNoContent {
		t.Fatalf("taking a guest back: %d %s", rec.Code, rec.Body)
	}
	if got := bring(links[1], "One more", ""); got != http.StatusForbidden {
		t.Errorf("a guest past the limit, after taking one back, answers %d", got)
	}
	if got := bring(links[1], "Lee", "lee@example.net"); got != http.StatusNoContent || !h.s.Model().onList(h.group(), lee) {
		t.Errorf("bringing back a guest already made answers %d", got)
	}
	if got := h.s.Model().Table("PERSON").Len() - people; got != visitorPeople {
		t.Errorf("the links made %d people, want %d", got, visitorPeople)
	}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Sam", "email": "sam@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone else: %d %s", rec.Code, rec.Body)
	}
	if got := bring(linkOf("sam@example.net"), "Sam's friend", ""); got != http.StatusNoContent {
		t.Errorf("another guest of the hosts' brings someone: %d", got)
	}
}
