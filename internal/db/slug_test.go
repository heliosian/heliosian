package db

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	s := sample(t)
	run := func(viewer, src string) Result {
		t.Helper()
		return s.Model().Run(t.Context(), mustParse(t, src), Env{Viewer: viewer, Now: testNow})
	}
	if got := run(parent, `(from GROUP (where (= id (slug "Hummingbirds"))))`); got.Err != nil || !slices.Equal(got.IDs, []string{"grp00000000010"}) {
		t.Errorf("the hummingbirds slug found %v, %v", got.IDs, got.Err)
	}
	bySlug := run(parent, `(from PERSON (where (in id (members (slug "hummingbirds") "parents"))))`)
	byID := run(parent, `(from PERSON (where (in id (members "grp00000000010" "parents"))))`)
	if bySlug.Err != nil || len(bySlug.IDs) == 0 || !slices.Equal(bySlug.IDs, byID.IDs) {
		t.Errorf("members by slug %v, %v; by id %v", bySlug.IDs, bySlug.Err, byID.IDs)
	}
	for _, c := range []struct{ viewer, slug string }{{parent, "nope"}, {guest, "hummingbirds"}} {
		got := run(c.viewer, `(from GROUP @e (where (covers @e (members (slug "`+c.slug+`")))))`)
		if got.Err == nil || !strings.Contains(got.Err.Error(), `no group has the slug "`+c.slug+`"`) || len(got.IDs) != 0 {
			t.Errorf("as %s the slug %s answered %v, %v", c.viewer, c.slug, got.IDs, got.Err)
		}
	}
	if got := run(staff, `(from GROUP (where (= id (slug "super-admins"))))`); got.Err != nil || len(got.IDs) != 1 {
		t.Errorf("a super admin's slug super-admins answered %v, %v", got.IDs, got.Err)
	}
	if got := run(guest, `(from PERSON (where (= id @viewer) (admin_of "who")))`); got.Err != nil || len(got.IDs) != 0 {
		t.Errorf("a guest asking whether they are a Who admin answered %v, %v", got.IDs, got.Err)
	}
	for src, want := range map[string]string{
		`(from GROUP (where (= id (slug hummingbirds))))`:           "slug takes quoted slugs",
		`(from GROUP (where (= id (slug "hummingbirds" "staff"))))`: "slug takes one quoted slug where it stands for one group",
	} {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%s) = %v, want %q", src, err, want)
		}
	}
	roles := run(parent, `(from EFFECTIVE_MEMBER (where (in group (slug "students" "staff"))) (columns group))`)
	bySelect := run(parent, `(from EFFECTIVE_MEMBER (where (in group (select GROUP.id (in slug "students" "staff")))) (columns group))`)
	slices.Sort(roles.IDs)
	slices.Sort(bySelect.IDs)
	if roles.Err != nil || len(roles.IDs) == 0 || !slices.Equal(roles.IDs, bySelect.IDs) {
		t.Errorf("memberships by two slugs %v, %v; by a select %v", roles.IDs, roles.Err, bySelect.IDs)
	}
	united := run(parent, `(from PERSON (where (in id (members (slug "students" "staff")))))`)
	if united.Err != nil || len(united.IDs) < 2 {
		t.Errorf("the members of two slugs are %v, %v", united.IDs, united.Err)
	}
	if got := run(parent, `(from EFFECTIVE_MEMBER (where (in group (slug "students" "nope"))))`); got.Err == nil || !strings.Contains(got.Err.Error(), `no group has the slug "nope"`) {
		t.Errorf("a missing slug among several answered %v, %v", got.IDs, got.Err)
	}
}

func TestARenamedListIsStillFoundAtItsPastAddress(t *testing.T) {
	const adults = "grp00000000008"
	s := sample(t)
	apply(t, s, []Edit{{Set: parentsList, Cells: map[string]any{"slug": "hummers"}}, {Set: adults, Cells: map[string]any{"slug": "grownups"}}})
	m := s.Model()
	for _, address := range []string{"hummers", "hummingbirds-parents"} {
		if got := m.slugGroup(address); got != parentsList {
			t.Errorf("%s names %q", address, got)
		}
		if got := m.Run(t.Context(), mustParse(t, `(from GROUP (where (= id (slug "`+address+`"))))`), Env{Viewer: parent, Now: testNow}); got.Err != nil || !slices.Equal(got.IDs, []string{parentsList}) {
			t.Errorf("a query for the slug %s answered %v, %v", address, got.IDs, got.Err)
		}
	}
	for list, want := range map[string]string{"hummingbirds.parents.heliosns.org": parentsList, "parentsandstaff.heliosschool.org": "grp00000000002 grp00000000003"} {
		if got, err := m.mailGroups(list); err != nil || strings.Join(got, " ") != want {
			t.Errorf("%s was sent to %v, %v", list, got, err)
		}
	}
	if got, err := m.audienceGroups([]string{"Hummingbirds"}, nil, false); err != nil || !slices.Equal(got, []string{parentsList}) {
		t.Errorf("a letter for Hummingbirds goes to %v, %v", got, err)
	}
	taker := apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "group", "status": "open", "slug": "hummingbirds-parents", "name": "New List", "posting": "members", "replying": "members"}}})[0]
	if got := s.Model().slugGroup("hummingbirds-parents"); got != taker {
		t.Errorf("an address given to a new list still names %s", got)
	}
	apply(t, s, []Edit{{Set: taker, Cells: map[string]any{"status": "closed"}}})
	if got := s.Model().slugGroup("hummingbirds-parents"); got != taker {
		t.Errorf("a closed list's own address names %s", got)
	}
	if got := s.Model().mailList("hummingbirds-parents")["id"]; got != parentsList {
		t.Errorf("mail to a closed list's address reaches %q, not the open list that had it before", got)
	}
}

func TestStudentsMovingRefreshesTheirParentsLists(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{{Set: s.Model().slugGroup("students"), Cells: map[string]any{"slug": "pupils"}}})
	if len(s.Model().effectiveRows(parentsList)) == 0 {
		t.Fatal("renaming Students emptied a class's parents list")
	}
	a, ok := s.Model().Table("ALIAS").Find("students")
	if !ok {
		t.Fatal("renaming Students kept no past address")
	}
	apply(t, s, []Edit{{Delete: a["id"]}})
	m := s.Model()
	if held, fresh := len(m.effectiveRows(parentsList)), len(m.effectiveOf(parentsList, reads{})); held != fresh {
		t.Errorf("the parents list holds %d people and works out to %d", held, fresh)
	}
}

func TestTwoClassroomsOfOneNameTakeNoStudentsMail(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "classroom", "status": "open", "slug": "hummingbirds-two", "name": "Hummingbirds", "posting": "none", "replying": "none"}}})
	if got, err := s.Model().mailGroups("hummingbirds.students.heliosns.org"); err == nil {
		t.Errorf("mail for one of two Hummingbirds classrooms was sent to %v", got)
	}
}

func TestAListsFactsCountRolesAfterTheirListsMove(t *testing.T) {
	s := sample(t)
	members := []draftPerson{{Person: student}, {Person: parent}, {Person: staff}}
	before := s.Model().groupFacts(groupDraft{}, members).Roles
	apply(t, s, []Edit{{Set: "grp00000000001", Cells: map[string]any{"slug": "pupils"}}, {Set: "grp00000000002", Cells: map[string]any{"slug": "grownfolk"}}, {Set: "grp00000000003", Cells: map[string]any{"slug": "faculty"}}})
	if after := s.Model().groupFacts(groupDraft{}, members).Roles; len(before) == 0 || !maps.Equal(before, after) {
		t.Errorf("the roles count %v once their lists change address, not %v", after, before)
	}
}

func TestAPageFindsAGroupByAddressWithoutWalkingItsKind(t *testing.T) {
	src := readSource(t, "../../web/common/groupaddress.js")
	_, rest, _ := strings.Cut(src, "return `${shown} ")
	where, _, ok := strings.Cut(rest, "`;")
	if !ok {
		t.Fatal("groupaddress.js has no addressed template")
	}
	at := func(address, held string) string {
		return `(from GROUP (where ` + strings.NewReplacer("${shown}", `(= kind "group")`, "${held}", held, "${word}", `"`+address+`"`).Replace("${shown} "+where) + `))`
	}
	wide := scaleStore(t).Model()
	walked := groupReadChecks(t, wide, scaleViewer, `(from GROUP (where (= kind "group")))`)
	probed := groupReadChecks(t, wide, scaleViewer, at("students", `(= slug "students")`))
	if walked < 100 || probed*10 > walked {
		t.Errorf("finding students read-checked GROUP %d times, walking the plain groups %d", probed, walked)
	}
	s := sample(t)
	apply(t, s, []Edit{{Set: parentsList, Cells: map[string]any{"slug": "hummers"}}})
	for address, want := range map[string][]string{"hummers": {parentsList}, "hummingbirds-parents": {parentsList}, "hummingbirds": {}, "nope": {}} {
		if got := runAs(t, s.Model(), parent, at(address, `(= slug "`+address+`")`)).IDs; !slices.Equal(got, want) {
			t.Errorf("%s finds %v, want %v", address, got, want)
		}
	}
	if got := runAs(t, s.Model(), parent, at(parentsList, `(= id "`+parentsList+`")`)).IDs; !slices.Equal(got, []string{parentsList}) {
		t.Errorf("the list's ID finds %v", got)
	}
	taker := apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "group", "status": "open", "slug": "hummingbirds-parents", "name": "New List", "visible_to": "grp00000000004", "posting": "members", "replying": "members"}}})[0]
	if got := runAs(t, s.Model(), parent, at("hummingbirds-parents", `(= slug "hummingbirds-parents")`)).IDs; !slices.Equal(got, []string{taker}) {
		t.Errorf("an address given to a new list finds %v, not %s", got, taker)
	}
}
