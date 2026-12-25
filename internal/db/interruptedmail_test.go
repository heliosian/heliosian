package db

import (
	"testing"
	"time"

	"heliosian/internal/data"
	"heliosian/internal/testkit/mailtest"
)

func TestARestartPartwayThroughSendsEachCopyOnce(t *testing.T) {
	addressed := func(s *Store, n int) []string {
		people := []string{}
		for _, p := range s.Model().Table("PERSON").All() {
			if len(people) < n && s.Model().addressOf(p["id"]) != "" {
				people = append(people, p["id"])
			}
		}
		return people
	}
	invitations := func(s *Store, sender *mailtest.Recorder) *Invitations {
		return &Invitations{s: s, pics: newPictures(s), config: InvitationConfig{Sender: sender.Mailgun, ReplyTo: whenReply, Origin: testOrigin}}
	}
	birthdays := func(s *Store, sender *mailtest.Recorder) *BirthdayMailer {
		return &BirthdayMailer{s: s, config: BirthdayMailConfig{Sender: sender.Mailgun, Origin: testOrigin}}
	}
	for name, mail := range map[string]struct {
		stopAt int
		queue  func(s *Store, sender *mailtest.Recorder) (copies int, send func(*Store))
	}{
		"guest list": {7, func(s *Store, sender *mailtest.Recorder) (int, func(*Store)) {
			group := apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "event", "name": "Movie Night", "status": "open", "start": time.Now().AddDate(0, 0, 30).Format(time.DateOnly) + " 18:00", "visible_to": "grp00000000004"}}})[0]
			apply(t, s, invitationEdits(group, staff, "invitation", addressed(s, 60), time.Now()))
			return 60, func(s *Store) { invitations(s, sender).sendQueued(t.Context()) }
		}},
		"birthdays": {2, func(s *Store, sender *mailtest.Recorder) (int, func(*Store)) {
			birthdays(s, sender).queue(t.Context(), at(t, "2026-10-17 10:00"), "invite", (*Model).birthdayInviteDue)
			return 4, func(s *Store) { birthdays(s, sender).sendQueued(t.Context()) }
		}},
		"list post": {6, func(s *Store, sender *mailtest.Recorder) (int, func(*Store)) {
			bucket := newPictures(s).bucket
			kept, err := keepBytes(t.Context(), s.Model(), bucket, mailType, []byte(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "partway@example.org", "Partway", "")))
			if err != nil {
				t.Fatal(err)
			}
			content := apply(t, s, []Edit{kept.insert()})[0]
			post := apply(t, s, []Edit{{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": parentsList, "content": content, "created": "2026-10-09 09:00", "state": postReceived}}})[0]
			return len(s.Model().membersOf(parentsList)), func(s *Store) {
				l := &ListMailer{s: s, pics: &Pictures{s: s, bucket: bucket}, mail: ListMailConfig{Sender: sender.Mailgun, Key: []byte("key"), Base: "https://loop.test"}}
				l.forward(t.Context(), post)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := &data.Dir{Root: "../../sampledata"}
			open := func() *Store {
				s, err := NewStore(dir, dir, NewSearchIndex(), testOrigin)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			s, sender := open(), mailtest.NewRecorder(mailtest.From)
			copies, send := mail.queue(s, sender)
			calls := 0
			sender.BeforeSend = func(mailtest.Raw) error {
				if calls++; calls == mail.stopAt {
					s.Drain()
				}
				return nil
			}
			send(s)
			<-s.Drain()
			if n := len(sender.Raws()); n != mail.stopAt {
				t.Fatalf("the stopping server sent %d copies, want to stop after the %d it had begun", n, mail.stopAt)
			}
			send(open())
			times := map[string]int{}
			for _, raw := range sender.Raws() {
				times[raw.Recipient]++
			}
			if len(times) != copies || len(sender.Raws()) != copies {
				t.Errorf("%d emails went for %d copies: %v", len(sender.Raws()), copies, times)
			}
		})
	}
}
