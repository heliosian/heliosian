package db

import (
	"context"
	"errors"
	"maps"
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
	for _, kind := range []string{"event", "party", "activity"} {
		apply(t, h.s, []Edit{{Set: h.event, Cells: map[string]any{"kind": kind}}})
		if rec := h.do("", http.MethodPost, "/open/ext/"+token, map[string]string{"answer": "yes"}); rec.Code != http.StatusForbidden {
			t.Errorf("answering a past %s from outside: %d %s", kind, rec.Code, rec.Body)
		}
	}
}

func TestAPartyThatIsOverSellsAndTakesNobody(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, School)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		name       string
		start, end string
		now        time.Time
		over       bool
	}{
		{"a minute before the end", "2027-03-06 18:00", "2027-03-06 21:00", at("2027-03-06 20:59"), false},
		{"the minute it ends", "2027-03-06 18:00", "2027-03-06 21:00", at("2027-03-06 21:00"), true},
		{"the minute it ends, asked in UTC", "2027-03-06 18:00", "2027-03-06 21:00", at("2027-03-06 21:00").UTC(), true},
		{"a minute before a start with no end", "2027-03-06 18:00", "", at("2027-03-06 17:59"), false},
		{"the minute it starts with no end", "2027-03-06 18:00", "", at("2027-03-06 18:00"), true},
		{"a whole day, that evening", "2027-03-06", "", at("2027-03-06 23:59"), false},
		{"a whole day, the next midnight", "2027-03-06", "", at("2027-03-07 00:00"), true},
		{"no time at all", "", "", at("2030-01-01 00:00"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup := func(price any) (*Store, string) {
				s, _ := celebrateSample(t)
				waitlist := apply(t, s, []Edit{
					{Insert: "GROUP", As: "w", Row: map[string]any{"kind": "group", "parent": tacoNight, "name": "Taco Night Waitlist", "status": "open", "listed": true, "join": "direct", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004"}},
					{Set: tacoNight, Cells: map[string]any{"waitlist": "@w", "price": price, "start": c.start, "end": c.end}},
				})[0]
				return s, waitlist
			}
			check := func(what string, err error) {
				t.Helper()
				if (err != nil) != c.over || (c.over && !errors.Is(err, errPartyOver)) {
					t.Errorf("%s: %v", what, err)
				}
			}
			write := func(s *Store, edits ...Edit) error {
				_, err := Write(t.Context(), s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: c.now}, Batch{Batch: edits})
				return err
			}
			place := func(group, person string) Edit {
				return Edit{Insert: "MEMBER", Row: map[string]any{"group": group, "person": person, "member": "yes", "added_by": parent}}
			}
			payment := Edit{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": avery, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00"}}

			s, waitlist := setup("40")
			payments, members := s.Model().Table("PAYMENT").Len(), s.Model().Table("MEMBER").Len()
			check("paying for a place", write(s, payment, place(tacoNight, avery)))
			if m := s.Model(); c.over && (m.Table("PAYMENT").Len() != payments || m.Table("MEMBER").Len() != members) {
				t.Error("a refused purchase left a payment or a ticket")
			}
			check("joining the waitlist", write(s, place(waitlist, student)))

			s, _ = setup("40")
			check("a payment alone", write(s, payment))

			s, _ = setup("40")
			apply(t, s, []Edit{payment})
			check("a place already billed", write(s, place(tacoNight, avery)))

			s, _ = setup("")
			check("joining a free party", write(s, place(tacoNight, avery)))

			s, _ = setup("")
			own, _ := s.Model().Table("MEMBER").Find(tacoNight, parent)
			apply(t, s, []Edit{{Set: own["id"], Cells: map[string]any{"member": "cancelled"}}})
			check("taking back a place given up", write(s, Edit{Set: own["id"], Cells: map[string]any{"member": "yes"}}))

			s, _ = setup("40")
			people := s.Model().Table("PERSON").Len()
			p := &PartyPages{s: s, limits: newVisitorLimits(visitorPerAddress), payKey: testPayKey}
			taken, err := p.takeTickets(t.Context(), visitorOrder{Party: tacoNight, Name: "Sam Rivera", People: []string{"Sam Rivera"}}, "sam@example.com", c.now)
			check("buying signed out", err)
			if (taken.Pay == "") != c.over || (s.Model().Table("PERSON").Len() == people) != c.over {
				t.Errorf("a signed-out order answers %+v and leaves %d people of %d", taken, s.Model().Table("PERSON").Len(), people)
			}
		})
	}
}

func TestAWaitlistMovedFromUnderItsPartyClosesWithIt(t *testing.T) {
	end, _ := time.ParseInLocation("2006-01-02 15:04", "2027-03-06 21:00", School)
	for name, parentOf := range map[string]string{"under a group of its own": "@elsewhere", "under nothing": "", "under its celebration": celebration} {
		t.Run(name, func(t *testing.T) {
			s, _ := celebrateSample(t)
			waitlist := apply(t, s, []Edit{
				{Insert: "GROUP", As: "w", Row: map[string]any{"kind": "group", "parent": tacoNight, "name": "Taco Night Waitlist", "status": "open", "listed": true, "join": "direct", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004"}},
				{Insert: "GROUP", As: "elsewhere", Row: map[string]any{"kind": "group", "name": "Elsewhere", "status": "open"}},
				{Set: tacoNight, Cells: map[string]any{"waitlist": "@w"}},
				{Set: "@w", Cells: map[string]any{"parent": parentOf}},
			})[0]
			join := func(person string, now time.Time) error {
				_, err := Write(t.Context(), s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: now}, Batch{Batch: []Edit{
					{Insert: "MEMBER", Row: map[string]any{"group": waitlist, "person": person, "member": "yes", "added_by": parent}},
				}})
				return err
			}
			if err := join(avery, end.Add(-time.Minute)); err != nil {
				t.Errorf("nobody can wait a minute before the end: %v", err)
			}
			if err := join(student, end); !errors.Is(err, errPartyOver) {
				t.Errorf("someone joins the waitlist of a party that is over: %v", err)
			}
		})
	}
}

func TestASharedWaitlistStaysOpenWhileOneOfItsPartiesSells(t *testing.T) {
	for _, c := range []struct {
		name  string
		other map[string]any
		at    string
		open  bool
	}{
		{"an old party still names an active party's waitlist", map[string]any{"start": "2026-03-07 18:00", "status": "open"}, "2027-03-06 20:59", true},
		{"both parties are over", map[string]any{"start": "2026-03-07 18:00", "status": "open"}, "2027-03-06 21:00", false},
		{"only a closed party is still to come", map[string]any{"start": "2027-06-01 18:00", "status": "closed"}, "2027-03-06 21:00", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := celebrateSample(t)
			row := map[string]any{"kind": "party", "parent": celebration, "name": "Dumpling Night", "listed": true, "waitlist": "@w", "join": "direct", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004"}
			maps.Copy(row, c.other)
			waitlist := apply(t, s, []Edit{
				{Insert: "GROUP", As: "w", Row: map[string]any{"kind": "group", "parent": tacoNight, "name": "Taco Night Waitlist", "status": "open", "listed": true, "join": "direct", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004"}},
				{Set: tacoNight, Cells: map[string]any{"waitlist": "@w"}},
				{Insert: "GROUP", Row: row},
			})[0]
			now, _ := time.ParseInLocation("2006-01-02 15:04", c.at, School)
			_, joined := Write(t.Context(), s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: now}, Batch{Batch: []Edit{
				{Insert: "MEMBER", Row: map[string]any{"group": waitlist, "person": avery, "member": "yes", "added_by": parent}},
			}})
			_, guest := Write(t.Context(), s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: now}, Batch{Batch: []Edit{
				{Insert: "PERSON", As: "g", Row: map[string]any{"source": "guest"}},
				{Insert: "MEMBER", Row: map[string]any{"group": waitlist, "person": "@g", "member": "yes", "added_by": parent, "guest_of": parent}},
			}})
			for what, err := range map[string]error{"joining": joined, "asking for a guest": guest} {
				if (err == nil) != c.open || (!c.open && !errors.Is(err, errPartyOver)) {
					t.Errorf("%s: %v", what, err)
				}
			}
		})
	}
}

func TestOnlyThePartysEndIsSaidToHaveStoppedAPurchase(t *testing.T) {
	const tobin = "per00000020019"
	before, _ := time.ParseInLocation("2006-01-02 15:04", "2027-03-06 20:59", School)
	after := before.Add(time.Minute)
	pay := func(viewer, amount string) Edit {
		return Edit{Insert: "PAYMENT", Row: map[string]any{"person": viewer, "for": avery, "group": tacoNight, "amount": amount, "added": "2026-10-15 09:00"}}
	}
	for _, c := range []struct {
		name   string
		setup  []Edit
		viewer string
		now    time.Time
		edit   Edit
		over   bool
	}{
		{"over and otherwise fine", nil, parent, after, pay(parent, "40"), true},
		{"the wrong price before the end", nil, parent, before, pay(parent, "1"), false},
		{"the wrong price after the end", nil, parent, after, pay(parent, "1"), false},
		{"a student after the end", nil, tobin, after, pay(tobin, "40"), false},
		{"sales closed before the end", []Edit{{Set: celebration, Cells: map[string]any{"sales_closed": true}}}, parent, before, pay(parent, "40"), false},
		{"sales closed after the end", []Edit{{Set: celebration, Cells: map[string]any{"sales_closed": true}}}, parent, after, pay(parent, "40"), false},
		{"an unpaid place after the end", nil, parent, after, Edit{Insert: "MEMBER", Row: map[string]any{"group": tacoNight, "person": avery, "member": "yes", "added_by": parent}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := celebrateSample(t)
			if c.setup != nil {
				apply(t, s, c.setup)
			}
			payments := s.Model().Table("PAYMENT").Len()
			_, err := Write(t.Context(), s, access.Actor{Email: rowan}, Env{Viewer: c.viewer, Now: c.now}, Batch{Batch: []Edit{c.edit}})
			if !forbidden(err) || errors.Is(err, errPartyOver) != c.over {
				t.Errorf("refused as %v", err)
			}
			if s.Model().Table("PAYMENT").Len() != payments {
				t.Error("a refused purchase left a payment")
			}
		})
	}
}

func TestAPartysHostsStillAddSomeoneOnceItIsOver(t *testing.T) {
	s, _ := celebrateSample(t)
	after, _ := time.ParseInLocation("2006-01-02 15:04", "2027-03-07 09:00", School)
	_, err := Write(t.Context(), s, access.Actor{Email: maya}, Env{Viewer: staff, Now: after}, Batch{Batch: []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": tacoNight, "person": avery, "member": "yes", "added_by": staff}},
	}})
	if err != nil {
		t.Errorf("a host can't record who came: %v", err)
	}
}
