package mail

import (
	"fmt"
	"io"
	netmail "net/mail"
	"strings"
	"testing"
)

func nestedMessage(depth int) string {
	var raw strings.Builder
	raw.WriteString("From: a@example.org\r\nContent-Type: multipart/mixed; boundary=b0\r\n\r\n")
	for i := 0; i < depth-1; i++ {
		fmt.Fprintf(&raw, "--b%d\r\nContent-Type: multipart/mixed; boundary=b%d\r\n\r\n", i, i+1)
	}
	fmt.Fprintf(&raw, "--b%d\r\nContent-Type: text/plain\r\n\r\nWords.\r\n", depth-1)
	for i := depth - 1; i >= 0; i-- {
		fmt.Fprintf(&raw, "--b%d--\r\n", i)
	}
	return raw.String()
}

func TestPartsRefusesDeepNesting(t *testing.T) {
	for _, depth := range []int{1, 2, 100, 101, 1000} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			found, bodies, err := parts(t, nestedMessage(depth))
			if depth > 100 {
				if err == nil || !strings.Contains(err.Error(), "nested multipart") || len(found) != 0 {
					t.Fatalf("deep mail: %d parts, %v", len(found), err)
				}
				return
			}
			if err != nil || len(found) != 1 || bodies[0] != "Words." {
				t.Fatalf("ordinary mail: %d parts, %q, %v", len(found), bodies, err)
			}
		})
	}
}

func TestReplyRefusesDeepNesting(t *testing.T) {
	if _, err := ParseReply([]byte(nestedMessage(101))); err == nil || !strings.Contains(err.Error(), "nested multipart") {
		t.Fatalf("deep reply: %v", err)
	}
}

func parts(t *testing.T, raw string) ([]Part, []string, error) {
	t.Helper()
	msg, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	found, bodies := []Part{}, []string{}
	err = Parts(msg, func(p Part) error {
		reader, err := p.Text()
		if err != nil {
			return err
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		found = append(found, p)
		bodies = append(bodies, string(body))
		return nil
	})
	return found, bodies, err
}

func TestPartsDecodesEachLeaf(t *testing.T) {
	raw := strings.Join([]string{
		"From: a@example.org",
		`Content-Type: multipart/mixed; boundary="outer"`,
		"",
		"--outer",
		`Content-Type: multipart/alternative; boundary="inner"`,
		"",
		"--inner",
		"Content-Type: text/plain; charset=iso-8859-1",
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"Caf=E9 at n=",
		"oon.",
		"--inner",
		"Content-Type: text/html; charset=utf-8",
		"Content-Transfer-Encoding: base64",
		"",
		"PHA+Q2Fmw6k8L3A+",
		"--inner--",
		"--outer",
		`Content-Type: application/octet-stream; name="invite.ics"`,
		`Content-Disposition: attachment; filename="Invite.ICS"`,
		"",
		"BEGIN:VCALENDAR",
		"--outer--",
		"",
	}, "\r\n")
	found, bodies, err := parts(t, raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 3 {
		t.Fatalf("parts = %+v", found)
	}
	if found[0].MediaType != "text/plain" || bodies[0] != "Café at noon." {
		t.Errorf("plain part = %+v %q", found[0], bodies[0])
	}
	if found[1].MediaType != "text/html" || bodies[1] != "<p>Café</p>" {
		t.Errorf("html part = %+v %q", found[1], bodies[1])
	}
	if found[2].Disposition != "attachment" || found[2].Name != "Invite.ICS" || bodies[2] != "BEGIN:VCALENDAR" {
		t.Errorf("attachment = %+v %q", found[2], bodies[2])
	}
}

func TestPartsTakesPlainTextWhenUntyped(t *testing.T) {
	found, bodies, err := parts(t, "From: a@example.org\r\n\r\nWords.\r\n")
	if err != nil || len(found) != 1 || found[0].MediaType != "text/plain" || bodies[0] != "Words.\r\n" {
		t.Fatalf("parts = %+v %q, %v", found, bodies, err)
	}
}

func TestPartsRefusesABadContentType(t *testing.T) {
	if _, _, err := parts(t, "From: a@example.org\r\nContent-Type: text/\r\n\r\nWords.\r\n"); err == nil {
		t.Fatal("a bad content type was read")
	}
	if _, _, err := parts(t, "From: a@example.org\r\nContent-Type: text/plain; charset=no-such-charset\r\n\r\nWords.\r\n"); err == nil {
		t.Fatal("an unknown charset was read")
	}
}

func TestPartsRefusesTooManyParts(t *testing.T) {
	mail := func(parts int) string {
		return "Content-Type: multipart/mixed; boundary=b\r\n\r\n" + strings.Repeat("--b\r\n\r\na\r\n", parts) + "--b--\r\n"
	}
	if found, _, err := parts(t, mail(maxMIMEParts-1)); err != nil || len(found) != maxMIMEParts-1 {
		t.Errorf("a mail of %d parts and their container read %d, %v", maxMIMEParts-1, len(found), err)
	}
	if _, _, err := parts(t, mail(maxMIMEParts)); err == nil || !strings.Contains(err.Error(), "more than 1000 parts") {
		t.Errorf("a mail of %d parts and their container answers %v", maxMIMEParts, err)
	}
}
