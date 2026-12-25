package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/artifacts"
	"heliosian/internal/blob"
	"heliosian/internal/data"
	"heliosian/internal/db"
	"heliosian/internal/intercept"
	"heliosian/internal/testkit"
	"heliosian/internal/trace"
)

const (
	rowan   = "per00000000002"
	maya    = "per00000000003"
	ashdown = "grp00000000020"
	picnic  = "grp00000000040"
	camping = "doc00000000106"
)

var sampleNow = time.Date(2026, 9, 28, 9, 0, 0, 0, db.School)

func write(t *testing.T, s *db.Store, edits ...db.Edit) []string {
	t.Helper()
	env := db.Env{System: "test", Whole: true, Now: sampleNow}
	ids, err := db.Write(context.Background(), s, access.System(env.System), env, db.Batch{Batch: edits})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func schoolDayEdits() []db.Edit {
	edits := []db.Edit{}
	for _, in := range testkit.SchoolDay() {
		edits = append(edits, db.Edit{Insert: in.Table, As: in.As, Row: in.Row})
	}
	return edits
}

func sample(t *testing.T) (*Set, *db.Store) {
	t.Helper()
	intercept.GoogleLogin(t.TempDir())
	intercept.Install(intercept.VertexHost, intercept.Vertex())
	intercept.Install(intercept.ClaudeHost, testkit.SearchClaude())
	vertex, err := artifacts.NewVertex()
	if err != nil {
		t.Fatal(err)
	}
	dir := &data.Dir{Root: "../../sampledata"}
	s, err := db.NewStore(dir, dir, db.NewSearchIndex(), func(app string) string { return "https://" + app + ".heliosian.com" })
	if err != nil {
		t.Fatal(err)
	}
	bucket := blob.NewMemoryBucket()
	if err := bucket.FillFrom("../../sampledata/bucket"); err != nil {
		t.Fatal(err)
	}
	search := db.NewSearcher(s, bucket, vertex)
	return New(Deps{Search: search, Bucket: bucket, Now: func() time.Time { return sampleNow }}), s
}

func run(t *testing.T, set *Set, s *db.Store, name string, input string) (Answer, error) {
	t.Helper()
	return set.Run(context.Background(), s.Model(), rowan, name, json.RawMessage(input))
}

func TestEachToolAnswersTheSampleParent(t *testing.T) {
	set, s := sample(t)
	write(t, s, schoolDayEdits()...)
	for _, c := range []struct {
		tool, input string
		wants       []string
		fails       bool
	}{
		{"helios_whoami", `{}`, []string{`"id":"` + rowan + `"`, `"roles":["parent"]`, `"Ashdown Family"`, `"Juni Ashdown"`, `"roles":["student"]`, `"International Night"`, `"lead":true`, `"rowan@example.com"`}, false},
		{"helios_find_people", `{"role": "staff"}`, []string{`"Maya Lindqvist"`, `"job_title":"Teacher"`, `"classroom":"Hummingbirds"`, `"email":"maya.lindqvist@example.org"`}, false},
		{"helios_find_people", `{}`, []string{"name at least one"}, true},
		{"helios_classroom", `{"name": "Hummingbirds"}`, []string{`"gradeband":"Jayvens"`, `"color":"#5b8def"`, `"grades":["3","4"]`, `"teachers":[{"id":"` + maya, `"Robins"`, `"Juni Ashdown"`, `"Jayvens Room Parents"`, `"Rowan Ashdown"`}, false},
		{"helios_classroom", `{}`, []string{`"Hummingbirds"`, `"Maya Lindqvist"`}, false},
		{"helios_classroom", `{"name": "Penguins"}`, []string{"no classroom named"}, true},
		{"helios_group", `{"id": "` + ashdown + `"}`, []string{`"roles":["parent"]`, `"roles":["student"]`, `"memberCount":4`}, false},
		{"helios_group", `{"id": "grp00000000512"}`, []string{`"lead":true`, `"via":"International Night Managers"`}, false},
		{"helios_get", `{"id": "` + rowan + `"}`, []string{`"families"`, `"Ashdown Family"`, `"PERSON_EMAIL.person"`}, false},
		{"helios_nearby_families", `{}`, []string{`"from":{"id":"` + ashdown, `"Lindqvist Family"`, `"milesAway":0.7`, `"Maya Lindqvist"`}, false},
		{"helios_nearby_families", `{"grade": "5"}`, []string{`"name":"Abernathy Family"`, `"name":"Okonkwo Family"`, `"name":"Whitaker Family"`, `"name":"Lund Family"`, `"milesAway":0.2`}, false},
		{"helios_events", `{"from": "2026-10-01"}`, []string{`"Fall Picnic"`, `"category":"Community"`, `"yourAnswer":"yes"`, `"forYourHousehold":true`}, false},
		{"helios_events", `{"words": "taco"}`, []string{`"Taco Night"`, `"kind":"party"`}, false},
		{"helios_events", `{"from": "tomorrow"}`, []string{"YYYY-MM-DD"}, true},
		{"helios_days", `{}`, []string{`"type":"Regular"`, `"name":"School","start":"08:30","end":"15:00"`, `"about":"A full school day with aftercare."`, `"schoolYear":"2026-2027"`}, false},
		{"helios_days", `{"date": "2026-09-27"}`, []string{`"plans":[]`, `"weekday":"Sunday"`}, false},
		{"helios_activities", `{}`, []string{`"year":"2026 - 2027"`, `"International Night"`, `"heading":"Headline Events"`, `"leads":["Rowan Ashdown"]`, `"yourPlace":"co-chair"`, `"expenseForm":"https://example.com/expenses"`}, false},
		{"helios_activities", `{"year": "2019 - 2020"}`, []string{"holds no school year starting in 2019"}, true},
		{"helios_parties", `{}`, []string{`"Taco Night"`, `"celebration":"Greetings, Earthlings"`, `"hosts":["Maya Lindqvist"]`, `"yourHouseholdTickets":["Rowan Ashdown"]`, `"currentCelebration":"Greetings, Earthlings"`, `"ticketNote"`}, false},
		{"helios_lists", `{}`, []string{`"Hummingbirds Parents"`, `"address":"hummingbirds-parents@loop.heliosian.com"`, `"Jayvens Room Parents"`, `"youAreIn":true`}, false},
		{"helios_links", `{}`, []string{`"Lunch Ordering"`, `"url":"https://example.com/lunch"`, `"section":"Quick Links"`}, false},
		{"helios_links", `{"words": "nothing like it"}`, []string{"no link matches"}, true},
		{"helios_read_document", `{"id": "` + camping + `"}`, []string{"# Camping Trips", "https://wiki.heliosian.com/p/Activities/Camping-Trips"}, false},
		{"helios_query", `{"query": "(from GROUP (where (= kind \"crew\")))"}`, []string{`"Robins"`}, false},
		{"helios_query_json", `{"query": ["from", "GROUP", ["where", ["=", {"n": "kind"}, "crew"]]]}`, []string{`"Robins"`}, false},
		{"helios_query_json", `{"query": ["from", "GROUP", ["where", ["=", {"path": "kind"}, "crew"]]]}`, []string{`is an object other than {"n": name}`}, true},
	} {
		answer, err := run(t, set, s, c.tool, c.input)
		text := answer.Text
		if err != nil {
			text = err.Error()
		}
		if (err != nil) != c.fails {
			t.Errorf("%s %s: failed %v: %s", c.tool, c.input, err != nil, text)
			continue
		}
		for _, want := range c.wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s %s: no %s in %s", c.tool, c.input, want, text)
			}
		}
	}
}

func TestPartiesSayWhenTheyAreFullOrOffSale(t *testing.T) {
	set, s := sample(t)
	const taco, celebration = "grp00000000521", "grp00000000520"
	for _, c := range []struct {
		edit         db.Edit
		full, closed bool
	}{
		{db.Edit{Set: taco, Cells: map[string]any{"capacity": "20"}}, false, false},
		{db.Edit{Set: taco, Cells: map[string]any{"capacity": "1"}}, true, false},
		{db.Edit{Set: taco, Cells: map[string]any{"join": "none", "capacity": "20"}}, false, true},
		{db.Edit{Set: taco, Cells: map[string]any{"join": "direct", "capacity": "1"}}, true, false},
		{db.Edit{Set: celebration, Cells: map[string]any{"sales_closed": true}}, true, true},
	} {
		write(t, s, c.edit)
		answer, err := run(t, set, s, "helios_parties", `{"words": "taco"}`)
		if err != nil {
			t.Fatal(err)
		}
		if full, closed := strings.Contains(answer.Text, `"full":true`), strings.Contains(answer.Text, `"salesClosed":true`); full != c.full || closed != c.closed {
			t.Errorf("after %v: full %v, sales closed %v in %s", c.edit.Cells, full, closed, answer.Text)
		}
	}
}

func TestWhoamiLeavesOutHiddenGroups(t *testing.T) {
	set, s := sample(t)
	event := write(t, s, db.Edit{Insert: "GROUP", Row: map[string]any{"kind": "event", "parent": "grp00000000062", "name": "Kite Morning", "status": "open", "start": "2026-10-03 10:00", "end": "2026-10-03 12:00", "visible_to": "grp00000000004"}})[0]
	g, _ := s.Model().Table("GROUP").Get(event)
	write(t, s,
		db.Edit{Insert: "MEMBER", Row: map[string]any{"group": g["rsvp_no"], "person": rowan, "member": "yes"}},
		db.Edit{Insert: "MEMBER", Row: map[string]any{"group": g["hidden_for"], "person": rowan, "member": "yes"}},
	)
	answer, err := run(t, set, s, "helios_whoami", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answer.Text, "Kite Morning Not Going") || strings.Contains(answer.Text, "Kite Morning Hidden") {
		t.Errorf("whoami says %s, want the answer and not the hidden group", answer.Text)
	}
}

func TestListsReadEachRoleOnce(t *testing.T) {
	set, s := sample(t)
	root := trace.New("test")
	answer, err := set.Run(trace.With(t.Context(), root), s.Model(), rowan, "helios_lists", nil)
	if err != nil {
		t.Fatal(err)
	}
	lists := strings.Count(answer.Text, `"address":`)
	scans := 0
	for _, run := range root.Children {
		for _, c := range run.Children {
			if c.Attrs["table"] == "EFFECTIVE_MEMBER" {
				scans++
			}
		}
	}
	if most := 2*lists + len(roleOrder); lists < 2 || scans > most {
		t.Errorf("%d lists read EFFECTIVE_MEMBER %d times, want at most %d: each list's managers and members, and each role once", lists, scans, most)
	}
}

func TestRolesOutliveTheirListsAddresses(t *testing.T) {
	set, s := sample(t)
	asks := []struct{ tool, input string }{{"helios_find_people", `{"role": "staff"}`}, {"helios_find_people", `{"role": "student"}`}, {"helios_group", `{"id": "` + ashdown + `"}`}, {"helios_classroom", `{"name": "Hummingbirds"}`}}
	answers := func() []string {
		out := []string{}
		for _, a := range asks {
			answer, err := run(t, set, s, a.tool, a.input)
			if err != nil {
				t.Fatalf("%s %s: %v", a.tool, a.input, err)
			}
			out = append(out, answer.Text)
		}
		return out
	}
	before := answers()
	write(t, s,
		db.Edit{Set: "grp00000000001", Cells: map[string]any{"slug": "pupils"}},
		db.Edit{Set: "grp00000000002", Cells: map[string]any{"slug": "grownfolk"}},
		db.Edit{Set: "grp00000000003", Cells: map[string]any{"slug": "faculty"}},
	)
	for i, after := range answers() {
		if after != before[i] {
			t.Errorf("%s %s answers\n%s\nonce the role lists change address, not\n%s", asks[i].tool, asks[i].input, after, before[i])
		}
	}
}

func TestAnEventIsForWhomItsAudienceHolds(t *testing.T) {
	set, s := sample(t)
	write(t, s,
		db.Edit{Insert: "GROUP", As: "e", Row: map[string]any{"kind": "event", "name": "Hummingbirds Hike", "start": "2026-10-05 09:00", "status": "open", "listed": true, "visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
		db.Edit{Insert: "GROUP", As: "a", Row: map[string]any{"kind": "group", "parent": "@e", "name": "Hummingbirds Hike Audience", "status": "open", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
		db.Edit{Set: "@e", Cells: map[string]any{"audience": "@a"}},
		db.Edit{Insert: "RULE", Row: map[string]any{"group": "@a", "order": "i", "target": "grp00000000010", "replace_with": "household"}},
	)
	for _, input := range []string{`{"words": "hike"}`, `{"words": "hike", "classroom": "Hummingbirds"}`} {
		answer, err := run(t, set, s, "helios_events", input)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(answer.Text, `"Hummingbirds Hike"`) || !strings.Contains(answer.Text, `"forYourHousehold":true`) {
			t.Errorf("%s: %s", input, answer.Text)
		}
	}
}

func TestADayIsOnePlanPerClassroom(t *testing.T) {
	set, s := sample(t)
	write(t, s, schoolDayEdits()...)
	day := func(name string) []db.Edit {
		return []db.Edit{
			{Insert: "GROUP", As: "t", Row: map[string]any{"kind": "category", "name": name, "status": "open", "visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
			{Insert: "GROUP", As: "d", Row: map[string]any{"kind": "day", "parent": "@t", "name": name, "start": "2026-09-28", "status": "open", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "none", "replying": "none"}},
		}
	}
	plans := func() []schoolDay {
		t.Helper()
		answer, err := run(t, set, s, "helios_days", `{}`)
		if err != nil {
			t.Fatal(err)
		}
		var out struct{ Plans []schoolDay }
		if err := json.Unmarshal([]byte(answer.Text), &out); err != nil {
			t.Fatal(err)
		}
		return out.Plans
	}
	write(t, s, append(day("Early Dismissal"), db.Edit{Insert: "RULE", Row: map[string]any{"group": "@d", "order": "i", "target": "grp00000000010"}})...)
	got := plans()
	if len(got) != 2 || got[0].Type != "Regular" || !slices.Equal(got[0].Classrooms, []string{"Condors", "Egrets", "Falcons", "Hawks", "Herons", "Jays", "Ospreys", "Ravens"}) || got[0].ForYou || got[1].Type != "Early Dismissal" || !slices.Equal(got[1].Classrooms, []string{"Hummingbirds"}) || !got[1].ForYou {
		t.Errorf("an early dismissal for the Hummingbirds over a regular day: %+v", got)
	}
	write(t, s, day("No School")...)
	if got := plans(); len(got) != 1 || got[0].Type != "No School" || len(got[0].Classrooms) != 0 {
		t.Errorf("no school for everyone over the rest: %+v", got)
	}
}

func TestACityOnlyFamilyIsNeverMeasured(t *testing.T) {
	set, s := sample(t)
	vega := write(t, s,
		db.Edit{Insert: "GROUP", Row: map[string]any{"posting": "members", "replying": "members", "kind": "family", "status": "open", "name": "Vega Family", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "vc_address": "Moss Beach, CA", "address_consent": "shared", "consent": "listed"}},
		db.Edit{Insert: "GEOCODE", Row: map[string]any{"address": "Moss Beach, CA", "lat": "37.5272", "lng": "-122.5131"}},
	)[0]
	answer, err := run(t, set, s, "helios_nearby_families", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(answer.Text, "Vega Family") || !strings.Contains(answer.Text, "Lindqvist Family") {
		t.Fatalf("nearby: %s", answer.Text)
	}
	if _, err := run(t, set, s, "helios_nearby_families", `{"family": "`+vega+`"}`); err == nil || !strings.Contains(err.Error(), "only a city") {
		t.Fatalf("measured from a city: %v", err)
	}
}

func TestEveryHrefIsNotedWithItsRow(t *testing.T) {
	set, s := sample(t)
	answer, err := run(t, set, s, "helios_classroom", `{"name": "Hummingbirds"}`)
	if err != nil {
		t.Fatal(err)
	}
	for href, id := range map[string]string{
		"https://who.heliosian.com/g/hummingbirds":          "grp00000000010",
		"https://who.heliosian.com/p/maya.lindqvist":        maya,
		"https://loop.heliosian.com/g/jayvens-room-parents": "grp00000000502",
	} {
		if answer.Links[href] != id {
			t.Errorf("%s noted as %q; every link: %v", href, answer.Links[href], answer.Links)
		}
	}
}

func TestEveryToolHasWordsAndAnObjectSchema(t *testing.T) {
	set, _ := sample(t)
	for _, tool := range set.Tools {
		if tool.Words == "" || tool.Schema == nil || tool.Schema.Type != "object" || !strings.HasPrefix(tool.Name, "helios_") {
			t.Errorf("%s: words %q, schema %+v", tool.Name, tool.Words, tool.Schema)
		}
	}
}

func TestReadDocumentShowsReadableReplacementAndKeepsHistory(t *testing.T) {
	set, s := sample(t)
	ids := write(t, s,
		db.Edit{Insert: "DOCUMENT", Row: map[string]any{"kind": "file", "name": "Old gradeband deck"}},
		db.Edit{Insert: "DOCUMENT", Row: map[string]any{"kind": "file", "name": "New gradeband deck", "url": "https://example.org/new.pdf"}},
	)
	extract := write(t, s, db.Edit{Insert: "DOCUMENT", Row: map[string]any{"relation": "extract", "parent": ids[0], "content": "cnt00000000101"}})[0]
	write(t, s, db.Edit{Set: ids[0], Cells: map[string]any{"superseded_by": ids[1]}})
	for _, id := range []string{ids[0], extract} {
		answer, err := run(t, set, s, "helios_read_document", `{"id":"`+id+`"}`)
		if err != nil || !strings.Contains(answer.Text, "Replaced by New gradeband deck") || !strings.Contains(answer.Text, "https://example.org/new.pdf") || !strings.Contains(answer.Text, "## extract") {
			t.Fatalf("read old deck: %s %v", answer.Text, err)
		}
	}
	write(t, s, db.Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": ids[1], "group": "grp00000000031", "relation": "sent_to"}})
	answer, err := run(t, set, s, "helios_read_document", `{"id":"`+ids[0]+`"}`)
	if err != nil || strings.Contains(answer.Text, "New gradeband deck") || strings.Contains(answer.Text, ids[1]) {
		t.Fatalf("unreadable replacement disclosed: %s %v", answer.Text, err)
	}
}

func TestReadEmailMarksSupersededAttachmentText(t *testing.T) {
	set, s := sample(t)
	ids := write(t, s,
		db.Edit{Insert: "DOCUMENT", As: "email", Row: map[string]any{"kind": "mail", "name": "Gradeband mail"}},
		db.Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": "@email", "group": "grp00000000030", "relation": "sent_to"}},
		db.Edit{Insert: "DOCUMENT", As: "attachment", Row: map[string]any{"relation": "part", "parent": "@email", "filename": "updates.pdf"}},
		db.Edit{Insert: "DOCUMENT", Row: map[string]any{"relation": "extract", "parent": "@attachment", "content": "cnt00000000101"}},
		db.Edit{Insert: "DOCUMENT", Row: map[string]any{"kind": "file", "name": "Current gradeband deck", "url": "https://example.org/current.pdf"}},
	)
	write(t, s, db.Edit{Set: ids[2], Cells: map[string]any{"superseded_by": ids[4]}})
	check := func(wantNotice bool) {
		t.Helper()
		answer, err := run(t, set, s, "helios_read_document", `{"id":"`+ids[0]+`"}`)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"- " + ids[2] + " part", "- " + ids[3] + " extract", "## extract (" + ids[3] + ")"} {
			at := strings.Index(answer.Text, marker)
			if at < 0 {
				t.Fatalf("missing %q in %s", marker, answer.Text)
			}
			section := answer.Text[at:]
			if strings.HasPrefix(marker, "- ") {
				section, _, _ = strings.Cut(section, "\n")
			}
			if end := strings.Index(section, "\n\n## "); end >= 0 {
				section = section[:end]
			}
			if strings.Contains(section, "Replaced by Current gradeband deck") != wantNotice {
				t.Fatalf("notice in %q: %s", marker, section)
			}
		}
		if !wantNotice && (strings.Contains(answer.Text, ids[4]) || strings.Contains(answer.Text, "https://example.org/current.pdf")) {
			t.Fatalf("hidden replacement leaked: %s", answer.Text)
		}
	}
	check(true)
	write(t, s, db.Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": ids[4], "group": "grp00000000031", "relation": "sent_to"}})
	check(false)
}

func TestReadLoadedReplacementChainNamesLatestDeck(t *testing.T) {
	dir := &data.Dir{Root: "../../sampledata"}
	if err := dir.Insert(db.DocumentsSheet, "DOCUMENT", testkit.DeckRevisions()); err != nil {
		t.Fatal(err)
	}
	s, err := db.NewStore(dir, dir, db.NewSearchIndex(), func(app string) string { return "https://" + app + ".heliosian.com" })
	if err != nil {
		t.Fatal(err)
	}
	bucket := blob.NewMemoryBucket()
	if err := bucket.FillFrom("../../sampledata/bucket"); err != nil {
		t.Fatal(err)
	}
	set := New(Deps{Bucket: bucket, Now: func() time.Time { return sampleNow }})
	check := func(wantNotice bool) {
		t.Helper()
		for _, id := range []string{"doc00000000901", "doc00000000902", "doc00000000904"} {
			answer, err := run(t, set, s, "helios_read_document", `{"id":"`+id+`"}`)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(answer.Text, "Replaced by Gradeband week three (doc00000000903)") != wantNotice || strings.Contains(answer.Text, "Replaced by Gradeband week two") {
				t.Fatalf("read %s: %s", id, answer.Text)
			}
			if strings.Contains(answer.Text, "https://example.org/current-deck.pdf") != wantNotice {
				t.Fatalf("replacement link in %s: %s", id, answer.Text)
			}
		}
	}
	check(true)
	write(t, s, db.Edit{Set: maya, Cells: map[string]any{"consent": "withheld"}})
	check(false)
	write(t, s, db.Edit{Set: maya, Cells: map[string]any{"consent": "listed"}})
	check(true)
	write(t, s, db.Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": "doc00000000903", "group": "grp00000000031", "relation": "sent_to"}})
	check(false)
}
