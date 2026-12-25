package db

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/stripe"
)

func keepBusy(t *testing.T, s *Store) {
	t.Helper()
	busy, idle := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(idle) })
	go s.Work.Do(context.Background(), func() error {
		close(busy)
		<-idle
		return nil
	})
	<-busy
}

func TestPublicPagesDoNotWaitForBackgroundWork(t *testing.T) {
	h := newListMailHarness(t)
	payment := owedTicket(t, h.s)
	_, pages := checkoutMuxes(t, h.s)
	keepBusy(t, h.s)
	asked := func(r *http.Request) *http.Request {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		t.Cleanup(cancel)
		return r.WithContext(ctx)
	}

	rec := httptest.NewRecorder()
	pages.ServeHTTP(rec, asked(httptest.NewRequest(http.MethodGet, PayPath(testPayKey, []string{payment}), nil)))
	if rec.Code != http.StatusSeeOther {
		t.Errorf("a payment link answered %d %s", rec.Code, rec.Body)
	}

	body, err := json.Marshal(map[string]any{"id": "evt_test", "type": "checkout.session.completed", "data": map[string]any{"object": map[string]any{
		"id": "cs_paid", "payment_status": "paid", "metadata": map[string]string{"payments0": payment},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	paid := asked(httptest.NewRequest(http.MethodPost, StripeHookPath, strings.NewReader(string(body))))
	paid.Header.Set("Stripe-Signature", stripe.Header(testHookSecret, body, time.Now()))
	rec = httptest.NewRecorder()
	pages.ServeHTTP(rec, paid)
	if row, _ := h.s.Model().Table("PAYMENT").Get(payment); rec.Code != http.StatusOK || row["status"] != "paid" {
		t.Errorf("Stripe's word of a payment answered %d %s, and the payment reads %v", rec.Code, rec.Body, row)
	}

	link := "/open/unsubscribe/" + unsubscribeToken([]byte("key"), parentsList, "rowan.ashdown@example.org")
	rec = h.serve(asked(httptest.NewRequest(http.MethodPost, link, nil)))
	if list, _ := h.s.Model().Table("GROUP").Get(parentsList); rec.Code != http.StatusOK || !h.s.Model().unsubscribed(list, parent) {
		t.Errorf("an unsubscribe answered %d %s, and the list reads %v", rec.Code, rec.Body, list)
	}
}

func TestTicketCleanupHoldsTheCheckoutLockThroughNoBackgroundWork(t *testing.T) {
	for name, c := range map[string]struct {
		change func(h *inviteHarness, ticket string) []Edit
		column string
		want   string
	}{
		"taken off sale": {func(_ *inviteHarness, ticket string) []Edit {
			return []Edit{{Set: ticket, Cells: map[string]any{"sales_closed": true}}}
		}, "stripe_checkout", ""},
		"declined": {func(h *inviteHarness, _ string) []Edit {
			return h.s.Model().answerEdits(h.group(), parent, "no", parent, time.Now())
		}, "status", "cancelled"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newInviteHarness(t)
			ts := h.ticketTypes()
			h.setup(answerGroupEdits(h.group()))
			h.buy(rowan, order(ts.adult, parent))
			pick := h.picks(parent)[0]
			if _, err := h.checkout.open(t.Context(), []string{pick}, "https://gather.test/g/x", "/open/pay/x"); err != nil {
				t.Fatal(err)
			}
			keepBusy(t, h.s)
			if _, err := Write(t.Context(), h.s, access.Asked(setupEnv.System), setupEnv, Batch{Batch: c.change(h, ts.adult)}); err != nil {
				t.Fatal(err)
			}
			h.waitFor("the clean-up, during background work", func() bool {
				row, _ := h.s.Model().Table("PAYMENT").Get(pick)
				return row[c.column] == c.want
			})
		})
	}
}
