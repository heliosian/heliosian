package db

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/intercept"
	"heliosian/internal/stripe"
)

const testHookSecret = "whsec_test"

var testPayKey = []byte("pay")

func checkoutMuxes(t *testing.T, s *Store) (api, pages *http.ServeMux) {
	t.Helper()
	intercept.Install(stripe.Host, intercept.Stripe("http://127.0.0.1:1"+StripeHookPath, testHookSecret))
	c := NewCheckout(s, CheckoutConfig{Stripe: &stripe.Client{Key: "test", WebhookSecret: testHookSecret}, Key: testPayKey, Origin: testOrigin})
	api, pages = http.NewServeMux(), http.NewServeMux()
	c.RegisterAPI(api, testTokens)
	c.RegisterPay(pages)
	c.RegisterHook(pages)
	return api, pages
}

func owedTicket(t *testing.T, s *Store) string {
	t.Helper()
	ids := apply(t, s, []Edit{
		{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": avery, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00"}},
		{Insert: "MEMBER", Row: map[string]any{"group": tacoNight, "person": avery, "member": "yes", "added_by": parent}},
	})
	return ids[0]
}

func openPay(t *testing.T, pages http.Handler, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	pages.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("opening %s answered %d %s", path, rec.Code, rec.Body)
	}
	return rec.Header().Get("Location")
}

func stripeEvent(t *testing.T, pages http.Handler, kind string, object any, secret string) int {
	t.Helper()
	body, err := json.Marshal(map[string]any{"id": "evt_test", "type": kind, "data": map[string]any{"object": object}})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, StripeHookPath, strings.NewReader(string(body)))
	r.Header.Set("Stripe-Signature", stripe.Header(secret, body, time.Now()))
	rec := httptest.NewRecorder()
	pages.ServeHTTP(rec, r)
	return rec.Code
}

func TestPayLinksCarryTheirPaymentsAndRefuseTampering(t *testing.T) {
	token := strings.TrimPrefix(PayPath(testPayKey, []string{"payA", "payB"}), "/open/pay/")
	if ids, ok := payToken(testPayKey, token); !ok || !slices.Equal(ids, []string{"payA", "payB"}) {
		t.Fatalf("a pay link reads back %v, %v", ids, ok)
	}
	if _, ok := payToken([]byte("other"), token); ok {
		t.Error("a pay link signed with another key was taken")
	}
	encoded, sig, _ := strings.Cut(token, ".")
	other := strings.TrimPrefix(PayPath(testPayKey, []string{"payC"}), "/open/pay/")
	otherEncoded, _, _ := strings.Cut(other, ".")
	if _, ok := payToken(testPayKey, otherEncoded+"."+sig); ok {
		t.Error("a pay link with another link's payments under this link's signature was taken")
	}
	if _, ok := payToken(testPayKey, encoded); ok {
		t.Error("an unsigned pay link was taken")
	}
}

func TestCheckoutPaysOwedTicketsAndStripeMarksThemPaid(t *testing.T) {
	s := sample(t)
	payment := owedTicket(t, s)
	api, pages := checkoutMuxes(t, s)

	rec := doCall(t, api, "rowan.ashdown@example.org", "/api/do/checkout", `{"payments": ["`+payment+`"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("the payer's checkout answered %d %s", rec.Code, rec.Body)
	}
	var answer struct {
		Pay string `json:"pay"`
	}
	json.Unmarshal(rec.Body.Bytes(), &answer)
	if !strings.HasPrefix(answer.Pay, "/open/pay/") {
		t.Fatalf("the checkout answered %q, not a pay link", answer.Pay)
	}
	url := openPay(t, pages, answer.Pay)
	if !strings.Contains(url, "/c/cs_sample_") {
		t.Fatalf("the pay link went to %q, not a checkout", url)
	}
	row, _ := s.Model().Table("PAYMENT").Get(payment)
	session := row["stripe_checkout"]
	if session == "" || row["status"] != "" {
		t.Fatalf("after opening the checkout the payment reads %v", row)
	}
	if again := openPay(t, pages, answer.Pay); again != url {
		t.Errorf("opening the pay link again went to %q, not the open checkout %q", again, url)
	}

	paid := map[string]any{"id": session, "payment_status": "paid", "status": "complete", "metadata": map[string]string{"payments0": payment}}
	if code := stripeEvent(t, pages, "checkout.session.completed", paid, "whsec_forged"); code != http.StatusBadRequest {
		t.Errorf("a forged event answered %d", code)
	}
	if row, _ := s.Model().Table("PAYMENT").Get(payment); row["status"] != "" {
		t.Fatalf("a forged event marked the payment %q", row["status"])
	}
	if code := stripeEvent(t, pages, "checkout.session.completed", paid, testHookSecret); code != http.StatusOK {
		t.Fatalf("Stripe's event answered %d", code)
	}
	row, _ = s.Model().Table("PAYMENT").Get(payment)
	if row["status"] != "paid" || row["stripe_checkout"] != session {
		t.Errorf("after Stripe's event the payment reads %v", row)
	}
	if back := openPay(t, pages, answer.Pay); !strings.HasSuffix(back, "/g/taco-night") {
		t.Errorf("a paid link went to %q, not back to the party", back)
	}
}

func TestOnlyThePayersHouseholdOpensTheirCheckout(t *testing.T) {
	s := sample(t)
	payment := owedTicket(t, s)
	api, _ := checkoutMuxes(t, s)
	if rec := doCall(t, api, "maya.lindqvist@example.org", "/api/do/checkout", `{"payments": ["`+payment+`"]}`); rec.Code == http.StatusOK {
		t.Errorf("the party's host opened a checkout for the parent's ticket: %s", rec.Body)
	}
	if rec := doCall(t, api, "avery.ashdown@example.org", "/api/do/checkout", `{"payments": ["`+payment+`"]}`); rec.Code != http.StatusOK {
		t.Errorf("an adult of the payer's household can't pay their ticket: %d %s", rec.Code, rec.Body)
	}
}

func TestStripeMarksHandInvoicedPaymentsPaid(t *testing.T) {
	s := sample(t)
	ids := apply(t, s, []Edit{
		{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": avery, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00", "stripe_invoice": "in_test", "status": "requested"}},
		{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": parent, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00", "stripe_invoice": "in_other", "status": "requested"}},
	})
	_, pages := checkoutMuxes(t, s)
	if code := stripeEvent(t, pages, "invoice.paid", map[string]any{"id": "in_test"}, testHookSecret); code != http.StatusOK {
		t.Fatalf("Stripe's invoice event answered %d", code)
	}
	m := s.Model()
	if row, _ := m.Table("PAYMENT").Get(ids[0]); row["status"] != "paid" {
		t.Errorf("the invoiced payment reads %q after its invoice was paid", row["status"])
	}
	if row, _ := m.Table("PAYMENT").Get(ids[1]); row["status"] != "requested" {
		t.Errorf("another invoice's payment reads %q", row["status"])
	}
}

func TestVisitorTicketsAnswerAPayLinkForThem(t *testing.T) {
	s := sample(t)
	order := `{"party": "` + tacoNight + `", "name": "Sam Rivera", "email": "sam@example.com", "people": ["Sam Rivera", "Alex Rivera"]}`
	rec := httptest.NewRecorder()
	visitorMux(t, s).ServeHTTP(rec, httptest.NewRequest("POST", "/open/celebrate/tickets", strings.NewReader(order)))
	var taken visitorTaken
	if err := json.Unmarshal(rec.Body.Bytes(), &taken); err != nil || taken.Pay == "" {
		t.Fatalf("taking tickets signed out answered %d %s", rec.Code, rec.Body)
	}
	ids, ok := payToken([]byte("pay"), strings.TrimPrefix(taken.Pay, "/open/pay/"))
	if !ok || len(ids) != 2 {
		t.Fatalf("the pay link covers %v", ids)
	}
	for _, id := range ids {
		if row, ok := s.Model().Table("PAYMENT").Get(id); !ok || row["group"] != tacoNight || row["status"] != "" {
			t.Errorf("the pay link names %s, which reads %v", id, row)
		}
	}
}

func TestNobodyWritesWhichStripeObjectPaysARow(t *testing.T) {
	s, write := celebrateSample(t)
	made := apply(t, s, []Edit{{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": avery, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00"}}})
	for _, viewer := range []string{parent, student} {
		for _, column := range []string{"stripe_invoice", "stripe_checkout"} {
			if _, err := write(viewer, Edit{Set: made[0], Cells: map[string]any{column: "x_test"}}); err == nil {
				t.Errorf("%s set %s", viewer, column)
			}
		}
	}
}

func TestACheckoutForRowsNoLongerOwedIsNotReused(t *testing.T) {
	s := sample(t)
	ids := apply(t, s, []Edit{
		{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": avery, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00"}},
		{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": parent, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00"}},
	})
	_, pages := checkoutMuxes(t, s)
	link := PayPath(testPayKey, ids)
	first := openPay(t, pages, link)
	row, _ := s.Model().Table("PAYMENT").Get(ids[0])
	session := row["stripe_checkout"]
	apply(t, s, []Edit{{Set: ids[1], Cells: map[string]any{"status": "cancelled"}}})
	if again := openPay(t, pages, link); again == first {
		t.Errorf("after one of its two rows was cancelled, the pay link reopened the $80 checkout %q", first)
	}
	both := map[string]any{"id": session, "payment_status": "paid", "status": "complete", "metadata": map[string]string{"payments0": ids[0] + "," + ids[1]}}
	if code := stripeEvent(t, pages, "checkout.session.completed", both, testHookSecret); code != http.StatusOK {
		t.Fatalf("Stripe's event answered %d", code)
	}
	if row, _ := s.Model().Table("PAYMENT").Get(ids[1]); row["status"] != "cancelled" {
		t.Errorf("a cancelled payment reads %q after a checkout naming it was paid", row["status"])
	}
	if row, _ := s.Model().Table("PAYMENT").Get(ids[0]); row["status"] != "paid" {
		t.Errorf("the owed payment reads %q after its checkout was paid", row["status"])
	}
}

func TestStripeIsAskedAgainForAPaymentNotYetHere(t *testing.T) {
	s := sample(t)
	_, pages := checkoutMuxes(t, s)
	paid := map[string]any{"id": "cs_test_unknown", "payment_status": "paid", "status": "complete", "metadata": map[string]string{"payments0": "payNotHereYet0"}}
	if code := stripeEvent(t, pages, "checkout.session.completed", paid, testHookSecret); code == http.StatusOK {
		t.Error("an event naming a payment the server doesn't hold was acknowledged")
	}
}

func TestAFailedDelayedPaymentLeavesTheTicketsPayableAgain(t *testing.T) {
	s := sample(t)
	payment := owedTicket(t, s)
	_, pages := checkoutMuxes(t, s)
	link := PayPath(testPayKey, []string{payment})
	first := openPay(t, pages, link)
	row, _ := s.Model().Table("PAYMENT").Get(payment)
	failed := map[string]any{"id": row["stripe_checkout"], "payment_status": "unpaid", "status": "complete", "metadata": map[string]string{"payments0": payment}}
	if code := stripeEvent(t, pages, "checkout.session.async_payment_failed", failed, testHookSecret); code != http.StatusOK {
		t.Fatalf("Stripe's failure event answered %d", code)
	}
	if row, _ := s.Model().Table("PAYMENT").Get(payment); row["status"] != "" || row["stripe_checkout"] != "" {
		t.Errorf("after a failed payment the row reads %v", row)
	}
	if again := openPay(t, pages, link); again == first || !strings.Contains(again, "/c/cs_sample_") {
		t.Errorf("after a failed payment the pay link went to %q, not a new checkout", again)
	}
}
