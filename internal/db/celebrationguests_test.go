package db

import (
	"net/http"
	"testing"

	"heliosian/internal/access"
)

func TestACelebrationsInvitationGuestListIsItsHostsAndCelebrateAdminsToManage(t *testing.T) {
	const (
		gala            = "grp00000009101"
		celebrateAdmins = "grp00000000009"
		invited         = "per00000020062"
		hollis          = "per00000020006"
		imogen          = "per00000020001"
	)
	h := newInviteHarness(t)
	ids := h.setup([]Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": celebrateAdmins, "person": imogen, "member": "yes"}},
		{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "i", "text": "Any dietary needs?", "kind": "text", "asked": "adults", "going_only": true}},
	})
	h.setup([]Edit{{Insert: "ANSWER", Row: map[string]any{"question": ids[1], "person": invited, "value": "Vegetarian"}}})
	onGala := func(person string) bool {
		g, _ := h.s.Model().Table("GROUP").Get(gala)
		return h.s.Model().onList(g, person)
	}
	if onGala(imogen) {
		t.Fatal("the Celebrate admin must not be on the gala's list")
	}
	runs := `(from GROUP @g (where (= id "` + gala + `") (runs_list @g)) (columns kind))`
	answers := `(from ANSWER (where (= person "` + invited + `")) (columns value))`
	for viewer, want := range map[string]bool{staff: true, imogen: true, hollis: false} {
		if got := len(as(t, h.s, viewer, runs)) == 1; got != want {
			t.Errorf("%s runs the gala's guest list: %v, want %v", viewer, got, want)
		}
		if got := len(as(t, h.s, viewer, answers)) == 1; got != want {
			t.Errorf("%s reads a guest's answer: %v, want %v", viewer, got, want)
		}
	}
	add := func(as, name, email string) int {
		return h.do(as, http.MethodPost, "/api/do/add-guests", addGuestsAsk{Group: gala, People: []guestAsk{{Name: name, Email: email}}}).Code
	}
	if code := add("hollis.grant@example.org", "Pat Visitor", "pat.visitor@example.org"); code != http.StatusForbidden {
		t.Errorf("a guest who neither hosts the gala nor runs its celebration added a guest: %d", code)
	}
	if code := add(maya, "Pat Visitor", "pat.visitor@example.org"); code != http.StatusOK {
		t.Fatalf("the co-host can't add a guest: %d", code)
	}
	if code := add("imogen.achterberg@example.org", "Sam Visitor", "sam.visitor@example.org"); code != http.StatusOK {
		t.Fatalf("a Celebrate admin can't add a guest to the celebration's invitation: %d", code)
	}
	if rec := h.do("hollis.grant@example.org", http.MethodPost, "/api/do/remove-guest", removeGuestAsk{Group: gala, Person: invited}); rec.Code == http.StatusOK || !onGala(invited) {
		t.Fatalf("a guest who neither hosts the gala nor runs its celebration removed a guest: %d", rec.Code)
	}
	if rec := h.do("imogen.achterberg@example.org", http.MethodPost, "/api/do/remove-guest", removeGuestAsk{Group: gala, Person: invited}); rec.Code != http.StatusOK || onGala(invited) {
		t.Fatalf("a Celebrate admin can't remove a guest from the celebration's invitation: %d %s", rec.Code, rec.Body)
	}
}

func TestACelebrateAdminMakesTheInvitationTheyAddPublic(t *testing.T) {
	const (
		celebrateAdmins = "grp00000000009"
		celebrate       = "grp00000000013"
		everyone        = "grp00000000004"
		imogen          = "per00000020001"
		hollis          = "per00000020006"
	)
	s := sample(t)
	ids := apply(t, s, []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": celebrateAdmins, "person": imogen, "member": "yes"}},
		{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Picnic Hosts", "status": "open"}},
		{Set: "@hosts", Cells: map[string]any{"managed_by": "@hosts", "visible_to": "@hosts"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": staff, "member": "yes"}},
		{Insert: "GROUP", As: "event", Row: map[string]any{"kind": "event", "name": "Spring Picnic", "status": "open", "theme": "thm00000000005", "managed_by": "@hosts"}},
		{Set: "@event", Cells: map[string]any{"visible_to": "@event"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@event", "person": imogen, "member": "yes"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@event", "person": hollis, "member": "yes"}},
	})
	picnic := ids[4]
	add := func(viewer string) error {
		_, err := Write(t.Context(), s, access.Actor{Email: "test@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: []Edit{
			{Insert: "GROUP", Row: map[string]any{"kind": "celebration", "parent": celebrate, "status": "open", "added_by": viewer, "visible_to": everyone, "members_visible_to": everyone, "name": "Spring Picnic", "invitation": picnic}},
			{Set: picnic, Cells: map[string]any{"visible_to": everyone}},
		}})
		return err
	}
	if err := add(hollis); err == nil {
		t.Error("someone who is not a Celebrate admin added a celebration and opened its invitation")
	}
	if err := add(imogen); err != nil {
		t.Fatalf("a Celebrate admin can't add a celebration and make its invitation public: %v", err)
	}
	if g, _ := s.Model().Table("GROUP").Get(picnic); g["visible_to"] != everyone {
		t.Errorf("the invitation is visible to %q, want everyone", g["visible_to"])
	}
}
