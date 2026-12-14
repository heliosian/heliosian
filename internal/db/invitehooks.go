package db

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/mail"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

type extCopy struct {
	recipient, group store.Row
	person           string
}

func (m *Model) invitedGroup(token string) (store.Row, store.Row, bool) {
	rcp, ok := m.byToken("RECIPIENT", token)
	if !ok {
		return nil, nil, false
	}
	msg, _ := m.Table("MESSAGE").Get(rcp["message"])
	g, ok := m.Table("GROUP").Get(msg["group"])
	if !ok || !slices.Contains(guestListKinds, g["kind"]) || g["status"] == "closed" {
		return nil, nil, false
	}
	return rcp, g, true
}

func (iv *Invitations) extCopy(r *http.Request) (extCopy, error) {
	rcp, g, ok := iv.s.Model().invitedGroup(r.PathValue("token"))
	if !ok {
		return extCopy{}, access.Missing("that invitation is not here")
	}
	if !iv.s.Model().onList(g, rcp["person"]) {
		return extCopy{}, access.Missing("that invitation is not here")
	}
	return extCopy{recipient: rcp, group: g, person: rcp["person"]}, nil
}

func (iv *Invitations) extAnswering(r *http.Request) (extCopy, error) {
	c, err := iv.extCopy(r)
	if err != nil {
		return c, err
	}
	if c.group["rsvp_style"] == "party" {
		return extCopy{}, access.Forbidden("use the RSVP on the invitation")
	}
	if c.group["kind"] == "event" && passed(c.group, time.Now()) {
		return extCopy{}, access.Forbidden("this event has passed")
	}
	return c, nil
}

type extPerson struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Answer string `json:"answer,omitempty"`
	Kid    bool   `json:"kid,omitempty"`
}

type extView struct {
	Title       string        `json:"title"`
	Day         string        `json:"day"`
	Start       string        `json:"start,omitempty"`
	Hours       string        `json:"hours,omitempty"`
	Location    string        `json:"location,omitempty"`
	Place       string        `json:"place,omitempty"`
	Description string        `json:"description,omitempty"`
	Hosts       []string      `json:"hosts"`
	Name        string        `json:"name"`
	Key         string        `json:"key"`
	Kid         bool          `json:"kid,omitempty"`
	Answer      string        `json:"answer,omitempty"`
	Guests      bool          `json:"guests"`
	Brought     []extPerson   `json:"brought"`
	Family      []extPerson   `json:"family"`
	Past        bool          `json:"past,omitempty"`
	Cancelled   bool          `json:"cancelled,omitempty"`
	Flyer       string        `json:"flyer,omitempty"`
	Theme       string        `json:"theme,omitempty"`
	Envelope    string        `json:"envelope,omitempty"`
	Seal        string        `json:"seal,omitempty"`
	Liner       string        `json:"liner,omitempty"`
	Design      string        `json:"design,omitempty"`
	CardPicture string        `json:"cardPicture,omitempty"`
	Backdrop    string        `json:"backdrop,omitempty"`
	HostedBy    string        `json:"hostedBy,omitempty"`
	Subtitle    string        `json:"subtitle,omitempty"`
	Maybe       bool          `json:"maybe,omitempty"`
	Calendar    string        `json:"calendar,omitempty"`
	Pages       []extPage     `json:"pages"`
	Notes       []extNote     `json:"notes"`
	Questions   []extQuestion `json:"questions"`
	Sold        []extSold     `json:"sold,omitempty"`
	SeatRSVP    string        `json:"seatRsvp,omitempty"`
	SignIn      bool          `json:"signIn,omitempty"`
	SeatPreview *seatRSVP     `json:"seatPreview,omitempty"`
	Replies     []extReply    `json:"replies"`
	FamilyGroup *extFamily    `json:"familyGroup,omitempty"`
}

func (iv *Invitations) extFlyer(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extCopy(r)
	if err != nil || c.group["flyer"] == "" {
		http.NotFound(w, r)
		return
	}
	raw, kind, err := iv.s.Model().contentBytes(r.Context(), iv.pics.bucket, c.group["flyer"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Write(raw)
}

func (iv *Invitations) extPicture(w http.ResponseWriter, r *http.Request) {
	part := r.PathValue("part")
	c, err := iv.extCopy(r)
	if err != nil || (part != "card" && part != "backdrop") || c.group[part+"_picture"] == "" {
		http.NotFound(w, r)
		return
	}
	raw, kind, err := iv.s.Model().contentBytes(r.Context(), iv.pics.bucket, c.group[part+"_picture"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Write(raw)
}

func (m *Model) broughtGuests(g store.Row, person string) []string {
	out := []string{}
	for _, row := range m.Table("MEMBER").Referencing("group", g["id"]) {
		if row["guest_of"] == person && m.effectivelyIn(g["id"], row["person"]) {
			out = append(out, row["person"])
		}
	}
	return out
}

// guestsMayInvite applies invites_guests to a group and person the caller already resolved.
// The signed-in query also requires that person to read the group, and an invitation link does not.
func (m *Model) guestsMayInvite(ctx context.Context, g store.Row, person string, now time.Time) (bool, error) {
	tree, err := readSexp("(invites_guests @row @viewer)")
	if err != nil {
		return false, err
	}
	group, _ := Lookup("GROUP")
	rule, err := newCompiler(true).cond(tree, &scope{table: group, name: "row"})
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	r := m.newRun(Env{Viewer: person, Now: now})
	r.ctx, r.cancel, r.limited = ctx, cancel, true
	ok := rule.eval(&frame{table: group, row: g, name: "row", run: r})
	if err := context.Cause(ctx); err != nil {
		return false, err
	}
	return ok, nil
}

func (iv *Invitations) extView(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extCopy(r)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	m := iv.s.Model()
	g := c.group
	now := time.Now()
	guests, err := m.guestsMayInvite(r.Context(), g, c.person, now)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	base := "/open/ext/" + r.PathValue("token")
	view := m.eventView(g, now, func(part string) string { return base + "/picture/" + part }, func(p store.Row) string {
		return base + "/page/" + p["id"] + "/picture?c=" + p["picture"]
	})
	view.Name, view.Key, view.Kid, view.Answer, view.Guests = m.nameOf(c.person), c.person, m.isKid(c.person), m.answerOf(g, c.person), guests
	view.Questions, view.Replies, view.FamilyGroup = m.extQuestions(g, c.person)
	view.Notes = m.notesFor(g, c.person)
	if g["flyer"] != "" {
		view.Flyer = "/open/ext/" + r.PathValue("token") + "/flyer"
	}
	for _, p := range m.householdOnList(g, c.person)[1:] {
		view.Family = append(view.Family, extPerson{Key: p, Name: m.nameOf(p), Answer: m.answerOf(g, p), Kid: m.isKid(p)})
	}
	for _, p := range m.broughtGuests(g, c.person) {
		view.Brought = append(view.Brought, extPerson{Key: p, Name: m.nameOf(p), Answer: m.answerOf(g, p), Kid: m.isKid(p)})
	}
	iv.noteOpened(r.Context(), m, g, c.person)
	serve.Write(w, r, http.StatusOK, view)
}

type extPage struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Background string `json:"background,omitempty"`
	Picture    string `json:"picture,omitempty"`
}

func (m *Model) invitePages(g store.Row) []store.Row {
	rows := slices.Clone(m.Table("INVITE_PAGE").Referencing("group", g["id"]))
	slices.SortFunc(rows, func(a, b store.Row) int { return store.CompareKeys(a["order"], b["order"]) })
	return rows
}

func (iv *Invitations) extPagePicture(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extCopy(r)
	page, ok := iv.s.Model().Table("INVITE_PAGE").Get(r.PathValue("page"))
	if err != nil || !ok || page["group"] != c.group["id"] || page["picture"] == "" {
		http.NotFound(w, r)
		return
	}
	raw, kind, err := iv.s.Model().contentBytes(r.Context(), iv.pics.bucket, page["picture"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Write(raw)
}

func (m *Model) eventView(g store.Row, now time.Time, picture func(part string) string, pagePicture func(page store.Row) string) extView {
	day, hours := dayAndHours(g)
	view := extView{
		Title: g["name"], Day: day, Hours: hours, Location: g["location"], Place: g["place"], Description: withoutMarkers(g["description"]), Hosts: m.namesOf(m.hostsOf(g)),
		Brought: []extPerson{}, Family: []extPerson{}, Pages: []extPage{}, Notes: []extNote{}, Questions: []extQuestion{}, Replies: []extReply{},
		Past: passed(g, now), Cancelled: g["status"] == "cancelled", Theme: g["theme"], Envelope: g["envelope"], Maybe: g["maybe"] == "Yes",
		Seal: g["seal"], Liner: g["liner"], Design: g["design"], HostedBy: g["hosted_by"], Subtitle: g["subtitle"], Start: g["start"],
	}
	for part, into := range map[string]*string{"card": &view.CardPicture, "backdrop": &view.Backdrop} {
		if g[part+"_picture"] != "" {
			*into = picture(part)
		}
	}
	if from, until, allDay, ok := mail.Span(g["start"], g["end"], School); ok {
		view.Calendar = mail.Event{Start: from, End: until, AllDay: allDay, Summary: eventTitle(g), Description: strings.TrimSpace(g["subtitle"] + "\n\n" + linkWords(withoutMarkers(g["description"]))), Location: whereWords(g)}.GoogleLink()
	}
	for _, p := range m.invitePages(g) {
		page := extPage{ID: p["id"], Title: p["title"], Body: p["body"], Background: p["background"]}
		if p["picture"] != "" {
			page.Picture = pagePicture(p)
		}
		view.Pages = append(view.Pages, page)
	}
	return view
}

type previewAsk struct {
	Group string `json:"group"`
}

func (iv *Invitations) previewInvitation(ctx context.Context, m *Model, env Env, actor access.Actor, ask previewAsk) (extView, error) {
	g, err := m.guestList(ctx, env, ask.Group)
	if err != nil {
		return extView{}, err
	}
	runs, err := m.passes(ctx, env, "GROUP", g["id"], "(runs_list @row)")
	if err != nil {
		return extView{}, err
	}
	if !runs {
		return extView{}, access.Forbidden("only the hosts preview their invitation")
	}
	view := m.eventView(g, env.Now, func(part string) string {
		return "/api/blob/" + g["id"] + "/" + part + "_picture?c=" + g[part+"_picture"]
	}, func(p store.Row) string {
		return "/api/blob/" + p["id"] + "/picture?c=" + p["picture"]
	})
	if g["rsvp_style"] == "party" {
		view.SeatPreview = &seatRSVP{Limit: seatLimit, Donation: m.seatDonationOptions(g)}
		return view, nil
	}
	view.Name, view.Key = "Piper McBird", "preview-piper"
	view.Guests = g["kind"] != "activity" && g["join"] == "others"
	view.Questions = m.questionViews(g)
	view.Family = append(view.Family, extPerson{Key: "preview-wren", Name: "Wren McBird"})
	if m.hasKids(g, view.Questions) {
		view.Family = append(view.Family, extPerson{Key: "preview-jay", Name: "Jay McBird", Kid: true}, extPerson{Key: "preview-raven", Name: "Raven McBird", Kid: true})
	}
	view.FamilyGroup = &extFamily{ID: "preview-family", Name: "The McBirds"}
	return view, nil
}

func (m *Model) hasKids(g store.Row, questions []extQuestion) bool {
	for _, q := range questions {
		if q.Asked == "kids" || q.Asked == "adults" {
			return true
		}
	}
	for _, row := range m.effectiveRows(g["id"]) {
		if m.isKid(row["person"]) {
			return true
		}
	}
	for person := range m.copiesOf(g["id"]) {
		if m.isKid(person) {
			return true
		}
	}
	return false
}

func (iv *Invitations) noteOpened(ctx context.Context, m *Model, g store.Row, person string) {
	at := stamp(time.Now())
	edit := Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": person, "opened": at}}
	if row, ok := m.Table("MEMBER").Find(g["id"], person); ok {
		if row["opened"] != "" {
			return
		}
		edit = Edit{Set: row["id"], Cells: map[string]any{"opened": at}}
	}
	if _, err := iv.write(ctx, access.Actor{Email: m.addressOf(person)}, []Edit{edit}); err != nil {
		slog.ErrorContext(ctx, "invitations: opened not noted", "group", g["id"], "person", person, "error", err)
	}
}

func (iv *Invitations) extAnswer(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extAnswering(r)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	var body struct {
		Answer string `json:"answer"`
		Key    string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, queryLimit)).Decode(&body); err != nil {
		serve.Error(w, r, access.Invalid("send {\"answer\": \"yes\"}: %v", err))
		return
	}
	if body.Answer != "" && answerColumn(c.group, body.Answer) == "" {
		serve.Error(w, r, access.Invalid("an answer is yes, no, maybe when offered, or blank, not %q", body.Answer))
		return
	}
	m := iv.s.Model()
	subject := c.person
	if body.Key != "" && body.Key != c.person {
		if !slices.Contains(m.householdOnList(c.group, c.person), body.Key) && !slices.Contains(m.broughtGuests(c.group, c.person), body.Key) {
			serve.Error(w, r, access.Forbidden("you answer for yourself, your family and your guests"))
			return
		}
		subject = body.Key
	}
	edits := append(answerGroupEdits(c.group), m.answerEdits(c.group, subject, body.Answer, c.person, time.Now())...)
	if _, err := iv.write(r.Context(), access.Actor{Email: m.addressOf(c.person)}, edits); err != nil {
		serve.Error(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "invitations: answered from outside", "person", c.person, "for", subject, "group", c.group["id"], "answer", body.Answer)
	w.WriteHeader(http.StatusNoContent)
}

func (iv *Invitations) extGuest(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extAnswering(r)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	may, err := iv.s.Model().guestsMayInvite(r.Context(), c.group, c.person, time.Now())
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	if !may {
		serve.Error(w, r, access.Forbidden("the hosts add the guests to this one"))
		return
	}
	var body struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Child bool   `json:"child"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, queryLimit)).Decode(&body); err != nil {
		serve.Error(w, r, access.Invalid("send {\"name\": \"…\", \"email\": \"…\", \"child\": false}: %v", err))
		return
	}
	m := iv.s.Model()
	name := strings.Join(strings.Fields(body.Name), " ")
	address := mail.Normalize(body.Email)
	if name == "" {
		serve.Error(w, r, access.Invalid("a guest needs a name"))
		return
	}
	if address != "" && (mail.AddressOf(address) != address || !strings.Contains(address, "@")) {
		serve.Error(w, r, access.Invalid("%q is not an address", body.Email))
		return
	}
	at := time.Now()
	edits := []Edit{}
	guest := ""
	if address != "" {
		if row, ok := m.Table("PERSON_EMAIL").Find(address, "Yes"); ok {
			guest = row["person"]
		}
	}
	if guest == "" {
		row := map[string]any{"source": "guest", "name_long_override": name}
		if body.Child {
			row["child"] = true
		}
		edits = append(edits, Edit{Insert: "PERSON", As: "guest", Row: row})
		if address != "" {
			edits = append(edits, Edit{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@guest", "address": address, "primary": true, "source": "guest"}})
		}
		guest = "@guest"
	} else if m.onList(c.group, guest) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	join := guestMembership(c.group, c.person, Edit{Insert: "MEMBER", Row: map[string]any{"group": c.group["id"], "person": guest, "member": "yes", "guest_of": c.person, "added_by": c.person, "added": stamp(at)}})
	if row, ok := m.Table("MEMBER").Find(c.group["id"], guest); ok && c.group["kind"] == "activity" {
		ownGuest := row["guest_of"] == c.person
		if memberAs(row) == "excluded" || row["invited"] == "excluded" && !ownGuest {
			serve.Error(w, r, access.Forbidden("the hosts kept this person off the guest list"))
			return
		}
		join.Set, join.Insert, join.Cells, join.Row = row["id"], "", join.Row, nil
		delete(join.Cells, "group")
		delete(join.Cells, "person")
	}
	if row, ok := m.Table("MEMBER").Find(c.group["id"], guest); ok && c.group["kind"] != "activity" {
		if memberAs(row) == "excluded" || memberAs(row) == "cancelled" && row["guest_of"] != c.person {
			serve.Error(w, r, access.Forbidden("the hosts kept this person off the guest list"))
			return
		}
		if memberAs(row) == "cancelled" {
			join = guestMembership(c.group, c.person, Edit{Set: row["id"], Cells: map[string]any{"member": "yes"}})
		}
	}
	edits = append(edits, join)
	actor := access.Actor{Email: m.addressOf(c.person)}
	sending := []string{}
	if address != "" && m.copiesOf(c.group["id"])[guest] == nil {
		edits = append(edits, invitationEdits(c.group["id"], c.person, "invitation", []string{guest}, at)...)
		sending = append(sending, guest)
	}
	_, err = iv.writeGuests(r.Context(), actor, edits, c.group["id"], c.person, sending, nil, len(sending))
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "invitations: guest brought from outside", "person", c.person, "group", c.group["id"])
	w.WriteHeader(http.StatusNoContent)
}

func (iv *Invitations) extRemoveGuest(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extAnswering(r)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, queryLimit)).Decode(&body); err != nil {
		serve.Error(w, r, access.Invalid("send {\"key\": \"…\"}: %v", err))
		return
	}
	_, err = iv.s.Transact(r.Context(), access.Actor{Email: iv.s.Model().addressOf(c.person)}, func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		recipient, g, ok := m.invitedGroup(r.PathValue("token"))
		if !ok {
			return access.Missing("no invitation")
		}
		row, ok := m.Table("MEMBER").Find(g["id"], body.Key)
		if !ok || row["guest_of"] != recipient["person"] {
			return access.Missing("no guest of yours %s", body.Key)
		}
		if _, err := stageEdits(iv.s, tx, Env{System: invitationsJob, Now: time.Now()}, m.clearAnswerEdits(g, body.Key), "remove guest answers", true); err != nil {
			return err
		}
		_, err := stageGuestRemoval(iv.s, tx, Env{Viewer: recipient["person"], Now: time.Now()}, g, body.Key)
		return err
	})
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (iv *Invitations) replyTag(recipients string) (string, bool) {
	want := mail.Normalize(mail.AddressOf(iv.config.ReplyTo))
	for _, rcpt := range strings.Split(recipients, ",") {
		local, domain, _ := strings.Cut(mail.Normalize(mail.AddressOf(rcpt)), "@")
		base, tag, _ := strings.Cut(local, "+")
		if base+"@"+domain == want {
			return tag, true
		}
	}
	return "", false
}

func (m *Model) replyRecipient(tag string) (store.Row, bool) {
	if raw, err := hex.DecodeString(tag); err == nil {
		if row, ok := m.Table("RECIPIENT").Find(string(raw)); ok {
			return row, true
		}
	}
	return m.byToken("RECIPIENT", tag)
}

func (iv *Invitations) replies(w http.ResponseWriter, r *http.Request) {
	if iv.config.SigningKey == "" {
		http.Error(w, "replies are not set up", http.StatusNotFound)
		return
	}
	fields, err := mail.Notification(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := mail.VerifyNotification(iv.config.SigningKey, fields, time.Now()); err != nil {
		slog.WarnContext(r.Context(), "invitations: reply notification refused", "error", err)
		http.Error(w, "signature", http.StatusNotAcceptable)
		return
	}
	tag, ok := iv.replyTag(fields["recipient"])
	if !ok {
		w.WriteHeader(http.StatusOK)
		return
	}
	raw := []byte(fields["body-mime"])
	reply, err := mail.ParseReply(raw)
	if err != nil {
		slog.InfoContext(r.Context(), "invitations: mail received is not a reply", "from", fields["from"], "subject", fields["subject"], "error", err)
		w.WriteHeader(http.StatusOK)
		return
	}
	lines, _ := mail.SplitMessage(raw)
	from := mail.Normalize(mail.AddressOf(mail.Header(lines, "from")))
	log := slog.With("from", from, "uid", reply.UID, "attendee", reply.Email, "standing", reply.Standing)
	if reason := mail.Authenticated(lines); reason != "" {
		log.WarnContext(r.Context(), "invitations: reply not authenticated", "reason", reason)
		w.WriteHeader(http.StatusOK)
		return
	}
	m := iv.s.Model()
	rcp, ok := m.replyRecipient(tag)
	if !ok {
		log.WarnContext(r.Context(), "invitations: reply to an address no copy carries")
		w.WriteHeader(http.StatusOK)
		return
	}
	person := rcp["person"]
	if m.personAt(from) != person || mail.Normalize(reply.Email) != from {
		log.WarnContext(r.Context(), "invitations: reply from someone else", "person", person)
		w.WriteHeader(http.StatusOK)
		return
	}
	answer := map[string]string{"ACCEPTED": "yes", "DECLINED": "no"}[reply.Standing]
	if answer == "" {
		log.InfoContext(r.Context(), "invitations: reply changes nothing")
		w.WriteHeader(http.StatusOK)
		return
	}
	msg, _ := m.Table("MESSAGE").Get(rcp["message"])
	g, ok := m.Table("GROUP").Get(msg["group"])
	if !ok {
		w.WriteHeader(http.StatusOK)
		return
	}
	if g["rsvp_style"] == "party" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if g["kind"] == "event" && passed(g, time.Now()) {
		log.InfoContext(r.Context(), "invitations: reply after the event", "person", person, "group", g["id"])
		w.WriteHeader(http.StatusOK)
		return
	}
	if m.keptOff(g, person) {
		log.InfoContext(r.Context(), "invitations: reply from someone taken off the list", "person", person, "group", g["id"])
		w.WriteHeader(http.StatusOK)
		return
	}
	edits := append(answerGroupEdits(g), m.answerEdits(g, person, answer, person, time.Now())...)
	if _, err := iv.write(r.Context(), access.Actor{Email: from}, edits); err != nil {
		log.ErrorContext(r.Context(), "invitations: reply not recorded", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	log.InfoContext(r.Context(), "invitations: answered by reply", "person", person, "group", g["id"], "answer", answer)
	w.WriteHeader(http.StatusOK)
}
