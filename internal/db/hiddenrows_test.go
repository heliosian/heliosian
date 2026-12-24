package db

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/store"
)

func TestAHiddenGuestsInvitationWaitsWhileOthersGoOut(t *testing.T) {
	for name, who := range map[string]struct{ hidden, other string }{"guest": {parent, staff}, "host": {staff, parent}} {
		t.Run(name, func(t *testing.T) {
			iv, _, recorder, group := queuedInvitations(t, parent, staff)
			apply(t, iv.s, []Edit{{Set: who.hidden, Cells: map[string]any{"hidden": true}}})
			iv.sendQueued(context.Background())
			iv.sendQueued(context.Background())
			if n := len(recorder.Raws()); n != 1 {
				t.Errorf("%d copies went out over two passes, want 1", n)
			}
			copies := iv.s.Model().copiesOf(group)
			if copies[who.other]["sent"] == "" || copies[who.hidden]["sent"] != "" {
				t.Errorf("the shown person's copy reads %v and the hidden one's %v", copies[who.other], copies[who.hidden])
			}
			apply(t, iv.s, []Edit{{Set: who.hidden, Cells: map[string]any{"hidden": false}}})
			iv.sendQueued(context.Background())
			iv.sendQueued(context.Background())
			if n := len(recorder.Raws()); n != 2 {
				t.Errorf("%d copies went out once they showed again, want 2", n)
			}
		})
	}
}

func TestAHiddenAssigneesBirthdayMailWaitsWhileOthersGoOut(t *testing.T) {
	s, bm, sender, _ := birthdayMailer(t)
	bm.queue(context.Background(), at(t, "2026-10-17 10:00"), "invite", (*Model).birthdayInviteDue)
	queued := slices.DeleteFunc(slices.Clone(s.Model().Table("RECIPIENT").All()), func(r store.Row) bool { return r["sent"] != "" })
	if len(queued) != 4 {
		t.Fatalf("%d invites queued, want 4", len(queued))
	}
	hidden := queued[0]["person"]
	want := len(slices.DeleteFunc(slices.Clone(queued), func(r store.Row) bool { return r["person"] == hidden }))
	apply(t, s, []Edit{{Set: hidden, Cells: map[string]any{"hidden": true}}})
	bm.sendQueued(context.Background())
	bm.sendQueued(context.Background())
	if n := len(sender.Raws()); n >= len(queued) || n > want {
		t.Errorf("%d invites went out while %s was hidden, want at most %d", n, hidden, want)
	}
	if r, _ := s.Model().Table("RECIPIENT").Get(queued[0]["id"]); r["sent"] != "" || r["failed"] != "" {
		t.Errorf("the hidden assignee's invite was settled: %v", r)
	}
	apply(t, s, []Edit{{Set: hidden, Cells: map[string]any{"hidden": false}}})
	bm.sendQueued(context.Background())
	bm.sendQueued(context.Background())
	if n := len(sender.Raws()); n != len(queued) {
		t.Errorf("%d invites went out once %s showed again, want %d", n, hidden, len(queued))
	}
}

func TestStripeMarksAHiddenPayersPaymentPaid(t *testing.T) {
	s := sample(t)
	payment := owedTicket(t, s)
	apply(t, s, []Edit{{Set: parent, Cells: map[string]any{"hidden": true}}})
	_, pages := checkoutMuxes(t, s)
	session := map[string]any{"id": "cs_test", "payment_status": "paid", "metadata": paymentMetadata([]string{payment})}
	if code := stripeEvent(t, pages, "checkout.session.completed", session, testHookSecret); code != http.StatusOK {
		t.Errorf("Stripe's event answered %d", code)
	}
	if row, _ := s.Model().Table("PAYMENT").Get(payment); row["status"] != "paid" {
		t.Errorf("the payment reads %q", row["status"])
	}
}

func TestAHiddenPersonSignsOut(t *testing.T) {
	s := sample(t)
	address := s.Model().addressOf(parent)
	apply(t, s, []Edit{{Set: parent, Cells: map[string]any{"hidden": true}}})
	sessions := NewSessions(s)
	if err := sessions.SignOut(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	if _, out := sessions.SignedOut(address); !out {
		t.Error("the sign-out was not recorded")
	}
}

func TestADeliveryToAHiddenPersonLosesNoOthers(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent, staff)
	copies := iv.s.Model().copiesOf(group)
	apply(t, iv.s, []Edit{{Set: parent, Cells: map[string]any{"hidden": true}}})
	mux := http.NewServeMux()
	d := NewDeliveries(iv.s, loopSigningKey)
	d.Register(mux)
	d.flushing = true
	for _, person := range []string{parent, staff} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/hooks/events", strings.NewReader(deliveryEvent("delivered", "", copies[person]["id"], "x@example.org", ""))))
		if rec.Code != http.StatusOK {
			t.Fatalf("the delivery event answered %d %s", rec.Code, rec.Body)
		}
	}
	d.flush()
	for _, person := range []string{parent, staff} {
		if row, _ := iv.s.Model().Table("RECIPIENT").Get(copies[person]["id"]); row["delivered"] == "" {
			t.Errorf("the delivery to %s was not recorded", person)
		}
	}
}
