package db

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

var unshown = map[string]struct{ off, on map[string]any }{
	"hidden":   {map[string]any{"hidden": true}, map[string]any{"hidden": false}},
	"withheld": {map[string]any{"consent": "withheld"}, map[string]any{"consent": "listed"}},
}

func (h *inviteHarness) mailed(address, subject string) int {
	n := 0
	for _, m := range h.sender.Messages() {
		if slices.Contains(m.To, address) && strings.Contains(m.Subject, subject) {
			n++
		}
	}
	return n
}

func (h *inviteHarness) invitedPair() {
	h.t.Helper()
	h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"person": parent}, {"name": "Coach Pat", "email": "coach@example.net"}}})
	h.mailTo(rowan, "You're invited")
	h.mailTo("coach@example.net", "You're invited")
	h.waitFor("both invitations to be recorded", func() bool {
		return h.copyOf(parent)["sent"] != "" && h.copyOf(h.s.Model().personAt("coach@example.net"))["sent"] != ""
	})
}

func (h *inviteHarness) lastCopy(person string) map[string]string {
	var last map[string]string
	for _, r := range h.s.Model().Table("RECIPIENT").Referencing("person", person) {
		msg, _ := h.s.Model().Table("MESSAGE").Get(r["message"])
		if msg["group"] == h.event {
			last = r
		}
	}
	return last
}

func TestHostMailReachesTheRestWhileAnUnshownGuestWaits(t *testing.T) {
	for state, set := range unshown {
		for _, kind := range []string{"reminder", "message", "update", "cancel"} {
			t.Run(kind+" "+state, func(t *testing.T) {
				h := newInviteHarness(t)
				h.invitedPair()
				h.setup([]Edit{{Set: parent, Cells: set.off}})
				subject := "About Fondue Night " + kind
				rec := h.do(maya, http.MethodPost, "/api/do/guest-mail", map[string]any{"group": h.event, "kind": kind, "to": []string{"none"}, "notify": true, "subject": subject, "text": "Read this."})
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sent":1`) {
					t.Fatalf("the host's %s answered %d %s", kind, rec.Code, rec.Body)
				}
				if status := h.group()["status"]; (status == "cancelled") != (kind == "cancel") {
					t.Errorf("the event is %q", status)
				}
				coach := h.s.Model().personAt("coach@example.net")
				h.waitFor("the coach's copy", func() bool { return h.lastCopy(coach)["sent"] != "" })
				if r := h.lastCopy(parent); r["sent"] != "" || r["failed"] != "" || h.mailed(rowan, subject) != 0 {
					t.Errorf("the unshown guest's copy reads %v, with %d mailed", r, h.mailed(rowan, subject))
				}
				if kind == "update" {
					subject = "Updated"
				}
				h.setup([]Edit{{Set: parent, Cells: set.on}})
				h.mailTo(rowan, subject)
				h.waitFor("the returning guest's copy to be recorded", func() bool { return h.lastCopy(parent)["sent"] != "" })
				if a, b := h.mailed(rowan, subject), h.mailed("coach@example.net", subject); a != 1 || b != 1 {
					t.Errorf("mailed the returning guest %d times and the other %d", a, b)
				}
			})
		}
	}
}

func TestAWaitingCancellationEndsWithTheEvent(t *testing.T) {
	h := newInviteHarness(t)
	h.invitedPair()
	h.setup([]Edit{{Set: parent, Cells: map[string]any{"hidden": true}}})
	h.do(maya, http.MethodPost, "/api/do/guest-mail", map[string]any{"group": h.event, "kind": "cancel", "notify": true, "subject": "Off", "text": "Snowed in."})
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"start": time.Now().In(School).AddDate(0, 0, -3).Format("2006-01-02") + " 18:00"}}})
	h.waitFor("the waiting copy to end", func() bool { return h.lastCopy(parent)["failed"] != "" })
	h.setup([]Edit{{Set: parent, Cells: map[string]any{"hidden": false}}})
	time.Sleep(200 * time.Millisecond)
	if n := h.mailed(rowan, "Off"); n != 0 {
		t.Errorf("a passed event's cancellation went out %d times", n)
	}
}

func TestAnAnswerAnUnshownHostGaveCanChange(t *testing.T) {
	for state, set := range unshown {
		t.Run(state, func(t *testing.T) {
			h := newInviteHarness(t)
			h.invitedPair()
			coach := h.s.Model().personAt("coach@example.net")
			h.setup((h.s.Model()).answerEdits(h.group(), coach, "yes", parent, time.Now()))
			h.setup([]Edit{{Set: parent, Cells: set.off}})
			link := "/open/ext/" + h.copyOf(coach)["token"]
			if rec := h.do("", http.MethodPost, link, map[string]string{"answer": "no"}); rec.Code != http.StatusNoContent {
				t.Errorf("changing the answer: %d %s", rec.Code, rec.Body)
			}
			if got := h.s.Model().answerOf(h.group(), coach); got != "no" {
				t.Errorf("the guest's answer reads %q", got)
			}
			h.setup(h.s.Model().answerEdits(h.group(), coach, "yes", parent, time.Now()))
			if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "answer": "no", "people": []map[string]string{{"person": coach}}}); rec.Code != http.StatusOK {
				t.Errorf("the host changing the answer: %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestAnUnshownPersonNeitherAnswersNorBringsGuests(t *testing.T) {
	for state, set := range unshown {
		t.Run(state, func(t *testing.T) {
			h := newInviteHarness(t)
			h.invitedPair()
			h.setup([]Edit{{Set: parent, Cells: set.off}})
			link := "/open/ext/" + h.copyOf(parent)["token"]
			for path, body := range map[string]map[string]string{"": {"answer": "yes"}, "/guest": {"name": "Ada Park"}, "/comment": {"text": "Hello"}} {
				if rec := h.do("", http.MethodPost, link+path, body); rec.Code < 400 {
					t.Errorf("%q from an unshown person's link: %d", path, rec.Code)
				}
			}
			activity := h.setup([]Edit{{Insert: "GROUP", As: "a", Row: map[string]any{"kind": "activity", "name": "Bake Sale", "status": "open", "visible_to": "grp00000000004"}}, {Set: "@a", Cells: map[string]any{"guests_invited_by": "@a"}}})[0]
			coach := h.s.Model().personAt("coach@example.net")
			h.setup([]Edit{
				{Insert: "PERSON_EMAIL", Row: map[string]any{"person": parent, "address": "outside@example.net", "source": "guest"}},
				{Insert: "MEMBER", Row: map[string]any{"group": activity, "person": coach, "invited": "yes"}},
			})
			h.setup(invitationEdits(activity, staff, "skip", []string{coach}, time.Now()))
			if rec := h.do("", http.MethodPost, "/open/ext/"+h.s.Model().copiesOf(activity)[coach]["token"]+"/guest", map[string]string{"name": "Someone", "email": "outside@example.net"}); rec.Code != http.StatusNotFound {
				t.Errorf("a guest adding an unshown person by address: %d %s", rec.Code, rec.Body)
			}
			if _, listed := h.s.Model().Table("MEMBER").Find(activity, parent); listed {
				t.Error("the unshown person is on the activity's list")
			}
			for _, group := range []string{h.event, activity} {
				if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": group, "guest_of": parent, "people": []map[string]string{{"name": "Ada Park"}}}); rec.Code != http.StatusNotFound {
					t.Errorf("a guest of an unshown person: %d %s", rec.Code, rec.Body)
				}
			}
		})
	}
}
