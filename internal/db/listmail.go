package db

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/cells"
	"heliosian/internal/mail"
	"heliosian/internal/parallel"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const (
	LoopDomain       = "loop.heliosian.com"
	mailerSystem     = "mailer"
	unsubscribeLocal = "unsubscribe"
	bounceFrom       = "HCA-Team <team@" + LoopDomain + ">"
	mailType         = "message/rfc822"
	postReceived     = "received"
	postSent         = "sent"
	postDropped      = "dropped"
	postFailed       = "failed"
)

type ListMailConfig struct {
	Sender     *mail.Mailgun
	SigningKey string
	Key        []byte
	Base       string
}

type ListMailer struct {
	s      *Store
	pics   *Pictures
	mail   ListMailConfig
	mu     sync.Mutex
	queued map[string]bool
	work   chan string
}

func RegisterListMail(mux *http.ServeMux, s *Store, pics *Pictures, lm ListMailConfig) *ListMailer {
	l := &ListMailer{s: s, pics: pics, mail: lm, queued: map[string]bool{}, work: make(chan string, 256)}
	mux.HandleFunc("POST /hooks/mail/mime", l.inbound)
	mux.HandleFunc("GET /open/unsubscribe/{token}", l.unsubscribePage)
	mux.HandleFunc("POST /open/unsubscribe/{token}", l.unsubscribe)
	go l.run()
	return l
}

func (l *ListMailer) Start() {
	resumed := 0
	for _, post := range l.s.Model().Table("MESSAGE").All() {
		if receivedPost(post) && post["state"] == postReceived {
			l.enqueue(post["id"])
			resumed++
		}
	}
	slog.Info("list mail: resumed posts not yet sent on", "posts", resumed)
}

func (l *ListMailer) enqueue(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.queued[id] {
		return
	}
	l.queued[id] = true
	l.work <- id
}

func (l *ListMailer) run() {
	for id := range l.work {
		err := parallel.Caught(func() error {
			l.forward(context.Background(), id)
			return nil
		})
		if err != nil {
			l.finish(context.Background(), id, postFailed, "read: "+err.Error())
		}
		l.mu.Lock()
		delete(l.queued, id)
		l.mu.Unlock()
	}
}

func stamp(t time.Time) string {
	return t.In(School).Format(cells.StampFormat)
}

func groupOpen(g store.Row) bool {
	return g["status"] != "closed"
}

func (m *Model) mailList(local string) store.Row {
	for _, g := range addressHolders(m.Table("GROUP"), m.Table("ALIAS"), strings.ToLower(strings.TrimSpace(local))) {
		if groupOpen(g) && g["slug"] != "" {
			return g
		}
	}
	return nil
}

func (m *Model) personAt(address string) string {
	address = mail.Normalize(address)
	emails := m.Shown("PERSON_EMAIL")
	for _, guest := range []string{"No", "Yes"} {
		if row, ok := emails.Find(address, guest); ok {
			return row["person"]
		}
	}
	return ""
}

func (m *Model) visitorPersonAt(address string) string {
	address = mail.Normalize(address)
	if local, domain, ok := strings.Cut(address, "@"); ok && slices.Contains(schoolDomains, domain) {
		if base, _, tagged := strings.Cut(local, "+"); tagged && base != "" {
			if row, ok := m.Shown("PERSON_EMAIL").Find(base+"@"+domain, "No"); ok {
				return row["person"]
			}
		}
	}
	return m.personAt(address)
}

func (m *Model) addressOf(person string) string {
	for _, e := range m.Shown("PERSON_EMAIL").Referencing("person", person) {
		if e["primary"] == "Yes" {
			return e["address"]
		}
	}
	row, _ := m.Shown("PERSON").Get(person)
	return row["google_email"]
}

func (m *Model) mayPost(g store.Row, sender string, reply bool) bool {
	audience := g["posting"]
	if reply {
		audience = g["replying"]
	}
	switch audience {
	case "everyone":
		return true
	case "members":
		return sender != "" && (m.effectivelyIn(g["id"], sender) || m.runsGroup(g["id"], sender))
	case "managers":
		return sender != "" && m.runsGroup(g["id"], sender)
	}
	return false
}

func (m *Model) repliesTo(group string, lines []mail.HeaderLine) bool {
	sent := map[string]bool{}
	for _, post := range m.Table("MESSAGE").Referencing("group", group) {
		if receivedPost(post) && post["state"] == postSent && post["header_id"] != "" {
			sent[messageKey(post["header_id"])] = true
		}
	}
	return slices.ContainsFunc(referenced(lines), func(id string) bool { return sent[id] })
}

func (m *Model) postOf(group, content string) bool {
	return slices.ContainsFunc(m.Table("MESSAGE").Referencing("content", content), func(post store.Row) bool {
		return receivedPost(post) && post["group"] == group
	})
}

func (l *ListMailer) inbound(w http.ResponseWriter, r *http.Request) {
	in, ok := mail.Notification(w, r, l.mail.SigningKey)
	if !ok {
		return
	}
	m := l.s.Model()
	lists := []string{}
	for _, recipient := range strings.Split(in.Recipient, ",") {
		local, domain, _ := strings.Cut(strings.ToLower(mail.AddressOf(recipient)), "@")
		if domain != LoopDomain {
			continue
		}
		if local == unsubscribeLocal {
			l.unsubscribeByMail(r.Context(), in.Subject, in.Sender)
			continue
		}
		g := m.mailList(local)
		if g == nil {
			slog.WarnContext(r.Context(), "list mail: mail for no list", "local", local)
			continue
		}
		if !slices.Contains(lists, g["id"]) {
			lists = append(lists, g["id"])
		}
	}
	raw := []byte(in.Message)
	if len(raw) == 0 {
		slog.WarnContext(r.Context(), "list mail: inbound call carries no body-mime", "recipient", in.Recipient)
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := l.received(r.Context(), raw, lists); err != nil {
		slog.ErrorContext(r.Context(), "list mail: post not recorded", "recipient", in.Recipient, "error", err)
		http.Error(w, "not recorded", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (l *ListMailer) received(ctx context.Context, raw []byte, lists []string) error {
	if len(lists) == 0 {
		return nil
	}
	kept, err := keepBytes(ctx, l.s.Model(), l.pics.bucket, mailType, raw)
	if err != nil {
		return fmt.Errorf("store the post: %w", err)
	}
	lines, _ := mail.SplitMessage(raw)
	from := strings.ToLower(mail.AddressOf(mail.Header(lines, "from")))
	at := stamp(time.Now())
	posts := []string{}
	done, err := serverBuild(ctx, l.s, mailerSystem, func(m *Model, w *pendingWrites) error {
		content, err := w.content(m, kept)
		if err != nil {
			return err
		}
		for _, g := range lists {
			if m.postOf(g, content) {
				continue
			}
			row := map[string]any{"direction": "in", "kind": "post", "group": g, "content": content, "created": at, "state": postReceived, "subject": decodeHeader(mail.Header(lines, "subject"))}
			if from != "" {
				row["from_address"] = from
			}
			if person := m.personAt(from); person != "" {
				row["from_person"] = person
			}
			if id := messageID(lines); id != "" {
				row["header_id"] = id
			}
			posts = append(posts, w.add(Edit{Insert: "MESSAGE", Row: row}))
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("record the post: %w", err)
	}
	for _, post := range posts {
		id := done.id(post)
		slog.InfoContext(ctx, "list mail: post received", "message", id, "hash", kept.hash)
		l.enqueue(id)
	}
	return nil
}

func (l *ListMailer) finish(ctx context.Context, id, state, detail string) {
	if _, err := serverWrite(ctx, l.s, mailerSystem, []Edit{{Set: id, Cells: map[string]any{"state": state, "detail": detail}}}); err != nil {
		slog.Error("list mail: post not recorded", "message", id, "state", state, "error", err)
	}
}

func (l *ListMailer) forward(ctx context.Context, id string) {
	m := l.s.Model()
	post, ok := m.Table("MESSAGE").Get(id)
	if !ok || !receivedPost(post) || post["state"] != postReceived {
		return
	}
	log := slog.With("message", id, "group", post["group"])
	finish := func(state, detail string) { l.finish(ctx, id, state, detail) }
	fail := func(step string, err error) {
		log.Error("list mail: forward failed", "step", step, "error", err)
		finish(postFailed, step+": "+err.Error())
	}
	g, ok := m.Table("GROUP").Get(post["group"])
	if !ok || !groupOpen(g) {
		fail("list", errors.New("the list is gone"))
		return
	}
	content, ok := m.Table("CONTENT").Get(post["content"])
	if !ok {
		fail("content", errors.New("the post holds no mail"))
		return
	}
	raw, _, err := l.pics.bucket.Get(ctx, content["blob"])
	if err != nil {
		fail("content", err)
		return
	}
	lines, body := mail.SplitMessage(raw)
	if reason := held(lines); reason != "" {
		log.Info("list mail: post held", "reason", reason)
		finish(postDropped, reason)
		return
	}
	if reason := mail.Authenticated(lines); reason != "" {
		log.Info("list mail: post not authenticated", "reason", reason, "from", mail.Header(lines, "from"))
		finish(postDropped, reason)
		return
	}
	sender := m.personAt(mail.AddressOf(mail.Header(lines, "from")))
	reply := m.repliesTo(g["id"], lines)
	if !m.mayPost(g, sender, reply) {
		audience, verb := g["posting"], "post"
		if reply {
			audience, verb = g["replying"], "reply"
		}
		log.Info("list mail: post refused", "from", sender, "reply", reply, "audience", audience)
		if err := l.bounce(ctx, g, lines, audience, verb); err != nil {
			log.Error("list mail: bounce failed", "error", err)
		}
		finish(postDropped, posters[audience]+" may "+verb)
		return
	}
	head, err := rewrite(lines, g)
	if err != nil {
		fail("rewrite", err)
		return
	}
	fanOut, err := l.fanOut(ctx, post)
	if err != nil {
		fail("record", err)
		return
	}
	finished := sendQueued(ctx, l.s, mailerSystem, l.s.Model().unsentCopies(fanOut), func(m *Model, _, r store.Row) (map[string]any, error) {
		g := m.openList(g["id"])
		if g == nil || !m.effectivelyIn(g["id"], r["person"]) || m.unsubscribed(g, r["person"]) {
			return notMailed("no longer getting the list's mail when it went"), nil
		}
		address := m.addressOf(r["person"])
		if address == "" {
			return notMailed("no address to send to"), nil
		}
		tok := unsubscribeToken(l.mail.Key, g["id"], address)
		err := parallel.Caught(func() error {
			msg, err := render(head, "<mailto:"+unsubscribeLocal+"@"+LoopDomain+"?subject="+tok+">, <"+l.mail.Base+"/open/unsubscribe/"+tok+">", body)
			if err != nil {
				return err
			}
			return l.mail.Sender.SendCopy(ctx, listAddress(g), []string{address}, msg, r["id"])
		})
		if err != nil {
			log.Error("list mail: send failed", "to", address, "error", err)
			return notMailed(err.Error()), nil
		}
		return mailed(), nil
	})
	if !finished {
		return
	}
	copies := l.s.Model().Table("RECIPIENT").Referencing("message", fanOut)
	sent := 0
	for _, r := range copies {
		if r["sent"] != "" {
			sent++
		}
	}
	log.Info("list mail: forwarded", "copies", len(copies), "sent", sent)
	if sent == 0 && len(copies) > 0 {
		finish(postFailed, "")
		return
	}
	finish(postSent, "")
}

func (l *ListMailer) fanOut(ctx context.Context, post store.Row) (string, error) {
	row := map[string]any{"kind": "post", "group": post["group"], "parent": post["id"]}
	for _, column := range []string{"subject", "header_id", "from_person"} {
		if post[column] != "" {
			row[column] = post[column]
		}
	}
	begun := ""
	done, err := serverBuild(ctx, l.s, mailerSystem, func(m *Model, w *pendingWrites) error {
		for _, msg := range m.Table("MESSAGE").Referencing("parent", post["id"]) {
			if msg["direction"] == "out" && msg["kind"] == "post" {
				begun = msg["id"]
				return nil
			}
		}
		g := m.openList(post["group"])
		if g == nil {
			return errors.New("the list is gone")
		}
		people := []string{}
		for _, member := range m.effectiveRows(g["id"]) {
			if !m.unsubscribed(g, member["person"]) {
				people = append(people, member["person"])
			}
		}
		w.edits = queuedMail(row, people, time.Now())
		return nil
	})
	if err != nil || begun != "" {
		return begun, err
	}
	return done.id("@mail"), nil
}

var posters = map[string]string{"members": "only the people on it and its managers", "managers": "only its managers", "none": "nobody"}

func (l *ListMailer) bounce(ctx context.Context, g store.Row, lines []mail.HeaderLine, audience, verb string) error {
	to := mail.AddressOf(mail.Header(lines, "from"))
	subject := decodeHeader(mail.Header(lines, "subject"))
	text := fmt.Sprintf("Your message to %s, “%s”, was not sent to the email list: %s can %s to it.", listAddress(g), subject, posters[audience], verb)
	headers := map[string]string{"Auto-Submitted": "auto-replied", loopHeader: g["slug"]}
	if id := mail.Header(lines, "message-id"); id != "" {
		headers["In-Reply-To"] = id
		headers["References"] = id
	}
	raw, err := mail.Compose(bounceFrom, mail.Message{To: []string{to}, Subject: "Not delivered: " + subject, Text: text, HTML: "<p>" + html.EscapeString(text) + "</p>", Headers: headers})
	if err != nil {
		return err
	}
	return l.mail.Sender.SendRaw(ctx, bounceFrom, []string{to}, raw)
}

func listAddress(g store.Row) string {
	return g["slug"] + "@" + LoopDomain
}

func unsubscribeToken(key []byte, list, email string) string {
	return auth.Sign(key, list+"|"+email)
}

func parseToken(key []byte, t string) (list, email string, ok bool) {
	payload, ok := auth.Signed(key, t)
	if !ok {
		return "", "", false
	}
	list, email, found := strings.Cut(payload, "|")
	if !found || list == "" || email == "" {
		return "", "", false
	}
	return list, email, true
}

const unsubscribePage = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s · Helios Loop</title>
<link rel="icon" href="/brand/icon-192.png">
<link rel="stylesheet" href="/fonts/fonts.css">
<style>
body { margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center; background: #0f4e54; color: #0d0d0d; font-family: Roboto, -apple-system, BlinkMacSystemFont, system-ui, sans-serif; font-size: 16px; line-height: 1.4; }
.card { background: #fff; border-radius: 14px; padding: 28px 32px; max-width: 440px; margin: 24px; }
h1 { font-family: Montserrat, Roboto, sans-serif; font-size: 24px; font-weight: 400; margin: 0 0 12px; color: #0f4e54; }
p { margin: 0 0 16px; }
.address { color: #647071; font-size: 14px; }
button { font: inherit; font-weight: 600; padding: 11px 20px; border-radius: 8px; border: 1px solid #a4c21e; background: #a4c21e; color: #082b2e; cursor: pointer; }
button:hover { background: #88a700; border-color: #88a700; }
</style>
</head>
<body>
<div class="card">
<h1>%s</h1>
%s
</div>
</body>
</html>
`

func writePage(w http.ResponseWriter, title, heading, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, unsubscribePage, html.EscapeString(title), html.EscapeString(heading), body)
}

func (m *Model) openList(id string) store.Row {
	g, ok := m.Table("GROUP").Get(id)
	if !ok || !groupOpen(g) {
		return nil
	}
	return g
}

func (l *ListMailer) tokenList(w http.ResponseWriter, r *http.Request) (store.Row, string, bool) {
	list, email, ok := parseToken(l.mail.Key, r.PathValue("token"))
	if !ok {
		http.Error(w, "this link is not one Helios Loop made", http.StatusNotFound)
		return nil, "", false
	}
	g := l.s.Model().openList(list)
	if g == nil {
		http.Error(w, "this email list is gone", http.StatusNotFound)
		return nil, "", false
	}
	return g, email, true
}

func (m *Model) unsubscribed(g store.Row, person string) bool {
	if g["unsubscribed"] == "" {
		return false
	}
	row, ok := m.Table("MEMBER").Find(g["unsubscribed"], person)
	return ok && row["member"] == "yes"
}

func (m *Model) unsubscribeEdits(g store.Row, person, note string) []Edit {
	if m.unsubscribed(g, person) {
		return nil
	}
	member := map[string]any{"group": g["unsubscribed"], "person": person, "member": "yes", "note": note, "added": stamp(time.Now())}
	if g["unsubscribed"] != "" {
		return []Edit{{Insert: "MEMBER", Row: member}}
	}
	group := map[string]any{"kind": "group", "status": "open"}
	if g["managed_by"] != "" {
		group["managed_by"] = g["managed_by"]
	}
	member["group"] = "@unsubscribed"
	return []Edit{
		{Insert: "GROUP", As: "unsubscribed", Row: group},
		{Set: g["id"], Cells: map[string]any{"unsubscribed": "@unsubscribed"}},
		{Insert: "MEMBER", Row: member},
	}
}

func (m *Model) resubscribeEdits(g store.Row, person string) []Edit {
	row, ok := m.Table("MEMBER").Find(g["unsubscribed"], person)
	if g["unsubscribed"] == "" || !ok {
		return nil
	}
	return []Edit{{Delete: row["id"]}}
}

func (l *ListMailer) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	g, email, ok := l.tokenList(w, r)
	if !ok {
		return
	}
	m := l.s.Model()
	if person := m.personAt(email); person != "" && m.unsubscribed(g, person) {
		writePage(w, g["name"], "Already unsubscribed", fmt.Sprintf(`<p>%s gets no mail from %s.</p><p class="address">If you can sign in to Helios Loop, open the email list and choose Resubscribe to get its mail again. Otherwise, ask a manager for help.</p>`, html.EscapeString(email), html.EscapeString(g["name"])))
		return
	}
	body := fmt.Sprintf(`<p>Stop getting mail from <strong>%s</strong> at %s?</p><p class="address">%s</p><form method="post"><button type="submit">Unsubscribe</button></form>`,
		html.EscapeString(g["name"]), html.EscapeString(email), html.EscapeString(listAddress(g)))
	writePage(w, g["name"], "Unsubscribe", body)
}

func (l *ListMailer) unsubscribeAddress(ctx context.Context, g store.Row, email, how string) error {
	person := ""
	done, err := serverBuildFor(ctx, l.s, access.Asked(mailerSystem), mailerSystem, func(m *Model, w *pendingWrites) error {
		person = m.personAt(email)
		if person == "" {
			return access.Missing("no one has the address %s", email)
		}
		g, _ := m.Table("GROUP").Get(g["id"])
		w.edits = m.unsubscribeEdits(g, person, "Unsubscribed by "+how)
		return nil
	})
	if err != nil || len(done.ids) == 0 {
		return err
	}
	slog.InfoContext(ctx, "list mail: unsubscribed", "group", g["slug"], "person", person, "how", how)
	return nil
}

func (l *ListMailer) unsubscribe(w http.ResponseWriter, r *http.Request) {
	g, email, ok := l.tokenList(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	oneClick := r.PostForm.Get("List-Unsubscribe") == "One-Click"
	how := "the page"
	if oneClick {
		how = "one-click"
	}
	if err := l.unsubscribeAddress(r.Context(), g, email, how); err != nil {
		serve.Error(w, r, err)
		return
	}
	if oneClick {
		w.WriteHeader(http.StatusOK)
		return
	}
	writePage(w, g["name"], "Unsubscribed", fmt.Sprintf(`<p>%s gets no more mail from %s.</p><p class="address">If you can sign in to Helios Loop, open the email list and choose Resubscribe to get its mail again. Otherwise, ask a manager for help.</p>`, html.EscapeString(email), html.EscapeString(g["name"])))
}

func (l *ListMailer) unsubscribeByMail(ctx context.Context, subject, sender string) {
	tok := strings.TrimSpace(subject)
	for _, prefix := range []string{"re:", "fwd:", "fw:"} {
		if strings.HasPrefix(strings.ToLower(tok), prefix) {
			tok = strings.TrimSpace(tok[len(prefix):])
		}
	}
	list, email, ok := parseToken(l.mail.Key, tok)
	if !ok {
		slog.WarnContext(ctx, "list mail: unsubscribe mail with no token", "sender", sender, "subject", subject)
		return
	}
	g := l.s.Model().openList(list)
	if g == nil {
		slog.WarnContext(ctx, "list mail: unsubscribe mail for no list", "group", list, "email", email)
		return
	}
	if err := l.unsubscribeAddress(ctx, g, email, "mail from "+strings.ToLower(mail.AddressOf(sender))); err != nil {
		slog.ErrorContext(ctx, "list mail: unsubscribe by mail", "group", list, "email", email, "error", err)
	}
}
