package mail

import (
	"bytes"
	"context"
	"io"
	"net/http"
	netmail "net/mail"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/intercept"
)

func TestMailgunPostsTheMessage(t *testing.T) {
	var path, contentType string
	var got map[string][]string
	var attachment struct{ name, kind, content string }
	intercept.Install(Host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		contentType = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		got = r.MultipartForm.Value
		f, header, err := r.FormFile("attachment")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(f)
		attachment.name, attachment.kind, attachment.content = header.Filename, header.Header.Get("Content-Type"), string(body)
		w.Write([]byte(`{"id":"<x@example.org>","message":"Queued. Thank you."}`))
	}))
	m := NewMailgun("key-test", "HCA-Team <team@example.org>")
	msg := Message{To: []string{"a@example.org"}, CC: []string{"b@example.org"}, ReplyTo: []string{"b@example.org"}, Subject: "Hi", HTML: "<p>Hi</p>", Text: "Hi",
		Headers:     map[string]string{"Message-Id": "<one@example.org>", "In-Reply-To": "<zero@example.org>"},
		Attachments: []Attachment{{Name: "invite.ics", ContentType: "text/calendar; method=REQUEST", Content: []byte("BEGIN:VCALENDAR")}}}
	if err := m.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if path != "/v3/example.org/messages" || !strings.HasPrefix(contentType, "multipart/form-data") {
		t.Fatalf("posted %s as %s", path, contentType)
	}
	want := map[string][]string{
		"from": {"HCA-Team <team@example.org>"}, "to": {"a@example.org"}, "cc": {"b@example.org"}, "subject": {"Hi"}, "html": {"<p>Hi</p>"}, "text": {"Hi"},
		"h:Reply-To": {"b@example.org"}, "h:Message-Id": {"<one@example.org>"}, "h:In-Reply-To": {"<zero@example.org>"},
	}
	for k, v := range want {
		if !slices.Equal(got[k], v) {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("fields %v", got)
	}
	if attachment.name != "invite.ics" || attachment.kind != "text/calendar; method=REQUEST" || attachment.content != "BEGIN:VCALENDAR" {
		t.Errorf("attachment %+v", attachment)
	}
}

func TestComposeCarriesReplyTo(t *testing.T) {
	out, err := Compose("HCA-Team <team@example.org>", Message{To: []string{"a@example.org"}, ReplyTo: []string{"b@example.org"}, Subject: "Hi", HTML: "<p>Hi</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("Reply-To: b@example.org\r\n")) || !bytes.Contains(out, []byte("multipart/alternative")) {
		t.Fatalf("composed:\n%s", out)
	}
}

func TestSenderNamesStayInsideTheFromAddress(t *testing.T) {
	for _, name := range []string{
		"Rowan Ashdown",
		"Rowan, Maya and Étienne",
		"Rowan <attacker@example.net>",
		"when@reply.heliosian.com\r\nReply-To: attacker@example.net\r\nX-Injected: yes",
		"Rowan\nBcc: attacker@example.net",
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := Compose("Helios When <when@reply.heliosian.com>", Message{
				FromName: name, To: []string{"guest@example.org"}, ReplyTo: []string{"host@example.org"}, Subject: "Invitation", Text: "Come along",
			})
			if err != nil {
				t.Fatal(err)
			}
			msg, err := netmail.ReadMessage(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			if len(msg.Header["Reply-To"]) != 1 || msg.Header.Get("Reply-To") != "host@example.org" || msg.Header.Get("X-Injected") != "" || msg.Header.Get("Bcc") != "" {
				t.Fatalf("the display name injected headers: %v", msg.Header)
			}
			from, err := msg.Header.AddressList("From")
			if err != nil || len(from) != 1 || from[0].Address != "when@reply.heliosian.com" || from[0].Name != name {
				t.Fatalf("sender = %v, %v; want the service address with display name %q", from, err, name)
			}
		})
	}
}

func TestAHeaderWithALineBreakIsNotSent(t *testing.T) {
	_, err := Compose("Helios When <when@reply.heliosian.com>", Message{
		To: []string{"guest@example.org"}, Subject: "Invitation", Text: "Come along",
		Headers: map[string]string{"X-Helios-Loop": "team\r\nBcc: attacker@example.net"},
	})
	if err == nil {
		t.Fatal("composed a header value that breaks the line")
	}
}

func TestASubjectLineBreakStaysInTheSubject(t *testing.T) {
	raw, err := Compose("Helios When <when@reply.heliosian.com>", Message{
		To: []string{"guest@example.org"}, Subject: "Hello\r\nBcc: attacker@example.net", Text: "Come along",
	})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" || !strings.Contains(msg.Header.Get("Subject"), "Hello") {
		t.Fatalf("subject broke the header: %v", msg.Header)
	}
}
