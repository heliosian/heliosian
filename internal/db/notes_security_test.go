package db

import (
	"fmt"
	"testing"
)

func TestANoteToAPartysHostsIsReadByThemAndTheFamilyAlone(t *testing.T) {
	const everyone, bystander, words = "grp00000000004", "per00000020020", "Avery can't have peanuts"
	s, write := celebrateSample(t)
	waitlist := tacoWaitlist(t, s, "2")
	made, err := write(parent,
		Edit{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": avery, "group": tacoNight, "amount": "40"}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": tacoNight, "person": avery, "member": "yes", "added_by": parent, "guest_of": parent, "note": words}},
		Edit{Insert: "PERSON", As: "g", Row: map[string]any{"source": "guest", "name_long_override": "Robin Guest"}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": waitlist, "person": "@g", "member": "yes", "added_by": parent, "guest_of": parent, "note": words}},
	)
	if err != nil {
		t.Fatal(err)
	}
	volunteer := apply(t, s, []Edit{
		{Insert: "GROUP", As: "role", Row: map[string]any{"kind": "activity", "name": "Snacks", "parent": "grp00000000512", "status": "open", "visible_to": everyone, "members_visible_to": everyone}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@role", "person": parent, "member": "yes", "note": words}},
	})[1]
	for place, id := range map[string]string{"a ticket": made[1], "a place on the waitlist": made[3]} {
		row := fmt.Sprintf(`(from MEMBER (where (= id %q)))`, id)
		if len(as(t, s, bystander, row)) != 1 {
			t.Errorf("someone else can't see %s, whose note this is about", place)
		}
		if got := cellAs(t, s, bystander, row, "note"); got != "" {
			t.Errorf("someone else reads the note on %s: %q", place, got)
		}
		if n := len(as(t, s, bystander, fmt.Sprintf(`(from MEMBER (where (= id %q) (contains note "peanuts")))`, id))); n != 0 {
			t.Errorf("someone else can search the note on %s", place)
		}
		for who, viewer := range map[string]string{"whoever wrote it": parent, "their household": student, "a host": staff} {
			if got := cellAs(t, s, viewer, row, "note"); got != words {
				t.Errorf("%s reads the note on %s as %q", who, place, got)
			}
		}
	}
	if got := cellAs(t, s, bystander, fmt.Sprintf(`(from MEMBER (where (= id %q)))`, volunteer), "note"); got != words {
		t.Errorf("a volunteer's note, for everyone who sees the sign-ups, reads %q", got)
	}
}
