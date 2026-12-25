package db

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
)

func (h *inviteHarness) picks(person string) []string {
	out := []string{}
	for _, p := range h.s.Model().tentativePicks(h.event, person) {
		out = append(out, p["id"])
	}
	return out
}

func (h *inviteHarness) holds(ticket, person string) bool {
	row, ok := h.s.Model().Table("MEMBER").Find(ticket, person)
	return ok && row["member"] == "yes"
}

func (h *inviteHarness) change(as, person, ticket string) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.do(as, http.MethodPost, "/api/do/change-ticket", ticketChange{Event: h.event, Person: person, Type: ticket})
}

func (h *inviteHarness) checkoutOf(link string) *httptest.ResponseRecorder {
	h.t.Helper()
	pages := http.NewServeMux()
	h.checkout.RegisterPay(pages)
	rec := httptest.NewRecorder()
	pages.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, link, nil))
	return rec
}

// payAtStripe completes the sample checkout; its webhook goes nowhere, as one that has not arrived yet.
func payAtStripe(t *testing.T, url string) {
	t.Helper()
	res, err := http.PostForm(url+"/pay", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

func stripeSays(t *testing.T, h *inviteHarness, session string) string {
	t.Helper()
	s, err := h.checkout.config.Stripe.Get(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	return s.Status
}

func order(ticket, person string) map[string]any {
	return map[string]any{"tickets": []map[string]any{{"type": ticket, "person": person}}}
}

func TestAnUnpaidPickCanBeDroppedOrSwitched(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	_, bought := h.buy(rowan, order(ts.childcare, student))
	if rec := h.checkoutOf(bought.Pay); rec.Code != http.StatusSeeOther {
		t.Fatalf("paying answered %d %s", rec.Code, rec.Body)
	}
	first := h.picks(student)[0]
	row, _ := h.s.Model().Table("PAYMENT").Get(first)
	if rec := h.change(rowan, student, ts.pwyw); rec.Code != http.StatusOK {
		t.Fatalf("switching answered %d %s", rec.Code, rec.Body)
	}
	if got := stripeSays(t, h, row["stripe_checkout"]); got != "expired" {
		t.Errorf("the old checkout is %s", got)
	}
	if old, _ := h.s.Model().Table("PAYMENT").Get(first); old["status"] != "cancelled" || h.holds(ts.childcare, student) || !h.holds(ts.pwyw, student) {
		t.Errorf("after switching the old payment reads %v", old)
	}
	if rec := h.checkoutOf(bought.Pay); rec.Code != http.StatusSeeOther || strings.Contains(rec.Header().Get("Location"), "/c/") {
		t.Errorf("the old pay link answered %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := h.change(rowan, student, ""); rec.Code != http.StatusOK {
		t.Fatalf("dropping answered %d %s", rec.Code, rec.Body)
	}
	if len(h.picks(student)) != 0 || h.holds(ts.pwyw, student) {
		t.Error("a dropped pick stayed")
	}
}

func TestOnlyUnpaidTicketsOfThePayersHouseholdChange(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	_, bought := h.buy(rowan, order(ts.adult, parent))
	if rec := h.change(maya, parent, ""); rec.Code == http.StatusOK {
		t.Error("someone outside the household dropped a pick")
	}
	opened := h.checkoutOf(bought.Pay).Header().Get("Location")
	if rec := h.change(rowan, parent, ts.childcare); rec.Code == http.StatusOK {
		t.Error("an adult switched to a kids' ticket")
	}
	row, _ := h.s.Model().Table("PAYMENT").Get(h.picks(parent)[0])
	if got := stripeSays(t, h, row["stripe_checkout"]); got != "open" {
		t.Errorf("a refused switch left the checkout %s", got)
	}
	payAtStripe(t, opened)
	if rec := h.change(rowan, parent, ""); rec.Code != http.StatusConflict {
		t.Errorf("dropping a ticket being paid for answered %d %s", rec.Code, rec.Body)
	}
	h.pay(ts.adult)
	if rec := h.change(rowan, parent, ""); rec.Code != http.StatusConflict || !h.holds(ts.adult, parent) {
		t.Errorf("dropping a paid ticket answered %d %s", rec.Code, rec.Body)
	}
}

func TestAnUnpaidPickHoldsNoPlaceUntilItsCheckout(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	_, first := h.buy(rowan, order(ts.childcare, student))
	rec, second := h.buy(maya, map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "name": "Kit", "child": true}}})
	if rec.Code != http.StatusOK {
		t.Fatalf("an unpaid pick held the last place: %s", rec.Body)
	}
	opened := h.checkoutOf(second.Pay)
	if opened.Code != http.StatusSeeOther {
		t.Fatalf("paying answered %d %s", opened.Code, opened.Body)
	}
	if rec := h.checkoutOf(first.Pay); rec.Code != http.StatusConflict {
		t.Errorf("two checkouts opened for the last place: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if again := h.checkoutOf(second.Pay); again.Header().Get("Location") != opened.Header().Get("Location") {
		t.Errorf("the open checkout was not reused: %s", again.Header().Get("Location"))
	}
	payAtStripe(t, opened.Header().Get("Location"))
	if rec := h.checkoutOf(first.Pay); rec.Code != http.StatusConflict {
		t.Errorf("a place paid for but not yet reported was sold again: %d", rec.Code)
	}
}

func TestAPaidTicketSellsOutAndLeavesThePickUnpayable(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	_, first := h.buy(rowan, order(ts.childcare, student))
	soldOut := func() string {
		return h.do(rowan, http.MethodPost, "/api/do/sold-out-tickets", ticketsAsk{Event: h.event}).Body.String()
	}
	if strings.Contains(soldOut(), ts.childcare) {
		t.Error("an unpaid pick sold the ticket out")
	}
	h.buy(maya, map[string]any{"tickets": []map[string]any{{"type": ts.childcare, "name": "Kit", "child": true}}})
	for _, p := range h.s.Model().Table("PAYMENT").Referencing("group", ts.childcare) {
		if p["for"] != student {
			h.setup([]Edit{{Set: p["id"], Cells: map[string]any{"status": "paid"}}})
		}
	}
	if !strings.Contains(soldOut(), ts.childcare) {
		t.Error("a paid last place does not read as sold out")
	}
	if rec := h.checkoutOf(first.Pay); rec.Code != http.StatusConflict {
		t.Errorf("a sold-out pick was payable: %d %s", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAnsweringNoDropsTheUnpaidPick(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.setup(answerGroupEdits(h.group()))
	h.buy(rowan, order(ts.adult, parent))
	pick := h.picks(parent)[0]
	h.setup(h.s.Model().answerEdits(h.group(), parent, "no", parent, time.Now()))
	h.waitFor("the pick to drop", func() bool {
		row, _ := h.s.Model().Table("PAYMENT").Get(pick)
		return row["status"] == "cancelled" && !h.holds(ts.adult, parent)
	})
}

func TestANoFromAPageDropsTheUnpaidPick(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.setup(answerGroupEdits(h.group()))
	h.buy(rowan, order(ts.adult, parent))
	pick := h.picks(parent)[0]
	no := Edit{Insert: "MEMBER", Row: map[string]any{"group": h.group()["rsvp_no"], "person": parent, "member": "yes", "added_by": parent}}
	if _, err := Write(t.Context(), h.s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: time.Now()}, Batch{Batch: []Edit{no}}); err != nil {
		t.Fatal(err)
	}
	h.waitFor("the pick to drop", func() bool {
		row, _ := h.s.Model().Table("PAYMENT").Get(pick)
		return row["status"] == "cancelled" && !h.holds(ts.adult, parent)
	})
}

func TestABuyersGuestCanPickAgainAfterDropping(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.buy(rowan, map[string]any{"tickets": []map[string]any{{"type": ts.adult, "name": "Alex Rivera"}}})
	guest := h.s.Model().Table("MEMBER").Referencing("group", ts.adult)[0]["person"]
	if rec := h.change(rowan, guest, ""); rec.Code != http.StatusOK {
		t.Fatalf("dropping a guest's pick answered %d %s", rec.Code, rec.Body)
	}
	if !h.s.Model().onList(h.group(), guest) {
		t.Fatal("dropping the pick took the guest off the list")
	}
	if rec, _ := h.buy(rowan, order(ts.pwyw, guest)); rec.Code != http.StatusOK {
		t.Fatalf("picking again for a guest answered %d %s", rec.Code, rec.Body)
	}
}

func TestANoRecordedBeforeTheStartStillCancelsAfterIt(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.setup(answerGroupEdits(h.group()))
	_, bought := h.buy(rowan, order(ts.adult, parent))
	pick := h.picks(parent)[0]
	noAt := time.Now().Add(-2 * time.Minute).Truncate(time.Minute)
	answers := h.s.Model().answerEdits(h.group(), parent, "no", parent, noAt)
	for i := range answers {
		if answers[i].Insert == "MEMBER" {
			answers[i].Row["added"] = noAt.In(School).Format("2006-01-02 15:04")
		}
	}
	edits := []Edit{
		{Set: pick, Cells: map[string]any{"added": stamp(noAt)}},
		{Set: h.event, Cells: map[string]any{"start": noAt.Add(time.Minute).In(School).Format("2006-01-02 15:04")}},
	}
	h.setup(append(edits, answers...))
	rec := h.checkoutOf(bought.Pay)
	if strings.Contains(rec.Header().Get("Location"), "/c/") || (rec.Code != http.StatusConflict && rec.Code != http.StatusSeeOther) {
		t.Errorf("a pick declined before the start opened Stripe: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	h.waitFor("the pick to drop", func() bool {
		row, _ := h.s.Model().Table("PAYMENT").Get(pick)
		return row["status"] == "cancelled" && !h.holds(ts.adult, parent)
	})
}

func TestAStartStoredWithSecondsClosesSales(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"start": "2026-01-01 18:00:30"}}})
	if rec, _ := h.buy(rowan, order(ts.adult, parent)); rec.Code != http.StatusForbidden {
		t.Fatalf("a past start with seconds answered %d %s", rec.Code, rec.Body)
	}
}

func TestAPassedEventsUnpaidPickStaysOwed(t *testing.T) {
	h := newInviteHarness(t)
	ts := h.ticketTypes()
	h.buy(rowan, order(ts.adult, parent))
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"start": "2020-01-01 18:00"}}})
	if rec := h.change(rowan, parent, ""); rec.Code == http.StatusOK || len(h.picks(parent)) != 1 {
		t.Errorf("dropping after the event answered %d %s", rec.Code, rec.Body)
	}
}
