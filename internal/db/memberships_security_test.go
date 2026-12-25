package db

import (
	"fmt"
	"strings"
	"testing"
)

func madeGroups(maker string, n int, rule map[string]any) []Edit {
	edits := []Edit{}
	for i := range n {
		as := fmt.Sprint("g", i)
		edits = append(edits,
			Edit{Insert: "GROUP", As: as, Row: map[string]any{"kind": "group", "name": as, "status": "open", "added_by": maker, "posting": "none", "replying": "none"}},
			Edit{Insert: "RULE", Row: mergeRow(map[string]any{"group": "@" + as, "order": "a"}, rule)})
	}
	return edits
}

func TestAGroupsRulesAreFewAndTheirOrdersShort(t *testing.T) {
	s := sample(t)
	everyone := s.Model().slugGroup("everyone")
	list := writeListOf(t, s, student)
	ordered := func(orders ...string) error {
		edits := []Edit{}
		for _, order := range orders {
			edits = append(edits, Edit{Insert: "RULE", Row: map[string]any{"group": list, "order": order, "target": everyone}})
		}
		_, err := writeAs(s, student, edits...)
		return err
	}
	if err := ordered(strings.Repeat("a", ruleOrder+1)); err == nil || !strings.Contains(err.Error(), "order is at most") {
		t.Errorf("a rule with a long order: %v", err)
	}
	orders := []string{}
	for i := range groupRules {
		orders = append(orders, fmt.Sprintf("a%03d1", i))
	}
	if err := ordered(orders...); err != nil {
		t.Fatalf("%d rules: %v", groupRules, err)
	}
	if err := ordered("b"); err == nil || !strings.Contains(err.Error(), "at most 200 rules") {
		t.Errorf("one rule more: %v", err)
	}
	rule := s.Model().Table("RULE").Referencing("group", list)[0]["id"]
	if _, err := writeAs(s, student, Edit{Set: rule, Cells: map[string]any{"order": strings.Repeat("a", ruleOrder+1)}}); err == nil {
		t.Error("a rule was given a long order")
	}
	if _, err := writeAs(s, student, Edit{Set: rule, Cells: map[string]any{"order": "c"}}); err != nil {
		t.Errorf("moving a rule in a full group: %v", err)
	}
	draft := groupDraft{List: list, Rules: make([]draftRule, groupRules+1)}
	if err := s.Model().checkDraft(t.Context(), Env{Viewer: student, Now: testNow}, draft); err == nil || !strings.Contains(err.Error(), "at most 200 rules") {
		t.Errorf("a draft of %d rules: %v", len(draft.Rules), err)
	}
}

func writeListOf(t *testing.T, s *Store, maker string) string {
	t.Helper()
	ids, err := writeAs(s, maker, ownGroupEdits(maker, map[string]any{"kind": "group", "name": "Mine", "slug": "mine", "posting": "managers", "replying": "managers"})...)
	if err != nil {
		t.Fatal(err)
	}
	return ids[3]
}

func TestOnePersonsGroupsHoldOnlySoManyPeople(t *testing.T) {
	s := sample(t)
	m := s.Model()
	everyone := m.slugGroup("everyone")
	list := writeListOf(t, s, student)
	apply(t, s, madeGroups(student, makerHolds/m.effective(everyone).holds+1, map[string]any{"target": list}))
	fill := Edit{Insert: "RULE", Row: map[string]any{"group": list, "order": "a", "target": everyone}}
	if _, err := writeAs(s, student, fill); !forbidden(err) || !strings.Contains(err.Error(), "too many people") {
		t.Errorf("filling a list many others take in: %v", err)
	}
	if n := len(s.Model().effectiveRows(list)); n != 0 {
		t.Errorf("the refused rule left %d people", n)
	}
	if _, err := writeAs(s, student, Edit{Insert: "MEMBER", Row: map[string]any{"group": list, "person": parent, "member": "yes"}}); err != nil {
		t.Errorf("adding one person: %v", err)
	}
	apply(t, s, []Edit{fill})
	rule := s.Model().Table("RULE").Referencing("group", list)[0]["id"]
	if _, err := writeAs(s, student, Edit{Set: rule, Cells: map[string]any{"order": "b"}}); err != nil {
		t.Errorf("a change that adds nobody, past the limit: %v", err)
	}
	if _, err := writeAs(s, student, Edit{Delete: rule}); err != nil {
		t.Errorf("taking people away, past the limit: %v", err)
	}
}

func TestTheGroupsThatServeOnesOwnCountAsOnesOwn(t *testing.T) {
	s := sample(t)
	m := s.Model()
	category := ""
	for _, g := range m.Table("GROUP").All() {
		if g["kind"] == "category" && g["parent"] == "" {
			category = g["id"]
			break
		}
	}
	event := apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Mine", "status": "open", "parent": category, "start": "2027-05-01 10:00", "added_by": student, "posting": "none", "replying": "none"}}})[0]
	going, _ := s.Model().Table("GROUP").Get(event)
	if going["rsvp_yes"] == "" {
		t.Fatal("the event has no group of those going")
	}
	if maker := s.Model().makerOf(going["rsvp_yes"]); maker != student {
		t.Errorf("the group of those going is %q's, not its event's maker's", maker)
	}
	before := s.Model().membershipsOf(student, makerHolds)
	apply(t, s, []Edit{{Insert: "RULE", Row: map[string]any{"group": going["rsvp_yes"], "order": "a", "target": m.slugGroup("everyone")}}})
	if after := s.Model().membershipsOf(student, makerHolds); after <= before {
		t.Errorf("filling the group of those going counts %d, not more than %d", after, before)
	}
}
