package db

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/testkit/mailtest"
)

func (h *inviteHarness) rowansEvent() string {
	h.t.Helper()
	return h.setup([]Edit{
		{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Rowan's Managers", "status": "open"}},
		{Set: "@hosts", Cells: map[string]any{"managed_by": "@hosts"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": parent, "member": "yes"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Rowan's Supper", "status": "open", "managed_by": "@hosts"}},
	})[3]
}

func TestAHostCannotRedirectAnotherHostsGuest(t *testing.T) {
	h := newInviteHarness(t)
	add := func(as, event string) {
		t.Helper()
		if rec := h.do(as, http.MethodPost, "/api/do/add-guests", addGuestsAsk{Group: event, Answer: "yes", People: []guestAsk{{Name: "Coach Pat", Email: "coach@example.net"}}}); rec.Code != http.StatusOK {
			t.Fatalf("adding the guest: %d %s", rec.Code, rec.Body)
		}
	}
	change := func(event, email string) int {
		return h.do(rowan, http.MethodPost, "/api/do/change-guest-email", guestEmailAsk{Group: event, Person: h.s.Model().personAt("coach@example.net"), Email: email}).Code
	}
	supper := h.rowansEvent()
	add(maya, h.event)
	add(rowan, supper)
	coach := h.s.Model().personAt("coach@example.net")
	if code := change(supper, "intruder@example.net"); code == http.StatusOK || h.s.Model().addressOf(coach) != "coach@example.net" {
		t.Fatalf("a host moved a guest of someone else's event to %q: %d", h.s.Model().addressOf(coach), code)
	}
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"status": "closed"}}})
	if code := change(supper, "pat@example.net"); code != http.StatusOK || h.s.Model().addressOf(coach) != "pat@example.net" {
		t.Fatalf("a host could not correct a guest on no other open list: %d", code)
	}
}

func TestOnlyHostsAnswerForSomeoneAlreadyOnTheList(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"eligible": ""}}})
	const imogen = "per00000020001"
	ask := addGuestsAsk{Group: h.event, Answer: "yes", People: []guestAsk{{Person: imogen}}}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", addGuestsAsk{Group: h.event, Answer: "no", People: ask.People}); rec.Code != http.StatusOK {
		t.Fatalf("the host adding: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do(rowan, http.MethodPost, "/api/do/add-guests", ask); rec.Code != http.StatusForbidden || h.s.Model().answerOf(h.group(), imogen) != "no" {
		t.Fatalf("a member answered for someone else on the list: %d, answer %q", rec.Code, h.s.Model().answerOf(h.group(), imogen))
	}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", ask); rec.Code != http.StatusOK || h.s.Model().answerOf(h.group(), imogen) != "yes" {
		t.Fatalf("the host answering: %d %s", rec.Code, rec.Body)
	}
	family := []guestAsk{{Person: avery}}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", addGuestsAsk{Group: h.event, People: family}); rec.Code != http.StatusOK {
		t.Fatalf("the host adding: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do(rowan, http.MethodPost, "/api/do/add-guests", addGuestsAsk{Group: h.event, Answer: "yes", People: family}); rec.Code != http.StatusOK || h.s.Model().answerOf(h.group(), avery) != "yes" {
		t.Fatalf("a member answering for their family: %d %s", rec.Code, rec.Body)
	}
}

func TestANewGroupNamesOnlyGroupsWhoseMembersItsMakerSees(t *testing.T) {
	s := sample(t)
	list := apply(t, s, []Edit{
		{Insert: "GROUP", As: "list", Row: map[string]any{"kind": "group", "name": "Private list", "status": "open", "visible_to": "grp00000000004"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@list", "person": staff, "member": "yes"}},
	})[0]
	sender := mailtest.NewRecorder(mailtest.From)
	NewMembershipMailer(s, MembershipMailConfig{Sender: sender.Mailgun, Origin: testOrigin})
	env := Env{Viewer: parent, Now: testNow}
	for _, column := range []string{"notify", "eligible", "guests_invited_by"} {
		make := func(named string) error {
			_, err := Write(t.Context(), s, access.Actor{Email: rowan}, env, Batch{Batch: []Edit{
				{Insert: "GROUP", As: "mine", Row: map[string]any{"kind": "group", "name": "Mine", "status": "open", "added_by": parent, column: named}},
				{Set: "@mine", Cells: map[string]any{"managed_by": "@mine"}},
				{Insert: "MEMBER", Row: map[string]any{"group": "@mine", "person": parent, "member": "yes"}},
			}})
			return err
		}
		if err := make(list); err == nil {
			t.Errorf("a member made a group whose %s is a list whose members they cannot see", column)
		}
		if err := make("grp00000000002"); err != nil {
			t.Errorf("%s naming a group whose members everyone sees: %v", column, err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	for _, m := range sender.Messages() {
		if slices.Contains(m.To, maya) && len(m.To) == 1 {
			t.Errorf("the private list's member was mailed and named: %q", m.Subject)
		}
	}
}

func TestAMembersNewGuestIsNoStaff(t *testing.T) {
	s := sample(t)
	const teaching = "grp00000020040"
	add := func(cells map[string]any) error {
		row := map[string]any{"source": "guest", "name_long_override": "Coach Pat"}
		for k, v := range cells {
			row[k] = v
		}
		_, err := Write(t.Context(), s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: testNow}, Batch{Batch: []Edit{
			{Insert: "PERSON", As: "guest", Row: row},
			{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@guest", "address": "coach@example.net", "source": "guest", "primary": true}},
		}})
		return err
	}
	for column, value := range map[string]any{"department_override": teaching, "vc_department": teaching, "job_title_override": "Head of School", "vc_bio": "Twenty years here"} {
		if err := add(map[string]any{column: value}); err == nil {
			coach := s.Model().personAt("coach@example.net")
			t.Fatalf("a member's guest was given %s; in Teaching: %v", column, s.Model().effectivelyIn(teaching, coach))
		}
	}
	if err := add(map[string]any{"child": true}); err != nil {
		t.Fatalf("a plain guest: %v", err)
	}
}
