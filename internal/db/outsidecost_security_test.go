package db

import (
	"encoding/json"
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
