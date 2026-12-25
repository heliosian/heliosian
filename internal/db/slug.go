package db

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"heliosian/internal/logging"
	"heliosian/internal/store"
)

var groupID = typ{kind: ID, table: "GROUP"}

func (cx *compiler) slugNames(s *sexp, many bool) ([]string, error) {
	names := []string{}
	for _, a := range s.list[1:] {
		if a.isList() || a.kind != atomString {
			return nil, s.errorf("slug takes quoted slugs")
		}
		names = append(names, strings.ToLower(a.text))
	}
	if len(names) == 0 || !many && len(names) != 1 {
		return nil, s.errorf("slug takes one quoted slug where it stands for one group, and one or more where it stands for a set")
	}
	if !cx.policy {
		cx.slugs = append(cx.slugs, names...)
	}
	return names, nil
}

func (cx *compiler) slugOperand(s *sexp) (operand, error) {
	names, err := cx.slugNames(s, false)
	if err != nil {
		return operand{}, err
	}
	policy := cx.policy
	return operand{t: groupID, eval: func(f *frame) value {
		return value{kind: ID, s: f.run.slugged(names[0], policy)}
	}}, nil
}

func (cx *compiler) slugSet(s *sexp) (func(f *frame) *valueSet, typ, bool, error) {
	names, err := cx.slugNames(s, true)
	if err != nil {
		return nil, typ{}, false, err
	}
	policy := cx.policy
	return func(f *frame) *valueSet {
		out := newValueSet(false)
		for _, name := range names {
			out.add(value{kind: ID, s: f.run.slugged(name, policy)})
		}
		return out
	}, groupID, true, nil
}

// A query's slugs are all checked before it scans, so there an unresolved one never reaches a row;
// a policy's are resolved without the viewer's read checks, as the rest of a policy reads, and one naming no group stops the server.
func (r *run) slugged(slug string, policy bool) string {
	key := "slug\x00" + strconv.FormatBool(policy) + "\x00" + slug
	if found, ok := r.memo[key].(string); ok {
		return found
	}
	found := ""
	groups := r.table("GROUP")
	g := groupAt(groups, r.table("ALIAS"), slug)
	switch {
	case policy && g == nil:
		logging.Fatal("a policy's slug names no group", "slug", slug)
	case policy || g != nil && r.readable(groups.Table(), g):
		found = g["id"]
	}
	r.remember(key, found)
	return found
}

type addressBook interface {
	Get(id string) (store.Row, bool)
	Find(values ...string) (store.Row, bool)
	Distinct(column, value string) (store.Row, bool)
}

func addressHolders(groups, aliases addressBook, address string) []store.Row {
	out := []store.Row{}
	if g, ok := groups.Distinct("slug", strings.TrimSpace(address)); ok {
		out = append(out, g)
	}
	if a, ok := aliases.Find(address); ok {
		if g, ok := groups.Get(a["target"]); ok {
			out = append(out, g)
		}
	}
	return out
}

func groupAt(groups, aliases addressBook, address string) store.Row {
	for _, g := range addressHolders(groups, aliases, address) {
		return g
	}
	return nil
}

func (m *Model) groupAt(address string) store.Row {
	return groupAt(m.Table("GROUP"), m.Table("ALIAS"), address)
}

func (m *Model) slugGroup(slug string) string {
	return m.groupAt(slug)["id"]
}

func (m *Model) groupsAt(list string, slugs ...string) ([]string, error) {
	out := []string{}
	for _, slug := range slugs {
		if g := m.groupAt(slug); g["kind"] == "group" && !slices.Contains(out, g["id"]) {
			out = append(out, g["id"])
		}
	}
	return exactly(len(slugs), list, out)
}

func exactly(want int, list string, groups []string) ([]string, error) {
	if len(groups) != want {
		return nil, fmt.Errorf("the list %q should name %d groups and names %d", list, want, len(groups))
	}
	return groups, nil
}
