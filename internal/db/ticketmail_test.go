package db

import (
	"html"
	"net/http"
	"strings"
	"testing"
)

func TestTicketedRSVPCalendarMail(t *testing.T) {
	for _, tc := range []struct {
		name, price, status, subject, intro, button, recipient string
		held, closed, full, otherPaid, removed, free           bool
	}{
		{name: "no tickets configured", subject: "Calendar invite"},
		{name: "free event", price: "0", subject: "Calendar invite"},
		{name: "paid ticket type removed", price: "75", removed: true, subject: "Calendar invite"},
		{name: "paid type replaced with free", price: "75", removed: true, free: true, subject: "Calendar invite"},
		{name: "payment needed", price: "75", subject: "You don't have a ticket yet", intro: "You need to buy and pay for a ticket to attend.", button: "Buy tickets"},
		{name: "student needs a ticket", price: "75", recipient: student, subject: "You don't have a ticket yet", intro: "Ask a parent to buy your ticket."},
		{name: "student can use a free ticket", price: "75", recipient: student, free: true, subject: "You don't have a ticket yet", intro: "Ask a parent to get your ticket and pay if it has a price."},
		{name: "another household member has paid", price: "75", otherPaid: true, subject: "You don't have a ticket yet", intro: "You need to buy and pay for a ticket to attend.", button: "Buy tickets"},
		{name: "payment pending", price: "75", held: true, subject: "Your ticket still needs payment", intro: "Your ticket isn't held for you until it's paid for.", button: "Pay for your ticket"},
		{name: "payment pending for a removed type", price: "75", held: true, removed: true, subject: "Your ticket still needs payment", intro: "Your ticket isn't held for you until it's paid for.", button: "Pay for your ticket"},
		{name: "paid", price: "75", held: true, status: "paid", subject: "Calendar invite"},
		{name: "sales closed", price: "75", closed: true, subject: "You don't have a ticket yet", intro: "Contact the hosts for tickets."},
		{name: "sold out", price: "75", full: true, subject: "You don't have a ticket yet", intro: "Tickets are currently sold out."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recipient := tc.recipient
			if recipient == "" {
				recipient = parent
			}
			iv, _, recorder, event := queuedInvitations(t, recipient)
			iv.config.PayKey = testPayKey
			if recipient == student {
				apply(t, iv.s, []Edit{{Insert: "PERSON_EMAIL", Row: map[string]any{"person": student, "address": "student@example.org", "primary": true, "source": "veracross"}}})
			}
			apply(t, iv.s, []Edit{{Set: event, Cells: map[string]any{"theme": larpTheme, "sales_closed": tc.closed}}})
			if tc.free {
				apply(t, iv.s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "name": "Free admission", "parent": event, "status": "open"}}})
			}
			payLink := ""
			if tc.price != "" {
				ticket := apply(t, iv.s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "name": "Admission", "parent": event, "status": "open", "price": tc.price, "capacity": "1"}}})[0]
				if tc.full || tc.held || tc.otherPaid {
					holder, status := parent, tc.status
					if tc.full || tc.otherPaid {
						holder, status = avery, "paid"
					}
					edits := []Edit{
						{Insert: "PAYMENT", Row: map[string]any{"group": ticket, "for": holder, "person": parent, "amount": "75", "added": stamp(testNow), "status": status}},
						{Insert: "MEMBER", Row: map[string]any{"group": ticket, "person": holder, "member": "yes"}},
					}
					if tc.otherPaid {
						edits = append(edits, Edit{Set: ticket, Cells: map[string]any{"capacity": "2"}})
					}
					id := apply(t, iv.s, edits)[0]
					payLink = "https://celebrate.test" + PayPath(testPayKey, []string{id})
				}
				if tc.removed {
					apply(t, iv.s, []Edit{{Set: ticket, Cells: map[string]any{"status": "closed"}}})
				}
			}
			m := iv.s.Model()
			g, _ := m.Table("GROUP").Get(event)
			iv.calendarInvite(t.Context(), m, g, recipient)
			msg := recorder.Wait(t, 1)[0]
			if msg.Subject != tc.subject+": Movie Night" || len(msg.Attachments) != 1 {
				t.Fatalf("got %q with %d attachments", msg.Subject, len(msg.Attachments))
			}
			if tc.intro == "" {
				if !strings.HasPrefix(msg.Text, "It's on your calendar\n") {
					t.Errorf("calendar wording changed: %s", msg.Text)
				}
				return
			}
			if !strings.HasPrefix(msg.Text, tc.subject+"\n") || !strings.Contains(msg.Text, tc.intro) || !strings.Contains(html.UnescapeString(msg.HTML), tc.intro) {
				t.Errorf("missing ticket status in email: %s", msg.Text)
			}
			ics := strings.ReplaceAll(string(msg.Attachments[0].Content), "\r\n ", "")
			if !strings.Contains(ics, tc.intro) {
				t.Errorf("missing ticket status in calendar invite: %s", ics)
			}
			for _, button := range []string{"Buy tickets", "Get tickets", "Pay for your ticket"} {
				if got := strings.Contains(msg.HTML, ">"+button+"</a>"); got != (tc.button == button) {
					t.Errorf("unexpected %q button visibility: %t", button, got)
				}
			}
			if tc.button == "Buy tickets" && !strings.Contains(msg.Text, "https://gather.test"+g["path"]) {
				t.Errorf("missing invitation purchase link: %s", msg.Text)
			}
			if tc.button == "Pay for your ticket" && !strings.Contains(msg.Text, payLink) {
				t.Errorf("missing checkout link: %s", msg.Text)
			}
		})
	}
}

func TestTicketedVisitorRSVPLinksToPublicPurchase(t *testing.T) {
	h := newVisitorHarness(t)
	apply(t, h.s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "name": "Adult", "parent": gala, "status": "open", "price": "75"}}})
	rec := h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"})
	if rec.Code != http.StatusOK {
		t.Fatalf("RSVP answered %d: %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	email, _ := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
	h.iv.visitorConfirmation(t.Context(), m, g, email["person"], "yes")
	msg := h.gather.Wait(t, 1)[0]
	if msg.Subject != "You don't have a ticket yet: Greetings, Earthlings" ||
		!strings.Contains(msg.Text, "https://gather.test/g/spring-gala") ||
		!strings.Contains(msg.HTML, ">Buy tickets</a>") || len(msg.Attachments) != 1 {
		t.Errorf("visitor confirmation: %q, %d attachments\n%s", msg.Subject, len(msg.Attachments), msg.Text)
	}
}

func TestTicketOrderMailDistinguishesUnpaidAndPaidTickets(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.config.PayKey = testPayKey
	ids := apply(t, h.s, []Edit{
		{Insert: "GROUP", As: "admission", Row: map[string]any{"kind": "ticket", "name": "Adult", "parent": gala, "status": "open", "price": "75"}},
		{Insert: "PAYMENT", Row: map[string]any{"group": "@admission", "for": parent, "person": parent, "amount": "75", "added": stamp(testNow)}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@admission", "person": parent, "member": "yes", "added_by": parent}},
	})
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	h.iv.ticketsLetter(t.Context(), m, g, parent, ids[1:2], testNow)
	msg := h.gather.Wait(t, 1)[0]
	if msg.Subject != "Pay for your tickets to Greetings, Earthlings" ||
		!strings.HasPrefix(msg.Text, "Pay for your tickets\n") ||
		!strings.Contains(msg.HTML, ">Pay for your tickets</h1>") ||
		!strings.Contains(msg.Text, "https://celebrate.test"+PayPath(testPayKey, ids[1:2])) {
		t.Errorf("unpaid order: %q\n%s", msg.Subject, msg.Text)
	}
	apply(t, h.s, []Edit{{Set: ids[1], Cells: map[string]any{"status": "paid"}}})
	h.iv.ticketsLetter(t.Context(), h.s.Model(), g, parent, ids[1:2], testNow)
	msg = h.gather.Wait(t, 2)[1]
	if msg.Subject != "Your tickets: Greetings, Earthlings" || !strings.HasPrefix(msg.Text, "Your tickets\n") {
		t.Errorf("paid order: %q\n%s", msg.Subject, msg.Text)
	}
}
