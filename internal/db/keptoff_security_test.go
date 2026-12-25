package db

import (
	"fmt"
	"net/http"
	"testing"
)

func TestAMemberTheHostsTookOffAnEventTakesNoPlaceAtIt(t *testing.T) {
	for state, refused := range map[string]bool{"excluded": true, "cancelled": false} {
		t.Run(state, func(t *testing.T) {
			h := newInviteHarness(t)
			ids := h.setup([]Edit{
				{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": h.event, "name": "Free", "status": "open", "order": "a"}},
				{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": state}},
			})
			free := ids[0]
			for _, answer := range []string{"yes", "no"} {
				group := h.group()["rsvp_"+answer]
				_, err := writeAs(h.s, parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": group, "person": parent, "member": "yes", "added_by": parent}})
				if (err != nil) != refused {
					t.Errorf("answering %s: %v", answer, err)
				}
			}
			if answer := h.s.Model().answerOf(h.group(), parent); (answer == "") != refused {
				t.Errorf("their answer is %q", answer)
			}
			buy := func(ticket map[string]any) int {
				ticket["type"] = free
				rec, _ := h.buy(rowan, map[string]any{"tickets": []map[string]any{ticket}})
				return rec.Code
			}
			if code := buy(map[string]any{"person": parent}); (code != http.StatusOK) != refused || h.holds(free, parent) == refused {
				t.Errorf("taking a ticket answered %d", code)
			}
			people := h.s.Model().Table("PERSON").Len()
			if code := buy(map[string]any{"name": "Rowan Again"}); (code != http.StatusOK) != refused {
				t.Errorf("taking a ticket in a new guest's name answered %d", code)
			}
			if n := h.s.Model().Table("PERSON").Len(); (n == people) != refused {
				t.Errorf("a refused ticket left %d people, not %d", n, people)
			}
			if !refused {
				return
			}
			if code := buy(map[string]any{"person": student}); code != http.StatusOK || !h.holds(free, student) {
				t.Errorf("a ticket for their child, still welcome, answered %d", code)
			}
			back := map[string]any{"group": h.event, "answer": "yes", "people": []map[string]string{{"person": parent}}}
			if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", back); rec.Code != http.StatusOK || h.s.Model().answerOf(h.group(), parent) != "yes" {
				t.Errorf("a host adding them back answered %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestAMemberTheHostsTookOffAPartyDoesNotWaitForItOrBringGuests(t *testing.T) {
	const everyone, taco = "grp00000000004", "grp00000000521"
	for state, refused := range map[string]bool{"excluded": true, "cancelled": false} {
		t.Run(state, func(t *testing.T) {
			s := sample(t)
			place, _ := s.Model().Table("MEMBER").Find(taco, parent)
			ids := apply(t, s, []Edit{
				{Insert: "GROUP", As: "waitlist", Row: map[string]any{"kind": "group", "name": "Taco Night Waitlist", "status": "open", "parent": taco, "join": "direct", "visible_to": everyone, "members_visible_to": everyone}},
				{Set: taco, Cells: map[string]any{"waitlist": "@waitlist", "join": "others", "price": "", "eligible": "", "capacity": ""}},
				{Set: place["id"], Cells: map[string]any{"member": state}},
			})
			if _, err := writeAs(s, parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": ids[0], "person": parent, "member": "yes", "added_by": parent}}); (err != nil) != refused {
				t.Errorf("joining the waitlist: %v", err)
			}
			if _, err := writeAs(s, parent,
				Edit{Insert: "PERSON", As: "guest", Row: map[string]any{"source": "guest", "name_long_override": "Rowan Again"}},
				Edit{Insert: "MEMBER", Row: map[string]any{"group": taco, "person": "@guest", "member": "yes", "guest_of": parent, "added_by": parent}},
			); (err != nil) != refused {
				t.Errorf("bringing a guest: %v", err)
			}
		})
	}
}

func TestAMemberTheHostsTookOffInvitesNoOutsideGuest(t *testing.T) {
	for _, bringer := range []string{parent, student} {
		for state, refused := range map[string]bool{"excluded": true, "yes": false} {
			t.Run(fmt.Sprintf("%s/%s", bringer, state), func(t *testing.T) {
				h := newInviteHarness(t)
				h.setup([]Edit{
					{Set: h.event, Cells: map[string]any{"eligible": ""}},
					{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": state}},
				})
				ask := map[string]any{"group": h.event, "guest_of": bringer, "people": []map[string]string{{"name": "Rowan Again", "email": "again@example.net"}}}
				rec := h.do(rowan, http.MethodPost, "/api/do/add-guests", ask)
				if (rec.Code != http.StatusOK) != refused || (h.s.Model().personAt("again@example.net") == "") != refused {
					t.Errorf("inviting an outside guest answered %d %s", rec.Code, rec.Body)
				}
				if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", ask); rec.Code != http.StatusOK {
					t.Errorf("a host inviting them answered %d %s", rec.Code, rec.Body)
				}
			})
		}
	}
}

func TestSomeoneOffAnActivitysListStillInvitesGuests(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{
		{Set: h.event, Cells: map[string]any{"kind": "activity", "guests_invited_by": "grp00000000004"}},
		{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "invited": "excluded"}},
	})
	ask := map[string]any{"group": h.event, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}
	if rec := h.do(rowan, http.MethodPost, "/api/do/add-guests", ask); rec.Code != http.StatusOK {
		t.Errorf("inviting a guest answered %d %s", rec.Code, rec.Body)
	}
}

func TestAMemberTheHostsTookOffReassignsNoTicketToAnOutsideGuest(t *testing.T) {
	const taco = "grp00000000521"
	for state, refused := range map[string]bool{"excluded": true, "cancelled": false} {
		for _, buyer := range []string{parent, student} {
			t.Run(state+"/"+buyer, func(t *testing.T) {
				s := sample(t)
				m := s.Model()
				edits := []Edit{{Set: taco, Cells: map[string]any{"join": "direct", "price": "", "eligible": "", "capacity": ""}}}
				for person, member := range map[string]string{parent: state, student: ""} {
					row, held := m.Table("MEMBER").Find(taco, person)
					switch {
					case held && member == "":
						edits = append(edits, Edit{Delete: row["id"]})
					case held:
						edits = append(edits, Edit{Set: row["id"], Cells: map[string]any{"member": member}})
					case member != "":
						edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": taco, "person": person, "member": member}})
					}
				}
				apply(t, s, edits)
				ids, err := writeAs(s, buyer, Edit{Insert: "MEMBER", Row: map[string]any{"group": taco, "person": student, "member": "yes", "added_by": buyer}})
				if err != nil {
					t.Fatalf("a place for the child, still welcome: %v", err)
				}
				_, err = writeAs(s, parent,
					Edit{Insert: "PERSON", As: "g", Row: map[string]any{"source": "guest", "name_long_override": "Rowan Again"}},
					Edit{Set: ids[0], Cells: map[string]any{"person": "@g"}},
				)
				if forbidden(err) != refused || (err == nil) == refused {
					t.Errorf("reassigning it to an outside guest: %v", err)
				}
				if row, _ := s.Model().Table("MEMBER").Get(ids[0]); (row["person"] == student) != refused {
					t.Errorf("the place is now held by %s", row["person"])
				}
			})
		}
	}
}

func TestARefusalSpeaksToWhoeverIsKeptOff(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": parent, "member": "excluded"}}})
	for viewer, want := range map[string]string{
		parent:  "You are no longer on the guest list for Fondue Night, so you can't answer or take a place. Please contact the hosts.",
		student: "Rowan Ashdown is no longer on the guest list for Fondue Night, so they can't answer or take a place. Please contact the hosts.",
	} {
		_, err := writeAs(h.s, viewer, Edit{Insert: "MEMBER", Row: map[string]any{"group": h.group()["rsvp_yes"], "person": parent, "member": "yes", "added_by": viewer}})
		if !forbidden(err) || err.Error() != want {
			t.Errorf("%s was told %v", viewer, err)
		}
	}
}

func TestAHostOffTheirOwnGuestListStillRunsIt(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": staff, "member": "excluded"}}})
	add := map[string]any{"group": h.event, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", add); rec.Code != http.StatusOK {
		t.Errorf("a host off the list adding a guest answered %d %s", rec.Code, rec.Body)
	}
	if _, err := writeAs(h.s, staff, Edit{Insert: "MEMBER", Row: map[string]any{"group": h.group()["rsvp_yes"], "person": staff, "member": "yes", "added_by": staff}}); err != nil {
		t.Errorf("a host off the list answering Going: %v", err)
	}
}
