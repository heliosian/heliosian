package mail

import (
	"bytes"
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

type Writer struct {
	bytes.Buffer
	err error
}

func (w *Writer) Header(name, value string) {
	if w.err != nil {
		return
	}
	if name == "" || strings.ContainsAny(name, ":\r\n") {
		w.err = fmt.Errorf("mail: header name %q", name)
		return
	}
	if strings.ContainsAny(value, "\r\n") {
		w.err = fmt.Errorf("mail: header %s has a line break", name)
		return
	}
	w.WriteString(name + ": " + value + "\r\n")
}

func (w *Writer) Result() ([]byte, error) {
	if w.err != nil {
		return nil, w.err
	}
	return w.Bytes(), nil
}

func Compose(from string, m Message) ([]byte, error) {
	boundary := fmt.Sprintf("hca-%d", time.Now().UnixNano())
	outer := "mixed-" + boundary
	var w Writer
	w.Header("From", FromLine(from, m))
	w.Header("To", strings.Join(m.To, ", "))
	if len(m.CC) > 0 {
		w.Header("Cc", strings.Join(m.CC, ", "))
	}
	if len(m.ReplyTo) > 0 {
		w.Header("Reply-To", strings.Join(m.ReplyTo, ", "))
	}
	w.Header("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	w.Header("Date", time.Now().Format(time.RFC1123Z))
	for _, k := range slices.Sorted(maps.Keys(m.Headers)) {
		w.Header(k, m.Headers[k])
	}
	w.Header("MIME-Version", "1.0")
	if len(m.Attachments) > 0 {
		w.Header("Content-Type", fmt.Sprintf("multipart/mixed; boundary=%q", outer))
		fmt.Fprintf(&w, "\r\n--%s\r\n", outer)
	}
	w.Header("Content-Type", fmt.Sprintf("multipart/alternative; boundary=%q", boundary))
	w.WriteString("\r\n")
	text := m.Text
	if text == "" {
		text = m.Subject
	}
	fmt.Fprintf(&w, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, crlf(text))
	fmt.Fprintf(&w, "--%s\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, crlf(m.HTML))
	fmt.Fprintf(&w, "--%s--\r\n", boundary)
	if len(m.Attachments) > 0 {
		for _, a := range m.Attachments {
			fmt.Fprintf(&w, "--%s\r\n", outer)
			w.Header("Content-Type", fmt.Sprintf("%s; name=%q", a.ContentType, a.Name))
			w.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", a.Name))
			w.Header("Content-Transfer-Encoding", "base64")
			w.WriteString("\r\n")
			enc := base64.StdEncoding.EncodeToString(a.Content)
			for len(enc) > 76 {
				w.WriteString(enc[:76] + "\r\n")
				enc = enc[76:]
			}
			w.WriteString(enc + "\r\n")
		}
		fmt.Fprintf(&w, "--%s--\r\n", outer)
	}
	return w.Result()
}

func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}
