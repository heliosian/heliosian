package db

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/cells"
	"heliosian/internal/store"
)

const (
	wikiMime  = "text/markdown"
	wikiLimit = 1 << 20
	wikiWhere = "wiki"
)

const (
	wikiSlugLimit  = 40
	wikiPathPrefix = "/p/"
	wikiHistory    = "/history/"
)

var (
	wikiPicture = regexp.MustCompile(`/api/blob/(` + PhotoPrefix + `[0-9A-Za-z]{11})/image`)
	wikiSlug    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

func checkWikiSlug(slug, kind string) error {
	if slug == "" {
		return nil
	}
	if kind != "wiki" {
		return fmt.Errorf("only a wiki page has a slug")
	}
	if !wikiSlug.MatchString(slug) || len(slug) > wikiSlugLimit {
		return fmt.Errorf("a slug is lowercase letters, digits and single hyphens, at most %d, not %q", wikiSlugLimit, slug)
	}
	if _, isID := ParseID(slug); isID {
		return fmt.Errorf("%q is shaped like an id", slug)
	}
	return nil
}

type wikiPage struct {
	Document string     `json:"document"`
	Parent   string     `json:"parent"`
	Slug     string     `json:"slug"`
	Name     string     `json:"name"`
	Body     string     `json:"body"`
	Sides    []wikiSide `json:"sides"`
}

type wikiSide struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Body string `json:"body"`
}

func registerWiki(mux *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens) {
	mux.HandleFunc("POST /api/do/wiki", modelAction(s, tokens, func(ctx context.Context, _ *Model, env Env, actor access.Actor, page wikiPage) (stored, error) {
		id, hash, err := saveWiki(ctx, s, pics, actor, env, page)
		if err != nil {
			return stored{}, err
		}
		slog.InfoContext(ctx, "saved a wiki page", "viewer", env.Viewer, "document", id, "hash", hash)
		return stored{Result: []string{id}, Hash: hash}, nil
	}))
}

func wikiNamed(page wikiPage) map[string]bool {
	bodies := []string{page.Body}
	for _, side := range page.Sides {
		bodies = append(bodies, side.Body)
	}
	out := map[string]bool{}
	for _, body := range bodies {
		for _, found := range wikiPicture.FindAllStringSubmatch(body, -1) {
			out[found[1]] = true
		}
	}
	return out
}

func saveWiki(ctx context.Context, s *Store, pics *Pictures, actor access.Actor, env Env, page wikiPage) (string, string, error) {
	name := strings.TrimSpace(page.Name)
	if name == "" {
		return "", "", access.Invalid("a wiki page needs a title")
	}
	if len(page.Body) > wikiLimit {
		return "", "", access.Invalid("a wiki page is at most %d bytes", wikiLimit)
	}
	slug := strings.TrimSpace(page.Slug)
	if err := checkWikiSlug(slug, "wiki"); err != nil {
		return "", "", access.Invalid("%v", err)
	}
	for _, side := range page.Sides {
		if strings.TrimSpace(side.Name) == "" {
			return "", "", access.Invalid("a side card needs a title")
		}
		if len(side.Body) > wikiLimit {
			return "", "", access.Invalid("a side card is at most %d bytes", wikiLimit)
		}
	}
	keep := func(body string) (madeBytes, error) {
		return keepBytes(ctx, s.Model(), pics.bucket, wikiMime, []byte(body))
	}
	main, err := keep(page.Body)
	if err != nil {
		return "", "", err
	}
	sides := make([]madeBytes, len(page.Sides))
	for i, side := range page.Sides {
		if sides[i], err = keep(side.Body); err != nil {
			return "", "", err
		}
	}
	named := wikiNamed(page)
	document := ""
	done, err := commitEdits(ctx, s, actor, env, wikiWhere, func(m *Model, w *pendingWrites) error {
		if err := m.wikiParentFits(page.Document, page.Parent); err != nil {
			return err
		}
		for photo := range named {
			if row, ok := m.Table("PHOTO").Get(photo); ok && (page.Document == "" || row["document"] != page.Document) {
				return access.Invalid("a picture on this page is another page's; insert it again here")
			}
		}
		contentID, err := w.content(m, main)
		if err != nil {
			return err
		}
		sideContents := make([]string, len(page.Sides))
		for i := range page.Sides {
			if sideContents[i], err = w.content(m, sides[i]); err != nil {
				return err
			}
		}
		segment := wikiSegment(store.Row{"id": page.Document, "name": name, "slug": slug})
		if segment != "" && m.wikiSibling(page.Document, page.Parent, segment) != "" {
			return access.Invalid("another page here already has the address %s", m.wikiPath(page.Parent, segment))
		}
		edit := Edit{Set: page.Document, Cells: map[string]any{"name": name, "content": contentID}}
		if page.Document == "" {
			edit = Edit{Insert: "DOCUMENT", Row: map[string]any{"kind": "wiki", "name": name, "content": contentID, "parent": page.Parent, "slug": slug, "order": m.lastWikiOrder(page.Parent), "author": env.Viewer, "published": stamp(env.Now)}}
		} else {
			old, _ := m.Table("DOCUMENT").Get(page.Document)
			if old["parent"] != page.Parent {
				edit.Cells["parent"], edit.Cells["order"] = page.Parent, m.lastWikiOrder(page.Parent)
			}
			if old["slug"] != slug {
				edit.Cells["slug"] = slug
			}
		}
		edit.uploaded = contentID
		document = w.add(edit)
		if page.Sides == nil {
			return nil
		}
		existing := map[string]store.Row{}
		if page.Document != "" {
			for _, row := range m.Table("DOCUMENT").Referencing("parent", page.Document) {
				if row["relation"] == "side" {
					existing[row["id"]] = row
				}
			}
		}
		orders := store.Order(make([]string, len(page.Sides)))
		for i, side := range page.Sides {
			cells := map[string]any{"name": strings.TrimSpace(side.Name), "content": sideContents[i], "order": orders[i]}
			if side.ID == "" {
				cells["parent"], cells["relation"] = document, "side"
				w.add(Edit{Insert: "DOCUMENT", Row: cells, uploaded: sideContents[i]})
				continue
			}
			old, ok := existing[side.ID]
			if !ok {
				return access.Invalid("%q is not one of this page's side cards", side.ID)
			}
			delete(existing, side.ID)
			for k, v := range cells {
				if old[k] == v {
					delete(cells, k)
				}
			}
			if len(cells) == 0 {
				continue
			}
			w.add(Edit{Set: side.ID, Cells: cells, uploaded: sideContents[i]})
		}
		for _, gone := range slices.Sorted(maps.Keys(existing)) {
			w.add(Edit{Delete: gone})
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return done.id(document), main.hash, nil
}

func (m *Model) wikiParentFits(document, parent string) error {
	docs := m.Table("DOCUMENT")
	if parent == "" {
		return nil
	}
	if row, ok := docs.Get(parent); !ok || !liveWiki(row) {
		return access.Invalid("%q is not a wiki page", parent)
	}
	for at := parent; at != ""; {
		if at == document {
			return access.Invalid("a page can't go under itself or one of its own sub-pages")
		}
		row, _ := docs.Get(at)
		at = row["parent"]
	}
	return nil
}

func wikiSegment(row store.Row) string {
	if row["slug"] != "" {
		return row["slug"]
	}
	var segment strings.Builder
	gap := false
	for _, r := range row["name"] {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			gap = segment.Len() > 0
			continue
		}
		// The load refuses an address past the limit, so the rest of a title that is past it alone is never read:
		// every page under it would read and hold the whole of it again.
		if segment.Len() > cells.MaxURLLength {
			break
		}
		if gap {
			segment.WriteByte('-')
			gap = false
		}
		segment.WriteRune(r)
	}
	if segment.Len() == 0 {
		return row["id"]
	}
	return segment.String()
}

func (m *Model) wikiPath(parent, segment string) string {
	docs := m.Table("DOCUMENT")
	return wikiPathIn(func(id string) store.Row {
		row, _ := docs.Get(id)
		return row
	}, parent, segment)
}

func wikiPathIn(docs func(id string) store.Row, parent, segment string) string {
	path := segment
	seen := map[string]bool{}
	// Hrefs are generated before the load refuses a loop of parents, or an address past the limit.
	for at := parent; at != "" && !seen[at] && len(path) <= cells.MaxURLLength; {
		seen[at] = true
		row := docs(at)
		path = wikiSegment(row) + "/" + path
		at = row["parent"]
	}
	return wikiPathPrefix + path
}

func (m *Model) WikiPath(row store.Row) string {
	return m.wikiPath(row["parent"], wikiSegment(row))
}

func (m *Model) wikiChildren(parent string) []store.Row {
	docs := m.Table("DOCUMENT")
	rows := docs.Referencing("parent", parent)
	if parent == "" {
		rows = docs.Referencing("kind", "wiki")
	}
	children := []store.Row{}
	for _, row := range rows {
		if liveWiki(row) && row["parent"] == parent {
			children = append(children, row)
		}
	}
	slices.SortFunc(children, func(a, b store.Row) int {
		return cmp.Or(store.ByOrder(a, b), strings.Compare(a["name"], b["name"]))
	})
	return children
}

func (m *Model) wikiSibling(document, parent, segment string) string {
	for _, row := range m.wikiChildren(parent) {
		if row["id"] != document && strings.EqualFold(wikiSegment(row), segment) {
			return row["id"]
		}
	}
	return ""
}

func (m *Model) wikiRedirect(path string) string {
	for _, row := range m.Table("REDIRECT").All() {
		if row["app"] != "wiki" || !strings.EqualFold(row["old"], path) {
			continue
		}
		if id, ok := strings.CutPrefix(row["new"], wikiPathPrefix); ok {
			if page, ok := m.Table("DOCUMENT").Get(id); ok && liveWiki(page) {
				return id
			}
		}
	}
	return ""
}

func (m *Model) wikiPageAt(key string) string {
	segments := strings.Split(strings.Trim(key, "/"), "/")
	if row, ok := m.Table("DOCUMENT").Get(segments[0]); ok && liveWiki(row) && len(segments) == 1 {
		return segments[0]
	}
	at := ""
	for i, segment := range segments {
		next := m.wikiSibling("", at, segment)
		if next == "" {
			next = m.wikiRedirect(wikiPathPrefix + strings.Join(segments[:i+1], "/"))
		}
		if next == "" {
			next = m.wikiRedirect(m.wikiPath(at, segment))
		}
		if next == "" {
			return ""
		}
		at = next
	}
	return at
}

func (m *Model) lastWikiOrder(parent string) string {
	last := ""
	for _, row := range m.wikiChildren(parent) {
		last = max(last, row["order"])
	}
	return store.After(last, 1)[0]
}
