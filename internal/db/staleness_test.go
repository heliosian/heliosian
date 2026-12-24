package db

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/store"
)

func atOnce(t *testing.T, s *Store, first []Edit, calls ...func() int) []int {
	t.Helper()
	entered, release := make(chan struct{}), make(chan struct{})
	held := make(chan error, 1)
	go func() {
		_, err := s.Transact(t.Context(), access.System(setupEnv.System), func(tx *store.Tx[Model]) error {
			_, err := stageEdits(s, tx, setupEnv, first, "first")
			close(entered)
			<-release
			return err
		})
		held <- err
	}()
	<-entered
	codes := make([]int, len(calls))
	done := make(chan struct{})
	for i, call := range calls {
		go func() {
			codes[i] = call()
			done <- struct{}{}
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	for range calls {
		<-done
	}
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	return codes
}

func TestAnAnswerSentTwiceIsRecordedOnce(t *testing.T) {
	h := newInviteHarness(t)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Kim Outside", "email": "kim@outside.example"}}}); rec.Code != http.StatusOK {
		t.Fatalf("invite someone from outside: %d %s", rec.Code, rec.Body)
	}
	kim := h.s.Model().personAt("kim@outside.example")
	h.waitFor("the invitation sent", func() bool { return h.copyOf(kim)["sent"] != "" })
	path := "/open/ext/" + h.copyOf(kim)["token"]
	yes := func() int { return h.do("", http.MethodPost, path, map[string]string{"answer": "yes"}).Code }
	for _, code := range atOnce(t, h.s, nil, yes, yes, yes) {
		if code != http.StatusNoContent {
			t.Errorf("one of three answers at once: %d", code)
		}
	}
	if answer := h.s.Model().answerOf(h.group(), kim); answer != "yes" {
		t.Errorf("three yeses at once left %q", answer)
	}
}

func TestTwoHostsAddingSomeoneAtOnceAddThemOnce(t *testing.T) {
	h := newInviteHarness(t)
	add := func() int {
		return h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"person": parent}}}).Code
	}
	for _, code := range atOnce(t, h.s, nil, add, add) {
		if code != http.StatusOK {
			t.Errorf("one of two adds at once: %d", code)
		}
	}
	if sent := h.s.Model().invitationsFrom(h.event, staff); sent != 1 {
		t.Errorf("added twice at once, mailed %d times", sent)
	}
}

func TestTheFirstUnsubscribesAtOnceAreAllKept(t *testing.T) {
	h := newListMailHarness(t)
	post := func(address string) func() int {
		tok := unsubscribeToken([]byte("key"), parentsList, address)
		return func() int {
			r := httptest.NewRequest(http.MethodPost, "/open/unsubscribe/"+tok, strings.NewReader("List-Unsubscribe=One-Click"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return h.serve(r).Code
		}
	}
	for _, code := range atOnce(t, h.s, nil, post(rowan), post(maya)) {
		if code != http.StatusOK {
			t.Errorf("one of two unsubscribes at once: %d", code)
		}
	}
	m := h.s.Model()
	list, _ := m.Table("GROUP").Get(parentsList)
	for _, address := range []string{rowan, maya} {
		if !m.unsubscribed(list, m.personAt(address)) {
			t.Errorf("%s unsubscribed and still gets the list's mail", address)
		}
	}
}

func TestAPostDeliveredTwiceAtOnceIsFiledOnce(t *testing.T) {
	h := newListMailHarness(t)
	raw := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "twice@example.org", "Field trip", "")
	deliver := func() int { return h.inbound(loopNotice(raw, hummingbirdsTo)).Code }
	for _, code := range atOnce(t, h.s, nil, deliver, deliver) {
		if code != http.StatusOK {
			t.Errorf("one of two deliveries at once: %d", code)
		}
	}
	if posts := h.posts(parentsList, "in"); len(posts) != 1 {
		t.Errorf("one post delivered twice at once is filed %d times", len(posts))
	}
}

func TestAPaymentCancelledAsStripeTakesItStaysCancelled(t *testing.T) {
	s := sample(t)
	_, pages := checkoutMuxes(t, s)
	payment := owedTicket(t, s)
	paid := func() int {
		return stripeEvent(t, pages, "checkout.session.completed", map[string]any{"id": "cs_late", "payment_status": "paid", "metadata": paymentMetadata([]string{payment})}, testHookSecret)
	}
	if code := atOnce(t, s, []Edit{{Set: payment, Cells: map[string]any{"status": "cancelled"}}}, paid)[0]; code != http.StatusOK {
		t.Fatalf("the paid event: %d", code)
	}
	if row, _ := s.Model().Table("PAYMENT").Get(payment); row["status"] != "cancelled" {
		t.Errorf("a payment cancelled as Stripe took it reads %q, with no refund asked for", row["status"])
	}
}

func TestAHostRemovedAsTheyCancelCancelsNothing(t *testing.T) {
	h := newInviteHarness(t)
	const host = "per00000020001"
	hosting := h.setup([]Edit{{Insert: "MEMBER", Row: map[string]any{"group": h.group()["managed_by"], "person": host, "member": "yes"}}})[0]
	cancel := func() int {
		return h.do(h.s.Model().addressOf(host), http.MethodPost, "/api/do/guest-mail", map[string]any{"group": h.event, "kind": "cancel", "notify": true}).Code
	}
	if code := atOnce(t, h.s, []Edit{{Delete: hosting}}, cancel)[0]; code != http.StatusForbidden {
		t.Errorf("a cancellation by someone no longer a host: %d", code)
	}
	if status := h.group()["status"]; status != "open" {
		t.Errorf("someone no longer a host left the event %q", status)
	}
}

func TestAnAnswerGivenAsAutomaticMailIsQueuedStopsIt(t *testing.T) {
	h := newInviteHarness(t)
	add := map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}, {"name": "Kim Lee", "email": "kim@example.net"}}}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", add); rec.Code != http.StatusOK {
		t.Fatalf("invite two guests: %d %s", rec.Code, rec.Body)
	}
	coach, kim := h.s.Model().personAt("coach@example.net"), h.s.Model().personAt("kim@example.net")
	h.waitFor("the invitations sent", func() bool { return h.copyOf(coach)["sent"] != "" && h.copyOf(kim)["sent"] != "" })
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"remind_after_days": "2", "resend_days": "2"}}})
	iv := &Invitations{s: h.s, pics: newPictures(h.s)}
	later := time.Now().AddDate(0, 0, 3)
	answer := []Edit{{Insert: "MEMBER", Row: map[string]any{"group": h.group()["rsvp_yes"], "person": kim, "member": "yes"}}}
	atOnce(t, h.s, answer, func() int {
		iv.autoMail(t.Context(), later)
		return 0
	})
	m := h.s.Model()
	for _, kind := range []string{"reminder", "resend"} {
		sent := m.autoSentTo(h.group(), kind)
		if sent[kim] {
			t.Errorf("a guest who said yes as the %s was queued still gets it", kind)
		}
		if kind == "reminder" && !sent[coach] {
			t.Error("the guest who has not answered gets no reminder")
		}
	}
	iv.autoMail(t.Context(), later)
	if !h.s.Model().autoSentTo(h.group(), "resend")[coach] {
		t.Error("the guest who has not answered gets no resend")
	}
}

func TestAnUnsubscribeAsAPostGoesOutStopsTheirCopy(t *testing.T) {
	h := newListMailHarness(t)
	raw := []byte(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "leaving@example.org", "Field trip", ""))
	kept, err := keepBytes(t.Context(), h.s.Model(), h.mailer.pics.bucket, mailType, raw)
	if err != nil {
		t.Fatal(err)
	}
	ids := apply(t, h.s, []Edit{kept.insert()})
	post := apply(t, h.s, []Edit{{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": parentsList, "content": ids[0], "created": "2026-10-09 09:00", "state": postReceived}}})[0]
	if !h.s.Model().effectivelyIn(parentsList, parent) {
		t.Fatal("the sample's list no longer has this member")
	}
	list, _ := h.s.Model().Table("GROUP").Get(parentsList)
	atOnce(t, h.s, h.s.Model().unsubscribeEdits(list, parent, "Unsubscribed in Loop"), func() int {
		h.mailer.forward(t.Context(), post)
		return 0
	})
	if row, _ := h.s.Model().Table("MESSAGE").Get(post); row["state"] != postSent {
		t.Fatalf("the post reads %v", row)
	}
	for _, m := range h.sender.Raws() {
		if copied, _ := h.s.Model().Table("RECIPIENT").Get(m.Recipient); copied["person"] == parent {
			t.Error("someone who unsubscribed as the post went out still got it")
		}
	}
}

func TestABirthdayHandedOverAsItsInviteIsQueuedGoesToTheNewAssignee(t *testing.T) {
	const record = "bdy00000000005"
	s, bm, _, _ := birthdayMailer(t)
	was, _ := s.Model().Table("BIRTHDAY_YEAR").Get(record)
	atOnce(t, s, []Edit{{Set: record, Cells: map[string]any{"assigned_to": parent}}}, func() int {
		bm.pass(t.Context(), at(t, "2026-10-17 10:00"))
		return 0
	})
	if was["assigned_to"] == parent {
		t.Fatal("the sample already has the new assignee")
	}
	if to := s.Model().birthdayInvitedTo(record); to != parent {
		t.Errorf("the invite went to %s, not the new assignee %s", to, parent)
	}
}

func TestAPaymentCancelledAsItsLinkOpensIsNotCharged(t *testing.T) {
	s := sample(t)
	_, pages := checkoutMuxes(t, s)
	payment := owedTicket(t, s)
	open := func() int {
		rec := httptest.NewRecorder()
		pages.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, PayPath(testPayKey, []string{payment}), nil))
		return rec.Code
	}
	if code := atOnce(t, s, []Edit{{Set: payment, Cells: map[string]any{"status": "cancelled"}}}, open)[0]; code != http.StatusConflict {
		t.Errorf("a pay link opened as its payment was cancelled: %d", code)
	}
	if row, _ := s.Model().Table("PAYMENT").Get(payment); row["stripe_checkout"] != "" {
		t.Errorf("the cancelled payment holds checkout %q", row["stripe_checkout"])
	}
}
