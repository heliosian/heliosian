package db

import (
	"net/http"
	"regexp"
	"strings"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const celebrationPageSlugLimit = 40

var celebrationPageSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var celebrationMenuRow = regexp.MustCompile(`^_(invitation|photos|guests|manage|questions|notes|money|donate|(invite|button)-[A-Za-z0-9]+)$`)

var celebrationButtonLink = regexp.MustCompile(`^(https?://\S+|/([^/\\\s]\S*)?)$`)

var celebrationReserved = func() map[string]bool {
	out := map[string]bool{"celebrations": true, "open": true, "api": true, "auth": true, "ext": true, "hooks": true, strings.Trim(auth.SignInPath, "/"): true, strings.Trim(auth.OptInPath, "/"): true}
	for _, path := range partiesPages {
		first, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		if first != "" && !strings.HasPrefix(first, "{") {
			out[first] = true
		}
	}
	return out
}()

func celebrationPageChecked(m *Model, c Change) ([]Edit, error) {
	if c.New == nil {
		return nil, nil
	}
	slug := c.New["slug"]
	if key := strings.TrimPrefix(c.New["order"], "-"); key == "" || store.CheckKey(key) != nil {
		return nil, access.Invalid("a page's order is an order key, after a hyphen to leave it out of the sidebar, not %q", c.New["order"])
	}
	if strings.HasPrefix(slug, "_button-") && !celebrationButtonLink.MatchString(c.New["body"]) {
		return nil, access.Invalid("a button link must be a site path like /parties or start with http:// or https:// (got %q)", c.New["body"])
	}
	if !celebrationMenuRow.MatchString(slug) && (!celebrationPageSlug.MatchString(slug) || len(slug) > celebrationPageSlugLimit) {
		return nil, access.Invalid("a page's address is lowercase letters, digits and single hyphens, at most %d, not %q", celebrationPageSlugLimit, slug)
	}
	if celebrationReserved[slug] {
		return nil, access.Invalid("/%s is already one of Celebrate's own pages", slug)
	}
	g, _ := m.Table("GROUP").Get(c.New["group"])
	if g["kind"] != "celebration" {
		return nil, access.Invalid("a page belongs to a celebration")
	}
	for _, other := range m.Table("CELEBRATION_PAGE").Referencing("group", c.New["group"]) {
		if other["id"] != c.New["id"] && other["slug"] == slug {
			return nil, access.Invalid("this celebration already has a page at /%s", slug)
		}
	}
	return nil, nil
}

func (m *Model) celebrationPageAt(slug string, shown func(page store.Row) bool) bool {
	for _, page := range m.Table("CELEBRATION_PAGE").All() {
		if page["slug"] == strings.ToLower(slug) && !strings.HasPrefix(page["slug"], "_") && shown(page) {
			return true
		}
	}
	return false
}

func (p *PartyPages) celebrationPage(w http.ResponseWriter, r *http.Request) {
	if !p.s.Model().celebrationPageAt(r.PathValue("page"), func(store.Row) bool { return true }) {
		http.NotFound(w, r)
		return
	}
	serve.File(w, r, partiesShell)
}

func (p *PartyPages) visitorCelebrationPage(w http.ResponseWriter, r *http.Request) {
	v := p.s.Model().visitorView()
	if !v.m.celebrationPageAt(r.PathValue("page"), func(page store.Row) bool {
		_, ok := v.celebrations[page["group"]]
		return ok
	}) {
		http.NotFound(w, r)
		return
	}
	p.visitorShell(w, r)
}
