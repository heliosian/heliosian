package db

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/data"
	"heliosian/internal/store"
	"heliosian/internal/testkit/mailtest"
)

func TestInvitationHoursShowOnlyScheduledTimes(t *testing.T) {
	for _, tc := range []struct{ end, day, want string }{
		{"", "Saturday, January 30, 2027", "6:00 PM"},
		{"2027-01-30 18:00", "Saturday, January 30, 2027", "6:00 PM"},
		{"2027-01-30 20:00", "Saturday, January 30, 2027", "6:00 PM – 8:00 PM"},
		{"2027-02-06 09:00", "Saturday, January 30 – Saturday, February 6, 2027", "Sat 6:00 PM – Sat 9:00 AM"},
	} {
		day, hours := dayAndHours(store.Row{"start": "2027-01-30 18:00", "end": tc.end})
		if day != tc.day || hours != tc.want {
			t.Errorf("end %q: got %q at %q, want %q at %q", tc.end, day, hours, tc.day, tc.want)
		}
	}
}

func TestThemedInvitationsShowTheLastDay(t *testing.T) {
	card, err := cardDesign(sample(t).Model(), look{theme: plainTheme})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ start, end, day, hours string }{
		{"2027-01-30 18:00", "2027-02-06 09:00", "Saturday, January 30, 2027 – Saturday, February 6, 2027", "Sat 6:00 PM – Sat 9:00 AM"},
		{"2027-01-30", "2027-02-01", "Saturday, January 30, 2027 – Monday, February 1, 2027", ""},
		{"2027-01-30 23:00", "", "Saturday, January 30, 2027", "11:00 PM"},
		{"2027-03-30 08:00", "2027-04-02", "Tuesday, March 30, 2027 – Friday, April 2, 2027", "Tue 8:00 AM"},
	} {
		if day, hours := themedDayAndHours(card, store.Row{"start": tc.start, "end": tc.end}); day != tc.day || hours != tc.hours {
			t.Errorf("%s to %q: got %q at %q, want %q at %q", tc.start, tc.end, day, hours, tc.day, tc.hours)
		}
	}
}

func queuedInvitations(t *testing.T, people ...string) (*Invitations, *data.Dir, *mailtest.Recorder, string) {
	t.Helper()
	dir := &data.Dir{Root: "../../sampledata"}
	s, err := NewStore(dir, dir, NewSearchIndex(), testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	ids := apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Movie Night", "status": "open", "start": time.Now().AddDate(0, 0, 30).Format("2006-01-02") + " 18:00", "visible_to": "grp00000000004"}}})
	group := ids[0]
	apply(t, s, invitationEdits(group, staff, "invitation", people, time.Now()))
	recorder := mailtest.NewRecorder(mailtest.From)
	iv := &Invitations{s: s, pics: newPictures(s), config: InvitationConfig{Sender: recorder.Mailgun, ReplyTo: whenReply, Origin: testOrigin}}
	return iv, dir, recorder, group
}

func TestInvitationWording(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		iv, _, _, group := queuedInvitations(t, parent)
		if hosted {
			apply(t, iv.s, []Edit{
				{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Movie Night Hosts", "status": "open"}},
				{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": staff, "member": "yes"}},
				{Set: group, Cells: map[string]any{"managed_by": "@hosts"}},
			})
		}
		m := iv.s.Model()
		g, _ := m.Table("GROUP").Get(group)
		for _, kind := range []string{"invitation", "update"} {
			t.Run(fmt.Sprintf("%s/hosted=%t", kind, hosted), func(t *testing.T) {
				msg, err := iv.invitation(m, g, kind, parent, "tok", "https://when.test/event", true)
				if err != nil {
					t.Fatal(err)
				}
				intro := "You're invited to"
				if kind == "update" {
					intro = "The details have been updated for"
				}
				for format, body := range map[string]string{"text": msg.Text, "html": html.UnescapeString(msg.HTML)} {
					if !strings.Contains(body, intro) || strings.Contains(body, m.nameOf(staff)+" sent ") || strings.Contains(body, m.nameOf(staff)+" has updated ") {
						t.Errorf("%s intro: %s", format, body)
					}
					if strings.Contains(body, "Hosted by ") != hosted {
						t.Errorf("%s hosted=%t: %s", format, hosted, body)
					}
					if hosted && !strings.Contains(body, "Hosted by "+m.nameOf(staff)) {
						t.Errorf("%s missing host name: %s", format, body)
					}
				}
			})
		}
	}
}

func TestAdminsAreToldWhetherANewEventIsOnTheCalendar(t *testing.T) {
	for want, cells := range map[string]map[string]any{
		"added Movie Night to the calendar.": {"listed": true},
		"added Movie Night for the people they share it with. It isn't on the calendar for everyone.": {"listed": false},
		"shared Movie Night, and it waits for an admin's approval before it goes on the calendar.":    {"listed": true, "status": "pending"},
	} {
		iv, _, recorder, group := queuedInvitations(t, parent)
		apply(t, iv.s, []Edit{{Set: "app00000000006", Cells: map[string]any{"admins": "grp00000000001"}}, {Set: group, Cells: cells}})
		m := iv.s.Model()
		g, _ := m.Table("GROUP").Get(group)
		iv.tellAdmins(context.Background(), m, g, parent)
		if sent := recorder.Wait(t, 1); !strings.Contains(sent[0].Text, want) {
			t.Errorf("with %v the admins read %q, want %q", cells, sent[0].Text, want)
		}
	}
}

func TestThemedInvitationsLinkToGather(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	if got := iv.linkFor(m, g, parent, "tok"); got != "https://when.test"+g["path"] {
		t.Errorf("plain event: got %s", got)
	}
	apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"theme": larpTheme}}})
	m = iv.s.Model()
	g, _ = m.Table("GROUP").Get(group)
	if got := iv.linkFor(m, g, parent, "tok"); got != "https://gather.test"+g["path"] {
		t.Errorf("themed event: got %s", got)
	}
	if got := iv.linkFor(m, g, guest, "tok"); got != "https://gather.test/ext/tok" {
		t.Errorf("themed event, outside guest: got %s", got)
	}
}

func TestCelebrationInvitationsSendFamiliesToCelebrate(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	ids := apply(t, iv.s, []Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "group", "name": "Plain group", "status": "open", "invitation": group}},
		{Set: group, Cells: map[string]any{"theme": larpTheme, "place": "The Picnic Lawn"}},
	})
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	if got := iv.guestLink(m, g, parent, "tok"); got != "https://gather.test"+g["path"] {
		t.Errorf("a plain group changed an invitation's link to %s", got)
	}
	if plain, _ := m.Table("GROUP").Get(ids[0]); plain["name"] != "Plain group" || plain["location"] != "" {
		t.Fatal("an event change copied details into a plain group")
	}
	apply(t, iv.s, []Edit{
		{Set: "grp00000000520", Cells: map[string]any{"invitation": group}},
	})
	m = iv.s.Model()
	g, _ = m.Table("GROUP").Get(group)
	if got := iv.guestLink(m, g, parent, "tok"); got != "https://celebrate.test/" {
		t.Errorf("family: got %s", got)
	}
	if got := iv.guestLink(m, g, guest, "tok"); got != "https://celebrate.test/ext/tok" {
		t.Errorf("outside guest: got %s", got)
	}
	if got := iv.linkFor(m, g, staff, ""); got != "https://gather.test"+g["path"] {
		t.Errorf("host notice: got %s", got)
	}
}

func TestThemedInvitationMailIsDrawnInItsDesign(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"theme": larpTheme, "hosted_by": "The Movie Crew", "invite_picture": "envelope"}}})
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	msg, err := iv.invitation(m, g, "invitation", parent, "tok", "https://gather.test"+g["path"], true)
	if err != nil {
		t.Fatal(err)
	}
	body := html.UnescapeString(msg.HTML)
	for _, want := range []string{"#7a1f1f", "Cinzel+Decorative", "Hosted by The Movie Crew", "Open your invitation", "Add to Google Calendar", "SENT WITH HELIOS GATHER", "https://gather.test/open/envelope/" + group + ".png"} {
		if !strings.Contains(body, want) {
			t.Errorf("themed mail lacks %q: %s", want, body)
		}
	}
	if !strings.Contains(msg.Text, "Hosted by The Movie Crew") {
		t.Errorf("text lacks the hosts' own words: %s", msg.Text)
	}
}

func TestInvitationMailLinksTheDescriptionsLinks(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"description": "Donations go to [Copper's Dream](https://www.coppersdream.org)."}}})
	for _, theme := range []string{"", larpTheme} {
		apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"theme": theme}}})
		m := iv.s.Model()
		g, _ := m.Table("GROUP").Get(group)
		msg, err := iv.invitation(m, g, "invitation", parent, "tok", "https://gather.test"+g["path"], true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(msg.HTML, `<a href="https://www.coppersdream.org" style="color:`) || !strings.Contains(msg.HTML, `>Copper&#39;s Dream</a>.`) {
			t.Errorf("theme %q html lacks the link: %s", theme, msg.HTML)
		}
		if !strings.Contains(msg.Text, "Donations go to Copper's Dream (https://www.coppersdream.org).") {
			t.Errorf("theme %q text lacks the link: %s", theme, msg.Text)
		}
	}
}

func TestAnInvitationNamesItsPlaceOverItsAddress(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"theme": larpTheme, "subtitle": "Save the date for Spring Celebration 2027", "place": "Palo Alto Elks Lodge", "location": "4249 El Camino Real, Palo Alto, CA 94306"}}})
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	msg, err := iv.invitation(m, g, "invitation", parent, "tok", "https://gather.test"+g["path"], true)
	if err != nil {
		t.Fatal(err)
	}
	body := html.UnescapeString(msg.HTML)
	for _, want := range []string{">Save the date for Spring Celebration 2027</p>", ">Palo Alto Elks Lodge</span><br>", ">4249 El Camino Real, Palo Alto, CA 94306</span>", "query=4249+El+Camino+Real%2C+Palo+Alto%2C+CA+94306"} {
		if !strings.Contains(body, want) {
			t.Errorf("the mail lacks %q: %s", want, body)
		}
	}
	if strings.Contains(msg.HTML, "&#39;") {
		t.Errorf("the mail's styles escape a quote, which mail readers drop the style at: %s", msg.HTML)
	}
	if !strings.Contains(msg.Text, "Save the date for Spring Celebration 2027\n") || !strings.Contains(msg.Text, "Palo Alto Elks Lodge, 4249 El Camino Real") {
		t.Errorf("the text lacks the place: %s", msg.Text)
	}
	if e, ok := iv.calendarEvent(m, g, parent, "tok", "https://gather.test"+g["path"]); !ok || e.Location != "Palo Alto Elks Lodge, 4249 El Camino Real, Palo Alto, CA 94306" {
		t.Errorf("the calendar invite's location is %q", e.Location)
	}
}

func TestTheHostsWordTheirInvitationMail(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	words := "Hi! We're throwing a little party and would love to have you."
	apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"theme": larpTheme, "invite_subject": "Come to Movie Night!", "invite_message": words, "card_picture": "cnt00000009201"}}})
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	for kind, subject := range map[string]string{"invitation": "Come to Movie Night!", "resend": "Reminder: Come to Movie Night!", "update": "[Movie Night] Updated: the details have changed"} {
		msg, err := iv.invitation(m, g, kind, parent, "tok", "https://gather.test"+g["path"], true)
		if err != nil {
			t.Fatal(err)
		}
		if msg.Subject != subject {
			t.Errorf("%s subject %q, want %q", kind, msg.Subject, subject)
		}
		body := html.UnescapeString(msg.HTML)
		if !strings.Contains(body, words) || !strings.HasPrefix(msg.Text, words) {
			t.Errorf("%s lacks the hosts' message: %s", kind, msg.Text)
		}
		if !strings.Contains(body, "https://gather.test/open/ext/tok/picture/card") || strings.Contains(body, "/open/envelope/") {
			t.Errorf("%s doesn't show the card picture: %s", kind, body)
		}
	}
}

func TestTheHostsPickTheInvitationMailsPicture(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	apply(t, iv.s, []Edit{
		{Insert: "GROUP", As: "hosts", Row: map[string]any{"kind": "group", "name": "Movie Night Hosts", "status": "open"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@hosts", "person": staff, "member": "yes"}},
		{Set: group, Cells: map[string]any{"theme": larpTheme, "managed_by": "@hosts"}},
	})
	pictures := func() []string {
		t.Helper()
		m := iv.s.Model()
		g, _ := m.Table("GROUP").Get(group)
		msg, err := iv.invitation(m, g, "invitation", parent, "tok", "https://gather.test"+g["path"], true)
		if err != nil {
			t.Fatal(err)
		}
		shown := []string{}
		for _, want := range []string{"/open/envelope/" + group, "/open/share/drawn/" + group, "/open/share/" + group} {
			if strings.Contains(msg.HTML, want+".png") {
				shown = append(shown, want)
			}
		}
		return shown
	}
	host := iv.s.Model().addressOf(staff)
	write := func(picture string) error {
		_, err := Write(t.Context(), iv.s, access.Actor{Email: host}, Env{Viewer: staff, Now: testNow}, Batch{Batch: []Edit{{Set: group, Cells: map[string]any{"invite_picture": picture}}}})
		return err
	}
	if got := pictures(); !slices.Equal(got, []string{"/open/share/drawn/" + group}) {
		t.Errorf("an invitation's mail shows %v before its hosts pick, not its card alone", got)
	}
	for picture, want := range map[string]string{"envelope": "/open/envelope/" + group, "share": "/open/share/" + group, "": "/open/share/drawn/" + group} {
		if err := write(picture); err != nil {
			t.Fatalf("the host can't pick %q for the mail: %v", picture, err)
		}
		if got := pictures(); !slices.Equal(got, []string{want}) {
			t.Errorf("an invitation's mail with %q picked shows %v, not %s alone", picture, got, want)
		}
		g, _ := iv.s.Model().Table("GROUP").Get(group)
		if got := iv.letter(g, "https://gather.test/g/x").Picture; got != "https://gather.test"+want+".png" {
			t.Errorf("a note about the invitation with %q picked shows %s, not %s", picture, got, want)
		}
	}
	if err := write("envelope share"); err == nil {
		t.Error("an invitation's mail took two pictures")
	}
}

func TestQueuedInvitationsPersistProgressInBatches(t *testing.T) {
	iv, dir, recorder, group := queuedInvitations(t)
	people := []string{}
	for _, person := range iv.s.Model().Table("PERSON").All() {
		if iv.s.Model().addressOf(person["id"]) != "" {
			people = append(people, person["id"])
		}
		if len(people) == inviteProgressBatch+1 {
			break
		}
	}
	if len(people) != inviteProgressBatch+1 {
		t.Fatal("not enough addressed people in the sample")
	}
	apply(t, iv.s, invitationEdits(group, staff, "invitation", people, time.Now()))
	copies := iv.s.Model().copiesOf(group)
	calls := 0
	recorder.BeforeSend = func(raw mailtest.Raw) error {
		calls++
		if calls != 2 && calls != inviteProgressBatch+1 {
			return nil
		}
		_, rows, err := dir.Table("datamail", "RECIPIENT")
		if err != nil {
			return err
		}
		persisted := 0
		for _, row := range rows {
			if copy, ok := copies[row["person"]]; ok && row["id"] == copy["id"] && row["sent"] != "" {
				persisted++
			}
		}
		want := 0
		if calls > inviteProgressBatch {
			want = inviteProgressBatch
		}
		if persisted != want {
			t.Errorf("before send %d, persisted %d copies; want %d", calls, persisted, want)
		}
		return nil
	}
	iv.sendQueued(context.Background())
	iv.sendQueued(context.Background())
	if len(recorder.Raws()) != inviteProgressBatch+1 {
		t.Fatalf("sent %d copies", len(recorder.Raws()))
	}
}

func TestQueuedInvitationsStopWhenTheEventCloses(t *testing.T) {
	for _, status := range []string{"closed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			iv, _, recorder, group := queuedInvitations(t, parent, staff)
			recorder.BeforeSend = func(raw mailtest.Raw) error {
				apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"status": status}}})
				return nil
			}
			iv.sendQueued(context.Background())
			if len(recorder.Raws()) != 1 {
				t.Errorf("sent %d copies after the first send closed the event", len(recorder.Raws()))
			}
			for _, copy := range iv.s.Model().copiesOf(group) {
				if copy["sent"] == "" && copy["failed"] == "" {
					t.Errorf("an unsent invitation remains queued after the event %s", status)
				}
			}
		})
	}
}

func TestACancelledEventStopsEveryQueuedMailThatAsks(t *testing.T) {
	for kind, sends := range map[string]bool{"invitation": false, "resend": false, "reminder": false, "update": true, "post": true} {
		t.Run(kind, func(t *testing.T) {
			iv, _, recorder, group := queuedInvitations(t, parent)
			if kind != "invitation" {
				iv.sendQueued(t.Context())
				apply(t, iv.s, invitationEdits(group, staff, kind, []string{parent}, time.Now()))
			}
			before := len(recorder.Raws())
			apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"status": "cancelled"}}})
			iv.sendQueued(t.Context())
			if sent := len(recorder.Raws()) > before; sent != sends {
				t.Errorf("sent after the event was cancelled: %t, want %t", sent, sends)
			}
		})
	}
}

func TestQueuedInvitationsRetryOnlyTheRefusedCopy(t *testing.T) {
	iv, _, recorder, _ := queuedInvitations(t, parent, staff)
	refused := ""
	recorder.BeforeSend = func(raw mailtest.Raw) error {
		if refused == "" {
			refused = raw.Recipient
		}
		if raw.Recipient == refused {
			return fmt.Errorf("temporarily unavailable")
		}
		return nil
	}
	iv.sendQueued(context.Background())
	recorder.BeforeSend = nil
	iv.sendQueued(context.Background())
	iv.sendQueued(context.Background())
	if len(recorder.Raws()) != 2 {
		t.Errorf("sent %d copies across refusal and retries", len(recorder.Raws()))
	}
}

func TestQueuedGuestMailStopsAfterRemoval(t *testing.T) {
	for _, kind := range []string{"invitation", "reminder", "update", "post"} {
		for _, volunteer := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/volunteer=%t", kind, volunteer), func(t *testing.T) {
				iv, _, recorder, group := queuedInvitations(t, parent)
				original := iv.s.Model().copiesOf(group)[parent]
				member := ""
				if volunteer {
					member = "yes"
				}
				ids := apply(t, iv.s, []Edit{
					{Set: group, Cells: map[string]any{"kind": "activity"}},
					{Insert: "MEMBER", Row: map[string]any{"group": group, "person": parent, "member": member, "invited": "yes"}},
				})
				if kind != "invitation" {
					iv.sendQueued(t.Context())
					apply(t, iv.s, invitationEdits(group, staff, kind, []string{parent}, time.Now()))
				}
				before := len(recorder.Raws())
				apply(t, iv.s, []Edit{{Set: ids[1], Cells: map[string]any{"invited": "excluded"}}})
				iv.sendQueued(t.Context())
				want := before
				if volunteer {
					want++
				}
				if got := len(recorder.Raws()); got != want {
					t.Fatalf("sent %d messages, want %d after removal", got, want)
				}
				if kind != "invitation" || volunteer {
					return
				}
				suppressed, _ := iv.s.Model().Table("RECIPIENT").Get(original["id"])
				if suppressed["sent"] != "" || suppressed["failed"] == "" || suppressed["detail"] != "the person was taken off the guest list before it went" {
					t.Fatalf("the unsent invitation was not suppressed: %v", suppressed)
				}
				if copy := iv.s.Model().copiesOf(group)[parent]; copy != nil {
					t.Fatalf("the suppressed invitation still counts as a copy: %v", copy)
				}
				if count := iv.s.Model().invitationsFrom(group, staff); count != 0 {
					t.Fatalf("the suppressed invitation counts %d toward the quota", count)
				}
				if _, err := iv.addGuests(t.Context(), iv.s.Model(), Env{Viewer: staff, Now: testNow}, access.Actor{Email: maya}, addGuestsAsk{Group: group, People: []guestAsk{{Person: parent}}, Send: true}); err != nil {
					t.Fatalf("restore and invite the unsent guest: %v", err)
				}
				iv.sendQueued(t.Context())
				iv.sendQueued(t.Context())
				if got := len(recorder.Raws()); got != 1 || iv.s.Model().copiesOf(group)[parent]["sent"] == "" {
					t.Fatalf("restoration delivered %d invitations, want one", got)
				}
				if count := iv.s.Model().invitationsFrom(group, staff); count != 1 {
					t.Fatalf("the restored invitation counts %d toward the quota, want one", count)
				}
			})
		}
	}
}

func TestDeliveredInvitationStillCountsAfterDeliveryFailure(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	iv.sendQueued(t.Context())
	original := iv.s.Model().copiesOf(group)[parent]
	apply(t, iv.s, []Edit{{Set: original["id"], Cells: map[string]any{"failed": stamp(time.Now()), "detail": "permanent delivery failure"}}})
	if copy := iv.s.Model().copiesOf(group)[parent]; copy["id"] != original["id"] || iv.s.Model().invitationsFrom(group, staff) != 1 {
		t.Fatalf("a sent invitation stopped counting after a delivery failure: %v", copy)
	}
}

func TestQueuedCancellationPreservesDeliveredInvitationsAfterRemoval(t *testing.T) {
	for _, sent := range []bool{false, true} {
		t.Run(fmt.Sprint(sent), func(t *testing.T) {
			iv, _, recorder, group := queuedInvitations(t, parent)
			if sent {
				iv.sendQueued(t.Context())
			}
			apply(t, iv.s, append([]Edit{
				{Set: group, Cells: map[string]any{"kind": "activity", "status": "cancelled"}},
				{Insert: "MEMBER", Row: map[string]any{"group": group, "person": parent, "invited": "excluded"}},
			}, invitationEdits(group, staff, "update", []string{parent}, time.Now())...))
			iv.sendQueued(t.Context())
			want := 0
			if sent {
				want = 2
			}
			if got := len(recorder.Raws()); got != want {
				t.Fatalf("delivered %d messages, want %d with original sent=%t", got, want, sent)
			}
		})
	}
}

func TestGuestMailKeepsTheCalendarOrganizer(t *testing.T) {
	iv, _, recorder, group := queuedInvitations(t, parent)
	iv.sendQueued(context.Background())
	original := recorder.Messages()[0].Attachments[0].Content
	apply(t, iv.s, []Edit{{Insert: "MESSAGE", As: "update", Row: map[string]any{"direction": "out", "kind": "update", "group": group, "created": stamp(time.Now())}}, {Insert: "RECIPIENT", Row: map[string]any{"message": "@update", "person": parent, "created": stamp(time.Now())}}})
	iv.sendQueued(context.Background())
	apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"status": "cancelled"}}, {Insert: "MESSAGE", As: "cancel", Row: map[string]any{"direction": "out", "kind": "update", "group": group, "created": stamp(time.Now())}}, {Insert: "RECIPIENT", Row: map[string]any{"message": "@cancel", "person": parent, "created": stamp(time.Now())}}})
	iv.sendQueued(context.Background())
	organizer := func(raw []byte) string {
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n ", ""), "\r\n") {
			if strings.HasPrefix(line, "ORGANIZER") {
				return line
			}
		}
		return ""
	}
	for _, msg := range recorder.Messages()[1:] {
		if got := organizer(msg.Attachments[0].Content); got != organizer(original) {
			t.Errorf("%s organizer changed from %q to %q", msg.Subject, organizer(original), got)
		}
	}
}

func TestStudentInvitationsCopyParentsWithoutTheirOwnCopy(t *testing.T) {
	for _, includeParent := range []bool{false, true} {
		t.Run(fmt.Sprint(includeParent), func(t *testing.T) {
			people := []string{student}
			if includeParent {
				people = append(people, parent, "per00000020018")
			}
			iv, _, recorder, group := queuedInvitations(t, people...)
			apply(t, iv.s, []Edit{{Insert: "PERSON_EMAIL", Row: map[string]any{"person": student, "address": "juni@example.org", "primary": true, "source": "manual"}}})
			iv.sendQueued(context.Background())
			copiesToParent := 0
			for _, raw := range recorder.Raws() {
				for _, address := range raw.To {
					if address == rowan {
						copiesToParent++
					}
				}
			}
			if copiesToParent != 1 {
				t.Errorf("parent received %d copies; own copy included = %t", copiesToParent, includeParent)
			}
			g, _ := iv.s.Model().Table("GROUP").Get(group)
			if got := iv.s.Model().invitedWithCalendar(g, student); got != includeParent {
				t.Errorf("original calendar attachment = %t; parents have their own copy = %t", got, includeParent)
			}
			iv.calendarInvite(context.Background(), iv.s.Model(), g, student)
			messages := recorder.Messages()
			last := messages[len(messages)-1]
			if !strings.Contains(string(last.Attachments[0].Content), ":mailto:when+") {
				t.Error("calendar invite on yes lost the original organizer")
			}
		})
	}
}

func TestInvitationMailClaimsACalendarInviteOnlyWhenOneIsAttached(t *testing.T) {
	for _, dated := range []bool{true, false} {
		t.Run(fmt.Sprintf("dated=%t", dated), func(t *testing.T) {
			iv, _, recorder, group := queuedInvitations(t, parent)
			if !dated {
				apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"start": "", "end": "", "all_day": ""}}})
			}
			iv.sendQueued(context.Background())
			messages := recorder.Messages()
			last := messages[len(messages)-1]
			if got := len(last.Attachments) > 0; got != dated {
				t.Errorf("calendar invite attached = %t", got)
			}
			for format, body := range map[string]string{"text": last.Text, "html": last.HTML} {
				if got := strings.Contains(body, "The invite attached puts it on your calendar."); got != dated {
					t.Errorf("%s says an invite is attached = %t", format, got)
				}
			}
		})
	}
}

func TestCalendarInviteIsBrandedForItsApp(t *testing.T) {
	for _, themed := range []bool{false, true} {
		iv, _, plain, group := queuedInvitations(t, parent)
		name, origin, other, otherOrigin := "Helios When", "https://when.test", "Helios Gather", "https://gather.test"
		if themed {
			apply(t, iv.s, []Edit{{Set: group, Cells: map[string]any{"theme": larpTheme}}})
			name, origin, other, otherOrigin = "Helios Gather", "https://gather.test", "Helios When", "https://when.test"
		}
		m := iv.s.Model()
		g, _ := m.Table("GROUP").Get(group)
		iv.calendarInvite(context.Background(), m, g, parent)
		msgs := plain.Wait(t, 1)
		if got := strings.Trim(msgs[0].FromName, `"`); got != name {
			t.Errorf("themed=%t: from name %q, want %q", themed, got, name)
		}
		body := html.UnescapeString(msgs[0].HTML)
		for _, want := range []string{"Sent by " + name, origin} {
			if !strings.Contains(body, want) {
				t.Errorf("themed=%t: missing %q in %s", themed, want, body)
			}
		}
		if strings.Contains(body, "Sent by "+other) || strings.Contains(body, otherOrigin+"\"") || strings.Contains(body, otherOrigin+"/brand") {
			t.Errorf("themed=%t: %s branding leaks into %s", themed, other, body)
		}
		if len(msgs[0].Attachments) != 1 || !strings.Contains(string(msgs[0].Attachments[0].Content), "//"+name+"//") {
			t.Errorf("themed=%t: calendar attachment is not from %s", themed, name)
		}
	}
}

func TestQueuedAutomaticMailStopsOnceTheGuestAnswers(t *testing.T) {
	cases := []struct {
		kind, from string
		answered   bool
		sends      bool
	}{
		{"reminder", "", true, false},
		{"resend", "", true, false},
		{"reminder", "", false, true},
		{"resend", "", false, true},
		{"reminder", staff, true, true},
		{"resend", staff, true, true},
		{"update", staff, true, true},
		{"invitation", "", true, true},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s/from=%q/answered=%t", c.kind, c.from, c.answered), func(t *testing.T) {
			iv, _, recorder, group := queuedInvitations(t, parent)
			if c.kind == "invitation" {
				original := iv.s.Model().copiesOf(group)[parent]
				apply(t, iv.s, []Edit{{Set: original["id"], Cells: map[string]any{"failed": stamp(time.Now()), "detail": "replaced by the automatic one"}}})
			} else {
				iv.sendQueued(t.Context())
			}
			before := len(recorder.Raws())
			ids := apply(t, iv.s, invitationEdits(group, c.from, c.kind, []string{parent}, time.Now()))
			if c.answered {
				g, _ := iv.s.Model().Table("GROUP").Get(group)
				if edits := answerGroupEdits(g); len(edits) > 0 {
					apply(t, iv.s, edits)
					g, _ = iv.s.Model().Table("GROUP").Get(group)
				}
				apply(t, iv.s, iv.s.Model().answerEdits(g, parent, "yes", parent, time.Now()))
				if got := iv.s.Model().answerOf(g, parent); got != "yes" {
					t.Fatalf("the seeded answer reads %q", got)
				}
			}
			iv.sendQueued(t.Context())
			iv.sendQueued(t.Context())
			want := before
			if c.sends {
				want++
			}
			if got := len(recorder.Raws()); got != want {
				t.Fatalf("sent %d messages, want %d", got, want)
			}
			copy, _ := iv.s.Model().Table("RECIPIENT").Get(ids[1])
			if c.sends {
				if copy["sent"] == "" || copy["failed"] != "" {
					t.Fatalf("the copy was not sent: %v", copy)
				}
				return
			}
			if copy["sent"] != "" || copy["failed"] == "" || copy["detail"] != "the person answered before it went" {
				t.Fatalf("the queued copy was not stopped: %v", copy)
			}
			g, _ := iv.s.Model().Table("GROUP").Get(group)
			if !iv.s.Model().autoSentTo(g, c.kind)[parent] {
				t.Fatalf("the stopped %s no longer counts as the automatic one", c.kind)
			}
		})
	}
}
