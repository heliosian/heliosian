package db

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/cells"
	"heliosian/internal/mail"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const (
	invitationsJob = "invitations"
	notifyHostsKey = "notify_hosts"
	maxGuestWords  = 5000
)

var guestListKinds = []string{"event", "party", "activity"}

type InvitationConfig struct {
	Sender     *mail.Mailgun
	ReplyTo    string
	SigningKey string
	Origin     func(app string) string
	PayKey     []byte
	Checkout   *Checkout
}

type Invitations struct {
	s        *Store
	pics     *Pictures
	config   InvitationConfig
	in       *inbox
	kick     wake
	limits   visitorLimits
	started  atomic.Bool
	accounts *auth.Auth
}

func RegisterInvitations(mux, api *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens, config InvitationConfig) *Invitations {
	iv := &Invitations{s: s, pics: pics, config: config, in: s.Model().services.inbox(inviteInbox), kick: newWake(), limits: newVisitorLimits()}
	api.HandleFunc("POST /api/do/invite", modelAction(s, tokens, iv.invite))
	api.HandleFunc("POST /api/do/guest-mail", modelAction(s, tokens, iv.guestMail))
	api.HandleFunc("POST /api/do/add-guests", modelAction(s, tokens, iv.addGuests))
	api.HandleFunc("POST /api/do/remove-guest", modelAction(s, tokens, iv.removeGuest))
	api.HandleFunc("POST /api/do/change-guest-email", modelAction(s, tokens, iv.changeGuestEmail))
	api.HandleFunc("POST /api/do/preview-invitation", modelAction(s, tokens, iv.previewInvitation))
	api.HandleFunc("POST /api/do/answer-groups", modelAction(s, tokens, iv.makeAnswerGroups))
	api.HandleFunc("POST /api/do/add-rsvp-guest", modelAction(s, tokens, iv.addRSVPGuest))
	api.HandleFunc("POST /api/do/buy-tickets", modelAction(s, tokens, iv.buyTickets))
	api.HandleFunc("POST /api/do/change-ticket", modelAction(s, tokens, iv.changeTicket))
	api.HandleFunc("POST /api/do/sold-out-tickets", modelAction(s, tokens, iv.soldOut))
	iv.RegisterGuestPages(mux)
	mux.HandleFunc("POST /hooks/replies/mime", iv.replies)
	go iv.run()
	return iv
}

func (iv *Invitations) RegisterGuestPages(mux *http.ServeMux) {
	mux.HandleFunc("GET /open/ext/{token}", serve.JSON(iv.extView))
	mux.HandleFunc("GET /open/ext/{token}/flyer", iv.extFlyer)
	mux.HandleFunc("GET /open/ext/{token}/picture/{part}", iv.extPicture)
	mux.HandleFunc("GET /open/ext/{token}/page/{page}/picture", iv.extPagePicture)
	mux.HandleFunc("POST /open/ext/{token}", serve.JSON(iv.extAnswer))
	mux.HandleFunc("POST /open/ext/{token}/guest", serve.JSON(iv.extGuest))
	mux.HandleFunc("POST /open/ext/{token}/reply", serve.JSON(iv.extReply))
	mux.HandleFunc("POST /open/ext/{token}/comment", serve.JSON(iv.extComment))
	mux.HandleFunc("DELETE /open/ext/{token}/guest", serve.JSON(iv.extRemoveGuest))
}

func (iv *Invitations) Start() {
	iv.started.Store(true)
	iv.s.OnTick(iv.kick.poke)
	iv.kick.poke()
}

func (iv *Invitations) write(ctx context.Context, actor access.Actor, edits []Edit) ([]string, error) {
	if len(edits) == 0 {
		return nil, nil
	}
	return serverBuildFor(ctx, iv.s, actor, invitationsJob, func(_ *Model, w *pendingWrites) error {
		w.edits = edits
		return nil
	})
}

func (iv *Invitations) writeGuests(ctx context.Context, actor access.Actor, edits []Edit, group, from string, sending, again []string, counted int) ([]string, error) {
	if len(edits) == 0 {
		return nil, nil
	}
	now := time.Now()
	return serverBuildFor(ctx, iv.s, actor, invitationsJob, func(m *Model, w *pendingWrites) error {
		g, _ := m.Table("GROUP").Get(group)
		if g["kind"] == "activity" {
			for _, edit := range edits {
				adds := edit.Insert == "MEMBER" && edit.Row["group"] == group && edit.Row["invited"] == "yes"
				if edit.Set != "" && edit.Cells["invited"] == "yes" {
					row, ok := m.Table("MEMBER").Get(edit.Set)
					adds = ok && row["group"] == group
				}
				if !adds {
					continue
				}
				allowed, err := m.guestsMayInvite(ctx, g, from, now)
				if err != nil {
					return err
				}
				if allowed {
					break
				}
				allowed, err = m.runsList(ctx, Env{Viewer: from, Now: now}, group)
				if err != nil {
					return err
				}
				if !allowed {
					return access.Forbidden("only the hosts add people to this guest list")
				}
				break
			}
			for _, edit := range edits {
				if edit.Set == "" || edit.Cells["invited"] != "yes" {
					continue
				}
				row, ok := m.Table("MEMBER").Get(edit.Set)
				if !ok || row["group"] != group {
					continue
				}
				if row["member"] == "yes" && edit.Cells["member"] == "" {
					return access.Refuse(http.StatusConflict, "this guest signed up while being restored; try again")
				}
				if row["member"] != "excluded" && row["invited"] != "excluded" {
					continue
				}
				runs, err := m.runsList(ctx, Env{Viewer: from, Now: now}, group)
				if err != nil {
					return err
				}
				if !runs && (row["member"] == "excluded" || row["guest_of"] != from) {
					return access.Forbidden("the hosts kept this person off the guest list")
				}
			}
		}
		copies := m.currentCopies(group)
		named := map[string]bool{}
		for _, p := range sending {
			if _, sent := copies[p]; sent && !slices.Contains(again, p) {
				return access.Refuse(http.StatusConflict, "%s has been sent the invitation already", m.nameOf(p))
			}
			if named[p] {
				return access.Invalid("%s is named twice", m.nameOf(p))
			}
			named[p] = true
		}
		if counted > 0 {
			if err := m.mayInvite(group, from, counted); err != nil {
				return err
			}
		}
		w.edits = edits
		return nil
	})
}

func guestMembership(g store.Row, viewer string, edit Edit) Edit {
	if g["kind"] != "activity" {
		edit.viewer = viewer
	}
	if g["kind"] == "activity" {
		edit.shown = true
		switch {
		case edit.Insert == "MEMBER":
			delete(edit.Row, "member")
			edit.Row["invited"] = "yes"
		case edit.Set != "" && edit.Cells["member"] == "yes":
			delete(edit.Cells, "member")
			edit.Cells["invited"] = "yes"
		}
	}
	return edit
}

func (m *Model) passes(ctx context.Context, env Env, table, id, cond string) (bool, error) {
	q, err := Parse(fmt.Sprintf("(from %s @row (where (= id %q) %s) (columns id))", table, id, cond))
	if err != nil {
		return false, err
	}
	result := m.Run(ctx, q, env)
	return len(result.IDs) == 1, result.Err
}

func (m *Model) guestList(ctx context.Context, env Env, id string) (store.Row, error) {
	g, ok := m.Table("GROUP").Get(id)
	if !ok || !slices.Contains(guestListKinds, g["kind"]) {
		return nil, access.Missing("no event, party or activity %s", id)
	}
	visible, err := m.passes(ctx, env, "GROUP", id, "true")
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, access.Missing("no event, party or activity %s", id)
	}
	return g, nil
}

func (m *Model) runsList(ctx context.Context, env Env, group string) (bool, error) {
	return m.passes(ctx, env, "GROUP", group, "(runs_list @row)")
}

func (m *Model) hostedList(ctx context.Context, env Env, id, refusal string) (store.Row, error) {
	g, err := m.guestList(ctx, env, id)
	if err != nil {
		return nil, err
	}
	runs, err := m.runsList(ctx, env, id)
	if err != nil {
		return nil, err
	}
	if !runs {
		return nil, access.Forbidden("%s", refusal)
	}
	return g, nil
}

func (m *Model) copiesOf(group string) map[string]store.Row {
	out := map[string]store.Row{}
	for _, msg := range m.Table("MESSAGE").Referencing("group", group) {
		if msg["direction"] != "out" || (msg["kind"] != "invitation" && msg["kind"] != "skip") {
			continue
		}
		for _, r := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
			if r["sent"] == "" && r["failed"] != "" {
				continue
			}
			out[r["person"]] = r
		}
	}
	return out
}

func (m *Model) currentCopies(group string) map[string]store.Row {
	out := m.copiesOf(group)
	if g, _ := m.Table("GROUP").Get(group); g["kind"] == "activity" {
		return out
	}
	for person, r := range out {
		row, ok := m.Table("MEMBER").Find(group, person)
		if ok && r["created"] < row["added"] {
			delete(out, person)
		}
	}
	return out
}

func (m *Model) pendingOf(group string) []string {
	copies := m.currentCopies(group)
	out := []string{}
	for _, row := range m.effectiveRows(group) {
		if _, sent := copies[row["person"]]; !sent && !slices.Contains(out, row["person"]) {
			out = append(out, row["person"])
		}
	}
	return out
}

var answerColumns = []struct{ column, word, suffix string }{{"rsvp_yes", "yes", " Going"}, {"rsvp_maybe", "maybe", " Maybe"}, {"rsvp_no", "no", " Not Going"}}

func (m *Model) answerOf(g store.Row, person string) string {
	for _, a := range answerColumns {
		if g[a.column] == "" {
			continue
		}
		if row, ok := m.Table("MEMBER").Find(g[a.column], person); ok && row["member"] == "yes" {
			return a.word
		}
	}
	return ""
}

func (m *Model) householdOf(person string) []string {
	out := []string{person}
	for _, f := range m.familiesOf(person) {
		for _, p := range m.familyPeople(f) {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func (m *Model) hostsOf(g store.Row) []string {
	return m.membersIn(m.chain(g), "managed_by")
}

func (m *Model) keptOff(g store.Row, person string) bool {
	row, ok := m.Table("MEMBER").Find(g["id"], person)
	return ok && keptOffState(row["member"], row["invited"], g["kind"])
}

func (m *Model) onList(g store.Row, person string) bool {
	if m.keptOff(g, person) {
		return false
	}
	if _, sent := m.copiesOf(g["id"])[person]; sent {
		return true
	}
	return m.effectivelyIn(g["id"], person)
}

func (m *Model) ended(g store.Row, now time.Time) bool {
	_, until, _, ok := mail.Span(g["start"], g["end"], School)
	return ok && until.Before(now)
}

// A date alone includes that calendar day. A time, to the minute or the second, passes at that moment.
func passed(g store.Row, now time.Time) bool {
	for _, column := range []string{"end", "start"} {
		cell := g[column]
		at, err := cells.WhenIn(cell, School)
		if err != nil {
			continue
		}
		if _, err := time.ParseInLocation(time.DateOnly, cell, School); err == nil {
			at = at.AddDate(0, 0, 1)
		}
		return !now.Before(at)
	}
	return false
}

func (m *Model) answeredFor(group string) (store.Row, bool) {
	for _, a := range answerColumns {
		if rows := m.Table("GROUP").Referencing(a.column, group); len(rows) > 0 {
			return rows[0], true
		}
	}
	return nil, false
}

func (m *Model) clearAnswerEdits(g store.Row, person string) []Edit {
	edits := []Edit{}
	for _, a := range answerColumns {
		if g[a.column] == "" {
			continue
		}
		if row, ok := m.Table("MEMBER").Find(g[a.column], person); ok {
			edits = append(edits, Edit{Delete: row["id"]})
		}
	}
	return edits
}

func answerColumn(g store.Row, answer string) string {
	for _, a := range answerColumns {
		if a.word == answer && (answer != "maybe" || g["maybe"] == "Yes") {
			return a.column
		}
	}
	return ""
}

func (m *Model) answerEdits(g store.Row, person, answer, by string, at time.Time) []Edit {
	edits := m.clearAnswerEdits(g, person)
	column := answerColumn(g, answer)
	if column == "" {
		return edits
	}
	group := g[column]
	if group == "" {
		group = "@" + column
	}
	row := map[string]any{"group": group, "person": person, "member": "yes", "added": stamp(at)}
	if by != "" {
		row["added_by"] = by
	}
	return append(edits, Edit{Insert: "MEMBER", Row: row})
}

const maxGuestInvitations = 10

func (m *Model) invitationsFrom(group, person string) int {
	sent := 0
	for _, msg := range m.Table("MESSAGE").Referencing("group", group) {
		if msg["direction"] == "out" && msg["kind"] == "invitation" && msg["from_person"] == person {
			for _, r := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
				if r["sent"] != "" || r["failed"] == "" {
					sent++
				}
			}
		}
	}
	return sent
}

func (m *Model) mayInvite(group, from string, more int) error {
	if m.invitationsFrom(group, from)+more > maxGuestInvitations {
		return access.Forbidden("you can have at most %d invitations mailed for one guest list", maxGuestInvitations)
	}
	return nil
}

func invitationEdits(group, from, kind string, people []string, at time.Time) []Edit {
	msg := map[string]any{"kind": kind, "group": group}
	if from != "" {
		msg["from_person"] = from
	}
	edits := queuedMail(msg, people, at)
	if kind == "skip" {
		for _, copy := range edits[1:] {
			copy.Row["sent"] = copy.Row["created"]
		}
	}
	return edits
}

func queuedMail(msg map[string]any, people []string, at time.Time) []Edit {
	created := stamp(at)
	msg["direction"], msg["created"] = "out", created
	edits := []Edit{{Insert: "MESSAGE", As: "mail", Row: msg}}
	for _, p := range people {
		edits = append(edits, Edit{Insert: "RECIPIENT", Row: map[string]any{"message": "@mail", "person": p, "created": created}})
	}
	return edits
}

type inviteAsk struct {
	Group  string   `json:"group"`
	People []string `json:"people"`
	Skip   bool     `json:"skip"`
	Again  bool     `json:"again"`
}

func (iv *Invitations) inviteAgain(ctx context.Context, m *Model, env Env, actor access.Actor, g store.Row, runs bool, people []string) (sentAnswer, error) {
	if !runs {
		return sentAnswer{}, access.Forbidden("only the hosts send the invitation again")
	}
	if len(people) == 0 {
		return sentAnswer{}, access.Invalid("name who to send it to again")
	}
	copies := m.currentCopies(g["id"])
	for _, p := range people {
		if _, sent := copies[p]; !sent || m.keptOff(g, p) {
			return sentAnswer{}, access.Invalid("%s hasn't been sent the invitation; send it first", m.nameOf(p))
		}
		if m.addressOf(p) == "" {
			return sentAnswer{}, access.Invalid("%s has no email address", m.nameOf(p))
		}
	}
	ids, err := iv.writeGuests(ctx, actor, invitationEdits(g["id"], env.Viewer, "resend", people, env.Now), g["id"], env.Viewer, nil, nil, 0)
	if err != nil {
		return sentAnswer{}, err
	}
	slog.InfoContext(ctx, "invitations: sent again", "viewer", env.Viewer, "group", g["id"], "people", len(people))
	return sentAnswer{Result: ids[:1], Sent: len(people)}, nil
}

type sentAnswer struct {
	Result []string `json:"result"`
	Sent   int      `json:"sent"`
}

func (m *Model) broughtBy(g store.Row, person, viewer string) bool {
	row, ok := m.Table("MEMBER").Find(g["id"], person)
	return ok && (row["added_by"] == viewer || row["guest_of"] == viewer)
}

func (iv *Invitations) invite(ctx context.Context, m *Model, env Env, actor access.Actor, ask inviteAsk) (sentAnswer, error) {
	g, err := m.guestList(ctx, env, ask.Group)
	if err != nil {
		return sentAnswer{}, err
	}
	runs, err := m.runsList(ctx, env, g["id"])
	if err != nil {
		return sentAnswer{}, err
	}
	if ask.Again {
		return iv.inviteAgain(ctx, m, env, actor, g, runs, ask.People)
	}
	pending := m.pendingOf(g["id"])
	people := ask.People
	if len(people) == 0 {
		if !runs {
			return sentAnswer{}, access.Forbidden("only the hosts send the invitation to everyone waiting for it")
		}
		people = pending
	}
	for _, p := range people {
		if !slices.Contains(pending, p) {
			return sentAnswer{}, access.Invalid("%s is not on the guest list waiting for the invitation", p)
		}
		if !runs && !m.broughtBy(g, p, env.Viewer) {
			return sentAnswer{}, access.Forbidden("only the hosts send the invitation to people they did not add")
		}
	}
	if len(people) == 0 {
		return sentAnswer{Result: []string{}}, nil
	}
	if ask.Skip && !runs {
		return sentAnswer{}, access.Forbidden("only the hosts mark the invitation sent without mailing it")
	}
	kind := "invitation"
	if ask.Skip {
		kind = "skip"
	}
	edits := append(answerGroupEdits(g), invitationEdits(g["id"], env.Viewer, kind, people, env.Now)...)
	counted := 0
	if !runs && kind == "invitation" {
		counted = len(people)
	}
	ids, err := iv.writeGuests(ctx, actor, edits, g["id"], env.Viewer, people, nil, counted)
	if err != nil {
		return sentAnswer{}, err
	}
	slog.InfoContext(ctx, "invitations: sent", "viewer", env.Viewer, "group", g["id"], "kind", kind, "people", len(people))
	return sentAnswer{Result: ids[len(ids)-len(people)-1 : len(ids)-len(people)], Sent: len(people)}, nil
}

type guestMailAsk struct {
	Group   string   `json:"group"`
	Kind    string   `json:"kind"`
	To      []string `json:"to"`
	People  []string `json:"people"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
	Notify  bool     `json:"notify"`
}

var guestMailKinds = map[string]string{"reminder": "reminder", "message": "post", "update": "update", "cancel": "update", "thanks": "thanks"}

func (iv *Invitations) keepWords(ctx context.Context, m *Model, text string) (madeBytes, error) {
	kept, err := keepBytes(ctx, m, iv.pics.bucket, "text/plain", []byte(text))
	if err != nil {
		return madeBytes{}, fmt.Errorf("store the words: %w", err)
	}
	return kept, nil
}

func (iv *Invitations) guestMail(ctx context.Context, m *Model, env Env, actor access.Actor, ask guestMailAsk) (sentAnswer, error) {
	g, err := m.hostedList(ctx, env, ask.Group, "only the hosts mail the guest list")
	if err != nil {
		return sentAnswer{}, err
	}
	kind, ok := guestMailKinds[ask.Kind]
	if !ok {
		return sentAnswer{}, access.Invalid("kind is reminder, message, update, cancel or thanks, not %q", ask.Kind)
	}
	text := strings.TrimSpace(ask.Text)
	if len(text) > maxGuestWords {
		return sentAnswer{}, access.Invalid("the words run over %d characters", maxGuestWords)
	}
	if (ask.Kind == "reminder" || ask.Kind == "message" || ask.Kind == "thanks") && (strings.TrimSpace(ask.Subject) == "" || text == "") {
		return sentAnswer{}, access.Invalid("a subject and some words, please")
	}
	if ask.Kind == "thanks" {
		from, _, _, spans := mail.Span(g["start"], g["end"], School)
		if g["status"] != "open" || !spans || env.Now.Before(from) {
			return sentAnswer{}, access.Invalid("a thank-you note goes once the event has begun")
		}
	}
	people := []string{}
	for _, p := range slices.Sorted(maps.Keys(m.copiesOf(g["id"]))) {
		if ask.Kind != "cancel" && m.keptOff(g, p) {
			continue
		}
		answer := m.answerOf(g, p)
		word := answer
		if word == "" {
			word = "none"
		}
		switch {
		case ask.Kind == "cancel":
		case ask.Kind == "update" && answer == "no":
			continue
		case ask.Kind == "update":
		case !slices.Contains(ask.To, word) && !slices.Contains(ask.People, p):
			continue
		}
		people = append(people, p)
	}
	if ask.Kind == "cancel" && !ask.Notify {
		people = nil
	}
	var words madeBytes
	if len(people) > 0 && text != "" {
		if words, err = iv.keepWords(ctx, m, text); err != nil {
			return sentAnswer{}, err
		}
	}
	_, err = serverBuildFor(ctx, iv.s, actor, invitationsJob, func(m *Model, w *pendingWrites) error {
		if ask.Kind == "cancel" {
			cells := map[string]any{"status": "cancelled"}
			if now, _ := m.Table("GROUP").Get(g["id"]); now["status"] == "pending" {
				cells["listed"] = false
				alone, err := m.passes(ctx, serverEnv(invitationsJob, env.Now), "GROUP", g["id"], "(event_alone @row)")
				if err != nil {
					return err
				}
				if !alone {
					cells["visible_to"] = ""
				}
			}
			w.add(Edit{Set: g["id"], Cells: cells})
		}
		if len(people) == 0 {
			return nil
		}
		msg := map[string]any{"kind": kind, "group": g["id"], "from_person": env.Viewer}
		if s := strings.TrimSpace(ask.Subject); s != "" {
			msg["subject"] = s
		}
		if text != "" {
			var err error
			if msg["content"], err = w.content(m, words); err != nil {
				return err
			}
		}
		w.edits = append(w.edits, queuedMail(msg, people, env.Now)...)
		return nil
	})
	if err != nil {
		return sentAnswer{}, err
	}
	going := slices.DeleteFunc(people, func(p string) bool {
		_, shown := m.Shown("PERSON").Get(p)
		return !shown
	})
	slog.InfoContext(ctx, "invitations: guest list mailed", "viewer", env.Viewer, "group", g["id"], "kind", ask.Kind, "people", len(going))
	return sentAnswer{Result: []string{}, Sent: len(going)}, nil
}

type answerGroupsAsk struct {
	Group string `json:"group"`
}

type answerGroupsAnswer struct {
	Yes   string `json:"rsvp_yes"`
	No    string `json:"rsvp_no"`
	Maybe string `json:"rsvp_maybe"`
}

func (iv *Invitations) makeAnswerGroups(ctx context.Context, m *Model, env Env, _ access.Actor, ask answerGroupsAsk) (answerGroupsAnswer, error) {
	g, err := m.guestList(ctx, env, ask.Group)
	if err != nil {
		return answerGroupsAnswer{}, err
	}
	if _, err := iv.giveAnswerGroups(ctx, g["id"]); err != nil {
		return answerGroupsAnswer{}, err
	}
	g, _ = iv.s.Model().Table("GROUP").Get(ask.Group)
	return answerGroupsAnswer{Yes: g["rsvp_yes"], No: g["rsvp_no"], Maybe: g["rsvp_maybe"]}, nil
}

type guestAsk struct {
	Person string `json:"person"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Child  bool   `json:"child"`
}

type addGuestsAsk struct {
	Group   string     `json:"group"`
	People  []guestAsk `json:"people"`
	GuestOf string     `json:"guest_of"`
	Family  bool       `json:"family"`
	Answer  string     `json:"answer"`
	Send    bool       `json:"send"`
}

func (iv *Invitations) addGuests(ctx context.Context, m *Model, env Env, actor access.Actor, ask addGuestsAsk) (sentAnswer, error) {
	g, err := m.guestList(ctx, env, ask.Group)
	if err != nil {
		return sentAnswer{}, err
	}
	runs, err := m.runsList(ctx, env, g["id"])
	if err != nil {
		return sentAnswer{}, err
	}
	if !runs {
		others, err := m.passes(ctx, env, "GROUP", g["id"], "(invites_guests @row @viewer)")
		if err != nil {
			return sentAnswer{}, err
		}
		if !others {
			return sentAnswer{}, access.Forbidden("only the hosts add people to this guest list")
		}
		if ask.GuestOf != "" {
			family, err := m.passes(ctx, env, "PERSON", ask.GuestOf, "(self_or_household @row)")
			if err != nil {
				return sentAnswer{}, err
			}
			if !family {
				return sentAnswer{}, access.Forbidden("a guest is brought by you or someone in your family")
			}
		}
	}
	if g["rsvp_style"] == "party" && ask.Answer != "" && !runs {
		return sentAnswer{}, access.Forbidden("use the RSVP on the invitation")
	}
	if ask.Answer != "" && ask.Answer != "yes" && !(runs && answerColumn(g, ask.Answer) != "") {
		return sentAnswer{}, access.Invalid("a guest is answered for as yes or not at all, not %q", ask.Answer)
	}
	if len(ask.People) == 0 {
		return sentAnswer{}, access.Invalid("name someone to add")
	}
	edits := answerGroupEdits(g)
	people := []string{}
	outside := []string{}
	addressed := map[string]bool{}
	for i, guest := range ask.People {
		if guest.Person != "" {
			visible, err := m.passes(ctx, env, "PERSON", guest.Person, "(person_visible @row)")
			if err != nil {
				return sentAnswer{}, err
			}
			if !visible {
				return sentAnswer{}, access.Missing("no person %s", guest.Person)
			}
			people = append(people, guest.Person)
			addressed[guest.Person] = m.addressOf(guest.Person) != ""
			continue
		}
		address := mail.Normalize(guest.Email)
		name := strings.Join(strings.Fields(guest.Name), " ")
		if address != "" && !mail.IsAddress(address) {
			return sentAnswer{}, access.Invalid("%q is not an address", guest.Email)
		}
		if address == "" && name == "" {
			return sentAnswer{}, access.Invalid("someone from outside needs a name or an address")
		}
		if p := m.personAt(address); address != "" && p != "" {
			people = append(people, p)
			addressed[p] = true
			continue
		}
		as := fmt.Sprintf("guest%d", i)
		edits = append(edits, guestPersonEdits(as, name, address, guest.Child)...)
		people = append(people, "@"+as)
		outside = append(outside, "@"+as)
		addressed["@"+as] = address != ""
	}
	if ask.Family && len(outside) > 1 {
		edits = append(edits, guestFamilyEdits(outside)...)
	}
	at := stamp(env.Now)
	added := []string{}
	restored := []string{}
	for _, p := range people {
		if !strings.HasPrefix(p, "@") {
			if row, ok := m.Table("MEMBER").Find(g["id"], p); ok {
				excluded := row["member"] == "excluded" || row["invited"] == "excluded"
				restore := row["member"] == "excluded" && runs
				ownGuest := row["member"] != "excluded" && row["guest_of"] == env.Viewer
				if g["kind"] != "activity" && row["member"] == "cancelled" {
					own, err := m.passes(ctx, env, "PERSON", p, "(self_or_household @row)")
					if err != nil {
						return sentAnswer{}, err
					}
					restore = runs || ownGuest || own
				}
				if g["kind"] == "activity" {
					if !excluded && m.effectivelyIn(g["id"], p) {
						continue
					}
					active := row["member"] == "yes" || row["invited"] == "yes" && row["member"] != "excluded"
					restore = (!excluded || runs || ownGuest) && !active
				}
				if restore {
					joined := guestMembership(g, env.Viewer, Edit{Set: row["id"], Cells: map[string]any{"member": "yes", "added_by": env.Viewer, "added": at}, server: runs})
					if g["kind"] == "activity" {
						if row["member"] == "excluded" {
							joined.Cells["member"] = ""
						}
						if !ownGuest {
							joined.Cells["guest_of"] = ""
							if ask.GuestOf != p {
								joined.Cells["guest_of"] = ask.GuestOf
							}
						}
					}
					edits = append(edits, joined)
					added = append(added, p)
					if g["kind"] != "activity" {
						restored = append(restored, p)
					}
				}
				continue
			}
			if m.effectivelyIn(g["id"], p) {
				continue
			}
		}
		row := map[string]any{"group": g["id"], "person": p, "member": "yes", "added_by": env.Viewer, "added": at}
		broughtBy := ask.GuestOf
		if broughtBy == "" && !runs && g["kind"] == "party" {
			person, _ := m.Table("PERSON").Get(p)
			if strings.HasPrefix(p, "@") || person["source"] == "guest" {
				broughtBy = env.Viewer
			}
		}
		if broughtBy != "" && broughtBy != p {
			row["guest_of"] = broughtBy
		}
		edits = append(edits, guestMembership(g, env.Viewer, Edit{Insert: "MEMBER", Row: row}))
		added = append(added, p)
	}
	if ask.Answer != "" {
		for _, p := range people {
			if !runs && !slices.Contains(added, p) && !slices.Contains(m.householdOf(env.Viewer), p) && !m.ownGuest(g["id"], p, env.Viewer) {
				return sentAnswer{}, access.Forbidden("%s is already on the guest list, and answers for themselves", m.nameOf(p))
			}
			edits = append(edits, m.answerEdits(g, p, ask.Answer, env.Viewer, env.Now)...)
		}
	}
	sending := []string{}
	if !runs || ask.Send {
		copies := m.currentCopies(g["id"])
		for _, p := range added {
			if _, sent := copies[p]; (!sent || slices.Contains(restored, p)) && addressed[p] {
				sending = append(sending, p)
			}
		}
	}
	if len(sending) > 0 {
		edits = append(edits, invitationEdits(g["id"], env.Viewer, "invitation", sending, env.Now)...)
	}
	counted := len(sending)
	if runs {
		counted = 0
	}
	_, err = iv.writeGuests(ctx, actor, edits, g["id"], env.Viewer, sending, restored, counted)
	if err != nil {
		return sentAnswer{}, err
	}
	slog.InfoContext(ctx, "invitations: guests added", "viewer", env.Viewer, "group", g["id"], "added", len(added), "sent", len(sending), "family", ask.Family && len(outside) > 1)
	return sentAnswer{Result: []string{}, Sent: len(sending)}, nil
}

func (m *Model) byToken(table, token string) (store.Row, bool) {
	if row, ok := m.Table(table).Find(token); ok {
		return row, true
	}
	if a, ok := m.Table("ALIAS").Find(strings.ToLower(token)); ok {
		return m.Table(table).Get(a["target"])
	}
	return nil, false
}

func notifies(m *Model, person, group string) bool {
	row, ok := m.Table("PERSON_SETTING").Find(person, "when", notifyHostsKey)
	return ok && slices.Contains(cells.SplitList(row["value"]), group)
}
