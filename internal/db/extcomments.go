package db

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const maxNoteWords = 2000

type extNote struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Added   string `json:"added"`
	By      string `json:"by"`
	Host    bool   `json:"host,omitempty"`
	ReplyTo string `json:"replyTo,omitempty"`
}

func (m *Model) notesFor(g store.Row, person string) []extNote {
	household := m.householdOf(person)
	all := m.Table("COMMENT").Referencing("group", g["id"])
	asked := map[string]bool{}
	out := []extNote{}
	for _, n := range all {
		if n["reply_to"] == "" && slices.Contains(household, n["person"]) {
			asked[n["id"]] = true
			out = append(out, extNote{ID: n["id"], Text: n["text"], Added: n["added"], By: m.nameOf(n["person"])})
		}
	}
	for _, n := range all {
		if asked[n["reply_to"]] {
			out = append(out, extNote{ID: n["id"], Text: n["text"], Added: n["added"], By: m.nameOf(n["person"]), Host: true, ReplyTo: n["reply_to"]})
		}
	}
	slices.SortFunc(out, func(a, b extNote) int { return strings.Compare(a.Added, b.Added) })
	return out
}

func takesNotes(g store.Row) bool {
	return g["kind"] == "event"
}

type extCommentAsk struct {
	Text string `json:"text"`
}

func (iv *Invitations) extComment(r *http.Request, ask extCommentAsk) (serve.None, error) {
	text := strings.TrimSpace(ask.Text)
	c, _, err := iv.extWrite(r, extCopy.mayWrite, func(c extCopy, w *pendingWrites) error {
		if text == "" || len(text) > maxNoteWords {
			return access.Invalid("a note is some words, at most %d characters", maxNoteWords)
		}
		if !takesNotes(c.group) {
			return access.Forbidden("notes to the hosts are for events")
		}
		if err := iv.notes.check(c.person, c.group, time.Now()); err != nil {
			return err
		}
		w.add(Edit{Insert: "COMMENT", Row: map[string]any{"group": c.group["id"], "person": c.person, "text": text, "added": stamp(time.Now())}})
		return nil
	})
	if err != nil {
		return serve.None{}, err
	}
	slog.InfoContext(r.Context(), "invitations: note to the hosts from outside", "person", c.person, "group", c.group["id"])
	return serve.None{}, nil
}
