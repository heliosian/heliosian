package mail

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/mail"
	"net/textproto"
	"slices"
	"strings"
	"time"
)

const (
	Host         = "api.mailgun.net"
	CopyVariable = "recipient"
)

type Mailgun struct {
	Key, from string
}

func NewMailgun(key, from string) *Mailgun {
	return &Mailgun{Key: key, from: from}
}

func (m *Mailgun) From() string {
	return m.from
}

func domainOf(from string) (string, error) {
	address := from
	if parsed, err := mail.ParseAddress(from); err == nil {
		address = parsed.Address
	}
	_, domain, ok := strings.Cut(address, "@")
	if !ok || domain == "" {
		return "", fmt.Errorf("mail: no domain in %q", from)
	}
	return domain, nil
}

func (m *Mailgun) do(ctx context.Context, req *http.Request) (*http.Response, error) {
	req.SetBasicAuth("api", m.Key)
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		reply, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
		return nil, fmt.Errorf("mail: mailgun %d: %s", resp.StatusCode, strings.TrimSpace(string(reply)))
	}
	return resp, nil
}

func (m *Mailgun) post(ctx context.Context, domain, endpoint string, body *bytes.Buffer, contentType string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequest(http.MethodPost, "https://"+Host+"/v3/"+domain+"/"+endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := m.do(ctx, req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func filePart(form *multipart.Writer, field, name, contentType string, content []byte) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, name))
	header.Set("Content-Type", contentType)
	part, err := form.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(content)
	return err
}

func (m *Mailgun) Send(ctx context.Context, msg Message) error {
	if len(msg.To) == 0 {
		return fmt.Errorf("mail: no recipient")
	}
	domain, err := domainOf(m.from)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	fields := [][2]string{{"from", FromLine(m.from, msg)}, {"subject", msg.Subject}, {"html", msg.HTML}}
	if msg.Text != "" {
		fields = append(fields, [2]string{"text", msg.Text})
	}
	for _, to := range msg.To {
		fields = append(fields, [2]string{"to", to})
	}
	for _, cc := range msg.CC {
		fields = append(fields, [2]string{"cc", cc})
	}
	if len(msg.ReplyTo) > 0 {
		fields = append(fields, [2]string{"h:Reply-To", strings.Join(msg.ReplyTo, ", ")})
	}
	for _, k := range slices.Sorted(maps.Keys(msg.Headers)) {
		fields = append(fields, [2]string{"h:" + k, msg.Headers[k]})
	}
	for _, f := range fields {
		if err := form.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	for _, a := range msg.Attachments {
		if err := filePart(form, "attachment", a.Name, a.ContentType, a.Content); err != nil {
			return err
		}
	}
	if err := form.Close(); err != nil {
		return err
	}
	return m.post(ctx, domain, "messages", &body, form.FormDataContentType())
}

func (m *Mailgun) SendRaw(ctx context.Context, from string, to []string, raw []byte) error {
	return m.sendMIME(ctx, from, to, raw, nil)
}

func (m *Mailgun) SendCopy(ctx context.Context, from string, envelope []string, raw []byte, recipient string) error {
	return m.sendMIME(ctx, from, envelope, raw, [][2]string{{"v:" + CopyVariable, recipient}})
}

func MessageID(id, from string) string {
	domain, _ := domainOf(from)
	return "<" + id + "@" + domain + ">"
}

func (m *Mailgun) sendMIME(ctx context.Context, from string, to []string, raw []byte, fields [][2]string) error {
	if len(to) == 0 {
		return fmt.Errorf("mail: no recipient")
	}
	domain, err := domainOf(from)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, rcpt := range to {
		fields = append(fields, [2]string{"to", rcpt})
	}
	for _, f := range fields {
		if err := form.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	if err := filePart(form, "message", "message.eml", "message/rfc822", raw); err != nil {
		return err
	}
	if err := form.Close(); err != nil {
		return err
	}
	return m.post(ctx, domain, "messages.mime", &body, form.FormDataContentType())
}
