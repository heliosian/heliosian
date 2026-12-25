package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"heliosian/internal/cells"
	"heliosian/internal/store"
	"heliosian/internal/trace"
)

type Query struct {
	tree    *sexp
	scan    *scan
	order   []orderKey
	limit   int
	include []*pathSpec
	columns []Column
	selects []*selectSpec
	slugs   []string
	size    int
}

type Env struct {
	Viewer string
	Mode   string
	System string
	Whole  bool
	Now    time.Time
	use    *use
}

type Result struct {
	Table     string
	IDs       []string
	Resources map[string]map[string]store.Row
	Err       error
	repeat    bool
}

func (r Result) Rows() []store.Row {
	out := []store.Row{}
	for _, id := range r.IDs {
		out = append(out, r.Resources[r.Table][id])
	}
	return out
}

type scope struct {
	table *Table
	name  string
	outer *scope
}

type frame struct {
	table *Table
	row   store.Row
	name  string
	outer *frame
	run   *run
}

type run struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	m       *Model
	whole   bool
	viewer  store.Row
	mode    string
	system  string
	now     time.Time
	at      time.Time
	rows    map[cellKey]bool
	columns map[cellKey]bool
	every   map[cellKey]bool
	memo    map[string]any
	fusable map[string][]*selectSpec
	filling map[*selectSpec]bool
	queries map[string]Result
	policy  *trace.Span
	span    *trace.Span
	visited int
	held    int
	counted int
	kept    int
	use     *use
}

const (
	queryVisits   = 10_000_000
	maxConditions = 10_000
)

var errConditions = fmt.Errorf("more than %d conditions once the definitions it calls are written out; ask for less at once", maxConditions)

func (r *run) spend(n int) bool {
	select {
	case <-r.ctx.Done():
		return false
	default:
	}
	r.visited += n
	if r.use != nil && r.visited > queryVisits {
		r.cancel(fmt.Errorf("the query visits more than %d rows; narrow it with a where that names the rows it needs", queryVisits))
		return false
	}
	return true
}

// hold counts, roughly, the memory of what the run builds up: the answers it remembers, the rows it answers and the
// values it sorts them by.
func (r *run) hold(bytes int) {
	r.held += bytes
	if r.use != nil && r.held-r.counted >= holdStep {
		r.count(r.held)
	}
}

func (r *run) count(held int) {
	if err := r.use.add(held - r.counted); err != nil {
		r.cancel(err)
	}
	r.counted = held
}

func (r *run) remember(key string, v any) {
	r.memo[key] = v
	size := 128 + len(key)
	if set, ok := v.(*valueSet); ok {
		for k := range set.keys {
			size += keyBytes + len(k)
		}
	}
	r.hold(size)
}

type cellKey struct {
	table, column, id string
}

type selectSpec struct {
	inner  *scan
	column Column
	exact  bool
}

type operand struct {
	t      typ
	local  bool
	cheap  bool
	direct string
	named  []Column
	lit    *sexp
	eval   func(f *frame) value
}

type cond struct {
	eval     func(f *frame) bool
	cheap    bool
	probeCol string
	probe    *operand
	byName   bool
	probeSet func(f *frame) *valueSet
	union    []branch
}

type probe struct {
	col   string
	value *operand
}

type branch struct {
	col   string
	value *operand
	set   func(f *frame) *valueSet
}

type scan struct {
	table    *Table
	name     string
	guarded  bool
	key      string
	outer    []string
	conds    []cond
	probes   []probe
	probeCol string
	probeSet func(f *frame) *valueSet
	union    []branch
}

type orderKey struct {
	path *operand
	desc bool
}

type pathSpec struct {
	steps []Column
}

type define struct {
	params []string
	body   *sexp
}

type compiler struct {
	policy  bool
	rowOnly bool
	defines map[string]*define
	digests map[*sexp]string
	hidden  int
	perRow  int
	touched []*scope
	selects []*selectSpec
	slugs   []string
	size    int
}

func newCompiler(policy bool) *compiler {
	return &compiler{policy: policy, defines: definitions}
}

var keywords = []string{"true", "false", "today", "now", "asc", "desc"}

func Parse(src string) (*Query, error) {
	tree, err := readSexp(src)
	if err != nil {
		return nil, err
	}
	return newCompiler(false).query(tree)
}

func (cx *compiler) query(tree *sexp) (*Query, error) {
	if tree.head() != "from" {
		return nil, tree.errorf("a query starts with from")
	}
	q := &Query{tree: tree}
	s, rest, err := cx.scanHead(tree, 1)
	if err != nil {
		return nil, err
	}
	q.scan = s
	sc := &scope{table: s.table, name: s.name}
	for _, part := range rest {
		switch part.head() {
		case "where":
			conds, err := cx.conds(part.list[1:], sc)
			if err != nil {
				return nil, err
			}
			s.conds = append(s.conds, conds...)
		case "order":
			args := part.list[1:]
			if len(args) == 0 || len(args)%2 != 0 {
				return nil, part.errorf("order takes pairs of a path and asc or desc")
			}
			for i := 0; i < len(args); i += 2 {
				p, err := cx.path(args[i], sc)
				if err != nil {
					return nil, err
				}
				dir := args[i+1]
				if dir.isList() || dir.kind != atomName || (dir.text != "asc" && dir.text != "desc") {
					return nil, dir.errorf("order wants asc or desc after each path")
				}
				q.order = append(q.order, orderKey{path: &p, desc: dir.text == "desc"})
			}
		case "limit":
			if len(part.list) != 2 || part.list[1].isList() || part.list[1].kind != atomNumber {
				return nil, part.errorf("limit takes one number")
			}
			n, ok := new(big.Int).SetString(part.list[1].text, 10)
			if !ok || n.Sign() <= 0 || !n.IsInt64() {
				return nil, part.errorf("limit wants a whole number above zero")
			}
			q.limit = int(n.Int64())
		case "include":
			for _, item := range part.list[1:] {
				p, err := compileInclude(item, s.table)
				if err != nil {
					return nil, err
				}
				q.include = append(q.include, p)
			}
		case "columns":
			if len(part.list) < 2 {
				return nil, part.errorf("columns names at least one column")
			}
			for _, item := range part.list[1:] {
				if item.isList() || item.kind != atomName {
					return nil, item.errorf("columns takes column names")
				}
				c, err := columnNamed(s.table, item.text, item)
				if err != nil {
					return nil, err
				}
				if !slices.ContainsFunc(q.columns, func(held Column) bool { return held.Name == c.Name }) {
					q.columns = append(q.columns, c)
				}
			}
		default:
			return nil, part.errorf("a query's parts are where, order, limit, include and columns")
		}
	}
	s.pickProbe()
	q.selects, q.slugs, q.size = cx.selects, cx.slugs, cx.size
	return q, nil
}

func (q *Query) String() string {
	return q.tree.render(0)
}

func (cx *compiler) scanHead(s *sexp, at int) (*scan, []*sexp, error) {
	if len(s.list) <= at || s.list[at].isList() || s.list[at].kind != atomName {
		return nil, nil, s.errorf("%s needs a table", s.head())
	}
	t, err := tableNamed(s.list[at])
	if err != nil {
		return nil, nil, err
	}
	out := &scan{table: t, guarded: !cx.policy}
	rest := s.list[at+1:]
	if len(rest) > 0 && !rest[0].isList() && rest[0].kind == atomAt {
		out.name = rest[0].text
		if out.name == "viewer" {
			return nil, nil, rest[0].errorf("@viewer is the viewer and can't name a row")
		}
		rest = rest[1:]
	}
	if out.name == "" {
		cx.hidden++
		out.name = fmt.Sprintf("_%d", cx.hidden)
	}
	return out, rest, nil
}

func tableNamed(s *sexp) (*Table, error) {
	t, ok := Lookup(s.text)
	if !ok {
		names := []string{}
		for _, t := range Tables {
			names = append(names, t.Name)
		}
		return nil, s.errorf("no table %s%s", s.text, suggest(s.text, names))
	}
	return t, nil
}

func (cx *compiler) scan(s *sexp, at int, outer *scope, also func(*scope) error) (*scan, error) {
	out, rest, err := cx.scanHead(s, at)
	if err != nil {
		return nil, err
	}
	inner := &scope{table: out.table, name: out.name, outer: outer}
	mark := len(cx.touched)
	out.conds, err = cx.conds(rest, inner)
	if err != nil {
		return nil, err
	}
	if also != nil {
		if err := also(inner); err != nil {
			return nil, err
		}
	}
	cx.keyed(out, s, mark, inner)
	out.pickProbe()
	return out, nil
}

func (cx *compiler) keyed(out *scan, s *sexp, mark int, inner *scope) {
	out.outer = cx.outside(mark, inner)
	out.key = guardKey(out.guarded) + cx.digest(s)
	if !out.guarded && len(out.outer) > 0 {
		cx.perRow++
	}
}

func (cx *compiler) digest(s *sexp) string {
	if cx.digests == nil {
		cx.digests = map[*sexp]string{}
	}
	if key, ok := cx.digests[s]; ok {
		return key
	}
	h := sha256.New()
	if s.isList() {
		h.Write([]byte{0})
		for _, item := range s.list {
			h.Write([]byte(cx.digest(item)))
		}
	} else {
		h.Write([]byte{byte(s.kind) + 1})
		h.Write([]byte(s.text))
	}
	key := string(h.Sum(nil))
	cx.digests[s] = key
	return key
}

func guardKey(guarded bool) string {
	if guarded {
		return "q\x00"
	}
	return "p\x00"
}

// outside names the rows, other than inner's own and those under it, that what was compiled since mark reads.
func (cx *compiler) outside(mark int, inner *scope) []string {
	names := []string{}
	for _, at := range cx.touched[mark:] {
		within := at
		for within != nil && within != inner {
			within = within.outer
		}
		if within == nil && !slices.Contains(names, at.name) {
			names = append(names, at.name)
		}
	}
	slices.Sort(names)
	return names
}

func remembered[T any](f *frame, s *scan, work func() T) T {
	if len(s.outer) > 0 && !s.guarded {
		return work()
	}
	key := f.memoKey(s.key, s.outer)
	if v, ok := f.run.memo[key]; ok {
		return v.(T)
	}
	v := work()
	f.run.remember(key, v)
	return v
}

func (f *frame) memoKey(key string, outer []string) string {
	if len(outer) == 0 {
		return key
	}
	var b strings.Builder
	b.WriteString(key)
	for _, name := range outer {
		b.WriteString("\x00")
		if row, _ := startRow(f, true, name); row != nil {
			b.WriteString(row["id"])
		}
	}
	return b.String()
}

func indexed(t typ) bool {
	return classOf(t.kind) == classRow || t.kind == Enum
}

func (s *scan) pickProbe() {
	for _, enum := range []bool{false, true} {
		for _, c := range s.conds {
			if c.probe != nil && s.enum(c.probeCol) == enum {
				s.probes = append(s.probes, probe{col: c.probeCol, value: c.probe})
			}
		}
		if len(s.probes) > 0 {
			return
		}
		for _, c := range s.conds {
			if c.probeSet != nil && s.enum(c.probeCol) == enum {
				s.probeCol, s.probeSet = c.probeCol, c.probeSet
				return
			}
		}
		for _, c := range s.conds {
			if c.union != nil && slices.ContainsFunc(c.union, func(b branch) bool { return s.enum(b.col) }) == enum {
				s.union = c.union
				return
			}
		}
	}
}

func (s *scan) enum(column string) bool {
	c, _ := s.table.Column(column)
	return c.Kind == Enum
}

func (s *scan) candidates(f *frame) []store.Row {
	if s.probeSet != nil {
		out := []store.Row{}
		for id := range s.probeSet(f).keys {
			if !f.run.spend(0) {
				return nil
			}
			out = append(out, s.lookup(f, s.probeCol, id)...)
		}
		if !s.table.Generated {
			byID := f.run.table(s.table.Name).rows.byID
			slices.SortFunc(out, func(a, b store.Row) int { return byID[a["id"]] - byID[b["id"]] })
		}
		return out
	}
	if s.union != nil {
		seen := map[string]bool{}
		out := []store.Row{}
		add := func(rows []store.Row) {
			for _, row := range rows {
				if !seen[row["id"]] {
					seen[row["id"]] = true
					out = append(out, row)
				}
			}
		}
		for _, b := range s.union {
			if !f.run.spend(0) {
				return nil
			}
			if b.set != nil {
				for id := range b.set(f).keys {
					if !f.run.spend(0) {
						return nil
					}
					add(s.lookup(f, b.col, id))
				}
				continue
			}
			if v := b.value.eval(f); !v.blank {
				add(s.lookup(f, b.col, v.s))
			}
		}
		if !s.table.Generated {
			byID := f.run.table(s.table.Name).rows.byID
			slices.SortFunc(out, func(a, b store.Row) int { return byID[a["id"]] - byID[b["id"]] })
		}
		return out
	}
	if len(s.probes) == 0 {
		if s.table.Generated {
			return f.run.m.generated(s.table).rows
		}
		return f.run.table(s.table.Name).All()
	}
	var fewest []store.Row
	for i, p := range s.probes {
		if !f.run.spend(0) {
			return nil
		}
		v := p.value.eval(f)
		if v.blank {
			return nil
		}
		if rows := s.lookup(f, p.col, v.s); i == 0 || len(rows) < len(fewest) {
			fewest = rows
		}
	}
	return fewest
}

func (s *scan) lookup(f *frame, col, v string) []store.Row {
	rows := s.indexed(f, col, v)
	if !f.run.spend(1 + len(rows)) {
		return nil
	}
	return rows
}

func (s *scan) indexed(f *frame, col, v string) []store.Row {
	m := f.run.m
	c, _ := s.table.Column(col)
	v = indexKey(c, v)
	if s.table.Generated {
		if s.table.Name == "EFFECTIVE_MEMBER" && col == "group" {
			return m.effectiveRows(v)
		}
		return m.generatedBy(s.table, col, v)
	}
	rows := f.run.table(s.table.Name)
	if col == "id" {
		if row, ok := rows.Get(v); ok {
			return []store.Row{row}
		}
		return nil
	}
	return rows.Referencing(col, v)
}

func (s *scan) each(f *frame, fn func(inner *frame) bool) {
	if !f.run.spend(1) {
		return
	}
	rows := s.candidates(f)
	if s.probeSet != nil || s.union != nil {
		f.run.hold(listedHolds * len(rows))
		defer f.run.hold(-listedHolds * len(rows))
	}
	for _, row := range rows {
		if !f.run.spend(1) {
			return
		}
		inner := &frame{table: s.table, row: row, name: s.name, outer: f, run: f.run}
		if !s.matches(inner, true) {
			continue
		}
		if s.guarded && !f.run.readable(s.table, row) {
			continue
		}
		if s.matches(inner, false) && !fn(inner) {
			return
		}
	}
}

func (s *scan) matches(f *frame, cheap bool) bool {
	for _, c := range s.conds {
		if c.cheap == cheap && !c.eval(f) {
			return false
		}
	}
	return true
}

func (cx *compiler) conds(items []*sexp, sc *scope) ([]cond, error) {
	out := []cond{}
	for _, item := range items {
		c, err := cx.cond(item, sc)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (cx *compiler) cond(s *sexp, sc *scope) (cond, error) {
	if cx.size++; !cx.policy && cx.size > maxConditions {
		return cond{}, errConditions
	}
	if !s.isList() {
		if s.kind == atomName && (s.text == "true" || s.text == "false") {
			holds := s.text == "true"
			return cond{eval: func(*frame) bool { return holds }, cheap: true}, nil
		}
		p, err := cx.path(s, sc)
		if err != nil {
			return cond{}, err
		}
		if classOf(p.t.kind) != classBool {
			return cond{}, s.errorf("%s is %s, not true or false", s.flat(), p.t)
		}
		return cond{eval: func(f *frame) bool { v := p.eval(f); return !v.blank && v.b }, cheap: p.cheap}, nil
	}
	args := s.list[1:]
	switch op := s.head(); op {
	case "and", "or":
		conds, err := cx.conds(args, sc)
		if err != nil {
			return cond{}, err
		}
		if len(conds) == 0 {
			return cond{}, s.errorf("%s needs conditions", op)
		}
		cheap := !slices.ContainsFunc(conds, func(c cond) bool { return !c.cheap })
		if op == "and" {
			return cond{eval: func(f *frame) bool {
				for _, c := range conds {
					if !c.eval(f) {
						return false
					}
				}
				return true
			}, cheap: cheap}, nil
		}
		return cond{eval: func(f *frame) bool {
			for _, c := range conds {
				if c.eval(f) {
					return true
				}
			}
			return false
		}, cheap: cheap, union: unionOf(conds)}, nil
	case "not":
		if len(args) != 1 {
			return cond{}, s.errorf("not takes one condition")
		}
		c, err := cx.cond(args[0], sc)
		if err != nil {
			return cond{}, err
		}
		return cond{eval: func(f *frame) bool { return !c.eval(f) }, cheap: c.cheap}, nil
	case "=", "!=", "<", "<=", ">", ">=":
		return cx.compare(s, op, sc)
	case "in":
		return cx.in(s, sc)
	case "covers":
		return cx.covers(s, sc)
	case "blank":
		if len(args) != 1 {
			return cond{}, s.errorf("blank takes one path")
		}
		p, err := cx.path(args[0], sc)
		if err != nil {
			return cond{}, err
		}
		return cond{eval: func(f *frame) bool { return p.eval(f).blank }, cheap: p.cheap}, nil
	case "passed":
		if len(args) != 2 {
			return cond{}, s.errorf("passed takes a start and an end")
		}
		times := []operand{}
		for _, arg := range args {
			p, err := cx.path(arg, sc)
			if err != nil {
				return cond{}, err
			}
			if classOf(p.t.kind) != classTime {
				return cond{}, arg.errorf("passed reads times, and %s is %s", arg.flat(), p.t)
			}
			times = append(times, p)
		}
		return cond{eval: func(f *frame) bool {
			return passed(store.Row{"start": times[0].eval(f).s, "end": times[1].eval(f).s}, f.run.at)
		}, cheap: times[0].cheap && times[1].cheap}, nil
	case "contains":
		if len(args) != 2 || args[1].isList() || args[1].kind != atomString {
			return cond{}, s.errorf("contains takes a path and a quoted string")
		}
		p, err := cx.path(args[0], sc)
		if err != nil {
			return cond{}, err
		}
		if classOf(p.t.kind) != classText {
			return cond{}, args[0].errorf("contains looks in text, and %s is %s", args[0].flat(), p.t)
		}
		needle := strings.ToLower(args[1].text)
		return cond{eval: func(f *frame) bool {
			v := p.eval(f)
			return !v.blank && strings.Contains(strings.ToLower(v.s), needle)
		}, cheap: p.cheap}, nil
	case "exists":
		inner, err := cx.scan(s, 1, sc, nil)
		if err != nil {
			return cond{}, err
		}
		return cond{eval: func(f *frame) bool {
			return remembered(f, inner, func() bool {
				found := false
				inner.each(f, func(*frame) bool { found = true; return false })
				return found
			})
		}}, nil
	case "mode":
		if len(args) != 1 || args[0].isList() || args[0].kind != atomString {
			return cond{}, s.errorf("mode takes one quoted name")
		}
		if cx.rowOnly {
			return cond{}, s.errorf("a show clause decides from the row alone, not the request's mode")
		}
		name := args[0].text
		return cond{eval: func(f *frame) bool { return f.run.mode == name }, cheap: true}, nil
	case "":
		return cond{}, s.errorf("a condition starts with its operator")
	default:
		if d, ok := cx.defines[op]; ok {
			expanded, err := cx.expand(s, d, sc)
			if err != nil {
				return cond{}, err
			}
			mark, scans := len(cx.touched), cx.perRow
			c, err := cx.cond(expanded, sc)
			if err != nil || c.cheap {
				return c, err
			}
			var key func(*frame) string
			if cx.policy {
				if cx.perRow == scans {
					return c, nil
				}
				if key, err = cx.referredKey(s, d, sc); err != nil || key == nil {
					return c, err
				}
			} else {
				text, outer := guardKey(true)+cx.digest(expanded), cx.outside(mark, nil)
				key = func(f *frame) string { return f.memoKey(text, outer) }
			}
			work := c.eval
			c.eval = func(f *frame) bool {
				k := key(f)
				if held, ok := f.run.memo[k]; ok {
					return held.(bool)
				}
				held := work(f)
				f.run.remember(k, held)
				return held
			}
			return c, nil
		}
		return cond{}, s.errorf("no condition %s", op)
	}
}

// referredKey keys a policy's definition call by the rows its reference columns name, or is nil when the call
// is given the row being checked itself, which a write may not have stored yet.
func (cx *compiler) referredKey(call *sexp, d *define, sc *scope) (func(*frame) string, error) {
	name := "d\x00" + call.head()
	refs := []operand{}
	for i, arg := range call.list[1:] {
		if !arg.isList() && arg.kind == atomString {
			name += "\x00" + arg.text
			continue
		}
		if !strings.HasPrefix(d.params[i], "@") || arg.isList() {
			return nil, nil
		}
		ref, err := cx.path(arg, sc)
		if err != nil {
			return nil, err
		}
		if ref.t.kind != Ref {
			return nil, nil
		}
		refs = append(refs, ref)
	}
	return func(f *frame) string {
		key := name
		for _, ref := range refs {
			key += "\x00" + ref.eval(f).s
		}
		return key
	}, nil
}

func (cx *compiler) expand(call *sexp, d *define, sc *scope) (*sexp, error) {
	args := call.list[1:]
	if len(args) != len(d.params) {
		return nil, call.errorf("%s takes %d arguments", call.head(), len(d.params))
	}
	bound := map[string]*sexp{}
	for i, p := range d.params {
		bound[p] = anchor(args[i], sc)
	}
	return substitute(d.body, bound)
}

func anchor(arg *sexp, sc *scope) *sexp {
	if arg.isList() {
		if slices.Contains([]string{"exists", "count", "sum", "select"}, arg.head()) {
			return arg
		}
		out := &sexp{pos: arg.pos, list: []*sexp{arg.list[0]}}
		for _, item := range arg.list[1:] {
			out.list = append(out.list, anchor(item, sc))
		}
		return out
	}
	if arg.kind != atomName || slices.Contains(keywords, arg.text) || unicode.IsUpper([]rune(arg.text)[0]) || sc == nil || sc.name == "" {
		return arg
	}
	return &sexp{kind: atomAt, text: sc.name + "." + arg.text, pos: arg.pos}
}

func substitute(body *sexp, bound map[string]*sexp) (*sexp, error) {
	if body.isList() {
		out := &sexp{list: []*sexp{}, pos: body.pos}
		for i, item := range body.list {
			if i == 0 && !item.isList() {
				out.list = append(out.list, item)
				continue
			}
			next, err := substitute(item, bound)
			if err != nil {
				return nil, err
			}
			out.list = append(out.list, next)
		}
		return out, nil
	}
	switch body.kind {
	case atomAt:
		name, rest, dotted := strings.Cut(body.text, ".")
		arg, ok := bound["@"+name]
		if !ok {
			return body, nil
		}
		if !dotted {
			return arg, nil
		}
		if arg.isList() || arg.kind != atomAt {
			return nil, body.errorf("@%s is %s, which has no columns to follow", name, arg.flat())
		}
		return &sexp{kind: atomAt, text: arg.text + "." + rest, pos: body.pos}, nil
	case atomName:
		if arg, ok := bound[body.text]; ok {
			return arg, nil
		}
		name, rest, dotted := strings.Cut(body.text, ".")
		arg, ok := bound[name]
		if !dotted || !ok {
			return body, nil
		}
		if arg.isList() || (arg.kind != atomName && arg.kind != atomAt) {
			return nil, body.errorf("%s is %s, which has no columns to follow", name, arg.flat())
		}
		return &sexp{kind: arg.kind, text: arg.text + "." + rest, pos: body.pos}, nil
	}
	return body, nil
}

func (cx *compiler) compare(s *sexp, op string, sc *scope) (cond, error) {
	if len(s.list) != 3 {
		return cond{}, s.errorf("%s compares two things", op)
	}
	a, err := cx.operand(s.list[1], sc)
	if err != nil {
		return cond{}, err
	}
	b, err := cx.operand(s.list[2], sc)
	if err != nil {
		return cond{}, err
	}
	if a.lit != nil && b.lit != nil {
		return cond{}, s.errorf("%s compares two literals", op)
	}
	if a.lit != nil {
		if a, err = coerce(a.lit, b.t); err != nil {
			return cond{}, err
		}
	}
	if b.lit != nil {
		if b, err = coerce(b.lit, a.t); err != nil {
			return cond{}, err
		}
	}
	if err := comparable(s, a.t, b.t); err != nil {
		return cond{}, err
	}
	ordered := op != "=" && op != "!="
	if ordered && (classOf(a.t.kind) == classRow || classOf(a.t.kind) == classBool) {
		return cond{}, s.errorf("%s orders numbers, dates and text, not %s", op, a.t)
	}
	out := cond{cheap: a.cheap && b.cheap}
	switch op {
	case "=":
		out.eval = func(f *frame) bool { return equalValues(a.eval(f), b.eval(f)) }
		if a.direct != "" && !b.local && indexed(a.t) {
			out.probeCol, out.probe = a.direct, &b
		} else if b.direct != "" && !a.local && indexed(b.t) {
			out.probeCol, out.probe = b.direct, &a
		} else if a.named != nil && !b.local {
			out.probeCol, out.probe, out.byName = a.named[0].Name, rowNamed(a.named, b), true
		} else if b.named != nil && !a.local {
			out.probeCol, out.probe, out.byName = b.named[0].Name, rowNamed(b.named, a), true
		}
	case "!=":
		out.eval = func(f *frame) bool {
			x, y := a.eval(f), b.eval(f)
			if x.blank && y.blank {
				return false
			}
			return !equalValues(x, y)
		}
	default:
		out.eval = func(f *frame) bool {
			n, ok := compareValues(a.eval(f), b.eval(f))
			if !ok {
				return false
			}
			switch op {
			case "<":
				return n < 0
			case "<=":
				return n <= 0
			case ">":
				return n > 0
			}
			return n >= 0
		}
	}
	return out, nil
}

func rowNamed(path []Column, name operand) *operand {
	return &operand{eval: func(f *frame) value {
		v := name.eval(f)
		if v.blank {
			return blankValue
		}
		row, ok := f.run.table(path[0].Target).Distinct(path[1].Name, v.s)
		if !ok {
			return blankValue
		}
		return value{kind: ID, s: row["id"]}
	}}
}

func unionOf(conds []cond) []branch {
	out := []branch{}
	for _, c := range conds {
		switch {
		case c.probe != nil && !c.byName:
			out = append(out, branch{col: c.probeCol, value: c.probe})
		case c.probeSet != nil:
			out = append(out, branch{col: c.probeCol, set: c.probeSet})
		case c.union != nil:
			out = append(out, c.union...)
		default:
			return nil
		}
	}
	return out
}

func comparable(s *sexp, a, b typ) error {
	if classOf(a.kind) != classOf(b.kind) {
		return s.errorf("can't compare %s with %s", a, b)
	}
	if classOf(a.kind) == classRow && a.table != "" && b.table != "" && a.table != b.table {
		return s.errorf("can't compare %s with %s", a, b)
	}
	return nil
}

func (cx *compiler) in(s *sexp, sc *scope) (cond, error) {
	if len(s.list) < 3 {
		return cond{}, s.errorf("in takes a value and what it may be")
	}
	x, err := cx.operand(s.list[1], sc)
	if err != nil {
		return cond{}, err
	}
	if x.lit != nil {
		return cond{}, s.list[1].errorf("in tests a path, not a literal")
	}
	if len(s.list) == 3 && s.list[2].isList() {
		set, t, outer, err := cx.set(s.list[2], sc, x.t)
		if err != nil {
			return cond{}, err
		}
		if err := comparable(s, x.t, t); err != nil {
			return cond{}, err
		}
		out := cond{eval: func(f *frame) bool { return set(f).has(x.eval(f)) }}
		if outer && x.direct != "" && indexed(x.t) {
			out.probeCol, out.probeSet = x.direct, set
		}
		return out, nil
	}
	keys := newValueSet(x.t.kind == Order)
	for _, item := range s.list[2:] {
		if item.isList() {
			return cond{}, item.errorf("in takes literals or one select")
		}
		o, err := coerce(item, x.t)
		if err != nil {
			return cond{}, err
		}
		keys.add(o.eval(nil))
	}
	out := cond{eval: func(f *frame) bool { return keys.has(x.eval(f)) }, cheap: x.cheap}
	if x.direct != "" && indexed(x.t) {
		out.probeCol, out.probeSet = x.direct, func(*frame) *valueSet { return keys }
	}
	return out, nil
}

func (cx *compiler) set(s *sexp, sc *scope, x typ) (func(f *frame) *valueSet, typ, bool, error) {
	switch head := s.head(); head {
	case "select":
		return cx.selectSet(s, sc, x)
	case "members":
		return cx.membersSet(s, sc)
	case "addressed_mail", "mail_todos":
		return mailSet(s)
	case "slug":
		return cx.slugSet(s)
	case "ancestors":
		if len(s.list) != 2 {
			return nil, typ{}, false, s.errorf("ancestors takes one row")
		}
		g, err := cx.operand(s.list[1], sc)
		if err != nil {
			return nil, typ{}, false, err
		}
		if g.lit != nil || classOf(g.t.kind) != classRow || g.t.table == "" {
			return nil, typ{}, false, s.errorf("ancestors takes a row")
		}
		table, _ := Lookup(g.t.table)
		if parent, ok := table.Column("parent"); !ok || parent.Kind != Ref || parent.Target != table.Name {
			return nil, typ{}, false, s.errorf("%s has no parent to follow", table.Name)
		}
		t := typ{kind: ID, table: table.Name}
		return func(f *frame) *valueSet {
			out := newValueSet(false)
			v := g.eval(f)
			if v.blank {
				return out
			}
			for id := v.s; id != "" && out.keys[id] == 0; {
				out.add(value{kind: ID, s: id})
				row, ok := f.run.table(table.Name).Get(id)
				if !ok {
					break
				}
				id = row["parent"]
			}
			return out
		}, t, !g.local, nil
	case "descendants":
		if len(s.list) != 2 {
			return nil, typ{}, false, s.errorf("descendants takes the rows to walk down from")
		}
		mark := len(cx.touched)
		var seeds func(*frame) *valueSet
		var t typ
		var outer bool
		if s.list[1].isList() {
			var err error
			seeds, t, outer, err = cx.set(s.list[1], sc, x)
			if err != nil {
				return nil, typ{}, false, err
			}
		} else {
			g, err := cx.operand(s.list[1], sc)
			if err != nil {
				return nil, typ{}, false, err
			}
			if g.lit != nil || classOf(g.t.kind) != classRow || g.t.table == "" {
				return nil, typ{}, false, s.errorf("descendants takes rows")
			}
			t, outer = g.t, !g.local
			seeds = func(f *frame) *valueSet {
				out := newValueSet(false)
				if v := g.eval(f); !v.blank {
					out.add(v)
				}
				return out
			}
		}
		depends := cx.outside(mark, nil)
		if classOf(t.kind) != classRow || t.table == "" {
			return nil, typ{}, false, s.errorf("descendants takes rows")
		}
		table, _ := Lookup(t.table)
		if parent, ok := table.Column("parent"); !ok || parent.Kind != Ref || parent.Target != table.Name {
			return nil, typ{}, false, s.errorf("%s has no parent to follow", table.Name)
		}
		key := "desc\x00" + cx.digest(s)
		return func(f *frame) *valueSet {
			memo := f.memoKey(key, depends)
			if held, ok := f.run.memo[memo]; ok {
				return held.(*valueSet)
			}
			out := newValueSet(false)
			rows := f.run.table(table.Name)
			start := seeds(f)
			pending := []string{}
			for id := range start.keys {
				pending = append(pending, id)
			}
			for i := 0; i < len(pending); i++ {
				id := pending[i]
				if out.keys[id] != 0 {
					continue
				}
				if !f.run.spend(1) {
					return out
				}
				out.add(value{kind: ID, s: id})
				children := rows.Referencing("parent", id)
				if !f.run.spend(1 + len(children)) {
					return out
				}
				for _, child := range children {
					pending = append(pending, child["id"])
				}
			}
			f.run.remember(memo, out)
			return out
		}, t, outer, nil
	default:
		if d, ok := cx.defines[head]; ok {
			expanded, err := cx.expand(s, d, sc)
			if err != nil {
				return nil, typ{}, false, err
			}
			return cx.set(expanded, sc, x)
		}
	}
	return nil, typ{}, false, s.errorf("in takes literals or one select")
}

func (cx *compiler) selectSet(s *sexp, sc *scope, x typ) (func(f *frame) *valueSet, typ, bool, error) {
	if len(s.list) < 2 || s.list[1].isList() || s.list[1].kind != atomName {
		return nil, typ{}, false, s.errorf("select names TABLE.column")
	}
	tableName, columnName, ok := strings.Cut(s.list[1].text, ".")
	if !ok {
		return nil, typ{}, false, s.list[1].errorf("select names TABLE.column")
	}
	t, err := tableNamed(&sexp{text: tableName, pos: s.list[1].pos})
	if err != nil {
		return nil, typ{}, false, err
	}
	c, err := columnNamed(t, columnName, s.list[1])
	if err != nil {
		return nil, typ{}, false, err
	}
	inner := &scan{table: t, guarded: !cx.policy}
	rest := s.list[2:]
	if len(rest) > 0 && !rest[0].isList() && rest[0].kind == atomAt {
		if rest[0].text == "viewer" {
			return nil, typ{}, false, rest[0].errorf("@viewer is the viewer and can't name a row")
		}
		inner.name, rest = rest[0].text, rest[1:]
	} else {
		cx.hidden++
		inner.name = fmt.Sprintf("_%d", cx.hidden)
	}
	within := &scope{table: t, name: inner.name, outer: sc}
	mark := len(cx.touched)
	inner.conds, err = cx.conds(rest, within)
	if err != nil {
		return nil, typ{}, false, err
	}
	cx.keyed(inner, s, mark, within)
	inner.pickProbe()
	ct := columnType(t.Name, c)
	exact := x.kind == Order && ct.kind == Order
	inner.key += fmt.Sprintf("\x00%t", exact)
	spec := &selectSpec{inner: inner, column: c, exact: exact}
	fused := len(inner.outer) == 0 && inner.guarded && len(inner.probes) == 0 && inner.probeSet == nil && inner.union == nil
	if fused {
		cx.selects = append(cx.selects, spec)
	}
	return func(f *frame) *valueSet {
		if fused {
			if out, ok := f.run.memo[inner.key]; ok {
				return out.(*valueSet)
			}
			if f.run.fuse(f, spec) {
				return f.run.memo[inner.key].(*valueSet)
			}
		}
		return remembered(f, inner, func() *valueSet {
			out, filled := newValueSet(exact), 0
			inner.each(f, func(g *frame) bool {
				size := out.add(g.run.cell(inner.guarded, t, g.row, c))
				g.run.hold(size)
				filled += size
				return true
			})
			f.run.hold(-filled)
			return out
		})
	}, ct, len(inner.outer) == 0, nil
}

// fuse fills, in one pass over the table, every whole-table select on it the run's queries hold, spec among them.
func (r *run) fuse(f *frame, spec *selectSpec) bool {
	group := r.fusable[spec.inner.table.Name]
	if !r.spend(0) || !slices.Contains(group, spec) || r.filling[spec] {
		return false
	}
	pending := []*selectSpec{}
	for _, s := range group {
		if _, done := r.memo[s.inner.key]; !done && !r.filling[s] && !slices.ContainsFunc(pending, func(p *selectSpec) bool { return p.inner.key == s.inner.key }) {
			pending = append(pending, s)
		}
	}
	for _, s := range pending {
		r.filling[s] = true
	}
	defer func() {
		for _, s := range pending {
			delete(r.filling, s)
		}
	}()
	start := time.Now()
	outs := make([]*valueSet, len(pending))
	for i, s := range pending {
		outs[i] = newValueSet(s.exact)
	}
	t := spec.inner.table
	defer func() {
		fused := r.span.Tally("fuse")
		fused.Add(time.Since(start))
		fused.Inc(t.Name)
	}()
	var rows []store.Row
	if t.Generated {
		rows = r.m.generated(t).rows
	} else {
		rows = r.table(t.Name).All()
	}
	for _, row := range rows {
		checked, readable := false, false
		for i, s := range pending {
			if !r.spend(1) {
				return false
			}
			inner := &frame{table: t, row: row, name: s.inner.name, outer: f, run: r}
			if !s.inner.matches(inner, true) {
				continue
			}
			if !checked {
				checked, readable = true, r.readable(t, row)
			}
			if readable && s.inner.matches(inner, false) {
				r.hold(outs[i].add(r.cell(true, t, row, s.column)))
			}
		}
	}
	for i, s := range pending {
		r.memo[s.inner.key] = outs[i]
	}
	return true
}

func (cx *compiler) operand(s *sexp, sc *scope) (operand, error) {
	if !s.isList() {
		switch s.kind {
		case atomString, atomNumber:
			return operand{lit: s}, nil
		case atomName:
			switch s.text {
			case "true", "false":
				return operand{lit: s}, nil
			case "today":
				return operand{t: typ{kind: Date}, cheap: true, eval: func(f *frame) value {
					y, mo, d := f.run.now.Date()
					return value{kind: Date, s: "today", t: time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)}
				}}, nil
			case "now":
				return operand{t: typ{kind: Moment}, cheap: true, eval: func(f *frame) value {
					return value{kind: Moment, s: "now", t: f.run.now}
				}}, nil
			}
		}
		return cx.path(s, sc)
	}
	switch s.head() {
	case "slug":
		return cx.slugOperand(s)
	case "count":
		inner, err := cx.scan(s, 1, sc, nil)
		if err != nil {
			return operand{}, err
		}
		return operand{t: typ{kind: Int}, eval: func(f *frame) value {
			return remembered(f, inner, func() value {
				n := int64(0)
				inner.each(f, func(*frame) bool { n++; return true })
				return value{kind: Int, num: new(big.Rat).SetInt64(n)}
			})
		}}, nil
	case "sum":
		if len(s.list) < 3 {
			return operand{}, s.errorf("sum takes a path and a table")
		}
		var p operand
		inner, err := cx.scan(s, 2, sc, func(within *scope) error {
			var err error
			p, err = cx.path(s.list[1], within)
			return err
		})
		if err != nil {
			return operand{}, err
		}
		if classOf(p.t.kind) != classNumber {
			return operand{}, s.list[1].errorf("sum adds numbers, and %s is %s", s.list[1].flat(), p.t)
		}
		return operand{t: p.t, eval: func(f *frame) value {
			return remembered(f, inner, func() value {
				total := new(big.Rat)
				inner.each(f, func(g *frame) bool {
					if v := p.eval(g); !v.blank {
						total.Add(total, v.num)
					}
					return true
				})
				return value{kind: p.t.kind, num: total}
			})
		}}, nil
	case "tally":
		if len(s.list) < 3 {
			return operand{}, s.errorf("tally takes a value and at least one set")
		}
		x, err := cx.operand(s.list[1], sc)
		if err != nil {
			return operand{}, err
		}
		if x.lit != nil {
			return operand{}, s.list[1].errorf("tally counts a path, not a literal")
		}
		sets := []func(*frame) *valueSet{}
		for _, item := range s.list[2:] {
			if !item.isList() {
				return operand{}, item.errorf("tally counts in selects")
			}
			set, t, _, err := cx.set(item, sc, x.t)
			if err != nil {
				return operand{}, err
			}
			if err := comparable(s, x.t, t); err != nil {
				return operand{}, err
			}
			sets = append(sets, set)
		}
		return operand{t: typ{kind: Int}, eval: func(f *frame) value {
			v, n := x.eval(f), 0
			for _, set := range sets {
				n += set(f).count(v)
			}
			return value{kind: Int, num: new(big.Rat).SetInt64(int64(n))}
		}}, nil
	case "length":
		if len(s.list) != 2 {
			return operand{}, s.errorf("length takes one path")
		}
		p, err := cx.path(s.list[1], sc)
		if err != nil {
			return operand{}, err
		}
		if classOf(p.t.kind) != classText {
			return operand{}, s.list[1].errorf("length counts the characters of text, and %s is %s", s.list[1].flat(), p.t)
		}
		return operand{t: typ{kind: Int}, local: p.local, cheap: p.cheap, eval: func(f *frame) value {
			return value{kind: Int, num: new(big.Rat).SetInt64(int64(utf8.RuneCountInString(p.eval(f).s)))}
		}}, nil
	}
	return operand{}, s.errorf("a value is a path, a literal, today, now, count, sum, tally or length")
}

func coerce(lit *sexp, t typ) (operand, error) {
	v := value{kind: t.kind, s: lit.text}
	switch {
	case lit.kind == atomName && (lit.text == "true" || lit.text == "false"):
		if classOf(t.kind) != classBool {
			return operand{}, lit.errorf("%s is true or false, and wants %s", lit.text, t)
		}
		v.b = lit.text == "true"
	case lit.kind == atomNumber:
		if classOf(t.kind) != classNumber {
			return operand{}, lit.errorf("%s is a number, and wants %s", lit.text, t)
		}
		n, ok := new(big.Rat).SetString(lit.text)
		if !ok {
			return operand{}, lit.errorf("%s is not a number", lit.text)
		}
		v.num = n
	case lit.kind == atomString:
		switch classOf(t.kind) {
		case classText:
			if t.values != nil && !slices.ContainsFunc(t.values, func(s string) bool { return strings.EqualFold(s, lit.text) }) {
				return operand{}, lit.errorf("%q is not one of %s", lit.text, strings.Join(t.values, ", "))
			}
		case classRow:
			table, ok := TableOf(lit.text)
			if !ok {
				return operand{}, lit.errorf("%q is not an id", lit.text)
			}
			if t.table != "" && table != t.table {
				return operand{}, lit.errorf("%q is a %s id, and wants %s", lit.text, table, t)
			}
		case classTime:
			when, err := cells.When(lit.text)
			if err != nil {
				return operand{}, lit.errorf("%q is not a date like 2026-09-24 or a moment like 2026-09-24 16:00", lit.text)
			}
			if t.kind == Date && len(lit.text) != len(time.DateOnly) {
				return operand{}, lit.errorf("%q is not a date like 2026-09-24", lit.text)
			}
			v.t = when
		default:
			return operand{}, lit.errorf("%q is text, and wants %s", lit.text, t)
		}
	default:
		return operand{}, lit.errorf("%s is not a literal", lit.flat())
	}
	return operand{t: t, cheap: true, eval: func(*frame) value { return v }}, nil
}

func columnNamed(t *Table, name string, at *sexp) (Column, error) {
	if c, ok := t.Column(name); ok {
		return c, nil
	}
	names := []string{}
	for _, c := range t.Columns {
		names = append(names, c.Name)
	}
	return Column{}, at.errorf("no column %s on %s%s", name, t.Name, suggest(name, names))
}

func (cx *compiler) path(s *sexp, sc *scope) (operand, error) {
	if s.isList() || (s.kind != atomName && s.kind != atomAt) {
		return operand{}, s.errorf("%s is not a path", s.flat())
	}
	text := s.text
	var start *Table
	var startName string
	local := true
	if s.kind == atomAt {
		name, rest, _ := strings.Cut(text, ".")
		text = rest
		startName = name
		if name == "viewer" {
			if cx.rowOnly {
				return operand{}, s.errorf("a show clause decides from the row alone, not @viewer")
			}
			start, _ = Lookup("PERSON")
			local = false
		} else {
			found := false
			for at := sc; at != nil; at = at.outer {
				if at.name == name {
					start, found = at.table, true
					local = at == sc
					cx.touched = append(cx.touched, at)
					break
				}
			}
			if !found {
				return operand{}, s.errorf("no row named @%s", name)
			}
		}
	} else {
		if r := []rune(text); unicode.IsUpper(r[0]) {
			return operand{}, s.errorf("%s is a table, not a value", text)
		}
		if sc == nil {
			return operand{}, s.errorf("%s names no row", text)
		}
		start = sc.table
		startName = sc.name
		cx.touched = append(cx.touched, sc)
	}
	segments := []string{}
	if text != "" {
		segments = strings.Split(text, ".")
	}
	steps := []Column{}
	table := start
	for i, seg := range segments {
		c, err := columnNamed(table, seg, s)
		if err != nil {
			return operand{}, err
		}
		steps = append(steps, c)
		if i == len(segments)-1 {
			break
		}
		if c.Kind != Ref || c.Target == "" {
			return operand{}, s.errorf("%s.%s is not a reference to follow", table.Name, seg)
		}
		table, _ = Lookup(c.Target)
	}
	out := operand{local: local}
	if len(steps) == 0 {
		out.t = typ{kind: ID, table: start.Name}
	} else {
		out.t = columnType(table.Name, steps[len(steps)-1])
	}
	if local && len(steps) == 1 {
		out.direct = steps[0].Name
	}
	if local && len(steps) == 2 && slices.Contains(table.Distinct, steps[1].Name) {
		out.named = steps
	}
	out.cheap = local && (len(steps) == 0 || (len(steps) == 1 && steps[0].Kind != Ref))
	at := s.kind == atomAt
	guarded := !cx.policy
	out.eval = func(f *frame) value {
		row, t := startRow(f, at, startName)
		if row == nil {
			return blankValue
		}
		if len(steps) == 0 {
			return value{kind: ID, s: row["id"]}
		}
		for _, c := range steps[:len(steps)-1] {
			target := f.run.table(c.Target)
			next, ok := target.Get(row[c.Name])
			if !ok || (guarded && !f.run.readable(target.Table(), next)) {
				return blankValue
			}
			row, t = next, target.Table()
		}
		return f.run.cell(guarded, t, row, steps[len(steps)-1])
	}
	return out, nil
}

func startRow(f *frame, at bool, name string) (store.Row, *Table) {
	if !at {
		return f.row, f.table
	}
	if name == "viewer" {
		person, _ := Lookup("PERSON")
		return f.run.viewer, person
	}
	for g := f; g != nil; g = g.outer {
		if g.name == name {
			return g.row, g.table
		}
	}
	return nil, nil
}

func compileInclude(s *sexp, start *Table) (*pathSpec, error) {
	if s.isList() || s.kind != atomName {
		return nil, s.errorf("include takes paths")
	}
	out := &pathSpec{}
	table := start
	for _, seg := range strings.Split(s.text, ".") {
		c, err := columnNamed(table, seg, s)
		if err != nil {
			return nil, err
		}
		if c.Kind != Ref || c.Target == "" {
			return nil, s.errorf("%s.%s is not a reference to include", table.Name, seg)
		}
		out.steps = append(out.steps, c)
		table, _ = Lookup(c.Target)
	}
	return out, nil
}

func (m *Model) bareRun(whole bool, now time.Time) *run {
	return &run{ctx: context.Background(), m: m, whole: whole, now: wallClock(now), at: now, rows: map[cellKey]bool{}, columns: map[cellKey]bool{}, every: map[cellKey]bool{}, memo: map[string]any{}, fusable: map[string][]*selectSpec{}, filling: map[*selectSpec]bool{}, queries: map[string]Result{}}
}

func (m *Model) newRun(env Env) *run {
	r := m.bareRun(false, env.Now)
	r.mode, r.system = env.Mode, env.System
	if env.Viewer != "" {
		r.viewer, _ = r.table("PERSON").Get(env.Viewer)
	}
	if env.System != "" {
		r.whole = env.Whole
		return r
	}
	if holds(policies.reveal, &frame{run: r}, nil) {
		r.whole, r.memo = true, map[string]any{}
	}
	return r
}

func (m *Model) whole(env Env) bool {
	return m.newRun(env).whole
}

func (r *run) table(name string) *View {
	return r.m.view(name, r.whole)
}

func (m *Model) Run(ctx context.Context, q *Query, env Env) Result {
	return m.RunAll(ctx, []*Query{q}, env)[0]
}

func (m *Model) RunAll(ctx context.Context, qs []*Query, env Env) []Result {
	r := m.newRun(env)
	r.ctx, r.cancel = context.WithCancelCause(ctx)
	defer r.cancel(nil)
	if r.system == "" {
		r.use = env.use
		if r.use == nil {
			var done func()
			r.use, done = m.services.allowances.use(env.Viewer)
			defer done()
		}
	}
	for _, q := range qs {
		for _, s := range q.selects {
			r.fusable[s.inner.table.Name] = append(r.fusable[s.inner.table.Name], s)
		}
	}
	each := runHolds
	if trace.From(ctx) != nil {
		each += traceHolds
	}
	r.kept += each * len(qs)
	r.hold(each * len(qs))
	out := []Result{}
	for _, q := range qs {
		key := guardKey(q.scan.guarded) + q.String()
		if held, ok := r.queries[key]; ok && r.ctx.Err() == nil {
			held.repeat = true
			out = append(out, held)
			continue
		}
		result := m.runIn(ctx, r, q)
		if err := context.Cause(r.ctx); err != nil {
			result = Result{Table: q.scan.table.Name, IDs: []string{}, Resources: map[string]map[string]store.Row{}, Err: err}
		}
		r.queries[key] = result
		out = append(out, result)
	}
	if r.use != nil {
		r.count(r.kept)
	}
	return out
}

func (m *Model) runIn(ctx context.Context, r *run, q *Query) Result {
	if !r.spend(0) {
		return Result{}
	}
	_, span := trace.Start(ctx, "run")
	defer span.End()
	r.policy, r.span = span.Tally("policy"), span
	for _, slug := range q.slugs {
		if r.slugged(slug, false) == "" {
			return Result{Table: q.scan.table.Name, IDs: []string{}, Resources: map[string]map[string]store.Row{}, Err: fmt.Errorf("no group has the slug %q", slug)}
		}
	}
	top := &frame{run: r}
	scanned := span.Start("scan")
	rows := []store.Row{}
	q.scan.each(top, func(f *frame) bool {
		rows = append(rows, f.row)
		return q.limit == 0 || len(q.order) > 0 || len(rows) < q.limit
	})
	scanned.Set("table", q.scan.table.Name)
	scanned.Set("rows", len(rows))
	scanned.End()
	if len(q.order) > 0 {
		sorting := span.Start("sort")
		rows = q.sorted(rows, top)
		sorting.End()
	}
	if q.limit > 0 && len(rows) > q.limit {
		rows = rows[:q.limit]
	}
	table := q.scan.table.Name
	out := Result{Table: table, IDs: []string{}, Resources: map[string]map[string]store.Row{table: {}}}
	guarded := q.scan.guarded
	redacting, including := span.Tally("redact"), span.Tally("include")
	whole := map[cellKey]bool{}
	for _, row := range rows {
		if !r.spend(0) {
			return Result{}
		}
		start := time.Now()
		answered := row
		switch {
		case guarded:
			answered = r.redact(q.scan.table, row, q.columns)
		case q.columns != nil:
			answered = picked(row, q.columns)
		}
		redacting.Add(time.Since(start))
		out.IDs = append(out.IDs, row["id"])
		merge(out.Resources, table, answered)
		if q.columns == nil {
			whole[cellKey{table: table, id: row["id"]}] = true
		}
		start = time.Now()
		for _, p := range q.include {
			from := row
			if guarded {
				from = r.redact(q.scan.table, row, p.steps[:1])
			}
			r.includePath(guarded, from, p.steps, out.Resources, whole)
		}
		including.Add(time.Since(start))
	}
	span.Set("rows", len(out.IDs))
	return out
}

func merge(into map[string]map[string]store.Row, table string, row store.Row) {
	if into[table] == nil {
		into[table] = map[string]store.Row{}
	}
	held, ok := into[table][row["id"]]
	if !ok {
		into[table][row["id"]] = row
		return
	}
	both := maps.Clone(held)
	maps.Copy(both, row)
	into[table][row["id"]] = both
}

func picked(row store.Row, columns []Column) store.Row {
	out := store.Row{"id": row["id"]}
	for _, c := range columns {
		if v := row[c.Name]; v != "" {
			out[c.Name] = v
		}
	}
	return out
}

func (q *Query) sorted(rows []store.Row, top *frame) []store.Row {
	type keyed struct {
		row  store.Row
		keys []value
	}
	all := []keyed{}
	for _, row := range rows {
		if !top.run.spend(0) {
			return nil
		}
		f := &frame{table: q.scan.table, row: row, name: q.scan.name, outer: top, run: top.run}
		top.run.hold(128 * len(q.order))
		k := keyed{row: row}
		for _, o := range q.order {
			k.keys = append(k.keys, o.path.eval(f))
		}
		all = append(all, k)
	}
	if top.run.ctx.Err() != nil {
		return nil
	}
	slices.SortStableFunc(all, func(a, b keyed) int {
		for i, o := range q.order {
			x, y := a.keys[i], b.keys[i]
			switch {
			case x.blank && y.blank:
				continue
			case x.blank:
				return 1
			case y.blank:
				return -1
			}
			n, _ := compareValues(x, y)
			if o.desc {
				n = -n
			}
			if n != 0 {
				return n
			}
		}
		return 0
	})
	out := []store.Row{}
	for _, k := range all {
		if top.run.ctx.Err() != nil {
			return nil
		}
		out = append(out, k.row)
	}
	return out
}

func (r *run) includePath(guarded bool, row store.Row, steps []Column, into map[string]map[string]store.Row, whole map[cellKey]bool) {
	if len(steps) == 0 {
		return
	}
	c := steps[0]
	id := row[c.Name]
	key := cellKey{table: c.Target, id: id}
	if whole[key] {
		r.includePath(guarded, into[c.Target][id], steps[1:], into, whole)
		return
	}
	target := r.table(c.Target)
	next, ok := target.Get(id)
	if id == "" || !ok || (guarded && !r.readable(target.Table(), next)) {
		return
	}
	if guarded {
		next = r.redact(target.Table(), next, nil)
	}
	merge(into, c.Target, next)
	whole[key] = true
	r.includePath(guarded, next, steps[1:], into, whole)
}

func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

func suggest(name string, options []string) string {
	best, bestDistance := "", 3
	for _, o := range options {
		if d := distance(strings.ToLower(name), strings.ToLower(o)); d < bestDistance {
			best, bestDistance = o, d
		}
	}
	if best == "" {
		return ""
	}
	return "; did you mean " + best + "?"
}

func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
