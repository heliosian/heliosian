package db

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/mail"
)

type ticketSetup struct {
	adult, childcare, staffKid, pwyw, cover, donation string
}

func (h *inviteHarness) ticketTypes() ticketSetup {
	h.t.Helper()
	ids := h.setup([]Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Adult", "status": "open", "order": "a", "price": "75", "ages": "adults"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Childcare", "status": "open", "order": "b", "price": "20", "ages": "kids", "capacity": "1"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Staff Kid", "status": "open", "order": "c", "ages": "kids"}},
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

func (h *inviteHarness) pay(group string) {
	h.t.Helper()
	for _, p := range h.s.Model().Table("PAYMENT").Referencing("group", group) {
		h.setup([]Edit{{Set: p["id"], Cells: map[string]any{"status": "paid"}}})
	}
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
			if strings.HasPrefix(msg.Subject, "Pay for your tickets to ") && strings.Contains(msg.Text, "Pay $1345") {
				return true
			}
		}
		return false
	})
}

func TestANewOrderPaysWhatIsAlreadyOwedToo(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.buy(rowan, order(ts.adult, parent))
	earlier := h.s.Model().Table("PAYMENT").Referencing("group", ts.adult)[0]["id"]
	got := map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "person": student}}, "owed": []string{earlier}}
	rec, bought := h.buy(rowan, got)
	if rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	now := h.s.Model().Table("PAYMENT").Referencing("group", ts.childcare)[0]["id"]
	ids, ok := payToken(h.checkout.config.Key, strings.TrimPrefix(bought.Pay, "/open/pay/"))
	if !ok || !slices.Equal(ids, []string{now, earlier}) {
		t.Errorf("the pay link covers %v, not %v", ids, []string{now, earlier})
	}
}

func TestTicketsRefuseTheIneligibleTheTakenAndTheFull(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	for name, order := range map[string]map[string]any{
		"a student on an adults' ticket":     {"tickets": []map[string]any{{"type": ts.adult, "person": student}}},
		"a parent on a kids' ticket":         {"tickets": []map[string]any{{"type": ts.staffKid, "person": parent}}},
		"a child guest on an adults' ticket": {"tickets": []map[string]any{{"type": ts.adult, "name": "Kit Rivera", "child": true}}},
		"someone outside the household":      {"tickets": []map[string]any{{"type": ts.pwyw, "person": staff}}},
		"one person twice":                   {"tickets": []map[string]any{{"type": ts.adult, "person": parent}, {"type": ts.pwyw, "person": parent}}},
		"less than Stripe takes":             {"tickets": []map[string]any{{"type": ts.pwyw, "person": parent, "amount": "0.25"}}},
		"nothing":                            {"tickets": []map[string]any{}},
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
	h.pay(ts.childcare)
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

func TestATicketTakenOffSaleStillCountsAsHeld(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.adult, "person": parent}}}); rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	h.setup([]Edit{{Set: ts.adult, Cells: map[string]any{"status": "closed"}}})
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.pwyw, "person": parent}}}); rec.Code == http.StatusOK {
		t.Error("a person who holds a ticket taken off sale bought another")
	}
}

func TestGuestsPickTheirTicketUnlessTheyAreChildren(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	rec, bought := h.buy(rowan, map[string]any{"tickets": []map[string]any{
		{"type": ts.adult, "name": "Alex Rivera"},
		{"type": ts.staffKid, "name": "Sam Rivera"},
		{"type": ts.childcare, "name": "Max Rivera", "child": true},
	}})
	if rec.Code != http.StatusOK || bought.Tickets != 3 {
		t.Fatalf("guests of their own choosing answered %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	for _, member := range m.Table("MEMBER").Referencing("group", ts.childcare) {
		if p, _ := m.Table("PERSON").Get(member["person"]); p["child"] != "Yes" {
			t.Errorf("the guest marked a child is kept as %v", p)
		}
	}
	event, _ := m.Table("GROUP").Get(h.event)
	for _, ticket := range []string{ts.adult, ts.staffKid, ts.childcare} {
		for _, member := range m.Table("MEMBER").Referencing("group", ticket) {
			if row, ok := m.Table("MEMBER").Find(h.event, member["person"]); !ok || row["member"] != "yes" || row["guest_of"] != parent {
				t.Errorf("a ticket guest is on the guest list as %v, %v; want Rowan's guest", row, ok)
			}
			if row, ok := m.Table("MEMBER").Find(event["rsvp_yes"], member["person"]); !ok || row["member"] != "yes" {
				t.Errorf("a ticket guest hasn't said yes: %v, %v", row, ok)
			}
		}
	}
}

func TestGuestsAnswerTheQuestionsForTheirAge(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	qs := h.setup([]Edit{
		{Insert: "QUESTION", Row: map[string]any{"group": h.event, "order": "i", "text": "Any dietary needs?", "kind": "text", "asked": "adults"}},
		{Insert: "QUESTION", Row: map[string]any{"group": h.event, "order": "j", "text": "Joining the kids' room?", "kind": "yes_no", "asked": "kids"}},
		{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "k", "text": "Another event's question", "kind": "text", "asked": "everyone"}},
	})
	for name, pick := range map[string]map[string]any{
		"a child answering an adults' question": {"type": ts.childcare, "name": "Max", "child": true, "answers": []map[string]any{{"question": qs[0], "value": "None"}}},
		"another event's question":              {"type": ts.adult, "name": "Alex", "answers": []map[string]any{{"question": qs[2], "value": "Hi"}}},
	} {
		if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{pick}}); rec.Code == http.StatusOK {
			t.Errorf("%s went through", name)
		}
	}
	rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{
		{"type": ts.adult, "name": "Alex", "answers": []map[string]any{{"question": qs[0], "value": " Vegetarian "}}},
		{"type": ts.childcare, "name": "Max", "child": true, "answers": []map[string]any{{"question": qs[1], "value": "yes"}}},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("guests answering answered %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	got := map[string]string{}
	for _, q := range qs[:2] {
		for _, a := range m.Table("ANSWER").Referencing("question", q) {
			p, _ := m.Table("PERSON").Get(a["person"])
			got[p["name_long"]+"|"+q] = a["value"]
		}
	}
	if got["Alex|"+qs[0]] != "Vegetarian" || got["Max|"+qs[1]] != "yes" || len(got) != 2 {
		t.Errorf("guests' answers %v", got)
	}
}

func itemOrder(item string, quantity int) map[string]any {
	return map[string]any{"items": []map[string]any{{"item": item, "quantity": quantity}}}
}

func TestAnAddOnIsHeldToItsMostPerPerson(t *testing.T) {
	h := newInviteHarness(t)
	ids := h.setup([]Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": h.event, "name": "Sponsor", "status": "open", "order": "a", "price": "250", "per_person": "1", "description": "Art supplies for a classroom"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": h.event, "name": "Raffle", "status": "open", "order": "b", "price": "10", "per_person": "2"}},
	})
	if rec, _ := h.buy(rowan, itemOrder(ids[0], 2)); rec.Code == http.StatusOK {
		t.Error("two of an add-on with a most of one went through")
	}
	if rec, _ := h.buy(rowan, itemOrder(ids[0], 1)); rec.Code != http.StatusOK {
		t.Fatalf("one of an add-on with a most of one answered %d %s", rec.Code, rec.Body)
	}
	if rec, _ := h.buy(rowan, itemOrder(ids[0], 1)); rec.Code == http.StatusOK {
		t.Error("a second order went past an add-on's most of one")
	}
	if rec, _ := h.buy(rowan, itemOrder(ids[1], 2)); rec.Code != http.StatusOK {
		t.Fatalf("two of an add-on with a most of two answered %d %s", rec.Code, rec.Body)
	}
	if rec, _ := h.buy(rowan, itemOrder(ids[1], 1)); rec.Code == http.StatusOK {
		t.Error("a third went past an add-on's most of two")
	}
	if got := h.owed(ids[0]); len(got) != 1 || got[0] != "250" {
		t.Errorf("the Sponsor add-on is %v", got)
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

func TestVisitorsTakeTicketsAsTheyAnswer(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.config.PayKey = testPayKey
	ids := apply(t, h.s, []Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Audience", "status": "open", "price": "20", "pricing": "suggested", "ages": "adults"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Kids", "status": "open", "ages": "kids"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": gala, "name": "Friend", "status": "open", "price": "50"}},
	})
	audience, kids, friend := ids[0], ids[1], ids[2]
	send := func(name, email, answer string, guests, tickets, items []map[string]any) (*httptest.ResponseRecorder, ticketsBought) {
		h.iv.limits = newVisitorLimits(visitorPerAddress)
		rec := h.post(map[string]any{"name": name, "email": email, "answer": answer, "guests": guests, "tickets": tickets, "items": items})
		var bought ticketsBought
		json.Unmarshal(rec.Body.Bytes(), &bought)
		return rec, bought
	}
	sam := func() string {
		email, ok := h.s.Model().Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
		if !ok {
			return ""
		}
		return email["person"]
	}
	alex := []map[string]any{{"name": "Alex Rivera"}}
	for what, got := range map[string]*httptest.ResponseRecorder{
		"a ticket while saying no":    first(send("Sam Rivera", "sam@example.com", "no", nil, []map[string]any{{"type": audience, "person": ""}}, nil)),
		"two tickets for one person":  first(send("Sam Rivera", "sam@example.com", "yes", nil, []map[string]any{{"type": audience, "person": ""}, {"type": kids, "person": ""}}, nil)),
		"a ticket for a directory ID": first(send("Sam Rivera", "sam@example.com", "yes", nil, []map[string]any{{"type": audience, "person": parent}}, nil)),
	} {
		if got.Code == http.StatusOK {
			t.Errorf("%s went through", what)
		}
	}
	if sam() != "" {
		t.Error("a refused order saved the RSVP anyway")
	}
	for what, ask := range map[string]struct {
		name, email string
		guests      []map[string]any
		pick        map[string]any
	}{
		"a child on an adults' ticket": {"Lee Park", "lee@example.com", []map[string]any{{"name": "Jo", "child": true}}, map[string]any{"type": audience, "person": "guest0"}},
		"an adult on a kids' ticket":   {"Maya Lindqvist", "maya.lindqvist@example.org", nil, map[string]any{"type": kids, "person": ""}},
	} {
		rec, got := send(ask.name, ask.email, "yes", ask.guests, []map[string]any{ask.pick}, nil)
		if rec.Code != http.StatusOK || got.Tickets != 0 || got.Pay != "" || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "can’t hold") {
			t.Errorf("%s answered %d %s", what, rec.Code, rec.Body)
		}
	}
	rec, bought := send("Sam Rivera", "sam@example.com", "yes", alex,
		[]map[string]any{{"type": audience, "person": "", "amount": "30"}, {"type": audience, "person": "guest0", "amount": "25"}},
		[]map[string]any{{"item": friend, "quantity": 1}})
	if rec.Code != http.StatusOK || bought.Tickets != 2 || bought.Pay == "" {
		t.Fatalf("answering with tickets: %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	buyer := sam()
	g, _ := m.Table("GROUP").Get(gala)
	guests := m.broughtGuests(g, buyer)
	if m.answerOf(g, buyer) != "yes" || len(guests) != 1 {
		t.Fatalf("the buyer answers %q with guests %v", m.answerOf(g, buyer), guests)
	}
	for _, who := range []string{buyer, guests[0]} {
		if row, ok := m.Table("MEMBER").Find(audience, who); !ok || row["member"] != "yes" {
			t.Errorf("%s holds no ticket", m.nameOf(who))
		}
	}
	owed := 0
	for _, p := range m.Table("PAYMENT").All() {
		if p["person"] == buyer && p["status"] == "" {
			owed += centsOf(p["amount"])
		}
	}
	if owed != 10500 {
		t.Errorf("the buyer owes %d cents, not 10500", owed)
	}

	if rec, again := send("Sam Rivera", "sam@example.com", "yes", alex, []map[string]any{{"type": kids, "person": "guest0"}}, nil); rec.Code != http.StatusOK || again.Tickets != 0 || again.Pay != "" || len(again.Notes) != 1 || !strings.HasPrefix(again.Notes[0], "Alex Rivera already has a ticket") {
		t.Errorf("another ticket for the same guest answered %d %s", rec.Code, rec.Body)
	}
	if rec, again := send("Sam Rivera", "sam@example.com", "yes", alex, []map[string]any{{"type": audience, "person": "guest0", "amount": "50"}}, nil); rec.Code != http.StatusOK || again.Tickets != 0 || again.Pay != "" || len(again.Notes) != 1 || !strings.Contains(again.Notes[0], "at $25") {
		t.Errorf("sending an unpaid ticket again at another amount answered %d %s", rec.Code, rec.Body)
	}
	if rec, again := send("Sam Rivera", "sam@example.com", "yes", alex, []map[string]any{{"type": audience, "person": "guest0", "amount": "25"}}, nil); rec.Code != http.StatusOK || again.Tickets != 0 || again.Pay == "" || len(again.Notes) != 0 {
		t.Errorf("sending the same unpaid ticket again answered %d %s", rec.Code, rec.Body)
	}
	if rec, _ := send("Sam Rivera", "sam@example.com", "yes", alex, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("answering again: %d %s", rec.Code, rec.Body)
	}
	if again := h.s.Model().broughtGuests(g, buyer); !slices.Equal(again, guests) {
		t.Errorf("the same guest named again became %v, was %v", again, guests)
	}
	if rec, _ := send("Sam Rivera", "sam@example.com", "yes", []map[string]any{{"name": "Pat"}}, []map[string]any{{"type": kids, "person": "guest0"}}, nil); rec.Code != http.StatusOK {
		t.Fatalf("a guest not said to be a child on the kids' ticket: %d %s", rec.Code, rec.Body)
	}
	if now := h.s.Model().broughtGuests(g, buyer); len(now) != 2 || !slices.Contains(now, guests[0]) {
		t.Errorf("a guest holding a ticket was taken off the list: %v", now)
	}
}

func TestASoldOutTicketStillSavesTheVisitorsAnswer(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.config.PayKey = testPayKey
	ids := apply(t, h.s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Last", "status": "open", "capacity": "1"}}})
	if rec := h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes", "tickets": []map[string]any{{"type": ids[0], "person": ""}}}); rec.Code != http.StatusOK {
		t.Fatalf("taking the last place: %d %s", rec.Code, rec.Body)
	}
	if sold := h.s.Model().soldToVisitors(gala); !slices.ContainsFunc(sold, func(s extSold) bool { return s.ID == ids[0] && s.SoldOut }) {
		t.Errorf("visitors aren't told it's sold out: %v", sold)
	}
	rec := h.post(map[string]any{"name": "Pat Chen", "email": "pat@example.com", "answer": "yes", "tickets": []map[string]any{{"type": ids[0], "person": ""}}})
	var bought ticketsBought
	json.Unmarshal(rec.Body.Bytes(), &bought)
	if rec.Code != http.StatusOK || bought.Tickets != 0 || len(bought.Notes) != 1 || !strings.Contains(bought.Notes[0], "sold out") {
		t.Fatalf("asking for a sold-out ticket: %d %s", rec.Code, rec.Body)
	}
	email, ok := h.s.Model().Table("PERSON_EMAIL").Find("pat@example.com", "Yes")
	g, _ := h.s.Model().Table("GROUP").Get(gala)
	if !ok || h.s.Model().answerOf(g, email["person"]) != "yes" {
		t.Error("the answer was lost with the sold-out ticket")
	}
}

func first(rec *httptest.ResponseRecorder, _ ticketsBought) *httptest.ResponseRecorder {
	return rec
}

func TestAnEventsHostsKeepItsTicketsAndAddOns(t *testing.T) {
	h := newInviteHarness(t)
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
	if _, err := write(staff, Edit{Set: ids[0], Cells: map[string]any{"price": "20", "pricing": "suggested", "capacity": "100", "ages": "adults"}}); err != nil {
		t.Fatalf("the host can't price the ticket and say who holds it: %v", err)
	}
	if _, err := write(parent, Edit{Set: ids[0], Cells: map[string]any{"price": "1"}}); err == nil {
		t.Error("someone who doesn't host the event repriced its ticket")
	}
	if _, err := write(staff, Edit{Delete: ids[0]}); err != nil {
		t.Errorf("the host can't take away a ticket nobody holds: %v", err)
	}
}

func TestAnAddOnBoughtIsClosedNotDeleted(t *testing.T) {
	h := newInviteHarness(t)
	ids := h.setup([]Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": h.event, "name": "Sponsor", "status": "open", "order": "a", "price": "250"}},
	})
	if rec, _ := h.buy(rowan, itemOrder(ids[0], 1)); rec.Code != http.StatusOK {
		t.Fatalf("buying an add-on answered %d %s", rec.Code, rec.Body)
	}
	event, _ := h.s.Model().Table("GROUP").Get(h.event)
	apply(t, h.s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": event["managed_by"], "person": parent, "member": "yes"}}})
	write := func(edit Edit) error {
		_, err := Write(t.Context(), h.s, access.Actor{Email: "x@example.org"}, Env{Viewer: parent, Now: testNow}, Batch{Batch: []Edit{edit}})
		return err
	}
	if err := write(Edit{Delete: ids[0]}); err == nil || !strings.Contains(err.Error(), "may not remove") {
		t.Errorf("deleting an add-on someone bought answered %v", err)
	}
	if err := write(Edit{Set: ids[0], Cells: map[string]any{"status": "closed"}}); err != nil {
		t.Fatalf("the host can't take an add-on someone bought off sale: %v", err)
	}
	if got := h.owed(ids[0]); len(got) != 1 || got[0] != "250" {
		t.Errorf("what was bought of a closed add-on is %v", got)
	}
	if rec, _ := h.buy(rowan, itemOrder(ids[0], 1)); rec.Code == http.StatusOK {
		t.Error("a closed add-on sold again")
	}
}

func TestAnEventsHostsTakeItsTicketsOffSale(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	write := func(viewer string, cells map[string]any) error {
		_, err := Write(t.Context(), h.s, access.Actor{Email: "x@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: []Edit{{Set: h.event, Cells: cells}}})
		return err
	}
	if err := write(parent, map[string]any{"sales_closed": true}); err == nil {
		t.Error("someone who doesn't host the event took its tickets off sale")
	}
	if err := write(staff, map[string]any{"sales_closed": true}); err != nil {
		t.Fatalf("the host can't take the tickets off sale: %v", err)
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "name": "Kit Rivera", "child": true}}}); rec.Code != http.StatusOK {
		t.Errorf("a ticket on sale, not offered with the RSVP, answered %d %s", rec.Code, rec.Body)
	}
	if sold := h.s.Model().soldToVisitors(h.event); len(sold) != 0 {
		t.Errorf("visitors are offered %v with the RSVP while it offers no payment", sold)
	}
	if err := write(staff, map[string]any{"sales_closed": false}); err != nil {
		t.Fatalf("the host can't put the tickets back on sale: %v", err)
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.adult, "person": parent}}}); rec.Code != http.StatusOK {
		t.Errorf("a ticket back on sale answered %d %s", rec.Code, rec.Body)
	}
}

func TestATicketOrAddOnOffSaleIsntSold(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	write := func(viewer, id string, cells map[string]any) error {
		_, err := Write(t.Context(), h.s, access.Actor{Email: "x@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: []Edit{{Set: id, Cells: cells}}})
		return err
	}
	reads := func(viewer, id string) bool {
		return len(as(t, h.s, viewer, `(from GROUP (where (= id "`+id+`")) (columns name))`)) == 1
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.adult, "person": parent}}}); rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	for _, id := range []string{ts.adult, ts.pwyw} {
		if err := write(parent, id, map[string]any{"sales_closed": true}); err == nil {
			t.Error("someone who doesn't host the event took a ticket off sale")
		}
		if err := write(staff, id, map[string]any{"sales_closed": true}); err != nil {
			t.Fatalf("the host can't take a ticket off sale: %v", err)
		}
	}
	if !reads(parent, ts.adult) {
		t.Error("a holder can't read their ticket that is off sale")
	}
	if reads(parent, ts.pwyw) {
		t.Error("someone holding none reads a ticket off sale")
	}
	if !reads(staff, ts.pwyw) {
		t.Error("the host can't read a ticket off sale")
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.pwyw, "person": avery}}}); rec.Code == http.StatusOK {
		t.Error("a ticket off sale sold")
	}

	if err := write(parent, ts.cover, map[string]any{"sales_closed": true}); err == nil {
		t.Error("someone who doesn't host the event took an add-on off sale")
	}
	if err := write(staff, ts.cover, map[string]any{"sales_closed": true}); err != nil {
		t.Fatalf("the host can't take an add-on off sale: %v", err)
	}
	if rec, _ := h.buy(rowan, itemOrder(ts.cover, 1)); rec.Code == http.StatusOK {
		t.Error("an add-on off sale sold")
	}
	donation := map[string]any{"items": []map[string]any{{"item": ts.donation, "quantity": 1, "amount": "10"}}}
	if rec, _ := h.buy(rowan, donation); rec.Code != http.StatusOK {
		t.Errorf("another add-on answered %d %s", rec.Code, rec.Body)
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "name": "Kit Rivera", "child": true}}}); rec.Code != http.StatusOK {
		t.Errorf("a ticket still on sale answered %d %s", rec.Code, rec.Body)
	}
	for _, s := range h.s.Model().soldToVisitors(h.event) {
		if s.ID == ts.cover || s.ID == ts.adult || s.ID == ts.pwyw {
			t.Errorf("visitors are offered %s", s.Name)
		}
	}
}

func TestHostsHearOfAPaidAddOn(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	if rec, _ := h.buy(rowan, map[string]any{"items": []map[string]any{{"item": ts.cover, "quantity": 1}, {"item": ts.donation, "quantity": 1, "amount": "10"}}}); rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	heard := func() []string {
		out := []string{}
		for _, msg := range h.sender.Messages() {
			if strings.Contains(msg.Subject, "gave $") {
				out = append(out, msg.Subject)
			}
		}
		return out
	}
	if got := heard(); len(got) != 0 {
		t.Fatalf("hosts heard before the money: %v", got)
	}
	paid := []Edit{}
	for _, group := range []string{ts.cover, ts.donation} {
		for _, p := range h.s.Model().Table("PAYMENT").Referencing("group", group) {
			paid = append(paid, Edit{Set: p["id"], Cells: map[string]any{"status": "paid", "stripe_checkout": "cs_paid"}})
		}
	}
	if _, err := Write(t.Context(), h.s, access.System(stripeSystem), Env{System: stripeSystem, Now: testNow}, Batch{Batch: paid}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(heard()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no host heard: %d mails", len(h.sender.Messages()))
		}
	}
	if got := heard(); !strings.Contains(got[0], "gave $85: Cover a staff ticket, Donation") {
		t.Errorf("the hosts' mail reads %v", got)
	}
}

func TestHostsHearOfTicketSales(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	heard := func(want int) []mail.Message {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			out := []mail.Message{}
			for _, msg := range h.sender.Messages() {
				if strings.HasPrefix(msg.Subject, "[Fondue Night]") {
					out = append(out, msg)
				}
			}
			if len(out) >= want {
				return out
			}
			if time.Now().After(deadline) {
				t.Fatalf("the hosts heard %d times, not %d", len(out), want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if rec, _ := h.buy(rowan, map[string]any{
		"tickets": []map[string]any{{"type": ts.adult, "person": parent}, {"type": ts.childcare, "person": student}},
		"items":   []map[string]any{{"item": ts.donation, "amount": "12.50"}},
	}); rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	paid := []Edit{}
	for _, group := range []string{ts.adult, ts.childcare, ts.donation} {
		for _, p := range h.s.Model().Table("PAYMENT").Referencing("group", group) {
			paid = append(paid, Edit{Set: p["id"], Cells: map[string]any{"status": "paid", "stripe_checkout": "cs_paid"}})
		}
	}
	if _, err := Write(t.Context(), h.s, access.System(stripeSystem), Env{System: stripeSystem, Now: testNow}, Batch{Batch: paid}); err != nil {
		t.Fatal(err)
	}
	sold := heard(1)[0]
	if !strings.HasSuffix(sold.Subject, "bought 2 tickets: $107.50") {
		t.Errorf("the sale's subject is %q", sold.Subject)
	}
	for _, want := range []string{"Adult · $75", "Childcare · $20", "Donation · $12.50"} {
		if !strings.Contains(sold.Text, want) {
			t.Errorf("the sale's mail lacks %q: %s", want, sold.Text)
		}
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.staffKid, "name": "Kit Rivera", "child": true}}}); rec.Code != http.StatusOK {
		t.Fatalf("taking a free ticket answered %d %s", rec.Code, rec.Body)
	}
	free := heard(2)[1]
	if !strings.HasSuffix(free.Subject, "took a ticket") || !strings.Contains(free.Text, "Kit Rivera · Staff Kid · Free") {
		t.Errorf("the free ticket's mail reads %q: %s", free.Subject, free.Text)
	}
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.pwyw, "person": avery, "amount": "20"}}}); rec.Code != http.StatusOK {
		t.Fatalf("picking a ticket answered %d %s", rec.Code, rec.Body)
	}
	if rec := h.do(rowan, http.MethodPost, "/api/do/change-ticket", map[string]any{"event": h.event, "person": avery, "type": ts.pwyw, "amount": "0"}); rec.Code != http.StatusOK {
		t.Fatalf("paying nothing answered %d %s", rec.Code, rec.Body)
	}
	all := heard(3)
	if len(all) != 3 || !strings.Contains(all[2].Text, "Audience · Free") {
		t.Errorf("after a pick paid nothing the hosts heard %d times: %s", len(all), all[len(all)-1].Text)
	}
}

func TestOnlyThoseWhoRunAnEventReadItsMoney(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	if rec, _ := h.buy(rowan, itemOrder(ts.cover, 1)); rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	read := `(from PAYMENT (where (= group "` + ts.cover + `")) (columns amount))`
	if got := as(t, h.s, staff, read); len(got) != 1 {
		t.Errorf("the host reads %v", got)
	}
	if got := as(t, h.s, "per00000020001", read); len(got) != 0 {
		t.Errorf("someone else reads %v", got)
	}
}

func TestNobodyPaysForAPickOfWhatIsOffSale(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.adult, "person": parent}}, "items": []map[string]any{{"item": ts.cover, "quantity": 1}}}); rec.Code != http.StatusOK {
		t.Fatalf("buying answered %d %s", rec.Code, rec.Body)
	}
	owed := append(h.s.Model().Table("PAYMENT").Referencing("group", ts.adult), h.s.Model().Table("PAYMENT").Referencing("group", ts.cover)...)
	if len(owed) != 2 {
		t.Fatalf("owed %v", owed)
	}
	payable := func() int {
		hold := h.checkout.hold()
		defer hold.release()
		out, _, err := hold.payable(t.Context(), h.s.Model(), h.s.Model().owedRows([]string{owed[0]["id"], owed[1]["id"]}))
		if err != nil {
			t.Fatal(err)
		}
		return len(out)
	}
	if got := payable(); got != 2 {
		t.Fatalf("%d payable while on sale", got)
	}
	if _, err := h.checkout.open(t.Context(), []string{owed[0]["id"], owed[1]["id"]}, "https://gather.test/g/x", "/open/pay/x"); err != nil {
		t.Fatal(err)
	}
	h.setup([]Edit{{Set: ts.adult, Cells: map[string]any{"sales_closed": true}}, {Set: ts.cover, Cells: map[string]any{"sales_closed": true}}})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		a, _ := h.s.Model().Table("PAYMENT").Get(owed[0]["id"])
		b, _ := h.s.Model().Table("PAYMENT").Get(owed[1]["id"])
		if a["stripe_checkout"] == "" && b["stripe_checkout"] == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the open checkout stayed: %v %v", a, b)
		}
	}
	if got := payable(); got != 0 {
		t.Errorf("%d payable once off sale", got)
	}
	h.setup([]Edit{{Set: ts.adult, Cells: map[string]any{"sales_closed": false}}, {Set: ts.cover, Cells: map[string]any{"sales_closed": false}}, {Set: h.event, Cells: map[string]any{"sales_closed": true}}})
	if got := payable(); got != 2 {
		t.Errorf("%d payable while the RSVP offers no payment, want both", got)
	}
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"sales_closed": false}}, {Set: ts.adult, Cells: map[string]any{"sales_closed": true}}})
	if rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.pwyw, "person": parent}}}); rec.Code != http.StatusOK {
		t.Fatalf("replacing a pick of a ticket off sale answered %d %s", rec.Code, rec.Body)
	}
	if row, ok := h.s.Model().Table("MEMBER").Find(ts.adult, parent); ok && row["member"] == "yes" {
		t.Error("the pick of the ticket off sale is still held")
	}
	if p, _ := h.s.Model().Table("PAYMENT").Get(owed[0]["id"]); p["status"] != "cancelled" {
		t.Errorf("the replaced pick's payment reads %v", p)
	}
}

func TestSomeoneSignedOutGivesAnAddOnWhileTicketsAreClosed(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.config.PayKey = testPayKey
	ids := apply(t, h.s, []Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": gala, "name": "Agent", "status": "open", "price": "510"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": gala, "name": "Off", "status": "open", "price": "5", "sales_closed": true}},
		{Set: gala, Cells: map[string]any{"sales_closed": true}},
	})
	give := func(name, email, item string) *httptest.ResponseRecorder {
		h.iv.limits = newVisitorLimits(visitorPerAddress)
		body, _ := json.Marshal(map[string]any{"name": name, "email": email, "items": []map[string]any{{"item": item, "quantity": 1}}})
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/open/invitation/"+gala+"/support", strings.NewReader(string(body))))
		return rec
	}
	if rec := give("Sam Rivera", "sam@example.com", ids[1]); rec.Code == http.StatusOK {
		t.Error("an add-on off sale was given")
	}
	for _, address := range []string{"sam@example.com", "maya.lindqvist@example.org"} {
		rec := give("Sam Rivera", address, ids[0])
		var bought ticketsBought
		json.Unmarshal(rec.Body.Bytes(), &bought)
		if rec.Code != http.StatusOK || bought.Pay == "" {
			t.Fatalf("giving as %s answered %d %s", address, rec.Code, rec.Body)
		}
	}
	m := h.s.Model()
	payments := m.Table("PAYMENT").Referencing("group", ids[0])
	if len(payments) != 2 {
		t.Fatalf("payments %v", payments)
	}
	for _, p := range payments {
		if person, _ := m.Table("PERSON").Get(p["person"]); person["source"] != "guest" {
			t.Errorf("a signed-out gift billed %v, who is in the directory", person)
		}
		if m.effectivelyIn(gala, p["person"]) {
			t.Error("giving put someone on the guest list")
		}
	}
}

func TestAVisitorsAnswerSavesWithoutWhatIsOffSale(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.config.PayKey = testPayKey
	ids := apply(t, h.s, []Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Early", "status": "open", "sales_closed": true}},
		{Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": gala, "name": "Friend", "status": "open", "price": "50", "sales_closed": true}},
	})
	rec := h.post(map[string]any{"name": "Pat Chen", "email": "pat@example.com", "answer": "yes",
		"tickets": []map[string]any{{"type": ids[0], "person": ""}}, "items": []map[string]any{{"item": ids[1], "quantity": 1}}})
	var bought ticketsBought
	json.Unmarshal(rec.Body.Bytes(), &bought)
	if rec.Code != http.StatusOK || bought.Tickets != 0 || bought.Pay != "" || len(bought.Notes) != 2 {
		t.Fatalf("asking for what is off sale: %d %s", rec.Code, rec.Body)
	}
	email, ok := h.s.Model().Table("PERSON_EMAIL").Find("pat@example.com", "Yes")
	g, _ := h.s.Model().Table("GROUP").Get(gala)
	if !ok || h.s.Model().answerOf(g, email["person"]) != "yes" {
		t.Error("the answer was lost")
	}
}

func TestAPassedEventsTicketsStayAsTheyWere(t *testing.T) {
	h := newInviteHarness(t)
	write := func(viewer string, edits ...Edit) ([]string, error) {
		return Write(t.Context(), h.s, access.Actor{Email: "x@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: edits})
	}
	ids, err := write(staff, Edit{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Adult", "status": "open", "order": "a", "added_by": staff}})
	if err != nil {
		t.Fatalf("the host can't add a ticket: %v", err)
	}
	apply(t, h.s, []Edit{{Set: h.event, Cells: map[string]any{"start": "2026-09-01 18:00", "end": "2026-09-01 21:00"}}})
	for name, edit := range map[string]Edit{
		"repriced a ticket":  {Set: ids[0], Cells: map[string]any{"price": "20"}},
		"took a ticket away": {Delete: ids[0]},
		"added an add-on":    {Insert: "GROUP", Row: map[string]any{"kind": "item", "parent": h.event, "name": "Friend", "status": "open", "order": "b", "added_by": staff}},
	} {
		if _, err := write(staff, edit); err == nil {
			t.Errorf("the host of a passed event %s", name)
		}
	}
}
