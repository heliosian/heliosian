package db

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/testkit/mailtest"
)

type visitorHarness struct {
	t      *testing.T
	s      *Store
	iv     *Invitations
	mux    *http.ServeMux
	gather *mailtest.Recorder
}

func newVisitorHarness(t *testing.T) *visitorHarness {
	t.Helper()
	s := sample(t)
	gather := mailtest.NewRecorder(gatherFrom)
	iv := &Invitations{s: s, pics: newPictures(s), limits: newVisitorLimits(), config: InvitationConfig{Sender: mailtest.NewRecorder(mailtest.From).Mailgun, GatherSender: gather.Mailgun, ReplyTo: whenReply, Origin: testOrigin}}
	mux := http.NewServeMux()
	iv.RegisterVisitorPages(mux)
	apply(t, s, []Edit{
		{Set: gala, Cells: map[string]any{"visible_to": "grp00000000004", "join": "others"}},
		{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "a", "text": "Any dietary needs?", "kind": "text", "asked": "everyone"}},
		{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "b", "text": "Can your family help set up?", "kind": "yes_no", "asked": "household"}},
	})
	return &visitorHarness{t: t, s: s, iv: iv, mux: mux, gather: gather}
}

func (h *visitorHarness) post(body any) *httptest.ResponseRecorder {
	h.t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/open/invitation/spring-gala/rsvp", strings.NewReader(string(raw))))
	return rec
}

func (h *visitorHarness) question(text string) string {
	for _, q := range h.s.Model().Table("QUESTION").Referencing("group", gala) {
		if q["text"] == text {
			return q["id"]
		}
	}
	h.t.Fatalf("no question %q", text)
	return ""
}

func TestVisitorsSeeAPublicInvitationWithoutPeople(t *testing.T) {
	h := newVisitorHarness(t)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/invitation/spring-gala", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("a public invitation answers a visitor with %d %s", rec.Code, rec.Body)
	}
	var view extView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Title == "" || !view.Guests || len(view.Questions) != 2 || view.Key != "" || len(view.Family) != 0 {
		t.Errorf("the visitor view reads %+v", view)
	}
	for _, name := range []string{"Rowan", "Ashdown", "per0000"} {
		if strings.Contains(rec.Body.String(), name) {
			t.Errorf("the visitor view names %s", name)
		}
	}
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"visible_to": gala}}})
	rec = httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/invitation/spring-gala", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("an invite-only invitation answers a visitor with %d", rec.Code)
	}
	if got := h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"}); got.Code != http.StatusForbidden {
		t.Errorf("an invite-only invitation takes a visitor's answer: %d", got.Code)
	}
}

func TestVisitorsAnswerWithGuestsAndQuestions(t *testing.T) {
	h := newVisitorHarness(t)
	diet, help := h.question("Any dietary needs?"), h.question("Can your family help set up?")
	rec := h.post(map[string]any{
		"name": "Sam Rivera", "email": "Sam@Example.com", "answer": "yes",
		"guests": []map[string]any{{"name": "Alex Rivera"}, {"name": "Kit Rivera", "child": true}},
		"replies": []map[string]any{
			{"question": diet, "person": "", "value": "vegetarian"},
			{"question": diet, "person": "guest1", "value": "no nuts"},
			{"question": help, "family": "family", "value": "yes"},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("answering signed out: %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	email, ok := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
	if !ok {
		t.Fatal("the visitor has no address on file")
	}
	sam := email["person"]
	if !m.effectivelyIn(gala, sam) || m.answerOf(g, sam) != "yes" {
		t.Errorf("the visitor is on the list %v answering %q", m.effectivelyIn(gala, sam), m.answerOf(g, sam))
	}
	guests := m.broughtGuests(g, sam)
	if len(guests) != 2 {
		t.Fatalf("the visitor brought %v", guests)
	}
	for _, p := range guests {
		if m.answerOf(g, p) != "yes" {
			t.Errorf("%s answers %q", m.nameOf(p), m.answerOf(g, p))
		}
	}
	values := map[string]bool{}
	for _, a := range m.Table("ANSWER").All() {
		if a["question"] == diet || a["question"] == help {
			values[a["value"]] = true
		}
	}
	if !values["vegetarian"] || !values["no nuts"] || !values["yes"] {
		t.Errorf("the replies saved are %v", values)
	}
	if _, ok := m.familyOf(sam); !ok {
		t.Error("the visitor's family answer made no family")
	}
	if got := invitationsTo(m, gala, sam); !slices.Equal(got, []string{"skip"}) {
		t.Errorf("the visitor's copy is %v, not one marked sent without mail", got)
	}

	rec = h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "no"})
	if rec.Code != http.StatusOK {
		t.Fatalf("answering again: %d %s", rec.Code, rec.Body)
	}
	m = h.s.Model()
	g, _ = m.Table("GROUP").Get(gala)
	if m.answerOf(g, sam) != "no" || len(m.broughtGuests(g, sam)) != 0 {
		t.Errorf("answering again left %q with guests %v", m.answerOf(g, sam), m.broughtGuests(g, sam))
	}
	if n := len(m.Table("PERSON_EMAIL").Referencing("person", sam)); n != 1 {
		t.Errorf("answering again left %d addresses on the visitor", n)
	}
	if got := invitationsTo(m, gala, sam); len(got) != 1 {
		t.Errorf("answering again made copies %v", got)
	}
}

func TestVisitorsAreRefusedBadAnswers(t *testing.T) {
	h := newVisitorHarness(t)
	for _, body := range []map[string]any{
		{"name": "Sam", "email": "sam@example.com", "answer": "maybe"},
		{"name": "Sam", "email": "sam@example.com", "answer": "perhaps"},
		{"name": "", "email": "sam@example.com", "answer": "yes"},
		{"name": "Sam", "email": "not an address", "answer": "yes"},
		{"name": "Sam", "email": "sam@example.com", "answer": "yes", "guests": []map[string]any{{"name": ""}}},
		{"name": "Sam", "email": "sam@example.com", "answer": "yes", "replies": []map[string]any{{"question": "qst00000009001", "value": "x"}}},
	} {
		if rec := h.post(body); rec.Code == http.StatusOK {
			t.Errorf("%v went through", body)
		}
	}
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"join": ""}}})
	if rec := h.post(map[string]any{"name": "Sam", "email": "sam2@example.com", "answer": "yes", "guests": []map[string]any{{"name": "Alex"}}}); rec.Code != http.StatusForbidden {
		t.Errorf("guests on an invitation that takes none answer %d", rec.Code)
	}
}

func TestVisitorsAreLimitedPerAddress(t *testing.T) {
	h := newVisitorHarness(t)
	body := map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"}
	for range visitorPerAddress {
		if rec := h.post(body); rec.Code != http.StatusOK {
			t.Fatalf("an answer within the limit: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := h.post(body); rec.Code != http.StatusTooManyRequests {
		t.Errorf("an answer past the limit answers %d", rec.Code)
	}
}

func TestAVisitorIsMailedTheirRSVPWithTheirOwnPage(t *testing.T) {
	h := newVisitorHarness(t)
	h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"})
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	email, _ := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
	h.iv.visitorConfirmation(context.Background(), m, g, email["person"], "yes")
	for _, msg := range h.gather.Messages() {
		if !slices.Contains(msg.To, "sam@example.com") {
			continue
		}
		if !strings.Contains(msg.Subject, "Your RSVP") || !strings.Contains(msg.HTML+msg.Text, "https://gather.test/ext/") || len(msg.Attachments) == 0 {
			t.Errorf("the confirmation reads %q with %d attachments: %s", msg.Subject, len(msg.Attachments), msg.Text)
		}
		return
	}
	t.Errorf("no confirmation went to the visitor among %d", len(h.gather.Messages()))
}

func invitationsTo(m *Model, group, person string) []string {
	kinds := []string{}
	for _, msg := range m.Table("MESSAGE").Referencing("group", group) {
		for _, r := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
			if r["person"] == person {
				kinds = append(kinds, msg["kind"])
			}
		}
	}
	slices.Sort(kinds)
	return kinds
}
