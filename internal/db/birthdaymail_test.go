package db

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/mail"
	"heliosian/internal/testkit/mailtest"
)

type sharedRows struct {
	rows    []map[string]string
	copying func()
}

func (s *sharedRows) Insert(app, table string, rows []map[string]string) error {
	if app != birthdaySheet || table != BirthdaySharedTab {
		panic("the weekly copy wrote to " + app + "/" + table)
	}
	for _, row := range rows {
		for column := range row {
			if !slices.Contains(BirthdaySharedColumns, column) {
				panic("the weekly copy wrote a column the shared tab does not have: " + column)
			}
		}
	}
	s.rows = append(s.rows, rows...)
	if s.copying != nil {
		s.copying()
	}
	return nil
}

func (s *sharedRows) SetMany(string, string, string, map[string]map[string]string) error {
	panic("not the weekly copy's write")
}

func (s *sharedRows) DeleteMany(string, string, string, []string) error {
	panic("not the weekly copy's write")
}

func birthdayMailer(t *testing.T) (*Store, *BirthdayMailer, *mailtest.Recorder, *sharedRows) {
	t.Helper()
	s := sample(t)
	sender := mailtest.NewRecorder(mailtest.From)
	shared := &sharedRows{}
	bm := NewBirthdayMailer(s, BirthdayMailConfig{Sender: sender.Mailgun, Origin: func(app string) string { return "https://" + app + ".test" }, Shared: shared})
	return s, bm, sender, shared
}

func at(t *testing.T, moment string) time.Time {
	t.Helper()
	when, err := time.ParseInLocation("2006-01-02 15:04", moment, School)
	if err != nil {
		t.Fatal(err)
	}
	return when
}

func TestAnAssigneeGetsTheDayToAskOnTheirCalendar(t *testing.T) {
	s, bm, sender, _ := birthdayMailer(t)
	bm.pass(context.Background(), at(t, "2026-10-17 10:00"))
	got := sender.Wait(t, 4)
	want := []string{"Ask Hollis Grant about their birthday charity", "Ask Maya Lindqvist about their birthday charity", "Ask Nalini Rao about their birthday charity", "Ask Rafael Duarte about their birthday charity"}
	if subjects := subjects(got); !slices.Equal(subjects, want) {
		t.Fatalf("invites %v, want %v", subjects, want)
	}
	for _, m := range got {
		if len(m.Attachments) != 1 || !strings.Contains(string(m.Attachments[0].Content), "BEGIN:VEVENT") {
			t.Errorf("%q carries no calendar invite", m.Subject)
		}
	}
	if y, _ := s.Model().Table("BIRTHDAY_YEAR").Get("bdy00000000005"); y["invite_day"] != "2026-10-15" {
		t.Errorf("Hollis's year names the ask day %q", y["invite_day"])
	}
	bm.pass(context.Background(), at(t, "2026-10-17 11:00"))
	if n := len(sender.Messages()); n != 4 {
		t.Errorf("a second pass sent %d messages in all, want the 4 invites", n)
	}
}

func TestAnAssigneeIsRemindedOnTheDayEachStepFallsDue(t *testing.T) {
	_, bm, sender, _ := birthdayMailer(t)
	bm.pass(context.Background(), at(t, "2026-10-12 08:00"))
	late := ""
	for _, m := range sender.Wait(t, 5) {
		if strings.HasPrefix(m.Subject, "Re: Ask Nalini Rao") {
			late = m.Text
		}
	}
	if !strings.Contains(late, "was due to be asked") || !strings.Contains(late, "Hi Nalini") {
		t.Fatalf("Nalini's late reminder: %q", late)
	}
	bm.pass(context.Background(), at(t, "2026-10-21 08:00"))
	donation := ""
	for _, m := range sender.Wait(t, 6) {
		if strings.HasPrefix(m.Subject, "Re: Ask Hollis Grant") {
			donation = m.Text
		}
	}
	if !strings.Contains(donation, "charity is not recorded yet") {
		t.Fatalf("Hollis's donation reminder: %q", donation)
	}
	bm.pass(context.Background(), at(t, "2026-10-21 15:00"))
	if n := len(sender.Messages()); n != 6 {
		t.Errorf("a second pass that day sent %d messages in all, want 6", n)
	}
	bm.pass(context.Background(), at(t, "2026-10-21 22:00"))
	if n := len(sender.Messages()); n != 6 {
		t.Errorf("a pass at night sent %d messages in all, want 6", n)
	}
}

func TestTheDonationReminderNamesTheCharityTheWeeklyCopyWouldUse(t *testing.T) {
	for _, c := range []struct{ last, allowed, want string }{
		{"", "", "goes to Second Harvest, the default charity."},
		{"chr00000000003", "Yes", "goes to Birthfund, last year's charity."},
		{"chr00000000001", "No", "goes to Second Harvest, the default charity."},
	} {
		s, bm, sender, _ := birthdayMailer(t)
		if c.last != "" {
			hollis, _ := s.Model().Table("BIRTHDAY_YEAR").Get("bdy00000000005")
			apply(t, s, []Edit{
				{Insert: "BIRTHDAY_YEAR", Row: map[string]any{"person": hollis["person"], "year": "2025", "charity": c.last}},
				{Set: c.last, Cells: map[string]any{"allowed": c.allowed == "Yes"}},
			})
		}
		bm.pass(context.Background(), at(t, "2026-10-21 08:00"))
		if !slices.ContainsFunc(sender.Messages(), func(m mail.Message) bool {
			return strings.HasPrefix(m.Subject, "Re: Ask Hollis Grant") && strings.Contains(m.Text, c.want)
		}) {
			t.Errorf("with last year's charity %q, allowed %q, no reminder says %q: %v", c.last, c.allowed, c.want, sender.Messages())
		}
	}
}

func TestTheWeeksIssueIsCopiedForTheNewsletterOnce(t *testing.T) {
	s, bm, _, shared := birthdayMailer(t)
	bm.pass(context.Background(), at(t, "2026-10-23 00:30"))
	if len(shared.rows) != 1 || shared.rows[0]["Staff Name"] != "Hollis Grant" || shared.rows[0]["Target Newsletter Date"] != "2026-10-23" || shared.rows[0]["Charity Name"] != "Second Harvest" {
		t.Fatalf("the copy for the 2026-10-23 issue: %v", shared.rows)
	}
	if y, _ := s.Model().Table("BIRTHDAY_YEAR").Get("bdy00000000005"); y["published"] == "" || y["charity"] != "chr00000000001" {
		t.Errorf("Hollis's year after the copy: %v", y)
	}
	bm.pass(context.Background(), at(t, "2026-10-23 01:30"))
	if len(shared.rows) != 1 {
		t.Errorf("a second pass copied again: %v", shared.rows)
	}
}

func TestACharityChosenAsTheWeekIsCopiedIsKept(t *testing.T) {
	const record, chosen = "bdy00000000005", "chr00000000002"
	for _, recorded := range []bool{true, false} {
		s, bm, _, shared := birthdayMailer(t)
		was, _ := s.Model().Table("BIRTHDAY_YEAR").Get(record)
		if was["charity"] != "" {
			t.Fatal("the sample's year already has a charity")
		}
		if !recorded {
			apply(t, s, []Edit{{Delete: record}})
		}
		choice := Edit{Set: record, Cells: map[string]any{"charity": chosen, "note": "For the food bank"}}
		if !recorded {
			choice = Edit{Insert: "BIRTHDAY_YEAR", Row: map[string]any{"person": was["person"], "year": was["year"], "charity": chosen, "note": "For the food bank"}}
		}
		shared.copying = func() { apply(t, s, []Edit{choice}) }
		bm.pass(context.Background(), at(t, "2026-10-23 00:30"))
		if len(shared.rows) != 1 {
			t.Fatalf("copied %v", shared.rows)
		}
		if y, _ := s.Model().Table("BIRTHDAY_YEAR").Find(was["person"], was["year"]); y["charity"] != chosen || y["note"] != "For the food bank" || y["published"] == "" {
			t.Errorf("with a year already recorded %v, the choice made as the week was copied reads %v", recorded, y)
		}
	}
}

func TestABirthdayEmailThatBreaksFailsAlone(t *testing.T) {
	_, bm, sender, _ := birthdayMailer(t)
	origin, broken := bm.config.Origin, true
	links := 0
	bm.config.Origin = func(app string) string {
		if links++; broken && links > 2 {
			panic("no link for this one")
		}
		return origin(app)
	}
	bm.queue(t.Context(), at(t, "2026-10-17 10:00"), "invite", (*Model).birthdayInviteDue)
	for range 3 {
		bm.sendQueued(t.Context())
	}
	if n := len(sender.Raws()); n != 1 {
		t.Fatalf("%d copies went out over three passes with all but the first broken, want 1", n)
	}
	broken = false
	bm.sendQueued(t.Context())
	to := map[string]int{}
	for _, raw := range sender.Raws() {
		to[raw.Recipient]++
	}
	if len(to) != 4 || len(sender.Raws()) != 4 {
		t.Errorf("the four invites went out as %v", to)
	}
}
