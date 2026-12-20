package mail

import (
	"encoding/base64"
	"fmt"
	"maps"
	"mime"
	netmail "net/mail"
	"slices"
	"strings"
	"time"
)

type Message struct {
	To          []string
	CC          []string
	ReplyTo     []string
	FromName    string
	Subject     string
	HTML        string
	Text        string
	Attachments []Attachment
	Headers     map[string]string
}

func FromLine(from string, m Message) string {
	if m.FromName == "" {
		return from
	}
	return (&netmail.Address{Name: m.FromName, Address: AddressOf(from)}).String()
}

type Attachment struct {
	Name        string
	ContentType string
	Content     []byte
}

func Line(name, value string) (string, error) {
	if name == "" || strings.ContainsAny(name, ":\r\n") {
		return "", fmt.Errorf("mail: header name %q", name)
	}
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("mail: header %s has a line break", name)
	}
	return name + ": " + value + "\r\n", nil
}

func Compose(from string, m Message) (string, error) {
	boundary := fmt.Sprintf("hca-%d", time.Now().UnixNano())
	outer := "mixed-" + boundary
	var b strings.Builder
	write := func(name, value string) error {
		line, err := Line(name, value)
		if err != nil {
			return err
		}
		b.WriteString(line)
		return nil
	}
	if err := write("From", FromLine(from, m)); err != nil {
		return "", err
	}
	if err := write("To", strings.Join(m.To, ", ")); err != nil {
		return "", err
	}
	if len(m.CC) > 0 {
		if err := write("Cc", strings.Join(m.CC, ", ")); err != nil {
			return "", err
		}
	}
	if len(m.ReplyTo) > 0 {
		if err := write("Reply-To", strings.Join(m.ReplyTo, ", ")); err != nil {
			return "", err
		}
	}
	if err := write("Subject", mime.QEncoding.Encode("utf-8", m.Subject)); err != nil {
		return "", err
	}
	if err := write("Date", time.Now().Format(time.RFC1123Z)); err != nil {
		return "", err
	}
	for _, k := range slices.Sorted(maps.Keys(m.Headers)) {
		if err := write(k, m.Headers[k]); err != nil {
			return "", err
		}
	}
	if err := write("MIME-Version", "1.0"); err != nil {
		return "", err
	}
	for _, a := range m.Attachments {
		if strings.ContainsAny(a.Name, "\r\n") || strings.ContainsAny(a.ContentType, "\r\n") {
			return "", fmt.Errorf("mail: attachment header has a line break")
		}
	}
	if len(m.Attachments) > 0 {
		fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", outer)
		fmt.Fprintf(&b, "--%s\r\n", outer)
	}
	fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)
	text := m.Text
	if text == "" {
		text = m.Subject
	}
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, crlf(text))
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, crlf(m.HTML))
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	if len(m.Attachments) > 0 {
		for _, a := range m.Attachments {
			fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; name=%q\r\nContent-Disposition: attachment; filename=%q\r\nContent-Transfer-Encoding: base64\r\n\r\n", outer, a.ContentType, a.Name, a.Name)
			enc := base64.StdEncoding.EncodeToString(a.Content)
			for len(enc) > 76 {
				b.WriteString(enc[:76] + "\r\n")
				enc = enc[76:]
			}
			b.WriteString(enc + "\r\n")
		}
		fmt.Fprintf(&b, "--%s--\r\n", outer)
	}
	return b.String(), nil
}

func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}
