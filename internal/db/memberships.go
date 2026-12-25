package db

import (
	"math"
	"slices"
	"unicode/utf8"

	"heliosian/internal/access"
)

const (
	groupRules = 200
	ruleOrder  = 50
	// Who is in each group is worked out as the server starts and kept, a row for each person in it.
	membershipHolds = 640
	makerHolds      = 64 << 20
)

// Why someone is in a group names, for each person, every rule that takes them in by its order.
func ruleFits(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	if utf8.RuneCountInString(c.New["order"]) > ruleOrder {
		return nil, access.Invalid("a rule's order is at most %d characters", ruleOrder)
	}
	if c.New["group"] != c.Old["group"] && len(m.Table("RULE").Referencing("group", c.New["group"])) > groupRules {
		return nil, tooManyRules()
	}
	return nil, nil
}

func tooManyRules() error {
	return access.Invalid("a group has at most %d rules", groupRules)
}

func (m *Model) checkMemberships(before *Model, c Change, viewer string) error {
	if !slices.Contains([]string{"GROUP", "MEMBER", "RULE"}, c.Table) || m.superAdmin(viewer) {
		return nil
	}
	row := changedRow(c)
	group := row["group"]
	if c.Table == "GROUP" {
		group = row["id"]
	}
	for _, maker := range slices.Compact([]string{viewer, m.makerOf(group)}) {
		most := max(makerHolds, before.membershipsOf(maker, math.MaxInt))
		if m.membershipsOf(maker, most) > most {
			return access.Forbidden("that would put too many people in the groups one person has made; take some people or groups away first")
		}
	}
	return nil
}

func (m *Model) makerOf(group string) string {
	for seen := map[string]bool{}; group != "" && !seen[group]; {
		seen[group] = true
		g, _ := m.Table("GROUP").Get(group)
		if g["added_by"] != "" {
			return g["added_by"]
		}
		group = g["parent"]
	}
	return ""
}

// membershipsOf stops adding up once it passes most, so that a change refused for it is never worked out whole.
func (m *Model) membershipsOf(maker string, most int) int {
	if maker == "" {
		return 0
	}
	groups := m.Table("GROUP")
	counted := map[string]bool{}
	held := 0
	for _, g := range groups.Referencing("added_by", maker) {
		made := []string{g["id"]}
		for _, column := range servingColumns {
			if serving, ok := groups.Get(g[column]); ok && serving["added_by"] == "" {
				made = append(made, serving["id"])
			}
		}
		for _, id := range made {
			if counted[id] {
				continue
			}
			counted[id] = true
			if held += m.effective(id).holds; held > most {
				return held
			}
		}
	}
	return held
}
