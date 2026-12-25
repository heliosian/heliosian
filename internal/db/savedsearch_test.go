package db

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
)

func TestASavedSearchsConditionAnswersItsWords(t *testing.T) {
	s := sample(t)
	row, ok := s.Model().Table("SAVED_SEARCH").Get("sav00000000001")
	if !ok || !strings.Contains(row["condition"], `(searched_for @e "hummingbirds-parents")`) {
		t.Fatalf("the sample's saved search reads %v", row)
	}
	events := func(condition string) []string {
		t.Helper()
		got := s.Model().Run(t.Context(), mustParse(t, `(from GROUP @e (where (in kind "event" "party" "activity") `+condition+`))`), Env{Viewer: parent, Now: testNow})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		slices.Sort(got.IDs)
		return got.IDs
	}
	if got := events(row["condition"]); !slices.Equal(got, []string{"grp00000000040"}) {
		t.Errorf("Juni's Calendar holds %v, want the Fall Picnic alone", got)
	}
	everything := events(searchCondition(nil))
	if len(everything) < 3 || !slices.Equal(everything, events("")) {
		t.Errorf("a search of no lists holds %v, want everything", everything)
	}
}

func TestAWordIsForAnEventsAudience(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "GROUP", As: "audience", Row: map[string]any{"kind": "group", "parent": "grp00000000040", "name": "Fall Picnic Audience", "status": "open", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
		{Set: "grp00000000040", Cells: map[string]any{"audience": "@audience"}},
		{Insert: "RULE", Row: map[string]any{"group": "@audience", "order": "i", "target": "grp00000000011", "replace_with": "household"}},
		{Insert: "RULE", Row: map[string]any{"group": "@audience", "order": "j", "target": "grp00000020015", "replace_with": "household"}},
	})
	for search, want := range map[string][]string{
		`[["hummingbirds"]]`:         {"grp00000000040", "grp00000000521", "grp00000009001", "grp00000009011", "grp00000009041", "grp00000009101", "grp00000009111", "grp00000009121"},
		`[["hummingbirds-parents"]]`: {"grp00000000040", "grp00000000521", "grp00000009001", "grp00000009011", "grp00000009041", "grp00000009101", "grp00000009111", "grp00000009121"},
		`[["community"]]`:            {"grp00000000040"},
	} {
		lists, err := searchWords(search)
		if err != nil {
			t.Fatal(err)
		}
		got := s.Model().Run(t.Context(), mustParse(t, `(from GROUP @e (where (in kind "event" "party") `+searchCondition(lists)+`))`), Env{Viewer: parent, Now: testNow})
		slices.Sort(got.IDs)
		if got.Err != nil || !slices.Equal(got.IDs, want) {
			t.Errorf("%s holds %v, %v; want %v", search, got.IDs, got.Err, want)
		}
	}
}

func TestWaitlistedIsAPartyTheHouseholdWaitsFor(t *testing.T) {
	const tacoNight = "grp00000000521"
	s := sample(t)
	apply(t, s, []Edit{
		{Delete: "mem00000000025"},
		{Insert: "GROUP", As: "w", Row: map[string]any{"kind": "group", "parent": tacoNight, "name": "Taco Night Waitlist", "status": "open", "visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
		{Set: tacoNight, Cells: map[string]any{"waitlist": "@w"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@w", "person": student, "member": "yes"}},
	})
	holds := func(search, viewer string) []string {
		t.Helper()
		lists, err := searchWords(search)
		if err != nil {
			t.Fatal(err)
		}
		got := s.Model().Run(t.Context(), mustParse(t, `(from GROUP @e (where (in kind "event" "party" "activity") `+searchCondition(lists)+`))`), Env{Viewer: viewer, Now: testNow})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		return got.IDs
	}
	if got := holds(`[["waitlisted"]]`, parent); !slices.Equal(got, []string{tacoNight}) {
		t.Errorf("waitlisted holds %v for a parent whose child waits for Taco Night", got)
	}
	if got := holds(`[["going"]]`, parent); slices.Contains(got, tacoNight) {
		t.Errorf("going holds Taco Night, which the household only waits for: %v", got)
	}
	if got := holds(`[["waitlisted"]]`, staff); len(got) != 0 {
		t.Errorf("waitlisted holds %v for someone waiting for nothing", got)
	}
}

func TestAnInvitationAloneIsNotGoing(t *testing.T) {
	const gala, tacoNight = "grp00000009101", "grp00000000521"
	s := sample(t)
	going := func(viewer string) []string {
		return ids(as(t, s, viewer, `(from GROUP @e (where (in kind "event" "party" "activity") (going @e)))`), "id")
	}
	for viewer, want := range map[string]bool{parent: true, "per00000020067": true, "per00000020062": false, "per00000020091": false} {
		if row, ok := s.Model().Table("MEMBER").Find(gala, viewer); !ok || row["member"] != "yes" {
			t.Fatalf("%s is not on the gala's guest list", viewer)
		}
		if got := slices.Contains(going(viewer), gala); got != want {
			t.Errorf("%s going to the gala = %v, want %v", viewer, got, want)
		}
	}
	if !slices.Contains(going(parent), tacoNight) {
		t.Error("the parent holds a ticket to Taco Night and isn't going")
	}
}

func TestAPagesWordsRunAsDefinitionCalls(t *testing.T) {
	s := sample(t)
	viewer := s.Model().personAt("rowan.ashdown@example.org")
	ask := func(words string) ([]string, error) {
		t.Helper()
		got := s.Model().Run(t.Context(), mustParse(t, `(from GROUP @e (where (in kind "event" "party" "activity") (!= status "closed") (not (blank start)) `+words+` (not (hidden_by_viewer @e))) (order start asc))`), Env{Viewer: viewer, Now: testNow})
		return got.IDs, got.Err
	}
	if got, err := ask(""); err != nil || !slices.Equal(got, []string{"grp00000009121", "grp00000009111", "grp00000000040", "grp00000009001", "grp00000009011", "grp00000009041", "grp00000000512", "grp00000009101", "grp00000000521"}) {
		t.Fatalf("no words answered %v %v", got, err)
	}
	if got, err := ask(`(or (searched_for @e "community"))`); err != nil || !slices.Equal(got, []string{"grp00000000040"}) {
		t.Fatalf("community answered %v %v", got, err)
	}
	if _, err := ask(`(or (searched_for @e "nope"))`); err == nil || !strings.Contains(err.Error(), `no group has the slug "nope"`) {
		t.Fatalf("a slug no group has answered %v", err)
	}
}

func TestASavedSearchsFeedIsItsEvents(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "ALIAS", Row: map[string]any{"alias": "oldfeedtoken", "target": "sav00000000001", "hidden": true}},
		{Set: "grp00000000040", Cells: map[string]any{"description": "Bring a picnic.", "location": "School field"}},
	})
	mux := http.NewServeMux()
	RegisterFeeds(mux, s, func() time.Time { return testNow })
	fetch := func(token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://when.test/open/feed/"+token+".ics", nil))
		return rec
	}
	for _, token := range []string{"fed00000000002", "oldfeedtoken"} {
		rec := fetch(token)
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/calendar") {
			t.Fatalf("%s: %d %s %s", token, rec.Code, rec.Header().Get("Content-Type"), rec.Body)
		}
		text := rec.Body.String()
		if !strings.Contains(text, "SUMMARY:Fall Picnic") || !strings.Contains(text, "X-WR-CALNAME:Juni's Calendar") || !strings.Contains(text, "https://when.test/g/fall-picnic") {
			t.Fatalf("%s's feed reads %s", token, text)
		}
		if strings.Contains(text, "Taco Night") {
			t.Fatalf("%s's feed carries what its words leave out: %s", token, text)
		}
		for _, line := range []string{"DTSTART:20261010T190000Z", "DTEND:20261010T220000Z", `DESCRIPTION:Bring a picnic.\n\nhttps://when.test/g/fall-picnic`, "LOCATION:School field"} {
			if !strings.Contains(text, line) {
				t.Errorf("%s's feed lacks %s: %s", token, line, text)
			}
		}
	}
	apply(t, s, []Edit{{Set: "grp00000000040", Cells: map[string]any{"start": "2026-10-10", "end": "2026-10-10"}}})
	text := fetch("fed00000000002").Body.String()
	if !strings.Contains(text, "DTSTART;VALUE=DATE:20261010") || !strings.Contains(text, "DTEND;VALUE=DATE:20261011") {
		t.Fatalf("an all-day event's feed reads %s", text)
	}
	if rec := fetch("nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("a token no saved search has answered %d", rec.Code)
	}
}

func TestSavedSearchFeedStopsWhenOwnerLeaves(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{
		{Set: "sav00000000001", Cells: map[string]any{"search": "[]"}},
		{Set: "grp00000000040", Cells: map[string]any{"status": "pending", "added_by": parent}},
	})
	mux := http.NewServeMux()
	RegisterFeeds(mux, s, func() time.Time { return testNow })
	fetch := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://when.test/open/feed/fed00000000002.ics", nil))
		return rec
	}
	if rec := fetch(); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SUMMARY:Fall Picnic") {
		t.Fatalf("active owner's feed answered %d %s", rec.Code, rec.Body.String())
	}
	apply(t, s, []Edit{{Set: parent, Cells: map[string]any{"deactivated": "2026-10-01 00:00:00"}}})
	if rec := fetch(); rec.Code != http.StatusNotFound {
		t.Fatalf("deactivated owner's feed answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestASavedSearchsWordsAreChecked(t *testing.T) {
	s := sample(t)
	save := func(search string) error {
		_, err := Write(context.Background(), s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Insert: "SAVED_SEARCH", Row: map[string]any{"person": parent, "name": "Test", "search": search}}}})
		return err
	}
	if err := save(`[["hummingbirds"],["community","going","waitlisted"]]`); err != nil {
		t.Fatalf("a search of known words was refused: %v", err)
	}
	for search, want := range map[string]string{
		`[["hummingbirds","nope"]]`: `no group has the slug "nope"`,
		`[["Hummingbirds"]]`:        "is not a word",
		`[["hummingbirds"],[]]`:     "an empty list of words",
		`["hummingbirds"]`:          "is not a JSON list of lists of words",
	} {
		if err := save(search); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("saving %s: %v, want %q", search, err, want)
		}
	}
}

func BenchmarkSavedSearchFeed(b *testing.B) {
	s := scaleStore(b)
	_, err := Write(b.Context(), s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Set: "sav00000000001", Cells: map[string]any{"person": scaleViewer, "search": "[]"}}}})
	if err != nil {
		b.Fatal(err)
	}
	m := s.Model()
	for b.Loop() {
		body, ok, err := m.savedSearchICS(b.Context(), "fed00000000002", "https://when.test", testNow)
		if err != nil || !ok || len(body) == 0 {
			b.Fatalf("feed: %t, %v, %d bytes", ok, err, len(body))
		}
	}
}

func TestMyHeliosianFollowsTheHousehold(t *testing.T) {
	const picnic = "grp00000000040"
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "GROUP", As: "audience", Row: map[string]any{"kind": "group", "parent": picnic, "name": "Fall Picnic Audience", "status": "open", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
		{Set: picnic, Cells: map[string]any{"audience": "@audience"}},
		{Insert: "RULE", Row: map[string]any{"group": "@audience", "order": "i", "target": "grp00000000010", "replace_with": "household"}},
		{Set: "grp00000000060", Cells: map[string]any{"default": true}},
		{Set: "grp00000000062", Cells: map[string]any{"default": false}},
	})
	holds := func(search, viewer string) []string {
		t.Helper()
		lists, err := searchWords(search)
		if err != nil {
			t.Fatal(err)
		}
		got := s.Model().Run(t.Context(), mustParse(t, `(from GROUP @e (where (in kind "event" "party" "activity") `+searchCondition(lists)+`))`), Env{Viewer: viewer, Now: testNow})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		slices.Sort(got.IDs)
		return got.IDs
	}
	words := func(viewer string) string {
		m := s.Model()
		kids := m.Run(t.Context(), mustParse(t, `(from PERSON (where (in id (household @viewer)) (!= id @viewer) (not (blank grade)) (not (blank classroom))) (include classroom))`), Env{Viewer: viewer, Now: testNow})
		rooms := []string{}
		for _, id := range kids.IDs {
			slug := kids.Resources["GROUP"][kids.Resources["PERSON"][id]["classroom"]]["slug"]
			rooms = append(rooms, slug, slug+"-parents")
		}
		lists := [][]string{{"community", "going", "waitlisted"}}
		if len(rooms) > 0 {
			if slices.Contains(m.membersOf(m.slugGroup("staff")), viewer) {
				rooms = append(rooms, "staff")
			}
			lists = append(lists, rooms)
		}
		raw, err := json.Marshal(lists)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	differing := map[string]bool{}
	for _, p := range s.Model().Table("PERSON").All() {
		if s.Model().SignedIn(s.Model().addressOf(p["id"])) != p["id"] {
			continue
		}
		got, want := holds(`[["my-heliosian"]]`, p["id"]), holds(words(p["id"]), p["id"])
		if !slices.Equal(got, want) {
			t.Errorf("%s: my-heliosian holds %v; %s holds %v", p["id"], got, words(p["id"]), want)
		}
		differing[strings.Join(got, " ")] = true
	}
	if len(differing) < 3 {
		t.Errorf("everyone's My Heliosian holds the same: %v", differing)
	}
	if !slices.Contains(holds(`[["my-heliosian"]]`, parent), picnic) {
		t.Fatal("a hummingbird's parent misses the picnic for hummingbirds")
	}
	apply(t, s, []Edit{{Set: student, Cells: map[string]any{"classroom_override": "grp00000020026"}}})
	if slices.Contains(holds(`[["my-heliosian"]]`, parent), picnic) {
		t.Error("the picnic for hummingbirds is still there once the student has moved to another classroom")
	}
	mine := mustParse(t, `(from GROUP @e (where (= kind "event") (not (blank audience)) (my_heliosian @e)))`)
	visits := func() int {
		m := s.Model()
		r := m.newRun(Env{Viewer: parent, Now: testNow})
		m.runIn(t.Context(), r, mine)
		return r.visited
	}
	before, strangers := visits(), []Edit{}
	for i := range 20 {
		strangers = append(strangers,
			Edit{Insert: "PERSON", Row: map[string]any{"name_long_override": "Pat Guest " + strconv.Itoa(i), "source": "guest"}},
			Edit{Insert: "GROUP", Row: map[string]any{"kind": "group", "name": "New group " + strconv.Itoa(i)}})
	}
	apply(t, s, strangers)
	if after := visits(); before == 0 || after > before {
		t.Errorf("My Heliosian visits %d rows, and %d once there are 20 more people and groups", before, after)
	}
}

func TestSomeoneWithNoFamilyIsTheirOwnHousehold(t *testing.T) {
	const (
		teacher = "per00000020007"
		ice     = "grp00000009111"
	)
	s := sample(t)
	m := s.Model()
	if len(m.familiesOf(teacher)) != 0 {
		t.Fatal("the teacher has a family")
	}
	if got := ids(as(t, s, teacher, `(from PERSON (where (in id (household @viewer))))`), "id"); !slices.Equal(got, []string{teacher}) {
		t.Errorf("the teacher's household is %v", got)
	}
	g, _ := m.Table("GROUP").Get(ice)
	apply(t, s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": g["rsvp_yes"], "person": teacher, "member": "yes"}}})
	if got := ids(as(t, s, teacher, `(from GROUP @e (where (= kind "event") (going @e)))`), "id"); !slices.Contains(got, ice) {
		t.Errorf("the teacher said yes to Night on Ice and is going to %v", got)
	}
}
