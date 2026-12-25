package db

import (
	"context"
	"encoding/json"
	"fmt"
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
	groups := m.Run(t.Context(), mustParse(t, "(from GROUP (limit 41))"), Env{Viewer: student, Now: testNow}).IDs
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
