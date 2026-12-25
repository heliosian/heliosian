package db

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOnlyAPlaceAtAnEventOrPartyIsGivenUp(t *testing.T) {
	const picnic, taco = "grp00000000040", "grp00000000521"
	s := sample(t)
	m := s.Model()
	apply(t, s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": m.slugGroup("super-admins"), "person": parent, "member": "yes"}}})
	giveUp := func(viewer, group, person string) error {
		_, err := writeAs(s, viewer, Edit{Set: memberRow(t, s, group, person), Cells: map[string]any{"member": "cancelled"}})
		return err
	}
	for name, c := range map[string]struct{ viewer, group, person string }{
		"a student leaves Students":                        {student, m.slugGroup("students"), student},
		"a student leaves their classroom":                 {student, m.slugGroup("hummingbirds"), student},
		"a student takes a parent out of Parents":          {student, m.slugGroup("parents"), parent},
		"a student takes a parent out of the super admins": {student, m.slugGroup("super-admins"), parent},
		"a student takes a parent out of an app's admins":  {student, m.slugGroup("wiki-admins"), parent},
		"a student takes a parent off a party's hosts":     {student, "grp00000009122", parent},
	} {
		if err := giveUp(c.viewer, c.group, c.person); !forbidden(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !s.Model().students()[student] || s.Model().effectivelyIn(m.slugGroup("ospreys-parents"), student) {
		t.Error("a student is on their sibling's class parents' list")
	}
	for name, c := range map[string]struct{ viewer, group, person string }{
		"a parent gives up a place at an event": {parent, picnic, parent},
		"a parent gives up a place at a party":  {parent, taco, parent},
	} {
		if err := giveUp(c.viewer, c.group, c.person); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNothingUnderASuggestionShowsBeforeItIsApproved(t *testing.T) {
	const everyone, celebration, night = "grp00000000004", "grp00000000520", "grp00000000512"
	for name, c := range map[string]struct{ kind, under string }{"a party": {"party", celebration}, "an activity": {"activity", night}} {
		t.Run(name, func(t *testing.T) {
			s := sample(t)
			apply(t, s, []Edit{{Set: c.under, Cells: map[string]any{"adding": "approval"}}})
			hosts := ownGroupEdits(parent, nil)[:3]
			made := apply(t, s, append(hosts, Edit{Insert: "GROUP", Row: map[string]any{
				"kind": c.kind, "name": "Suggested", "parent": c.under, "status": "pending", "visible_to": everyone, "members_visible_to": everyone, "added_by": parent, "managed_by": "@managers", "start": "2027-02-06 17:30",
			}}))
			suggested := made[3]
			ids, err := writeAs(s, parent,
				Edit{Insert: "GROUP", As: "heading", Row: map[string]any{"kind": "category", "name": "Heading", "parent": suggested, "status": "open", "visible_to": everyone, "members_visible_to": everyone, "added_by": parent}},
				Edit{Insert: "GROUP", Row: map[string]any{"kind": c.kind, "name": "Unapproved Words", "parent": suggested, "status": "open", "join": "direct", "visible_to": everyone, "members_visible_to": everyone, "added_by": parent, "start": "2027-02-06 17:30"}},
				Edit{Insert: "GROUP", Row: map[string]any{"kind": c.kind, "name": "Unapproved Words", "parent": "@heading", "status": "open", "join": "direct", "visible_to": everyone, "members_visible_to": everyone, "added_by": parent, "start": "2027-02-06 17:30"}},
			)
			if err != nil {
				t.Fatal(err)
			}
			feed, err := Parse(savedSearchQuery([][]string{}, "2027-01-01", "2027-12-31"))
			if err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct {
				cells map[string]any
				shown bool
			}{
				{map[string]any{"status": "pending"}, false},
				{map[string]any{"status": "closed"}, false},
				{map[string]any{"status": "cancelled", "visible_to": ""}, false},
				{map[string]any{"status": "cancelled", "visible_to": everyone}, true},
				{map[string]any{"status": "open"}, true},
			} {
				apply(t, s, []Edit{{Set: suggested, Cells: step.cells}})
				m := s.Model()
				on := m.Run(t.Context(), feed, Env{Viewer: student, Now: testNow}).IDs
				card := slices.ContainsFunc(m.upcomingParties(testNow), func(g map[string]string) bool { return g["name"] == "Unapproved Words" })
				if card != (step.shown && c.kind == "party") {
					t.Errorf("with the suggestion %v, the public card of what's coming up names what is under it: %v", step.cells, card)
				}
				for _, id := range ids[1:] {
					outsider := "per00000020013"
					if seen := len(as(t, s, outsider, `(from GROUP (where (= id "`+id+`")))`)) > 0; seen != step.shown {
						t.Errorf("with the suggestion %v, someone else sees what is under it: %v", step.cells, seen)
					}
					if slices.Contains(on, id) != step.shown {
						t.Errorf("with the suggestion %v, what is under it is in the feed: %v", step.cells, !step.shown)
					}
					if len(as(t, s, parent, `(from GROUP (where (= id "`+id+`")))`)) == 0 {
						t.Errorf("with the suggestion %v, its host can't see what is under it", step.cells)
					}
				}
			}
		})
	}
}

func TestAnAppsAdminsSeeWhatIsUnderASuggestionTheyApprove(t *testing.T) {
	const everyone, community, celebration, night, admin, suggester, outsider = "grp00000000004", "grp00000000060", "grp00000000520", "grp00000000512", "per00000020013", "per00000020022", "per00000020020"
	for app, c := range map[string]struct{ kind, under string }{"team": {"activity", night}, "when": {"event", community}, "celebrate": {"party", celebration}} {
		t.Run(app, func(t *testing.T) {
			s := sample(t)
			row, _ := s.Model().Table("APP").Find(app)
			admins := row["admins"]
			if admins == "" {
				admins = apply(t, s, []Edit{{Insert: "GROUP", As: "admins", Row: map[string]any{"kind": "admins", "status": "open"}}, {Set: row["id"], Cells: map[string]any{"admins": "@admins"}}})[0]
			}
			shown := func(row map[string]any) Edit {
				row["status"], row["visible_to"], row["members_visible_to"] = "open", everyone, everyone
				return Edit{Insert: "GROUP", Row: row}
			}
			made := apply(t, s, []Edit{
				{Insert: "MEMBER", Row: map[string]any{"group": admins, "person": admin, "member": "yes"}},
				{Insert: "GROUP", As: "suggested", Row: map[string]any{"kind": c.kind, "name": "Suggested", "parent": c.under, "status": "pending", "visible_to": everyone, "members_visible_to": everyone, "added_by": suggester}},
				shown(map[string]any{"kind": "category", "name": "Heading", "parent": "@suggested"}),
				shown(map[string]any{"kind": "group", "name": "Audience", "parent": "@suggested"}),
			})
			for _, step := range []struct {
				cells map[string]any
				seen  map[string]bool
			}{
				{map[string]any{"status": "pending"}, map[string]bool{admin: true, suggester: true, outsider: false}},
				{map[string]any{"status": "closed"}, map[string]bool{admin: true, suggester: false, outsider: false}},
				{map[string]any{"status": "open"}, map[string]bool{admin: true, suggester: true, outsider: true}},
			} {
				apply(t, s, []Edit{{Set: made[1], Cells: step.cells}})
				for viewer, want := range step.seen {
					for _, id := range made[2:] {
						if seen := len(as(t, s, viewer, `(from GROUP (where (= id "`+id+`")))`)) > 0; seen != want {
							t.Errorf("with the suggestion %v, %s sees %s: %v", step.cells, viewer, id, seen)
						}
					}
				}
			}
		})
	}
}

func TestALinkOnlyEventIsFoundByItsPeopleAlone(t *testing.T) {
	const everyone, community, outsider = "grp00000000004", "grp00000000060", "per00000020013"
	s := sample(t)
	made := apply(t, s, append(ownGroupEdits(staff, nil)[:3],
		Edit{Insert: "GROUP", As: "event", Row: map[string]any{"kind": "event", "name": "Backyard Birthday", "parent": community, "status": "open", "visible_to": everyone, "members_visible_to": everyone, "managed_by": "@managers", "maybe": true, "start": "2026-10-20 17:30", "location": "12 Home Street"}},
		Edit{Insert: "SAVED_SEARCH", Row: map[string]any{"person": outsider, "name": "Everything", "search": "[]"}},
		Edit{Insert: "SAVED_SEARCH", Row: map[string]any{"person": staff, "name": "Everything", "search": "[]"}},
	))
	event := made[3]
	mux := http.NewServeMux()
	RegisterFeeds(mux, s, func() time.Time { return testNow })
	inFeed := func(search string) bool {
		t.Helper()
		row, _ := s.Model().Table("SAVED_SEARCH").Get(search)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://when.test/open/feed/"+row["token"]+".ics", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("the feed answered %d %s", rec.Code, rec.Body)
		}
		return strings.Contains(rec.Body.String(), "Backyard Birthday")
	}
	check := func(when string, want bool) {
		t.Helper()
		if inFeed(made[4]) != want {
			t.Errorf("%s, a link-only event is in their feed: %v", when, !want)
		}
		if finds(s.Model().newRun(Env{Viewer: outsider, Now: testNow}), "GROUP", event) != want {
			t.Errorf("%s, a search finds a link-only event for them: %v", when, !want)
		}
		if len(as(t, s, outsider, `(from GROUP (where (= id "`+event+`")))`)) != 1 {
			t.Errorf("%s, the link doesn't open it for them", when)
		}
	}
	if !inFeed(made[5]) {
		t.Error("a link-only event is not in its host's feed")
	}
	check("for someone it was never sent to", false)
	g, _ := s.Model().Table("GROUP").Get(event)
	relative := s.Model().householdOf(outsider)[1]
	for name, row := range map[string]map[string]any{
		"invited":                      {"group": event, "person": outsider, "member": "yes"},
		"with someone at home invited": {"group": event, "person": relative, "member": "yes"},
		"having answered yes":          {"group": g["rsvp_yes"], "person": outsider, "member": "yes"},
		"having answered no":           {"group": g["rsvp_no"], "person": outsider, "member": "yes"},
		"having answered maybe":        {"group": g["rsvp_maybe"], "person": outsider, "member": "yes"},
	} {
		id := apply(t, s, []Edit{{Insert: "MEMBER", Row: row}})[0]
		check(name, true)
		apply(t, s, []Edit{{Delete: id}})
	}
	apply(t, s, []Edit{{Set: event, Cells: map[string]any{"listed": true}}})
	check("once it is public", true)
}
