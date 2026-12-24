package db

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"time"

	"heliosian/internal/cells"
	"heliosian/internal/mail"
	"heliosian/internal/store"
)

func daysSetting(g store.Row, column string) (int, bool) {
	n, err := strconv.Atoi(g[column])
	return n, err == nil && n > 0
}

func (m *Model) autoSentTo(g store.Row, kind string) map[string]bool {
	out := map[string]bool{}
	for _, msg := range m.Table("MESSAGE").Referencing("group", g["id"]) {
		if msg["direction"] != "out" || msg["kind"] != kind || msg["from_person"] != "" {
			continue
		}
		for _, r := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
			out[r["person"]] = true
		}
	}
	return out
}

func (m *Model) openedBy(g store.Row, person string) bool {
	row, ok := m.Table("MEMBER").Find(g["id"], person)
	return ok && row["opened"] != ""
}

func (m *Model) waitingOnAnswer(g store.Row) []string {
	out := []string{}
	copies := m.copiesOf(g["id"])
	for _, p := range slices.Sorted(maps.Keys(copies)) {
		r := copies[p]
		if r["sent"] == "" || r["failed"] != "" || m.keptOff(g, p) || m.answerOf(g, p) != "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (m *Model) sentDaysAgo(g store.Row, person string, days int, now time.Time) bool {
	sent, err := time.ParseInLocation(cells.StampFormat, m.copiesOf(g["id"])[person]["sent"], School)
	return err == nil && !now.Before(sent.AddDate(0, 0, days))
}

func (m *Model) remindersDue(g store.Row, now time.Time) []string {
	before, beforeSet := daysSetting(g, "remind_days")
	after, afterSet := daysSetting(g, "remind_after_days")
	if !beforeSet && !afterSet {
		return nil
	}
	if beforeSet {
		from, _, _, spans := mail.Span(g["start"], g["end"], School)
		if !spans || now.Before(from.AddDate(0, 0, -before)) {
			return nil
		}
	}
	reminded := m.autoSentTo(g, "reminder")
	out := []string{}
	for _, p := range m.waitingOnAnswer(g) {
		if reminded[p] || (afterSet && !m.sentDaysAgo(g, p, after, now)) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (m *Model) resendsDue(g store.Row, now time.Time) []string {
	days, ok := daysSetting(g, "resend_days")
	if !ok {
		return nil
	}
	resent := m.autoSentTo(g, "resend")
	out := []string{}
	for _, p := range m.waitingOnAnswer(g) {
		if resent[p] || m.openedBy(g, p) || !m.sentDaysAgo(g, p, days, now) {
			continue
		}
		out = append(out, p)
	}
	return out
}

type autoMail struct {
	kind    string
	due     func(*Model, store.Row, time.Time) []string
	subject string
	words   func(store.Row) string
}

var autoMails = []autoMail{
	{kind: "invitation", due: (*Model).newcomersDue},
	{kind: "reminder", due: (*Model).remindersDue, subject: "Reminder: please RSVP", words: reminderWords},
	{kind: "resend", due: (*Model).resendsDue},
}

func (m *Model) newcomersDue(g store.Row, _ time.Time) []string {
	if g["auto_invite"] != "Yes" {
		return nil
	}
	return m.pendingOf(g["id"])
}

func reminderWords(g store.Row) string {
	when, hours := dayAndHours(g)
	if hours != "" {
		when += ", " + hours
	}
	return fmt.Sprintf("We haven't heard from you yet about %s on %s. Open the invitation to let the hosts know whether you can come.", g["name"], when)
}

func (m *Model) autoMailDue(a autoMail, group string, now time.Time) (store.Row, []string) {
	g, ok := m.Table("GROUP").Get(group)
	if !ok || !slices.Contains(guestListKinds, g["kind"]) || g["status"] != "open" || m.ended(g, now) {
		return g, nil
	}
	return g, a.due(m, g, now)
}

func (iv *Invitations) autoMail(ctx context.Context, now time.Time) {
	for _, a := range autoMails {
		for _, row := range iv.s.Model().Table("GROUP").All() {
			g, people := iv.s.Model().autoMailDue(a, row["id"], now)
			if len(people) == 0 {
				continue
			}
			sent, err := iv.queueAutoMail(ctx, a, g, now)
			if err != nil {
				slog.ErrorContext(ctx, "invitations: automatic mail not queued", "group", g["id"], "kind", a.kind, "error", err)
				continue
			}
			if sent == 0 {
				continue
			}
			slog.InfoContext(ctx, "invitations: automatic mail queued", "group", g["id"], "kind", a.kind, "people", sent)
		}
	}
}

func (iv *Invitations) queueAutoMail(ctx context.Context, a autoMail, found store.Row, now time.Time) (int, error) {
	var text string
	var words madeBytes
	if a.words != nil {
		var err error
		text = a.words(found)
		if words, err = iv.keepWords(ctx, iv.s.Model(), text); err != nil {
			return 0, err
		}
	}
	sent := 0
	_, err := serverBuild(ctx, iv.s, invitationsJob, func(m *Model, w *pendingWrites) error {
		g, people := m.autoMailDue(a, found["id"], now)
		// Words stored for a name or time that has just changed go unsent; that change wakes the next pass.
		if len(people) == 0 || a.words != nil && a.words(g) != text {
			return nil
		}
		msg := map[string]any{"kind": a.kind, "group": g["id"]}
		if a.words != nil {
			content, err := w.content(m, words)
			if err != nil {
				return err
			}
			msg["subject"], msg["content"] = a.subject, content
		}
		w.edits = append(w.edits, answerGroupEdits(g)...)
		w.edits = append(w.edits, queuedMail(msg, people, now)...)
		sent = len(people)
		return nil
	})
	return sent, err
}
