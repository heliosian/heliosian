package db

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/blob"
)

func visitorMux(t *testing.T, s *Store) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	partyPagesOf(s, blob.NewMemoryBucket()).Register(mux)
	return mux
}

func TestVisitorsSeePartiesButNoPeople(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{{Set: gala, Cells: map[string]any{"visible_to": "grp00000000004"}}})
	rec := httptest.NewRecorder()
	visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("GET", "/open/celebrate/model", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("visitor model: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, name := range []string{"Rowan", "Ashdown", "Maya", "Lindqvist", "per0000"} {
		if strings.Contains(body, name) {
			t.Errorf("the visitor model names %s: %s", name, body)
		}
	}
	var a visitorAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(a.Results["parties"], tacoNight) || !slices.Contains(a.Results["linked"], gala) {
		t.Errorf("the visitor model lacks Taco Night or the gala: %v", a.Results)
	}
	if a.Counts[tacoNight]["tickets"] != 1 {
		t.Errorf("Taco Night's one ticket counts as %v", a.Counts[tacoNight])
	}
	if _, ok := a.Resources["GROUP"][tacoNight]["address"]; ok {
		t.Error("the visitor model carries a party's street address")
	}
	if a.Counts[gala]["guests"] == 0 {
		t.Errorf("the gala's guests count as %v", a.Counts[gala])
	}
	apply(t, s, []Edit{{Set: tacoNight, Cells: map[string]any{"visible_to": ""}}, {Set: gala, Cells: map[string]any{"visible_to": gala}}})
	a = s.Model().visitorAnswer()
	if slices.Contains(a.Results["parties"], tacoNight) || slices.Contains(a.Results["linked"], gala) {
		t.Errorf("a hidden party or an invite-only invitation shows to visitors: %v", a.Results)
	}
}

func TestVisitorsSeeOnlyPublicPictures(t *testing.T) {
	s := sample(t)
	v := s.Model().visitorView()
	if !v.picture(tacoNight, "flyer") || v.picture(tacoNight, "share_picture_original") {
		t.Error("a public party's flyer is hidden, or its uploaded original shows")
	}
	if v.picture("per00000000002", "image") || v.picture(gala, "card_picture") {
		t.Error("a person's picture, or an invite-only invitation's, shows to visitors")
	}
	rec := httptest.NewRecorder()
	visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("GET", "/open/celebrate/picture/per00000000002/image", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a person's picture answers visitors with %d", rec.Code)
	}
}

func TestVisitorsTakeTicketsAndAreBilled(t *testing.T) {
	s := sample(t)
	order := `{"party": "` + tacoNight + `", "name": "Sam Rivera", "email": "Sam@Example.com", "people": ["Sam Rivera", "Alex Rivera"], "note": "vegetarian"}`
	rec := httptest.NewRecorder()
	visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(order)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tickets":2`) {
		t.Fatalf("taking tickets signed out: %d %s", rec.Code, rec.Body)
	}
	m := s.Model()
	email, ok := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
	if !ok {
		t.Fatal("the buyer has no address on file")
	}
	buyer := email["person"]
	tickets := 0
	for _, mem := range m.Table("MEMBER").Referencing("group", tacoNight) {
		if mem["added_by"] == buyer {
			tickets++
			if mem["note"] != "vegetarian" || (mem["person"] != buyer && mem["guest_of"] != buyer) {
				t.Errorf("a ticket reads %v", mem)
			}
		}
	}
	paid := 0
	for _, pay := range m.Table("PAYMENT").Referencing("group", tacoNight) {
		if pay["person"] == buyer {
			paid++
		}
	}
	if tickets != 2 || paid != 2 {
		t.Errorf("the buyer has %d tickets and %d payments, not 2 and 2", tickets, paid)
	}
	rec = httptest.NewRecorder()
	visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(`{"party": "`+tacoNight+`", "name": "Sam", "email": "not an address", "people": ["Sam"]}`)))
	if rec.Code == http.StatusOK {
		t.Error("an order without an address went through")
	}
}

func TestVisitorTicketsAreLimitedPerAddress(t *testing.T) {
	mux := visitorMux(t, sample(t))
	order := `{"party": "` + tacoNight + `", "name": "Sam Rivera", "email": "sam@example.com", "people": ["Sam Rivera"]}`
	for range visitorPerAddress {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(order)))
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("an order within the limit was refused for the limit")
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(order)))
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("an order past the limit answers %d", rec.Code)
	}
}

func TestVisitorTypingADirectoryAddressBillsNoOneInTheDirectory(t *testing.T) {
	s := sample(t)
	for _, address := range []string{"maya@example.com", "Maya.Lindqvist@example.org"} {
		order := `{"party": "` + tacoNight + `", "name": "Sam Rivera", "email": "` + address + `", "people": ["Sam Rivera"]}`
		rec := httptest.NewRecorder()
		visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(order)))
		if rec.Code != http.StatusOK {
			t.Fatalf("taking tickets with %s: %d %s", address, rec.Code, rec.Body)
		}
	}
	m := s.Model()
	payments := m.Table("PAYMENT").Referencing("group", tacoNight)
	if len(payments) != 2 {
		t.Fatalf("two orders made %d payments", len(payments))
	}
	for _, pay := range payments {
		if person, _ := m.Table("PERSON").Get(pay["person"]); person["source"] != "guest" {
			t.Errorf("a payment is owed by %v, who is in the directory", person)
		}
	}
	for _, mem := range m.Table("MEMBER").Referencing("group", tacoNight) {
		if mem["added_by"] != "" {
			if person, _ := m.Table("PERSON").Get(mem["added_by"]); person["source"] != "guest" {
				t.Errorf("a ticket was added by %v, who is in the directory", person)
			}
		}
	}
}

func TestWhoeverRunsACelebrationReadsAnOutsideBuyerWhoHoldsNoPlace(t *testing.T) {
	s, _ := celebrateSample(t)
	order := `{"party": "` + tacoNight + `", "name": "Sam Rivera", "email": "sam@example.com", "people": ["Alex Rivera"]}`
	rec := httptest.NewRecorder()
	visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(order)))
	if rec.Code != http.StatusOK {
		t.Fatalf("buying for a child: %d %s", rec.Code, rec.Body)
	}
	payments := s.Model().Table("PAYMENT").Referencing("group", tacoNight)
	if len(payments) != 1 {
		t.Fatalf("payments %v", payments)
	}
	payer := payments[0]["person"]
	name := `(from PERSON (where (= id "` + payer + `")) (columns name_show))`
	email := `(from PERSON_EMAIL (where (= person "` + payer + `")) (columns address))`
	if got := as(t, s, student, name); len(got) != 1 || got[0]["name_show"] != "Sam Rivera" {
		t.Errorf("a Celebrate admin reads the buyer as %v", got)
	}
	if got := as(t, s, student, email); len(got) != 1 || got[0]["address"] != "sam@example.com" {
		t.Errorf("a Celebrate admin reads their address as %v", got)
	}
	if got := as(t, s, "per00000020001", email); len(got) != 0 {
		t.Errorf("someone who doesn't run it reads the address %v", got)
	}
}
