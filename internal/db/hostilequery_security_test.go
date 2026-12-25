package db

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
)

func TestAQueryIsHeldToLimitsAsItIsRead(t *testing.T) {
	giant := []string{}
	for i := range 5000 {
		giant = append(giant, fmt.Sprintf("1e%d", 1_000_000-i))
	}
	inJSON := func(raw string) error { _, err := ParseJSON([]byte(raw)); return err }
	inWords := func(src string) error { _, err := Parse(src); return err }
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"numbers with exponents":     {inJSON(`["from","GROUP",["where",["in",{"n":"capacity"},` + strings.Join(giant, ",") + `]]]`), "is not a number like"},
		"a number of a million":      {inWords(`(from GROUP (where (= capacity ` + strings.Repeat("7", 1_000_000) + `)))`), "is not a number like"},
		"the same in JSON":           {inJSON(`["from","GROUP",["where",["=",{"n":"capacity"},` + strings.Repeat("7", 1_000_000) + `]]]`), "is not a number like"},
		"a definition over and over": {inWords(`(from MEMBER @m (where ` + strings.Repeat("(joins @m)", 20_000) + `))`), "more than 10000 conditions"},
		"nested in words":            {inWords(`(from GROUP (where ` + strings.Repeat("(exists GROUP (blank id) ", 9000) + strings.Repeat(")", 9000) + `))`), "more than 100 brackets"},
		"nested in JSON":             {inJSON(`["from","GROUP",["where",` + strings.Repeat(`["not",`, 9000) + "true" + strings.Repeat("]", 9000) + `]]`), "more than 100 brackets"},
	} {
		if c.err == nil || !strings.Contains(c.err.Error(), c.want) {
			t.Errorf("%s: %.200v, want %q", name, c.err, c.want)
		} else if len(c.err.Error()) > 1000 {
			t.Errorf("%s: the refusal is %d bytes long", name, len(c.err.Error()))
		}
	}
	for _, src := range []string{`(from GROUP (where (= capacity 12) (>= price -1.50)) (limit 5))`, `(from GROUP @g (where (= kind "party") (sees_members @g) (exists MEMBER (= group @g) (not (blank note)))))`} {
		if err := inWords(src); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
	if err := inJSON(`["from","GROUP",["where",["=",{"n":"price"},12.5]],["limit",5]]`); err != nil {
		t.Errorf("a plain number in JSON: %v", err)
	}
}

func TestQueriesSentTogetherShareTheLimit(t *testing.T) {
	together := func(n int) error {
		named := map[string]string{}
		for i := range n {
			named[fmt.Sprint("q", i)] = `(from MEMBER @m (where (joins @m)))`
		}
		raw, err := json.Marshal(map[string]any{"queries": named})
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, err = parseAll("application/json", raw)
		return err
	}
	if err := together(1); err != nil {
		t.Errorf("one query: %v", err)
	}
	if err := together(3000); err == nil || !strings.Contains(err.Error(), "more than 10000 conditions") {
		t.Errorf("3000 queries at once answer %v", err)
	}
}

// manyKeys remembers an answer for every three members, each keyed by 41 groups beside them.
func manyKeys(t *testing.T, m *Model) string {
	return manyKeysOf(m.Run(t.Context(), mustParse(t, "(from GROUP (limit 41))"), Env{Viewer: student, Now: testNow}).IDs)
}

func manyKeysOf(groups []string) string {
	var b strings.Builder
	b.WriteString("(from PERSON (where ")
	for i, id := range groups {
		fmt.Fprintf(&b, "(exists GROUP @s%d (= id %q) ", i, id)
	}
	b.WriteString("(exists MEMBER @a (exists MEMBER @b (exists MEMBER @c (or ")
	for i := range 20 {
		fmt.Fprintf(&b, `(exists GROUP (= id "grpZZZZZZZZZ%02d") (= @a.note @b.note) (= @b.note @c.note)`, i)
		for n := range groups {
			fmt.Fprintf(&b, " (blank @s%d.id)", n)
		}
		b.WriteString(") ")
	}
	b.WriteString("))))" + strings.Repeat(")", len(groups)) + "))")
	return b.String()
}

func TestARunningQueryHoldsOnlySoMuch(t *testing.T) {
	m := sample(t).Model()
	copies := map[string]string{}
	for i := range 3000 {
		copies[fmt.Sprint(i)] = fmt.Sprintf("(from GROUP (limit %d))", 1000+i)
	}
	for name, queries := range map[string]map[string]string{"remembered answers": {"q": manyKeys(t, m)}, "a table 3000 times over": copies, "sorted by 10000 terms": {"q": "(from MEMBER (order " + strings.Repeat("id asc ", 10_000) + "))"}} {
		raw, err := json.Marshal(map[string]any{"queries": queries})
		if err != nil {
			t.Fatal(err)
		}
		_, qs, _, err := parseAll("application/json", raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		results := m.RunAll(t.Context(), qs, Env{Viewer: student, Now: testNow})
		if err := results[len(results)-1].Err; err == nil || !strings.Contains(err.Error(), "holds too much at once") {
			t.Errorf("%s, %d bytes, answers %v", name, len(raw), err)
		}
	}
}

func TestARefusedQueryStopsAtOnce(t *testing.T) {
	m := sample(t).Model()
	var b strings.Builder
	b.WriteString("(from PERSON (where (or ")
	for i := range 4900 {
		fmt.Fprintf(&b, `(in name_show (select MEMBER.note (!= note "a%d")))`, i)
	}
	b.WriteString(")))")
	q := mustParse(t, b.String())
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if result := m.Run(ctx, q, Env{Viewer: student, Now: testNow}); result.Err == nil {
		t.Error("a query past its time answers")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("a refused query of %d selects ran on for %v", len(q.selects), took)
	}
}

func TestAMembersWriteHoldsOnlySoManyEdits(t *testing.T) {
	s := sample(t)
	greetings := func(n int) []Edit {
		edits := []Edit{}
		for i := range n {
			edits = append(edits, Edit{Insert: "GREETING", Row: map[string]any{"name": fmt.Sprint("Hello ", i), "format": "Hi", "added_by": student}})
		}
		return edits
	}
	if _, err := writeAs(s, student, greetings(batchEdits+1)...); err == nil || !strings.Contains(err.Error(), "at most 2000 edits") {
		t.Errorf("a student's batch over the limit answers %v", err)
	}
	if _, err := writeAs(s, student, greetings(68)...); err != nil {
		t.Errorf("an ordinary batch: %v", err)
	}
	over := []Edit{}
	for range batchEdits + 1 {
		over = append(over, Edit{Set: "grp00000000000", Cells: map[string]any{}})
	}
	if _, err := Write(context.Background(), s, access.Actor{Email: "admin@example.org"}, Env{Viewer: staff, Now: testNow}, Batch{Batch: over}); err == nil || strings.Contains(err.Error(), "at most") {
		t.Errorf("a super admin's import is held to the limit: %v", err)
	}
}

func TestOnePersonsQueriesShareTheirLimit(t *testing.T) {
	m := sample(t).Model()
	run := func(viewer string) error {
		return m.Run(t.Context(), mustParse(t, "(from MEMBER (order "+strings.Repeat("id asc ", 100)+"))"), Env{Viewer: viewer, Now: testNow}).Err
	}
	_, done, err := m.Reading(Env{Viewer: student, Now: testNow}, queryHolds/readingHolds)
	if err != nil {
		t.Fatal(err)
	}
	if _, second, err := m.Reading(Env{Viewer: student, Now: testNow}, 1); err == nil {
		t.Error("a second query is read past the limit")
	} else {
		second()
	}
	if err := run(student); err == nil || !strings.Contains(err.Error(), "holds too much at once") {
		t.Errorf("a query beside a full share answers %v", err)
	}
	if err := run(parent); err != nil {
		t.Errorf("someone else's query: %v", err)
	}
	done()
	if err := run(student); err != nil {
		t.Errorf("the same query once the others are answered: %v", err)
	}
	if n := len(m.services.allowances.byViewer); n != 0 {
		t.Errorf("%d people are still counted with nothing running", n)
	}
}

func TestAnAnswerCountsUntilItIsSent(t *testing.T) {
	m := sample(t).Model()
	env, done, err := m.Reading(Env{Viewer: parent, Now: testNow}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	result := m.Run(t.Context(), mustParse(t, "(from GROUP)"), env)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if held := env.use.held.Load(); held < int64(256*len(result.IDs)) {
		t.Errorf("%d rows answered count %d bytes", len(result.IDs), held)
	}
}

func TestAWriteIsCountedBeforeItIsUnpacked(t *testing.T) {
	s := sample(t)
	m := s.Model()
	raw := []byte(`{"batch":[` + strings.Repeat("{},", 100_000) + `{}]}`)
	if _, err := m.ReadBatch(Env{Viewer: student, Now: testNow}, raw); err == nil || !strings.Contains(err.Error(), "more than 50000 values") {
		t.Errorf("a student's write of 100000 edits: %v", err)
	}
	if b, err := m.ReadBatch(Env{Viewer: staff, Now: testNow}, raw); err != nil || len(b.Batch) != 100_001 {
		t.Errorf("a super admin's import: %d edits, %v", len(b.Batch), err)
	}
	_, err := writeAs(s, student, Edit{Insert: "SAVED_SEARCH", Row: map[string]any{"person": student, "name": "x", "search": "[" + strings.Repeat("[],", 1<<20) + "[]]"}})
	if err == nil || !strings.Contains(err.Error(), "more than the 50000 a spreadsheet cell takes") {
		t.Errorf("a saved search of 3 MB: %.200v", err)
	}
}

func TestAnAnswerCountsEachTimeItIsNamed(t *testing.T) {
	s := sample(t)
	named := func(n int) string {
		all := map[string]string{}
		for i := range n {
			all[fmt.Sprint("q", i)] = "(from MEMBER (columns id))"
		}
		raw, err := json.Marshal(map[string]any{"queries": all})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	as := s.Model().addressOf(parent)
	rec := send(t, s, "QUERY", "application/json", as, named(2))
	var twice answerAll
	if err := json.Unmarshal(rec.Body.Bytes(), &twice); err != nil || len(twice.Results["q0"]) == 0 || !slices.Equal(twice.Results["q0"], twice.Results["q1"]) || len(twice.Resources["MEMBER"]) != len(twice.Results["q0"]) {
		t.Fatalf("the same query twice: %d %v %.300s", rec.Code, err, rec.Body)
	}
	_, done, err := s.Model().Reading(Env{Viewer: parent, Now: testNow}, (queryHolds-(24<<20))/readingHolds)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if rec := send(t, s, "QUERY", "application/json", as, named(2)); rec.Code != http.StatusOK {
		t.Errorf("twice with 24 MB left: %d %s", rec.Code, rec.Body)
	}
	if rec := send(t, s, "QUERY", "application/json", as, named(2000)); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "holds too much at once") {
		t.Errorf("2000 times with 24 MB left: %d, %d bytes", rec.Code, rec.Body.Len())
	}
}
