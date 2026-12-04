package mail

import (
	"strings"
	"testing"
)

func TestMessageViewKeepsMixedTextAroundAttachments(t *testing.T) {
	raw := strings.Join([]string{
		"From: office@example.org",
		"Content-Type: multipart/mixed; boundary=outer",
		"",
		"--outer",
		"Content-Type: text/plain",
		"",
		"The form is attached.",
		"--outer",
		"Content-Type: application/pdf",
		"Content-Disposition: attachment; filename=form.pdf",
		"",
		"%PDF",
		"--outer",
		"Content-Type: text/plain",
		"",
		"Sign below the <line>.",
		"--outer",
		"Content-Type: multipart/alternative; boundary=alt",
		"",
		"--alt",
		"Content-Type: text/plain",
		"",
		"Return it within two days.",
		"--alt",
		"Content-Type: text/html",
		"",
		"<p>Return it within <strong>two days</strong>.</p>",
		"--alt--",
		"--outer--",
	}, "\r\n")
	view, err := MessageView([]byte(raw), "/part/")
	if err != nil {
		t.Fatal(err)
	}
	want := `<div class="message-text">The form is attached.</div><div class="message-text">Sign below the &lt;line&gt;.</div><div><p>Return it within <strong>two days</strong>.</p></div>`
	if view.Text != "" || view.HTML != want {
		t.Fatalf("mixed body: %+v", view)
	}
	if len(view.Attachments) != 1 || view.Attachments[0] != (AttachmentView{Part: 2, Name: "form.pdf"}) {
		t.Fatalf("attachments: %+v", view.Attachments)
	}
	if _, _, bytes, err := MessageAttachment([]byte(raw), 2); err != nil || string(bytes) != "%PDF" {
		t.Fatalf("second MIME leaf: %q, %v", bytes, err)
	}
}

func TestMessageViewChoosesADisplayableAlternative(t *testing.T) {
	const plain = "The meeting starts at 6 p.m."
	for _, tc := range []struct {
		name, markup, wantText, wantHTML string
	}{
		{"remote flyer", `<p><img src="https://example.org/flyer.png"></p>`, plain, ""},
		{"empty layout", "<p>&nbsp;<br></p><table><tr><td> </td></tr></table>", plain, ""},
		{"embedded flyer", `<img src="cid:flyer@example.org" alt="Meeting flyer">`, "", `<img src="/part/3?inline" alt="Meeting flyer"/>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Join([]string{
				"From: office@example.org",
				"Content-Type: multipart/alternative; boundary=alt",
				"",
				"--alt",
				"Content-Type: text/plain",
				"",
				plain,
				"--alt",
				"Content-Type: multipart/related; boundary=related",
				"",
				"--related",
				"Content-Type: text/html",
				"",
				tc.markup,
				"--related",
				"Content-Type: image/png",
				"Content-ID: <flyer@example.org>",
				"",
				"flyer bytes",
				"--related--",
				"--alt--",
			}, "\r\n")
			view, err := MessageView([]byte(raw), "/part/")
			if err != nil {
				t.Fatal(err)
			}
			if view.Text != tc.wantText || view.HTML != tc.wantHTML {
				t.Fatalf("alternative: text = %q, html = %q", view.Text, view.HTML)
			}
		})
	}
}
