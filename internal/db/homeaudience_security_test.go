package db

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestHomeAudiencesCannotGrantManagementOfOtherGroups(t *testing.T) {
	for _, binding := range []struct {
		name, id string
	}{
		{"widget", "wdg00000000008"},
		{"app", "app00000000001"},
		{"link", "grp00000000550"},
	} {
		for _, action := range []string{"add member", "remove member", "add rule", "remove rule", "unmanaged managers"} {
			t.Run(binding.name+"/"+action, func(t *testing.T) {
				s := sample(t)
				const managers = "grp00000000041"
				made := apply(t, s, []Edit{
					{Insert: "MEMBER", Row: map[string]any{"group": "grp00000000015", "person": parent, "member": "yes"}},
					{Insert: "RULE", Row: map[string]any{"group": managers, "order": "a", "person": staff}},
				})
				if action == "unmanaged managers" {
					apply(t, s, []Edit{{Set: managers, Cells: map[string]any{"managed_by": ""}}})
				}
				if s.Model().runsGroup("grp00000000040", parent) {
					t.Fatal("the Home admin already manages Fall Picnic")
				}
				edit := Edit{Insert: "MEMBER", Row: map[string]any{"group": managers, "person": parent, "member": "yes"}}
				switch action {
				case "remove member":
					members := s.Model().Table("MEMBER").Referencing("group", managers)
					if len(members) == 0 {
						t.Fatal("the picnic has no managers")
					}
					edit = Edit{Delete: members[0]["id"]}
				case "add rule":
					edit = Edit{Insert: "RULE", Row: map[string]any{"group": managers, "order": "z", "target": "grp00000000004"}}
				case "remove rule":
					edit = Edit{Delete: made[1]}
				}
				payload, err := json.Marshal(Batch{Batch: []Edit{
					{Set: binding.id, Cells: map[string]any{"visible_to": managers}},
					edit,
				}})
				if err != nil {
					t.Fatal(err)
				}
				rec := send(t, s, http.MethodPost, "application/json", "rowan.ashdown@example.org", string(payload))
				if rec.Code != http.StatusForbidden {
					t.Fatalf("a Home admin borrowing Picnic Managers got %d: %s; manages picnic: %v", rec.Code, rec.Body, s.Model().runsGroup("grp00000000040", parent))
				}
				if s.Model().runsGroup("grp00000000040", parent) {
					t.Fatal("the refused write granted management of Fall Picnic")
				}
			})
		}
	}
}

func TestHomeAudiencesCannotEditAnotherGroupsUnmanagedChildren(t *testing.T) {
	s := sample(t)
	made := apply(t, s, []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": "grp00000000015", "person": parent, "member": "yes"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "group", "name": "Picnic helpers", "status": "open", "parent": "grp00000000040"}},
	})
	payload, err := json.Marshal(Batch{Batch: []Edit{
		{Set: "wdg00000000008", Cells: map[string]any{"visible_to": made[1]}},
		{Insert: "MEMBER", Row: map[string]any{"group": made[1], "person": parent, "member": "yes"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := send(t, s, http.MethodPost, "application/json", "rowan.ashdown@example.org", string(payload))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a Home admin editing a child of another app's group got %d: %s", rec.Code, rec.Body)
	}
}

func TestHomeAudiencesNameOnlyGroupsWhoseMembersTheAdminSees(t *testing.T) {
	const homeAdmins, picnicManagers = "grp00000000015", "grp00000000041"
	s := sample(t)
	everyone := s.Model().slugGroup("everyone")
	made := apply(t, s, []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": homeAdmins, "person": parent, "member": "yes"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Surprise", "status": "open", "start": "2027-05-01 10:00", "managed_by": picnicManagers, "posting": "none", "replying": "none"}},
		{Insert: "GROUP", As: "audience", Row: map[string]any{"kind": "group", "name": "Widget Viewers", "status": "open", "posting": "none", "replying": "none"}},
		{Set: "wdg00000000008", Cells: map[string]any{"visible_to": "@audience"}},
	})
	secret, audience := made[1], made[2]
	classroom, ok := s.Model().Table("GROUP").Distinct("slug", "hummingbirds")
	if !ok || classroom["kind"] != "classroom" {
		t.Fatal("no Hummingbirds classroom")
	}
	event, _ := s.Model().Table("GROUP").Get(secret)
	for name, c := range map[string]struct {
		rule    map[string]any
		allowed bool
	}{
		"a private event":                 {map[string]any{"target": secret}, false},
		"kept to a private event":         {map[string]any{"target": everyone, "within": secret}, false},
		"those who hid an event":          {map[string]any{"target": event["hidden_for"]}, false},
		"groups under one they don't run": {map[string]any{"target": everyone, "under": true}, false},
		"everyone":                        {map[string]any{"target": everyone}, true},
		"a classroom's parents":           {map[string]any{"target": classroom["id"], "replace_with": "parents"}, true},
		"an unmanaged managers group":     {map[string]any{"target": picnicManagers}, true},
		"a person":                        {map[string]any{"person": staff}, true},
	} {
		ids, err := writeAs(s, parent, Edit{Insert: "RULE", Row: mergeRow(map[string]any{"group": audience, "order": "a"}, c.rule)})
		if c.allowed && err != nil || !c.allowed && !forbidden(err) {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil {
			apply(t, s, []Edit{{Delete: ids[0]}})
		}
	}
}
