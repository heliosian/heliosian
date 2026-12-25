package mail

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	netmail "net/mail"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"heliosian/internal/tomarkdown"
)

type AttachmentView struct {
	Part int    `json:"part"`
	Name string `json:"name"`
}

type View struct {
	HTML        string           `json:"html,omitempty"`
	Text        string           `json:"text,omitempty"`
	Attachments []AttachmentView `json:"attachments,omitempty"`
}

func (p Part) isBody() bool {
	return p.Disposition != "attachment" && p.Name == "" &&
		(p.MediaType == "text/plain" || p.MediaType == "text/html")
}

func (p Part) filename(number int) string {
	name, err := new(mime.WordDecoder).DecodeHeader(p.Name)
	if err != nil {
		name = p.Name
	}
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "" || name == "." || name == ".." || name == "/" {
		return fmt.Sprintf("Attachment %d", number)
	}
	return name
}

func inlineImage(mediaType string) bool {
	switch mediaType {
	case "image/gif", "image/jpeg", "image/png", "image/webp":
		return true
	}
	return false
}

type bodySection struct {
	text         string
	markup       bool
	alternatives []messageBody
}

type inlinePart struct {
	id     string
	number int
}

type messageBody struct {
	sections []bodySection
	images   []inlinePart
}

type messageReader struct {
	number      int
	attachments []AttachmentView
}

func (r *messageReader) body(p Part, children partChildren) (messageBody, error) {
	if children != nil {
		var body messageBody
		alternatives := []messageBody{}
		err := children(func(child Part, nested partChildren) error {
			branch, err := r.body(child, nested)
			if err != nil {
				return err
			}
			if p.MediaType == "multipart/alternative" {
				alternatives = append(alternatives, branch)
				return nil
			}
			body.sections = append(body.sections, branch.sections...)
			body.images = append(body.images, branch.images...)
			return nil
		})
		if len(alternatives) != 0 {
			body.sections = []bodySection{{alternatives: alternatives}}
		}
		return body, err
	}
	r.number++
	if !p.isBody() {
		r.attachments = append(r.attachments, AttachmentView{Part: r.number, Name: p.filename(r.number)})
		if p.ContentID != "" && inlineImage(p.MediaType) {
			return messageBody{images: []inlinePart{{id: p.ContentID, number: r.number}}}, nil
		}
		return messageBody{}, nil
	}
	reader, err := p.Text()
	if err != nil {
		return messageBody{}, err
	}
	data, err := io.ReadAll(reader)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return messageBody{}, err
	}
	return messageBody{sections: []bodySection{{text: string(data), markup: p.MediaType == "text/html"}}}, nil
}

func (b messageBody) render(partURL string, images map[string]int) ([]bodySection, error) {
	if len(b.images) != 0 {
		images = maps.Clone(images)
		for _, image := range b.images {
			images[image.id] = image.number
		}
	}
	sections := []bodySection{}
	for _, section := range b.sections {
		if section.alternatives != nil {
			for _, alternative := range slices.Backward(section.alternatives) {
				rendered, err := alternative.render(partURL, images)
				if err != nil {
					return nil, err
				}
				if len(rendered) != 0 {
					sections = append(sections, rendered...)
					break
				}
			}
			continue
		}
		if section.markup {
			out, err := displayHTML(section.text, partURL, images)
			if err != nil {
				return nil, err
			}
			if out == "" {
				continue
			}
			section.text = out
		}
		sections = append(sections, section)
	}
	return sections, nil
}

func MessageView(raw []byte, partURL string) (View, error) {
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return View{}, err
	}
	var reader messageReader
	var body messageBody
	err = visitMessage(msg, func(p Part, children partChildren) error {
		var err error
		body, err = reader.body(p, children)
		return err
	})
	if err != nil {
		return View{}, err
	}
	sections, err := body.render(partURL, map[string]int{})
	if err != nil {
		return View{}, err
	}
	view := View{Attachments: reader.attachments}
	if !slices.ContainsFunc(sections, func(s bodySection) bool { return s.markup }) {
		text := []string{}
		for _, section := range sections {
			text = append(text, section.text)
		}
		view.Text = strings.Join(text, "\n\n")
		return view, nil
	}
	if len(sections) == 1 {
		view.HTML = sections[0].text
		return view, nil
	}
	var markup strings.Builder
	for _, section := range sections {
		if !section.markup {
			markup.WriteString(`<div class="message-text">` + html.EscapeString(section.text) + "</div>")
			continue
		}
		markup.WriteString("<div>" + section.text + "</div>")
	}
	view.HTML = markup.String()
	return view, nil
}

func MessageAttachment(raw []byte, number int) (AttachmentView, string, []byte, error) {
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return AttachmentView{}, "", nil, err
	}
	var attachment AttachmentView
	var imageType string
	var data []byte
	index := 0
	found := errors.New("attachment found")
	err = Parts(msg, func(p Part) error {
		index++
		if index != number || p.isBody() {
			return nil
		}
		attachment = AttachmentView{Part: index, Name: p.filename(index)}
		if p.ContentID != "" && inlineImage(p.MediaType) {
			imageType = p.MediaType
		}
		var readErr error
		data, readErr = io.ReadAll(p.Body)
		if readErr != nil {
			return readErr
		}
		return found
	})
	if err == found {
		err = nil
	}
	return attachment, imageType, data, err
}

var displayTags = map[string]bool{
	"a": true, "b": true, "blockquote": true, "br": true, "caption": true, "code": true,
	"dd": true, "del": true, "div": true, "dl": true, "dt": true, "em": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"hr": true, "i": true, "img": true, "li": true, "ol": true, "p": true,
	"pre": true, "s": true, "small": true, "span": true, "strong": true, "sub": true,
	"sup": true, "table": true, "tbody": true, "td": true, "tfoot": true, "th": true,
	"thead": true, "tr": true, "u": true, "ul": true,
}

func displayHTML(markup, partURL string, images map[string]int) (string, error) {
	doc, err := tomarkdown.Parse(markup)
	if err != nil {
		return "", err
	}
	out := &html.Node{Type: html.DocumentNode}
	appendDisplayNode(out, doc, partURL, images)
	for n := range out.Descendants() {
		if (n.Type == html.TextNode && strings.TrimSpace(n.Data) != "") || (n.Type == html.ElementNode && n.Data == "img") {
			var rendered strings.Builder
			err = html.Render(&rendered, out)
			return rendered.String(), err
		}
	}
	return "", nil
}

func appendDisplayNode(parent, node *html.Node, partURL string, images map[string]int) {
	switch node.Type {
	case html.TextNode:
		parent.AppendChild(&html.Node{Type: html.TextNode, Data: node.Data})
		return
	case html.DocumentNode:
	case html.ElementNode:
		if node.Namespace != "" {
			return
		}
		switch node.Data {
		case "head", "script", "style", "template", "iframe", "form", "noscript":
			return
		}
		if displayTags[node.Data] {
			child := &html.Node{Type: html.ElementNode, Data: node.Data, DataAtom: node.DataAtom}
			switch node.Data {
			case "a":
				address, err := url.Parse(attribute(node, "href"))
				if err == nil && ((address.Scheme == "http" || address.Scheme == "https") && address.Host != "" || address.Scheme == "mailto") {
					child.Attr = []html.Attribute{{Key: "href", Val: address.String()}, {Key: "target", Val: "_blank"}, {Key: "rel", Val: "noopener noreferrer"}}
				}
			case "img":
				src, err := url.Parse(attribute(node, "src"))
				if err != nil || src.Scheme != "cid" {
					return
				}
				contentID, err := url.PathUnescape(src.Opaque)
				if err != nil || images[contentID] == 0 {
					return
				}
				child.Attr = []html.Attribute{
					{Key: "src", Val: partURL + strconv.Itoa(images[contentID]) + "?inline"},
					{Key: "alt", Val: attribute(node, "alt")},
				}
			case "td", "th":
				for _, key := range []string{"colspan", "rowspan"} {
					if value, err := strconv.Atoi(attribute(node, key)); err == nil && value > 0 && value <= 100 {
						child.Attr = append(child.Attr, html.Attribute{Key: key, Val: strconv.Itoa(value)})
					}
				}
			}
			parent.AppendChild(child)
			parent = child
		}
	default:
		return
	}
	for next := node.FirstChild; next != nil; next = next.NextSibling {
		appendDisplayNode(parent, next, partURL, images)
	}
}

func attribute(node *html.Node, key string) string {
	for _, value := range node.Attr {
		if value.Namespace == "" && value.Key == key {
			return value.Val
		}
	}
	return ""
}
