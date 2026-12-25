package tomarkdown

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var skippedTags = map[string]bool{"script": true, "style": true, "head": true, "title": true, "noscript": true, "template": true, "img": true, "svg": true, "iframe": true}

var blockTags = map[string]bool{
	"p": true, "div": true, "ul": true, "ol": true, "table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true,
	"section": true, "article": true, "header": true, "footer": true, "main": true, "nav": true, "aside": true,
	"blockquote": true, "center": true, "pre": true, "address": true, "figure": true, "figcaption": true, "dl": true, "dt": true, "dd": true, "form": true,
}

var headingTags = map[string]int{"h1": 1, "h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}

type renderer struct {
	resolve func(string) string
	blocks  []string
	line    bytes.Buffer
	flushes int
	prefix  string
}

// A page made of tags alone takes ninety times its size in memory to read, enough to end the server.
const parseLimit = 4 << 20

func Parse(source string) (*html.Node, error) {
	if len(source) > parseLimit {
		return nil, fmt.Errorf("%d bytes of html, more than the %d read", len(source), parseLimit)
	}
	return html.Parse(strings.NewReader(source))
}

func HTML(source string, resolve func(string) string) (string, error) {
	doc, err := Parse(source)
	if err != nil {
		return "", err
	}
	r := &renderer{resolve: resolve}
	r.walk(mainOf(doc))
	r.flush()
	out := &strings.Builder{}
	for i, block := range r.blocks {
		if i > 0 {
			if strings.HasPrefix(r.blocks[i-1], "- ") && strings.HasPrefix(block, "- ") {
				out.WriteString("\n")
			} else {
				out.WriteString("\n\n")
			}
		}
		out.WriteString(block)
	}
	return out.String(), nil
}

func mainOf(doc *html.Node) *html.Node {
	if found := find(doc, "main"); found != nil {
		return found
	}
	return doc
}

func find(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := find(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func (r *renderer) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		r.text(n.Data)
		return
	case html.DocumentNode:
		r.children(n)
		return
	case html.ElementNode:
	default:
		return
	}
	if skippedTags[n.Data] {
		return
	}
	if level, ok := headingTags[n.Data]; ok {
		r.flush()
		r.prefix = strings.Repeat("#", level) + " "
		r.children(n)
		r.flush()
		return
	}
	switch n.Data {
	case "br":
		r.line.WriteString("\n")
	case "hr":
		r.flush()
		r.blocks = append(r.blocks, "---")
	case "li":
		r.flush()
		r.prefix = "- "
		r.children(n)
		r.flush()
	case "td", "th":
		if s := r.line.Bytes(); len(s) > 0 && !bytes.HasSuffix(s, []byte("\n")) && !bytes.HasSuffix(s, []byte(" | ")) {
			r.line.WriteString(" | ")
		}
		r.children(n)
	case "a":
		r.link(n)
	case "strong", "b":
		r.wrap(n, "**")
	case "em", "i":
		r.wrap(n, "*")
	default:
		if blockTags[n.Data] {
			r.flush()
			r.children(n)
			r.flush()
			return
		}
		r.children(n)
	}
}

func (r *renderer) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		r.walk(c)
	}
}

func (r *renderer) text(s string) {
	s = strings.ReplaceAll(s, " ", " ")
	leading := s != "" && strings.TrimLeft(s, " \t\r\n") != s
	trailing := s != "" && strings.TrimRight(s, " \t\r\n") != s
	collapsed := strings.Join(strings.Fields(s), " ")
	if collapsed == "" {
		if leading || trailing {
			r.space()
		}
		return
	}
	if leading {
		r.space()
	}
	r.line.WriteString(collapsed)
	if trailing {
		r.line.WriteString(" ")
	}
}

func (r *renderer) space() {
	s := r.line.Bytes()
	if len(s) == 0 || bytes.HasSuffix(s, []byte(" ")) || bytes.HasSuffix(s, []byte("\n")) {
		return
	}
	r.line.WriteString(" ")
}

func (r *renderer) capture(n *html.Node) (core string, leading, trailing, inline bool) {
	blocks, flushes, before := len(r.blocks), r.flushes, r.line.Len()
	r.children(n)
	if len(r.blocks) != blocks || before > 0 && r.flushes != flushes {
		return "", false, false, false
	}
	inner := string(r.line.Bytes()[before:])
	r.line.Truncate(before)
	core = strings.TrimSpace(inner)
	leading = inner != "" && strings.TrimLeft(inner, " \n") != inner
	trailing = inner != "" && strings.TrimRight(inner, " \n") != inner
	return core, leading, trailing, true
}

func (r *renderer) wrap(n *html.Node, marker string) {
	core, leading, trailing, inline := r.capture(n)
	if !inline {
		return
	}
	if core == "" {
		if leading || trailing {
			r.space()
		}
		return
	}
	if leading {
		r.space()
	}
	r.line.WriteString(marker + core + marker)
	if trailing {
		r.line.WriteString(" ")
	}
}

func (r *renderer) link(n *html.Node) {
	href := ""
	for _, attr := range n.Attr {
		if attr.Key == "href" {
			href = strings.TrimSpace(attr.Val)
		}
	}
	core, leading, trailing, inline := r.capture(n)
	if !inline {
		return
	}
	if core == "" {
		if leading || trailing {
			r.space()
		}
		return
	}
	if leading {
		r.space()
	}
	lower := strings.ToLower(href)
	target := ""
	if href != "" && !strings.HasPrefix(lower, "#") && !strings.HasPrefix(lower, "javascript:") {
		target = r.resolve(href)
	}
	if target == "" {
		r.line.WriteString(core)
	} else {
		r.line.WriteString("[" + core + "](" + target + ")")
	}
	if trailing {
		r.line.WriteString(" ")
	}
}

func (r *renderer) flush() {
	prefix := r.prefix
	r.prefix = ""
	r.flushes++
	raw := r.line.String()
	r.line.Reset()
	lines := []string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), "|"))
		line = strings.TrimSpace(strings.TrimPrefix(line, "|"))
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return
	}
	if prefix == "" && len(lines) == 1 {
		if banner, ok := sectionBanner(lines[0]); ok {
			r.blocks = append(r.blocks, "# "+banner)
			return
		}
	}
	indent := strings.Repeat(" ", len(prefix))
	for i := range lines {
		if i == 0 {
			lines[i] = prefix + lines[i]
		} else {
			lines[i] = indent + lines[i]
		}
	}
	r.blocks = append(r.blocks, strings.Join(lines, "\n"))
}

func sectionBanner(line string) (string, bool) {
	inner, ok := strings.CutPrefix(line, "**")
	if !ok {
		return "", false
	}
	inner, ok = strings.CutSuffix(inner, "**")
	if !ok || strings.Contains(inner, "**") || len(inner) > 80 {
		return "", false
	}
	words := linkText.ReplaceAllString(inner, "$1")
	if !Capitals(words) {
		return "", false
	}
	return strings.TrimSpace(words), true
}

var linkText = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

func Capitals(text string) bool {
	letters := false
	for _, r := range text {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsUpper(r) {
			letters = true
		}
	}
	return letters
}
