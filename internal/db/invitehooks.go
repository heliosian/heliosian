package db

import (
	"cmp"
	"context"
	"encoding/hex"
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
	m      *Model
	group  store.Row
	person string
}

func (c extCopy) actor() access.Actor {
	return access.Actor{Email: c.m.addressOf(c.person)}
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

func (m *Model) extCopy(token string) (extCopy, error) {
	rcp, g, ok := m.invitedGroup(token)
	if !ok || !m.onList(g, rcp["person"]) {
		return extCopy{}, access.Missing("that invitation is not here")
	}
	return extCopy{m: m, group: g, person: rcp["person"]}, nil
}

func (iv *Invitations) extCopy(r *http.Request) (extCopy, error) {
	return iv.s.Model().extCopy(r.PathValue("token"))
}

func (c extCopy) mayWrite() error {
	if _, shown := c.m.Shown("PERSON").Get(c.person); !shown {
		return access.Missing("that invitation is not here")
	}
	return nil
}

func takesAnswers(g store.Row, now time.Time) bool {
	return g["kind"] != "event" || !passed(g, now)
}

func (c extCopy) mayAnswer() error {
	if err := c.mayWrite(); err != nil {
		return err
	}
	if c.group["rsvp_style"] == "party" {
		return access.Forbidden("use the RSVP on the invitation")
	}
	if !takesAnswers(c.group, time.Now()) {
		return access.Forbidden("this event has passed")
	}
	return nil
}

func (iv *Invitations) extWrite(r *http.Request, may func(extCopy) error, build func(extCopy, *pendingWrites) error) (extCopy, committed, error) {
	asking, err := iv.extCopy(r)
	if err != nil {
		return extCopy{}, committed{}, err
	}
	done, err := iv.write(r.Context(), asking.actor(), func(m *Model, w *pendingWrites) error {
		c, err := m.extCopy(r.PathValue("token"))
		if err != nil {
			return err
		}
		if err := may(c); err != nil {
			return err
		}
		return build(c, w)
	})
	return asking, done, err
}

type extPerson struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Answer string `json:"answer,omitempty"`
	Kid    bool   `json:"kid,omitempty"`
}

type extView struct {
	Title        string        `json:"title"`
	Day          string        `json:"day"`
	Start        string        `json:"start,omitempty"`
	End          string        `json:"end,omitempty"`
	Hours        string        `json:"hours,omitempty"`
	Location     string        `json:"location,omitempty"`
	Place        string        `json:"place,omitempty"`
	Description  string        `json:"description,omitempty"`
	Hosts        []string      `json:"hosts"`
	Name         string        `json:"name"`
	Key          string        `json:"key"`
	Kid          bool          `json:"kid,omitempty"`
	Answer       string        `json:"answer,omitempty"`
	Guests       bool          `json:"guests"`
	Brought      []extPerson   `json:"brought"`
	Family       []extPerson   `json:"family"`
	Past         bool          `json:"past,omitempty"`
	Cancelled    bool          `json:"cancelled,omitempty"`
	Flyer        string        `json:"flyer,omitempty"`
	Theme        string        `json:"theme,omitempty"`
	Envelope     string        `json:"envelope,omitempty"`
	Seal         string        `json:"seal,omitempty"`
	Liner        string        `json:"liner,omitempty"`
	Design       string        `json:"design,omitempty"`
	CardPicture  string        `json:"cardPicture,omitempty"`
	Backdrop     string        `json:"backdrop,omitempty"`
	HostedBy     string        `json:"hostedBy,omitempty"`
	Subtitle     string        `json:"subtitle,omitempty"`
	Maybe        bool          `json:"maybe,omitempty"`
	Calendar     string        `json:"calendar,omitempty"`
	Pages        []extPage     `json:"pages"`
	TakesAnswers bool          `json:"takesAnswers,omitempty"`
	TakesNotes   bool          `json:"takesNotes,omitempty"`
	Notes        []extNote     `json:"notes"`
	Questions    []extQuestion `json:"questions"`
	Sold         []extSold     `json:"sold,omitempty"`
	SeatRSVP     string        `json:"seatRsvp,omitempty"`
	SignIn       bool          `json:"signIn,omitempty"`
	SeatPreview  *seatRSVP     `json:"seatPreview,omitempty"`
	Replies      []extReply    `json:"replies"`
	FamilyGroup  *extFamily    `json:"familyGroup,omitempty"`
}

func (iv *Invitations) outsideContent(w http.ResponseWriter, r *http.Request, m *Model, content string) {
	raw, kind, err := m.contentBytes(r.Context(), iv.pics.bucket, content)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Write(raw)
}

func (iv *Invitations) outsidePicture(w http.ResponseWriter, r *http.Request, m *Model, g store.Row) {
	part := r.PathValue("part")
	if part != "card" && part != "backdrop" {
		http.NotFound(w, r)
		return
	}
	iv.outsideContent(w, r, m, g[part+"_picture"])
}

func (iv *Invitations) outsidePagePicture(w http.ResponseWriter, r *http.Request, m *Model, g store.Row) {
	page, _ := m.Table("INVITE_PAGE").Get(r.PathValue("page"))
	if page["group"] != g["id"] {
		http.NotFound(w, r)
		return
	}
	iv.outsideContent(w, r, m, page["picture"])
}

func (iv *Invitations) extFlyer(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extCopy(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	iv.outsideContent(w, r, c.m, c.group["flyer"])
}

func (iv *Invitations) extPicture(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extCopy(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	iv.outsidePicture(w, r, c.m, c.group)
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

// broughtThrough answers the first outside guest above person and how many came to the list through them. A guest brought
// by address has a link of their own, so counting each link alone would never end.
func (m *Model) broughtThrough(group, person string) (string, int) {
	rows := m.Table("MEMBER").Referencing("group", group)
	bringer := map[string]string{}
	for _, row := range rows {
		if by, _ := m.Table("PERSON").Get(row["guest_of"]); by["source"] == "guest" {
			bringer[row["person"]] = by["id"]
		}
	}
	first := func(p string) string {
		for seen := map[string]bool{}; bringer[p] != "" && !seen[p]; p = bringer[p] {
			seen[p] = true
		}
		return p
	}
	top, brought := first(person), 0
	for _, row := range rows {
		if row["person"] != top && first(row["person"]) == top {
			brought++
		}
	}
	return top, brought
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
	used, done := m.services.allowances.use(person)
	defer done()
	r.ctx, r.cancel, r.use = ctx, cancel, used
	ok := rule.eval(&frame{table: group, row: g, name: "row", run: r})
	if err := context.Cause(ctx); err != nil {
		return false, err
	}
	return ok, nil
}

func (iv *Invitations) extView(r *http.Request, _ serve.None) (extView, error) {
	c, err := iv.extCopy(r)
	if err != nil {
		return extView{}, err
	}
	m, g := c.m, c.group
	now := time.Now()
	guests, err := m.guestsMayInvite(r.Context(), g, c.person, now)
	if err != nil {
		return extView{}, err
	}
	base := "/open/ext/" + r.PathValue("token")
	view := m.eventView(g, now, func(part string) string { return base + "/picture/" + part }, func(p store.Row) string {
		return base + "/page/" + p["id"] + "/picture?c=" + p["picture"]
	})
	view.Name, view.Key, view.Kid, view.Answer, view.Guests = m.nameOf(c.person), c.person, m.isKid(c.person), m.answerOf(g, c.person), guests
	view.Questions, view.Replies, view.FamilyGroup = m.extQuestions(g, c.person)
	view.Notes = m.notesFor(g, c.person)
	if g["flyer"] != "" {
		view.Flyer = base + "/flyer"
	}
	for _, p := range m.householdOnList(g, c.person)[1:] {
		view.Family = append(view.Family, extPerson{Key: p, Name: m.nameOf(p), Answer: m.answerOf(g, p), Kid: m.isKid(p)})
	}
	for _, p := range m.broughtGuests(g, c.person) {
		view.Brought = append(view.Brought, extPerson{Key: p, Name: m.nameOf(p), Answer: m.answerOf(g, p), Kid: m.isKid(p)})
	}
	iv.noteOpened(r.Context(), c)
	return view, nil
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
	slices.SortFunc(rows, func(a, b store.Row) int { return cmp.Or(store.ByOrder(a, b), strings.Compare(a["id"], b["id"])) })
	return rows
}

func (iv *Invitations) extPagePicture(w http.ResponseWriter, r *http.Request) {
	c, err := iv.extCopy(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	iv.outsidePagePicture(w, r, c.m, c.group)
}

func (m *Model) eventView(g store.Row, now time.Time, picture func(part string) string, pagePicture func(page store.Row) string) extView {
	day, hours := dayAndHours(g)
	view := extView{
		Title: g["name"], Day: day, Hours: hours, Location: g["location"], Place: g["place"], Description: withoutMarkers(g["description"]), Hosts: []string{},
		Brought: []extPerson{}, Family: []extPerson{}, Pages: []extPage{}, Notes: []extNote{}, Questions: []extQuestion{}, Replies: []extReply{},
		Past: passed(g, now), Cancelled: g["status"] == "cancelled", Theme: g["theme"], Envelope: g["envelope"], Maybe: g["maybe"] == "Yes",
		Seal: g["seal"], Liner: g["liner"], Design: g["design"], HostedBy: g["hosted_by"], Subtitle: g["subtitle"], Start: g["start"], End: g["end"],
	}
	view.TakesAnswers, view.TakesNotes = takesAnswers(g, now), takesNotes(g)
	if g["hosted_by"] == "" {
		view.Hosts = m.namesOf(m.hostsOf(g))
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
	g, err := m.hostedList(ctx, env, ask.Group, "only the hosts preview their invitation")
	if err != nil {
		return extView{}, err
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

func (iv *Invitations) noteOpened(ctx context.Context, c extCopy) {
	if c.m.openedBy(c.group, c.person) {
		return
	}
	_, err := iv.write(ctx, c.actor(), func(_ *Model, w *pendingWrites) error {
		w.add(Edit{Insert: "MEMBER", Row: map[string]any{"group": c.group["id"], "person": c.person, "opened": stamp(time.Now())}})
		return nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "invitations: opened not noted", "group", c.group["id"], "person", c.person, "error", err)
	}
}

type extAnswerAsk struct {
	Answer string `json:"answer"`
	Key    string `json:"key"`
}

func (iv *Invitations) extAnswer(r *http.Request, ask extAnswerAsk) (serve.None, error) {
	c, _, err := iv.extWrite(r, extCopy.mayAnswer, func(c extCopy, w *pendingWrites) error {
		if ask.Answer != "" && answerColumn(c.group, ask.Answer) == "" {
			return access.Invalid("an answer is yes, no, maybe when offered, or blank, not %q", ask.Answer)
		}
		subject := cmp.Or(ask.Key, c.person)
		if !slices.Contains(c.m.answersFor(c.group, c.person), subject) {
			return access.Forbidden("you answer for yourself, your family and your guests")
		}
		now := time.Now()
		first, _ := c.m.broughtThrough(c.group["id"], c.person)
		if err := iv.answers.check(first, c.group, now); err != nil {
			return err
		}
		w.edits = append(answerGroupEdits(c.group), c.m.answerEdits(c.group, subject, ask.Answer, c.person, now)...)
		return nil
	})
	if err != nil {
		return serve.None{}, err
	}
	slog.InfoContext(r.Context(), "invitations: answered from outside", "person", c.person, "for", cmp.Or(ask.Key, c.person), "group", c.group["id"], "answer", ask.Answer)
	return serve.None{}, nil
}

type extGuestAsk struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Child bool   `json:"child"`
}

func (iv *Invitations) extGuest(r *http.Request, ask extGuestAsk) (serve.None, error) {
	c, done, err := iv.extWrite(r, extCopy.mayAnswer, func(c extCopy, w *pendingWrites) error {
		return c.bringGuest(r.Context(), w, ask)
	})
	if err != nil || len(done.ids) == 0 {
		return serve.None{}, err
	}
	slog.InfoContext(r.Context(), "invitations: guest brought from outside", "person", c.person, "group", c.group["id"])
	return serve.None{}, nil
}

func (c extCopy) bringGuest(ctx context.Context, w *pendingWrites, ask extGuestAsk) error {
	m, g, at := c.m, c.group, time.Now()
	may, err := m.guestsMayInvite(ctx, g, c.person, at)
	if err != nil {
		return err
	}
	if !may {
		return access.Forbidden("the hosts add the guests to this one")
	}
	name := strings.Join(strings.Fields(ask.Name), " ")
	address := mail.Normalize(ask.Email)
	if name == "" {
		return access.Invalid("a guest needs a name")
	}
	if address != "" && !mail.IsAddress(address) {
		return access.Invalid("%q is not an address", ask.Email)
	}
	guest := ""
	if address != "" {
		if row, ok := m.Table("PERSON_EMAIL").Find(address, "Yes"); ok {
			guest = row["person"]
		}
	}
	if guest == "" {
		if _, brought := m.broughtThrough(g["id"], c.person); brought >= visitorPeople {
			return access.Forbidden("you and the guests you came with have already added %d people, the most this invitation takes; ask the hosts to add anyone else", visitorPeople)
		}
		w.edits = guestPersonEdits("guest", name, address, ask.Child)
		guest = "@guest"
	} else if m.onList(g, guest) {
		return nil
	}
	join := guestMembership(g, c.person, Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": guest, "member": "yes", "guest_of": c.person, "added_by": c.person, "added": stamp(at)}})
	if row, ok := m.Table("MEMBER").Find(g["id"], guest); ok {
		removed := row["member"] == "cancelled"
		if g["kind"] == "activity" {
			removed = row["invited"] == "excluded"
		}
		if row["member"] == "excluded" || removed && row["guest_of"] != c.person {
			return access.Forbidden("the hosts kept this person off the guest list")
		}
		switch {
		case g["kind"] == "activity":
			join.Set, join.Insert, join.Cells, join.Row = row["id"], "", join.Row, nil
			delete(join.Cells, "group")
			delete(join.Cells, "person")
		case removed:
			join = guestMembership(g, c.person, Edit{Set: row["id"], Cells: map[string]any{"member": "yes"}})
		}
	}
	w.add(join)
	if address == "" || m.copiesOf(g["id"])[guest] != nil {
		return nil
	}
	return m.sendInvitation(w, g["id"], c.person, "invitation", []string{guest}, true, at)
}

type extRemoveGuestAsk struct {
	Key string `json:"key"`
}

func (iv *Invitations) extRemoveGuest(r *http.Request, ask extRemoveGuestAsk) (serve.None, error) {
	asking, err := iv.extCopy(r)
	if err != nil {
		return serve.None{}, err
	}
	_, err = iv.s.Transact(r.Context(), asking.actor(), func(tx *store.Tx[Model]) error {
		c, err := iv.s.In(tx).extCopy(r.PathValue("token"))
		if err != nil {
			return err
		}
		if err := c.mayAnswer(); err != nil {
			return err
		}
		row, ok := c.m.Table("MEMBER").Find(c.group["id"], ask.Key)
		if !ok || row["guest_of"] != c.person {
			return access.Missing("no guest of yours %s", ask.Key)
		}
		if _, err := stageEdits(iv.s, tx, serverEnv(invitationsJob, time.Now()), c.m.clearAnswerEdits(c.group, ask.Key), "remove guest answers"); err != nil {
			return err
		}
		_, err = stageGuestRemoval(iv.s, tx, Env{Viewer: c.person, Now: time.Now()}, c.group, ask.Key)
		return err
	})
	return serve.None{}, err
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
	in, ok := mail.Notification(w, r, iv.config.SigningKey)
	if !ok {
		return
	}
	tag, ok := iv.replyTag(in.Recipient)
	if !ok {
		w.WriteHeader(http.StatusOK)
		return
	}
	raw := []byte(in.Message)
	reply, err := mail.ParseReply(raw)
	if err != nil {
		slog.InfoContext(r.Context(), "invitations: mail received is not a reply", "from", in.From, "subject", in.Subject, "error", err)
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
	log = log.With("person", person, "group", msg["group"], "answer", answer)
	done, err := iv.write(r.Context(), access.Actor{Email: from}, func(m *Model, w *pendingWrites) error {
		g, ok := m.Table("GROUP").Get(msg["group"])
		switch {
		case !ok || g["rsvp_style"] == "party":
			return nil
		case !takesAnswers(g, time.Now()):
			log.InfoContext(r.Context(), "invitations: reply after the event")
			return nil
		case m.keptOff(g, person):
			log.InfoContext(r.Context(), "invitations: reply from someone taken off the list")
			return nil
		}
		now := time.Now()
		// Nobody is told of a reply left out, so only this guest's own share counts, never the event's.
		if p, _ := m.Table("PERSON").Get(person); p["source"] == "guest" {
			if first, _ := m.broughtThrough(g["id"], person); !iv.answers.byAddress.Allow(first, now) {
				log.WarnContext(r.Context(), "invitations: reply past the hour's answers")
				return nil
			}
		}
		w.edits = append(answerGroupEdits(g), m.answerEdits(g, person, answer, person, now)...)
		return nil
	})
	if err != nil {
		log.ErrorContext(r.Context(), "invitations: reply not recorded", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(done.ids) > 0 {
		log.InfoContext(r.Context(), "invitations: answered by reply")
	}
	w.WriteHeader(http.StatusOK)
}
