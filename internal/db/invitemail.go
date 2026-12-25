package db

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"html"
	"log/slog"
	netmail "net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"heliosian/internal/cells"
	"heliosian/internal/mail"
	"heliosian/internal/parallel"
	"heliosian/internal/store"
)

const whenUID = "@when.heliosian.com"

var whenBrand = mail.Brand{Name: "Helios When", Color: "#1f4d53", Tagline: "the school year, day by day"}

var gatherBrand = mail.Brand{Name: "Helios Gather", Color: "#1f4d53", Tagline: "invitations in an envelope"}

var descriptionLink = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)

func linkWords(markdown string) string {
	return descriptionLink.ReplaceAllString(markdown, "$1 ($2)")
}

func linkHTML(markdown, color string) string {
	var h strings.Builder
	last := 0
	for _, m := range descriptionLink.FindAllStringSubmatchIndex(markdown, -1) {
		h.WriteString(html.EscapeString(markdown[last:m[0]]))
		fmt.Fprintf(&h, `<a href="%s" style="color:%s">%s</a>`, html.EscapeString(markdown[m[4]:m[5]]), color, html.EscapeString(markdown[m[2]:m[3]]))
		last = m[1]
	}
	h.WriteString(html.EscapeString(markdown[last:]))
	return h.String()
}

func brandOf(g store.Row) mail.Brand {
	if g["theme"] != "" {
		return gatherBrand
	}
	return whenBrand
}

func eventApp(g store.Row) string {
	if g["theme"] != "" {
		return "gather"
	}
	return "when"
}

var askingKinds = []string{"invitation", "resend", "reminder"}

var queuedKinds = append(slices.Clone(askingKinds), "update", "post", "thanks")

const inviteProgressBatch = 50

func (iv *Invitations) run() {
	ctx := context.Background()
	for {
		select {
		case <-iv.in.wake:
			changes := iv.in.take()
			if !iv.started.Load() {
				continue
			}
			for _, d := range changes {
				parallel.Alone(func() { iv.react(ctx, d) })
			}
			parallel.Alone(func() { iv.tellSales(ctx, changes) })
			iv.pass(ctx)
		case <-iv.kick:
			if iv.started.Load() {
				iv.pass(ctx)
			}
		}
	}
}

func (iv *Invitations) pass(ctx context.Context) {
	parallel.Alone(func() { iv.fillAnswerGroups(ctx) })
	parallel.Alone(func() { iv.dropDeclined(ctx) })
	parallel.Alone(func() { iv.closeStopped(ctx) })
	parallel.Alone(func() { iv.autoMail(ctx, time.Now()) })
	parallel.Alone(func() { iv.sendQueued(ctx) })
}

func (iv *Invitations) giveAnswerGroups(ctx context.Context, group string) error {
	_, err := serverBuild(ctx, iv.s, invitationsJob, func(m *Model, w *pendingWrites) error {
		if g, ok := m.Table("GROUP").Get(group); ok {
			w.edits = answerGroupEdits(g)
		}
		return nil
	})
	return err
}

func (iv *Invitations) fillAnswerGroups(ctx context.Context) {
	for _, g := range iv.s.Model().Table("GROUP").All() {
		if g["kind"] != "event" || len(answerGroupEdits(g)) == 0 {
			continue
		}
		if err := iv.giveAnswerGroups(ctx, g["id"]); err != nil {
			slog.ErrorContext(ctx, "invitations: answer groups not made", "group", g["id"], "error", err)
			continue
		}
		slog.InfoContext(ctx, "invitations: answer groups made", "group", g["id"])
	}
}

func (iv *Invitations) sendQueued(ctx context.Context) {
	iv.s.Flush()
	m := iv.s.Model()
	edits := []Edit{}
	persist := func() bool {
		if len(edits) == 0 {
			return true
		}
		if _, err := serverWrite(ctx, iv.s, invitationsJob, edits); err != nil {
			slog.ErrorContext(ctx, "invitations: sends not recorded", "copies", len(edits), "error", err)
			return false
		}
		iv.s.Flush()
		edits = nil
		return true
	}
	for _, msg := range m.Table("MESSAGE").All() {
		if msg["direction"] != "out" || !slices.Contains(queuedKinds, msg["kind"]) || (msg["kind"] == "post" && msg["parent"] != "") {
			continue
		}
		for _, queued := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
			current := iv.s.Model()
			r, ok := current.Table("RECIPIENT").Get(queued["id"])
			if !ok {
				continue
			}
			if r["sent"] != "" || r["failed"] != "" {
				continue
			}
			g, ok := current.Table("GROUP").Get(msg["group"])
			if !ok || !slices.Contains(guestListKinds, g["kind"]) {
				continue
			}
			now := time.Now()
			_, shown := current.Shown("PERSON").Get(r["person"])
			var cells map[string]any
			switch {
			case current.keptOff(g, r["person"]) && !(msg["kind"] == "update" && g["status"] == "cancelled" && current.copiesOf(g["id"])[r["person"]]["sent"] != ""):
				cells = map[string]any{"failed": stamp(now), "detail": "the person was taken off the guest list before it went"}
			case g["status"] == "closed" || (g["status"] == "cancelled" && slices.Contains(askingKinds, msg["kind"])):
				cells = map[string]any{"failed": stamp(now), "detail": "the event was closed or cancelled before it went"}
			case current.ended(g, now) && (g["status"] != "cancelled" || !shown) && msg["kind"] != "thanks":
				cells = map[string]any{"failed": stamp(now), "detail": "the event had passed before it went"}
			case (msg["kind"] == "reminder" || msg["kind"] == "resend") && msg["from_person"] == "" && current.answerOf(g, r["person"]) != "":
				cells = map[string]any{"failed": stamp(now), "detail": "the person answered before it went"}
			case !shown:
				continue
			default:
				var err error
				cells, err = parallel.Read(func() (map[string]any, error) { return iv.sendCopy(ctx, current, g, msg, r) })
				if err != nil {
					slog.ErrorContext(ctx, "invitations: send failed", "recipient", r["id"], "group", g["id"], "kind", msg["kind"], "error", err)
					continue
				}
			}
			edits = append(edits, Edit{Set: r["id"], Cells: cells})
			if len(edits) == inviteProgressBatch && !persist() {
				return
			}
		}
	}
	persist()
}

func (iv *Invitations) organizer(token string) string {
	at := strings.LastIndex(iv.config.ReplyTo, "@")
	return iv.config.ReplyTo[:at] + "+" + hex.EncodeToString([]byte(token)) + iv.config.ReplyTo[at:]
}

func (iv *Invitations) linkFor(m *Model, g store.Row, person, token string) string {
	app := eventApp(g)
	if g["rsvp_style"] == "party" {
		return iv.config.Origin("gather") + g["path"]
	}
	if p, ok := m.Table("PERSON").Get(person); ok && p["source"] == "guest" {
		return iv.config.Origin(app) + "/ext/" + token
	}
	return iv.config.Origin(app) + g["path"]
}

func (iv *Invitations) guestLink(m *Model, g store.Row, person, token string) string {
	if g["kind"] != "event" || g["rsvp_style"] == "party" || len(m.celebrationsForInvitation(g["id"])) == 0 {
		return iv.linkFor(m, g, person, token)
	}
	if p, _ := m.Table("PERSON").Get(person); p["source"] == "guest" {
		return iv.config.Origin("celebrate") + "/ext/" + token
	}
	return iv.config.Origin("celebrate") + "/"
}

func (m *Model) namesOf(people []string) []string {
	out := []string{}
	for _, p := range people {
		out = append(out, m.nameOf(p))
	}
	return out
}

func (m *Model) hostedBy(g store.Row) string {
	return cmp.Or(g["hosted_by"], joinNames(m.namesOf(m.hostsOf(g))))
}

func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func (m *Model) householdOnList(g store.Row, person string) []string {
	out := []string{person}
	for _, p := range m.householdOf(person)[1:] {
		if m.onList(g, p) {
			out = append(out, p)
		}
	}
	return out
}

func (m *Model) studentCC(person string, msg store.Row) []string {
	if !m.students()[person] {
		return nil
	}
	parents := without(m.withParents(person), person)
	for _, copy := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
		parents = without(parents, copy["person"])
	}
	return parents
}

func dayAndHours(g store.Row) (string, string) {
	from, until, allDay, ok := mail.Span(g["start"], g["end"], School)
	if !ok {
		return g["timing"], ""
	}
	if allDay {
		last := until.AddDate(0, 0, -1)
		if last.After(from) {
			return from.Format("Monday, January 2") + " – " + last.Format("Monday, January 2, 2006"), ""
		}
		return from.Format("Monday, January 2, 2006"), ""
	}
	day, hours, clock := from.Format("Monday, January 2, 2006"), from.Format("3:04 PM"), "3:04 PM"
	if last, ok := lastDay(g); ok {
		clock = "Mon 3:04 PM"
		day, hours = from.Format("Monday, January 2")+" – "+last.Format("Monday, January 2, 2006"), from.Format(clock)
	}
	if end, err := cells.WhenIn(g["end"], School); len(g["end"]) > len(time.DateOnly) && err == nil && end.After(from) {
		hours += " – " + end.Format(clock)
	}
	return day, hours
}

func lastDay(g store.Row) (time.Time, bool) {
	last, err := time.Parse(time.DateOnly, cells.Day(g["end"]))
	return last, err == nil && cells.Day(g["end"]) > cells.Day(g["start"])
}

func themedDayAndHours(card map[string]any, g store.Row) (string, string) {
	day, hours := dayAndHours(g)
	from, _, _, ok := mail.Span(g["start"], g["end"], School)
	if !ok {
		return day, hours
	}
	day = themedDay(card, from)
	if last, ok := lastDay(g); ok {
		day += " – " + themedDay(card, last)
	}
	return day, hours
}

func (iv *Invitations) calendarEvent(m *Model, g store.Row, person, token, link string) (mail.Event, bool) {
	from, until, allDay, ok := mail.Span(g["start"], g["end"], School)
	if !ok {
		return mail.Event{}, false
	}
	hosts := cmp.Or(m.hostedBy(g), brandOf(g).Name)
	if original, ok := m.copiesOf(g["id"])[person]; ok {
		token = original["token"]
	}
	organizer := mail.AddressOf(iv.config.Sender.From())
	if token != "" {
		organizer = mail.AddressOf(iv.organizer(token))
	}
	return mail.Event{
		UID: g["id"] + whenUID, Start: from, End: until, AllDay: allDay, Summary: eventTitle(g),
		Description: strings.TrimSpace(g["subtitle"] + "\n\n" + linkWords(withoutMarkers(g["description"])) + "\n\n" + link), Location: whereWords(g), URL: link,
		Organizer: mail.Person{Name: hosts, Email: organizer},
		Attendees: []mail.Person{{Name: m.nameOf(person), Email: m.addressOf(person)}}, RSVP: g["rsvp_style"] != "party",
	}, true
}

func (iv *Invitations) words(ctx context.Context, m *Model, msg store.Row) (string, error) {
	if msg["content"] == "" {
		return "", nil
	}
	content, ok := m.Table("CONTENT").Get(msg["content"])
	if !ok {
		return "", fmt.Errorf("no content %s", msg["content"])
	}
	raw, _, err := iv.pics.bucket.Get(ctx, content["blob"])
	return string(raw), err
}

func (iv *Invitations) sendCopy(ctx context.Context, m *Model, g, msg, r store.Row) (map[string]any, error) {
	person := r["person"]
	address := m.addressOf(person)
	if address == "" {
		return map[string]any{"sent": stamp(time.Now()), "detail": "no address to send to"}, nil
	}
	words, err := iv.words(ctx, m, msg)
	if err != nil {
		return nil, err
	}
	link := iv.guestLink(m, g, person, r["token"])
	cc := m.addresses(m.studentCC(person, msg))
	hosts := m.hostsOf(g)
	replyTo := append(m.namedAddresses(hosts), iv.organizer(r["token"]))
	from := msg["from_person"]
	if from == "" && len(hosts) > 0 {
		from = hosts[0]
	}
	event, dated := iv.calendarEvent(m, g, person, r["token"], link)
	attached := dated && len(cc) == 0 && msg["kind"] != "post" && msg["kind"] != "thanks"
	var out mail.Message
	method := mail.MethodRequest
	switch {
	case msg["kind"] == "update" && g["status"] == "cancelled":
		out = iv.cancellation(m, g, msg, from, person, words, link)
		method = mail.MethodCancel
	case msg["kind"] == "invitation" || msg["kind"] == "resend" || msg["kind"] == "update":
		if out, err = iv.invitation(m, g, msg["kind"], person, r["token"], link, attached); err != nil {
			return nil, err
		}
	default:
		if out, err = iv.note(m, g, msg, from, person, words, link); err != nil {
			return nil, err
		}
	}
	out.To = []string{address}
	out.CC = cc
	out.ReplyTo = replyTo
	out.FromName = brandOf(g).Name
	if host := m.hostedBy(g); host != "" {
		out.FromName = host
		if g["theme"] != "" {
			out.FromName += " via Gather"
		}
	}
	out.Headers = map[string]string{"Message-Id": mail.MessageID(r["id"], iv.config.Sender.From())}
	if attached {
		out.Attachments = mail.Invite(brandOf(g).Name, method, event)
	}
	mailer := iv.config.Sender
	sender := mailer.From()
	raw, err := mail.Compose(sender, out)
	if err != nil {
		return nil, err
	}
	if err := mailer.SendCopy(ctx, sender, append([]string{address}, cc...), raw, r["id"]); err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "invitations: mailed", "recipient", r["id"], "group", g["id"], "kind", msg["kind"])
	return map[string]any{"sent": stamp(time.Now())}, nil
}

func (m *Model) addresses(people []string) []string {
	out := []string{}
	for _, p := range people {
		if a := m.addressOf(p); a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

func (m *Model) namedAddresses(people []string) []string {
	out := []string{}
	seen := []string{}
	for _, p := range people {
		if a := m.addressOf(p); a != "" && !slices.Contains(seen, a) {
			seen = append(seen, a)
			out = append(out, (&netmail.Address{Name: m.nameOf(p), Address: a}).String())
		}
	}
	return out
}

func (iv *Invitations) invitation(m *Model, g store.Row, kind, person, token, link string, attached bool) (mail.Message, error) {
	day, hours := dayAndHours(g)
	var card map[string]any
	if g["theme"] != "" {
		var err error
		card, err = cardDesign(m, lookOf(g))
		if err != nil {
			return mail.Message{}, err
		}
		day, hours = themedDayAndHours(card, g)
	}
	names := []string{}
	for _, p := range m.householdOnList(g, person) {
		names = append(names, m.shortName(p))
	}
	intro := "You're invited to"
	subject := cmp.Or(g["invite_subject"], "["+g["name"]+"] You're invited!")
	if kind == "update" {
		intro = "The details have been updated for"
		subject = "[" + g["name"] + "] Updated: the details have changed"
	}
	if kind == "resend" {
		intro = "A reminder: you're invited to"
		subject = "[" + g["name"] + "] Reminder: you're invited!"
		if g["invite_subject"] != "" {
			subject = "Reminder: " + g["invite_subject"]
		}
	}
	message := strings.TrimSpace(g["invite_message"])
	hostedBy, rsvpFor, open := "Hosted by", "RSVP for "+joinNames(names)+" here", "Open the invitation"
	if card != nil {
		hostedBy, rsvpFor, open = designValue(card, "words.hostedBy"), namedWords(card, "words.emailRsvpFor", names), designValue(card, "words.emailOpen")
	}
	hosting := ""
	if by := m.hostedBy(g); by != "" {
		hosting = hostedBy + " " + by
	}
	var text strings.Builder
	if message != "" {
		fmt.Fprintf(&text, "%s\n\n", message)
	}
	fmt.Fprintf(&text, "%s\n\n%s\n", intro, g["name"])
	if g["subtitle"] != "" {
		fmt.Fprintf(&text, "%s\n", g["subtitle"])
	}
	fmt.Fprintf(&text, "%s\n", day)
	if hours != "" {
		fmt.Fprintf(&text, "%s\n", hours)
	}
	description := withoutMarkers(g["description"])
	if description != "" {
		fmt.Fprintf(&text, "\n%s\n", linkWords(description))
	}
	fmt.Fprintf(&text, "\n%s\n%s: %s\n", rsvpFor, open, link)
	if where := whereWords(g); where != "" {
		fmt.Fprintf(&text, "\n%s\n", where)
	}
	if hosting != "" {
		fmt.Fprintf(&text, "%s\n", hosting)
	}
	fmt.Fprintf(&text, "\nInvited: %s\n", strings.Join(names, ", "))
	if attached {
		text.WriteString("\nThe invite attached puts it on your calendar.\n")
	}
	if card != nil {
		h, err := iv.gatherLetter(m, g, card, gatherLetter{kind: kind, intro: intro, message: message, day: day, hours: hours, description: description, hosting: hosting, rsvpFor: rsvpFor, person: person, token: token, link: link, names: names, attached: attached})
		return mail.Message{Subject: subject, Text: text.String(), HTML: h}, err
	}
	esc := html.EscapeString
	var h strings.Builder
	h.WriteString(`<div style="max-width:600px;margin:0 auto;padding:8px 0;font-family:-apple-system,Segoe UI,Roboto,sans-serif;color:#1b2a2c">`)
	h.WriteString(`<div style="background:#fff;border:1px solid #e6e6e6;border-radius:6px;padding:36px 32px 28px">`)
	if message != "" {
		fmt.Fprintf(&h, `<p style="margin:0 0 26px;font-size:16px;line-height:1.6;text-align:center;white-space:pre-wrap">%s</p>`, esc(message))
	}
	fmt.Fprintf(&h, `<p style="margin:0 0 24px"><a href="%s" style="display:block"><img src="%s" width="536" alt="%s" style="display:block;width:100%%;height:auto;border:0;border-radius:4px"></a></p>`, esc(link), esc(iv.cardOf(g)), esc(g["name"]))
	fmt.Fprintf(&h, `<p style="margin:0 0 14px;font-size:16px;line-height:1.4;text-align:center">%s</p>`, esc(intro))
	fmt.Fprintf(&h, `<p style="margin:0 0 10px;font-size:26px;line-height:1.25;text-align:center">%s</p>`, esc(g["name"]))
	if g["subtitle"] != "" {
		fmt.Fprintf(&h, `<p style="margin:0 0 10px;font-size:18px;line-height:1.3;text-align:center">%s</p>`, esc(g["subtitle"]))
	}
	fmt.Fprintf(&h, `<p style="margin:0 0 28px;font-size:15px;text-align:center;color:#444">%s</p>`, esc(day))
	if description != "" {
		fmt.Fprintf(&h, `<p style="margin:0 0 24px;font-size:15px;line-height:1.55;color:#444;white-space:pre-wrap">%s</p>`, linkHTML(description, "#444"))
	}
	fmt.Fprintf(&h, `<p style="margin:0 0 12px;font-size:15px;font-weight:700;text-align:center"><a href="%s" style="color:#1b2a2c">%s</a></p>`, esc(link), esc(rsvpFor))
	fmt.Fprintf(&h, `<p style="margin:0 0 28px;text-align:center"><a href="%s" style="display:inline-block;padding:13px 26px;border-radius:4px;background:#1f4d53;color:#fff;font-size:14px;font-weight:600;letter-spacing:0.06em;text-decoration:none">OPEN INVITATION</a></p>`, esc(link))
	fmt.Fprintf(&h, `<p style="margin:0 0 6px;font-size:13px;font-style:italic;text-align:center;color:#777">This email is for %s. Please do not forward it.</p>`, esc(strings.Join(names, ", ")))
	h.WriteString(`<hr style="border:0;border-top:1px solid #e6e6e6;margin:22px 0"><div style="text-align:center;font-size:14px;line-height:1.7;color:#333">`)
	if hosting != "" {
		fmt.Fprintf(&h, `<p style="margin:0;font-weight:700">%s</p>`, esc(hosting))
	}
	if where := whereWords(g); where != "" {
		maps := "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(mapQuery(g))
		fmt.Fprintf(&h, `<p style="margin:0"><a href="%s" style="color:#1a73e8">%s</a> <a href="%s" style="color:#2f9e6a;text-decoration:none">(View Map)</a></p>`, esc(maps), esc(where), esc(maps))
	}
	fmt.Fprintf(&h, `<p style="margin:0">%s</p>`, esc(strings.TrimSpace(day+" "+hours)))
	if e, ok := iv.calendarEvent(m, g, person, "", link); ok {
		fmt.Fprintf(&h, `<p style="margin:10px 0 0"><a href="%s" style="color:#2f9e6a;text-decoration:none;margin:0 8px">Add to Google</a> <a href="%s" style="color:#2f9e6a;text-decoration:none;margin:0 8px">RSVP</a></p>`, esc(e.GoogleLink()), esc(link))
	}
	if attached {
		h.WriteString(`<p style="margin:12px 0 0;font-size:12px;color:#777">The invite attached puts it on your calendar.</p>`)
	}
	h.WriteString(`</div></div><p style="margin:14px 0 0;font-size:11px;letter-spacing:0.08em;text-align:center;color:#999">SENT WITH HELIOS WHEN</p></div>`)
	return mail.Message{Subject: subject, Text: text.String(), HTML: h.String()}, nil
}

func namedWords(card map[string]any, path string, names []string) string {
	return strings.ReplaceAll(designValue(card, path), "{names}", joinNames(names))
}

func roleColor(card map[string]any, role string) (string, error) {
	switch c := designValue(card, "text."+role+".color"); c {
	case "ink", "accent":
		return designHex(card, "card."+c)
	default:
		return designHex(card, "text."+role+".color")
	}
}

type gatherLetter struct {
	kind, intro, message, day, hours, description, hosting, rsvpFor, person, token, link string
	names                                                                                []string
	attached                                                                             bool
}

func (iv *Invitations) gatherLetter(m *Model, g store.Row, card map[string]any, l gatherLetter) (string, error) {
	var err error
	colors := map[string]string{}
	for name, path := range map[string]string{"backdrop": "page.backdrop", "pageInk": "page.ink", "muted": "page.muted", "paper": "card.background", "ink": "card.ink", "accent": "card.accent", "accentInk": "card.accentInk"} {
		if colors[name], err = designHex(card, path); err != nil {
			return "", err
		}
	}
	if colors["kicker"], err = roleColor(card, "kicker"); err != nil {
		return "", err
	}
	display := designValue(card, "fonts.display")
	body := designValue(card, "fonts.body")
	families := []string{}
	loads, _ := designAt(card, "fonts.load").([]any)
	for _, f := range loads {
		if s, ok := f.(string); ok {
			families = append(families, "family="+strings.ReplaceAll(s, " ", "+"))
		}
	}
	radius := designValue(card, "card.radius")
	esc := html.EscapeString
	var h strings.Builder
	if len(families) > 0 {
		fmt.Fprintf(&h, `<link rel="stylesheet" href="%s">`, esc("https://fonts.googleapis.com/css2?"+strings.Join(families, "&")+"&display=swap"))
	}
	fmt.Fprintf(&h, `<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="%s" style="background:%s;font-family:%s"><tr><td align="center" style="padding:36px 14px 28px">`, colors["backdrop"], colors["backdrop"], fontStack(body))
	h.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px"><tr><td>`)
	top := l.message
	if top == "" && l.kind != "invitation" {
		top = strings.TrimSuffix(l.intro, " to") + "."
	}
	if top != "" {
		fmt.Fprintf(&h, `<p style="margin:0 0 24px;font-size:17px;line-height:1.6;text-align:center;white-space:pre-wrap;color:%s">%s</p>`, colors["pageInk"], esc(top))
	}
	open := fmt.Sprintf(`<a href="%s" style="display:inline-block;padding:14px 34px;border-radius:999px;background:%s;color:%s;font-size:14px;font-weight:700;letter-spacing:0.14em;text-transform:uppercase;text-decoration:none"><span style="color:%s;text-decoration:none">%s</span></a>`, esc(l.link), colors["accent"], colors["accentInk"], colors["accentInk"], esc(designValue(card, "words.emailOpen")))
	fmt.Fprintf(&h, `<p style="margin:0 0 30px;text-align:center">%s</p>`, open)
	wide := func(src string) {
		fmt.Fprintf(&h, `<a href="%s" style="display:block;margin:0 0 24px;text-decoration:none"><img src="%s" width="560" alt="%s" style="display:block;width:100%%;height:auto;border:0"></a>`, esc(l.link), esc(src), esc(g["name"]))
	}
	if g["invite_picture"] == "" && g["card_picture"] != "" && l.token != "" {
		fmt.Fprintf(&h, `<p style="margin:0 0 24px;text-align:center"><a href="%s" style="display:inline-block;text-decoration:none"><img src="%s" width="440" alt="%s" style="display:block;width:100%%;max-width:440px;height:auto;border:0;border-radius:%s;box-shadow:0 10px 28px rgba(0,0,0,0.35)"></a></p>`, esc(l.link), esc(iv.config.Origin("gather")+"/open/ext/"+l.token+"/picture/card"), esc(g["name"]), esc(radius))
	} else {
		wide(iv.cardOf(g))
	}
	rule := rgba(colors["ink"], 0.16)
	fmt.Fprintf(&h, `<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="%s" style="margin-top:30px;background:%s;border-radius:%s;color:%s"><tr><td style="padding:36px 32px 30px">`, colors["paper"], colors["paper"], esc(radius), colors["ink"])
	fmt.Fprintf(&h, `<p style="margin:0 0 10px;font-size:12px;line-height:1.4;letter-spacing:0.2em;text-transform:uppercase;text-align:center;color:%s">%s</p>`, colors["kicker"], esc(designValue(card, "text.kicker.words")))
	fmt.Fprintf(&h, `<p style="margin:0;font-family:%s;font-size:32px;line-height:1.15;text-align:center;color:%s">%s</p>`, fontStack(display), colors["ink"], esc(g["name"]))
	if g["subtitle"] != "" {
		fmt.Fprintf(&h, `<p style="margin:8px 0 0;font-family:%s;font-size:19px;line-height:1.3;text-align:center;color:%s">%s</p>`, fontStack(display), colors["ink"], esc(g["subtitle"]))
	}
	if l.hosting != "" {
		fmt.Fprintf(&h, `<p style="margin:10px 0 0;font-size:15px;line-height:1.4;text-align:center;color:%s">%s</p>`, rgba(colors["ink"], 0.62), esc(l.hosting))
	}
	if l.description != "" {
		fmt.Fprintf(&h, `<p style="margin:22px 0 0;font-size:16px;line-height:1.6;text-align:center;white-space:pre-wrap;color:%s">%s</p>`, colors["ink"], linkHTML(l.description, colors["ink"]))
	}
	detail := func(icon, first, second, href, action string) {
		fmt.Fprintf(&h, `<tr><td width="40" valign="top" style="padding:18px 0;border-top:1px solid %s;font-size:20px;line-height:1.3">%s</td><td valign="top" style="padding:18px 12px 18px 0;border-top:1px solid %s;font-size:16px;line-height:1.45;color:%s">`, rule, icon, rule, colors["ink"])
		fmt.Fprintf(&h, `<span style="color:%s;text-decoration:none;font-weight:600">%s</span>`, colors["ink"], esc(first))
		if second != "" {
			fmt.Fprintf(&h, `<br><span style="color:%s;text-decoration:none">%s</span>`, colors["ink"], esc(second))
		}
		h.WriteString(`</td>`)
		fmt.Fprintf(&h, `<td align="right" valign="middle" style="padding:18px 0;border-top:1px solid %s;white-space:nowrap">`, rule)
		if href != "" {
			fmt.Fprintf(&h, `<a href="%s" style="color:%s;font-size:12px;font-weight:700;letter-spacing:0.14em;text-transform:uppercase;text-decoration:none"><span style="color:%s;text-decoration:none">%s</span></a>`, esc(href), colors["accent"], colors["accent"], esc(action))
		}
		h.WriteString(`</td></tr>`)
	}
	h.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin-top:26px">`)
	calendar := ""
	if e, ok := iv.calendarEvent(m, g, l.person, "", l.link); ok {
		calendar = e.GoogleLink()
	}
	detail("🗓", l.day, l.hours, calendar, designValue(card, "words.emailCalendar"))
	if where := placeLines(g); len(where) > 0 {
		second := ""
		if len(where) > 1 {
			second = where[1]
		}
		detail("📍", where[0], second, "https://www.google.com/maps/search/?api=1&query="+url.QueryEscape(mapQuery(g)), designValue(card, "words.emailMap"))
	}
	h.WriteString(`</table>`)
	fmt.Fprintf(&h, `<p style="margin:26px 0 0;text-align:center">%s</p>`, open)
	fmt.Fprintf(&h, `<p style="margin:10px 0 0;font-size:14px;line-height:1.4;text-align:center;color:%s">%s</p>`, colors["ink"], esc(l.rsvpFor))
	h.WriteString(`</td></tr></table>`)
	fmt.Fprintf(&h, `<p style="margin:22px 0 0;font-size:13px;line-height:1.5;text-align:center;color:%s">%s`, colors["pageInk"], esc(namedWords(card, "words.emailFor", l.names)))
	if l.attached {
		h.WriteString(`<br>The invite attached puts it on your calendar.`)
	}
	h.WriteString(`</p>`)
	gather := iv.config.Origin("gather")
	fmt.Fprintf(&h, `<p style="margin:22px 0 0;text-align:center"><a href="%s" style="text-decoration:none;color:%s;font-size:11px;letter-spacing:0.14em"><img src="%s" width="22" height="22" alt="" style="display:inline-block;vertical-align:middle;border:0;border-radius:5px;margin-right:8px">SENT WITH HELIOS GATHER</a></p>`, esc(gather), colors["muted"], esc(gather+"/brand/icon-192.png"))
	h.WriteString(`</td></tr></table></td></tr></table>`)
	return h.String(), nil
}

func fontStack(s string) string {
	return strings.NewReplacer(`&`, `&amp;`, `<`, `&lt;`, `>`, `&gt;`, `"`, `'`).Replace(s)
}

func oneLine(address string) string {
	lines := []string{}
	for _, line := range strings.Split(address, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, ", ")
}

func placeLines(g store.Row) []string {
	out := []string{}
	for _, s := range []string{g["place"], oneLine(g["location"])} {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func whereWords(g store.Row) string {
	return strings.Join(placeLines(g), ", ")
}

func mapQuery(g store.Row) string {
	if address := oneLine(g["location"]); address != "" {
		return address
	}
	return g["place"]
}

func rgba(hex string, alpha float64) string {
	var r, g, b int
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("rgba(%d,%d,%d,%g)", r, g, b, alpha)
}

func (iv *Invitations) letter(g store.Row, link string) mail.Letter {
	day, hours := dayAndHours(g)
	return mail.Letter{Brand: brandOf(g), Base: iv.config.Origin(eventApp(g)), Title: g["name"], When: strings.TrimSpace(day + " " + hours), Where: whereWords(g), Path: link, Picture: iv.cardOf(g)}
}

func (iv *Invitations) cardOf(g store.Row) string {
	if g["theme"] == "" {
		return iv.config.Origin("when") + "/open/share/" + g["id"] + ".png"
	}
	switch g["invite_picture"] {
	case "envelope":
		return iv.config.Origin("gather") + "/open/envelope/" + g["id"] + ".png"
	case "share":
		return iv.config.Origin("gather") + "/open/share/" + g["id"] + ".png"
	}
	return iv.config.Origin("gather") + "/open/share/drawn/" + g["id"] + ".png"
}

func (iv *Invitations) note(m *Model, g, msg store.Row, from, person, words, link string) (mail.Message, error) {
	l := iv.letter(g, link)
	l.Heading = msg["subject"]
	l.Intro = fmt.Sprintf("A message from %s about %s:", m.nameOf(from), g["name"])
	l.Note = words
	waiting := false
	said := map[string]string{"yes": "Yes", "maybe": "Maybe", "no": "No", "": "No response"}
	if g["theme"] != "" {
		card, err := cardDesign(m, lookOf(g))
		if err != nil {
			return mail.Message{}, err
		}
		for answer, path := range map[string]string{"yes": "words.yes", "maybe": "words.maybe", "no": "words.no", "": "words.none"} {
			said[answer] = designValue(card, path)
		}
	}
	for _, p := range m.householdOnList(g, person) {
		answer := m.answerOf(g, p)
		word := said[answer]
		if answer == "" {
			waiting = true
		}
		name := m.nameOf(p)
		if p == person {
			name = "You"
		}
		l.Rows = append(l.Rows, [2]string{name, word})
	}
	l.Button = "Open the event"
	if waiting && msg["kind"] != "thanks" {
		l.Button = "RSVP now"
		l.Footnote = "Someone in your household has not answered yet - the hosts would love to know."
	}
	return l.Message("["+g["name"]+"] "+msg["subject"], nil, nil, nil), nil
}

func (iv *Invitations) cancellation(m *Model, g, msg store.Row, from, person, words, link string) mail.Message {
	l := iv.letter(g, link)
	l.Heading = g["name"] + " is cancelled"
	l.Intro = fmt.Sprintf("%s called off %s.", m.nameOf(from), g["name"])
	if words != "" {
		l.Intro = words
	}
	l.Button = "See the event"
	subject := "[" + g["name"] + "] Cancelled"
	if msg["subject"] != "" {
		subject = msg["subject"]
	}
	return l.Message(subject, nil, nil, nil)
}

func (iv *Invitations) react(ctx context.Context, d delivery) {
	c, env := d.change, d.env
	if env.Mode == "import" || c.New == nil {
		return
	}
	m := iv.s.Model()
	switch c.Table {
	case "MEMBER":
		if c.New["member"] != "yes" || (c.Old != nil && c.Old["member"] == "yes") {
			return
		}
		person := c.New["person"]
		for _, a := range answerColumns {
			for _, g := range m.Table("GROUP").Referencing(a.column, c.New["group"]) {
				if !slices.Contains(guestListKinds, g["kind"]) {
					continue
				}
				iv.tellHosts(ctx, m, g, person, a.word, env.Viewer)
				if env.System == visitorReplies {
					iv.visitorConfirmation(ctx, m, g, person, a.word)
					continue
				}
				if a.word == "yes" && env.System == "" && !m.invitedWithCalendar(g, person) {
					iv.calendarInvite(ctx, m, g, person)
				}
			}
		}
		if env.System != "" || env.Viewer == person {
			return
		}
		for _, g := range m.Table("GROUP").Referencing("managed_by", c.New["group"]) {
			if g["id"] != c.New["group"] && slices.Contains(guestListKinds, g["kind"]) {
				iv.cohost(ctx, m, g, person, env.Viewer)
			}
		}
	case "GROUP":
		if c.Old == nil && c.New["kind"] == "event" && env.System == "" {
			iv.tellAdmins(ctx, m, c.New, env.Viewer)
		}
	case "COMMENT":
		if c.Old == nil {
			iv.passNote(ctx, m, c.New)
		}
	}
}

type saleKey struct{ event, buyer string }

type sale struct {
	tickets, gifts, giftNames []string
	cents                     int
}

func (m *Model) freeHolding(d delivery) (store.Row, bool) {
	c := d.change
	if d.env.System != ticketSystem || c.New == nil {
		return nil, false
	}
	var group, person string
	switch {
	case c.Table == "MEMBER" && c.New["member"] == "yes" && (c.Old == nil || c.Old["member"] != "yes"):
		group, person = c.New["group"], c.New["person"]
	case c.Table == "PAYMENT" && c.Old != nil && c.Old["status"] == "" && c.New["status"] == "cancelled":
		group, person = c.New["group"], c.New["for"]
	default:
		return nil, false
	}
	t, ok := m.Table("GROUP").Get(group)
	if !ok || t["kind"] != "ticket" {
		return nil, false
	}
	row, held := m.Table("MEMBER").Find(group, person)
	if _, billed := m.paymentFor(t, person); !held || billed || row["member"] != "yes" {
		return nil, false
	}
	return row, true
}

func (iv *Invitations) tellSales(ctx context.Context, changes []delivery) {
	m := iv.s.Model()
	order := []saleKey{}
	sales := map[saleKey]*sale{}
	saleOf := func(event, buyer string) *sale {
		key := saleKey{event, buyer}
		if sales[key] == nil {
			order = append(order, key)
			sales[key] = &sale{}
		}
		return sales[key]
	}
	for _, d := range changes {
		c := d.change
		if d.env.Mode == "import" {
			continue
		}
		if row, ok := m.freeHolding(d); ok {
			t, _ := m.Table("GROUP").Get(row["group"])
			s := saleOf(t["parent"], row["added_by"])
			s.tickets = append(s.tickets, fmt.Sprintf("%s · %s · Free", m.placeName(row["person"]), t["name"]))
			continue
		}
		if c.Table != "PAYMENT" || c.New == nil || c.New["status"] != "paid" || (c.Old != nil && c.Old["status"] == "paid") || c.New["stripe_checkout"]+c.New["stripe_invoice"] == "" {
			continue
		}
		g, ok := m.Table("GROUP").Get(c.New["group"])
		if !ok || (g["kind"] != "ticket" && g["kind"] != "item") {
			continue
		}
		s := saleOf(g["parent"], c.New["person"])
		cents := centsOf(c.New["amount"])
		s.cents += cents
		paid := dollars(cents)
		if g["kind"] == "ticket" {
			s.tickets = append(s.tickets, fmt.Sprintf("%s · %s · %s", m.placeName(c.New["for"]), g["name"], paid))
			continue
		}
		s.giftNames = append(s.giftNames, g["name"])
		s.gifts = append(s.gifts, fmt.Sprintf("%s · %s", g["name"], paid))
	}
	for _, key := range order {
		g, ok := m.Table("GROUP").Get(key.event)
		to := without(m.hostsOf(g), key.buyer)
		if !ok || g["kind"] != "event" || len(to) == 0 {
			continue
		}
		s := sales[key]
		who, total := m.nameOf(key.buyer), dollars(s.cents)
		l := iv.letter(g, iv.linkFor(m, g, to[0], ""))
		var subject string
		count := fmt.Sprintf("%d tickets", len(s.tickets))
		if len(s.tickets) == 1 {
			count = "a ticket"
		}
		switch {
		case len(s.tickets) == 0:
			l.Heading = fmt.Sprintf("%s gave %s", who, total)
			l.Intro = fmt.Sprintf("%s paid %s for %s.", who, total, g["name"])
			subject = fmt.Sprintf("%s gave %s: %s", who, total, strings.Join(s.giftNames, ", "))
		case s.cents == 0:
			l.Heading = fmt.Sprintf("%s took %s", who, count)
			l.Intro = fmt.Sprintf("%s took %s to %s at no charge.", who, count, g["name"])
			subject = l.Heading
		default:
			l.Heading = fmt.Sprintf("%s bought %s", who, count)
			l.Intro = fmt.Sprintf("%s paid %s for %s.", who, total, g["name"])
			subject = fmt.Sprintf("%s: %s", l.Heading, total)
		}
		if len(s.tickets) > 0 {
			l.Rows = append(l.Rows, [2]string{"Tickets", strings.Join(s.tickets, "\n")})
		}
		if len(s.gifts) > 0 {
			l.Rows = append(l.Rows, [2]string{"Gave", strings.Join(s.gifts, "\n")})
		}
		l.Rows = append(l.Rows, [2]string{"Email", m.addressOf(key.buyer)})
		l.Button = "Open the invitation"
		iv.sendNow(ctx, m, g, "notice", to, l.Message(fmt.Sprintf("[%s] %s", g["name"], subject), nil, nil, nil))
	}
}

func (iv *Invitations) passNote(ctx context.Context, m *Model, note store.Row) {
	g, ok := m.Table("GROUP").Get(note["group"])
	if !ok {
		return
	}
	writer := m.nameOf(note["person"])
	if note["reply_to"] == "" {
		to := without(m.hostsOf(g), note["person"])
		if len(to) == 0 {
			return
		}
		l := iv.letter(g, iv.linkFor(m, g, to[0], ""))
		l.Heading = writer + " wrote to the hosts"
		l.Intro = fmt.Sprintf("%s wrote about %s:", writer, g["name"])
		l.Note = note["text"]
		l.Button = "Reply on the event's page"
		iv.sendNow(ctx, m, g, "notice", to, l.Message(fmt.Sprintf("[%s] A note from %s", g["name"], writer), nil, nil, nil))
		return
	}
	asked, ok := m.Table("COMMENT").Get(note["reply_to"])
	if !ok || asked["person"] == note["person"] {
		return
	}
	guest := asked["person"]
	l := iv.letter(g, iv.guestLink(m, g, guest, m.copiesOf(g["id"])[guest]["token"]))
	l.Heading = writer + " replied"
	l.Intro = fmt.Sprintf("%s replied to your note about %s, “%s”:", writer, g["name"], asked["text"])
	l.Note = note["text"]
	l.Button = "Open the invitation"
	iv.sendNow(ctx, m, g, "notice", []string{guest}, l.Message(fmt.Sprintf("[%s] %s replied", g["name"], writer), nil, nil, nil))
}

func (m *Model) invitedWithCalendar(g store.Row, person string) bool {
	r, ok := m.copiesOf(g["id"])[person]
	msg, _ := m.Table("MESSAGE").Get(r["message"])
	return ok && r["sent"] != "" && len(m.addresses(m.studentCC(person, msg))) == 0
}

func (iv *Invitations) sendNow(ctx context.Context, m *Model, g store.Row, kind string, to []string, msg mail.Message) {
	msg.To = m.addresses(to)
	if msg.FromName == "" {
		msg.FromName = brandOf(g).Name
	}
	if len(msg.To) == 0 {
		return
	}
	log := slog.With("group", g["id"], "kind", kind, "subject", msg.Subject)
	if err := m.sendShared(ctx, iv.s, iv.config.Sender, invitationsJob, g["id"], kind, to, msg); err != nil {
		log.Error("invitations: mail not sent", "error", err)
		return
	}
	log.Info("invitations: mailed now", "to", len(msg.To))
}

func (iv *Invitations) tellHosts(ctx context.Context, m *Model, g store.Row, person, answer, by string) {
	to := []string{}
	for _, h := range m.hostsOf(g) {
		if h != by && notifies(m, h, g["id"]) {
			to = append(to, h)
		}
	}
	if len(to) == 0 {
		return
	}
	yes := 0
	if g["rsvp_yes"] != "" {
		for _, row := range m.Table("MEMBER").Referencing("group", g["rsvp_yes"]) {
			if row["member"] == "yes" {
				yes++
				if g["rsvp_style"] == "party" {
					yes += reservedSeats(row) - 1
				}
			}
		}
	}
	words := map[string]string{"yes": "is coming", "maybe": "might come", "no": "can't make it"}[answer]
	l := iv.letter(g, iv.linkFor(m, g, to[0], ""))
	l.Heading = fmt.Sprintf("%s %s", m.nameOf(person), words)
	l.Intro = fmt.Sprintf("%s answered %s for %s.", m.nameOf(person), answerWord(answer), g["name"])
	if by != "" && by != person {
		l.Intro = fmt.Sprintf("%s answered %s for %s on %s.", m.nameOf(by), answerWord(answer), m.nameOf(person), g["name"])
	}
	l.Rows = [][2]string{{"Coming so far", fmt.Sprint(yes)}}
	if g["rsvp_style"] == "party" {
		l.Rows[0][0] = "Seats reserved"
		l.Path = g["href"] + "/manage"
	}
	l.Button = "See the guest list"
	subject := fmt.Sprintf("[%s] %s: %s", g["name"], m.nameOf(person), answerWord(answer))
	iv.sendNow(ctx, m, g, "notice", to, l.Message(subject, nil, nil, nil))
}

func (iv *Invitations) calendarInvite(ctx context.Context, m *Model, g store.Row, person string) {
	l := iv.letter(g, iv.guestLink(m, g, person, m.copiesOf(g["id"])[person]["token"]))
	l.Heading = "It's on your calendar"
	l.Intro = fmt.Sprintf("Here's the calendar invite for %s - accept it and it's on your calendar.", g["name"])
	l.Button = "See the event"
	msg, dated := iv.goingLetter(m, g, person, l, "Calendar invite: "+g["name"])
	if !dated {
		return
	}
	iv.sendNow(ctx, m, g, "calendar", []string{person}, msg)
}

func (iv *Invitations) goingLetter(m *Model, g store.Row, person string, l mail.Letter, subject string) (mail.Message, bool) {
	noticed := iv.rsvpTicketNotice(m, g, person, &l)
	if noticed {
		subject = l.Heading + ": " + g["name"]
	}
	e, dated := iv.calendarEvent(m, g, person, "", l.Path)
	if !dated {
		return l.Message(subject, nil, nil, nil), false
	}
	e.RSVP = false
	if noticed {
		e.Description = l.Heading + "\n" + l.Intro + "\n\n" + e.Description
	}
	l.Calendar = e.GoogleLink()
	msg := l.Message(subject, nil, nil, nil)
	msg.Attachments = mail.Invite(brandOf(g).Name, mail.MethodRequest, e)
	return msg, true
}

func (iv *Invitations) cohost(ctx context.Context, m *Model, g store.Row, person, by string) {
	l := iv.letter(g, iv.linkFor(m, g, person, ""))
	l.Heading = "You're a co-host"
	l.Intro = fmt.Sprintf("%s made you a co-host of %s. As a co-host you build and send the guest list, read every answer, message the guests, and replies to the invitation reach you.", m.nameOf(by), g["name"])
	l.Button = "Open the event"
	subject := "[" + g["name"] + "] You're a co-host"
	msg := l.Message(subject, nil, nil, m.addresses([]string{by}))
	iv.sendNow(ctx, m, g, "notice", []string{person}, msg)
}

func (iv *Invitations) tellAdmins(ctx context.Context, m *Model, g store.Row, by string) {
	admins := []string{}
	for _, app := range m.Table("APP").All() {
		if app["key"] == "when" {
			admins = without(m.membersOf(app["admins"]), by)
		}
	}
	if len(admins) == 0 {
		return
	}
	link := iv.linkFor(m, g, admins[0], "")
	l := iv.letter(g, link)
	subject := "Event added: " + g["name"]
	l.Heading = g["name"]
	l.Intro = fmt.Sprintf("%s added %s to the calendar.", m.nameOf(by), g["name"])
	l.Button = "See the event"
	if g["listed"] != "Yes" {
		l.Intro = fmt.Sprintf("%s added %s for the people they share it with. It isn't on the calendar for everyone.", m.nameOf(by), g["name"])
	}
	if g["status"] == "pending" {
		subject = "Event to approve: " + g["name"]
		l.Intro = fmt.Sprintf("%s shared %s, and it waits for an admin's approval before it goes on the calendar.", m.nameOf(by), g["name"])
		l.Button = "Review the event"
	}
	iv.sendNow(ctx, m, g, "notice", admins, l.Message(subject, nil, nil, nil))
}

func eventTitle(g store.Row) string {
	if g["subtitle"] == "" {
		return g["name"]
	}
	return g["name"] + " (" + g["subtitle"] + ")"
}
