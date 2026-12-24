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

type extCommentAsk struct {
	Text string `json:"text"`
}

func (iv *Invitations) extComment(r *http.Request, ask extCommentAsk) (serve.None, error) {
	none := serve.None{}
	c, err := iv.extWriting(r)
	if err != nil {
		return none, err
	}
	text := strings.TrimSpace(ask.Text)
	if text == "" || len(text) > maxNoteWords {
		return none, access.Invalid("a note is some words, at most %d characters", maxNoteWords)
	}
	if c.group["kind"] != "event" {
		return none, access.Forbidden("notes to the hosts are for events")
	}
	edit := Edit{Insert: "COMMENT", Row: map[string]any{"group": c.group["id"], "person": c.person, "text": text, "added": stamp(time.Now())}}
	if _, err := iv.write(r.Context(), c.actor(), []Edit{edit}); err != nil {
		return none, err
	}
	slog.InfoContext(r.Context(), "invitations: note to the hosts from outside", "person", c.person, "group", c.group["id"])
	return none, nil
}
