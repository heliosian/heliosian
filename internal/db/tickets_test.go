package db

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"heliosian/internal/access"
)

type ticketSetup struct {
	adult, childcare, staffOnly, pwyw, cover, donation string
}

func (h *inviteHarness) ticketTypes() ticketSetup {
	h.t.Helper()
	m := h.s.Model()
	ids := h.setup([]Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Adult", "status": "open", "order": "a", "price": "75", "eligible": m.slugGroup("adults")}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Childcare", "status": "open", "order": "b", "price": "20", "eligible": m.slugGroup("students"), "capacity": "1"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Staff", "status": "open", "order": "c", "eligible": m.slugGroup("staff")}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Audience", "status": "open", "order": "d", "price": "20", "pricing": "suggested"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": h.event, "name": "Cover a staff ticket", "status": "open", "order": "e", "price": "75"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": h.event, "name": "Donation", "status": "open", "order": "f", "pricing": "suggested"}},
	})
	return ticketSetup{ids[0], ids[1], ids[2], ids[3], ids[4], ids[5]}
}

func (h *inviteHarness) buy(as string, order map[string]any) (*httptest.ResponseRecorder, ticketsBought) {
	h.t.Helper()
	order["event"] = h.event
	rec := h.do(as, http.MethodPost, "/api/do/buy-tickets", order)
	var bought ticketsBought
	json.Unmarshal(rec.Body.Bytes(), &bought)
	return rec, bought
}

func (h *inviteHarness) owed(group string) []string {
	out := []string{}
	for _, p := range h.s.Model().Table("PAYMENT").Referencing("group", group) {
		out = append(out, p["amount"])
	}
	return out
}

func TestTicketsGoToEligibleNamedHoldersAndAreOwedByTheBuyer(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	rec, bought := h.buy(rowan, map[string]any{
		"tickets": []map[string]any{{"type": ts.adult, "person": parent}, {"type": ts.adult, "person": avery}, {"type": ts.childcare, "person": student}},
		"items":   []map[string]any{{"item": ts.cover, "quantity": 2}, {"item": ts.donation, "amount": "$1,025"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	if bought.Tickets != 3 || !strings.HasPrefix(bought.Pay, "/open/pay/") {
		t.Errorf("bought %+v", bought)
	}
	if got := runAs(t, h.s.Model(), avery, `(from GROUP (where (= parent "`+h.event+`") (in kind "ticket" "item")))`); len(got.IDs) != 6 {
		t.Errorf("a guest of the event sees %d of its 6 tickets and items", len(got.IDs))
	}
	m := h.s.Model()
	for _, who := range []string{parent, avery} {
		if row, ok := m.Table("MEMBER").Find(ts.adult, who); !ok || row["member"] != "yes" {
			t.Errorf("%s holds no Adult ticket", who)
		}
	}
	if got := h.owed(ts.adult); len(got) != 2 || got[0] != "75" {
		t.Errorf("Adult payments %v", got)
	}
	if got := h.owed(ts.cover); len(got) != 2 {
		t.Errorf("two staff tickets covered make %v", got)
	}
	if got := h.owed(ts.donation); len(got) != 1 || got[0] != "1025" {
		t.Errorf("the donation is %v", got)
	}
	for _, p := range m.Table("PAYMENT").Referencing("group", ts.adult) {
		if p["person"] != parent || p["status"] != "" {
			t.Errorf("a payment reads %v", p)
		}
	}
	h.waitFor("the tickets letter", func() bool {
		for _, msg := range h.sender.Messages() {
			if strings.Contains(msg.Subject, "Your tickets") && strings.Contains(msg.Text, "Pay $1345") {
				return true
			}
		}
		return false
	})
}

func TestTicketsRefuseTheIneligibleTheTakenAndTheFull(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	for name, order := range map[string]map[string]any{
		"a student on an adult ticket":        {"tickets": []map[string]any{{"type": ts.adult, "person": student}}},
		"a parent on a staff ticket":          {"tickets": []map[string]any{{"type": ts.staffOnly, "person": parent}}},
		"a named guest on an eligible ticket": {"tickets": []map[string]any{{"type": ts.childcare, "name": "Kit Rivera"}}},
		"someone outside the household":       {"tickets": []map[string]any{{"type": ts.pwyw, "person": staff}}},
		"one person twice":                    {"tickets": []map[string]any{{"type": ts.adult, "person": parent}, {"type": ts.pwyw, "person": parent}}},
		"less than Stripe takes":              {"tickets": []map[string]any{{"type": ts.pwyw, "person": parent, "amount": "0.25"}}},
		"nothing":                             {"tickets": []map[string]any{}},
	} {
		if rec, _ := h.buy(rowan, order); rec.Code == http.StatusOK {
			t.Errorf("%s went through", name)
		}
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "person": student}}}); rec.Code != http.StatusOK {
		t.Fatalf("the childcare ticket answered %d %s", rec.Code, rec.Body)
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.pwyw, "person": student}}}); rec.Code == http.StatusOK {
		t.Error("a student who holds a ticket took another")
	}
	if rec, _ := h.buy(maya, map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "name": "Kit"}}}); rec.Code == http.StatusOK {
		t.Error("a full ticket sold another")
	}
	if rec, _ := h.buy(rowan, map[string]any{"items": []map[string]any{{"item": ts.donation, "amount": "lots"}}}); rec.Code == http.StatusOK {
		t.Error("a donation of no amount went through")
	}
	if rec, _ := h.buy(rowan, map[string]any{"items": []map[string]any{{"item": ts.cover, "quantity": 20}, {"item": ts.cover, "quantity": 20}, {"item": ts.cover, "quantity": 20}, {"item": ts.cover, "quantity": 20}, {"item": ts.cover, "quantity": 20}, {"item": ts.donation, "amount": "5"}}}); rec.Code == http.StatusOK {
		t.Error("an order of more than Checkout's 100 lines went through")
	}
}

func TestSuggestedPricesTakeWhatTheBuyerChooses(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	rec, bought := h.buy(rowan, map[string]any{"tickets": []map[string]any{
		{"type": ts.pwyw, "person": parent, "amount": "35"},
		{"type": ts.pwyw, "person": avery, "amount": "0"},
		{"type": ts.pwyw, "name": "Kit Rivera"},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	got := h.owed(ts.pwyw)
	if len(got) != 2 || !(got[0] == "35" && got[1] == "20" || got[0] == "20" && got[1] == "35") {
		t.Errorf("suggested-price payments %v, want 35 and the suggested 20 (and none for the free one)", got)
	}
	if row, ok := h.s.Model().Table("MEMBER").Find(ts.pwyw, avery); !ok || row["member"] != "yes" {
		t.Error("a ticket paid nothing for isn't held")
	}
	if bought.Tickets != 3 {
		t.Errorf("bought %+v", bought)
	}
}

func TestVisitorsBuyTicketsOnAPublicInvitation(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.config.PayKey = testPayKey
	m := h.s.Model()
	ids := apply(t, h.s, []Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Audience", "status": "open", "price": "20", "pricing": "suggested"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Staff", "status": "open", "eligible": m.slugGroup("staff")}},
	})
	post := func(body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/open/invitation/spring-gala/tickets", strings.NewReader(string(raw))))
		return rec
	}
	rec := post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "tickets": []map[string]any{{"type": ids[0], "name": "Sam Rivera", "amount": "30"}, {"type": ids[0], "name": "Alex Rivera"}}})
	var bought ticketsBought
	json.Unmarshal(rec.Body.Bytes(), &bought)
	if rec.Code != http.StatusOK || bought.Tickets != 2 || bought.Pay == "" {
		t.Fatalf("a visitor buying answered %d %s", rec.Code, rec.Body)
	}
	m = h.s.Model()
	email, _ := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
	buyer := email["person"]
	if row, ok := m.Table("MEMBER").Find(ids[0], buyer); !ok || row["member"] != "yes" {
		t.Error("the buyer named themselves and holds no ticket")
	}
	if rec := post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "tickets": []map[string]any{{"type": ids[1], "name": "Pat"}}}); rec.Code == http.StatusOK {
		t.Error("a visitor took a staff-only ticket")
	}
	if rec := post(map[string]any{"name": "Maya Lindqvist", "email": "maya.lindqvist@example.org", "tickets": []map[string]any{{"type": ids[1], "name": "Maya Lindqvist"}}}); rec.Code == http.StatusOK {
		t.Error("a signed-out order took a staff-only ticket in a staff member's name")
	}
	if rec := post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "tickets": []map[string]any{{"type": ids[0], "person": parent}}}); rec.Code == http.StatusOK {
		t.Error("a visitor gave a ticket to someone in the directory by ID")
	}
}

func TestAnEventsHostsKeepItsTicketsAndAddOns(t *testing.T) {
	h := newInviteHarness(t)
	m := h.s.Model()
	write := func(viewer string, edits ...Edit) ([]string, error) {
		return Write(t.Context(), h.s, access.Actor{Email: "x@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: edits})
	}
	ticket := Edit{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Adult", "status": "open", "order": "a", "added_by": staff}}
	if _, err := write(parent, Edit{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Adult", "status": "open", "order": "a", "added_by": parent}}); err == nil {
		t.Error("someone who doesn't host the event added a ticket to it")
	}
	ids, err := write(staff, ticket)
	if err != nil {
		t.Fatalf("the host can't add a ticket: %v", err)
	}
	if _, err := write(staff, Edit{Set: ids[0], Cells: map[string]any{"price": "20", "pricing": "suggested", "capacity": "100", "eligible": m.slugGroup("adults")}}); err != nil {
		t.Fatalf("the host can't price the ticket and say who holds it: %v", err)
	}
	if _, err := write(parent, Edit{Set: ids[0], Cells: map[string]any{"price": "1"}}); err == nil {
		t.Error("someone who doesn't host the event repriced its ticket")
	}
	if _, err := write(staff, Edit{Delete: ids[0]}); err != nil {
		t.Errorf("the host can't take away a ticket nobody holds: %v", err)
	}
}
