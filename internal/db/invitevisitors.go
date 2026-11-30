package db

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/mail"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const visitorReplies = "visitor replies"

func (m *Model) publicInvitation(key string) (store.Row, bool) {
	g := m.sharedGroup(key)
	if g == nil || g["kind"] != "event" || g["theme"] == "" || g["status"] == "closed" || g["visible_to"] != m.slugGroup("everyone") {
		return nil, false
	}
	return g, true
}

func (m *Model) visitorsBringGuests(g store.Row) bool {
	return g["join"] == "others" && (g["eligible"] == "" || g["eligible"] == g["id"])
}

func (iv *Invitations) RegisterVisitorPages(mux *http.ServeMux) {
	mux.HandleFunc("GET /open/invitation/{key}", iv.visitorView)
	mux.HandleFunc("GET /open/invitation/{key}/picture/{part}", iv.visitorPicture)
	mux.HandleFunc("GET /open/invitation/{key}/page/{page}/picture", iv.visitorPagePicture)
	mux.HandleFunc("POST /open/invitation/{key}/rsvp", iv.visitorRSVP)
	mux.HandleFunc("POST /open/invitation/{key}/tickets", iv.visitorTickets)
}

func (iv *Invitations) visitorView(w http.ResponseWriter, r *http.Request) {
	m := iv.s.Model()
	g, ok := m.publicInvitation(r.PathValue("key"))
	if !ok {
		serve.Error(w, r, access.Missing("that invitation is not open to everyone"))
		return
	}
	base := "/open/invitation/" + g["id"]
	view := m.eventView(g, time.Now(), func(part string) string { return base + "/picture/" + part + "?c=" + g[part+"_picture"] }, func(p store.Row) string {
		return base + "/page/" + p["id"] + "/picture?c=" + p["picture"]
	})
	view.Guests = m.visitorsBringGuests(g)
	view.Questions = m.questionViews(g)
	view.Sold = m.soldToVisitors(g["id"])
	w.Header().Set("Cache-Control", "no-store")
	serve.Write(w, r, http.StatusOK, view)
}

func (iv *Invitations) visitorContent(w http.ResponseWriter, r *http.Request, content string) {
	raw, kind, err := iv.s.Model().contentBytes(r.Context(), iv.pics.bucket, content)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Write(raw)
}

func (iv *Invitations) visitorPicture(w http.ResponseWriter, r *http.Request) {
	part := r.PathValue("part")
	g, ok := iv.s.Model().publicInvitation(r.PathValue("key"))
	if !ok || (part != "card" && part != "backdrop") || g[part+"_picture"] == "" {
		http.NotFound(w, r)
		return
	}
	iv.visitorContent(w, r, g[part+"_picture"])
}

func (iv *Invitations) visitorPagePicture(w http.ResponseWriter, r *http.Request) {
	m := iv.s.Model()
	g, shown := m.publicInvitation(r.PathValue("key"))
	page, ok := m.Table("INVITE_PAGE").Get(r.PathValue("page"))
	if !shown || !ok || page["group"] != g["id"] || page["picture"] == "" {
		http.NotFound(w, r)
		return
	}
	iv.visitorContent(w, r, page["picture"])
}

type visitorGuest struct {
	Name  string `json:"name"`
	Child bool   `json:"child"`
}

type visitorAnswerAsk struct {
	Name    string         `json:"name"`
	Email   string         `json:"email"`
	Answer  string         `json:"answer"`
	Guests  []visitorGuest `json:"guests"`
	Replies []extReply     `json:"replies"`
}

func (iv *Invitations) visitorRSVP(w http.ResponseWriter, r *http.Request) {
	var ask visitorAnswerAsk
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, queryLimit)).Decode(&ask); err != nil {
		serve.Error(w, r, access.Invalid("send {\"name\", \"email\", \"answer\", \"guests\", \"replies\"}: %v", err))
		return
	}
	order := visitorOrder{Name: ask.Name, Email: ask.Email, People: []string{ask.Name}}
	for _, guest := range ask.Guests {
		order.People = append(order.People, guest.Name)
	}
	address, err := order.checked()
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	if len(order.People) != len(ask.Guests)+1 {
		serve.Error(w, r, access.Invalid("give each guest a name"))
		return
	}
	for _, reply := range ask.Replies {
		if len([]rune(reply.Value)) > visitorNoteMax {
			serve.Error(w, r, access.Invalid("keep each answer under %d characters", visitorNoteMax))
			return
		}
	}
	now := time.Now()
	key := r.PathValue("key")
	if err := iv.limits.check(address, key, now); err != nil {
		serve.Error(w, r, err)
		return
	}
	if err := iv.visitorAnswer(r, key, address, ask, order.People, now); err != nil {
		serve.Error(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "invitations: answered signed out", "invitation", key, "answer", ask.Answer, "people", len(order.People))
	serve.Write(w, r, http.StatusOK, map[string]bool{"ok": true})
}

func (iv *Invitations) visitorAnswer(r *http.Request, key, address string, ask visitorAnswerAsk, names []string, now time.Time) error {
	_, err := iv.s.Transact(r.Context(), access.System(visitorReplies), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, ok := m.publicInvitation(key)
		if !ok || g["status"] == "cancelled" {
			return access.Forbidden("that invitation isn't open to everyone")
		}
		if passed(g, now) {
			return access.Forbidden("this event has passed")
		}
		if ask.Answer != "yes" && ask.Answer != "no" && !(ask.Answer == "maybe" && g["maybe"] == "Yes") {
			return access.Invalid("answer yes or no, not %q", ask.Answer)
		}
		if len(ask.Guests) > 0 && !m.visitorsBringGuests(g) {
			return access.Forbidden("this invitation doesn't take guests")
		}
		at := stamp(now)
		edits := answerGroupEdits(g)
		person := m.personAt(address)
		family := ""
		if person == "" {
			person = "@visitor"
			edits = append(edits,
				Edit{Insert: "PERSON", As: "visitor", Row: map[string]any{"source": "guest", "name_long_override": names[0]}},
				Edit{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@visitor", "address": address, "primary": true, "source": "guest"}},
			)
		} else if f, ok := m.familyOf(person); ok {
			family = f["id"]
		}
		if !strings.HasPrefix(person, "@") && m.keptOff(g, person) {
			return nil
		}
		if strings.HasPrefix(person, "@") {
			edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": person, "member": "yes", "added_by": person, "added": at}})
		} else {
			edits = append(edits, m.visitorListing(g, person, at)...)
		}
		if _, ok := m.currentCopies(g["id"])[person]; !ok {
			edits = append(edits, invitationEdits(g["id"], "", "skip", []string{person}, now)...)
		}
		edits = append(edits, m.answerEdits(g, person, ask.Answer, person, now)...)
		for _, old := range m.broughtGuests(g, person) {
			edits = append(edits, m.clearAnswerEdits(g, old)...)
			if row, ok := m.Table("MEMBER").Find(g["id"], old); ok {
				edits = append(edits, Edit{Delete: row["id"]})
			}
		}
		people := map[string]string{"": person}
		for i, guest := range ask.Guests {
			as := "guest" + strconv.Itoa(i)
			row := map[string]any{"source": "guest", "name_long_override": names[i+1]}
			if guest.Child {
				row["child"] = true
			}
			edits = append(edits,
				Edit{Insert: "PERSON", As: as, Row: row},
				Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": "@" + as, "member": "yes", "guest_of": person, "added_by": person, "added": at}},
			)
			edits = append(edits, m.answerEdits(g, "@"+as, ask.Answer, person, now)...)
			people["guest"+strconv.Itoa(i)] = "@" + as
		}
		replies, err := m.visitorReplyEdits(g, ask.Replies, people, &family, person, at)
		if err != nil {
			return err
		}
		if family == "@family" {
			edits = append(edits,
				Edit{Insert: "GROUP", As: "family", Row: map[string]any{"kind": "family", "status": "open", "consent": "listed", "address_consent": "withheld", "phone_consent": "withheld", "posting": "none", "replying": "none"}},
				Edit{Set: "@family", Cells: map[string]any{"managed_by": "@family", "visible_to": "@family", "members_visible_to": "@family"}},
				Edit{Insert: "MEMBER", Row: map[string]any{"group": "@family", "person": person, "member": "yes"}},
			)
		}
		edits = append(edits, replies...)
		_, err = stageEdits(iv.s, tx, Env{System: visitorReplies, Now: now}, edits, "visitor rsvp", true)
		return err
	})
	return err
}

func (m *Model) visitorReplyEdits(g store.Row, replies []extReply, people map[string]string, familyID *string, by, at string) ([]Edit, error) {
	edits := []Edit{}
	for _, reply := range replies {
		q, ok := m.Table("QUESTION").Get(reply.Question)
		if !ok || q["group"] != g["id"] {
			return nil, access.Missing("that question is not on this invitation")
		}
		person, family := "", ""
		if q["asked"] == "household" {
			if reply.Person != "" || reply.Family == "" {
				return nil, access.Invalid("a question for the family is answered for the family")
			}
			if *familyID == "" {
				*familyID = "@family"
			}
			family = *familyID
		} else {
			who, ok := people[reply.Person]
			if !ok || reply.Family != "" {
				return nil, access.Invalid("answer for yourself or a guest you're bringing")
			}
			person = who
		}
		var existing store.Row
		if !strings.HasPrefix(person, "@") && !strings.HasPrefix(family, "@") {
			for _, a := range m.Table("ANSWER").Referencing("question", q["id"]) {
				if a["person"] == person && a["family"] == family {
					existing = a
				}
			}
		}
		stamped := map[string]any{"value": reply.Value, "added": at, "added_by": by}
		switch {
		case existing != nil && reply.Value == "":
			edits = append(edits, Edit{Delete: existing["id"]})
		case existing != nil:
			edits = append(edits, Edit{Set: existing["id"], Cells: stamped})
		case reply.Value != "":
			stamped["question"], stamped["person"], stamped["family"] = q["id"], person, family
			edits = append(edits, Edit{Insert: "ANSWER", Row: stamped})
		}
	}
	return edits, nil
}

func (m *Model) visitorListing(g store.Row, person, at string) []Edit {
	row, member := m.Table("MEMBER").Find(g["id"], person)
	if member && memberAs(row) == "cancelled" {
		return []Edit{{Set: row["id"], Cells: map[string]any{"member": "yes", "added": at}}}
	}
	if m.effectivelyIn(g["id"], person) {
		return nil
	}
	return []Edit{{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": person, "member": "yes", "added": at}}}
}

func (iv *Invitations) visitorConfirmation(ctx context.Context, m *Model, g store.Row, person, answer string) {
	token := ""
	if original, ok := m.copiesOf(g["id"])[person]; ok {
		token = original["token"]
	}
	link := iv.guestLink(m, g, person, token)
	l := iv.letter(g, link)
	l.Heading = "Thanks for your RSVP"
	l.Intro = fmt.Sprintf("You answered %s to %s. To change your answer, your guests or your answers to the hosts' questions, open your invitation.", answerWord(answer), g["name"])
	l.Button = "Open your invitation"
	subject := "Your RSVP: " + g["name"]
	var attachments []mail.Attachment
	if answer == "yes" {
		ticketNotice := iv.rsvpTicketNotice(m, g, person, &l)
		if ticketNotice {
			subject = l.Heading + ": " + g["name"]
		}
		if e, ok := iv.calendarEvent(m, g, person, "", l.Path); ok {
			e.RSVP = false
			if ticketNotice {
				e.Description = l.Heading + "\n" + l.Intro + "\n\n" + e.Description
			}
			l.Calendar = e.GoogleLink()
			attachments = []mail.Attachment{mail.Calendar{Product: brandOf(g).Name, Method: mail.MethodRequest, Stamp: time.Now(), Events: []mail.Event{e}}.Attachment()}
		}
	}
	msg := l.Message(subject, nil, nil, nil)
	msg.Attachments = attachments
	iv.sendNow(ctx, m, g, "notice", []string{person}, msg)
}

func answerWord(answer string) string {
	switch answer {
	case "yes":
		return "Yes"
	case "maybe":
		return "Maybe"
	}
	return "No"
}
