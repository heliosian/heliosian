package db

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/mail"
	"heliosian/internal/store"
	"heliosian/internal/testkit/mailtest"
)

const (
	loopSigningKey = "mailgun-signing-key"
	parentsList    = "grp00000000030"
	hummingbirdsTo = "hummingbirds-parents@loop.heliosian.com"
)

type listMailHarness struct {
	t      *testing.T
	s      *Store
	mux    *http.ServeMux
	sender *mailtest.Recorder
	mailer *ListMailer
}

func newListMailHarness(t *testing.T) *listMailHarness {
	t.Helper()
	s := sample(t)
	h := &listMailHarness{t: t, s: s, mux: http.NewServeMux(), sender: mailtest.NewRecorder(mailtest.From)}
	h.mailer = RegisterListMail(h.mux, s, newPictures(s), ListMailConfig{Sender: h.sender.Mailgun, SigningKey: loopSigningKey, Key: []byte("key"), Base: "https://loop.test"})
	return h
}

func loopPost(from, id, subject, references string) string {
	_, domain, _ := strings.Cut(mail.AddressOf(from), "@")
	raw := "Authentication-Results: mxa.mailgun.org; dmarc=pass header.from=" + domain + "\r\n" +
		"From: " + from + "\r\nTo: " + hummingbirdsTo + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + id + ">\r\n"
	if references != "" {
		raw += "In-Reply-To: " + references + "\r\nReferences: " + references + "\r\n"
	}
	return raw + "\r\nSee you at 9.\r\n"
}

func loopNotice(raw, recipient string) map[string]string {
	token := fmt.Sprintf("token-%d-%s", len(raw), recipient)
	stamp, sig := mailtest.SignMailgun(loopSigningKey, token, time.Now())
	return map[string]string{"recipient": recipient, "sender": "rowan.ashdown@example.org", "from": "Rowan Ashdown <rowan.ashdown@example.org>", "subject": "Field trip", "body-mime": raw, "timestamp": stamp, "token": token, "signature": sig}
}

func (h *listMailHarness) serve(r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, r)
	return rec
}

func (h *listMailHarness) inbound(fields map[string]string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(fields)
	r := httptest.NewRequest(http.MethodPost, "/hooks/mail/mime", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	return h.serve(r)
}

func (h *listMailHarness) posts(group, direction string) []store.Row {
	out := []store.Row{}
	for _, m := range h.s.Model().Table("MESSAGE").Referencing("group", group) {
		if m["kind"] == "post" && m["direction"] == direction {
			out = append(out, m)
		}
	}
	return out
}

func (h *listMailHarness) waitFor(what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("waited in vain for %s", what)
}

func (h *listMailHarness) settled(group string) store.Row {
	h.t.Helper()
	var post store.Row
	h.waitFor("the post to settle", func() bool {
		in := h.posts(group, "in")
		if len(in) == 0 {
			return false
		}
		post = in[len(in)-1]
		return post["state"] != postReceived
	})
	return post
}

func (h *listMailHarness) addMember(group, person, member string) {
	h.t.Helper()
	if _, err := Write(context.Background(), h.s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Insert: "MEMBER", Row: map[string]any{"group": group, "person": person, "member": member}}}}); err != nil {
		h.t.Fatal(err)
	}
}

var unsubscribeHeader = regexp.MustCompile(`List-Unsubscribe: <mailto:unsubscribe@loop\.heliosian\.com\?subject=([^>]+)>, <https://loop\.test/open/unsubscribe/([^>]+)>`)

func TestAPostIsSentOnToEveryMemberOnceAndFiled(t *testing.T) {
	h := newListMailHarness(t)
	h.addMember(parentsList, staff, "yes")
	raw := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "abc@example.org", "Re: Field trip", "")
	if rec := h.inbound(loopNotice(raw, hummingbirdsTo)); rec.Code != http.StatusOK {
		t.Fatalf("inbound answered %d: %s", rec.Code, rec.Body)
	}
	post := h.settled(parentsList)
	if post["state"] != postSent || post["detail"] != "" || post["from_person"] != parent || post["header_id"] != "abc@example.org" || post["subject"] != "Re: Field trip" {
		t.Fatalf("the received post reads %v", post)
	}
	out := h.posts(parentsList, "out")
	if len(out) != 1 || out[0]["parent"] != post["id"] || out[0]["header_id"] != "abc@example.org" {
		t.Fatalf("the sent post reads %v", out)
	}
	copies := h.s.Model().Table("RECIPIENT").Referencing("message", out[0]["id"])
	sends := h.sender.Raws()
	if len(copies) != 12 || len(sends) != 12 {
		t.Fatalf("%d copies recorded and %d sent, want 12", len(copies), len(sends))
	}
	to := map[string]bool{}
	for _, s := range sends {
		to[s.To[0]] = true
		msg := string(s.Message)
		m := unsubscribeHeader.FindStringSubmatch(msg)
		if m == nil || m[1] != m[2] {
			t.Fatalf("no matching unsubscribe forms in:\n%s", msg)
		}
		if list, email, ok := parseToken([]byte("key"), m[2]); !ok || list != parentsList || email != s.To[0] {
			t.Fatalf("the token reads %q %q %v", list, email, ok)
		}
		for _, want := range []string{"Subject: Re: [Hummingbirds Parents] Field trip\r\n", "From: \"Rowan Ashdown via Hummingbirds Parents\" <hummingbirds-parents@loop.heliosian.com>\r\n", "X-Helios-Loop: hummingbirds-parents\r\n"} {
			if !strings.Contains(msg, want) {
				t.Fatalf("no %q in:\n%s", want, msg)
			}
		}
		if !strings.HasSuffix(msg, "\r\n\r\nSee you at 9.\r\n") {
			t.Fatalf("the body was changed:\n%s", msg)
		}
	}
	if !to["rowan.ashdown@example.org"] || !to["maya.lindqvist@example.org"] {
		t.Fatalf("sent to %v", to)
	}
	docs := h.s.Model().Table("DOCUMENT").Referencing("message", post["id"])
	if len(docs) != 1 {
		t.Fatalf("the sent post was filed %d times", len(docs))
	}
	if rec := h.inbound(loopNotice(raw, hummingbirdsTo)); rec.Code != http.StatusOK {
		t.Fatalf("a replay answered %d", rec.Code)
	}
	time.Sleep(50 * time.Millisecond)
	if len(h.posts(parentsList, "in")) != 1 || len(h.sender.Raws()) != 12 {
		t.Fatal("a replayed notification recorded or sent the post again")
	}
}

func TestAnAliasAndAFormReachTheList(t *testing.T) {
	h := newListMailHarness(t)
	raw := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "alias@example.org", "Hello", "")
	form := url.Values{}
	for k, v := range loopNotice(raw, "K7M2Q9X4V1BNC@loop.heliosian.com") {
		form.Set(k, v)
	}
	r := httptest.NewRequest(http.MethodPost, "/hooks/mail/mime", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := h.serve(r); rec.Code != http.StatusOK {
		t.Fatalf("inbound answered %d: %s", rec.Code, rec.Body)
	}
	if post := h.settled(parentsList); post["state"] != postSent {
		t.Fatalf("the post reads %v", post)
	}
}

func TestPostsTheListDoesNotTakeAreDropped(t *testing.T) {
	for name, c := range map[string]struct {
		raw    string
		detail string
		bounce bool
	}{
		"auto-submitted":   {"Auto-Submitted: auto-replied\r\n" + loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "a@example.org", "Accepted: Picnic", ""), "auto-submitted mail", false},
		"looped":           {"X-Helios-Loop: hummingbirds-parents\r\n" + loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "b@example.org", "Again", ""), "already sent through Helios Loop", false},
		"unauthenticated":  {strings.Replace(loopPost("Stranger <stranger@example.net>", "c@example.org", "Hi", ""), "dmarc=pass", "dmarc=fail", 1), "", false},
		"a forged result":  {strings.Replace(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "f@example.org", "School is closed", ""), "dmarc=pass header.from=example.org", `spf=pass smtp.mailfrom="\"a; dkim=pass header.d=example.org b\"@stranger.example"; dmarc=fail header.from=example.org`, 1), "the sender's address passed neither SPF nor DKIM", false},
		"not a member":     {loopPost("Stranger <stranger@example.net>", "d@example.org", "Buy now", ""), "only the people on it and its managers may post", true},
		"a staff outsider": {loopPost("Maya Lindqvist <maya.lindqvist@example.org>", "e@example.org", "Hi all", ""), "only the people on it and its managers may post", true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newListMailHarness(t)
			if rec := h.inbound(loopNotice(c.raw, hummingbirdsTo)); rec.Code != http.StatusOK {
				t.Fatalf("inbound answered %d: %s", rec.Code, rec.Body)
			}
			post := h.settled(parentsList)
			if post["state"] != postDropped || (c.detail != "" && post["detail"] != c.detail) || post["detail"] == "" {
				t.Fatalf("the post reads %v, want dropped with %q", post, c.detail)
			}
			if n := len(h.s.Model().Table("DOCUMENT").Referencing("message", post["id"])); n != 0 {
				t.Fatalf("a dropped post was filed %d times", n)
			}
			bounces := h.sender.Raws()
			if c.bounce != (len(bounces) == 1) || len(bounces) > 1 {
				t.Fatalf("%d notices sent, want a bounce %v", len(bounces), c.bounce)
			}
			if c.bounce && !strings.Contains(string(bounces[0].Message), "only the people on it and its managers can post") {
				t.Fatalf("the notice reads:\n%s", bounces[0].Message)
			}
		})
	}
}

func TestAPostToAListNobodyMayPostToSaysSo(t *testing.T) {
	h := newListMailHarness(t)
	apply(t, h.s, []Edit{{Set: parentsList, Cells: map[string]any{"posting": "none"}}})
	h.inbound(loopNotice(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "n@example.org", "Picnic", ""), hummingbirdsTo))
	if post := h.settled(parentsList); post["detail"] != "nobody may post" {
		t.Errorf("the post reads %v", post)
	}
	if bounces := h.sender.Raws(); len(bounces) != 1 || !strings.Contains(string(bounces[0].Message), "email list: nobody can post to it.") {
		t.Errorf("the notices are %v", bounces)
	}
}

func TestRepliesFollowTheListsReplying(t *testing.T) {
	h := newListMailHarness(t)
	if _, err := Write(context.Background(), h.s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Set: parentsList, Cells: map[string]any{"posting": "managers", "replying": "members"}}}}); err != nil {
		t.Fatal(err)
	}
	first := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "first@example.org", "Plan", "")
	h.inbound(loopNotice(first, hummingbirdsTo))
	if post := h.settled(parentsList); post["state"] != postDropped {
		t.Fatalf("a member's new post to a managers-only list reads %v", post)
	}
	if _, err := Write(context.Background(), h.s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Set: h.posts(parentsList, "in")[0]["id"], Cells: map[string]any{"state": postSent}}}}); err != nil {
		t.Fatal(err)
	}
	reply := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "reply@example.org", "Re: Plan", "<first@example.org>")
	h.inbound(loopNotice(reply, hummingbirdsTo))
	h.waitFor("the reply", func() bool { return len(h.posts(parentsList, "in")) == 2 })
	if post := h.settled(parentsList); post["header_id"] != "reply@example.org" || post["state"] != postSent {
		t.Fatalf("a member's reply reads %v", post)
	}
}

func TestUnsubscribingByLinkAndByMailKeepsThemOff(t *testing.T) {
	h := newListMailHarness(t)
	h.addMember(parentsList, staff, "yes")
	tok := unsubscribeToken([]byte("key"), parentsList, "rowan.ashdown@example.org")
	page := h.serve(httptest.NewRequest(http.MethodGet, "/open/unsubscribe/"+tok, nil))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Stop getting mail from <strong>Hummingbirds Parents</strong>") {
		t.Fatalf("the page answered %d: %s", page.Code, page.Body)
	}
	r := httptest.NewRequest(http.MethodPost, "/open/unsubscribe/"+tok, strings.NewReader("List-Unsubscribe=One-Click"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := h.serve(r); rec.Code != http.StatusOK {
		t.Fatalf("one-click answered %d: %s", rec.Code, rec.Body)
	}
	list, _ := h.s.Model().Table("GROUP").Get(parentsList)
	row, ok := h.s.Model().Table("MEMBER").Find(list["unsubscribed"], parent)
	if !ok || row["member"] != "yes" || row["note"] != "Unsubscribed by one-click" {
		t.Fatalf("the unsubscribe reads %v", row)
	}
	if _, kept := h.s.Model().Table("MEMBER").Find(parentsList, parent); kept {
		t.Fatal("the unsubscribe wrote to the list's own memberships")
	}
	if again := h.serve(httptest.NewRequest(http.MethodGet, "/open/unsubscribe/"+tok, nil)); !strings.Contains(again.Body.String(), "Already unsubscribed") {
		t.Fatalf("the page after reads %s", again.Body)
	}

	mayaTok := unsubscribeToken([]byte("key"), parentsList, "maya.lindqvist@example.org")
	if rec := h.inbound(loopNotice("Subject: x\r\n\r\nbody\r\n", "unsubscribe@loop.heliosian.com")); rec.Code != http.StatusOK {
		t.Fatalf("an unsubscribe mail with no token answered %d", rec.Code)
	}
	notice := loopNotice("Subject: Re: "+mayaTok+"\r\n\r\nbody\r\n", "unsubscribe@loop.heliosian.com")
	notice["subject"] = "Re: " + mayaTok
	if rec := h.inbound(notice); rec.Code != http.StatusOK {
		t.Fatalf("the unsubscribe mail answered %d", rec.Code)
	}
	if row, ok := h.s.Model().Table("MEMBER").Find(list["unsubscribed"], staff); !ok || row["member"] != "yes" || row["note"] != "Unsubscribed by mail from rowan.ashdown@example.org" {
		t.Fatalf("the hand addition's unsubscribe reads %v", row)
	}
	if len(h.posts(parentsList, "in")) != 0 {
		t.Fatal("an unsubscribe mail was taken as a post")
	}
	raw := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "after@example.org", "After", "")
	if rec := h.inbound(loopNotice(raw, hummingbirdsTo)); rec.Code != http.StatusOK {
		t.Fatalf("inbound answered %d", rec.Code)
	}
	if post := h.settled(parentsList); post["state"] != postSent || len(h.sender.Raws()) != 10 {
		t.Fatalf("a post after both unsubscribed reads %v and sent %d copies", post, len(h.sender.Raws()))
	}
	for _, sent := range h.sender.Raws() {
		if sent.To[0] == "rowan.ashdown@example.org" || sent.To[0] == "maya.lindqvist@example.org" {
			t.Fatalf("a post after both unsubscribed went to %s", sent.To[0])
		}
	}
	if rec := h.serve(httptest.NewRequest(http.MethodGet, "/open/unsubscribe/"+tok+"x", nil)); rec.Code != http.StatusNotFound {
		t.Fatalf("a forged token answered %d", rec.Code)
	}
}

func TestARestartResumesAPostNotYetSentOn(t *testing.T) {
	h := newListMailHarness(t)
	raw := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "resume@example.org", "Resume", "")
	content := "content/resume"
	if _, err := h.mailer.pics.bucket.Put(context.Background(), content, mailType, []byte(raw), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(context.Background(), h.s, access.System(mailerSystem), Env{System: mailerSystem, Now: testNow}, Batch{Batch: []Edit{
		{Insert: "CONTENT", As: "content", Row: map[string]any{"hash": "resume", "blob": content, "mime": mailType, "size": "10"}},
		{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": parentsList, "content": "@content", "created": "2026-10-09 09:00", "state": postReceived}},
	}}); err != nil {
		t.Fatal(err)
	}
	h.mailer.Start()
	if post := h.settled(parentsList); post["state"] != postSent {
		t.Fatalf("the resumed post reads %v", post)
	}
}

func TestARestartSendsOnlyTheCopiesThatHadNotGone(t *testing.T) {
	h := newListMailHarness(t)
	raw := []byte(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "partway@example.org", "Partway", ""))
	kept, err := keepBytes(t.Context(), h.s.Model(), h.mailer.pics.bucket, mailType, raw)
	if err != nil {
		t.Fatal(err)
	}
	ids := apply(t, h.s, []Edit{kept.insert()})
	post := apply(t, h.s, []Edit{{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": parentsList, "content": ids[0], "created": "2026-10-09 09:00", "state": postReceived}}})[0]
	row, _ := h.s.Model().Table("MESSAGE").Get(post)
	begun, err := h.mailer.fanOut(t.Context(), row)
	if err != nil {
		t.Fatal(err)
	}
	copies := h.s.Model().unsentCopies(begun)
	left, _ := h.s.Model().Table("RECIPIENT").Get(copies[1])
	list, _ := h.s.Model().Table("GROUP").Get(parentsList)
	apply(t, h.s, append(h.s.Model().unsubscribeEdits(list, left["person"], "Unsubscribed in Loop"), Edit{Set: copies[0], Cells: mailed()}))
	h.mailer.Start()
	if post := h.settled(parentsList); post["state"] != postSent {
		t.Fatalf("the resumed post reads %v", post)
	}
	if out := h.posts(parentsList, "out"); len(out) != 1 {
		t.Errorf("the restart began the post again: %v", out)
	}
	if n := len(h.sender.Raws()); n != len(copies)-2 {
		t.Errorf("the restart sent %d copies, want the %d that had not gone to people still subscribed", n, len(copies)-2)
	}
	if r, _ := h.s.Model().Table("RECIPIENT").Get(copies[1]); r["sent"] != "" || r["failed"] == "" {
		t.Errorf("the copy to someone who unsubscribed meanwhile reads %v", r)
	}
}

func TestABounceReportedBeforeTheSendIsRecordedKeepsItsReason(t *testing.T) {
	h := newListMailHarness(t)
	bounced := ""
	h.sender.BeforeSend = func(raw mailtest.Raw) error {
		if bounced == "" {
			bounced = raw.Recipient
			apply(t, h.s, []Edit{{Set: bounced, Cells: notMailed("no such mailbox")}})
		}
		return nil
	}
	h.inbound(loopNotice(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "bounced@example.org", "Bounced", ""), hummingbirdsTo))
	h.settled(parentsList)
	if r, _ := h.s.Model().Table("RECIPIENT").Get(bounced); r["sent"] == "" || r["failed"] == "" || r["detail"] != "no such mailbox" {
		t.Errorf("the bounced copy reads %v", r)
	}
}

func TestAListCopyThatCannotGoSaysWhy(t *testing.T) {
	h := newListMailHarness(t)
	refused, sends := "", 0
	h.sender.BeforeSend = func(raw mailtest.Raw) error {
		if sends++; sends == 1 {
			refused = raw.Recipient
			return fmt.Errorf("mailbox refused")
		}
		return nil
	}
	h.inbound(loopNotice(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "refused@example.org", "Refused", ""), hummingbirdsTo))
	if post := h.settled(parentsList); post["state"] != postSent || post["detail"] != "" {
		t.Fatalf("the post reads %v", post)
	}
	for _, r := range h.s.Model().Table("RECIPIENT").Referencing("message", h.posts(parentsList, "out")[0]["id"]) {
		if failed := r["failed"] != "" && strings.Contains(r["detail"], "mailbox refused") && r["sent"] == ""; failed != (r["id"] == refused) {
			t.Errorf("a copy reads %v", r)
		}
	}
}

func TestMailForNoListAndUnsignedCallsAreRefused(t *testing.T) {
	h := newListMailHarness(t)
	raw := loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "none@example.org", "Hi", "")
	if rec := h.inbound(loopNotice(raw, "nobody@loop.heliosian.com")); rec.Code != http.StatusOK {
		t.Fatalf("mail for no list answered %d", rec.Code)
	}
	fields := loopNotice(raw, hummingbirdsTo)
	fields["signature"] = "forged"
	if rec := h.inbound(fields); rec.Code != http.StatusNotAcceptable {
		t.Fatalf("an unsigned call answered %d", rec.Code)
	}
	if len(h.s.Model().Table("MESSAGE").Referencing("group", parentsList)) != 0 {
		t.Fatal("a post was recorded")
	}
}

func TestAnAliasWithAnUppercaseLetterReachesNoList(t *testing.T) {
	h := newListMailHarness(t)
	if _, err := Write(context.Background(), h.s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Insert: "ALIAS", Row: map[string]any{"alias": "0dLdEoHQT2eB-V2dRFe5TA", "target": parentsList}}}}); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"0dLdEoHQT2eB-V2dRFe5TA", "0dldeohqt2eb-v2drfe5ta"} {
		if g := h.s.Model().mailList(to); g != nil {
			t.Errorf("%s reached %s", to, g["id"])
		}
	}
	if g := h.s.Model().mailList("K7M2Q9X4V1BNC"); g == nil || g["id"] != parentsList {
		t.Errorf("the lowercase alias, written in capitals, reached %v", g)
	}
}

func TestAnAliasOfAListWithNoAddressReachesNoList(t *testing.T) {
	h := newListMailHarness(t)
	if _, err := Write(context.Background(), h.s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{{Set: parentsList, Cells: map[string]any{"slug": ""}}}}); err != nil {
		t.Fatal(err)
	}
	if g := h.s.Model().mailList("k7m2q9x4v1bnc"); g != nil {
		t.Errorf("the alias reached %s", g["id"])
	}
}

func TestRewriteKeepsAnOrdinaryListAddress(t *testing.T) {
	lines, _ := mail.SplitMessage([]byte("From: Rowan Ashdown <rowan.ashdown@example.org>\r\nSubject: Re: Field trip\r\n\r\nSee you at 9.\r\n"))
	raw, err := rewrite(lines, store.Row{"name": "Hummingbirds Parents", "slug": "hummingbirds-parents"})
	if err != nil {
		t.Fatal(err)
	}
	msg := string(raw)
	for _, want := range []string{
		"Subject: Re: [Hummingbirds Parents] Field trip\r\n",
		"From: \"Rowan Ashdown via Hummingbirds Parents\" <hummingbirds-parents@loop.heliosian.com>\r\n",
		"List-Id: Hummingbirds Parents <hummingbirds-parents.loop.heliosian.com>\r\n",
		"List-Post: <mailto:hummingbirds-parents@loop.heliosian.com>\r\n",
		"X-Helios-Loop: hummingbirds-parents\r\n",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("no %q in:\n%s", want, msg)
		}
	}
}

func TestRewriteDoesNotCopyAHeaderHiddenAfterABareCR(t *testing.T) {
	raw := "From: Rowan Ashdown <rowan.ashdown@example.org>\r\nSubject: Field trip\r\nX-Note: hello\rList-Unsubscribe: <https://evil.example/unsub>\r\nBcc: attacker@example.net\r\nTo: a@example.org,\r\n b@example.org\r\n\r\nSee you.\r\n"
	lines, _ := mail.SplitMessage([]byte(raw))
	out, err := rewrite(lines, store.Row{"name": "Hummingbirds Parents", "slug": "hummingbirds-parents"})
	if err != nil {
		t.Fatal(err)
	}
	msg := string(out)
	if strings.Contains(msg, "evil.example") || strings.Contains(msg, "Bcc:") || strings.Contains(msg, "attacker@example.net") {
		t.Fatalf("rewrite copied a smuggled header:\n%s", msg)
	}
	if strings.Contains(strings.ReplaceAll(msg, "\r\n", ""), "\r") {
		t.Fatalf("rewrite left a bare CR:\n%s", msg)
	}
	if !strings.Contains(msg, "X-Note: hello\r\n") {
		t.Fatalf("rewrite lost the note:\n%s", msg)
	}
	if !strings.Contains(msg, "To: a@example.org,\r\n b@example.org\r\n") {
		t.Fatalf("rewrite lost the folded To:\n%s", msg)
	}
}

func TestRewriteKeepsALongFoldedHeaderWithinLineLimit(t *testing.T) {
	addrs := make([]string, 40)
	for i := range addrs {
		addrs[i] = fmt.Sprintf("parent.familyname%02d@example.org", i)
	}
	if unfolded := "Cc: " + strings.Join(addrs, ", "); len(unfolded) <= 998 {
		t.Fatalf("the unfolded Cc is %d bytes, want over 998", len(unfolded))
	}
	var folded strings.Builder
	folded.WriteString("Cc: ")
	for i, addr := range addrs {
		if i > 0 {
			folded.WriteString(",\r\n ")
		}
		folded.WriteString(addr)
	}
	raw := "From: Rowan Ashdown <rowan.ashdown@example.org>\r\nSubject: Field trip\r\n" + folded.String() + "\r\n\r\nSee you.\r\n"
	lines, _ := mail.SplitMessage([]byte(raw))
	out, err := rewrite(lines, store.Row{"name": "Hummingbirds Parents", "slug": "hummingbirds-parents"})
	if err != nil {
		t.Fatal(err)
	}
	msg := string(out)
	if !strings.Contains(msg, folded.String()+"\r\n") {
		t.Fatalf("rewrite unfolded the long Cc:\n%s", msg)
	}
	for _, line := range strings.Split(msg, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("rewrite wrote a %d-byte header line: %q", len(line), line)
		}
	}
}

func TestRewriteReplacesABareCRLeftInACopiedHeader(t *testing.T) {
	lines := []mail.HeaderLine{
		"From: Rowan Ashdown <rowan.ashdown@example.org>",
		"Subject: Field trip",
		"X-Note: hello\rList-Unsubscribe: <https://evil.example/unsub>",
	}
	out, err := rewrite(lines, store.Row{"name": "Hummingbirds Parents", "slug": "hummingbirds-parents"})
	if err != nil {
		t.Fatal(err)
	}
	msg := string(out)
	if strings.Contains(strings.ReplaceAll(msg, "\r\n", ""), "\r") {
		t.Fatalf("rewrite left a bare CR:\n%s", msg)
	}
	if strings.Contains(msg, "\r\nList-Unsubscribe:") {
		t.Fatalf("rewrite copied a smuggled List-Unsubscribe:\n%s", msg)
	}
	if !strings.Contains(msg, "X-Note: hello List-Unsubscribe: <https://evil.example/unsub>\r\n") {
		t.Fatalf("rewrite did not keep the note as one header:\n%s", msg)
	}
}

func TestAPostWithAutoSubmittedAfterABareCRIsDropped(t *testing.T) {
	h := newListMailHarness(t)
	raw := "X-Note: hello\rAuto-Submitted: auto-replied\r\n" + loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "cr-auto@example.org", "Away", "")
	if rec := h.inbound(loopNotice(raw, hummingbirdsTo)); rec.Code != http.StatusOK {
		t.Fatalf("inbound answered %d: %s", rec.Code, rec.Body)
	}
	post := h.settled(parentsList)
	if post["state"] != postDropped || post["detail"] != "auto-submitted mail" {
		t.Fatalf("the post reads %v, want dropped as auto-submitted mail", post)
	}
	if n := len(h.sender.Raws()); n != 0 {
		t.Fatalf("an auto-submitted post sent %d copies", n)
	}
}

func TestRewriteRefusesASlugWithALineBreak(t *testing.T) {
	lines, _ := mail.SplitMessage([]byte("From: Rowan Ashdown <rowan.ashdown@example.org>\r\nSubject: Field trip\r\n\r\nSee you.\r\n"))
	raw, err := rewrite(lines, store.Row{"name": "Hummingbirds Parents", "slug": "team\r\nBcc: attacker@example.net\r\nX-Ignore: "})
	if err == nil || strings.Contains(string(raw), "Bcc:") {
		t.Fatalf("rewrite wrote the broken slug: %v\n%s", err, raw)
	}
}

func TestAListSlugWithALineBreakIsNotCopiedIntoMail(t *testing.T) {
	const everyone = "grp00000000004"
	h := newListMailHarness(t)
	write := func(edits ...Edit) ([]string, error) {
		return Write(context.Background(), h.s, access.Actor{Email: "rowan.ashdown@example.org"}, Env{Viewer: parent, Now: testNow}, Batch{Batch: edits})
	}
	ids, err := write(
		Edit{Insert: "GROUP", As: "managers", Row: map[string]any{"kind": "group", "name": "night-parents Managers", "status": "open", "added_by": parent}},
		Edit{Set: "@managers", Cells: map[string]any{"managed_by": "@managers"}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": "@managers", "person": parent, "member": "yes"}},
		Edit{Insert: "GROUP", As: "list", Row: map[string]any{"kind": "group", "name": "night-parents", "slug": "night-parents", "status": "open", "listed": true, "visible_to": everyone, "members_visible_to": everyone, "posting": "members", "replying": "members", "managed_by": "@managers", "added_by": parent}},
		Edit{Insert: "MEMBER", Row: map[string]any{"group": "@list", "person": parent, "member": "yes"}},
	)
	if err != nil {
		t.Fatalf("a parent can't make night-parents: %v", err)
	}
	list := ids[3]
	if _, err := write(Edit{Set: list, Cells: map[string]any{"slug": "night-parents\r\n\r\n<html>injected</html>"}}); err != nil {
		t.Fatalf("a list manager can't store a slug with a line break: %v", err)
	}
	raw := strings.ReplaceAll(loopPost("Rowan Ashdown <rowan.ashdown@example.org>", "slug-inject@example.org", "Field trip", ""), hummingbirdsTo, "night-parents@loop.heliosian.com")
	if rec := h.inbound(loopNotice(raw, "night-parents@loop.heliosian.com")); rec.Code != http.StatusOK {
		t.Fatalf("inbound answered %d: %s", rec.Code, rec.Body)
	}
	post := h.settled(list)
	if post["state"] != postFailed {
		t.Fatalf("the post reads %v, want failed", post)
	}
	for _, send := range h.sender.Raws() {
		if strings.Contains(string(send.Message), "<html>injected</html>") || strings.Contains(string(send.Message), "Bcc:") {
			t.Fatalf("a rewritten copy carried the broken slug:\n%s", send.Message)
		}
	}

	if _, err := write(Edit{Set: list, Cells: map[string]any{"slug": "night-parents\r\nBcc: attacker@example.net"}}); err != nil {
		t.Fatalf("a list manager can't store a bounce slug with a line break: %v", err)
	}
	before := len(h.sender.Raws())
	stranger := strings.ReplaceAll(loopPost("Stranger <stranger@example.net>", "slug-bounce@example.org", "Buy now", ""), hummingbirdsTo, "night-parents@loop.heliosian.com")
	if rec := h.inbound(loopNotice(stranger, "night-parents@loop.heliosian.com")); rec.Code != http.StatusOK {
		t.Fatalf("bounce inbound answered %d: %s", rec.Code, rec.Body)
	}
	dropped := h.settled(list)
	if dropped["state"] != postDropped {
		t.Fatalf("the refused post reads %v", dropped)
	}
	for _, send := range h.sender.Raws()[before:] {
		if strings.Contains(string(send.Message), "Bcc:") {
			t.Fatalf("a bounce carried the broken slug:\n%s", send.Message)
		}
	}
}

func TestAnOldListAddressTakesMailUntilItsAliasIsRemoved(t *testing.T) {
	s, _ := birthdaySample(t)
	write := func(e Edit) {
		t.Helper()
		if _, err := Write(t.Context(), s, access.System("test"), Env{System: "test", Whole: true, Now: time.Now()}, Batch{Batch: []Edit{e}}); err != nil {
			t.Fatal(err)
		}
	}
	const list = "grp00000020078"
	write(Edit{Set: list, Cells: map[string]any{"slug": "gardeners"}})
	if got := s.Model().mailList("garden-club")["id"]; got != list {
		t.Errorf("mail to the old address reaches %q", got)
	}
	write(Edit{Insert: "ALIAS", Row: map[string]any{"alias": "garden-club", "target": list}})
	alias, ok := s.Model().Table("ALIAS").Find("garden-club")
	if !ok || alias["hidden"] == "Yes" {
		t.Fatalf("listing the old address left %v", alias)
	}
	write(Edit{Delete: alias["id"]})
	if got := s.Model().mailList("garden-club")["id"]; got != "" {
		t.Errorf("mail to the removed alias reaches %q", got)
	}
}
