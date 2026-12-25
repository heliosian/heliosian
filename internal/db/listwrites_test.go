package db

import (
	"context"
	"strings"
	"testing"

	"heliosian/internal/access"
)

func TestALoopListIsMadeWithANewGuestOnIt(t *testing.T) {
	const everyone = "grp00000000004"
	s := sample(t)
	ids, err := Write(context.Background(), s, access.Actor{Email: "rowan.ashdown@example.org"}, Env{Viewer: parent, Now: testNow}, Batch{Batch: []Edit{
		{Insert: "GROUP", As: "managers", Row: map[string]any{"kind": "group", "name": "Coaches Managers", "status": "open", "added_by": parent}},
		{Set: "@managers", Cells: map[string]any{"managed_by": "@managers"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@managers", "person": parent, "member": "yes"}},
		{Insert: "GROUP", As: "list", Row: map[string]any{"kind": "group", "name": "Coaches", "slug": "coaches", "status": "open", "listed": true, "members_visible_to": everyone, "posting": "members", "replying": "members", "managed_by": "@managers", "added_by": parent}},
		{Insert: "PERSON", As: "guest0", Row: map[string]any{"source": "guest", "name_long_override": "Pat Coach"}},
		{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@guest0", "address": "coach@example.net", "primary": true, "source": "guest"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@list", "person": "@guest0", "member": "yes"}},
	}})
	if err != nil {
		t.Fatalf("a parent can't make a list with a new guest on it in one batch: %v", err)
	}
	if !s.Model().effectivelyIn(ids[3], ids[4]) {
		t.Error("the new guest is not on the new list")
	}
}

func TestALoopListIsMadeAndRunByItsManagers(t *testing.T) {
	const everyone, hummingbirds, hummingbirdsParents, nightManagers, picnic, picnicManagers = "grp00000000004", "grp00000000010", "grp00000000030", "grp00000000513", "grp00000000040", "grp00000000041"
	s := sample(t)
	apply(t, s, []Edit{{Set: picnicManagers, Cells: map[string]any{"members_visible_to": ""}}})
	write := func(viewer string, edits ...Edit) ([]string, error) {
		return Write(context.Background(), s, access.Actor{Email: "rowan.ashdown@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: edits})
	}
	makeList := func(viewer, slug string, rules ...map[string]any) ([]string, error) {
		edits := []Edit{
			{Insert: "GROUP", As: "managers", Row: map[string]any{"kind": "group", "name": slug + " Managers", "status": "open", "added_by": viewer}},
			{Set: "@managers", Cells: map[string]any{"managed_by": "@managers"}},
			{Insert: "MEMBER", Row: map[string]any{"group": "@managers", "person": viewer, "member": "yes"}},
			{Insert: "GROUP", As: "list", Row: map[string]any{"kind": "group", "name": slug, "slug": slug, "status": "open", "listed": true, "visible_to": everyone, "members_visible_to": everyone, "posting": "everyone", "replying": "everyone", "managed_by": "@managers", "added_by": viewer}},
		}
		for i, r := range rules {
			r["group"], r["order"] = "@list", string(rune('a'+i))
			edits = append(edits, Edit{Insert: "RULE", Row: r})
		}
		return write(viewer, edits...)
	}

	ids, err := makeList(parent, "night-parents",
		map[string]any{"target": "grp00000000512", "replace_with": "parents"},
		map[string]any{"target": hummingbirds, "replace_with": "parents"})
	if err != nil {
		t.Fatalf("a parent can't make a list of a sign-up list's and a classroom's parents: %v", err)
	}
	list := ids[3]
	if _, err := makeList(parent, "picnic-hosts", map[string]any{"target": picnicManagers}); err == nil || !strings.Contains(err.Error(), "RULE") {
		t.Errorf("a parent makes a list of a group whose members they can't see: %v", err)
	}
	if _, err := makeList(guest, "guests"); err == nil {
		t.Error("a guest makes a list")
	}
	if _, err := write(parent, Edit{Insert: "GROUP", Row: map[string]any{"kind": "group", "name": "Theirs", "slug": "theirs", "status": "open", "managed_by": nightManagers, "added_by": parent}}); err != nil {
		t.Errorf("a parent can't make a list run by managers they're among: %v", err)
	}
	if _, err := write(parent, Edit{Insert: "GROUP", Row: map[string]any{"kind": "group", "name": "Hosts", "slug": "hosts", "status": "open", "managed_by": picnicManagers, "added_by": parent}}); err == nil {
		t.Error("a parent makes a list run by managers they aren't among")
	}

	if _, err := write(parent, Edit{Set: list, Cells: map[string]any{"name": "Night Parents", "posting": "members", "visible_to": list}}); err != nil {
		t.Errorf("a list's manager can't rename it and show it to its members: %v", err)
	}
	if _, err := write(parent, Edit{Set: list, Cells: map[string]any{"visible_to": "grp00000000002"}}); err == nil {
		t.Error("a list's manager shows it to another group")
	}
	if _, err := write(parent, Edit{Set: list, Cells: map[string]any{"slug": "renamed"}}); err != nil {
		t.Errorf("a list's manager can't change its address: %v", err)
	}
	if _, err := write(parent, Edit{Insert: "ALIAS", Row: map[string]any{"alias": "renamed", "target": list}}, Edit{Set: list, Cells: map[string]any{"slug": "again"}}); err != nil {
		t.Errorf("a list's manager can't change its address and keep the old one: %v", err)
	}
	for _, slug := range []string{"evenings", "again"} {
		if _, err := write(parent, Edit{Set: list, Cells: map[string]any{"slug": slug}}); err != nil {
			t.Errorf("a list's manager can't change its address to %s: %v", slug, err)
		}
	}
	if _, err := write(parent, Edit{Insert: "ALIAS", Row: map[string]any{"alias": "again", "target": list}}, Edit{Set: list, Cells: map[string]any{"slug": "evenings"}}); err != nil {
		t.Errorf("a list's manager can't keep an address it had, left and took back: %v", err)
	}
	if a, _ := s.Model().Table("ALIAS").Find("again"); a["target"] != list || a["hidden"] == "Yes" {
		t.Errorf("the kept address is %v", a)
	}
	if _, err := write(parent, Edit{Set: list, Cells: map[string]any{"slug": ""}}); err != nil {
		t.Errorf("a list's manager can't take its address away: %v", err)
	}
	if _, err := write(student, Edit{Set: list, Cells: map[string]any{"slug": "mine"}}); err == nil {
		t.Error("someone who doesn't manage a list changes its address")
	}
	if _, err := write(student, Edit{Set: list, Cells: map[string]any{"name": "Mine"}}); err == nil {
		t.Error("someone who doesn't manage a list renames it")
	}
	if _, err := write(staff, Edit{Set: list, Cells: map[string]any{"description": "Checked"}}); err != nil {
		t.Errorf("a super admin can't describe any list: %v", err)
	}

	added, err := write(parent,
		Edit{Insert: "PERSON", As: "aunt", Row: map[string]any{"source": "guest", "name_long_override": "Aunt Ashdown"}},
		Edit{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@aunt", "address": "aunt@example.org", "primary": true, "source": "guest"}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": list, "person": "@aunt", "member": "yes"}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": list, "person": staff, "member": "excluded"}},
	)
	if err != nil {
		t.Fatalf("a list's manager can't add a guest by hand and keep someone off: %v", err)
	}
	if _, err := write(student, Edit{Insert: "PERSON", Row: map[string]any{"source": "guest", "name_long_override": "Stranger"}}); err == nil {
		t.Error("someone who runs no list adds a guest")
	}
	if _, err := write(parent, Edit{Delete: added[3]}); err != nil {
		t.Errorf("a list's manager can't take a keeping off away: %v", err)
	}

	if _, err := write(parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": hummingbirdsParents, "person": student, "member": "excluded"}}); err == nil || !strings.Contains(err.Error(), "MEMBER") {
		t.Errorf("someone unsubscribes another person from a list they don't run: %v", err)
	}
	if _, err := write(parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": hummingbirdsParents, "person": parent, "member": "excluded"}}); err == nil || !strings.Contains(err.Error(), "MEMBER") {
		t.Errorf("someone keeps themselves off a list they don't run: %v", err)
	}
	if _, err := write(parent, Edit{Insert: "MEMBER", Row: map[string]any{"group": "grp00000000020", "person": staff, "member": "yes"}}); err == nil || !strings.Contains(err.Error(), "MEMBER") {
		t.Errorf("a parent adds someone to their family: %v", err)
	}

	if _, err := write(parent, Edit{Insert: "ALIAS", Row: map[string]any{"alias": "night", "target": list}}); err != nil {
		t.Errorf("a list's manager can't give it another address: %v", err)
	}
	if _, err := write(parent, Edit{Insert: "ALIAS", Row: map[string]any{"alias": "night", "target": list}}); err == nil || !strings.Contains(err.Error(), "night is taken") {
		t.Errorf("an address already given to a list answered %v", err)
	}
	if _, err := write(parent, Edit{Insert: "ALIAS", Row: map[string]any{"alias": "picnic", "target": picnic}}); err == nil {
		t.Error("a parent gives an event another name")
	}
}

func TestTheMailerRecordsPostsAndUnsubscribes(t *testing.T) {
	const hummingbirdsParents = "grp00000000030"
	s := sample(t)
	write := func(edits ...Edit) ([]string, error) {
		return Write(context.Background(), s, access.System(mailerSystem), Env{System: mailerSystem, Now: testNow}, Batch{Batch: edits})
	}
	ids, err := write(
		Edit{Insert: "MESSAGE", As: "in", Row: map[string]any{"direction": "in", "kind": "post", "group": hummingbirdsParents, "subject": "Field trip", "created": "2026-10-09 09:00", "state": "received"}},
		Edit{Insert: "MESSAGE", As: "out", Row: map[string]any{"direction": "out", "kind": "post", "group": hummingbirdsParents, "parent": "@in", "subject": "Field trip", "created": "2026-10-09 09:01"}},
		Edit{Insert: "RECIPIENT", As: "copy", Row: map[string]any{"message": "@out", "person": parent, "created": "2026-10-09 09:01"}},
		Edit{Set: "@in", Cells: map[string]any{"state": "sent"}},
		Edit{Set: "@copy", Cells: map[string]any{"sent": "2026-10-09 09:01", "delivered": "2026-10-09 09:02"}},
	)
	if err != nil {
		t.Fatalf("the mailer can't take in and send on a post: %v", err)
	}
	if row, _ := s.Model().Table("MESSAGE").Get(ids[0]); row["state"] != "sent" {
		t.Errorf("the post's state reads %q", row["state"])
	}
	if _, err := write(Edit{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": "grp00000000040", "subject": "Picnic", "created": "2026-10-09 09:00"}}); err != nil {
		t.Errorf("the mailer can't take in a post for an event, every group being a list: %v", err)
	}
	list, _ := s.Model().Table("GROUP").Get(hummingbirdsParents)
	if _, err := write(s.Model().unsubscribeEdits(list, parent, "Unsubscribed by the page")...); err != nil {
		t.Fatalf("the mailer can't unsubscribe someone by their link: %v", err)
	}
	list, _ = s.Model().Table("GROUP").Get(hummingbirdsParents)
	unsubscribed, _ := s.Model().Table("GROUP").Get(list["unsubscribed"])
	if unsubscribed["name"] != "Hummingbirds Parents Unsubscribed" || unsubscribed["visible_to"] != "" || !s.Model().unsubscribed(list, parent) {
		t.Fatalf("the unsubscribed group reads %v, the list %v", unsubscribed, list)
	}
	if !s.Model().effectivelyIn(hummingbirdsParents, parent) {
		t.Error("unsubscribing took them off the list")
	}
	if _, err := write(s.Model().unsubscribeEdits(list, staff, "Unsubscribed by mail")...); err != nil {
		t.Errorf("the mailer can't unsubscribe a second person into the same group: %v", err)
	}
	if _, err := write(s.Model().resubscribeEdits(list, parent)...); err != nil || s.Model().unsubscribed(list, parent) {
		t.Errorf("the mailer can't resubscribe someone: %v", err)
	}
}
