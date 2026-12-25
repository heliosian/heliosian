package db

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"heliosian/internal/cells"
	"heliosian/internal/store"
	"heliosian/internal/trace"
)

func tallied(ctx context.Context, name string) func() {
	start := time.Now()
	return func() { trace.From(ctx).Tally(name).Add(time.Since(start)) }
}

type Rows struct {
	table      *Table
	stored     []store.Row
	rows       []store.Row
	byID       map[string]int
	byUnique   map[string]int
	byDistinct map[string]map[string]int
	by         map[string]map[string][]int
}

type Sheet map[string]*Rows

type Model struct {
	People    Sheet
	Groups    Sheet
	Documents Sheet
	Mail      Sheet
	Config    Sheet
	derived   *derived
	consented map[string]*View
	hidden    map[string]bool
	index     *SearchIndex
	services  *services
}

type View struct {
	rows  *Rows
	shown []store.Row
	all   []store.Row
}

func wholeView(rows *Rows) *View {
	return &View{rows: rows, shown: rows.rows, all: rows.rows}
}

func (m *Model) Shown(name string) *View {
	return m.consented[name]
}

func (m *Model) view(name string, whole bool) *View {
	if whole {
		return wholeView(m.Table(name))
	}
	return m.Shown(name)
}

func (v *View) Table() *Table {
	return v.rows.table
}

func (v *View) Len() int {
	return len(v.all)
}

func (v *View) All() []store.Row {
	return v.all
}

func (v *View) Get(id string) (store.Row, bool) {
	i, ok := v.rows.byID[id]
	if !ok || v.shown[i] == nil {
		return nil, false
	}
	return v.shown[i], true
}

func (v *View) Find(values ...string) (store.Row, bool) {
	if _, ok := v.rows.Find(values...); !ok {
		return nil, false
	}
	i := v.rows.byUnique[strings.Join(values, "\x00")]
	if v.shown[i] == nil {
		return nil, false
	}
	return v.shown[i], true
}

func (r *Rows) Distinct(column, value string) (store.Row, bool) {
	i, ok := r.byDistinct[column][strings.ToLower(value)]
	if !ok {
		return nil, false
	}
	return r.rows[i], true
}

func (v *View) Distinct(column, value string) (store.Row, bool) {
	i, ok := v.rows.byDistinct[column][strings.ToLower(value)]
	if !ok || v.shown[i] == nil {
		return nil, false
	}
	return v.shown[i], true
}

func (v *View) Referencing(column, id string) []store.Row {
	out := []store.Row{}
	for _, i := range v.rows.by[column][id] {
		if v.shown[i] != nil {
			out = append(out, v.shown[i])
		}
	}
	return out
}

func (m *Model) slot(sheet string) *Sheet {
	switch sheet {
	case PeopleSheet:
		return &m.People
	case GroupsSheet:
		return &m.Groups
	case DocumentsSheet:
		return &m.Documents
	case MailSheet:
		return &m.Mail
	case ConfigSheet:
		return &m.Config
	}
	panic("db: no sheet " + sheet)
}

func (m *Model) Table(name string) *Rows {
	t, ok := Lookup(name)
	if !ok || t.Generated {
		panic("db: no stored table " + name)
	}
	return (*m.slot(t.Sheet))[name]
}

func (m *Model) Has(id string) bool {
	table, ok := TableOf(id)
	if !ok {
		return false
	}
	if t, _ := Lookup(table); t.Generated {
		return false
	}
	_, ok = m.Table(table).Get(id)
	return ok
}

func (r *Rows) Len() int {
	return len(r.rows)
}

func (r *Rows) All() []store.Row {
	return r.rows
}

func (r *Rows) Get(id string) (store.Row, bool) {
	i, ok := r.byID[id]
	if !ok {
		return nil, false
	}
	return r.rows[i], true
}

func (r *Rows) Find(values ...string) (store.Row, bool) {
	if len(values) != len(r.table.Unique) {
		panic(fmt.Sprintf("db: %s is unique by %v", r.table.Name, r.table.Unique))
	}
	i, ok := r.byUnique[strings.Join(values, "\x00")]
	if !ok {
		return nil, false
	}
	return r.rows[i], true
}

func (r *Rows) Referencing(column, id string) []store.Row {
	out := []store.Row{}
	for _, i := range r.by[column][id] {
		out = append(out, r.rows[i])
	}
	return out
}

func uniqueOf(t *Table, row store.Row) string {
	parts := []string{}
	for _, k := range t.Unique {
		parts = append(parts, row[k])
	}
	return strings.Join(parts, "\x00")
}

func buildRows(ctx context.Context, t *Table, raw []store.Row, prior *Rows, origin func(app string) string) (*Rows, error) {
	table := trace.From(ctx).Tally(t.Name)
	start := time.Now()
	out := &Rows{table: t, stored: raw, rows: make([]store.Row, len(raw))}
	changed := []int{}
	for i, row := range raw {
		if prior.storedAt(i, row) {
			out.rows[i] = prior.rows[i]
			continue
		}
		if err := t.Check(row); err != nil {
			return nil, err
		}
		out.rows[i] = row
		changed = append(changed, i)
	}
	checking := time.Since(start)
	start = time.Now()
	var base *Rows
	if prior.keepsPositionsIn(raw) {
		base = prior
	}
	if err := out.indexIDs(base, changed); err != nil {
		return nil, err
	}
	indexing := time.Since(start)
	start = time.Now()
	redo := changed
	switch {
	case base != nil:
		redo = out.dependents(base, changed)
	case len(t.GeneratedFrom) > 0:
		redo = everyPosition(len(raw))
	}
	if t.Generate != nil {
		lookup := func(id string) store.Row {
			row, _ := out.Get(id)
			return row
		}
		for _, i := range redo {
			row := maps.Clone(raw[i])
			t.Generate(row, lookup, origin)
			out.rows[i] = row
		}
	}
	table.Tally("check").Add(checking + time.Since(start))
	start = time.Now()
	if err := out.indexKeys(base, redo); err != nil {
		return nil, err
	}
	out.indexReferences(base, redo)
	table.Tally("index").Add(indexing + time.Since(start))
	table.Set("rows", len(raw))
	return out, nil
}

func (r *Rows) storedAt(i int, row store.Row) bool {
	return r != nil && i < len(r.stored) && sameRow(r.stored[i], row)
}

func sameRow(a, b store.Row) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

func (r *Rows) builtFrom(raw []store.Row) bool {
	return r != nil && len(r.stored) == len(raw) && (len(raw) == 0 || &r.stored[0] == &raw[0])
}

func (r *Rows) keepsPositionsIn(raw []store.Row) bool {
	if r == nil || len(raw) < len(r.stored) {
		return false
	}
	for i, row := range r.stored {
		if !sameRow(row, raw[i]) && row["id"] != raw[i]["id"] {
			return false
		}
	}
	return true
}

func (r *Rows) changedSince(base *Rows) []int {
	if !base.keepsPositionsIn(r.stored) {
		return everyPosition(len(r.rows))
	}
	out := []int{}
	for i, row := range r.stored {
		if !base.storedAt(i, row) {
			out = append(out, i)
		}
	}
	return out
}

func everyPosition(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func (r *Rows) dependents(base *Rows, changed []int) []int {
	redo := map[int]bool{}
	for _, i := range changed {
		redo[i] = true
	}
	for queue := slices.Clone(changed); len(queue) > 0; queue = queue[1:] {
		id := r.rows[queue[0]]["id"]
		for _, column := range r.table.GeneratedFrom {
			for _, j := range base.by[column][id] {
				if !redo[j] {
					redo[j] = true
					queue = append(queue, j)
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(redo))
}

func (r *Rows) indexIDs(base *Rows, at []int) error {
	prior, old := map[string]int(nil), []store.Row{}
	if base == nil {
		at = everyPosition(len(r.rows))
	} else {
		prior, old = base.byID, base.rows
	}
	var err error
	r.byID, err = keyed(prior, old, r.rows, at, func(row store.Row) (string, bool) { return row["id"], true }, func(row store.Row) error {
		return fmt.Errorf("%s: two rows have the id %s", r.table.Name, row["id"])
	})
	return err
}

func (r *Rows) indexKeys(base *Rows, at []int) error {
	t := r.table
	prior, old := &Rows{byDistinct: map[string]map[string]int{}}, []store.Row{}
	if base == nil {
		at = everyPosition(len(r.rows))
	} else {
		prior, old = base, base.rows
	}
	var err error
	r.byUnique, err = keyed(prior.byUnique, old, r.rows, at, func(row store.Row) (string, bool) {
		if len(t.Unique) == 0 {
			return "", false
		}
		return uniqueOf(t, row), true
	}, func(row store.Row) error {
		return fmt.Errorf("%s: two rows have the same %s", t.Name, describeUnique(t, row))
	})
	if err != nil {
		return err
	}
	r.byDistinct = map[string]map[string]int{}
	for _, k := range t.Distinct {
		value := func(row store.Row) (string, bool) {
			v := strings.ToLower(strings.TrimSpace(row[k]))
			return v, v != ""
		}
		r.byDistinct[k], err = keyed(prior.byDistinct[k], old, r.rows, at, value, func(row store.Row) error {
			return fmt.Errorf("%s: two rows have the %s %q", t.Name, k, row[k])
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func keyed(base map[string]int, old, rows []store.Row, at []int, key func(store.Row) (string, bool), clash func(store.Row) error) (map[string]int, error) {
	out := map[string]int{}
	if base != nil {
		out = maps.Clone(base)
	}
	for _, i := range at {
		if i >= len(old) {
			continue
		}
		if k, ok := key(old[i]); ok {
			delete(out, k)
		}
	}
	for _, i := range at {
		k, ok := key(rows[i])
		if !ok {
			continue
		}
		if _, dup := out[k]; dup {
			return nil, clash(rows[i])
		}
		out[k] = i
	}
	return out, nil
}

func (r *Rows) indexReferences(base *Rows, at []int) {
	if base == nil {
		at = everyPosition(len(r.rows))
	}
	added := map[string]map[string][]int{}
	for _, i := range at {
		r.table.eachIndexed(r.rows[i], func(column, key string) {
			if added[column] == nil {
				added[column] = map[string][]int{}
			}
			added[column][key] = append(added[column][key], i)
		})
	}
	if base == nil {
		r.by = added
		return
	}
	gone, dirty := map[int]bool{}, map[[2]string]bool{}
	for _, i := range at {
		if i < len(base.rows) {
			gone[i] = true
			r.table.eachIndexed(base.rows[i], func(column, key string) { dirty[[2]string{column, key}] = true })
		}
	}
	for column, keys := range added {
		for key := range keys {
			dirty[[2]string{column, key}] = true
		}
	}
	r.by = map[string]map[string][]int{}
	for column, keys := range base.by {
		r.by[column] = maps.Clone(keys)
	}
	for d := range dirty {
		column, key := d[0], d[1]
		merged := append(slices.DeleteFunc(slices.Clone(base.by[column][key]), func(i int) bool { return gone[i] }), added[column][key]...)
		slices.Sort(merged)
		if r.by[column] == nil {
			r.by[column] = map[string][]int{}
		}
		r.by[column][key] = merged
		if len(merged) == 0 {
			delete(r.by[column], key)
		}
		if len(r.by[column]) == 0 {
			delete(r.by, column)
		}
	}
}

func (t *Table) eachIndexed(row store.Row, f func(column, key string)) {
	for _, c := range t.Columns {
		if (c.Kind != Ref && c.Kind != Enum) || row[c.Name] == "" {
			continue
		}
		f(c.Name, indexKey(c, row[c.Name]))
	}
}

func references(c Column, cell string) []string {
	if c.Kind != Ref || cell == "" {
		return nil
	}
	return []string{cell}
}

func indexKey(c Column, value string) string {
	if c.Kind == Enum {
		return strings.ToLower(strings.TrimSpace(value))
	}
	return value
}

func describeUnique(t *Table, row store.Row) string {
	parts := []string{}
	for _, k := range t.Unique {
		parts = append(parts, k+"="+row[k])
	}
	return strings.Join(parts, "; ")
}

func documentGenerated(row store.Row, docs func(id string) store.Row, origin func(app string) string) {
	documentLinks(row, docs, origin)
	if row["kind"] == "" {
		row["terminal"] = ""
		for at, walked := row["parent"], []string{}; !slices.Contains(walked, at); at = docs(at)["parent"] {
			walked = append(walked, at)
			if above := docs(at); above == nil || above["kind"] != "" {
				row["terminal"] = above["id"]
				break
			}
		}
	}
	if row["relation"] != "extract" && row["relation"] != "pages" && row["relation"] != "page" {
		return
	}
	source := row["parent"]
	for walked := []string{}; !slices.Contains(walked, source); {
		walked = append(walked, source)
		parent := docs(source)
		if parent == nil || parent["relation"] != "pages" {
			break
		}
		source = parent["parent"]
	}
	row["source"] = source
}

func personGenerated(row store.Row, _ func(id string) store.Row, origin func(app string) string) {
	for _, name := range []string{"name_long", "name_short", "name_sort", "grade", "classroom", "crew", "department", "job_title"} {
		row[name] = overrideOr(row, name)
	}
	row["phone"] = consented(row, "phone")
	switch {
	case row["name_long"] != "":
		row["name_show"] = row["name_long"]
	case row["source"] == "guest":
		row["name_show"] = "Guest"
	default:
		row["name_show"] = "[Missing Name]"
	}
	personLinks(row, origin)
}

func groupGenerated(row store.Row, _ func(id string) store.Row, origin func(app string) string) {
	groupLinks(row, origin)
	row["all_day"] = ""
	if row["start"] != "" {
		row["all_day"] = cells.YesNoCell(len(row["start"]) == len(time.DateOnly))
	}
	if row["kind"] != "family" {
		row["address"] = overrideOr(row, "address")
		row["phone"] = overrideOr(row, "phone")
		return
	}
	row["address"] = consented(row, "address")
	row["phone"] = consented(row, "phone")
}

func emailGenerated(row store.Row, _ func(id string) store.Row, _ func(app string) string) {
	row["guest"] = cells.YesNoCell(row["source"] == "guest")
}

func photoGenerated(row store.Row, _ func(id string) store.Row, _ func(app string) string) {
	row["image"] = row["crop"]
	if row["image"] == "" {
		row["image"] = row["reencode"]
	}
}

func consented(row map[string]string, name string) string {
	if row[name+"_consent"] != "shared" {
		return ""
	}
	return overrideOr(row, name)
}

func overrideOr(row map[string]string, name string) string {
	if v := row[name+"_override"]; v != "" {
		return v
	}
	return row["vc_"+name]
}

func checkEmails(_, people Sheet) error {
	primaries := map[string]int{}
	for _, row := range people["PERSON_EMAIL"].rows {
		if row["address"] != strings.ToLower(strings.TrimSpace(row["address"])) {
			return fmt.Errorf("PERSON_EMAIL: %q is not written in lower case", row["address"])
		}
		if strings.Contains(row["address"], ".noemail") {
			return fmt.Errorf("PERSON_EMAIL: %q is a placeholder for no address", row["address"])
		}
		primary := row["primary"] == "Yes"
		if _, seen := primaries[row["person"]]; !seen {
			primaries[row["person"]] = 0
		}
		if primary {
			primaries[row["person"]]++
		}
	}
	for _, person := range slices.Sorted(maps.Keys(primaries)) {
		if n := primaries[person]; n != 1 {
			return fmt.Errorf("PERSON_EMAIL: %s has %d primary addresses, not one", person, n)
		}
	}
	return nil
}

func checkPhotos(_, people Sheet) error {
	for _, row := range people["PHOTO"].rows {
		of := 0
		for _, col := range []string{"person", "group", "document", "highlight"} {
			if row[col] != "" {
				of++
			}
		}
		if of != 1 {
			return fmt.Errorf("PHOTO %s: a photo is of one person, group or wiki page, or one event's highlight", row["id"])
		}
	}
	return nil
}

const nestMost = 12

func (r *Rows) above(id string) int {
	n := 0
	row, _ := r.Get(id)
	for i, ok := r.byID[row["parent"]]; ok && n <= nestMost; i, ok = r.byID[r.rows[i]["parent"]] {
		n++
	}
	return n
}

// Reading anything asks its policies of every row above it, so what is nested without end slows every page for everyone.
func (r *Rows) checkNesting(prior *Rows) error {
	for _, at := range r.changedSince(prior) {
		row := r.rows[at]
		if prior != nil {
			if was, ok := prior.Get(row["id"]); ok && was["parent"] == row["parent"] {
				continue
			}
		}
		deepest := r.above(row["id"])
		for level := []int{at}; deepest <= nestMost; deepest++ {
			below := []int{}
			for _, i := range level {
				below = append(below, r.by["parent"][r.rows[i]["id"]]...)
			}
			if len(below) == 0 {
				break
			}
			level = below
		}
		if deepest > nestMost {
			return fmt.Errorf("%s %s: nothing sits under more than %d others, one inside another; put it or what is under it higher up", r.table.Name, row["id"], nestMost)
		}
	}
	return nil
}

func checkDocuments(prior, documents Sheet) error {
	docs := documents["DOCUMENT"]
	kindOf := func(id string) string {
		row, _ := docs.Get(id)
		return row["kind"]
	}
	const walking, ends = 1, 2
	path := []int{}
	loopFrom := func(start int, column string, state []uint8) string {
		path = path[:0]
		at, ok := start, true
		for ok && state[at] == 0 {
			state[at] = walking
			path = append(path, at)
			at, ok = docs.byID[docs.rows[at][column]]
		}
		if ok && state[at] == walking {
			return docs.rows[at]["id"]
		}
		for _, i := range path {
			state[i] = ends
		}
		return ""
	}
	checked := make([]bool, len(docs.rows))
	for _, i := range docs.changedSince(prior["DOCUMENT"]) {
		checked[i] = true
		for _, child := range docs.by["parent"][docs.rows[i]["id"]] {
			checked[child] = true
		}
	}
	replacements, parents := make([]uint8, len(docs.rows)), make([]uint8, len(docs.rows))
	for i, row := range docs.rows {
		if !checked[i] {
			continue
		}
		if row["relation"] == "side" && kindOf(row["parent"]) != "wiki" {
			return fmt.Errorf("DOCUMENT %s: a side card sits under a wiki page", row["id"])
		}
		if err := checkWikiSlug(row["slug"], row["kind"]); err != nil {
			return fmt.Errorf("DOCUMENT %s: %v", row["id"], err)
		}
		if row["hidden"] == "Yes" && row["kind"] != "wiki" {
			return fmt.Errorf("DOCUMENT %s: only a wiki page is hidden", row["id"])
		}
		root := row["kind"] != "" && row["relation"] == "" && row["parent"] == ""
		child := row["kind"] == "" && row["relation"] != "" && row["parent"] != ""
		subpage := row["kind"] == "wiki" && row["relation"] == "" && kindOf(row["parent"]) == "wiki"
		if !root && !child && !subpage {
			return fmt.Errorf("DOCUMENT %s: a document has a kind and no parent, a relation and a parent, or is a wiki page under another", row["id"])
		}
		if at := loopFrom(i, "superseded_by", replacements); at != "" {
			return fmt.Errorf("DOCUMENT %s: its replacements lead back round to %s", row["id"], at)
		}
		if at := loopFrom(i, "parent", parents); at != "" {
			return fmt.Errorf("DOCUMENT %s: its parents lead back round to %s", row["id"], at)
		}
	}
	if err := docs.checkNesting(prior["DOCUMENT"]); err != nil {
		return err
	}
	slugs := map[[2]string]string{}
	for _, i := range slices.Sorted(slices.Values(docs.by["kind"]["wiki"])) {
		row := docs.rows[i]
		if liveWiki(row) && len(row["href"]) > cells.MaxURLLength {
			return fmt.Errorf("DOCUMENT %s: a wiki page's address, with the titles of the pages it is under, is at most %d characters; give it or one of those a shorter title", row["id"], cells.MaxURLLength)
		}
		if row["slug"] == "" {
			continue
		}
		if other, taken := slugs[[2]string{row["parent"], row["slug"]}]; taken {
			return fmt.Errorf("DOCUMENT %s: %s, under the same page, already has the slug %q", row["id"], other, row["slug"])
		}
		slugs[[2]string{row["parent"], row["slug"]}] = row["id"]
	}
	return nil
}

func checkRuleProperties(_, groups Sheet) error {
	person, _ := Lookup("PERSON")
	for _, row := range groups["RULE"].rows {
		if property := row["property"]; property != "" {
			if _, ok := person.Column(property); !ok {
				return fmt.Errorf("RULE %s: property %s is no PERSON column", row["id"], property)
			}
			if c, _ := person.Column(property); c.Private {
				return fmt.Errorf("RULE %s: property %s is private", row["id"], property)
			}
			if !policies.open["PERSON."+property] {
				return fmt.Errorf("RULE %s: property %s is not open to everyone who sees the person", row["id"], property)
			}
		}
	}
	return nil
}

// A group put under another, or no longer serving the one it is under, is newly among the groups an under rule takes in.
func takesInMore(was, is store.Row) bool {
	return was["parent"] != is["parent"] || slices.ContainsFunc(servingColumns, func(c string) bool { return was[c] != "" && was[c] != is[c] })
}

func checkGroupCycles(prior, groups Sheet) error {
	rows := groups["GROUP"]
	changed := rows.changedSince(prior["GROUP"])
	named := func(id string) string {
		if i, ok := rows.byID[id]; ok && rows.rows[i]["name"] != "" {
			return id + " (" + rows.rows[i]["name"] + ")"
		}
		return id
	}
	done := map[string]bool{}
	for _, at := range changed {
		g := rows.rows[at]
		path := []string{}
		on := map[string]bool{}
		for id := g["id"]; id != "" && !done[id]; {
			if on[id] {
				names := []string{}
				for _, c := range append(path[slices.Index(path, id):], id) {
					names = append(names, named(c))
				}
				return fmt.Errorf("GROUP %s is under itself: %s", named(id), strings.Join(names, " → "))
			}
			on[id] = true
			path = append(path, id)
			i, ok := rows.byID[id]
			if !ok {
				break
			}
			id = rows.rows[i]["parent"]
		}
		for _, id := range path {
			done[id] = true
		}
	}
	if err := rows.checkNesting(prior["GROUP"]); err != nil {
		return err
	}
	regrouped := func(at int) bool {
		was, ok := prior["GROUP"].Get(rows.rows[at]["id"])
		return ok && takesInMore(was, rows.rows[at])
	}
	if prior["RULE"] == groups["RULE"] && !slices.ContainsFunc(changed, regrouped) {
		return nil
	}
	view := wholeView(rows)
	edges := map[string][]string{}
	for _, r := range groups["RULE"].rows {
		if r["target"] != "" && r["target"] != r["group"] {
			edges[r["group"]] = append(edges[r["group"]], r["target"])
		}
		if r["within"] != "" {
			edges[r["group"]] = append(edges[r["group"]], r["within"])
		}
		if r["under"] == "Yes" && r["target"] != "" {
			edges[r["group"]] = append(edges[r["group"]], view.groupsUnder(r["target"])...)
		}
	}
	index, low, on := map[string]int{}, map[string]int{}, map[string]bool{}
	stack := []string{}
	var cycle []string
	var connect func(v string)
	connect = func(v string) {
		index[v], low[v] = len(index), len(index)
		stack = append(stack, v)
		on[v] = true
		for _, w := range edges[v] {
			if _, seen := index[w]; !seen {
				connect(w)
				low[v] = min(low[v], low[w])
			} else if on[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		component := []string{}
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			on[w] = false
			component = append(component, w)
			if w == v {
				break
			}
		}
		if cycle == nil && (len(component) > 1 || slices.Contains(edges[v], v)) {
			cycle = component
		}
	}
	for _, g := range slices.Sorted(maps.Keys(edges)) {
		if _, seen := index[g]; !seen {
			connect(g)
		}
	}
	if cycle == nil {
		return nil
	}
	slices.Sort(cycle)
	names := []string{}
	for _, id := range cycle {
		names = append(names, named(id))
	}
	if len(cycle) == 1 {
		return fmt.Errorf("RULE: %s takes in its own members through its rules", names[0])
	}
	return fmt.Errorf("RULE: %s take in one another's members through their rules", strings.Join(names, ", "))
}

func (m *Model) checkReferences(base *Model) error {
	refs := referrers()
	for i := range Tables {
		t := &Tables[i]
		if t.Generated {
			continue
		}
		rows := m.Table(t.Name)
		var old *Rows
		if base != nil {
			old = base.Table(t.Name)
			if old == rows {
				continue
			}
		}
		columns, generated := []Column{}, []Column{}
		for _, c := range t.Columns {
			if c.Kind == Ref {
				columns = append(columns, c)
				if c.Generated {
					generated = append(generated, c)
				}
			}
		}
		if len(columns) > 0 {
			for i, row := range rows.rows {
				if i < len(rows.stored) && old.storedAt(i, rows.stored[i]) {
					if sameRow(row, old.rows[i]) {
						continue
					}
					if err := m.rowReferences(t, generated, row, old.rows[i]); err != nil {
						return err
					}
					continue
				}
				var prior store.Row
				if old != nil {
					prior, _ = old.Get(row["id"])
				}
				if err := m.rowReferences(t, columns, row, prior); err != nil {
					return err
				}
			}
		}
		if old == nil {
			continue
		}
		for i, row := range old.rows {
			if i < len(old.stored) && rows.storedAt(i, old.stored[i]) {
				continue
			}
			if _, ok := rows.byID[row["id"]]; ok {
				continue
			}
			for _, ref := range slices.Concat(refs[t.Name], refs[""]) {
				if naming := m.Table(ref.table).Referencing(ref.column, row["id"]); len(naming) > 0 {
					return fmt.Errorf("%s %s: %s %s names no row", ref.table, naming[0]["id"], ref.column, row["id"])
				}
			}
		}
	}
	return nil
}

func (m *Model) rowReferences(t *Table, columns []Column, row, prior store.Row) error {
	for _, c := range columns {
		if row[c.Name] == prior[c.Name] {
			continue
		}
		for _, value := range references(c, row[c.Name]) {
			if !m.Has(value) {
				return fmt.Errorf("%s %s: %s %s names no row", t.Name, row["id"], c.Name, value)
			}
		}
	}
	return nil
}
