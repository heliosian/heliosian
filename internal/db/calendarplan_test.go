package db

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"heliosian/internal/store"
)

const hummingbirds = "grp00000000010"

func calendarSample(t *testing.T) (s *Store, ospreys, conference string) {
	t.Helper()
	s = sample(t)
	edits := []Edit{
		{Insert: "GROUP", Row: map[string]any{"posting": "members", "replying": "members", "kind": "category", "name": "Conference", "description": "Family and teacher conferences.", "status": "open", "visible_to": "grp00000000004"}},
	}
	for name := range DayTemplates {
		edits = append(edits, Edit{Insert: "GROUP", Row: map[string]any{"posting": "members", "replying": "members", "kind": "category", "name": name, "status": "open", "visible_to": "grp00000000004"}})
	}
	ids := apply(t, s, edits)
	return s, "grp00000020026", ids[0]
}

func groupsOf(m *Model, kind string) []store.Row {
	out := []store.Row{}
	for _, g := range m.Table("GROUP").All() {
		if g["kind"] == kind {
			out = append(out, g)
		}
	}
	return out
}

func eventsOf(m *Model, recurring bool) []store.Row {
	out := []store.Row{}
	for _, g := range groupsOf(m, "event") {
		if (g["start"] == "") == recurring {
			out = append(out, g)
		}
	}
	return out
}

func sourcesKeyed(m *Model, key string) []store.Row {
	out := []store.Row{}
	for _, row := range m.Table("GROUP_SOURCE").All() {
		if row["calendar_event"] == key {
			out = append(out, row)
		}
	}
	return out
}

func TestGooglePlan(t *testing.T) {
	s, ospreys, conference := calendarSample(t)
	from, to := feedWindow(testNow)
	cafe := GoogleEvent{CalendarItem: CalendarItem{Key: "a@google", Title: "Hummingbirds CAFE", Start: "2026-10-02 08:30", End: "2026-10-02 09:30"}}
	early := GoogleEvent{CalendarItem: CalendarItem{Key: "b@google", Title: "Kindergarten early dismissal", Start: "2026-10-09", End: "2026-10-09", AllDay: true}}
	first := GoogleEvent{Series: "c@google", CalendarItem: CalendarItem{Key: "c@google/20261005T150000", Title: "Parent coffee", Start: "2026-10-05 15:00", End: "2026-10-05 16:00"}}
	second := GoogleEvent{Series: "c@google", CalendarItem: CalendarItem{Key: "c@google/20261012T150000", Title: "Parent coffee", Start: "2026-10-12 15:00", End: "2026-10-12 16:00"}}
	answers := map[string]Classification{
		cafe.Key:   {Classrooms: []string{hummingbirds}, Who: "parents"},
		early.Key:  {Classrooms: []string{hummingbirds}, Who: "families", DayType: "Early Dismissal"},
		first.Key:  {Classrooms: []string{hummingbirds, ospreys}, Who: "parents", Category: conference},
		second.Key: {Classrooms: []string{hummingbirds, ospreys}, Who: "parents", Category: conference},
	}
	sync := func(feed []GoogleEvent) {
		t.Helper()
		rows := s.Model().calendarRows()
		v, err := NewVocabulary(rows)
		if err != nil {
			t.Fatal(err)
		}
		classified := map[string]Classification{}
		for _, it := range GoogleToClassify(rows, v, feed) {
			classified[it.Key] = answers[it.Key]
		}
		apply(t, s, GooglePlan(rows, v, feed, from, to, classified, nil))
	}

	before := len(eventsOf(s.Model(), false))
	sync([]GoogleEvent{cafe, early, first, second})
	m := s.Model()
	if n := len(eventsOf(m, false)) - before; n != 4 {
		t.Fatalf("%d events added, want 4", n)
	}
	series := eventsOf(m, true)
	if len(series) != 1 {
		t.Fatalf("%d recurring events, want 1", len(series))
	}
	instances := 0
	for _, g := range groupsOf(m, "event") {
		if g["parent"] == series[0]["id"] {
			instances++
		}
	}
	if instances != 2 {
		t.Fatalf("the series has %d instances, want 2", instances)
	}
	if series[0]["parent"] != conference {
		t.Fatalf("the series is under %q, want its instances' category", series[0]["parent"])
	}
	cafeGroup := sourcesKeyed(m, cafe.Key)[0]["group"]
	if n := len(m.Table("RULE").Referencing("group", cafeGroup)); n != 0 {
		t.Fatalf("the cafe itself has %d rules; its audience holds them", n)
	}
	g, _ := m.Table("GROUP").Get(cafeGroup)
	audience, _ := m.Table("GROUP").Get(g["audience"])
	if audience["parent"] != cafeGroup || audience["name"] != "Hummingbirds CAFE Audience" {
		t.Fatalf("the cafe's audience is %v", audience)
	}
	rules := m.Table("RULE").Referencing("group", audience["id"])
	if len(rules) != 1 || rules[0]["target"] != hummingbirds || rules[0]["replace_with"] != "parents" {
		t.Fatalf("the cafe's audience's rules are %v", rules)
	}
	days := groupsOf(m, "day")
	if len(days) != 1 || days[0]["start"] != "2026-10-09" {
		t.Fatalf("days %v, want one on 2026-10-09", days)
	}
	if dayType, _ := m.Table("GROUP").Get(days[0]["parent"]); dayType["name"] != "Early Dismissal" || dayType["kind"] != "category" {
		t.Fatalf("the day is under %v, want its day type", dayType)
	}
	if parts := len(m.Table("GROUP").Referencing("parent", days[0]["id"])); parts != len(DayTemplates["Early Dismissal"]) {
		t.Fatalf("the early dismissal day has %d parts", parts)
	}
	if rules := m.Table("RULE").Referencing("group", days[0]["id"]); len(rules) != 1 || rules[0]["target"] != hummingbirds {
		t.Fatalf("the day's rules are %v", rules)
	}

	rows := s.Model().calendarRows()
	v, _ := NewVocabulary(rows)
	feed := []GoogleEvent{cafe, early, first, second}
	if pending := GoogleToClassify(rows, v, feed); len(pending) != 0 {
		t.Fatalf("an unchanged feed asks to classify %v", pending)
	}
	if edits := GooglePlan(rows, v, feed, from, to, nil, nil); len(edits) != 0 {
		t.Fatalf("an unchanged feed plans %v", edits)
	}

	sync([]GoogleEvent{cafe, second})
	m = s.Model()
	if n := len(eventsOf(m, false)) - before; n != 2 {
		t.Fatalf("%d events left after two left the feed, want 2", n)
	}
	if n := len(groupsOf(m, "day")) + len(groupsOf(m, "day_part")); n != 0 {
		t.Fatalf("%d days and parts outlived their event", n)
	}
	if n := len(eventsOf(m, true)); n != 1 {
		t.Fatalf("the recurring event went with one instance left: %d", n)
	}

	sync([]GoogleEvent{cafe})
	if n := len(eventsOf(s.Model(), true)); n != 0 {
		t.Fatalf("a recurring event with no instances stayed: %d", n)
	}
}

func matchedNow(rows CalendarRows, v *Vocabulary, it CalendarItem, into string) map[string]googleMatch {
	return map[string]googleMatch{it.Key: {into: into, asked: newCalendarPlan(rows, v).matchHash(it)}}
}

func TestAnActivityChangedWhileClaudeAnswersIsAskedAboutAgain(t *testing.T) {
	const night = "grp00000000512"
	google := GoogleEvent{CalendarItem: CalendarItem{Key: "inight@google", Title: "International Night!", Start: "2027-02-05 17:00", End: "2027-02-05 21:00"}}
	feed := []GoogleEvent{google}
	from, to := feedWindow(testNow)
	classified := map[string]Classification{google.Key: {Classrooms: []string{hummingbirds}, Who: "families"}}
	for _, answer := range []string{"", night} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("into %q, held %v", answer, held), func(t *testing.T) {
				s, _, _ := calendarSample(t)
				v, err := NewVocabulary(s.Model().calendarRows())
				if err != nil {
					t.Fatal(err)
				}
				if held {
					apply(t, s, GooglePlan(s.Model().calendarRows(), v, feed, from, to, classified, nil))
				}
				matched := matchedNow(s.Model().calendarRows(), v, google.CalendarItem, answer)
				apply(t, s, []Edit{{Set: night, Cells: map[string]any{"name": "International Night of Food"}}})
				apply(t, s, GooglePlan(s.Model().calendarRows(), v, feed, from, to, classified, matched))
				sources := sourcesKeyed(s.Model(), google.Key)
				if len(sources) != 1 || sources[0]["group"] == night {
					t.Fatalf("an answer about an activity since changed was used: %v", sources)
				}
				if again := GoogleToMatch(s.Model().calendarRows(), v, feed); len(again) != 1 {
					t.Fatalf("the event is not asked about again: %v", again)
				}
			})
		}
	}
}

func TestAGoogleEventMergesIntoTheActivityItIs(t *testing.T) {
	const night = "grp00000000512"
	s, _, _ := calendarSample(t)
	from, to := feedWindow(testNow)
	google := GoogleEvent{CalendarItem: CalendarItem{Key: "inight@google", Title: "International Night!", Start: "2027-02-05 17:00", End: "2027-02-05 21:00"}}
	sync := func(feed []GoogleEvent, into *string) {
		t.Helper()
		rows := s.Model().calendarRows()
		v, err := NewVocabulary(rows)
		if err != nil {
			t.Fatal(err)
		}
		classified := map[string]Classification{}
		for _, it := range GoogleToClassify(rows, v, feed) {
			classified[it.Key] = Classification{Classrooms: []string{hummingbirds}, Who: "families"}
		}
		matched := map[string]googleMatch{}
		if into != nil {
			matched = matchedNow(rows, v, google.CalendarItem, *into)
		}
		apply(t, s, GooglePlan(rows, v, feed, from, to, classified, matched))
	}
	toMatch := func(feed []GoogleEvent) []string {
		t.Helper()
		rows := s.Model().calendarRows()
		v, _ := NewVocabulary(rows)
		keys := []string{}
		for _, it := range GoogleToMatch(rows, v, feed) {
			keys = append(keys, it.Key)
		}
		return keys
	}

	sync([]GoogleEvent{google}, new(""))
	event := sourcesKeyed(s.Model(), google.Key)[0]["group"]
	if g, _ := s.Model().Table("GROUP").Get(event); g["kind"] != "event" {
		t.Fatalf("an unmatched event made %v", g)
	}
	if keys := toMatch([]GoogleEvent{google}); len(keys) != 0 {
		t.Fatalf("an event asked about already is asked again: %v", keys)
	}
	moved := apply(t, s, []Edit{
		{Insert: "GROUP", As: "going", Row: map[string]any{"posting": "none", "replying": "none", "kind": "group", "parent": event, "name": "International Night! Going", "status": "open"}},
		{Set: event, Cells: map[string]any{"rsvp_yes": "@going"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@going", "person": parent, "member": "yes"}},
		{Insert: "ALIAS", Row: map[string]any{"alias": "oldinight", "target": event, "hidden": true}},
	})
	apply(t, s, []Edit{{Set: night, Cells: map[string]any{"name": "International Night of Food"}}})
	if keys := toMatch([]GoogleEvent{google}); len(keys) != 1 {
		t.Fatalf("a changed activity on the event's date asks nothing again: %v", keys)
	}

	sync([]GoogleEvent{google}, new(night))
	m := s.Model()
	if m.Has(event) {
		t.Fatalf("the event %s outlived its merge into the activity", event)
	}
	sources := sourcesKeyed(m, google.Key)
	if len(sources) != 1 || sources[0]["group"] != night {
		t.Fatalf("the google source is %v, want it on the activity", sources)
	}
	g, _ := m.Table("GROUP").Get(night)
	if g["name"] != "International Night of Food" || g["start"] != "2027-02-05 17:30" || g["parent"] != "grp00000000511" {
		t.Fatalf("the activity took the event's cells: %v", g)
	}
	if g["rsvp_yes"] != moved[0] || !m.Has(moved[2]) {
		t.Fatalf("the activity's going group is %q, want the event's %s with its answer", g["rsvp_yes"], moved[0])
	}
	if a, _ := m.Table("ALIAS").Get(moved[3]); a["target"] != night {
		t.Fatalf("the event's old address names %q", a["target"])
	}

	google.Title, google.End = "International Night 2027", "2027-02-05 22:00"
	sync([]GoogleEvent{google}, nil)
	if g, _ := s.Model().Table("GROUP").Get(night); g["name"] != "International Night of Food" || g["end"] != "2027-02-05 22:00" {
		t.Fatalf("the activity's own name should stay and its end, which agreed with google, follow it: %v", g)
	}

	sync(nil, nil)
	if !s.Model().Has(night) || len(sourcesKeyed(s.Model(), google.Key)) != 0 {
		t.Fatal("the activity went with its google source, or the source stayed")
	}
}

func TestANewGoogleEventJoinsItsActivity(t *testing.T) {
	const night = "grp00000000512"
	s, _, _ := calendarSample(t)
	from, to := feedWindow(testNow)
	google := GoogleEvent{CalendarItem: CalendarItem{Key: "inight@google", Title: "International Night", Start: "2027-02-05 17:00", End: "2027-02-05 21:00"}}
	rows := s.Model().calendarRows()
	v, _ := NewVocabulary(rows)
	before := len(eventsOf(s.Model(), false))
	apply(t, s, GooglePlan(rows, v, []GoogleEvent{google}, from, to, map[string]Classification{google.Key: {Classrooms: []string{hummingbirds}, Who: "families"}}, matchedNow(rows, v, google.CalendarItem, night)))
	if n := len(eventsOf(s.Model(), false)) - before; n != 0 {
		t.Fatalf("a matched event made %d events", n)
	}
	if sources := sourcesKeyed(s.Model(), google.Key); len(sources) != 1 || sources[0]["group"] != night || sources[0]["match"] == "" {
		t.Fatalf("the matched event's source is %v", sources)
	}
}

func TestAnImportedCellKeepsAHandCorrection(t *testing.T) {
	s, _, _ := calendarSample(t)
	from, to := feedWindow(testNow)
	cafe := GoogleEvent{CalendarItem: CalendarItem{Key: "a@google", Title: "Hummingbirds CAFE", Start: "2026-10-02 08:30", End: "2026-10-02 09:30"}}
	sync := func() {
		t.Helper()
		rows := s.Model().calendarRows()
		v, _ := NewVocabulary(rows)
		classified := map[string]Classification{}
		for _, it := range GoogleToClassify(rows, v, []GoogleEvent{cafe}) {
			classified[it.Key] = Classification{Classrooms: []string{hummingbirds}, Who: "parents"}
		}
		apply(t, s, GooglePlan(rows, v, []GoogleEvent{cafe}, from, to, classified, nil))
	}
	sync()
	event := sourcesKeyed(s.Model(), cafe.Key)[0]["group"]
	apply(t, s, []Edit{{Set: event, Cells: map[string]any{"name": "Hummingbirds CAFE in the Library"}}})
	cafe.Title, cafe.Location = "Hummingbirds Parent CAFE", "Room 4"
	sync()
	g, _ := s.Model().Table("GROUP").Get(event)
	if g["name"] != "Hummingbirds CAFE in the Library" || g["location"] != "Room 4" {
		t.Fatalf("after a hand correction the event reads %q at %q", g["name"], g["location"])
	}
}

func TestCelebrateIsNoCategoryToClassifyInto(t *testing.T) {
	s, _, _ := calendarSample(t)
	v, err := NewVocabulary(s.Model().calendarRows())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Events {
		if c.Title == "Celebrate" {
			t.Fatalf("the classifier is offered Celebrate: %v", v.Events)
		}
	}
	if !strings.Contains(v.classifierSystem(), "- Conference:") {
		t.Fatalf("the classifier is not offered Conference: %v", v.Events)
	}
}

func TestARemovedEventTakesItsAnswers(t *testing.T) {
	s, _, _ := calendarSample(t)
	from, to := feedWindow(testNow)
	cafe := GoogleEvent{CalendarItem: CalendarItem{Key: "a@google", Title: "Hummingbirds CAFE", Start: "2026-10-02 08:30", End: "2026-10-02 09:30"}}
	sync := func(feed []GoogleEvent) {
		t.Helper()
		rows := s.Model().calendarRows()
		v, err := NewVocabulary(rows)
		if err != nil {
			t.Fatal(err)
		}
		classified := map[string]Classification{}
		for _, it := range GoogleToClassify(rows, v, feed) {
			classified[it.Key] = Classification{Classrooms: []string{hummingbirds}, Who: "parents"}
		}
		apply(t, s, GooglePlan(rows, v, feed, from, to, classified, nil))
	}
	sync([]GoogleEvent{cafe})
	event := sourcesKeyed(s.Model(), cafe.Key)[0]["group"]
	answers := apply(t, s, []Edit{
		{Insert: "GROUP", As: "going", Row: map[string]any{"posting": "members", "replying": "members", "kind": "group", "parent": event, "name": "Hummingbirds CAFE Going", "status": "open"}},
		{Insert: "GROUP", As: "notGoing", Row: map[string]any{"posting": "members", "replying": "members", "kind": "group", "parent": event, "name": "Hummingbirds CAFE Not Going", "status": "open"}},
		{Set: event, Cells: map[string]any{"rsvp_yes": "@going", "rsvp_no": "@notGoing"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@going", "person": "per00000000002", "member": "yes"}},
	})
	g, _ := s.Model().Table("GROUP").Get(event)
	if g["audience"] == "" {
		t.Fatal("the event has no audience group")
	}
	linked := apply(t, s, []Edit{
		{Insert: "DOCUMENT", As: "flyer", Row: map[string]any{"kind": "file", "name": "CAFE flyer"}},
		{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": "@flyer", "group": g["audience"], "relation": "attached"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "group", "parent": answers[0], "name": "Bringing pastries", "status": "open"}},
	})
	sync(nil)
	m := s.Model()
	if !m.Has(linked[0]) {
		t.Error("the event took the document linked to it")
	}
	for _, id := range []string{event, answers[0], answers[1], answers[3], g["audience"], linked[1], linked[2]} {
		if m.Has(id) {
			t.Errorf("%s outlived its event leaving the feed", id)
		}
	}
}

func TestOneDayPerDateTypeAndClassrooms(t *testing.T) {
	s, ospreys, _ := calendarSample(t)
	calendar := apply(t, s, []Edit{{Insert: "DOCUMENT", Row: map[string]any{"kind": "calendar"}}})[0]
	from, to := feedWindow(testNow)
	both := []string{hummingbirds, ospreys}
	every := []string{}
	for _, g := range groupsOf(s.Model(), "classroom") {
		every = append(every, g["id"])
	}
	early := GoogleEvent{CalendarItem: CalendarItem{Key: "early@google", Title: "Early dismissal", Start: "2026-10-07", End: "2026-10-07", AllDay: true}}
	google := func(feed []GoogleEvent) {
		t.Helper()
		rows := s.Model().calendarRows()
		v, err := NewVocabulary(rows)
		if err != nil {
			t.Fatal(err)
		}
		apply(t, s, GooglePlan(rows, v, feed, from, to, map[string]Classification{early.Key: {Classrooms: every, Who: "families", DayType: "Early Dismissal"}}, nil))
	}
	pdf := func() {
		t.Helper()
		rows := s.Model().calendarRows()
		v, _ := NewVocabulary(rows)
		cal := YearCalendar{Document: calendar, Year: "2026-2027", Hash: "reading", Entries: []YearEntry{
			{Key: "first", Title: "First day of school", Start: "2026-10-05", End: "2026-10-05", Classrooms: both, Marker: "first_day"},
			{Key: "last", Title: "Last day of school", Start: "2026-10-09", End: "2026-10-09", Classrooms: both, Marker: "last_day"},
		}, Shaded: []ShadedDay{{Date: "2026-10-07", DayType: "Early Dismissal"}}}
		classified := map[string]Classification{}
		for _, it := range PDFToClassify(rows, v, cal, nil) {
			classified[it.Key] = Classification{Who: "families"}
		}
		edits, err := PDFPlan(rows, v, cal, classified, nil)
		if err != nil {
			t.Fatal(err)
		}
		apply(t, s, edits)
	}
	onTheDay := func() []store.Row {
		out := []store.Row{}
		for _, d := range groupsOf(s.Model(), "day") {
			if d["start"] == "2026-10-07" {
				out = append(out, d)
			}
		}
		return out
	}

	google([]GoogleEvent{early})
	pdf()
	days := onTheDay()
	if len(days) != 1 {
		t.Fatalf("%d days on the early dismissal, want the feed's and the pdf's to share one", len(days))
	}
	if n := len(s.Model().Table("GROUP_SOURCE").Referencing("group", days[0]["id"])); n != 2 {
		t.Fatalf("the shared day has %d sources, want the feed's and the pdf's", n)
	}
	if n := len(s.Model().Table("GROUP").Referencing("parent", days[0]["id"])); n != len(DayTemplates["Early Dismissal"]) {
		t.Fatalf("the shared day has %d parts", n)
	}

	google(nil)
	after := onTheDay()
	if len(after) != 1 || after[0]["id"] != days[0]["id"] {
		t.Fatalf("the day the pdf still states went with the feed's event: %v", after)
	}
	if n := len(s.Model().Table("GROUP_SOURCE").Referencing("group", days[0]["id"])); n != 1 {
		t.Fatalf("the day has %d sources once the feed dropped it, want the pdf's", n)
	}

	google([]GoogleEvent{early})
	if after := onTheDay(); len(after) != 1 || after[0]["id"] != days[0]["id"] {
		t.Fatalf("the feed's event back made another day: %v", after)
	}
}

func TestPDFPlan(t *testing.T) {
	s, ospreys, _ := calendarSample(t)
	versions := apply(t, s, []Edit{
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "calendar"}},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "calendar"}},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "calendar"}},
	})
	first, second, third := versions[0], versions[1], versions[2]
	from, to := feedWindow(testNow)
	btsnGoogle := GoogleEvent{CalendarItem: CalendarItem{Key: "btsn@google", Title: "Back to School Night", Start: "2026-08-27", End: "2026-08-27", AllDay: true}}
	rows := s.Model().calendarRows()
	v, err := NewVocabulary(rows)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, s, GooglePlan(rows, v, []GoogleEvent{btsnGoogle}, from, to, map[string]Classification{btsnGoogle.Key: {Classrooms: []string{hummingbirds, ospreys}, Who: "parents"}}, nil))

	both := []string{hummingbirds, ospreys}
	year := func(doc string, entries ...YearEntry) YearCalendar {
		return YearCalendar{Document: doc, Year: "2026-2027", Hash: "reading", Entries: append([]YearEntry{
			{Key: "first", Title: "First day of school", Start: "2026-08-26", End: "2026-08-26", Classrooms: both, Marker: "first_day"},
			{Key: "last", Title: "Last day of school", Start: "2026-09-04", End: "2026-09-04", Classrooms: both, Marker: "last_day"},
			{Key: "k", Title: "K early dismissal", Start: "2026-09-02", End: "2026-09-02", DayType: "Early Dismissal", Classrooms: []string{hummingbirds}},
		}, entries...), Shaded: []ShadedDay{{Date: "2026-09-01", DayType: "No School"}}}
	}
	btsn := YearEntry{Key: "btsn", Title: "Back to School Night", Start: "2026-08-27", End: "2026-08-27", Classrooms: both}
	picnic := YearEntry{Key: "picnic", Title: "Picnic", Start: "2026-08-28", End: "2026-08-28", Classrooms: both}
	run := func(cal YearCalendar, matching bool) {
		t.Helper()
		rows := s.Model().calendarRows()
		v, _ := NewVocabulary(rows)
		matched := map[string][]string{}
		if matching {
			p := newCalendarPlan(rows, v)
			for _, e := range cal.Entries {
				for _, g := range p.googleOn(e) {
					if g["name"] == e.Title {
						matched[e.Key] = append(matched[e.Key], g["id"])
					}
				}
			}
		}
		classified := map[string]Classification{}
		for _, it := range PDFToClassify(rows, v, cal, matched) {
			classified[it.Key] = Classification{Who: "families"}
		}
		edits, err := PDFPlan(rows, v, cal, classified, matched)
		if err != nil {
			t.Fatal(err)
		}
		apply(t, s, edits)
	}

	run(year(first, btsn, picnic), false)
	btsnGroup := sourcesKeyed(s.Model(), btsnGoogle.Key)[0]["group"]
	twins := 0
	for _, g := range groupsOf(s.Model(), "event") {
		if g["name"] == btsn.Title {
			twins++
		}
	}
	if twins != 2 {
		t.Fatalf("%d Back to School Nights with no match, want the feed's and a pdf twin", twins)
	}
	run(year(first, btsn, picnic), true)
	m := s.Model()
	days := groupsOf(m, "day")
	if len(days) != 9 {
		t.Fatalf("%d days, want 9: eight school days, one split for kindergarten", len(days))
	}
	byDate := map[string][]store.Row{}
	for _, d := range days {
		byDate[d["start"]] = append(byDate[d["start"]], d)
	}
	if len(byDate["2026-09-02"]) != 2 || len(byDate["2026-09-01"]) != 1 || byDate["2026-09-01"][0]["name"] != "No School" {
		t.Fatalf("days by date %v", byDate)
	}
	markers := 0
	for _, src := range m.Table("GROUP_SOURCE").All() {
		if src["marker"] != "" {
			markers++
		}
	}
	if markers != 2 {
		t.Fatalf("%d marked days, want 2", markers)
	}
	if n := len(m.Table("GROUP_SOURCE").Referencing("group", btsnGroup)); n != 2 {
		t.Fatalf("Back to School Night has %d sources, want the feed's and the pdf's", n)
	}
	twins = 0
	for _, g := range groupsOf(m, "event") {
		if g["name"] == btsn.Title {
			twins++
		}
	}
	if twins != 1 {
		t.Fatalf("%d Back to School Nights once matched, want the twin gone", twins)
	}
	events := len(groupsOf(m, "event"))
	picnicGroup := ""
	for _, g := range groupsOf(m, "event") {
		if g["name"] == picnic.Title {
			picnicGroup = g["id"]
		}
	}
	oldID := apply(t, s, []Edit{{Insert: "ALIAS", Row: map[string]any{"alias": "oldpicnicid", "target": picnicGroup}}})[0]
	dayIDs := func() map[string]string {
		out := map[string]string{}
		for _, d := range groupsOf(s.Model(), "day") {
			rules := []string{}
			for _, r := range s.Model().Table("RULE").Referencing("group", d["id"]) {
				rules = append(rules, r["target"])
			}
			out[d["start"]+" "+d["name"]+" "+strings.Join(rules, ",")] = d["id"]
		}
		return out
	}
	before := dayIDs()

	run(year(second, btsn), true)
	if after := dayIDs(); !maps.Equal(after, before) {
		t.Fatalf("a new version with the same days remade them:\nbefore %v\nafter  %v", before, after)
	}
	m = s.Model()
	if n := len(groupsOf(m, "event")); n != events-1 {
		t.Fatalf("%d events after the picnic left the pdf, want %d", n, events-1)
	}
	if _, ok := m.Table("ALIAS").Get(oldID); ok {
		t.Fatal("the old ID naming the picnic outlived it")
	}
	if _, ok := m.Table("GROUP").Get(btsnGroup); !ok {
		t.Fatal("Back to School Night went with the old version")
	}
	for _, src := range m.Table("GROUP_SOURCE").All() {
		if src["document"] == first {
			t.Fatalf("a source still names the old version: %v", src)
		}
	}
	if n := len(groupsOf(m, "day")); n != 9 {
		t.Fatalf("%d days after the new version, want 9", n)
	}

	shaded := year(third, btsn)
	shaded.Shaded = append(shaded.Shaded, ShadedDay{Date: "2026-09-03", DayType: "No School"})
	run(shaded, true)
	after := dayIDs()
	for key, id := range before {
		if strings.HasPrefix(key, "2026-09-03 ") {
			if after[key] != "" {
				t.Fatalf("the regular day on a newly shaded date stayed: %s", key)
			}
			continue
		}
		if after[key] != id {
			t.Fatalf("the day %s changed from %s to %s when another date was shaded", key, id, after[key])
		}
	}
	if after["2026-09-03 No School "] == "" {
		t.Fatalf("no No School day on the newly shaded date: %v", after)
	}
	for _, src := range s.Model().Table("GROUP_SOURCE").All() {
		if src["document"] != "" && src["document"] != third {
			t.Fatalf("a source still names an old version: %v", src)
		}
	}
}
