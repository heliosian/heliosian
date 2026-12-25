package db

import (
	"slices"
	"testing"
)

func TestAddingASpaceChangesNoCell(t *testing.T) {
	s := sample(t)
	household := []string{student, parent}
	for i := range Tables {
		table := &Tables[i]
		if table.Generated {
			continue
		}
		rows := s.Model().Shown(table.Name).All()
		at := slices.IndexFunc(rows, func(row map[string]string) bool {
			return row != nil && !slices.Contains(household, row["id"]) && !slices.Contains(household, row["person"])
		})
		if at < 0 {
			continue
		}
		row := rows[at]
		for _, c := range table.Columns {
			if c.Generated || c.Kind == ID {
				continue
			}
			was := mustCell(t, s, row["id"], c.Name)
			_, err := writeAs(s, student, Edit{Set: row["id"], Cells: map[string]any{c.Name: was + " "}})
			if now := mustCell(t, s, row["id"], c.Name); now != was {
				t.Errorf("a student made %s.%s of %s %q, from %q", table.Name, c.Name, row["id"], now, was)
			}
			if _, err2 := writeAs(s, student, Edit{Set: row["id"], Cells: map[string]any{c.Name: was}}); (err == nil) != (err2 == nil) {
				t.Errorf("%s.%s of %s is answered %v with a space and %v without", table.Name, c.Name, row["id"], err, err2)
			}
			if was == "" {
				continue
			}
			if _, err := writeAs(s, student, Edit{Set: row["id"], Cells: map[string]any{c.Name: " "}}); err == nil {
				t.Errorf("a student blanked %s.%s of %s, %q, with a space", table.Name, c.Name, row["id"], was)
			}
		}
	}
	if _, err := writeAs(s, student, Edit{Set: parent, Cells: map[string]any{"facts": "Likes tea. "}}); err != nil || mustCell(t, s, parent, "facts") != "Likes tea." {
		t.Errorf("a student can't write their parent's about-me words with a space at the end: %v", err)
	}
}

func TestAGuestIsAddedWithNothingButAName(t *testing.T) {
	s := sample(t)
	if _, err := writeAs(s, parent, Edit{Insert: "PERSON", Row: map[string]any{"source": "guest", "name_long_override": "Pat Doe"}}); err != nil {
		t.Fatalf("a host can't add a guest: %v", err)
	}
	if _, err := writeAs(s, parent, Edit{Insert: "PERSON", Row: map[string]any{"source": "guest", "name_long_override": "Pat Doe", "job_title_override": "Head"}}); !forbidden(err) {
		t.Errorf("a guest was added with a job title: %v", err)
	}
}

func TestABirthdaySettingTheServerCantReadIsRefused(t *testing.T) {
	const yearStart, askLead, dueLead = "set00000000006", "set00000000009", "set00000000010"
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "GROUP", As: "admins", Row: map[string]any{"kind": "admins", "name": "Birthdays Admins", "status": "open"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@admins", "person": parent, "member": "yes"}},
		{Set: birthdayAppRow(t, s), Cells: map[string]any{"admins": "@admins"}},
	})
	set := func(id, value string) error {
		_, err := writeAs(s, parent, Edit{Set: id, Cells: map[string]any{"value": value}})
		return err
	}
	for _, c := range []struct{ id, value string }{
		{yearStart, "14-08"}, {yearStart, ""}, {yearStart, "August 14"},
		{askLead, "soon"}, {askLead, ""}, {dueLead, "1.5"},
	} {
		if err := set(c.id, c.value); err == nil {
			t.Errorf("a Birthdays admin set %s to %q", c.id, c.value)
		}
	}
	for id, value := range map[string]string{yearStart: "09-01", askLead: "10", dueLead: "3"} {
		if err := set(id, value); err != nil {
			t.Errorf("a Birthdays admin can't set %s to %q: %v", id, value, err)
		}
	}
	for _, id := range []string{yearStart, askLead, dueLead} {
		for _, e := range []Edit{{Delete: id}, {Set: id, Cells: map[string]any{"key": "Something Else"}}} {
			if _, err := serverWrite(t.Context(), s, "test", []Edit{e}); err == nil {
				t.Errorf("Staff Birthdays was left without its setting %s", id)
			}
		}
	}
	if year := s.Model().birthdayYearOf(testNow); year != 2026 || len(s.Model().birthdayRows()) == 0 {
		t.Errorf("birthdays are not worked out after the settings changed: year %d", year)
	}
}

func birthdayAppRow(t *testing.T, s *Store) string {
	t.Helper()
	row, ok := s.Model().Table("APP").Find(birthdayApp)
	if !ok {
		t.Fatal("the sample has no Staff Birthdays app")
	}
	return row["id"]
}

func TestAnAmountIsANumber(t *testing.T) {
	for _, amount := range []string{"nan", "NaN", "inf", "-inf", "-1", "1000001"} {
		if cents, ok := amountCents(amount); ok {
			t.Errorf("%q was taken as %d cents", amount, cents)
		}
	}
	for amount, want := range map[string]int{"0": 0, "$1,250.50": 125050, "1000000": 100000000} {
		if cents, ok := amountCents(amount); !ok || cents != want {
			t.Errorf("%q was read as %d cents, %v, want %d", amount, cents, ok, want)
		}
	}
}

func TestAWriteDoesNotConfirmAGuessAtAHiddenCell(t *testing.T) {
	const phone, subject = "650-555-0199", "abc123"
	s := sample(t)
	other := "per00000000003"
	var families []string
	for _, g := range s.Model().Table("GROUP").Referencing("kind", "family") {
		if !s.Model().runsGroup(g["id"], student) {
			families = append(families, g["id"])
		}
	}
	if len(families) == 0 {
		t.Fatal("the sample has no other family")
	}
	apply(t, s, []Edit{
		{Set: families[0], Cells: map[string]any{"vc_phone": phone, "phone_consent": "withheld", "address_override": "1 Elm St"}},
		{Set: other, Cells: map[string]any{"google_subject": subject, "deactivated": ""}},
	})
	answer := func(id, column, value string) string {
		_, err := writeAs(s, student, Edit{Set: id, Cells: map[string]any{column: value}})
		if err == nil {
			return "taken"
		}
		return err.Error()
	}
	for _, c := range []struct{ id, column, right, wrong string }{
		{families[0], "vc_phone", phone, "650-555-0100"},
		{families[0], "address_override", "1 Elm St", "2 Elm St"},
		{families[0], "vc_address", mustCell(t, s, families[0], "vc_address"), "2 Elm St"},
		{families[0], "phone_consent", "withheld", "shared"},
		{other, "google_subject", subject, "def456"},
		{other, "deactivated", "", "2026-09-01 10:00:00"},
		{other, "vc_phone", mustCell(t, s, other, "vc_phone"), "650-555-0100"},
	} {
		right, wrong := answer(c.id, c.column, c.right), answer(c.id, c.column, c.wrong)
		if right != wrong || right == "taken" {
			t.Errorf("a right guess at %s is answered %q and a wrong one %q", c.column, right, wrong)
		}
	}
	name := mustCell(t, s, other, "vc_name_long")
	if got := answer(other, "vc_name_long", name); got != "taken" {
		t.Errorf("sending back a cell the student reads, unchanged, is answered %q", got)
	}
}

func mustCell(t *testing.T, s *Store, id, column string) string {
	t.Helper()
	table, _ := TableOf(id)
	row, ok := s.Model().Table(table).Get(id)
	if !ok {
		t.Fatalf("no row %s", id)
	}
	return row[column]
}
