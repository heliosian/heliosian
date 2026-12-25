package mail

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"

	"golang.org/x/net/html/charset"
)

type Part struct {
	MediaType   string
	Disposition string
	Name        string
	ContentID   string
	Body        io.Reader
	charset     string
}

const (
	maxMIMEDepth = 100
	maxMIMEParts = 1000
)

type partVisitor func(Part, partChildren) error
type partChildren func(partVisitor) error

func (p Part) Text() (io.Reader, error) {
	if p.charset == "" || !strings.HasPrefix(p.MediaType, "text/") {
		return p.Body, nil
	}
	reader, err := charset.NewReaderLabel(p.charset, p.Body)
	if err != nil {
		return nil, fmt.Errorf("charset %q: %w", p.charset, err)
	}
	return reader, nil
}

func Parts(msg *netmail.Message, each func(Part) error) error {
	var visit partVisitor
	visit = func(p Part, children partChildren) error {
		if children != nil {
			return children(visit)
		}
		return each(p)
	}
	return visitMessage(msg, visit)
}

func visitMessage(msg *netmail.Message, visit partVisitor) error {
	h := msg.Header
	return walk(h.Get("Content-Type"), h.Get("Content-Transfer-Encoding"), h.Get("Content-Disposition"), h.Get("Content-Id"), msg.Body, visit, 0, new(int))
}

func walk(contentType, encoding, disposition, contentID string, body io.Reader, visit partVisitor, depth int, parts *int) error {
	if *parts++; *parts > maxMIMEParts {
		return fmt.Errorf("mail has more than %d parts", maxMIMEParts)
	}
	if contentType == "" {
		contentType = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return fmt.Errorf("content type %q: %w", contentType, err)
	}
	kind, dispositionParams, _ := mime.ParseMediaType(disposition)
	name := dispositionParams["filename"]
	if name == "" {
		name = params["name"]
	}
	content := body
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		content = base64.NewDecoder(base64.StdEncoding, content)
	case "quoted-printable":
		content = quotedprintable.NewReader(content)
	}
	p := Part{MediaType: mediaType, Disposition: kind, Name: name, ContentID: strings.Trim(strings.TrimSpace(contentID), "<>"), Body: content, charset: params["charset"]}
	if !strings.HasPrefix(mediaType, "multipart/") || kind == "attachment" || name != "" {
		return visit(p, nil)
	}
	if depth >= maxMIMEDepth {
		return fmt.Errorf("mail has more than %d nested multipart containers", maxMIMEDepth)
	}
	return visit(p, func(childVisitor partVisitor) error {
		reader := multipart.NewReader(content, params["boundary"])
		for {
			part, err := reader.NextRawPart()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if err := walk(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part.Header.Get("Content-Disposition"), part.Header.Get("Content-Id"), part, childVisitor, depth+1, parts); err != nil {
				return err
			}
		}
	})
}
