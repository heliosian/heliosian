package db

import (
	"net/http"
	"testing"
)

func TestAHostCorrectsAGuestsAddress(t *testing.T) {
	h := newInviteHarness(t)
	add := map[string]any{"group": h.event, "answer": "yes", "people": []map[string]string{{"name": "Rob Ennals", "email": "robennals@heliosschol.org"}}}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", add); rec.Code != http.StatusOK {
		t.Fatalf("adding: %d %s", rec.Code, rec.Body)
	}
	rob := h.s.Model().personAt("robennals@heliosschol.org")
	if rob == "" {
		t.Fatal("rob not added")
	}
	change := func(as, email string) int {
		return h.do(as, http.MethodPost, "/api/do/change-guest-email", guestEmailAsk{Group: h.event, Person: rob, Email: email}).Code
	}
	for _, bad := range []string{"", "not an address", "a@b@c"} {
		if code := change(maya, bad); code != http.StatusBadRequest {
			t.Errorf("%q: %d, want 400", bad, code)
		}
	}
	if code := change(rowan, "rob@heliosschool.org"); code == http.StatusOK {
		t.Error("someone who does not host changed the address")
	}
	if code := change(maya, "ROBENNALS@heliosschool.org "); code != http.StatusOK {
		t.Fatalf("change: %d", code)
	}
	m := h.s.Model()
	if m.personAt("robennals@heliosschol.org") != "" || m.personAt("robennals@heliosschool.org") != rob || m.addressOf(rob) != "robennals@heliosschool.org" {
		t.Fatalf("address not moved in place: %q %q", m.personAt("robennals@heliosschool.org"), m.addressOf(rob))
	}
	if m.answerOf(h.group(), rob) != "yes" || !m.onList(h.group(), rob) {
		t.Error("their place or answer was lost")
	}
	if len(m.Table("PERSON_EMAIL").Referencing("person", rob)) != 1 {
		t.Error("a second address row was made")
	}
}

func TestChangingAGuestsAddressRefusesSomeoneElsesAddress(t *testing.T) {
	h := newInviteHarness(t)
	add := map[string]any{"group": h.event, "people": []map[string]string{{"name": "Rob Ennals", "email": "rob@example.net"}, {"name": "Pat", "email": "pat@example.net"}}}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", add); rec.Code != http.StatusOK {
		t.Fatalf("adding: %d %s", rec.Code, rec.Body)
	}
	rob := h.s.Model().personAt("rob@example.net")
	if rec := h.do(maya, http.MethodPost, "/api/do/change-guest-email", guestEmailAsk{Group: h.event, Person: rob, Email: "pat@example.net"}); rec.Code != http.StatusConflict {
		t.Errorf("a taken address: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do(maya, http.MethodPost, "/api/do/change-guest-email", guestEmailAsk{Group: h.event, Person: parent, Email: "new@example.net"}); rec.Code != http.StatusNotFound {
		t.Errorf("a directory person: %d %s", rec.Code, rec.Body)
	}
}
