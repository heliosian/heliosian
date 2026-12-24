package db

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"heliosian/internal/access"
)

func writeAs(s *Store, viewer string, edits ...Edit) ([]string, error) {
	return Write(context.Background(), s, access.Actor{Email: "member@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: edits})
}

func forbidden(err error) bool {
	refusal, ok := err.(*access.Refusal)
	return ok && refusal.Status == http.StatusForbidden
}

func ownGroupEdits(viewer string, row map[string]any) []Edit {
	made := map[string]any{"managed_by": "@managers", "status": "open", "added_by": viewer}
	return []Edit{
		{Insert: "GROUP", As: "managers", Row: map[string]any{"kind": "group", "name": "Mine Managers", "status": "open", "added_by": viewer}},
		{Set: "@managers", Cells: map[string]any{"managed_by": "@managers"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@managers", "person": viewer, "member": "yes"}},
		{Insert: "GROUP", As: "mine", Row: mergeRow(made, row)},
	}
}

func TestNobodyTakesAnotherGroupsAddress(t *testing.T) {
	const parentsList = "grp00000000030"
	s := sample(t)
	apply(t, s, []Edit{{Insert: "ALIAS", Row: map[string]any{"alias": "bird-families", "target": parentsList}}})
	list := func(slug string) ([]string, error) {
		return writeAs(s, student, ownGroupEdits(student, map[string]any{"kind": "group", "name": "Mine", "slug": slug, "posting": "everyone", "replying": "everyone"})...)
	}
	for _, slug := range []string{"bird-families", "Bird-Families", " bird-families", "postmaster", "admin"} {
		if _, err := list(slug); !forbidden(err) {
			t.Errorf("a member made a list at %s: %v", slug, err)
		}
	}
	ids, err := list("mine")
	if err != nil {
		t.Fatalf("a member can't make a list at a free address: %v", err)
	}
	mine := ids[3]
	alias := func(name string) error {
		_, err := writeAs(s, student, Edit{Insert: "ALIAS", Row: map[string]any{"alias": name, "target": mine}})
		return err
	}
	for _, name := range []string{"hummingbirds-parents", "webmaster"} {
		if err := alias(name); !forbidden(err) {
			t.Errorf("a member gave their list the address %s: %v", name, err)
		}
	}
	if err := alias("mine-too"); err != nil {
		t.Errorf("a member can't give their list a free address: %v", err)
	}
	if _, err := writeAs(s, student, Edit{Set: mine, Cells: map[string]any{"slug": "bird-families"}}); !forbidden(err) {
		t.Errorf("a member moved their list to another list's address: %v", err)
	}
	apply(t, s, []Edit{{Set: parentsList, Cells: map[string]any{"slug": "hummingbird-homes"}}})
	if _, err := writeAs(s, student, Edit{Set: mine, Cells: map[string]any{"slug": "hummingbirds-parents"}}); !forbidden(err) {
		t.Errorf("a member moved their list to an address another list used to have: %v", err)
	}
	for _, address := range []string{"bird-families", "hummingbird-homes", "hummingbirds-parents"} {
		if got := s.Model().mailList(address)["id"]; got != parentsList {
			t.Errorf("mail to %s reaches %s, not its list", address, got)
		}
	}
	for _, slug := range []string{"renamed", "mine", "mine-too"} {
		if _, err := writeAs(s, student, Edit{Set: mine, Cells: map[string]any{"slug": slug}}); err != nil {
			t.Errorf("a list can't move to %s, an address of its own: %v", slug, err)
		}
	}
	if _, err := writeAs(s, student, ownGroupEdits(student, map[string]any{"kind": "group", "name": "Mine again", "slug": "renamed"})...); err != nil {
		t.Errorf("a member can't use their own list's old address for another list of theirs: %v", err)
	}
}

func TestSharedManagersAreKeptByWhoeverRunsAllTheyManage(t *testing.T) {
	const picnic, club, clubManagers = "grp00000000040", "grp00000020078", "grp00000020077"
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "GROUP", As: "admins", Row: map[string]any{"kind": "admins", "name": "When Admins", "status": "open"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@admins", "person": parent, "member": "yes"}},
		{Set: whenApp, Cells: map[string]any{"admins": "@admins"}},
		{Set: picnic, Cells: map[string]any{"managed_by": clubManagers}},
	})
	join := Edit{Insert: "MEMBER", Row: map[string]any{"group": clubManagers, "person": parent, "member": "yes"}}
	if _, err := writeAs(s, parent, join); !forbidden(err) || s.Model().runsGroup(club, parent) {
		t.Fatalf("a When admin joined managers who also run Garden Club: %v", err)
	}
	for _, row := range s.Model().Table("MEMBER").Referencing("group", clubManagers) {
		if _, err := writeAs(s, parent, Edit{Delete: row["id"]}); !forbidden(err) {
			t.Fatalf("a When admin took someone out of managers who also run Garden Club: %v", err)
		}
	}
	apply(t, s, []Edit{
		{Set: club, Cells: map[string]any{"managed_by": ""}},
		{Insert: "GROUP", As: "unsubscribed", Row: map[string]any{"kind": "group", "name": "Fall Picnic Unsubscribed", "status": "open", "managed_by": clubManagers}},
		{Set: picnic, Cells: map[string]any{"unsubscribed": "@unsubscribed"}},
	})
	if _, err := writeAs(s, parent, join); err != nil || !s.Model().runsGroup(picnic, parent) {
		t.Fatalf("a When admin can't join managers who run only their event: %v", err)
	}
}

func TestAnEventReachesTheCalendarOnlyThroughAnAdmin(t *testing.T) {
	const community, everyone = "grp00000000060", "grp00000000004"
	s := sample(t)
	event := func(viewer string, row map[string]any) ([]string, error) {
		return writeAs(s, viewer, ownGroupEdits(viewer, mergeRow(map[string]any{"kind": "event", "name": "Swap", "parent": community, "managed_by": "", "start": "2027-02-06 17:30"}, row))...)
	}
	set := func(viewer, id string, cells map[string]any) error {
		_, err := writeAs(s, viewer, Edit{Set: id, Cells: cells})
		return err
	}
	if _, err := event(parent, map[string]any{"listed": true}); !forbidden(err) {
		t.Fatalf("a member listed an invite-only event live, to show it to everyone after: %v", err)
	}
	ids, err := event(parent, map[string]any{"listed": false, "visible_to": everyone, "members_visible_to": everyone})
	if err != nil {
		t.Fatalf("a member can't add an unlisted event: %v", err)
	}
	mine := ids[3]
	if err := set(parent, mine, map[string]any{"managed_by": ids[0]}); err != nil {
		t.Fatal(err)
	}
	child := map[string]any{"kind": "event", "name": "Swap, week 2", "parent": mine, "status": "open", "added_by": parent, "visible_to": everyone, "members_visible_to": everyone, "start": "2027-02-13 17:30"}
	if _, err := writeAs(s, parent, Edit{Insert: "GROUP", Row: mergeRow(child, map[string]any{"listed": true})}); !forbidden(err) {
		t.Fatalf("a host listed an event under their unlisted one: %v", err)
	}
	if _, err := writeAs(s, parent,
		Edit{Insert: "GROUP", As: "heading", Row: map[string]any{"kind": "category", "name": "Weeks", "parent": mine, "status": "open", "added_by": parent, "visible_to": everyone}},
		Edit{Insert: "GROUP", Row: mergeRow(child, map[string]any{"parent": "@heading", "listed": true})},
	); !forbidden(err) {
		t.Fatalf("a host listed an event under a heading of their unlisted one: %v", err)
	}
	if err := set(parent, mine, map[string]any{"listed": true, "status": "pending"}); err != nil {
		t.Fatalf("a host can't ask for their event to go on the calendar: %v", err)
	}
	if err := set(staff, mine, map[string]any{"status": "closed"}); err != nil {
		t.Fatalf("an admin can't decline an event: %v", err)
	}
	if err := set(parent, mine, map[string]any{"status": "open"}); !forbidden(err) {
		t.Fatalf("a host opened an event an admin declined: %v", err)
	}
	if err := set(staff, mine, map[string]any{"status": "open"}); err != nil {
		t.Fatalf("an admin can't approve an event: %v", err)
	}
	if err := set(parent, mine, map[string]any{"name": "Toy Swap", "status": "done"}); err != nil {
		t.Errorf("a host can't change an event already on the calendar: %v", err)
	}
	if _, err := writeAs(s, parent, Edit{Insert: "GROUP", Row: mergeRow(child, map[string]any{"listed": true})}); err != nil {
		t.Errorf("a host can't add a week to an event already on the calendar: %v", err)
	}
}

func TestAHiddenGuestListKeepsItsOutsideGuests(t *testing.T) {
	const everyone, olive = "grp00000000004", `(from PERSON_EMAIL (where (= address "olive@example.net")))`
	s := sample(t)
	ids := apply(t, s, []Edit{
		{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Quiet Managers", "status": "open"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": staff, "member": "yes"}},
		{Insert: "GROUP", As: "event", Row: map[string]any{"kind": "event", "name": "Quiet", "status": "open", "visible_to": everyone, "managed_by": "@hosts"}},
		{Insert: "PERSON", As: "olive", Row: map[string]any{"source": "guest", "name_long_override": "Outside Olive"}},
		{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@olive", "address": "olive@example.net", "primary": true, "source": "guest"}},
		{Insert: "MEMBER", As: "place", Row: map[string]any{"group": "@event", "person": "@olive", "member": "yes"}},
	})
	event, guestID, place := ids[2], ids[3], ids[5]
	seen := func(viewer string) bool {
		t.Helper()
		return len(as(t, s, viewer, olive)) == 1
	}
	if _, err := writeAs(s, parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": event, "person": parent, "opened": "2026-09-24 16:00:05"}}); err != nil {
		t.Fatalf("a member can't mark their invitation opened: %v", err)
	}
	if seen(parent) {
		t.Error("opening an invitation shows the outside guests of a hidden list")
	}
	g, _ := s.Model().Table("GROUP").Get(event)
	apply(t, s, []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": g["rsvp_yes"], "person": guestID, "member": "yes"}},
		{Insert: "MEMBER", Row: map[string]any{"group": g["rsvp_yes"], "person": parent, "member": "yes"}},
	})
	if seen(parent) {
		t.Error("answering yes shows the outside guests of a hidden list")
	}
	for name, edit := range map[string]Edit{
		"whoever brought them":  {Set: place, Cells: map[string]any{"guest_of": parent}},
		"whoever sees the list": {Set: event, Cells: map[string]any{"members_visible_to": everyone}},
	} {
		undo := map[string]any{}
		for column := range edit.Cells {
			undo[column] = ""
		}
		apply(t, s, []Edit{edit})
		if !seen(parent) {
			t.Errorf("%s can't see an outside guest", name)
		}
		apply(t, s, []Edit{{Set: edit.Set, Cells: undo}})
	}
	apply(t, s, []Edit{{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": guestID, "group": event, "amount": "20", "added": "2026-09-24 16:00:05"}}})
	if !seen(parent) {
		t.Error("whoever pays for an outside guest's place can't see who it is")
	}
	if !seen(staff) {
		t.Error("a host can't see their outside guest")
	}
}

func TestCancellingOrDecliningIsNoWayRoundApproval(t *testing.T) {
	const everyone, community, celebration, night = "grp00000000004", "grp00000000060", "grp00000000520", "grp00000000512"
	for _, c := range []struct {
		name, kind, under, heading, later string
	}{
		{name: "an event", kind: "event", under: community},
		{name: "a party", kind: "party", under: celebration},
		{name: "a party once the celebration takes no more", kind: "party", under: celebration, later: "managers"},
		{name: "a party filed under a heading", kind: "party", under: celebration, heading: "Suppers"},
		{name: "an activity", kind: "activity", under: night},
		{name: "an activity once the one above takes no more", kind: "activity", under: night, later: "managers"},
		{name: "an activity filed under a heading", kind: "activity", under: night, heading: "Booths"},
		{name: "an event suggested under another", kind: "event", under: "picnic"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newInviteHarness(t)
			apply(t, h.s, []Edit{{Delete: memberRow(t, h.s, "grp00000000513", parent)}})
			under := c.under
			if under == "picnic" {
				under = h.setup([]Edit{{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Fair", "parent": community, "status": "open", "listed": true, "visible_to": everyone}}})[0]
			}
			h.setup([]Edit{{Set: under, Cells: map[string]any{"adding": "approval"}}})
			alone := under == community
			waiting := func(listed bool) string {
				t.Helper()
				id := h.setup([]Edit{
					{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Swap Managers", "status": "open"}},
					{Set: "@hosts", Cells: map[string]any{"managed_by": "@hosts"}},
					{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": parent, "member": "yes"}},
					{Insert: "GROUP", Row: map[string]any{"kind": c.kind, "name": "Swap", "parent": under, "status": "pending", "listed": listed, "join": "direct", "visible_to": everyone, "added_by": parent, "managed_by": "@hosts", "start": "2027-02-06 17:30"}},
				})[3]
				if c.heading != "" {
					heading := h.setup([]Edit{{Insert: "GROUP", Row: map[string]any{"kind": "category", "name": c.heading, "parent": under, "status": "open", "visible_to": everyone}}})[0]
					h.setup([]Edit{{Set: id, Cells: map[string]any{"parent": heading}}})
				}
				return id
			}
			set := func(id string, cells map[string]any) error {
				_, err := writeAs(h.s, parent, Edit{Set: id, Cells: cells})
				return err
			}
			seen := func(id string) bool {
				return len(as(t, h.s, student, `(from GROUP (where (= id "`+id+`")))`)) > 0
			}
			live := func(id string) bool {
				g, _ := h.s.Model().Table("GROUP").Get(id)
				return g["status"] == "open" && (!alone || g["listed"] == "Yes")
			}
			for _, listed := range []bool{true, false} {
				cancelled := waiting(listed)
				if err := set(cancelled, map[string]any{"status": "open"}); live(cancelled) {
					t.Fatalf("a host opened it while it waited: %v", err)
				}
				if alone && !listed {
					continue
				}
				if c.later != "" {
					h.setup([]Edit{{Set: under, Cells: map[string]any{"adding": c.later}}})
				}
				if rec := h.do(rowan, http.MethodPost, "/api/do/guest-mail", guestMailAsk{Group: cancelled, Kind: "cancel"}); rec.Code != http.StatusOK {
					t.Fatalf("a host can't cancel it while it waits: %d %s", rec.Code, rec.Body)
				}
				if g, _ := h.s.Model().Table("GROUP").Get(cancelled); onCalendar(g) {
					t.Error("cancelling it while it waits puts it on the calendar")
				}
				if !alone {
					if seen(cancelled) {
						t.Error("cancelling it while it waits shows it to everyone")
					}
					if _, err := writeAs(h.s, student, Edit{Insert: "MEMBER", Row: map[string]any{"group": cancelled, "person": student, "member": "yes", "added_by": student}}); !forbidden(err) {
						t.Errorf("someone joined what was cancelled while it waited: %v", err)
					}
					for _, to := range []string{everyone, cancelled} {
						if err := set(cancelled, map[string]any{"visible_to": to}); !forbidden(err) {
							t.Errorf("a host showed what they cancelled while it waited to %s: %v", to, err)
						}
					}
					if g, _ := h.s.Model().Table("GROUP").Get(cancelled); !slices.Contains(h.s.Model().hostsOf(g), parent) || len(as(t, h.s, parent, `(from GROUP (where (= id "`+cancelled+`")))`)) != 1 {
						t.Error("a host can't see what they cancelled")
					}
				}
				if err := set(cancelled, map[string]any{"status": "open"}); live(cancelled) {
					t.Errorf("a host cancelled it while it waited, then opened it: %v", err)
				}
				if err := set(cancelled, map[string]any{"status": "done"}); !alone && !forbidden(err) {
					t.Errorf("a host cancelled it while it waited, then said it happened: %v", err)
				}
				if err := set(cancelled, map[string]any{"listed": true}); alone && !forbidden(err) {
					t.Errorf("a host listed an event they cancelled while it waited: %v", err)
				}
			}
			if c.kind != "event" {
				moved := waiting(true)
				g, _ := h.s.Model().Table("GROUP").Get(moved)
				mine := h.setup([]Edit{{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Mine", "parent": community, "status": "open", "managed_by": g["managed_by"]}}})[0]
				if err := set(moved, map[string]any{"parent": mine}); !forbidden(err) {
					t.Errorf("a host moved it under their own event to approve it there: %v", err)
				}
			}
			declined := waiting(true)
			h.setup([]Edit{{Set: declined, Cells: map[string]any{"status": "closed"}}})
			if err := set(declined, map[string]any{"status": "open"}); !forbidden(err) {
				t.Errorf("a host opened it once declined: %v", err)
			}
			approved := waiting(true)
			h.setup([]Edit{{Set: approved, Cells: map[string]any{"status": "open"}}})
			for _, status := range []string{"done", "open", "closed"} {
				if err := set(approved, map[string]any{"status": status}); err != nil {
					t.Errorf("a host can't make it %s once approved: %v", status, err)
				}
			}
			if alone {
				if err := set(approved, map[string]any{"status": "open", "listed": false}); err != nil {
					t.Errorf("a host can't open their own event again off the calendar: %v", err)
				}
			}
		})
	}
}

func TestAListsManagersOpenItAgain(t *testing.T) {
	s := sample(t)
	ids, err := writeAs(s, parent, ownGroupEdits(parent, map[string]any{"kind": "group", "name": "Mine", "slug": "mine"})...)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"closed", "open"} {
		if _, err := writeAs(s, parent, Edit{Set: ids[3], Cells: map[string]any{"status": status}}); err != nil {
			t.Errorf("a list's manager can't make it %s: %v", status, err)
		}
	}
}

func TestACancelledPartyStaysShownAsItWas(t *testing.T) {
	const everyone = "grp00000000004"
	h := newInviteHarness(t)
	party := h.setup([]Edit{
		{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Swap Managers", "status": "open"}},
		{Set: "@hosts", Cells: map[string]any{"managed_by": "@hosts"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": parent, "member": "yes"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "party", "name": "Swap", "parent": "grp00000000520", "status": "open", "listed": true, "visible_to": everyone, "managed_by": "@hosts", "start": "2027-02-06 17:30"}},
	})[3]
	if rec := h.do(rowan, http.MethodPost, "/api/do/guest-mail", guestMailAsk{Group: party, Kind: "cancel"}); rec.Code != http.StatusOK {
		t.Fatalf("a host can't cancel an approved party: %d %s", rec.Code, rec.Body)
	}
	if g, _ := h.s.Model().Table("GROUP").Get(party); g["status"] != "cancelled" || g["listed"] != "Yes" || g["visible_to"] != everyone {
		t.Errorf("cancelling an approved party left it %s, listed %q, shown to %q", g["status"], g["listed"], g["visible_to"])
	}
}
