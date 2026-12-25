package store

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/data"
	"heliosian/internal/logging"
)

type Row = map[string]string

const CellLimit = 50000

// CellLength counts as Google Sheets does, where an emoji is two characters.
func CellLength(value string) int {
	n := 0
	for _, r := range value {
		n += utf16.RuneLen(r)
	}
	return n
}

type Tables map[string][]Row

type kind int

const (
	insert kind = iota
	update
	remove
)

type Op struct {
	kind  kind
	tab   string
	id    string
	cells Row
}

func Insert(tab string, cells Row) Op {
	return Op{kind: insert, tab: tab, id: cells["id"], cells: cells}
}

func Update(tab, id string, cells Row) Op {
	return Op{kind: update, tab: tab, id: id, cells: cells}
}

func Delete(tab, id string) Op {
	return Op{kind: remove, tab: tab, id: id}
}

type Tab struct {
	Name       string
	Columns    []string
	AppendOnly bool
}

type Change struct {
	At       time.Time
	Actor    string
	Real     string
	Action   string
	Tab      string
	Row      string
	Column   string
	Previous string
}

type ChangeLog struct {
	Tab     string
	Columns []string
	Row     func(Change) Row
}

type Book struct {
	app     string
	tabs    []Tab
	changes ChangeLog
	source  data.Source
	writer  data.Writer

	mu        sync.Mutex
	waiting   []waitingWrite
	scheduled bool
	retaining bool
	retained  []Plan
}

type waitingWrite struct {
	plan Plan
	done chan struct{}
}

type Plan struct {
	Tables Tables
	writes []Op
	log    []Row
}

func (p Plan) Empty() bool {
	return len(p.writes) == 0
}

type change struct {
	before, after Row
}

func newBook(app string, tabs []Tab, changes ChangeLog, source data.Source, writer data.Writer) *Book {
	return &Book{app: app, tabs: tabs, changes: changes, source: source, writer: writer}
}

func (b *Book) Read(ctx context.Context) (Tables, error) {
	names := []string{}
	for _, t := range b.tabs {
		names = append(names, t.Name)
	}
	read, err := b.source.Tabs(ctx, b.app, names, []string{b.changes.Tab})
	if err != nil {
		return nil, err
	}
	tables := Tables{}
	for _, t := range b.tabs {
		tab := read[t.Name]
		if err := data.CheckColumns(t.Name, tab.Header, t.Columns); err != nil {
			return nil, err
		}
		tables[t.Name] = tab.Rows
	}
	if err := data.CheckColumns(b.changes.Tab, read[b.changes.Tab].Header, b.changes.Columns); err != nil {
		return nil, err
	}
	return tables, nil
}

func (b *Book) Plan(ctx context.Context, tables Tables, actor string, ops []Op) (Plan, error) {
	tables = maps.Clone(tables)
	at := time.Now()
	real := auth.RealEmailFrom(ctx)
	writes := []Op{}
	log := []Row{}
	for _, op := range ops {
		i := slices.IndexFunc(b.tabs, func(t Tab) bool { return t.Name == op.tab })
		if i < 0 {
			return Plan{}, fmt.Errorf("%s has no tab %s", b.app, op.tab)
		}
		tab := b.tabs[i]
		if tab.AppendOnly && op.kind == update {
			return Plan{}, fmt.Errorf("%s: tab %s is append-only", b.app, op.tab)
		}
		for column, value := range op.cells {
			if n := CellLength(value); n > CellLimit {
				return Plan{}, access.Invalid("%s.%s would hold %d characters, more than the %d a spreadsheet cell takes", op.tab, column, n, CellLimit)
			}
		}
		rows, c, changed := apply(tables[op.tab], op)
		if !changed {
			continue
		}
		tables[op.tab] = rows
		writes = append(writes, op)
		if !tab.AppendOnly {
			log = append(log, b.entries(Change{At: at, Actor: actor, Real: real, Tab: op.tab, Row: op.id}, c)...)
		}
	}
	return Plan{Tables: tables, writes: writes, log: log}, nil
}

func (b *Book) Write(p Plan) (done <-chan struct{}, schedule bool) {
	waiting := make(chan struct{})
	b.mu.Lock()
	defer b.mu.Unlock()
	b.waiting = append(b.waiting, waitingWrite{plan: p, done: waiting})
	schedule = !b.scheduled
	b.scheduled = true
	return waiting, schedule
}

func (b *Book) unwritten() []Plan {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := slices.Clone(b.retained)
	for _, w := range b.waiting {
		out = append(out, w.plan)
	}
	return out
}

func (b *Book) retain() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.retaining = true
}

func (b *Book) releaseRetained() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.retaining, b.retained = false, nil
}

func (b *Book) replay(tables Tables, plans []Plan) Tables {
	tables = maps.Clone(tables)
	for _, p := range plans {
		for _, op := range p.writes {
			tables[op.tab], _, _ = apply(tables[op.tab], op)
		}
	}
	return tables
}

func (b *Book) flush() {
	b.mu.Lock()
	taken := b.waiting
	if b.retaining {
		for _, w := range taken {
			b.retained = append(b.retained, w.plan)
		}
	}
	b.waiting, b.scheduled = nil, false
	b.mu.Unlock()
	writes, log := []Op{}, []Row{}
	for _, w := range taken {
		writes = append(writes, w.plan.writes...)
		log = append(log, w.plan.log...)
	}
	b.write(writes, log)
	for _, w := range taken {
		close(w.done)
	}
}

func (b *Book) write(writes []Op, log []Row) {
	for _, run := range batches(writes) {
		if err := b.put(run); err != nil {
			logging.Fatal("write", "app", b.app, "tab", run[0].tab, "error", err)
		}
	}
	if len(log) > 0 {
		if err := b.writer.Insert(b.app, b.changes.Tab, log); err != nil {
			logging.Fatal("write the change log", "app", b.app, "error", err)
		}
	}
}

func batches(writes []Op) [][]Op {
	out := [][]Op{}
	for _, w := range writes {
		if i := joinable(out, w); i >= 0 {
			out[i] = append(out[i], w)
			continue
		}
		out = append(out, []Op{w})
	}
	return out
}

func joinable(out [][]Op, w Op) int {
	for i := len(out) - 1; i >= 0; i-- {
		if out[i][0].kind == w.kind && out[i][0].tab == w.tab {
			return i
		}
		if w.kind == remove || slices.ContainsFunc(out[i], func(p Op) bool { return blocks(p, w) }) {
			return -1
		}
	}
	return -1
}

func blocks(p, w Op) bool {
	if p.tab == w.tab {
		return p.id == w.id
	}
	return p.kind == insert && slices.ContainsFunc(slices.Collect(maps.Values(w.cells)), func(v string) bool { return strings.Contains(v, p.id) })
}

func (b *Book) put(run []Op) error {
	tab := run[0].tab
	switch run[0].kind {
	case insert:
		rows := []Row{}
		for _, w := range run {
			rows = append(rows, w.cells)
		}
		return b.writer.Insert(b.app, tab, rows)
	case update:
		cells := map[string]Row{}
		for _, w := range run {
			if cells[w.id] == nil {
				cells[w.id] = Row{}
			}
			maps.Copy(cells[w.id], w.cells)
		}
		return b.writer.SetMany(b.app, tab, "id", cells)
	}
	ids := []string{}
	for _, w := range run {
		ids = append(ids, w.id)
	}
	return b.writer.DeleteMany(b.app, tab, "id", ids)
}

func apply(rows []Row, op Op) ([]Row, change, bool) {
	if op.kind == insert {
		row := Row{}
		data.Fill(row, op.cells)
		return append(slices.Clone(rows), row), change{after: row}, true
	}
	i := slices.IndexFunc(rows, func(row Row) bool { return row["id"] == op.id })
	if i < 0 {
		return rows, change{}, false
	}
	if op.kind == remove {
		return slices.Delete(slices.Clone(rows), i, i+1), change{before: rows[i]}, true
	}
	updated := maps.Clone(rows[i])
	data.Fill(updated, op.cells)
	if maps.Equal(rows[i], updated) {
		return rows, change{}, false
	}
	next := slices.Clone(rows)
	next[i] = updated
	return next, change{before: rows[i], after: updated}, true
}

func (b *Book) entries(entry Change, c change) []Row {
	if c.before == nil {
		entry.Action = "insert"
		return []Row{b.changes.Row(entry)}
	}
	entry.Action = "set"
	if c.after == nil {
		entry.Action = "delete"
	}
	out := []Row{}
	for _, column := range differing(c.before, c.after) {
		entry.Column, entry.Previous = column, c.before[column]
		out = append(out, b.changes.Row(entry))
	}
	return out
}

func differing(before, after Row) []string {
	both := maps.Clone(before)
	maps.Copy(both, after)
	return slices.DeleteFunc(slices.Sorted(maps.Keys(both)), func(column string) bool { return before[column] == after[column] })
}
