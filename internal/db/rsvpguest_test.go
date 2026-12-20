package db

import (
	"net/http"
	"testing"
)

func (h *inviteHarness) addGuest(as, name string, child bool) int {
	h.t.Helper()
	return h.do(as, http.MethodPost, "/api/do/add-rsvp-guest", rsvpGuest{Event: h.event, Name: name, Child: child}).Code
}

func TestGuestsJoinAnRSVPWhileTicketSalesAreClosed(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.setup([]Edit{{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": "yes"}}})
	if code := h.addGuest(rowan, "Luna Rivera", true); code == http.StatusOK {
		t.Error("a guest came without a ticket while sales were open")
	}
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"sales_closed": true}}})
	sent := len(h.sender.Messages())
	if code := h.addGuest(rowan, "Luna Rivera", true); code != http.StatusOK {
		t.Fatalf("adding a guest answered %d", code)
	}
	if code := h.addGuest(rowan, "luna  rivera", true); code == http.StatusOK {
		t.Error("the same guest was added twice")
	}
	m := h.s.Model()
	guest := ""
	for _, row := range m.Table("MEMBER").Referencing("group", h.event) {
		if row["guest_of"] == parent {
			guest = row["person"]
		}
	}
	if p, _ := m.Table("PERSON").Get(guest); p["child"] != "Yes" {
		t.Fatalf("the guest reads %v", p)
	}
	if !m.effectivelyIn(h.group()["rsvp_yes"], guest) {
		t.Error("the guest isn't answered yes")
	}
	if m.ticketsHeld(h.event, guest) > 0 || len(h.owed(ts.childcare)) != 0 {
		t.Error("the guest got a ticket or a charge")
	}
	if len(h.sender.Messages()) != sent {
		t.Errorf("mail went out: %v", h.sender.Messages()[sent:])
	}
	if rec := h.do(rowan, http.MethodPost, "/api/do/remove-guest", removeGuestAsk{Group: h.event, Person: guest}); rec.Code != http.StatusOK {
		t.Errorf("taking the guest back answered %d %s", rec.Code, rec.Body)
	}
	if h.s.Model().effectivelyIn(h.event, guest) {
		t.Error("the guest taken back is still on the list")
	}
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"start": "2026-09-01 18:00"}}})
	if code := h.addGuest(rowan, "Nova Rivera", true); code == http.StatusOK {
		t.Error("a passed event took a guest")
	}
}

func TestOnlyTicketedInvitationsAndTheirGuestsTakeAFreeGuest(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"sales_closed": true, "join": ""}}, {Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": "yes"}}})
	if code := h.addGuest(rowan, "Luna Rivera", true); code == http.StatusOK {
		t.Error("an invitation selling no tickets and taking no guests took one")
	}
	h.ticketTypes()
	if code := h.addGuest(avery, "Luna Brook", true); code == http.StatusOK {
		t.Error("a family not on the list added a guest")
	}
}

func TestAFreeGuestIsTakenBackWhereTheEventTakesNoJoining(t *testing.T) {
	h := newInviteHarness(t)
	h.ticketTypes()
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"sales_closed": true, "join": ""}}, {Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": "yes"}}})
	if code := h.addGuest(rowan, "Luna Rivera", true); code != http.StatusOK {
		t.Fatalf("adding a guest answered %d", code)
	}
	for _, row := range h.s.Model().Table("MEMBER").Referencing("group", h.event) {
		if row["guest_of"] != parent {
			continue
		}
		if rec := h.do(rowan, http.MethodPost, "/api/do/remove-guest", removeGuestAsk{Group: h.event, Person: row["person"]}); rec.Code != http.StatusOK {
			t.Errorf("taking the guest back answered %d %s", rec.Code, rec.Body)
		}
	}
}

func TestGuestsJoinWhereNoTicketIsSoldAndPeopleInviteOthers(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"join": "others", "eligible": h.event}}, {Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": "yes"}}})
	if code := h.addGuest(rowan, "Luna Rivera", true); code != http.StatusOK {
		t.Fatalf("an invitation with no tickets answered %d", code)
	}
	h.ticketTypes()
	if code := h.addGuest(rowan, "Nova Rivera", false); code == http.StatusOK {
		t.Error("a guest came without a ticket while tickets were on sale")
	}
	for _, g := range h.s.Model().offered(h.event, "ticket") {
		h.setup([]Edit{{Set: g["id"], Cells: map[string]any{"sales_closed": true}}})
	}
	if code := h.addGuest(rowan, "Nova Rivera", false); code != http.StatusOK {
		t.Errorf("with every ticket off sale, adding a guest answered %d", code)
	}
}
