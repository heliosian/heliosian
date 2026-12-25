package db

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"heliosian/internal/store"
)

type derived struct {
	mu      sync.Mutex
	byGroup map[string]effectiveEntry
	sets    map[string]*generatedSet
}

type effectiveEntry struct {
	rows  []store.Row
	reads reads
	holds int
}

type readKind byte

const (
	readGroup readKind = iota
	readPerson
	readColumn
	readEmails
	readHouseholds
)

type readKey struct {
	kind readKind
	id   string
}

type reads map[readKey]bool

func newDerived() *derived {
	return &derived{byGroup: map[string]effectiveEntry{}, sets: map[string]*generatedSet{}}
}

var generatedInputs = map[string][]string{"BIRTHDAY": {"PERSON", "GROUP", "SETTING", "BIRTHDAY_YEAR"}}

func (d *derived) carry(was, is map[string]*View) *derived {
	if d == nil || was == nil {
		return newDerived()
	}
	changed := changedReads(was, is)
	stale := map[string]bool{}
	for name, tables := range generatedInputs {
		stale[name] = slices.ContainsFunc(tables, func(t string) bool { return viewChanged(was[t], is[t]) })
	}
	if len(changed) == 0 && !slices.Contains(slices.Collect(maps.Values(stale)), true) {
		return d
	}
	keys := slices.Collect(maps.Keys(changed))
	out := newDerived()
	d.mu.Lock()
	defer d.mu.Unlock()
	out.byGroup = maps.Clone(d.byGroup)
	maps.DeleteFunc(out.byGroup, func(_ string, e effectiveEntry) bool {
		return slices.ContainsFunc(keys, func(k readKey) bool { return e.reads[k] })
	})
	for name, set := range d.sets {
		if !stale[name] && (name != "EFFECTIVE_MEMBER" || len(changed) == 0) {
			out.sets[name] = set
		}
	}
	return out
}

func viewChanged(a, b *View) bool {
	changed := false
	viewChanges(a, b, func(store.Row, store.Row) { changed = true })
	return changed
}

func changedReads(was, is map[string]*View) reads {
	out := reads{}
	studentsOld := groupAt(was["GROUP"].rows, was["ALIAS"].rows, "students")["id"]
	studentsNew := groupAt(is["GROUP"].rows, is["ALIAS"].rows, "students")["id"]
	if studentsOld != studentsNew {
		out[readKey{kind: readHouseholds}] = true
	}
	household := func(id string) bool {
		old, _ := was["GROUP"].rows.Get(id)
		new, _ := is["GROUP"].rows.Get(id)
		return old["kind"] == "family" || new["kind"] == "family" || id == studentsOld || id == studentsNew
	}
	each := func(table string, row store.Row) {
		switch table {
		case "MEMBER":
			out[readKey{readGroup, row["group"]}] = true
			if household(row["group"]) {
				out[readKey{kind: readHouseholds}] = true
			}
		case "RULE":
			out[readKey{readGroup, row["group"]}] = true
		case "GROUP":
			out[readKey{readGroup, row["id"]}] = true
			out[readKey{readGroup, row["parent"]}] = true
			if household(row["id"]) {
				out[readKey{kind: readHouseholds}] = true
			}
		case "PERSON":
			old, _ := was["PERSON"].Get(row["id"])
			new, _ := is["PERSON"].Get(row["id"])
			for _, c := range is["PERSON"].Table().Columns {
				if old[c.Name] != new[c.Name] {
					out[readKey{readColumn, c.Name}] = true
				}
			}
			if old["id"] != new["id"] || old["deactivated"] != new["deactivated"] {
				out[readKey{readPerson, row["id"]}] = true
			}
		case "PERSON_EMAIL":
			out[readKey{kind: readEmails}] = true
		}
	}
	for _, table := range []string{"MEMBER", "RULE", "GROUP", "PERSON", "PERSON_EMAIL"} {
		viewChanges(was[table], is[table], func(old, new store.Row) {
			for _, row := range []store.Row{old, new} {
				if row != nil {
					each(table, row)
				}
			}
		})
	}
	return out
}

func viewChanges(a, b *View, each func(old, new store.Row)) {
	if a == b {
		return
	}
	if a.rows == b.rows {
		for i, row := range a.rows.rows {
			if (a.shown[i] == nil) != (b.shown[i] == nil) {
				each(row, row)
			}
		}
		return
	}
	kept := func(i int) bool {
		return i < len(a.rows.rows) && i < len(b.rows.rows) && sameRow(a.rows.rows[i], b.rows.rows[i])
	}
	for i, row := range b.rows.rows {
		if kept(i) && (a.shown[i] == nil) == (b.shown[i] == nil) {
			continue
		}
		j, ok := a.rows.byID[row["id"]]
		if !ok {
			each(nil, row)
			continue
		}
		if (a.shown[j] == nil) != (b.shown[i] == nil) || !sameRow(a.rows.rows[j], row) && !maps.Equal(a.rows.rows[j], row) {
			each(a.rows.rows[j], row)
		}
	}
	for i, row := range a.rows.rows {
		if kept(i) {
			continue
		}
		if _, ok := b.rows.byID[row["id"]]; !ok {
			each(row, nil)
		}
	}
}

type generatedSet struct {
	mu      sync.Mutex
	version int
	rows    []store.Row
	by      map[string]map[string][]store.Row
}

func keptOffState(member, invited, kind string) bool {
	return member == "excluded" || member == "cancelled" && (kind == "event" || kind == "party") || invited == "excluded" && member != "yes"
}

func (m *Model) directMemberCount(group string) int {
	count := 0
	for _, row := range m.Table("MEMBER").Referencing("group", group) {
		if row["member"] == "yes" {
			count++
		}
	}
	return count
}

func (m *Model) placesLeft(g store.Row) (left int, limited bool) {
	capacity, _ := strconv.Atoi(g["capacity"])
	return capacity - m.directMemberCount(g["id"]), capacity > 0
}

func (m *Model) Full(g store.Row) bool {
	left, limited := m.placesLeft(g)
	return limited && left <= 0
}

func (m *Model) SignUpsFull(g store.Row) bool {
	return g["join"] == "none" || m.Full(g)
}

func (m *Model) effectiveRows(group string) []store.Row {
	return m.effective(group).rows
}

func (m *Model) effective(group string) effectiveEntry {
	m.derived.mu.Lock()
	e, ok := m.derived.byGroup[group]
	m.derived.mu.Unlock()
	if ok {
		return e
	}
	e.reads = reads{}
	e.rows = m.effectiveOf(group, e.reads)
	for _, row := range e.rows {
		e.holds += membershipHolds + len(row["reasons"])
	}
	m.derived.mu.Lock()
	m.derived.byGroup[group] = e
	m.derived.mu.Unlock()
	return e
}

func (m *Model) effectivelyIn(group, person string) bool {
	return slices.ContainsFunc(m.effectiveRows(group), func(row store.Row) bool { return row["person"] == person })
}

func (m *Model) runsGroup(group, person string) bool {
	for seen := map[string]bool{}; group != "" && !seen[group]; {
		seen[group] = true
		g, ok := m.Table("GROUP").Get(group)
		if !ok {
			return false
		}
		if g["managed_by"] != "" && m.effectivelyIn(g["managed_by"], person) {
			return true
		}
		group = g["parent"]
	}
	return false
}

func (m *Model) superAdmin(viewer string) bool {
	if viewer == "" {
		return false
	}
	superAdminID := m.slugGroup("super-admins")
	return superAdminID != "" && m.effectivelyIn(superAdminID, viewer)
}

func (m *Model) superAdminAddresses() []string {
	superAdminID := m.slugGroup("super-admins")
	if superAdminID == "" {
		return nil
	}
	out := []string{}
	for _, row := range m.effectiveRows(superAdminID) {
		if address := m.addressOf(row["person"]); address != "" {
			out = append(out, address)
		}
	}
	return out
}

func (m *Model) generated(t *Table) *generatedSet {
	set := m.generatedCache(t)
	set.mu.Lock()
	defer set.mu.Unlock()
	if set.by == nil {
		set.build(m, t)
	}
	return set
}

func (m *Model) generatedBy(t *Table, column, key string) []store.Row {
	set := m.generated(t)
	set.mu.Lock()
	defer set.mu.Unlock()
	return set.index(t, column)[key]
}

func (m *Model) generatedCache(t *Table) *generatedSet {
	version := m.index.current()
	m.derived.mu.Lock()
	set := m.derived.sets[t.Name]
	if set == nil || (t.Name == "SEARCH" && set.version != version) {
		set = &generatedSet{version: version}
		m.derived.sets[t.Name] = set
	}
	m.derived.mu.Unlock()
	return set
}

func (m *Model) warmGenerated(t *Table, s *Store) {
	set := m.generatedCache(t)
	if err := s.Work.Do(context.Background(), func() error {
		if !set.mu.TryLock() {
			return nil
		}
		defer set.mu.Unlock()
		if set.by == nil {
			set.build(m, t)
		}
		set.index(t, "person")
		return nil
	}); err != nil {
		slog.Error("warm memberships", "error", err)
	}
}

func StartWarmer(s *Store) {
	in := s.Model().services.inbox(warmInbox)
	effective, _ := Lookup("EFFECTIVE_MEMBER")
	go func() {
		for range in.wake {
			in.take()
			s.Model().warmGenerated(effective, s)
		}
	}()
	in.wake.poke()
}

func (m *Model) searchRow(id string) (store.Row, bool) {
	t, _ := Lookup("SEARCH")
	c, _ := t.Column("id")
	rows := m.generatedBy(t, "id", indexKey(c, id))
	if len(rows) == 0 {
		return nil, false
	}
	return rows[0], true
}

func (set *generatedSet) build(m *Model, t *Table) {
	switch t.Name {
	case "EFFECTIVE_MEMBER":
		set.rows = m.effectiveAll()
	case "BIRTHDAY":
		set.rows = m.birthdayRows()
	case "SEARCH":
		set.rows, _ = m.index.generatedRows()
	default:
		panic("db: no builder for " + t.Name)
	}
	set.by = map[string]map[string][]store.Row{}
}

func (set *generatedSet) index(t *Table, column string) map[string][]store.Row {
	index, ok := set.by[column]
	if ok {
		return index
	}
	c, _ := t.Column(column)
	index = map[string][]store.Row{}
	for _, row := range set.rows {
		key := indexKey(c, row[column])
		index[key] = append(index[key], row)
	}
	set.by[column] = index
	return index
}

func (m *Model) effectiveAll() []store.Row {
	out := []store.Row{}
	for _, g := range m.Shown("GROUP").All() {
		out = append(out, m.effectiveRows(g["id"])...)
	}
	return out
}

func (m *Model) effectiveOf(group string, r reads) []store.Row {
	resolver := membershipResolver{m: m, reads: r, resolved: map[string]map[string][]string{}}
	reasons := resolver.resolve(group)
	out := []store.Row{}
	for _, person := range slices.Sorted(maps.Keys(reasons)) {
		out = append(out, store.Row{"id": Derive(EffectiveMemberPrefix, group, person), "group": group, "person": person, "reasons": strings.Join(reasons[person], ", ")})
	}
	return out
}

type membershipResolver struct {
	m        *Model
	reads    reads
	resolved map[string]map[string][]string
}

func (r *membershipResolver) resolve(group string) map[string][]string {
	if out, ok := r.resolved[group]; ok {
		return out
	}
	m := r.m
	out := map[string][]string{}
	r.reads[readKey{readGroup, group}] = true
	g, _ := m.Table("GROUP").Get(group)
	activity := g["kind"] == "activity"
	excluded := map[string]bool{}
	for _, row := range m.Shown("MEMBER").Referencing("group", group) {
		if activity && row["invited"] == "yes" {
			out[row["person"]] = append(out[row["person"]], "invited")
		}
		invited := ""
		if activity {
			invited = row["invited"]
		}
		if keptOffState(row["member"], invited, g["kind"]) {
			excluded[row["person"]] = true
		}
		if row["member"] == "yes" {
			out[row["person"]] = append(out[row["person"]], "member")
		}
	}
	rules := m.Shown("RULE").Referencing("group", group)
	slices.SortStableFunc(rules, store.ByOrder)
	for _, rule := range rules {
		selected := r.selectRule(group, rule)
		for person := range selected {
			if rule["exclude"] == "Yes" {
				excluded[person] = true
				continue
			}
			out[person] = append(out[person], "rule "+rule["order"])
		}
	}
	people := m.Shown("PERSON")
	for person := range out {
		r.reads[readKey{readPerson, person}] = true
		row, ok := people.Get(person)
		if excluded[person] || !ok || strings.TrimSpace(row["deactivated"]) != "" {
			delete(out, person)
		}
	}
	r.resolved[group] = out
	return out
}

func (r *membershipResolver) selectRule(group string, rule store.Row) map[string]bool {
	m := r.m
	var picked map[string]bool
	narrow := func(s map[string]bool) {
		if picked == nil {
			picked = s
			return
		}
		for person := range picked {
			if !s[person] {
				delete(picked, person)
			}
		}
	}
	if target := rule["target"]; target != "" {
		s := map[string]bool{}
		if target != group {
			for person := range r.resolve(target) {
				s[person] = true
			}
		}
		if rule["under"] == "Yes" {
			r.reads[readKey{readGroup, target}] = true
			for _, g := range m.Shown("GROUP").groupsUnder(target) {
				r.reads[readKey{readGroup, g}] = true
				for person := range r.resolve(g) {
					s[person] = true
				}
			}
		}
		narrow(s)
	}
	if person := rule["person"]; person != "" {
		narrow(map[string]bool{person: true})
	}
	// A guest matches a name, address or column only when target, person or within already
	// names them. Otherwise a text rule lists outside people its author was not allowed to see.
	textGuest := map[string]bool{}
	if strings.TrimSpace(rule["search"]) != "" || strings.TrimSpace(rule["property"]) != "" {
		if rule["target"] != "" || rule["person"] != "" {
			for person := range picked {
				textGuest[person] = true
			}
		}
		if within := rule["within"]; within != "" {
			for person := range r.resolve(within) {
				textGuest[person] = true
			}
		}
	}
	listed := func(row store.Row) bool {
		return row["source"] != "guest" || textGuest[row["id"]]
	}
	if search := strings.ToLower(strings.TrimSpace(rule["search"])); search != "" {
		r.reads[readKey{readColumn, "name_show"}] = true
		r.reads[readKey{readColumn, "source"}] = true
		r.reads[readKey{kind: readEmails}] = true
		found := m.search(search)
		for person := range found {
			row, ok := m.Shown("PERSON").Get(person)
			if !ok || !listed(row) {
				delete(found, person)
			}
		}
		narrow(found)
	}
	if property := strings.TrimSpace(rule["property"]); property != "" {
		r.reads[readKey{readColumn, property}] = true
		r.reads[readKey{readColumn, "source"}] = true
		want := strings.TrimSpace(rule["value"])
		s := map[string]bool{}
		for _, row := range m.Shown("PERSON").All() {
			if listed(row) && strings.EqualFold(strings.TrimSpace(row[property]), want) {
				s[row["id"]] = true
			}
		}
		narrow(s)
	}
	if picked == nil {
		return map[string]bool{}
	}
	if how := rule["replace_with"]; how != "" {
		r.reads[readKey{kind: readHouseholds}] = true
		picked = m.replaceWith(picked, how)
	}
	if within := rule["within"]; within != "" {
		in := r.resolve(within)
		for person := range picked {
			if _, ok := in[person]; !ok {
				delete(picked, person)
			}
		}
	}
	return picked
}

var answersFollow = map[string]string{"visible_to": "visible_to", "members_visible_to": "members_visible_to"}

var servingGroups = []struct {
	column, suffix, role string
	goesWith             bool
	follows              map[string]string
}{
	{"managed_by", " Managers", "managers", false, nil},
	{"waitlist", " Waitlist", "waitlist", true, map[string]string{"visible_to": "visible_to", "members_visible_to": "visible_to", "eligible": "eligible"}},
	{"rsvp_yes", " Going", "answer", true, answersFollow},
	{"rsvp_no", " Not Going", "answer", true, answersFollow},
	{"rsvp_maybe", " Maybe", "answer", true, answersFollow},
	{"unsubscribed", " Unsubscribed", "unsubscribed", false, nil},
	{"chair_offers", " Co-Chair Offers", "co-chair offers", true, map[string]string{"visible_to": "visible_to"}},
	{"leads", " Leads", "leads", true, map[string]string{"visible_to": "visible_to", "members_visible_to": "visible_to"}},
	{"audience", " Audience", "audience", false, nil},
	{"hidden_for", " Hidden", "hidden", false, nil},
}

var servingColumns = func() []string {
	out := []string{}
	for _, s := range servingGroups {
		out = append(out, s.column)
	}
	return out
}()

func servingName(served, column string) string {
	return served + servingGroups[slices.Index(servingColumns, column)].suffix
}

func (groups *View) groupsUnder(group string) []string {
	out := []string{}
	queue := []string{group}
	for len(queue) > 0 {
		g, ok := groups.Get(queue[0])
		queue = queue[1:]
		if !ok {
			continue
		}
		for _, child := range groups.Referencing("parent", g["id"]) {
			if slices.ContainsFunc(servingColumns, func(c string) bool { return g[c] == child["id"] }) {
				continue
			}
			out = append(out, child["id"])
			queue = append(queue, child["id"])
		}
	}
	return out
}

func (m *Model) search(text string) map[string]bool {
	out := map[string]bool{}
	for _, row := range m.Shown("PERSON").All() {
		if strings.Contains(strings.ToLower(row["name_show"]), text) {
			out[row["id"]] = true
		}
	}
	for _, row := range m.Shown("PERSON_EMAIL").All() {
		if strings.Contains(strings.ToLower(row["address"]), text) {
			out[row["person"]] = true
		}
	}
	return out
}

func (m *Model) students() map[string]bool {
	out := map[string]bool{}
	for _, row := range m.Table("MEMBER").Referencing("group", m.slugGroup("students")) {
		if row["member"] == "yes" {
			out[row["person"]] = true
		}
	}
	return out
}

func (m *Model) familiesOf(person string) []string {
	out := []string{}
	for _, row := range m.Shown("MEMBER").Referencing("person", person) {
		if row["member"] != "yes" {
			continue
		}
		if g, ok := m.Shown("GROUP").Get(row["group"]); ok && g["kind"] == "family" {
			out = append(out, row["group"])
		}
	}
	return out
}

func (m *Model) familyPeople(family string) []string {
	out := []string{}
	for _, row := range m.Shown("MEMBER").Referencing("group", family) {
		if row["member"] == "yes" {
			out = append(out, row["person"])
		}
	}
	return out
}

type relatives struct {
	student  func(person string) bool
	families func(person string) []string
	people   func(family string) []string
}

func (m *Model) replaceWith(people map[string]bool, how string) map[string]bool {
	students := m.students()
	return relatives{student: func(p string) bool { return students[p] }, families: m.familiesOf, people: m.familyPeople}.replace(people, how)
}

func (rel relatives) replace(people map[string]bool, how string) map[string]bool {
	if how == "" {
		return people
	}
	out := map[string]bool{}
	for person := range people {
		if how == "household" {
			out[person] = true
		}
		if how == "parents" && !rel.student(person) || how == "children" && rel.student(person) {
			continue
		}
		for _, f := range rel.families(person) {
			for _, p := range rel.people(f) {
				if how == "household" || how == "parents" && !rel.student(p) || how == "children" && rel.student(p) {
					out[p] = true
				}
			}
		}
	}
	return out
}
