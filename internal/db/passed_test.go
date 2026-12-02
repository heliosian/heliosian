package db

import (
	"context"
	"net/http"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/store"
)

func TestAnEventPassesAtItsEndElseItsStartInSchoolTime(t *testing.T) {
	at := func(s string) time.Time {
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
			if v, err := time.ParseInLocation(layout, s, School); err == nil {
				return v
			}
		}
		t.Fatalf("bad time %q", s)
		return time.Time{}
	}
	for _, c := range []struct {
		name       string
		start, end string
		now        time.Time
		want       bool
	}{
		{"an hour before the end", "2026-10-01 10:00", "2026-10-01 14:00", at("2026-10-01 13:00"), false},
		{"a minute before the end", "2026-10-01 10:00", "2026-10-01 14:00", at("2026-10-01 13:59"), false},
		{"the minute it ends", "2026-10-01 10:00", "2026-10-01 14:00", at("2026-10-01 14:00"), true},
		{"after the end", "2026-10-01 10:00", "2026-10-01 14:00", at("2026-10-01 14:01"), true},
		{"after the start with no end", "2026-10-01 10:00", "", at("2026-10-01 10:01"), true},
		{"before the start with no end", "2026-10-01 10:00", "", at("2026-10-01 09:59"), false},
		{"a second before a start stored with seconds", "2026-10-01 10:00:30", "", at("2026-10-01 10:00:29"), false},
		{"the second a start stored with seconds passes", "2026-10-01 10:00:30", "", at("2026-10-01 10:00:30"), true},
		{"a second before an end stored with seconds", "2026-10-01 10:00", "2026-10-01 14:00:30", at("2026-10-01 14:00:29"), false},
		{"the second an end stored with seconds passes", "2026-10-01 10:00", "2026-10-01 14:00:30", at("2026-10-01 14:00:30"), true},
		{"the end is a later day", "2026-10-01 10:00", "2026-10-03 12:00", at("2026-10-02 20:00"), false},
		{"a whole day, that evening", "2026-10-01", "", at("2026-10-01 22:00"), false},
		{"a whole day, the next midnight", "2026-10-01", "", at("2026-10-02 00:00"), true},
		{"a date range's last day", "2026-10-01", "2026-10-03", at("2026-10-03 23:59"), false},
		{"no time at all", "", "", at("2030-01-01 00:00"), false},
		{"an end that makes no sense", "2026-10-01 10:00", "soon", at("2026-10-01 11:00"), true},
		{"the school's zone, not UTC", "2026-10-01 10:00", "2026-10-01 14:00", time.Date(2026, 10, 1, 20, 59, 0, 0, time.UTC), false},
		{"the school's zone, at the end", "2026-10-01 10:00", "2026-10-01 14:00", time.Date(2026, 10, 1, 21, 0, 0, 0, time.UTC), true},
	} {
		if got := passed(store.Row{"start": c.start, "end": c.end}, c.now); got != c.want {
			t.Errorf("%s: passed is %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAPassedEventTakesNoNewAnswersOrChanges(t *testing.T) {
	const theo = "grp00000009001"
	s := sample(t)
	apply(t, s, []Edit{{Set: theo, Cells: map[string]any{"start": "2026-10-01 10:00", "end": "2026-10-01 14:00"}}})
	g, _ := s.Model().Table("GROUP").Get(theo)
	answer := func(now time.Time, column string) error {
		_, err := Write(context.Background(), s, access.Actor{Email: "test@example.org"}, Env{Viewer: parent, Now: now}, Batch{Batch: []Edit{
			{Insert: "MEMBER", Row: map[string]any{"group": g[column], "person": parent, "member": "yes", "added_by": parent}},
		}})
		return err
	}
	end, _ := time.ParseInLocation("2006-01-02 15:04", "2026-10-01 14:00", School)
	if err := answer(end.Add(-time.Minute), "rsvp_yes"); err != nil {
		t.Fatalf("a guest can't answer a minute before the end: %v", err)
	}
	if err := answer(end, "rsvp_no"); err == nil {
		t.Error("a guest changed their answer at the end of the event")
	}
	if got := s.Model().answerOf(g, parent); got != "yes" {
		t.Errorf("the answer reads %q after a refused change", got)
	}
	_, err := Write(context.Background(), s, access.Actor{Email: "test@example.org"}, Env{Viewer: parent, Now: end.Add(time.Hour)}, Batch{Batch: []Edit{{Delete: func() string {
		row, _ := s.Model().Table("MEMBER").Find(g["rsvp_yes"], parent)
		return row["id"]
	}()}}})
	if err == nil {
		t.Error("a guest took back their answer after the event")
	}
}

func TestVisitorsCannotAnswerAPassedEventToTheMinute(t *testing.T) {
	h := newVisitorHarness(t)
	soon := time.Now().In(School).Add(time.Hour)
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"start": soon.Add(-3 * time.Hour).Format("2006-01-02 15:04"), "end": soon.Format("2006-01-02 15:04")}}})
	if rec := h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"}); rec.Code != http.StatusOK {
		t.Fatalf("an event ending in an hour takes an answer: %d %s", rec.Code, rec.Body)
	}
	past := time.Now().In(School).Add(-time.Minute)
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"end": past.Format("2006-01-02 15:04")}}})
	if rec := h.post(map[string]any{"name": "Pat Lee", "email": "pat@example.com", "answer": "yes"}); rec.Code != http.StatusForbidden {
		t.Errorf("an event that ended a minute ago takes an answer: %d", rec.Code)
	}
}

func TestAPassedEventStillLetsSomeoneHideItAfterAnswering(t *testing.T) {
	s := sample(t)
	ids := apply(t, s, []Edit{
		{Insert: "GROUP", As: "event", Row: map[string]any{"kind": "event", "parent": "grp00000000060", "name": "Old Party", "slug": "old-party", "status": "open", "start": "2026-10-01 10:00", "end": "2026-10-01 14:00", "added_by": parent}},
		{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Old Party Managers", "status": "open", "added_by": parent}},
		{Set: "@hosts", Cells: map[string]any{"managed_by": "@hosts"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": parent, "member": "yes"}},
		{Set: "@event", Cells: map[string]any{"managed_by": "@hosts"}},
	})
	g, _ := s.Model().Table("GROUP").Get(ids[0])
	apply(t, s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": g["rsvp_yes"], "person": parent, "member": "yes", "added_by": parent}}})
	after, _ := time.ParseInLocation("2006-01-02 15:04", "2026-10-02 09:00", School)
	_, err := Write(context.Background(), s, access.Actor{Email: "test@example.org"}, Env{Viewer: parent, Now: after}, Batch{Batch: []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": g["hidden_for"], "person": parent, "member": "yes", "added_by": parent}},
	}})
	if err != nil {
		t.Fatalf("a guest can't hide a past event they answered: %v", err)
	}
	if got := s.Model().answerOf(g, parent); got != "yes" {
		t.Errorf("hiding changed the answer to %q", got)
	}
}

func TestAGuestBroughtToAPassedEventCannotBeTakenBackFromTheEmailPage(t *testing.T) {
	h := newInviteHarness(t)
	h.setup(nil)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{
		"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}},
	}); rec.Code != http.StatusOK {
		t.Fatalf("invite an outside guest: %d %s", rec.Code, rec.Body)
	}
	coach := h.s.Model().personAt("coach@example.net")
	token := h.copyOf(coach)["token"]
	if rec := h.do("", http.MethodPost, "/open/ext/"+token+"/guest", map[string]string{"name": "Assistant Kim", "email": "kim@example.net"}); rec.Code != http.StatusNoContent {
		t.Fatalf("bring a guest from the outside page: %d %s", rec.Code, rec.Body)
	}
	kim := h.s.Model().personAt("kim@example.net")
	apply(t, h.s, []Edit{{Set: h.event, Cells: map[string]any{"start": "2020-01-01 10:00", "end": "2020-01-01 12:00"}}})
	if rec := h.do("", http.MethodDelete, "/open/ext/"+token+"/guest", map[string]string{"key": kim}); rec.Code != http.StatusForbidden {
		t.Errorf("taking back a guest after the event answers %d %s", rec.Code, rec.Body)
	}
	if !h.s.Model().onList(h.group(), kim) {
		t.Error("the guest came off the list of a past event")
	}
}
