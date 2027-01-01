package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"heliosian/internal/access"
	"heliosian/internal/artifacts"
	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/claude"
	"heliosian/internal/parallel"
	"heliosian/internal/store"
	"heliosian/internal/workload"
)

const (
	searchFolder   = "search"
	SearchLimit    = 10
	searchRefs     = 5
	searchFloor    = 0.67
	searchChunk    = 1500
	searchHeadLine = 2000
	searchMakers   = 4
	searchLoaders  = 128
	searchTimeout  = 2 * time.Minute
	searchAttempts = 3
	searchShortest = 10
)

var searchTables = []string{"GROUP", "PERSON", "DOCUMENT"}

var searchExclusions = []string{
	`(from PERSON (where (not (in id (members (slug "everyone"))))))`,
	servingQuery(),
	`(from GROUP (where (= kind "event") (= parent.kind "event")))`,
	`(from GROUP (where (in kind "day_part" "day" "category")))`,
	`(from GROUP (where (= kind "admins")))`,
}

func servingQuery() string {
	serves := []string{}
	for _, column := range servingColumns {
		serves = append(serves, `(in id (select GROUP.`+column+`))`)
	}
	return `(from GROUP (where (!= kind "family") (or ` + strings.Join(serves, " ") + `)))`
}

var searchFiller = map[string]bool{
	"an": true, "and": true, "are": true, "as": true, "at": true, "be": true, "by": true, "did": true, "do": true, "does": true,
	"for": true, "from": true, "had": true, "has": true, "have": true, "how": true, "in": true, "is": true, "it": true, "its": true,
	"of": true, "on": true, "or": true, "that": true, "the": true, "their": true, "them": true, "they": true, "this": true, "to": true,
	"was": true, "were": true, "what": true, "when": true, "where": true, "which": true, "who": true, "whom": true, "whose": true, "why": true,
	"will": true, "with": true,
}

var terminalNames = map[string]struct{ label, of, published string }{
	"mail":     {"Email", "email", "Sent"},
	"file":     {"File", "file", "Updated"},
	"calendar": {"Calendar", "calendar", "Updated"},
	"wiki":     {"Wiki page", "wiki page", "Updated"},
}

const searchSystem = `You write the search entry for one thing in Helios, the apps of a small K-8 school community: a person, a group - a family, a classroom, an event, a volunteer activity, a party, an email list, a category and the like - or the text of something the community received or shared - an email's body, a file attached to it, an image it shows, a page it links to, or a shared file, year calendar or wiki page itself - read as text and headed by where it came from. You are given what everyone who can see it can read. Search shows its summary under its name in a list of results.`

var searchSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"summary": map[string]any{
			"type":        "string",
			"description": "One or two plain sentences saying what it is. Say only what the text says, never what it leaves out: no \"no further details are given\". Never comment on the text itself: not what it gives, lacks or appears to be. Write one however little the text says, saying what that little is.",
		},
	},
	"required":             []string{"summary"},
	"additionalProperties": false,
}

func SearchSummaryRequest(input string) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{
		Model:        claude.SearchSummaryModel,
		MaxTokens:    32000,
		System:       []anthropic.TextBlockParam{{Text: searchSystem}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(input))},
		OutputConfig: anthropic.OutputConfigParam{Effort: claude.SearchSummaryEffort, Format: anthropic.JSONOutputFormatParam{Schema: searchSchema}},
	}
}

type SearchEntry struct {
	Summary     string        `json:"summary"`
	Chunks      []SearchChunk `json:"chunks"`
	Fingerprint []uint32      `json:"fingerprint,omitempty"`
	Failures    int           `json:"failures,omitempty"`
	generation  int64
}

type SearchChunk struct {
	Text   string    `json:"text"`
	Vector []float32 `json:"vector"`
}

type SearchRef struct {
	SupersededBy    string  `json:"superseded_by,omitempty"`
	ReplacementHref string  `json:"replacement_href,omitempty"`
	Extract         string  `json:"extract"`
	Document        string  `json:"document"`
	Source          string  `json:"source,omitempty"`
	Href            string  `json:"href,omitempty"`
	FirstPage       int     `json:"first_page,omitempty"`
	LastPage        int     `json:"last_page,omitempty"`
	Terminal        string  `json:"terminal"`
	Name            string  `json:"name"`
	Summary         string  `json:"summary"`
	Score           float64 `json:"score,omitempty"`
}

type SearchResult struct {
	ID      string      `json:"id,omitempty"`
	Name    string      `json:"name,omitempty"`
	Href    string      `json:"href,omitempty"`
	Summary string      `json:"summary,omitempty"`
	Score   float64     `json:"score,omitempty"`
	Refs    []SearchRef `json:"refs,omitempty"`
}

type SearchRow struct {
	Table, Head, Input, Object, Name, Href, When string
	Source, SourceLine, SourceHref, Terminal     string
	FirstPage, LastPage                          int
}

func (r SearchRow) nameOnly() bool {
	if r.Table != "PERSON" {
		return false
	}
	for _, line := range strings.Split(r.Input, "\n")[1:] {
		if !strings.HasPrefix(line, "Pronouns: ") {
			return false
		}
	}
	return true
}

func (r SearchRow) body() string {
	if r.Head == "" {
		return r.Input
	}
	return strings.TrimPrefix(r.Input, r.Head+"\n\n")
}

type SearchIndex struct {
	mu             sync.RWMutex
	rows           map[string]SearchRow
	entries        map[string]*SearchEntry
	missing        map[string]bool
	dropped        map[string]int64
	full           bool
	view           *searchView
	version        int
	indexedVersion int
	following      bool
	poke           wake
	reindex        wake
}

func NewSearchIndex() *SearchIndex {
	return &SearchIndex{rows: map[string]SearchRow{}, entries: map[string]*SearchEntry{}, missing: map[string]bool{}, dropped: map[string]int64{}, view: emptyView(), indexedVersion: -1, poke: newWake(), reindex: newWake()}
}

func (m *Model) searchProcessing() queueCount {
	in := m.services.inbox(searchInbox)
	in.mu.Lock()
	pending := len(in.pending)
	in.mu.Unlock()
	x := m.index
	x.mu.RLock()
	busy := pending > 0 || x.following || x.full || x.version != x.indexedVersion
	for _, row := range x.rows {
		if entry := x.entries[row.Object]; entry != nil && entry.unfinished() {
			busy = true
			break
		}
	}
	x.mu.RUnlock()
	count := 0
	if busy {
		count = 1
	}
	return queueCount{Name: "search processing", About: "committed changes being read or rebuilt into the in-memory search index", Pending: count, Total: count}
}

func (x *SearchIndex) drop(object string) {
	x.mu.Lock()
	if e := x.entries[object]; e != nil {
		x.dropped[object] = e.generation
	} else {
		x.dropped[object] = 0
	}
	delete(x.entries, object)
	x.full = true
	x.version++
	x.mu.Unlock()
	x.poke.poke()
}

func (x *SearchIndex) rebuild() {
	x.mu.Lock()
	x.full = true
	x.mu.Unlock()
	x.poke.poke()
}

func (m *Model) searchReach(c Change) []string {
	ids := []string{}
	for _, row := range []store.Row{c.Old, c.New} {
		if row == nil {
			continue
		}
		ids = append(ids, row["id"])
		switch c.Table {
		case "GROUP":
			for _, column := range servingColumns {
				if row[column] != "" {
					ids = append(ids, row[column])
				}
			}
			ids = append(ids, m.groupsBelow(row["id"])...)
			for _, column := range []string{"classroom", "crew", "department"} {
				for _, p := range m.Table("PERSON").Referencing(column, row["id"]) {
					ids = append(ids, p["id"])
				}
			}
		case "MEMBER":
			ids = append(ids, row["group"], row["person"])
			for _, member := range m.Table("MEMBER").Referencing("person", row["person"]) {
				ids = append(ids, member["group"])
			}
		case "PERSON":
			for _, member := range m.Table("MEMBER").Referencing("person", row["id"]) {
				ids = append(ids, member["group"])
			}
			for _, d := range m.Table("DOCUMENT").Referencing("author", row["id"]) {
				ids = append(ids, m.documentsUnder(d["id"])...)
			}
		case "DOCUMENT":
			ids = append(ids, m.documentsUnder(row["id"])...)
		case "CONTENT":
			for _, d := range m.Table("DOCUMENT").Referencing("content", row["id"]) {
				ids = append(ids, d["id"])
			}
		}
	}
	return ids
}

func (m *Model) groupsBelow(id string) []string {
	out := []string{}
	for next, seen := []string{id}, map[string]bool{id: true}; len(next) > 0; next = next[1:] {
		for _, g := range m.Table("GROUP").Referencing("parent", next[0]) {
			if !seen[g["id"]] {
				seen[g["id"]] = true
				out = append(out, g["id"])
				next = append(next, g["id"])
			}
		}
	}
	return out
}

func (m *Model) documentsUnder(id string) []string {
	out := []string{id}
	docs := m.Table("DOCUMENT")
	for _, column := range []string{"terminal", "source", "parent"} {
		for _, d := range docs.Referencing(column, id) {
			out = append(out, d["id"])
		}
	}
	return out
}

func (x *SearchIndex) current() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.version
}

func (x *SearchIndex) generatedRows() ([]store.Row, int) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	out := []store.Row{}
	for _, id := range slices.Sorted(maps.Keys(x.rows)) {
		r := x.rows[id]
		row := store.Row{"id": Derive(SearchPrefix, id), "target": id, "input": r.Input, "object": r.Object, "made": "No", "source": r.Source, "terminal": r.Terminal}
		if e := x.entries[r.Object]; e != nil {
			row["summary"], row["chunks"], row["failures"], row["made"] = e.Summary, strconv.Itoa(len(e.Chunks)), strconv.Itoa(e.Failures), "Yes"
		}
		out = append(out, row)
	}
	return out, x.version
}

type Searcher struct {
	*SearchIndex
	s       *Store
	bucket  *blob.Bucket
	vertex  *artifacts.Vertex
	client  *anthropic.Client
	texts   map[string]string
	pending []string
	waiting map[string]bool
	swept   bool
	wake    wake
	ready   chan struct{}
}

func NewSearcher(s *Store, bucket *blob.Bucket, vertex *artifacts.Vertex) *Searcher {
	x := &Searcher{SearchIndex: s.Model().index, s: s, bucket: bucket, vertex: vertex, texts: map[string]string{}, waiting: map[string]bool{}, wake: newWake(), ready: make(chan struct{})}
	go x.follow()
	go x.index()
	s.OnTick(x.rebuild)
	x.rebuild()
	return x
}

func (x *Searcher) StartMaking(anthropicKey string) {
	client := anthropic.NewClient(option.WithAPIKey(anthropicKey))
	x.mu.Lock()
	x.client = &client
	x.mu.Unlock()
	for range searchMakers {
		go x.make()
	}
	x.rebuild()
}

func SearchObject(input string) string {
	sum := sha256.Sum256([]byte(input))
	return searchFolder + "/" + hex.EncodeToString(sum[:]) + ".json"
}

func (m *Model) searchExcluded() map[string]bool {
	out := map[string]bool{}
	for _, src := range searchExclusions {
		q, err := Parse(src)
		if err != nil {
			panic(fmt.Sprintf("search exclusion %s: %v", src, err))
		}
		for _, id := range m.Run(context.Background(), q, Env{System: "search", Now: time.Now()}).IDs {
			out[id] = true
		}
	}
	return out
}

func (m *Model) SearchInputs(texts map[string]string) map[string]SearchRow {
	out := map[string]SearchRow{}
	excluded := m.searchExcluded()
	for _, table := range []string{"GROUP", "PERSON"} {
		for _, row := range m.Shown(table).All() {
			if r, ok := m.namedSearchRow(table, row, excluded); ok {
				out[row["id"]] = r
			}
		}
	}
	for _, row := range m.markdownDocuments() {
		if r, ok := m.documentSearchRow(row, texts); ok {
			out[row["id"]] = r
		}
	}
	return out
}

func (m *Model) searchRowOf(id string, texts map[string]string, excluded map[string]bool) (SearchRow, bool) {
	table, _ := TableOf(id)
	switch table {
	case "GROUP", "PERSON":
		row, ok := m.Shown(table).Get(id)
		if !ok {
			return SearchRow{}, false
		}
		return m.namedSearchRow(table, row, excluded)
	case "DOCUMENT":
		row, ok := m.Shown(table).Get(id)
		if !ok || !m.markdownDocument(row) {
			return SearchRow{}, false
		}
		return m.documentSearchRow(row, texts)
	}
	return SearchRow{}, false
}

func (m *Model) namedSearchRow(table string, row store.Row, excluded map[string]bool) (SearchRow, bool) {
	input := m.searchInput(table, row)
	if input == "" || excluded[row["id"]] {
		return SearchRow{}, false
	}
	name, when := row["name"], row["start"]
	if table == "PERSON" {
		name, when = row["name_show"], ""
	}
	return SearchRow{Table: table, Input: input, Object: SearchObject(input), Name: name, Href: row["href"], When: when}, true
}

func (m *Model) documentSearchRow(row store.Row, texts map[string]string) (SearchRow, bool) {
	text, ok := texts[row["content"]]
	if !ok {
		return SearchRow{}, false
	}
	docs := m.Shown("DOCUMENT")
	terminal, source := row, row
	if row["kind"] == "" {
		terminal, _ = docs.Get(row["terminal"])
		source, _ = docs.Get(row["source"])
	}
	line := m.sourceLine(source, terminal)
	head := m.extractHead(terminal, line)
	input := head + "\n\n" + strings.TrimSpace(text)
	name := terminal["name"]
	if name == "" {
		name = terminal["id"]
	}
	parent, _ := docs.Get(row["parent"])
	first, _ := strconv.Atoi(parent["first_page"])
	last, _ := strconv.Atoi(parent["last_page"])
	return SearchRow{Table: "DOCUMENT", Head: head, Input: input, Object: SearchObject(input), Name: name, Href: terminal["href"], When: terminal["published"], Source: source["id"], SourceLine: line, SourceHref: source["href"], Terminal: terminal["id"], FirstPage: first, LastPage: last}, true
}

func (m *Model) sourceLine(source, terminal store.Row) string {
	if source["id"] == terminal["id"] {
		return ""
	}
	of := "the " + terminalNames[terminal["kind"]].of
	content, _ := m.Shown("CONTENT").Get(source["content"])
	mime := baseType(content["mime"])
	parts := []string{}
	switch source["relation"] {
	case "part":
		switch {
		case source["filename"] != "":
			parts = append(parts, "attached file", mime, fmt.Sprintf("filename %q", source["filename"]))
		case strings.HasPrefix(mime, "text/"):
			parts = append(parts, "email body", mime)
		default:
			parts = append(parts, "embedded in "+of, mime)
		}
	case "image":
		parts = append(parts, "image shown in "+of, mime)
	case "linked":
		parts = append(parts, "linked from "+of, mime)
		if source["name"] != "" {
			parts = append(parts, fmt.Sprintf("link text %q", source["name"]))
		}
		parts = append(parts, source["url"])
	default:
		panic(fmt.Sprintf("search: %s is the source of an extract with relation %q", source["id"], source["relation"]))
	}
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ", ")
}

func (m *Model) markdownDocuments() []store.Row {
	out := []store.Row{}
	for _, row := range m.Shown("DOCUMENT").All() {
		if m.markdownDocument(row) {
			out = append(out, row)
		}
	}
	return out
}

func (m *Model) markdownDocument(row store.Row) bool {
	if row["relation"] != "extract" && !liveWiki(row) && row["kind"] != "file" {
		return false
	}
	c, ok := m.Shown("CONTENT").Get(row["content"])
	return ok && baseType(c["mime"]) == "text/markdown"
}

func SearchTexts(ctx context.Context, m *Model, bucket *blob.Bucket, held map[string]string) (map[string]string, error) {
	contents := m.Shown("CONTENT")
	out := map[string]string{}
	missing := []store.Row{}
	for _, row := range m.markdownDocuments() {
		id := row["content"]
		if _, done := out[id]; done {
			continue
		}
		if text, ok := held[id]; ok {
			out[id] = text
			continue
		}
		c, _ := contents.Get(id)
		out[id] = ""
		missing = append(missing, c)
	}
	texts := parallel.Run(missing, searchLoaders, func(c store.Row) (string, error) {
		raw, _, err := bucket.Get(ctx, c["blob"])
		return string(raw), err
	})
	for _, text := range texts {
		if text.Err != nil {
			return nil, fmt.Errorf("read %s: %w", text.Input["blob"], text.Err)
		}
		out[text.Input["id"]] = text.Value
	}
	return out, nil
}

func (m *Model) extractHead(terminal store.Row, source string) string {
	lines := []string{}
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			lines = append(lines, label+": "+clipText(value, searchHeadLine))
		}
	}
	names := terminalNames[terminal["kind"]]
	add(names.label, terminal["name"])
	add("Kind", terminal["kind"])
	add(names.published, terminal["published"])
	if author, ok := m.Shown("PERSON").Get(terminal["author"]); ok {
		add("From", author["name_show"])
	}
	add("Source", source)
	return strings.Join(lines, "\n")
}

func (m *Model) searchInput(table string, row store.Row) string {
	lines := []string{}
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value == "" {
			return
		}
		if label == "" {
			lines = append(lines, value)
			return
		}
		lines = append(lines, label+": "+value)
	}
	groups := m.Shown("GROUP")
	name := func(id string) string {
		g, _ := groups.Get(id)
		return g["name"]
	}
	switch table {
	case "GROUP":
		add("", row["name"])
		add("", row["subtitle"])
		add("Kind", row["kind"])
		above, room := []string{}, searchHeadLine
		for id := row["parent"]; id != "" && room > 0; {
			g, ok := groups.Get(id)
			if !ok {
				break
			}
			name := clipText(g["name"], room)
			above = append([]string{name}, above...)
			room -= utf8.RuneCountInString(name)
			id = g["parent"]
		}
		add("Under", strings.Join(above, " › "))
		add("When", strings.TrimSpace(row["start"]+" "+row["end"]))
		add("Timing", row["timing"])
		add("Location", row["location"])
		if row["kind"] == "family" {
			children, parents := m.familyMembers(row["id"])
			add("Children", strings.Join(children, ", "))
			add("Parents", strings.Join(parents, ", "))
		} else {
			add("", row["description"])
		}
	case "PERSON":
		add("", row["name_show"])
		add("Pronouns", row["pronouns"])
		add("Grade", row["grade"])
		add("Classroom", name(row["classroom"]))
		add("Crew", name(row["crew"]))
		add("Department", name(row["department"]))
		add("Job", row["job_title"])
		add("", row["facts"])
		add("", row["vc_bio"])
	}
	return strings.Join(lines, "\n")
}

func (m *Model) familyMembers(family string) (children, parents []string) {
	students := m.students()
	for _, row := range m.Shown("MEMBER").Referencing("group", family) {
		p, ok := m.Shown("PERSON").Get(row["person"])
		if row["member"] != "yes" || !ok || p["deactivated"] != "" {
			continue
		}
		if students[row["person"]] {
			children = append(children, p["name_show"])
			continue
		}
		parents = append(parents, p["name_show"])
	}
	return children, parents
}

func (x *Searcher) follow() {
	for range x.poke {
		x.followChanges()
	}
}

func (x *Searcher) followChanges() {
	x.mu.Lock()
	x.following = true
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		x.following = false
		x.mu.Unlock()
	}()
	start := time.Now()
	x.mu.Lock()
	dropped := maps.Clone(x.dropped)
	clear(x.dropped)
	full := x.full
	x.full = false
	x.mu.Unlock()
	in := x.s.Model().services.inbox(searchInbox)
	changes := in.take()
	for hash, generation := range dropped {
		if generation == 0 {
			continue
		}
		if err := x.bucket.Remove(context.Background(), hash, generation); err != nil {
			slog.Error("search: remove a deleted entry", "object", hash, "error", err)
		}
	}
	if len(dropped) > 0 {
		slog.Info("search: removed deleted entries", "objects", len(dropped))
	}
	if !full && len(changes) == 0 {
		return
	}
	m := x.s.Model()
	dirty := map[string]bool{}
	for _, d := range changes {
		for _, id := range m.searchReach(d.change) {
			dirty[id] = true
		}
	}
	rows, err := parallel.Read(func() (map[string]SearchRow, error) { return x.rowsFor(m, full, dirty) })
	if err != nil {
		slog.Error("search: read the extracts", "error", err)
		x.mu.Lock()
		x.full = x.full || full
		x.mu.Unlock()
		in.giveBack(changes)
		return
	}
	x.mu.Lock()
	if full && len(x.rows) > 0 {
		corrected := correctedRows(x.rows, rows, dirty)
		slog.Info("search: full pass", "rows", len(rows), "corrected", len(corrected), "ids", corrected[:min(len(corrected), 10)], "took", time.Since(start).Round(time.Millisecond))
	}
	wanted := map[string]bool{}
	unknown := map[string]bool{}
	for _, r := range rows {
		wanted[r.Object] = true
		if _, gone := x.dropped[r.Object]; x.entries[r.Object] == nil && !x.missing[r.Object] && !gone {
			unknown[r.Object] = true
		}
	}
	removed := map[string]int64{}
	for _, r := range x.rows {
		if e := x.entries[r.Object]; x.client != nil && !wanted[r.Object] && e != nil {
			removed[r.Object] = e.generation
		}
	}
	sweep := x.client != nil && !x.swept
	x.swept = x.swept || sweep
	if !maps.Equal(x.rows, rows) {
		x.rows = rows
		x.version++
	}
	for hash := range x.entries {
		if !wanted[hash] {
			delete(x.entries, hash)
		}
	}
	for hash := range x.missing {
		if !wanted[hash] {
			delete(x.missing, hash)
		}
	}
	x.mu.Unlock()
	if sweep {
		x.strays(wanted, removed)
	}
	if len(removed) > 0 {
		slog.Info("search: remove the unwanted entries", "objects", len(removed))
	}
	for _, hash := range slices.Sorted(maps.Keys(removed)) {
		if err := x.bucket.Remove(context.Background(), hash, removed[hash]); err != nil {
			slog.Error("search: remove", "object", hash, "error", err)
		}
	}
	toLoad := slices.Sorted(maps.Keys(unknown))
	loaded := parallel.Run(toLoad, searchLoaders, x.load)
	x.mu.Lock()
	for _, result := range loaded {
		hash := result.Input
		if result.Err != nil {
			slog.Error("search: load", "object", hash, "error", result.Err)
			continue
		}
		if result.Value != nil {
			x.entries[hash] = result.Value
			x.version++
			continue
		}
		x.missing[hash] = true
	}
	missing := len(x.missing)
	if x.client != nil {
		for _, hash := range slices.Sorted(maps.Keys(wanted)) {
			if e := x.entries[hash]; e == nil || e.unfinished() {
				x.enqueue(hash)
			}
		}
	}
	rebuild := x.version != x.indexedVersion
	x.mu.Unlock()
	if len(unknown) > 0 {
		slog.Info("search: read the index", "rows", len(rows), "loaded", len(unknown), "missing", missing, "took", time.Since(start).Round(time.Millisecond))
	}
	if rebuild {
		x.reindex.poke()
	}
}

func correctedRows(was, now map[string]SearchRow, dirty map[string]bool) []string {
	out := []string{}
	for id, r := range now {
		if !dirty[id] && was[id].Object != r.Object {
			out = append(out, id)
		}
	}
	for id := range was {
		if _, ok := now[id]; !ok && !dirty[id] {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (x *Searcher) rowsFor(m *Model, full bool, dirty map[string]bool) (map[string]SearchRow, error) {
	if full {
		texts, err := SearchTexts(context.Background(), m, x.bucket, x.texts)
		if err != nil {
			return nil, err
		}
		x.texts = texts
		return workload.Run(context.Background(), x.s.Work, func() (map[string]SearchRow, error) { return m.SearchInputs(texts), nil })
	}
	if err := x.readTexts(m, dirty); err != nil {
		return nil, err
	}
	return workload.Run(context.Background(), x.s.Work, func() (map[string]SearchRow, error) {
		x.mu.RLock()
		rows := maps.Clone(x.rows)
		x.mu.RUnlock()
		excluded := m.searchExcluded()
		for id := range dirty {
			delete(rows, id)
			if r, ok := m.searchRowOf(id, x.texts, excluded); ok {
				rows[id] = r
			}
		}
		return rows, nil
	})
}

func (x *Searcher) readTexts(m *Model, dirty map[string]bool) error {
	contents := m.Shown("CONTENT")
	for id := range dirty {
		row, ok := m.Shown("DOCUMENT").Get(id)
		if !ok || !m.markdownDocument(row) {
			continue
		}
		if _, held := x.texts[row["content"]]; held {
			continue
		}
		c, _ := contents.Get(row["content"])
		raw, _, err := x.bucket.Get(context.Background(), c["blob"])
		if err != nil {
			return fmt.Errorf("read %s: %w", c["blob"], err)
		}
		x.texts[row["content"]] = string(raw)
	}
	return nil
}

func (x *Searcher) strays(wanted map[string]bool, removed map[string]int64) {
	held, err := x.bucket.List(context.Background(), searchFolder+"/")
	if err != nil {
		slog.Error("search: list the entries", "error", err)
		x.mu.Lock()
		x.swept = false
		x.mu.Unlock()
		return
	}
	for _, o := range held {
		if !wanted[o.Name] {
			removed[o.Name] = o.Generation
		}
	}
}

func (x *Searcher) index() {
	vectors := map[string]*vectorIndex{}
	for _, t := range searchTables {
		vectors[t] = &vectorIndex{}
	}
	for range x.reindex {
		pass := func() error {
			start := time.Now()
			x.mu.RLock()
			version := x.version
			if x.indexedVersion == version {
				x.mu.RUnlock()
				return nil
			}
			rows := x.rows
			entries := map[string]*SearchEntry{}
			byTable := map[string]map[string]*SearchEntry{}
			for _, t := range searchTables {
				byTable[t] = map[string]*SearchEntry{}
			}
			for _, r := range rows {
				if e := x.entries[r.Object]; e != nil {
					entries[r.Object] = e
					if !r.nameOnly() {
						byTable[r.Table][r.Object] = e
					}
				}
			}
			x.mu.RUnlock()
			next := map[string]*vectorIndex{}
			cells := 0
			for _, t := range searchTables {
				next[t] = vectors[t].update(byTable[t])
				cells += len(next[t].centroids)
			}
			vectors = next
			view := buildView(rows, entries, vectors)
			x.mu.Lock()
			x.view = view
			x.indexedVersion = version
			x.mu.Unlock()
			slog.Info("search: indexed", "entries", len(entries), "names", len(view.names), "cells", cells, "groups", len(view.members), "took", time.Since(start).Round(time.Millisecond))
			select {
			case <-x.ready:
			default:
				close(x.ready)
			}
			return nil
		}
		err := parallel.Caught(func() error { return x.s.Work.Do(context.Background(), pass) })
		if err != nil {
			slog.Error("search: index", "error", err)
		}
	}
}

func (x *Searcher) Ready() <-chan struct{} {
	return x.ready
}

func (x *Searcher) load(hash string) (*SearchEntry, error) {
	raw, generation, err := x.bucket.GetVersion(context.Background(), hash)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entry := &SearchEntry{generation: generation}
	if err := json.Unmarshal(raw, entry); err != nil {
		return nil, fmt.Errorf("read %s: %w", hash, err)
	}
	return entry, nil
}

func (x *Searcher) enqueue(hash string) {
	if x.waiting[hash] {
		return
	}
	x.waiting[hash] = true
	x.pending = append(x.pending, hash)
	x.wake.poke()
}

func (x *Searcher) next() (SearchRow, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for len(x.pending) > 0 {
		hash := x.pending[0]
		x.pending = x.pending[1:]
		delete(x.waiting, hash)
		if e := x.entries[hash]; !x.missing[hash] && e != nil && !e.unfinished() {
			continue
		}
		for _, r := range x.rows {
			if r.Object != hash {
				continue
			}
			if len(x.pending) > 0 {
				x.wake.poke()
			}
			return r, true
		}
	}
	return SearchRow{}, false
}

func (x *Searcher) make() {
	for {
		row, ok := x.next()
		if !ok {
			<-x.wake
			continue
		}
		hash := row.Object
		start := time.Now()
		x.mu.Lock()
		was := x.entries[hash]
		x.mu.Unlock()
		if was == nil {
			was = &SearchEntry{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
		entry := &SearchEntry{Summary: was.Summary, Chunks: was.Chunks, Fingerprint: was.Fingerprint, Failures: was.Failures}
		err := parallel.Caught(func() error { return x.fill(ctx, row, entry) })
		cancel()
		if err != nil {
			entry.Failures++
			slog.Warn("search: make failed", "object", hash, "failures", entry.Failures, "error", err)
		}
		raw, _ := json.Marshal(entry)
		entry.generation, err = x.bucket.Put(context.Background(), hash, "application/json", raw, was.generation)
		if errors.Is(err, blob.ErrChanged) {
			x.reload(hash)
			continue
		}
		if err != nil {
			slog.Error("search: store", "object", hash, "error", err)
			continue
		}
		x.mu.Lock()
		if !x.missing[hash] && x.entries[hash] == nil {
			x.mu.Unlock()
			if err := x.bucket.Remove(context.Background(), hash, entry.generation); err != nil {
				slog.Error("search: remove", "object", hash, "error", err)
			}
			continue
		}
		x.entries[hash] = entry
		delete(x.missing, hash)
		x.version++
		if entry.unfinished() {
			x.enqueue(hash)
		}
		x.mu.Unlock()
		x.reindex.poke()
		slog.Info("search: made", "object", hash, "failures", entry.Failures, "took", time.Since(start).Round(time.Millisecond))
	}
}

func (x *Searcher) reload(hash string) {
	loaded, err := x.load(hash)
	if err != nil {
		slog.Error("search: reload an entry another writer stored", "object", hash, "error", err)
		return
	}
	slog.Info("search: another writer stored the entry", "object", hash, "found", loaded != nil)
	x.mu.Lock()
	if x.entries[hash] == nil && !x.missing[hash] {
		x.mu.Unlock()
		return
	}
	if loaded == nil {
		delete(x.entries, hash)
		x.missing[hash] = true
	} else {
		x.entries[hash] = loaded
		delete(x.missing, hash)
	}
	x.version++
	if loaded == nil || loaded.unfinished() {
		x.enqueue(hash)
	}
	x.mu.Unlock()
	x.reindex.poke()
}

func (e *SearchEntry) unfinished() bool {
	return e.Summary == "" && e.Failures < searchAttempts
}

func (x *Searcher) fill(ctx context.Context, row SearchRow, entry *SearchEntry) error {
	if row.Table == "DOCUMENT" && entry.Fingerprint == nil {
		entry.Fingerprint = fingerprint(row.body())
	}
	if len(entry.Chunks) == 0 {
		texts := searchChunks(row.Head, row.body())
		vectors, err := x.vertex.Embed(ctx, texts, false)
		if err != nil {
			return err
		}
		chunks := []SearchChunk{}
		for i, text := range texts {
			normalize(vectors[i])
			chunks = append(chunks, SearchChunk{Text: text, Vector: vectors[i]})
		}
		entry.Chunks = chunks
	}
	if entry.Summary == "" {
		answer := &SearchEntry{}
		if _, err := claude.JSON(ctx, *x.client, SearchSummaryRequest(row.Input), answer); err != nil {
			return err
		}
		if utf8.RuneCountInString(strings.TrimSpace(answer.Summary)) < searchShortest {
			return fmt.Errorf("the summary is too short: %q", answer.Summary)
		}
		entry.Summary = strings.TrimSpace(answer.Summary)
	}
	return nil
}

func searchChunks(head, body string) []string {
	pieces := []string{}
	current := ""
	for line := range strings.SplitSeq(body, "\n") {
		if current != "" && len(current)+len(line)+1 > searchChunk {
			pieces = append(pieces, current)
			current = ""
		}
		if current != "" {
			current += "\n"
		}
		current += line
	}
	pieces = append(pieces, current)
	if head == "" {
		return pieces
	}
	for i, p := range pieces {
		pieces[i] = head + "\n\n" + p
	}
	return pieces
}

func normalize(v []float32) {
	sum := 0.0
	for _, f := range v {
		sum += float64(f) * float64(f)
	}
	if sum == 0 {
		return
	}
	n := float32(math.Sqrt(sum))
	for i := range v {
		v[i] /= n
	}
}

func searchTerms(words string) []string {
	out := []string{}
	for _, t := range strings.FieldsFunc(strings.ToLower(words), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(t) > 1 && !searchFiller[t] && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func (x *Searcher) snapshot() *searchView {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.view
}

func SearchLimits(asked map[string]int) (map[string]int, error) {
	out := map[string]int{}
	for _, t := range searchTables {
		out[t] = SearchLimit
	}
	for t, n := range asked {
		if _, ok := out[t]; !ok {
			return nil, access.Invalid("limits names %s; search answers %s", t, strings.Join(searchTables, ", "))
		}
		if n < 0 {
			return nil, access.Invalid("the limit for %s is %d; give 0 or more", t, n)
		}
		out[t] = n
	}
	return out, nil
}

func full(out map[string][]SearchResult, limits map[string]int) bool {
	for _, t := range searchTables {
		if len(out[t]) < limits[t] {
			return false
		}
	}
	return true
}

func readable(r *run, table, id string) bool {
	t, _ := Lookup(table)
	got, ok := r.table(t.Name).Get(id)
	return ok && r.readable(t, got)
}

func finds(r *run, table, id string) bool {
	g, _ := r.table("GROUP").Get(id)
	return readable(r, table, id) && (table != "GROUP" || r.groupHolds(foundBy, g))
}

func (r *run) replacementRef(ref SearchRef) SearchRef {
	if replacement := r.documentReplacement(ref.Extract); replacement != nil {
		ref.SupersededBy = replacement["id"]
		ref.ReplacementHref = replacement["href"]
	}
	return ref
}

func (v *searchView) pick(r *run, scores map[string]float64, exact map[string]bool, limits map[string]int) map[string][]SearchResult {
	objects := []string{}
	for object := range scores {
		if slices.ContainsFunc(v.objects[object], func(id string) bool { return limits[v.rows[id].Table] > 0 }) {
			objects = append(objects, object)
		}
	}
	when := func(o string) string {
		return v.rows[v.objects[o][0]].When
	}
	replacements := map[string]store.Row{}
	for _, object := range objects {
		for _, id := range v.objects[object] {
			if limits["DOCUMENT"] > 0 && v.rows[id].Table == "DOCUMENT" {
				replacements[id] = r.documentReplacement(id)
			}
		}
	}
	superseded := map[string]bool{}
	for _, object := range objects {
		for _, id := range v.objects[object] {
			row := v.rows[id]
			if row.Table != "DOCUMENT" || limits["DOCUMENT"] == 0 || (readable(r, "DOCUMENT", id) && replacements[id] == nil) {
				superseded[object] = false
				break
			}
			superseded[object] = true
		}
	}
	slices.SortFunc(objects, func(a, b string) int {
		if superseded[a] != superseded[b] {
			if superseded[a] {
				return 1
			}
			return -1
		}
		if c := cmpDesc(scores[a], scores[b]); c != 0 {
			return c
		}
		if exact[a] != exact[b] {
			if exact[a] {
				return -1
			}
			return 1
		}
		if c := strings.Compare(when(b), when(a)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	out := map[string][]SearchResult{}
	for _, t := range searchTables {
		out[t] = []SearchResult{}
	}
	at := map[string]int{}
	clusters := map[string]int{}
	shown := map[string]bool{}
	for _, o := range objects {
		if full(out, limits) {
			break
		}
		cluster := v.group(o)
		summary := v.entries[o].Summary
		score := math.Round(scores[o]*1000) / 1000
		ids := slices.Clone(v.objects[o])
		slices.SortStableFunc(ids, func(a, b string) int {
			if (replacements[a] != nil) == (replacements[b] != nil) {
				return 0
			}
			if replacements[a] != nil {
				return 1
			}
			return -1
		})
		for _, id := range ids {
			row := v.rows[id]
			if limits[row.Table] == 0 {
				continue
			}
			if row.Table != "DOCUMENT" {
				if len(out[row.Table]) < limits[row.Table] && finds(r, row.Table, id) {
					out[row.Table] = append(out[row.Table], SearchResult{ID: id, Name: row.Name, Href: row.Href, Summary: summary, Score: score})
				}
				continue
			}
			if shown[row.Source] || !readable(r, row.Table, id) {
				continue
			}
			docs := out["DOCUMENT"]
			i, ok := at[row.Terminal]
			if !ok {
				i, ok = clusters[cluster]
			}
			if !ok {
				if len(docs) >= limits["DOCUMENT"] {
					continue
				}
				docs = append(docs, SearchResult{})
				i = len(docs) - 1
				at[row.Terminal] = i
			}
			if len(docs[i].Refs) < searchRefs {
				ref := r.replacementRef(row.ref(id, summary))
				ref.Score = score
				docs[i].Refs = append(docs[i].Refs, ref)
			}
			if _, ok := clusters[cluster]; !ok {
				clusters[cluster] = i
			}
			shown[row.Source] = true
			out["DOCUMENT"] = docs
		}
	}
	return out
}

func (v *searchView) byMeaning(r *run, query []float32, limits map[string]int) (map[string]float64, map[string]int, int) {
	scores := map[string]float64{}
	scanned := map[string]int{}
	of := 0
	for _, t := range searchTables {
		index := v.vectors[t]
		order := index.order(query)
		of += len(order)
		if limits[t] == 0 {
			continue
		}
		own := map[string]float64{}
		for scanned[t] < len(order) {
			batch := order[scanned[t]:min(scanned[t]+searchProbe, len(order))]
			index.scan(query, batch, own)
			scanned[t] += len(batch)
			results := v.pick(r, own, nil, map[string]int{t: limits[t]})[t]
			current := 0
			for _, result := range results {
				if t != "DOCUMENT" || slices.ContainsFunc(result.Refs, func(ref SearchRef) bool { return ref.SupersededBy == "" }) {
					current++
				}
			}
			if current == limits[t] {
				break
			}
		}
		maps.Copy(scores, own)
	}
	return scores, scanned, of
}

func (x *Searcher) Names(m *Model, env Env, words string, limits map[string]int) map[string][]SearchResult {
	v := x.snapshot()
	scores, exact := v.byStart(words)
	return v.pick(m.newRun(env), scores, exact, limits)
}

func (x *Searcher) Search(ctx context.Context, m *Model, env Env, words string, limits map[string]int) (map[string][]SearchResult, error) {
	start := time.Now()
	type embedded struct {
		vector []float32
		err    error
		took   time.Duration
	}
	done := make(chan embedded, 1)
	go func() {
		out := embedded{}
		out.err = parallel.Caught(func() error {
			vectors, err := x.vertex.Embed(ctx, []string{words}, true)
			if err != nil {
				return err
			}
			normalize(vectors[0])
			out.vector = vectors[0]
			return nil
		})
		out.took = time.Since(start)
		done <- out
	}()
	v := x.snapshot()
	r := m.newRun(env)
	scores, exact := v.byName(words)
	namesTook := time.Since(start)
	e := <-done
	if e.err != nil {
		return nil, fmt.Errorf("embed the words: %w", e.err)
	}
	waited := time.Since(start)
	near, scanned, of := v.byMeaning(r, e.vector, limits)
	for o, score := range near {
		if _, named := scores[o]; !named {
			scores[o] = score
		}
	}
	out := v.pick(r, scores, exact, limits)
	cells := 0
	for _, n := range scanned {
		cells += n
	}
	slog.InfoContext(ctx, "search", "viewer", env.Viewer, "system", env.System, "names_took", namesTook.Round(time.Millisecond), "embed_took", e.took.Round(time.Millisecond), "meaning_took", (time.Since(start) - waited).Round(time.Millisecond), "cells", cells, "of", of, "cells_group", scanned["GROUP"], "cells_person", scanned["PERSON"], "cells_document", scanned["DOCUMENT"], "took", time.Since(start).Round(time.Millisecond))
	return out, nil
}

func (r SearchRow) ref(extract, summary string) SearchRef {
	return SearchRef{Extract: extract, Document: r.Source, Source: r.SourceLine, Href: r.SourceHref, FirstPage: r.FirstPage, LastPage: r.LastPage, Terminal: r.Terminal, Name: r.Name, Summary: summary}
}

func (x *Searcher) Similar(m *Model, env Env, id string) ([]SearchRef, error) {
	v := x.snapshot()
	r := m.newRun(env)
	clusters := map[string]bool{}
	asked := map[string]bool{}
	for _, o := range slices.Sorted(maps.Keys(v.objects)) {
		for _, rid := range v.objects[o] {
			row := v.rows[rid]
			if row.Table == "DOCUMENT" && (rid == id || row.Source == id || row.Terminal == id) && readable(r, row.Table, rid) {
				clusters[v.group(o)] = true
				asked[rid] = true
			}
		}
	}
	if len(clusters) == 0 {
		return nil, access.Missing("no search entry for %s", id)
	}
	out := []SearchRef{}
	for _, o := range slices.Sorted(maps.Keys(v.objects)) {
		if !clusters[v.group(o)] {
			continue
		}
		for _, rid := range v.objects[o] {
			if !asked[rid] && readable(r, "DOCUMENT", rid) {
				out = append(out, r.replacementRef(v.rows[rid].ref(rid, v.entries[o].Summary)))
			}
		}
	}
	return out, nil
}

func RegisterSearch(mux *http.ServeMux, s *Store, x *Searcher, tokens auth.Tokens) {
	mux.HandleFunc("POST /api/do/search", modelAction(s, tokens, func(ctx context.Context, m *Model, env Env, _ access.Actor, asked struct {
		Words  string         `json:"words"`
		Limits map[string]int `json:"limits"`
		Typing bool           `json:"typing"`
	}) (map[string][]SearchResult, error) {
		if strings.TrimSpace(asked.Words) == "" {
			return nil, access.Invalid("words is required")
		}
		limits, err := SearchLimits(asked.Limits)
		if err != nil {
			return nil, err
		}
		if asked.Typing {
			return x.Names(m, env, asked.Words, limits), nil
		}
		return x.Search(ctx, m, env, asked.Words, limits)
	}))
}
