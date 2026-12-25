package db

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/testkit/mailtest"
)

func TestASignUpMailsTheVolunteerTheirChairsAndWhoeverIsNotified(t *testing.T) {
	const year, night, superAdmins = "grp00000000510", "grp00000000512", "grp00000000005"
	s := sample(t)
	decor := apply(t, s, []Edit{
		{Set: year, Cells: map[string]any{"notify": superAdmins}},
		{Insert: "GROUP", Row: map[string]any{"parent": night, "kind": "activity", "status": "open", "name": "Decor", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "members", "replying": "members", "join": "others"}},
	})[1]
	sender := mailtest.NewRecorder(mailtest.From)
	NewMembershipMailer(s, MembershipMailConfig{Sender: sender.Mailgun, Origin: func(app string) string { return "https://" + app + ".test" }})
	write := func(env Env, edits ...Edit) []string {
		t.Helper()
		ids, err := Write(context.Background(), s, access.Actor{Email: "juni.ashdown@example.org"}, env, Batch{Batch: edits})
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}

	write(Env{Viewer: staff, Mode: "import", Now: testNow}, Edit{Insert: "MEMBER", Row: map[string]any{"group": decor, "person": staff, "member": "yes"}})
	joined := write(Env{Viewer: student, Now: testNow}, Edit{Insert: "MEMBER", Row: map[string]any{"group": decor, "person": student, "member": "yes", "added_by": student, "note": "I can bring tape"}})

	messages := sender.Wait(t, 3)
	subjects := []string{}
	for _, m := range messages {
		subjects = append(subjects, m.Subject)
	}
	slices.Sort(subjects)
	if want := []string{"Calendar invite: Decor", "New sign-up: Juni Ashdown for Decor", "Thanks for volunteering for Decor"}; !slices.Equal(subjects, want) {
		t.Fatalf("a sign-up sent %q, want %q", subjects, want)
	}
	for _, m := range messages {
		switch m.Subject {
		case "Thanks for volunteering for Decor":
			if !slices.Contains(m.To, "rowan.ashdown@example.org") || !strings.Contains(m.Text, "I can bring tape") || !strings.Contains(m.Text, "Event co-chairs: Rowan Ashdown") {
				t.Errorf("the thank-you goes to %q and says:\n%s", m.To, m.Text)
			}
		case "Calendar invite: Decor":
			if len(m.Attachments) != 1 || !strings.Contains(string(m.Attachments[0].Content), "METHOD:REQUEST") {
				t.Errorf("the calendar invite carries %d attachments", len(m.Attachments))
			}
		case "New sign-up: Juni Ashdown for Decor":
			if len(m.To) != 1 || m.To[0] != "maya.lindqvist@example.org" {
				t.Errorf("the notice goes to %q, want the year's notify group", m.To)
			}
		}
	}

	write(Env{Viewer: student, Now: testNow}, Edit{Delete: joined[0]})
	removed := sender.Wait(t, 4)[3]
	if removed.Subject != "Removed: Decor" || len(removed.Attachments) != 1 || !strings.Contains(string(removed.Attachments[0].Content), "METHOD:CANCEL") {
		t.Errorf("removing a sign-up sent %q with %d attachments", removed.Subject, len(removed.Attachments))
	}
	if got := len(sender.Messages()); got != 4 {
		t.Errorf("sent %d messages, want 4: the import's sign-up sends none", got)
	}

	write(Env{Viewer: parent, Now: testNow},
		Edit{Insert: "GROUP", As: "l", Row: map[string]any{"parent": decor, "kind": "group", "status": "open", "name": "Decor Leads", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "none", "replying": "none", "added_by": parent}},
		Edit{Set: decor, Cells: map[string]any{"leads": "@l"}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": "@l", "person": staff, "member": "yes"}},
	)
	cochair := sender.Wait(t, 5)[4]
	if cochair.Subject != "You're a co-chair of Decor" || len(cochair.To) != 1 || cochair.To[0] != "maya.lindqvist@example.org" || !slices.Contains(cochair.CC, "rowan.ashdown@example.org") {
		t.Errorf("making someone a co-chair sent %q to %q, copying %q", cochair.Subject, cochair.To, cochair.CC)
	}

	recorded := func() int {
		n := 0
		for _, m := range s.Model().Table("MESSAGE").All() {
			if m["group"] == decor && m["direction"] == "out" {
				n++
			}
		}
		return n
	}
	deadline := time.Now().Add(5 * time.Second)
	for recorded() < 5 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := recorded(); got != 5 {
		t.Errorf("recorded %d messages, want 5", got)
	}
}

func TestHidingAnActivityMailsNobody(t *testing.T) {
	const year, night, superAdmins = "grp00000000510", "grp00000000512", "grp00000000005"
	s := sample(t)
	decor := apply(t, s, []Edit{
		{Set: year, Cells: map[string]any{"notify": superAdmins}},
		{Insert: "GROUP", Row: map[string]any{"parent": night, "kind": "activity", "status": "open", "name": "Decor", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "members", "replying": "members", "join": "others"}},
	})[1]
	hidden, _ := s.Model().Table("GROUP").Get(decor)
	sender := mailtest.NewRecorder(mailtest.From)
	NewMembershipMailer(s, MembershipMailConfig{Sender: sender.Mailgun, Origin: func(app string) string { return "https://" + app + ".test" }})
	if _, err := Write(context.Background(), s, access.Actor{Email: "juni.ashdown@example.org"}, Env{Viewer: student, Now: testNow}, Batch{Batch: []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": hidden["hidden_for"], "person": student, "member": "yes", "added_by": student}},
	}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := sender.Messages(); len(got) != 0 {
		t.Errorf("hiding an activity sent %v", got)
	}
}

func TestAnsweringAnActivitysInvitationMailsNobody(t *testing.T) {
	const year, night, superAdmins = "grp00000000510", "grp00000000512", "grp00000000005"
	s := sample(t)
	decor := apply(t, s, []Edit{
		{Set: year, Cells: map[string]any{"notify": superAdmins}},
		{Insert: "GROUP", Row: map[string]any{"parent": night, "kind": "activity", "status": "open", "name": "Decor", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "members", "replying": "members", "join": "others"}},
	})[1]
	g, _ := s.Model().Table("GROUP").Get(decor)
	apply(t, s, answerGroupEdits(g))
	g, _ = s.Model().Table("GROUP").Get(decor)
	sender := mailtest.NewRecorder(mailtest.From)
	mm := &MembershipMailer{s: s, config: MembershipMailConfig{Sender: sender.Mailgun, Origin: testOrigin}}
	for _, column := range []string{"rsvp_yes", "rsvp_no"} {
		mm.mail(context.Background(), placeChange{what: placeJoined, group: g[column], person: student, actor: student})
	}
	if got := sender.Messages(); len(got) != 0 {
		t.Errorf("answering an activity's invitation sent %v", got)
	}
	mm.mail(context.Background(), placeChange{what: placeJoined, group: decor, person: student, actor: student})
	if got := len(sender.Messages()); got != 3 {
		t.Errorf("signing up sent %d messages, want the thanks, its calendar invite and the notice", got)
	}
}

func TestAnOfferToCoChairNotifiesAndThanksNobody(t *testing.T) {
	const year, night, superAdmins = "grp00000000510", "grp00000000512", "grp00000000005"
	s := sample(t)
	decor := apply(t, s, []Edit{
		{Set: year, Cells: map[string]any{"notify": superAdmins}},
		{Insert: "GROUP", As: "decor", Row: map[string]any{"parent": night, "kind": "activity", "status": "open", "name": "Decor", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "members", "replying": "members", "join": "others"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@decor", "person": student, "member": "yes"}},
	})[1]
	sender := mailtest.NewRecorder(mailtest.From)
	NewMembershipMailer(s, MembershipMailConfig{Sender: sender.Mailgun, Origin: func(app string) string { return "https://" + app + ".test" }})
	write := func(viewer string, edits ...Edit) []string {
		t.Helper()
		ids, err := Write(context.Background(), s, access.Actor{Email: "juni.ashdown@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: edits})
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	opened := write(parent,
		Edit{Insert: "GROUP", As: "o", Row: map[string]any{"parent": decor, "kind": "group", "status": "open", "name": "Decor Co-Chair Offers", "visible_to": "grp00000000004", "posting": "none", "replying": "none", "join": "direct", "eligible": decor, "added_by": parent}},
		Edit{Set: decor, Cells: map[string]any{"chair_offers": "@o"}},
	)
	write(student, Edit{Insert: "MEMBER", Row: map[string]any{"group": opened[0], "person": student, "member": "yes", "added_by": student}})
	notice := sender.Wait(t, 1)[0]
	if notice.Subject != "Offer to co-chair: Juni Ashdown for Decor" || len(notice.To) != 1 || notice.To[0] != "maya.lindqvist@example.org" {
		t.Errorf("an offer sent %q to %q", notice.Subject, notice.To)
	}
	time.Sleep(100 * time.Millisecond)
	if got := len(sender.Messages()); got != 1 {
		t.Errorf("an offer sent %d messages, want the notice alone", got)
	}
	if want := "Its co-chairs can make them one."; !strings.Contains(notice.Text, want) {
		t.Errorf("an offer's notice doesn't say %q:\n%s", want, notice.Text)
	}
	bare := apply(t, s, []Edit{
		{Insert: "GROUP", As: "bare", Row: map[string]any{"parent": year, "kind": "activity", "status": "open", "name": "Carnival", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "members", "replying": "members", "join": "others"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@bare", "person": student, "member": "yes"}},
		{Insert: "GROUP", As: "o", Row: map[string]any{"parent": "@bare", "kind": "group", "status": "open", "name": "Carnival Co-Chair Offers", "visible_to": "grp00000000004", "posting": "none", "replying": "none", "join": "direct", "eligible": "@bare", "added_by": parent}},
		{Set: "@bare", Cells: map[string]any{"chair_offers": "@o"}},
	})
	sent := len(sender.Messages())
	write(student, Edit{Insert: "MEMBER", Row: map[string]any{"group": bare[2], "person": student, "member": "yes", "added_by": student}})
	notice = sender.Wait(t, sent+1)[sent]
	if want := "It has no co-chairs yet, so an HCA-Team admin needs to make them one."; !strings.Contains(notice.Text, want) {
		t.Errorf("an offer to an activity with no co-chairs doesn't say %q:\n%s", want, notice.Text)
	}
}

func TestMailNamesNoBillingOnAFreePartyNorCoChairsWhereThereAreNone(t *testing.T) {
	s := sample(t)
	made := apply(t, s, []Edit{
		{Set: tacoNight, Cells: map[string]any{"price": ""}},
		{Insert: "GROUP", Row: map[string]any{"parent": "grp00000000510", "kind": "activity", "status": "open", "name": "Pi Day", "visible_to": "grp00000000004", "members_visible_to": "grp00000000004", "posting": "members", "replying": "members", "join": "others"}},
	})
	party, _ := s.Model().Table("GROUP").Get(tacoNight)
	bare, _ := s.Model().Table("GROUP").Get(made[1])
	sender := mailtest.NewRecorder(mailtest.From)
	mm := &MembershipMailer{s: s, config: MembershipMailConfig{Sender: sender.Mailgun, Celebrate: sender.Mailgun, Origin: testOrigin}}
	place := placeChange{what: placeJoined, person: student, actor: parent}
	wait := placeChange{what: placeJoined, person: parent, actor: parent}
	mm.tickets(t.Context(), s.Model(), party, []placeChange{place})
	mm.waiting(t.Context(), s.Model(), party, []placeChange{wait})
	mm.thank(t.Context(), s.Model(), bare, place)
	mm.leads(t.Context(), s.Model(), bare, placeChange{what: placeJoined, person: staff, actor: parent})
	got := sender.Messages()
	for _, m := range got {
		for _, untrue := range []string{"billed", "no charge", "gift", "The co-chairs are copied here", "other co-chairs"} {
			if strings.Contains(m.Text, untrue) {
				t.Errorf("%s says %q:\n%s", m.Subject, untrue, m.Text)
			}
		}
	}
	if len(got) == 0 || !strings.Contains(got[0].Text, "Rowan Ashdown added you.") {
		t.Errorf("a free ticket's mail doesn't say who took it: %v", got)
	}

	apply(t, s, []Edit{{Set: tacoNight, Cells: map[string]any{"price": "40"}}})
	party, _ = s.Model().Table("GROUP").Get(tacoNight)
	before := len(got)
	mm.tickets(t.Context(), s.Model(), party, []placeChange{place})
	mm.waiting(t.Context(), s.Model(), party, []placeChange{wait})
	priced := ""
	for _, m := range sender.Messages()[before:] {
		priced += m.Text
	}
	for _, want := range []string{"a gift from the hosts", "Nothing is billed unless a place opens up."} {
		if !strings.Contains(priced, want) {
			t.Errorf("a priced party's mail doesn't say %q:\n%s", want, priced)
		}
	}
}

func TestTicketMailSaysWhoAddedThePlaces(t *testing.T) {
	s := sample(t)
	bill := func(holder string) Edit {
		return Edit{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": holder, "group": tacoNight, "amount": "40", "added": "2026-10-15 09:00"}}
	}
	guest := apply(t, s, []Edit{bill(parent), bill(student), {Insert: "PERSON", Row: map[string]any{"source": "guest", "name_long_override": "Wendell Finch"}}})[2]
	party, _ := s.Model().Table("GROUP").Get(tacoNight)
	place := func(person, actor string) placeChange {
		return placeChange{what: placeJoined, person: person, actor: actor}
	}
	free := placeChange{what: placeJoined, person: guest, actor: staff, bringer: parent, note: "Free ticket from the hosts"}
	unreachable, housemate := free, free
	unreachable.bringer = student
	housemate.actor = student
	for _, c := range []struct {
		name         string
		changes      []placeChange
		to           string
		says, untrue []string
	}{
		{"a host's billed ticket", []placeChange{place(parent, staff)}, "rowan.ashdown@example.org", []string{"Maya Lindqvist added you. The hosts are copied here"}, []string{"for your family"}},
		{"a host's billed tickets", []placeChange{place(parent, staff), place(student, staff)}, "rowan.ashdown@example.org", []string{"Maya Lindqvist added them."}, []string{"for your family"}},
		{"a family's own tickets", []placeChange{place(parent, student), place(student, student)}, "rowan.ashdown@example.org", []string{"Juni Ashdown took them for your family."}, nil},
		{"a free ticket for a family's guest", []placeChange{free}, "rowan.ashdown@example.org", []string{"Hi Rowan - Wendell Finch has a ticket to Taco Night. Maya Lindqvist added it at no charge", "Note from Maya Lindqvist: Free ticket"}, []string{"Your note", "you have a ticket", "You're going"}},
		{"a free ticket for the guest of someone with no address", []placeChange{unreachable}, "maya.lindqvist@example.org", []string{"Hi Maya - Wendell Finch has a ticket"}, nil},
		{"a free ticket for a housemate's guest", []placeChange{housemate}, "rowan.ashdown@example.org", []string{"Hi Rowan - Wendell Finch has a ticket"}, nil},
		{"the host's own free ticket", []placeChange{place(staff, staff)}, "maya.lindqvist@example.org", []string{"you have a ticket to Taco Night."}, []string{"added you", "The hosts are copied here"}},
	} {
		sender := mailtest.NewRecorder(mailtest.From)
		mm := &MembershipMailer{s: s, config: MembershipMailConfig{Sender: sender.Mailgun, Celebrate: sender.Mailgun, Origin: testOrigin}}
		mm.tickets(t.Context(), s.Model(), party, c.changes)
		got := sender.Messages()
		if len(got) == 0 || !slices.Contains(got[0].To, c.to) {
			t.Errorf("%s doesn't mail %s: %v", c.name, c.to, got)
			continue
		}
		for _, want := range c.says {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%s doesn't say %q:\n%s", c.name, want, got[0].Text)
			}
		}
		for _, untrue := range c.untrue {
			if strings.Contains(got[0].Text, untrue) {
				t.Errorf("%s says %q:\n%s", c.name, untrue, got[0].Text)
			}
		}
	}
}

func TestMailSaysWhenAsThePagesDo(t *testing.T) {
	s := sample(t)
	party, _ := s.Model().Table("GROUP").Get(tacoNight)
	event := map[string]any{"parent": "grp00000000510", "kind": "activity", "status": "open", "name": "Book Fair", "start": "2027-03-30 08:00", "end": "2027-04-02 15:15"}
	ids := apply(t, s, []Edit{
		{Insert: "GROUP", As: "fair", Row: event},
		{Insert: "GROUP", Row: map[string]any{"parent": "@fair", "kind": "activity", "status": "open", "name": "Cashier"}},
		{Insert: "GROUP", Row: map[string]any{"parent": "@fair", "kind": "activity", "status": "open", "name": "Setup", "timing": "The week before"}},
		{Insert: "GROUP", Row: map[string]any{"parent": "grp00000000510", "kind": "activity", "status": "open", "name": "Talent Show", "start": "2027-01-30 18:00"}},
	})
	mm := &MembershipMailer{s: s, config: MembershipMailConfig{Origin: testOrigin}}
	const days = "Tuesday, March 30 – Friday, April 2 · Tue 8:00 AM – Fri 3:15 PM"
	for i, want := range []string{days, days, "The week before", "Saturday, January 30 · 6:00 PM"} {
		g, _ := s.Model().Table("GROUP").Get(ids[i])
		if got := mm.letter(s.Model(), g).When; got != want {
			t.Errorf("mail about %s says %q, want %q", g["name"], got, want)
		}
	}

	sender := mailtest.NewRecorder(mailtest.From)
	mm.config.Sender = sender.Mailgun
	setup, _ := s.Model().Table("GROUP").Get(ids[2])
	mm.thank(t.Context(), s.Model(), setup, placeChange{what: placeJoined, person: student, actor: student})
	for i, want := range []string{"When: The week before", "When: " + days} {
		if m := sender.Wait(t, 2)[i]; !strings.Contains(m.Text, want) {
			t.Errorf("%s doesn't say %q:\n%s", m.Subject, want, m.Text)
		}
	}
	apply(t, s, []Edit{{Set: ids[0], Cells: map[string]any{"end": "2027-04-02"}}})
	fair, _ := s.Model().Table("GROUP").Get(ids[0])
	mm.thank(t.Context(), s.Model(), fair, placeChange{what: placeJoined, person: student, actor: student})
	invite := sender.Wait(t, 4)[3]
	if ics := string(invite.Attachments[0].Content); !strings.Contains(invite.Text, "When: Tuesday, March 30 – Friday, April 2 · Tue 8:00 AM") || !strings.Contains(ics, "DTEND:20270403T070000Z") {
		t.Errorf("an end day with no time says\n%s\nand adds\n%s", invite.Text, ics)
	}
	if got := mm.partyLetter(s.Model(), party).When; got != whenText(party) {
		t.Errorf("mail about a party says %q, want %q", got, whenText(party))
	}
}
