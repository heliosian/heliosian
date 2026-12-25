package db

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"heliosian/internal/access"
	"heliosian/internal/store"
)

type stagedTrigger struct {
	table string
	fire  func(m *Model, c Change) ([]Edit, error)
}

type committedTrigger struct {
	table string
	to    inboxName
}

var stagedTriggers = []stagedTrigger{
	{table: "PERSON", fire: schoolGroups},
	{table: "MEMBER", fire: studentSchoolGroups},
	{table: "PERSON", fire: personFamilyNames},
	{table: "MEMBER", fire: memberFamilyName},
	{table: "PHOTO", fire: photoNotReady},
	{table: "PERSON", fire: madeNotMade},
	{table: "GROUP", fire: madeNotMade},
	{table: "GROUP", fire: servingNames},
	{table: "GROUP", fire: servingFollows},
	{table: "GROUP", fire: celebrationFromInvitation},
	{table: "GROUP", fire: groupSlugMoved},
	{table: "GROUP", fire: hiddenFor},
	{table: "GROUP", fire: answerGroups},
	{table: "GROUP", fire: designChecked},
	{table: "INVITE_PAGE", fire: madeNotMade},
	{table: "THEME_PICTURE", fire: madeNotMade},
	{table: "THEME", fire: themeChecked},
	{table: "INVITE_PAGE", fire: pageBackgroundChecked},
	{table: "CELEBRATION_PAGE", fire: celebrationPageChecked},
	{table: "MEMBER", fire: oneAnswer},
	{table: "MEMBER", fire: activityGuestExcluded},
	{table: "DOCUMENT", fire: wikiAddressMoved},
	{table: "MESSAGE", fire: postDocument},
	{table: "DOCUMENT", fire: postSentTo},
	{table: "DOCUMENT", fire: thumbnailStale},
	{table: "DOCUMENT", fire: documentSuperseded},
	{table: "SAVED_SEARCH", fire: savedSearchSlugs},
}

// Staged before the row's own delete; a blank table is every table.
var deleteTriggers = []stagedTrigger{
	{fire: aliasesGone},
	{table: "DOCUMENT", fire: wikiPageGone},
	{table: "DOCUMENT", fire: deleteReferencing("TODO", "document")},
	{table: "DOCUMENT", fire: deleteReferencing("DOCUMENT_GROUP", "document")},
	{table: "DOCUMENT", fire: deleteReferencing("PHOTO", "document")},
	{table: "TODO", fire: deleteReferencing("TODO_MARK", "todo")},
	{table: "GROUP", fire: servingGone},
	{table: "GROUP", fire: deleteReferencing("QUESTION", "group")},
	{table: "GROUP", fire: deleteReferencing("ANSWER", "family")},
	{table: "QUESTION", fire: deleteReferencing("ANSWER", "question")},
	{table: "GROUP", fire: deleteReferencing("COMMENT", "group")},
	{table: "GROUP", fire: deleteReferencing("INVITE_PAGE", "group")},
	{table: "GROUP", fire: deleteReferencing("CELEBRATION_PAGE", "group")},
	{table: "GROUP", fire: deleteReferencing("PHOTO", "group")},
	{table: "GROUP", fire: deleteReferencing("PHOTO", "highlight")},
	{table: "THEME", fire: themeInUse},
	{table: "THEME", fire: deleteReferencing("THEME_PICTURE", "theme")},
	{table: "COMMENT", fire: deleteReferencing("COMMENT", "reply_to")},
}

var committedTriggers = []committedTrigger{
	{table: "MEMBER", to: mailInbox},
	{table: "GROUP", to: mailInbox},
	{table: "PHOTO", to: picturesInbox},
	{table: "PERSON", to: picturesInbox},
	{table: "GROUP", to: picturesInbox},
	{table: "INVITE_PAGE", to: picturesInbox},
	{table: "THEME_PICTURE", to: picturesInbox},
	{table: "GROUP", to: searchInbox},
	{table: "PERSON", to: searchInbox},
	{table: "DOCUMENT", to: searchInbox},
	{table: "CONTENT", to: searchInbox},
	{table: "PERSON", to: consentInbox},
	{table: "MEMBER", to: consentInbox},
	{table: "GROUP", to: consentInbox},
	{table: "DOCUMENT", to: fetchInbox},
	{table: "DOCUMENT", to: classifyInbox},
	{table: "DOCUMENT_GROUP", to: classifyInbox},
	{table: "DOCUMENT", to: digestInbox},
	{table: "DOCUMENT_GROUP", to: digestInbox},
	{table: "DOCUMENT", to: extractInbox},
	{table: "CONTENT", to: extractInbox},
	{table: "DOCUMENT", to: thumbnailInbox},
	{table: "CONTENT", to: thumbnailInbox},
	{table: "GROUP", to: geocodeInbox},
	{table: "GEOCODE", to: geocodeInbox},
	{table: "PERSON", to: warmInbox},
	{table: "PERSON_EMAIL", to: warmInbox},
	{table: "PHOTO", to: warmInbox},
	{table: "PERSON_SETTING", to: warmInbox},
	{table: "BIRTHDAY_YEAR", to: warmInbox},
	{table: "SAVED_SEARCH", to: warmInbox},
	{table: "GROUP", to: warmInbox},
	{table: "GROUP_SOURCE", to: warmInbox},
	{table: "MEMBER", to: warmInbox},
	{table: "RULE", to: warmInbox},
	{table: "MEMBER", to: inviteInbox},
	{table: "RULE", to: inviteInbox},
	{table: "GROUP", to: inviteInbox},
	{table: "PERSON", to: inviteInbox},
	{table: "MESSAGE", to: inviteInbox},
	{table: "RECIPIENT", to: inviteInbox},
	{table: "COMMENT", to: inviteInbox},
	{table: "PAYMENT", to: inviteInbox},
	{table: "BIRTHDAY_YEAR", to: birthdayInbox},
	{table: "PERSON", to: birthdayInbox},
	{table: "GROUP", to: birthdayInbox},
	{table: "SETTING", to: birthdayInbox},
}

func committedInboxes(s *Store, table string) []*inbox {
	out := []*inbox{}
	for _, t := range committedTriggers {
		if t.table == table {
			out = append(out, s.Model().services.inbox(t.to))
		}
	}
	if table == "CONTENT" || len(contentReferences[table]) > 0 {
		out = append(out, s.Model().services.inbox(sweepInbox))
	}
	return out
}

func receivedPost(row store.Row) bool {
	return row != nil && row["direction"] == "in" && row["kind"] == "post"
}

func postDocument(m *Model, c Change) ([]Edit, error) {
	if !receivedPost(c.New) || c.New["content"] == "" || c.New["state"] != postSent {
		return nil, nil
	}
	if c.Old != nil && c.Old["content"] != "" && c.Old["state"] == postSent {
		return nil, nil
	}
	if len(m.Table("DOCUMENT").Referencing("message", c.New["id"])) > 0 {
		return nil, nil
	}
	row := map[string]any{"kind": "mail", "content": c.New["content"], "message": c.New["id"]}
	for column, from := range map[string]string{"name": "subject", "published": "created", "author": "from_person"} {
		if v := c.New[from]; v != "" {
			row[column] = v
		}
	}
	return []Edit{{Insert: "DOCUMENT", Row: row}}, nil
}

func postSentTo(m *Model, c Change) ([]Edit, error) {
	if c.Old != nil || c.New == nil || c.New["message"] == "" {
		return nil, nil
	}
	post, ok := m.Table("MESSAGE").Get(c.New["message"])
	if !ok || !receivedPost(post) || post["group"] == "" {
		return nil, nil
	}
	if _, held := m.Table("DOCUMENT_GROUP").Find(c.New["id"], post["group"], "sent_to"); held {
		return nil, nil
	}
	return []Edit{{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": c.New["id"], "group": post["group"], "relation": "sent_to"}}}, nil
}

func wikiAddressMoved(m *Model, c Change) ([]Edit, error) {
	if c.Old == nil || c.New == nil || c.Old["kind"] != "wiki" {
		return nil, nil
	}
	old := m.wikiPath(c.Old["parent"], wikiSegment(c.Old))
	if strings.EqualFold(old, m.wikiPath(c.New["parent"], wikiSegment(c.New))) {
		return nil, nil
	}
	now := wikiPathPrefix + c.New["id"]
	if row, ok := m.Table("REDIRECT").Find("wiki", old); ok {
		if row["new"] == now {
			return nil, nil
		}
		return []Edit{{Set: row["id"], Cells: map[string]any{"new": now}}}, nil
	}
	return []Edit{{Insert: "REDIRECT", Row: map[string]any{"app": "wiki", "old": old, "new": now}}}, nil
}

func groupSlugMoved(m *Model, c Change) ([]Edit, error) {
	if c.Old == nil || c.New == nil || c.Old["slug"] == "" || strings.EqualFold(c.Old["slug"], c.New["slug"]) {
		return nil, nil
	}
	old := strings.ToLower(c.Old["slug"])
	if _, taken := m.Table("ALIAS").Find(old); taken {
		return nil, nil
	}
	return []Edit{{Insert: "ALIAS", Row: map[string]any{"alias": old, "target": c.New["id"], "hidden": true}}}, nil
}

func oneAnswer(m *Model, c Change) ([]Edit, error) {
	if c.New == nil || c.New["member"] != "yes" || (c.Old != nil && c.Old["member"] == "yes") {
		return nil, nil
	}
	groups := m.Table("GROUP")
	writes := []Edit{}
	for _, joined := range answerColumns {
		for _, answered := range groups.Referencing(joined.column, c.New["group"]) {
			if answered["kind"] == "activity" && m.keptOff(answered, c.New["person"]) {
				return nil, access.Forbidden("a person kept off this activity cannot answer its invitation")
			}
			for _, other := range answerColumns {
				if other.column == joined.column || answered[other.column] == "" {
					continue
				}
				if row, ok := m.Table("MEMBER").Find(answered[other.column], c.New["person"]); ok {
					writes = append(writes, Edit{Delete: row["id"]})
				}
			}
		}
	}
	return writes, nil
}

func activityGuestExcluded(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	g, _ := m.Table("GROUP").Get(c.New["group"])
	if g["kind"] != "activity" || !m.keptOff(g, c.New["person"]) {
		return nil, nil
	}
	return m.clearAnswerEdits(g, c.New["person"]), nil
}

func servingNames(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	writes := []Edit{}
	for _, column := range servingColumns {
		id := c.New[column]
		if id == "" || id == c.New["id"] {
			continue
		}
		g, _ := m.Table("GROUP").Get(id)
		unnamed := g["kind"] == "group" && g["name"] == ""
		follows := c.Old != nil && g["name"] == servingName(c.Old["name"], column)
		if name := servingName(c.New["name"], column); (unnamed || follows) && g["name"] != name {
			writes = append(writes, Edit{Set: id, Cells: map[string]any{"name": name}})
		}
	}
	return writes, nil
}

func servingFollows(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	writes := []Edit{}
	for _, s := range servingGroups {
		g, ok := m.Table("GROUP").Get(c.New[s.column])
		if !ok {
			continue
		}
		attached := c.Old[s.column] != g["id"]
		cells := map[string]any{}
		for column, from := range s.follows {
			if (attached || c.Old[from] != c.New[from]) && g[column] != c.New[from] {
				cells[column] = c.New[from]
			}
		}
		if len(cells) > 0 {
			writes = append(writes, Edit{Set: g["id"], Cells: cells})
		}
	}
	return writes, nil
}

func invitationCells(event store.Row) map[string]string {
	place := event["place"]
	if place == "" {
		place = event["location"]
	}
	return map[string]string{
		"name": event["name"], "subtitle": event["subtitle"], "start": event["start"], "end": event["end"], "all_day": event["all_day"],
		"location": place, "address_override": event["location"],
	}
}

func celebrationFromInvitation(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	groups := m.Table("GROUP")
	pairs := [][2]store.Row{}
	switch c.New["kind"] {
	case "event":
		for _, celebration := range m.celebrationsForInvitation(c.New["id"]) {
			pairs = append(pairs, [2]store.Row{celebration, c.New})
		}
	case "celebration":
		if c.New["invitation"] == "" {
			return nil, nil
		}
		event, ok := groups.Get(c.New["invitation"])
		if !ok || event["kind"] != "event" {
			return nil, nil
		}
		pairs = append(pairs, [2]store.Row{c.New, event})
	}
	writes := []Edit{}
	for _, pair := range pairs {
		cells := map[string]any{}
		for column, value := range invitationCells(pair[1]) {
			if pair[0][column] != value {
				cells[column] = value
			}
		}
		if len(cells) > 0 {
			writes = append(writes, Edit{Set: pair[0]["id"], Cells: cells})
		}
	}
	return writes, nil
}

var hideKinds = []string{"event", "party", "activity"}

func hiddenFor(_ *Model, c Change) ([]Edit, error) {
	if c.Old != nil || c.New == nil || !slices.Contains(hideKinds, c.New["kind"]) || c.New["hidden_for"] != "" {
		return nil, nil
	}
	return []Edit{
		{Insert: "GROUP", As: "hidden", Row: map[string]any{
			"kind": "group", "status": "open", "listed": false,
			"posting": "none", "replying": "none", "join": "self",
		}},
		{Set: c.New["id"], Cells: map[string]any{"hidden_for": "@hidden"}},
	}, nil
}

func answerGroups(_ *Model, c Change) ([]Edit, error) {
	if c.New == nil || c.New["kind"] != "event" {
		return nil, nil
	}
	if c.Old != nil && (c.New["maybe"] != "Yes" || c.New["rsvp_maybe"] != "") {
		return nil, nil
	}
	return answerGroupEdits(c.New), nil
}

func answerGroupEdits(g store.Row) []Edit {
	writes := []Edit{}
	for _, answer := range answerColumns {
		if g[answer.column] != "" || (answer.word == "maybe" && g["maybe"] != "Yes") {
			continue
		}
		writes = append(writes,
			Edit{Insert: "GROUP", As: answer.column, Row: map[string]any{
				"kind": "group", "parent": g["id"], "status": "open", "listed": true,
				"posting": "none", "replying": "none",
			}},
			Edit{Set: g["id"], Cells: map[string]any{answer.column: "@" + answer.column}},
		)
	}
	return writes
}

// Anyone still in a group left out here stops the delete, as a ticket does: their row still names it.
func takesPeople(kind, column string) bool {
	answers := slices.ContainsFunc(answerColumns, func(a struct{ column, word string }) bool { return a.column == column })
	return column == "hidden_for" || answers && (kind == "party" || kind == "activity")
}

func servingGone(m *Model, c Change) ([]Edit, error) {
	writes := []Edit{}
	for _, column := range servingColumns {
		g, ok := m.Table("GROUP").Get(c.Old[column])
		if !ok || g["parent"] != c.Old["id"] && column != "hidden_for" {
			continue
		}
		held := m.Table("RULE").Referencing("group", g["id"])
		if takesPeople(c.Old["kind"], column) {
			held = append(held, m.Table("MEMBER").Referencing("group", g["id"])...)
		}
		for _, row := range held {
			writes = append(writes, Edit{Delete: row["id"]})
		}
		writes = append(writes, Edit{Delete: g["id"]})
	}
	return writes, nil
}

func deleteReferencing(table, column string) func(*Model, Change) ([]Edit, error) {
	return func(m *Model, c Change) ([]Edit, error) {
		writes := []Edit{}
		for _, row := range m.Table(table).Referencing(column, c.Old["id"]) {
			writes = append(writes, Edit{Delete: row["id"]})
		}
		return writes, nil
	}
}

func aliasesGone(m *Model, c Change) ([]Edit, error) {
	if c.Table == "ALIAS" {
		return nil, nil
	}
	writes := []Edit{}
	for _, row := range m.Table("ALIAS").Referencing("target", c.Old["id"]) {
		writes = append(writes, Edit{Delete: row["id"]})
	}
	return writes, nil
}

func beforeDelete(s *Store, tx *store.Tx[Model], c Change, where string) ([]Change, error) {
	staged := []Change{}
	for _, t := range deleteTriggers {
		if t.table != "" && t.table != c.Table {
			continue
		}
		m, err := s.Built(tx)
		if err != nil {
			return nil, err
		}
		writes, err := t.fire(m, c)
		if err != nil {
			return nil, access.Invalid("%s: %v", where, err)
		}
		names := map[string]string{}
		for _, w := range writes {
			id, before, err := stageWrite(s, tx, w, where, names, true, unchecked)
			if err != nil {
				return nil, err
			}
			if w.As != "" {
				names[w.As] = id
			}
			staged = append(staged, before)
		}
	}
	return staged, nil
}

func inOrder(c Change) []Change {
	out := []Change{}
	for _, b := range c.Before {
		out = append(out, inOrder(b)...)
	}
	return append(out, c)
}

func personFamilyNames(m *Model, c Change) ([]Edit, error) {
	if c.Old != nil && c.New != nil && !slices.ContainsFunc([]string{"vc_name_long", "name_long_override", "hidden", "deactivated", "consent", "source"}, func(col string) bool { return c.Old[col] != c.New[col] }) {
		return nil, nil
	}
	p := c.New
	if p == nil {
		p = c.Old
	}
	families := []string{}
	for _, row := range m.Table("MEMBER").Referencing("person", p["id"]) {
		families = append(families, row["group"])
	}
	return m.renameFamilies(families), nil
}

func memberFamilyName(m *Model, c Change) ([]Edit, error) {
	if c.Old != nil && c.New != nil && !slices.ContainsFunc([]string{"group", "person", "member"}, func(col string) bool { return c.Old[col] != c.New[col] }) {
		return nil, nil
	}
	families := []string{}
	for _, row := range []store.Row{c.Old, c.New} {
		if row == nil {
			continue
		}
		families = append(families, row["group"])
		for _, other := range m.Table("MEMBER").Referencing("person", row["person"]) {
			families = append(families, other["group"])
		}
	}
	return m.renameFamilies(families), nil
}

func (m *Model) renameFamilies(groups []string) []Edit {
	slices.Sort(groups)
	writes := []Edit{}
	for _, id := range slices.Compact(groups) {
		g, ok := m.Table("GROUP").Get(id)
		if !ok || g["kind"] != "family" {
			continue
		}
		if name := m.familyName(id); name != g["name"] {
			writes = append(writes, Edit{Set: id, Cells: map[string]any{"name": name}})
		}
	}
	return writes
}

func (m *Model) familyName(group string) string {
	students := m.students()
	order := []string{}
	for _, first := range []bool{true, false} {
		for _, row := range m.Table("MEMBER").Referencing("group", group) {
			if row["member"] == "yes" && students[row["person"]] == first {
				order = append(order, row["person"])
			}
		}
	}
	found := []string{}
	for _, id := range order {
		p, ok := m.Table("PERSON").Get(id)
		if !ok || !named(p) {
			continue
		}
		fields := strings.Fields(p["name_long"])
		if len(fields) == 0 {
			continue
		}
		s := fields[len(fields)-1]
		if !slices.ContainsFunc(found, func(n string) bool { return strings.EqualFold(n, s) }) {
			found = append(found, s)
		}
	}
	kept := []string{}
	for _, s := range found {
		within := slices.ContainsFunc(found, func(other string) bool {
			return !strings.EqualFold(other, s) && slices.ContainsFunc(strings.Split(other, "-"), func(part string) bool { return strings.EqualFold(part, s) })
		})
		if !within {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, " & ") + " Family"
}

func named(p store.Row) bool {
	return p["hidden"] != "Yes" && p["deactivated"] == "" && (p["source"] == "guest" || p["consent"] == "listed")
}

func photoNotReady(_ *Model, c Change) ([]Edit, error) {
	if c.Old == nil || c.New == nil || c.New["ready"] == "" {
		return nil, nil
	}
	if !slices.ContainsFunc(photoInputs, func(col string) bool { return c.Old[col] != c.New[col] }) {
		return nil, nil
	}
	return []Edit{{Set: c.New["id"], Cells: map[string]any{"ready": ""}}}, nil
}

func thumbnailStale(m *Model, c Change) ([]Edit, error) {
	if c.Old == nil || c.New == nil || c.Old["content"] == c.New["content"] {
		return nil, nil
	}
	edits := []Edit{}
	if c.New["thumbnail"] != "" || c.New["thumbnailed"] != "" || c.New["rendered"] != "" || c.New["page_count"] != "" {
		edits = append(edits, Edit{Set: c.New["id"], Cells: map[string]any{"thumbnail": "", "thumbnailed": "", "page_count": "", "rendered": ""}})
	}
	for _, child := range m.Table("DOCUMENT").Referencing("parent", c.New["id"]) {
		if child["relation"] == "page" {
			edits = append(edits, Edit{Delete: child["id"]})
		}
	}
	return edits, nil
}

func madeNotMade(_ *Model, c Change) ([]Edit, error) {
	if c.Old == nil || c.New == nil {
		return nil, nil
	}
	blank := map[string]any{}
	for _, m := range madeColumns {
		if m.table == c.Table && c.New[m.made] != "" && c.Old[m.original] != c.New[m.original] {
			blank[m.made] = ""
		}
	}
	if len(blank) == 0 {
		return nil, nil
	}
	return []Edit{{Set: c.New["id"], Cells: blank}}, nil
}

func unchecked(*Model, Change) error {
	return nil
}

func fire(s *Store, tx *store.Tx[Model], c Change, env Env, where string) error {
	for pending := inOrder(c); len(pending) > 0; {
		next := pending[0]
		pending = pending[1:]
		wikiTouched(tx, next)
		for _, in := range committedInboxes(s, next.Table) {
			s.Model().services.collect(tx, in, delivery{change: next, env: env})
		}
		for _, t := range stagedTriggers {
			if t.table != next.Table {
				continue
			}
			m, err := s.Built(tx)
			if err != nil {
				return err
			}
			writes, err := t.fire(m, next)
			if err != nil {
				return access.Invalid("%s: %v", where, err)
			}
			names := map[string]string{}
			for _, w := range writes {
				id, c, err := stageWrite(s, tx, w, where, names, true, unchecked)
				if err != nil {
					return err
				}
				if w.As != "" {
					names[w.As] = id
				}
				pending = append(pending, inOrder(c)...)
			}
		}
	}
	return nil
}

var (
	schoolKinds   = []string{"classroom", "crew", "grade", "gradeband", "department"}
	schoolColumns = []string{"grade_override", "vc_grade", "classroom_override", "vc_classroom", "crew_override", "vc_crew", "department_override", "vc_department", "deactivated"}
)

func schoolGroups(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	if c.Old != nil && !slices.ContainsFunc(schoolColumns, func(col string) bool { return c.Old[col] != c.New[col] }) {
		return nil, nil
	}
	want, err := m.schoolGroupsOf(c.New)
	if err != nil {
		return nil, err
	}
	person := c.New["id"]
	groups := m.Table("GROUP")
	writes := []Edit{}
	for _, row := range m.Table("MEMBER").Referencing("person", person) {
		g, _ := groups.Get(row["group"])
		if !slices.Contains(schoolKinds, g["kind"]) {
			continue
		}
		if !want[row["group"]] {
			writes = append(writes, Edit{Delete: row["id"]})
			continue
		}
		delete(want, row["group"])
		if row["member"] != "yes" {
			writes = append(writes, Edit{Set: row["id"], Cells: map[string]any{"member": "yes"}})
		}
	}
	for _, group := range slices.Sorted(maps.Keys(want)) {
		writes = append(writes, Edit{Insert: "MEMBER", Row: map[string]any{"group": group, "person": person, "member": "yes"}})
	}
	return writes, nil
}

func studentSchoolGroups(m *Model, c Change) ([]Edit, error) {
	people := map[string]bool{}
	for _, row := range []store.Row{c.Old, c.New} {
		if row == nil {
			continue
		}
		g, _ := m.Table("GROUP").Get(row["group"])
		if g["kind"] == "group" && g["slug"] == "students" {
			people[row["person"]] = true
		}
	}
	writes := []Edit{}
	for _, id := range slices.Sorted(maps.Keys(people)) {
		p, ok := m.Table("PERSON").Get(id)
		if !ok {
			continue
		}
		edits, err := schoolGroups(m, Change{New: p})
		if err != nil {
			return nil, err
		}
		writes = append(writes, edits...)
	}
	return writes, nil
}

func (m *Model) schoolGroupsOf(p store.Row) (map[string]bool, error) {
	out := map[string]bool{}
	if p["deactivated"] != "" {
		return out, nil
	}
	student := m.students()[p["id"]]
	for _, column := range []string{"classroom", "crew", "department"} {
		if g := overrideOr(p, column); g != "" {
			group, ok := m.Table("GROUP").Get(g)
			if !ok || group["kind"] != column {
				return nil, fmt.Errorf("%s's %s must name a %s group", p["id"], column, column)
			}
			if column == "department" || student {
				out[g] = true
			}
		}
	}
	grade := overrideOr(p, "grade")
	if grade == "" {
		return out, nil
	}
	groups := m.Table("GROUP")
	slug := "grade-" + strings.ToLower(grade)
	i := slices.IndexFunc(groups.All(), func(g store.Row) bool { return g["kind"] == "grade" && strings.EqualFold(g["slug"], slug) })
	if i < 0 {
		return nil, fmt.Errorf("%s is in grade %s, and no grade group has the slug %s", p["id"], grade, slug)
	}
	if student {
		out[groups.All()[i]["id"]] = true
	}
	return out, nil
}

func documentSuperseded(m *Model, c Change) ([]Edit, error) {
	if c.New == nil || c.New["superseded_by"] == "" || c.Old["superseded_by"] == c.New["superseded_by"] {
		return nil, nil
	}
	docs := m.Table("DOCUMENT")
	latest := c.New["superseded_by"]
	seen := map[string]bool{c.New["id"]: true}
	for {
		if seen[latest] {
			return nil, fmt.Errorf("document replacements lead back round to %s", latest)
		}
		seen[latest] = true
		row, ok := docs.Get(latest)
		if !ok || row["superseded_by"] == "" {
			break
		}
		latest = row["superseded_by"]
	}
	edits := []Edit{}
	if latest != c.New["superseded_by"] {
		edits = append(edits, Edit{Set: c.New["id"], Cells: map[string]any{"superseded_by": latest}})
	}
	for _, row := range docs.Referencing("superseded_by", c.New["id"]) {
		edits = append(edits, Edit{Set: row["id"], Cells: map[string]any{"superseded_by": latest}})
	}
	return edits, nil
}
