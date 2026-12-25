package db

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	netmail "net/mail"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"heliosian/internal/blob"
	"heliosian/internal/mail"
	"heliosian/internal/store"
	"heliosian/internal/tomarkdown"
)

const (
	extractActor   = "extract"
	pdfType        = "application/pdf"
	extractTimeout = 30 * time.Minute
	extractAsks    = 3
	documentsMost  = 500
	textMost       = 2 << 20
)

type Extractor struct {
	s      *Store
	bucket *blob.Bucket
	client anthropic.Client
	asked  map[string]int
}

type extracted struct {
	relation                   string
	body                       []byte
	mime, name, contentID, url string
	title, skip                string
	firstPage, lastPage        int
}

type extractFunc func(x *Extractor, ctx context.Context, m *Model, doc, content store.Row, raw []byte) ([]extracted, error)

var extractors = map[string]extractFunc{
	"message/rfc822": bytesOnly(mailParts),
	"text/html":      bytesOnly(htmlMarkdown),
	"text/plain":     bytesOnly(textMarkdown),
	pdfType:          (*Extractor).readPDF,
	"image/jpeg":     (*Extractor).readImage,
	"image/png":      (*Extractor).readImage,
	"image/gif":      (*Extractor).readImage,
	"image/bmp":      (*Extractor).readImage,
	"image/webp":     (*Extractor).readImage,
}

func bytesOnly(read func([]byte) ([]extracted, error)) extractFunc {
	return func(_ *Extractor, _ context.Context, _ *Model, _, _ store.Row, raw []byte) ([]extracted, error) {
		return read(raw)
	}
}

func extractable(kind string) bool {
	_, ok := extractors[kind]
	return ok
}

func NewExtractor(s *Store, bucket *blob.Bucket, anthropicKey string) *Extractor {
	x := &Extractor{s: s, bucket: bucket, client: anthropic.NewClient(option.WithAPIKey(anthropicKey), option.WithRequestTimeout(extractTimeout)), asked: map[string]int{}}
	in := s.Model().services.inbox(extractInbox)
	go in.readDocuments("extract", x.pending, x.read)
	in.wake.poke()
	return x
}

func (x *Extractor) read(id string) error {
	start := time.Now()
	n, err := x.extract(id)
	if errors.Is(err, errAskAgain) {
		x.asked[id]++
		if x.asked[id] >= extractAsks {
			return fmt.Errorf("asked %d times: %v", x.asked[id], err)
		}
	}
	if err != nil {
		return err
	}
	slog.Info("extract: made", "document", id, "children", n, "took", time.Since(start).Round(time.Millisecond))
	return nil
}

func baseType(mimeType string) string {
	base, _, err := mime.ParseMediaType(mimeType)
	if err != nil {
		return mimeType
	}
	return base
}

func (x *Extractor) pending() []string {
	m := x.s.Model()
	contents := m.Table("CONTENT")
	out := []string{}
	for _, row := range m.Table("DOCUMENT").All() {
		if row["extracted"] != "" || row["content"] == "" {
			continue
		}
		c, ok := contents.Get(row["content"])
		if !ok {
			continue
		}
		if extractable(baseType(c["mime"])) {
			out = append(out, row["id"])
		}
	}
	return out
}

func mailParts(raw []byte) ([]extracted, error) {
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("not a mail message: %w", err)
	}
	out := []extracted{}
	err = mail.Parts(msg, func(part mail.Part) error {
		reader, err := part.Text()
		if err != nil {
			return fmt.Errorf("part %d: %w", len(out)+1, err)
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			return fmt.Errorf("part %d: %w", len(out)+1, err)
		}
		name, err := new(mime.WordDecoder).DecodeHeader(part.Name)
		if err != nil {
			name = part.Name
		}
		mimeType := http.DetectContentType(body)
		if part.MediaType == "message/rfc822" {
			if _, err := netmail.ReadMessage(bytes.NewReader(body)); err == nil {
				mimeType = "message/rfc822"
			}
		}
		out = append(out, extracted{relation: "part", body: body, mime: mimeType, name: name, contentID: part.ContentID})
		return nil
	})
	return out, err
}

func markdownExtract(markdown string) []extracted {
	if markdown == "" {
		return nil
	}
	return []extracted{{relation: "extract", body: []byte(markdown), mime: "text/markdown"}}
}

func pageMarkdown(raw []byte) (string, error) {
	markdown, err := tomarkdown.HTML(string(raw), (&tomarkdown.LinkResolver{}).Links(&url.URL{}))
	if err != nil {
		return "", err
	}
	return tomarkdown.Trim(markdown), nil
}

func htmlMarkdown(raw []byte) ([]extracted, error) {
	markdown, err := pageMarkdown(raw)
	if err != nil {
		return nil, err
	}
	images, err := htmlImages(raw)
	if err != nil {
		return nil, err
	}
	return append(markdownExtract(markdown), images...), nil
}

func textMarkdown(raw []byte) ([]extracted, error) {
	return markdownExtract(tomarkdown.Trim(tomarkdown.Text(string(raw)))), nil
}

func (m *Model) htmlAlongside(doc store.Row) bool {
	if doc["relation"] != "part" {
		return false
	}
	contents := m.Table("CONTENT")
	return slices.ContainsFunc(m.Table("DOCUMENT").Referencing("parent", doc["parent"]), func(sibling store.Row) bool {
		c, _ := contents.Get(sibling["content"])
		return sibling["relation"] == "part" && baseType(c["mime"]) == "text/html"
	})
}

func (m *Model) roomFor(children []extracted, root, id string) []extracted {
	if len(children) > 0 && m.Table("DOCUMENT").above(id) == nestMost {
		slog.Warn("extract: nested too deep, keeping nothing more under it", "root", root, "document", id, "made", len(children))
		return nil
	}
	under := m.Table("DOCUMENT").Referencing("terminal", root)
	if room := max(0, documentsMost-len(under)); len(children) > room {
		slog.Warn("extract: too many documents under one, keeping the first", "root", root, "document", id, "made", len(children), "kept", room)
		children = children[:room]
	}
	room := textMost
	for _, d := range under {
		if d["relation"] == "extract" {
			content, _ := m.Table("CONTENT").Get(d["content"])
			size, _ := strconv.Atoi(content["size"])
			room -= size
		}
	}
	kept := []extracted{}
	for _, child := range children {
		if child.relation == "extract" && len(child.body) > max(0, room) {
			slog.Warn("extract: too much text under one, keeping the first", "root", root, "document", id, "made", len(child.body), "kept", max(0, room))
			if room <= 0 {
				continue
			}
			child.body = bytes.ToValidUTF8(child.body[:room], nil)
		}
		if child.relation == "extract" {
			room -= len(child.body)
		}
		kept = append(kept, child)
	}
	return kept
}

func (x *Extractor) extract(id string) (int, error) {
	ctx := context.Background()
	m := x.s.Model()
	doc, ok := m.Table("DOCUMENT").Get(id)
	if !ok || doc["extracted"] != "" {
		return 0, nil
	}
	content, ok := m.Table("CONTENT").Get(doc["content"])
	if !ok {
		return 0, fmt.Errorf("its content %s is missing", doc["content"])
	}
	kind := baseType(content["mime"])
	read, ok := extractors[kind]
	if !ok {
		return 0, nil
	}
	children := []extracted{}
	var raw []byte
	if kind != "text/plain" || !m.htmlAlongside(doc) {
		var err error
		if raw, _, err = x.bucket.Get(ctx, content["blob"]); err != nil {
			return 0, err
		}
		slog.Info("extract: reading", "document", id, "mime", kind, "bytes", len(raw))
		if children, err = read(x, ctx, m, doc, content, raw); err != nil {
			return 0, err
		}
	}
	if doc["relation"] != "part" {
		children = slices.DeleteFunc(children, func(child extracted) bool { return child.relation == "image" })
	}
	if root, mail := m.mailRootOf(doc); mail && doc["relation"] == "part" && baseType(content["mime"]) == "text/html" {
		links, err := ChooseLinks(ctx, x.client, LinkEmail{Subject: root["name"], Kind: root["kind"], Sent: root["published"]}, raw)
		if err != nil {
			return 0, err
		}
		for _, l := range links {
			children = append(children, extracted{relation: "linked", url: l.URL, title: l.Text, skip: l.Skip})
		}
	}
	children = m.roomFor(children, cmp.Or(doc["terminal"], id), id)
	kept := make([]madeBytes, len(children))
	for i, child := range children {
		if child.body == nil {
			continue
		}
		var err error
		if kept[i], err = keepBytes(ctx, m, x.bucket, child.mime, child.body); err != nil {
			return 0, err
		}
	}
	orders := store.Order(make([]string, len(children)))
	_, err := serverBuild(ctx, x.s, extractActor, func(m *Model, w *pendingWrites) error {
		now, ok := m.Table("DOCUMENT").Get(id)
		if !ok || now["extracted"] != "" {
			return nil
		}
		for i, child := range children {
			row := map[string]any{"parent": id, "relation": child.relation, "order": orders[i]}
			if child.body != nil {
				content, err := w.content(m, kept[i])
				if err != nil {
					return err
				}
				row["content"] = content
			}
			if child.name != "" {
				row["filename"] = child.name
			}
			if child.contentID != "" {
				row["content_id"] = child.contentID
			}
			if child.url != "" {
				row["url"] = child.url
			}
			if child.title != "" {
				row["name"] = child.title
			}
			if child.skip != "" {
				row["fetch"], row["link"] = "skipped", child.skip
			}
			if child.firstPage != 0 {
				row["first_page"], row["last_page"] = strconv.Itoa(child.firstPage), strconv.Itoa(child.lastPage)
			}
			w.add(Edit{Insert: "DOCUMENT", Row: row})
		}
		w.add(Edit{Set: id, Cells: map[string]any{"extracted": stamp(time.Now())}})
		return nil
	})
	return len(children), err
}
