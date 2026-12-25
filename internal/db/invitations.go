package db

import (
	"cmp"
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
	notes    visitorLimits
	answers  visitorLimits
	started  atomic.Bool
	accounts *auth.Auth
}

func RegisterInvitations(mux, api *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens, config InvitationConfig) *Invitations {
	iv := &Invitations{s: s, pics: pics, config: config, in: s.Model().services.inbox(inviteInbox), kick: newWake(), limits: newVisitorLimits(visitorPerAddress), notes: newVisitorLimits(visitorPerAddress), answers: newVisitorLimits(visitorAnswers)}
	api.HandleFunc("POST /api/do/invite", modelAction(s, tokens, iv.invite))
	api.HandleFunc("POST /api/do/guest-mail", modelAction(s, tokens, iv.guestMail))
	api.HandleFunc("POST /api/do/add-guests", modelAction(s, tokens, iv.addGuests))
	api.HandleFunc("POST /api/do/remove-guest", modelAction(s, tokens, iv.removeGuest))
	api.HandleFunc("POST /api/do/change-guest-email", modelAction(s, tokens, iv.changeGuestEmail))
	api.HandleFunc("POST /api/do/preview-invitation", modelAction(s, tokens, iv.previewInvitation))
	api.HandleFunc("POST /api/do/answer", modelAction(s, tokens, iv.answer))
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

func (iv *Invitations) write(ctx context.Context, actor access.Actor, build func(*Model, *pendingWrites) error) (committed, error) {
	return serverBuildFor(ctx, iv.s, actor, invitationsJob, build)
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
	now := stamp(time.Now())
	for person, r := range out {
		row, ok := m.Table("MEMBER").Find(group, person)
		// Every copy sent now is older than a membership added later than now, so asking for a newer one never ends.
		if ok && r["created"] < row["added"] && row["added"] <= now {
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

var answerColumns = []struct{ column, word string }{{"rsvp_yes", "yes"}, {"rsvp_maybe", "maybe"}, {"rsvp_no", "no"}}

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

func (m *Model) sendInvitation(w *pendingWrites, group, from, kind string, people []string, counted bool, at time.Time) error {
	for i, p := range people {
		if slices.Contains(people[:i], p) {
			return access.Invalid("%s is named twice", m.nameOf(p))
		}
	}
	if counted {
		if err := m.mayInvite(group, from, len(people)); err != nil {
			return err
		}
	}
	w.edits = append(w.edits, invitationEdits(group, from, kind, people, at)...)
	return nil
}

type inviteAsk struct {
	Group  string   `json:"group"`
	People []string `json:"people"`
	Skip   bool     `json:"skip"`
	Again  bool     `json:"again"`
}

func (ask inviteAsk) kind() string {
	switch {
	case ask.Again:
		return "resend"
	case ask.Skip:
		return "skip"
	}
	return "invitation"
}

func (m *Model) sentBefore(g store.Row, runs bool, people []string) error {
	if !runs {
		return access.Forbidden("only the hosts send the invitation again")
	}
	if len(people) == 0 {
		return access.Invalid("name who to send it to again")
	}
	copies := m.currentCopies(g["id"])
	for _, p := range people {
		if _, sent := copies[p]; !sent || m.keptOff(g, p) {
			return access.Invalid("%s hasn't been sent the invitation; send it first", m.nameOf(p))
		}
		if m.addressOf(p) == "" {
			return access.Invalid("%s has no email address", m.nameOf(p))
		}
	}
	return nil
}

type sentAnswer struct {
	Result []string `json:"result"`
	Sent   int      `json:"sent"`
}

func (m *Model) broughtBy(g store.Row, person, viewer string) bool {
	row, ok := m.Table("MEMBER").Find(g["id"], person)
	return ok && (row["added_by"] == viewer || row["guest_of"] == viewer)
}

func (m *Model) stillToInvite(g store.Row, viewer string, runs bool, ask inviteAsk) ([]string, error) {
	pending := m.pendingOf(g["id"])
	people := ask.People
	if len(people) == 0 {
		if !runs {
			return nil, access.Forbidden("only the hosts send the invitation to everyone waiting for it")
		}
		people = pending
	}
	for _, p := range people {
		if !slices.Contains(pending, p) {
			return nil, access.Invalid("%s is not on the guest list waiting for the invitation", p)
		}
		if !runs && !m.broughtBy(g, p, viewer) {
			return nil, access.Forbidden("only the hosts send the invitation to people they did not add")
		}
	}
	if len(people) > 0 && ask.Skip && !runs {
		return nil, access.Forbidden("only the hosts mark the invitation sent without mailing it")
	}
	return people, nil
}

func (iv *Invitations) invite(ctx context.Context, _ *Model, env Env, actor access.Actor, ask inviteAsk) (sentAnswer, error) {
	people := ask.People
	done, err := iv.write(ctx, actor, func(m *Model, w *pendingWrites) error {
		g, err := m.guestList(ctx, env, ask.Group)
		if err != nil {
			return err
		}
		runs, err := m.runsList(ctx, env, g["id"])
		if err != nil {
			return err
		}
		if ask.Again {
			err = m.sentBefore(g, runs, people)
		} else {
			people, err = m.stillToInvite(g, env.Viewer, runs, ask)
		}
		if err != nil || len(people) == 0 {
			return err
		}
		w.edits = answerGroupEdits(g)
		return m.sendInvitation(w, g["id"], env.Viewer, ask.kind(), people, !runs, env.Now)
	})
	if err != nil {
		return sentAnswer{}, err
	}
	if len(people) == 0 {
		return sentAnswer{Result: []string{}}, nil
	}
	slog.InfoContext(ctx, "invitations: sent", "viewer", env.Viewer, "group", ask.Group, "kind", ask.kind(), "people", len(people))
	return sentAnswer{Result: []string{done.id("@mail")}, Sent: len(people)}, nil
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

func (m *Model) mailedList(ctx context.Context, env Env, ask guestMailAsk) (store.Row, error) {
	g, err := m.hostedList(ctx, env, ask.Group, "only the hosts mail the guest list")
	if err != nil {
		return nil, err
	}
	if ask.Kind == "thanks" {
		from, _, _, spans := mail.Span(g["start"], g["end"], School)
		if g["status"] != "open" || !spans || env.Now.Before(from) {
			return nil, access.Invalid("a thank-you note goes once the event has begun")
		}
	}
	return g, nil
}

func (m *Model) mailedBy(g store.Row, ask guestMailAsk) []string {
	people := []string{}
	for _, p := range slices.Sorted(maps.Keys(m.copiesOf(g["id"]))) {
		if ask.Kind != "cancel" && m.keptOff(g, p) {
			continue
		}
		answer := m.answerOf(g, p)
		switch ask.Kind {
		case "cancel":
		case "update":
			if answer == "no" {
				continue
			}
		default:
			if !slices.Contains(ask.To, cmp.Or(answer, "none")) && !slices.Contains(ask.People, p) {
				continue
			}
		}
		people = append(people, p)
	}
	return people
}

func (iv *Invitations) keepWords(ctx context.Context, m *Model, text string) (madeBytes, error) {
	kept, err := keepBytes(ctx, m, iv.pics.bucket, "text/plain", []byte(text))
	if err != nil {
		return madeBytes{}, fmt.Errorf("store the words: %w", err)
	}
	return kept, nil
}

func (iv *Invitations) guestMail(ctx context.Context, m *Model, env Env, actor access.Actor, ask guestMailAsk) (sentAnswer, error) {
	if _, err := m.mailedList(ctx, env, ask); err != nil {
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
	mailing := ask.Kind != "cancel" || ask.Notify
	var words madeBytes
	if mailing && text != "" {
		var err error
		if words, err = iv.keepWords(ctx, m, text); err != nil {
			return sentAnswer{}, err
		}
	}
	sent := 0
	_, err := iv.write(ctx, actor, func(m *Model, w *pendingWrites) error {
		g, err := m.mailedList(ctx, env, ask)
		if err != nil {
			return err
		}
		if ask.Kind == "cancel" {
			cells := map[string]any{"status": "cancelled"}
			if g["status"] == "pending" {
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
		people := []string{}
		if mailing {
			people = m.mailedBy(g, ask)
		}
		if len(people) == 0 {
			return nil
		}
		for _, p := range people {
			if _, shown := m.Shown("PERSON").Get(p); shown {
				sent++
			}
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
	slog.InfoContext(ctx, "invitations: guest list mailed", "viewer", env.Viewer, "group", ask.Group, "kind", ask.Kind, "people", sent)
	return sentAnswer{Result: []string{}, Sent: sent}, nil
}

type answerAsk struct {
	Group  string `json:"group"`
	Person string `json:"person"`
	Answer string `json:"answer"`
}

func (iv *Invitations) answer(ctx context.Context, _ *Model, env Env, actor access.Actor, ask answerAsk) (struct{}, error) {
	_, err := commitEdits(ctx, iv.s, actor, env, "answer", func(m *Model, w *pendingWrites) error {
		g, err := m.guestList(ctx, env, ask.Group)
		if err != nil {
			return err
		}
		// Checked before the answer held is read, so a caller who may not answer for them learns nothing of it.
		if ask.Person != env.Viewer && g["rsvp_yes"] != "" {
			if err := m.Authorize(env, Change{Table: "MEMBER", New: store.Row{"group": g["rsvp_yes"], "person": ask.Person, "member": "yes", "added_by": env.Viewer}}); err != nil {
				return err
			}
		}
		return m.stageAnswer(w, env, g, ask)
	})
	if err != nil {
		return struct{}{}, err
	}
	slog.InfoContext(ctx, "invitations: answered", "viewer", env.Viewer, "for", ask.Person, "group", ask.Group, "answer", ask.Answer)
	return struct{}{}, nil
}

// Hiding is each person's own, so answering for someone else leaves theirs alone. A past event keeps its answers whatever hides or shows it.
func (m *Model) stageAnswer(w *pendingWrites, env Env, g store.Row, ask answerAsk) error {
	hidden, hides := m.Table("MEMBER").Find(g["hidden_for"], ask.Person)
	hides = hides && ask.Person == env.Viewer
	over := g["kind"] == "event" && passed(g, env.Now)
	mine := map[string]any{"person": ask.Person, "member": "yes", "added_by": env.Viewer}
	if ask.Answer == "hidden" {
		if !over {
			w.edits = append(w.edits, m.clearAnswerEdits(g, ask.Person)...)
		}
		if !hides {
			mine["group"] = g["hidden_for"]
			w.add(Edit{Insert: "MEMBER", Row: mine})
		}
		return nil
	}
	if hides {
		w.add(Edit{Delete: hidden["id"]})
	}
	if ask.Answer == "" {
		if !over || !hides {
			w.edits = append(w.edits, m.clearAnswerEdits(g, ask.Person)...)
		}
		return nil
	}
	column := answerColumn(g, ask.Answer)
	if column == "" {
		return access.Invalid("an answer is yes, no, maybe when offered, hidden, or blank, not %q", ask.Answer)
	}
	if m.answerOf(g, ask.Person) == ask.Answer {
		return nil
	}
	if ask.Person != env.Viewer && g[column] == "" {
		return access.Forbidden("This guest list takes answers once its invitation goes out.")
	}
	for _, e := range answerGroupEdits(g) {
		w.server(e)
	}
	mine["group"] = cmp.Or(g[column], "@"+column)
	w.add(Edit{Insert: "MEMBER", Row: mine})
	return nil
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

func (iv *Invitations) addGuests(ctx context.Context, _ *Model, env Env, actor access.Actor, ask addGuestsAsk) (sentAnswer, error) {
	added, sent := 0, 0
	_, err := iv.write(ctx, actor, func(m *Model, w *pendingWrites) error {
		var err error
		added, sent, err = m.addGuests(ctx, w, env, ask)
		return err
	})
	if err != nil {
		return sentAnswer{}, err
	}
	slog.InfoContext(ctx, "invitations: guests added", "viewer", env.Viewer, "group", ask.Group, "added", added, "sent", sent, "family", ask.Family)
	return sentAnswer{Result: []string{}, Sent: sent}, nil
}

func (m *Model) addGuests(ctx context.Context, w *pendingWrites, env Env, ask addGuestsAsk) (added, sent int, err error) {
	g, err := m.guestList(ctx, env, ask.Group)
	if err != nil {
		return 0, 0, err
	}
	runs, err := m.runsList(ctx, env, g["id"])
	if err != nil {
		return 0, 0, err
	}
	if !runs {
		others, err := m.passes(ctx, env, "GROUP", g["id"], "(invites_guests @row @viewer)")
		if err != nil {
			return 0, 0, err
		}
		if !others {
			return 0, 0, access.Forbidden("only the hosts add people to this guest list")
		}
		if ask.GuestOf != "" {
			family, err := m.passes(ctx, env, "PERSON", ask.GuestOf, "(in @row (household @viewer))")
			if err != nil {
				return 0, 0, err
			}
			if !family {
				return 0, 0, access.Forbidden("a guest is brought by you or someone in your family")
			}
		}
	}
	if g["rsvp_style"] == "party" && ask.Answer != "" && !runs {
		return 0, 0, access.Forbidden("use the RSVP on the invitation")
	}
	if ask.Answer != "" && ask.Answer != "yes" && !(runs && answerColumn(g, ask.Answer) != "") {
		return 0, 0, access.Invalid("a guest is answered for as yes or not at all, not %q", ask.Answer)
	}
	if len(ask.People) == 0 {
		return 0, 0, access.Invalid("name someone to add")
	}
	w.edits = answerGroupEdits(g)
	people := []string{}
	outside := []string{}
	addressed := map[string]bool{}
	add := func(p string, mailed bool) {
		if _, named := addressed[p]; !named {
			people = append(people, p)
		}
		addressed[p] = mailed
	}
	directory := []string{}
	for _, guest := range ask.People {
		if guest.Person != "" {
			directory = append(directory, guest.Person)
		}
	}
	slices.Sort(directory)
	visible, err := m.visibleIDs(ctx, env, "PERSON", " (person_visible @r)", slices.Compact(directory))
	if err != nil {
		return 0, 0, err
	}
	for i, guest := range ask.People {
		if guest.Person != "" {
			if !visible[guest.Person] {
				return 0, 0, access.Missing("no person %s", guest.Person)
			}
			add(guest.Person, m.addressOf(guest.Person) != "")
			continue
		}
		address := mail.Normalize(guest.Email)
		name := strings.Join(strings.Fields(guest.Name), " ")
		if address != "" && !mail.IsAddress(address) {
			return 0, 0, access.Invalid("%q is not an address", guest.Email)
		}
		if address == "" && name == "" {
			return 0, 0, access.Invalid("someone from outside needs a name or an address")
		}
		if p := m.personAt(address); address != "" && p != "" {
			add(p, true)
			continue
		}
		as := fmt.Sprintf("guest%d", i)
		w.edits = append(w.edits, guestPersonEdits(as, name, address, guest.Child)...)
		outside = append(outside, "@"+as)
		add("@"+as, address != "")
	}
	if ask.Family && len(outside) > 1 {
		w.edits = append(w.edits, guestFamilyEdits(outside)...)
	}
	at := stamp(env.Now)
	joining := []string{}
	restored := []string{}
	for _, p := range people {
		if !strings.HasPrefix(p, "@") {
			if row, ok := m.Table("MEMBER").Find(g["id"], p); ok {
				excluded := row["member"] == "excluded" || row["invited"] == "excluded"
				restore := row["member"] == "excluded" && runs
				ownGuest := row["member"] != "excluded" && row["guest_of"] == env.Viewer
				if g["kind"] != "activity" && row["member"] == "cancelled" {
					own, err := m.passes(ctx, env, "PERSON", p, "(in @row (household @viewer))")
					if err != nil {
						return 0, 0, err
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
					w.edits = append(w.edits, joined)
					joining = append(joining, p)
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
		w.edits = append(w.edits, guestMembership(g, env.Viewer, Edit{Insert: "MEMBER", Row: row}))
		joining = append(joining, p)
	}
	if ask.Answer != "" {
		for _, p := range people {
			if !runs && !slices.Contains(joining, p) && !slices.Contains(m.householdOf(env.Viewer), p) && !m.ownGuest(g["id"], p, env.Viewer) {
				return 0, 0, access.Forbidden("%s is already on the guest list, and answers for themselves", m.nameOf(p))
			}
			w.edits = append(w.edits, m.answerEdits(g, p, ask.Answer, env.Viewer, env.Now)...)
		}
	}
	sending := []string{}
	if !runs || ask.Send {
		copies := m.currentCopies(g["id"])
		for _, p := range joining {
			if _, sent := copies[p]; (!sent || slices.Contains(restored, p)) && addressed[p] {
				sending = append(sending, p)
			}
		}
	}
	if len(sending) > 0 {
		if err := m.sendInvitation(w, g["id"], env.Viewer, "invitation", sending, !runs, env.Now); err != nil {
			return 0, 0, err
		}
	}
	return len(joining), len(sending), nil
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
