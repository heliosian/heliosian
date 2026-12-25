package db

import (
	"testing"
	"time"

	"heliosian/internal/access"
)

func TestAMemberCannotPutTheirOwnCelebrationOnTheFrontPage(t *testing.T) {
	const everyone, spring = "grp00000000004", "grp00000000520"
	s := sample(t)
	heading := apply(t, s, []Edit{
		{Set: spring, Cells: map[string]any{"adding": "approval"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "category", "parent": spring, "name": "For Everyone", "status": "open", "adding": "approval", "visible_to": everyone, "members_visible_to": everyone}},
	})[1]
	was := s.Model().celebrationAt("/")["id"]
	suggest := func(kind, under string) error {
		_, err := writeAs(s, parent, Edit{Insert: "GROUP", Row: map[string]any{"kind": kind, "parent": under, "name": "Mine", "status": "pending", "start": "2030-01-01 10:00", "visible_to": everyone, "members_visible_to": everyone, "added_by": parent}})
		return err
	}
	for _, under := range []string{spring, heading} {
		if err := suggest("celebration", under); !forbidden(err) {
			t.Errorf("a member added a celebration under %s: %v", under, err)
		}
		if err := suggest("party", under); err != nil {
			t.Errorf("a member can't suggest a party under %s: %v", under, err)
		}
	}
	if now := s.Model().celebrationAt("/")["id"]; now != was {
		t.Errorf("Celebrate's front page went from %s to %s", was, now)
	}
}

func TestOnlyHostsSellAtAnEventThatTakesAdditions(t *testing.T) {
	const everyone = "grp00000000004"
	h := newInviteHarness(t)
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"adding": "anyone"}}})
	add := func(viewer, kind string) error {
		_, err := writeAs(h.s, viewer, Edit{Insert: "GROUP", Row: map[string]any{"kind": kind, "parent": h.event, "name": "Free", "status": "open", "added_by": viewer, "visible_to": everyone, "members_visible_to": everyone}})
		return err
	}
	for _, kind := range []string{"ticket", "item"} {
		if err := add(parent, kind); !forbidden(err) {
			t.Errorf("a guest put a free %s on sale at someone else's event: %v", kind, err)
		}
		if err := add(staff, kind); err != nil {
			t.Errorf("a host can't put a %s on sale: %v", kind, err)
		}
	}
	if err := add(parent, "event"); err != nil {
		t.Errorf("a guest can't add an event under one that takes them: %v", err)
	}
}

func TestTheServersClockSaysWhenSomeoneJoinedAWaitlist(t *testing.T) {
	const everyone, taco = "grp00000000004", "grp00000000521"
	s := sample(t)
	waitlist := apply(t, s, []Edit{
		{Insert: "GROUP", As: "waitlist", Row: map[string]any{"kind": "group", "name": "Taco Night Waitlist", "status": "open", "parent": taco, "join": "direct", "visible_to": everyone, "members_visible_to": everyone}},
		{Set: taco, Cells: map[string]any{"waitlist": "@waitlist"}},
	})[0]
	for _, added := range []string{"2020-01-01 09:00:00", ""} {
		ids, err := writeAs(s, parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": waitlist, "person": parent, "member": "yes", "added_by": parent, "added": added}})
		if err != nil {
			t.Fatal(err)
		}
		if row, _ := s.Model().Table("MEMBER").Get(ids[0]); row["added"] != stamp(testNow) {
			t.Errorf("joining with added %q was kept as %q, not %q", added, row["added"], stamp(testNow))
		}
		apply(t, s, []Edit{{Delete: ids[0]}})
	}
	written := apply(t, s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": waitlist, "person": parent, "member": "yes", "added": "2020-01-01 09:00:00"}}})[0]
	if row, _ := s.Model().Table("MEMBER").Get(written); row["added"] != "2020-01-01 09:00:00" {
		t.Errorf("the server's own write was moved to %q", row["added"])
	}
}

func TestTheServersClockSaysWhenAPersonAddsARow(t *testing.T) {
	s := sample(t)
	added := func(env Env, given string) string {
		row := map[string]any{"kind": "group", "name": "Chess", "status": "open", "added_by": env.Viewer}
		if given != "" {
			row["added"] = given
		}
		env.Now = testNow
		ids, err := Write(t.Context(), s, access.Actor{Email: "member@example.org"}, env, Batch{Batch: []Edit{{Insert: "GROUP", Row: row}}})
		if err != nil {
			t.Fatal(err)
		}
		made, _ := s.Model().Table("GROUP").Get(ids[0])
		return made["added"]
	}
	const long = "2020-01-01"
	today := testNow.In(School).Format("2006-01-02")
	super := s.Model().membersOf(s.Model().slugGroup("super-admins"))[0]
	for _, c := range []struct {
		what, given, want string
		env               Env
	}{
		{"a member's row with no time", "", today, Env{Viewer: parent}},
		{"a member's row with a time of its own", long, today, Env{Viewer: parent}},
		{"a super admin's row with no time", "", today, Env{Viewer: super}},
		{"a super admin's row with a time of its own", long, long, Env{Viewer: super}},
		{"an import's row with no time", "", "", Env{Viewer: super, Mode: "import"}},
	} {
		if got := added(c.env, c.given); got != c.want {
			t.Errorf("%s was added %q, not %q", c.what, got, c.want)
		}
	}
}

func TestSomeoneAddedInTheFutureIsInvitedOnce(t *testing.T) {
	const later = "2099-01-01 09:00:00"
	row := func(h *inviteHarness) map[string]any {
		return map[string]any{"group": h.event, "person": parent, "member": "yes", "added_by": staff, "added": later}
	}
	for name, add := range map[string]func(*inviteHarness) error{
		"by a host": func(h *inviteHarness) error {
			_, err := writeAs(h.s, staff, Edit{Insert: "MEMBER", Row: row(h)})
			return err
		},
		"in the sheet": func(h *inviteHarness) error {
			h.setup([]Edit{{Insert: "MEMBER", Row: row(h)}})
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newInviteHarness(t)
			h.setup([]Edit{{Set: h.event, Cells: map[string]any{"auto_invite": true}}})
			if err := add(h); err != nil {
				t.Fatal(err)
			}
			h.mailTo(rowan, "You're invited")
			time.Sleep(200 * time.Millisecond)
			if n := h.mailCount(rowan, "You're invited"); n != 1 {
				t.Errorf("invited %d times, want once", n)
			}
		})
	}
}

func TestNobodyRecordsAnAnswerAsSomeoneElses(t *testing.T) {
	h := newInviteHarness(t)
	answer := func(by string) error {
		_, err := writeAs(h.s, parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": h.group()["rsvp_yes"], "person": parent, "member": "yes", "added_by": by}})
		return err
	}
	if err := answer(staff); !forbidden(err) {
		t.Errorf("a member recorded their answer as given by someone else: %v", err)
	}
	if err := answer(parent); err != nil {
		t.Errorf("a member can't answer as themselves: %v", err)
	}
}

func TestAVisitorTheHostsKeptOffTakesNoTicket(t *testing.T) {
	const taco = "grp00000000521"
	for state, refused := range map[string]bool{"excluded": true, "cancelled": false} {
		t.Run(state, func(t *testing.T) {
			s := sample(t)
			guest := apply(t, s, guestPersonEdits("guest", "Pat Outside", "pat@example.net", false))[0]
			apply(t, s, []Edit{
				{Set: taco, Cells: map[string]any{"join": "direct"}},
				{Insert: "MEMBER", Row: map[string]any{"group": taco, "person": guest, "member": state}},
			})
			p := &PartyPages{s: s, limits: newVisitorLimits(visitorPerAddress), payKey: testPayKey}
			_, err := p.takeTickets(t.Context(), visitorOrder{Party: taco, Name: "Pat Outside", People: []string{"Pat Outside"}}, "pat@example.net", testNow)
			row, _ := s.Model().Table("MEMBER").Find(taco, guest)
			if forbidden(err) != refused || (err == nil) == refused || (row["member"] == "yes") == refused {
				t.Errorf("a visitor whose place is %s asked for a ticket: %v, now %s", state, err, row["member"])
			}
		})
	}
}

func TestASchoolMemberTheHostsKeptOffTakesNoTicketSignedOut(t *testing.T) {
	const taco = "grp00000000521"
	for state, refused := range map[string]bool{"excluded": true, "cancelled": false} {
		for _, address := range []string{rowan, "jordan.whitfield@heliosschool.org", "jordan.whitfield+party@heliosschool.org"} {
			t.Run(state+"/"+address, func(t *testing.T) {
				s := sample(t)
				place, _ := s.Model().Table("MEMBER").Find(taco, parent)
				kept := place["id"]
				apply(t, s, []Edit{
					{Set: taco, Cells: map[string]any{"join": "direct", "price": "25"}},
					{Set: kept, Cells: map[string]any{"member": state}},
				})
				people := s.Model().Table("PERSON").Len()
				p := &PartyPages{s: s, limits: newVisitorLimits(visitorPerAddress), payKey: testPayKey}
				taken, err := p.takeTickets(t.Context(), visitorOrder{Party: taco, Name: "Rowan", People: []string{"Rowan"}}, address, testNow)
				if forbidden(err) != refused || (err == nil) == refused || (taken.Pay == "") != refused {
					t.Fatalf("a member whose place is %s asked for a ticket signed out: %v, pay link %q", state, err, taken.Pay)
				}
				m := s.Model()
				if row, _ := m.Table("MEMBER").Get(kept); row["member"] != state {
					t.Errorf("the member's own place went from %s to %s", state, row["member"])
				}
				if refused {
					if n := m.Table("PERSON").Len(); n != people {
						t.Errorf("a refused order left %d people, not %d", n, people)
					}
					return
				}
				for _, bill := range m.Table("PAYMENT").Referencing("group", taco) {
					buyer, _ := m.Table("PERSON").Get(bill["person"])
					if buyer["source"] != "guest" {
						t.Errorf("typing a member's address made %s the buyer", bill["person"])
					}
				}
			})
		}
	}
}
