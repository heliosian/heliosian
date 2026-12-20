package db

import (
	"cmp"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/sharecard"
	"heliosian/internal/store"
)

const (
	partiesTitle = "Fun(d)raiser Parties"
	hostTitle    = "Donate a Party"
	hostWords    = "Host a fun(d)raiser party for the Helios community: pick a date and an idea, and families take tickets to raise money for the school."
	partiesNamed = 6
	partiesNone  = "No parties are coming up just now - check back soon."
)

var (
	buttonLine = regexp.MustCompile(`(?m)^>[ \t]?\[!button\][^\n]*(\n|$)`)
	tableRule  = regexp.MustCompile(`^\|?[\s:|-]*-{3,}[\s:|-]*$`)
	bulletLead = regexp.MustCompile(`^[-*+]\s+`)
)

type cardPage struct {
	key, celebration, title, desc string
	lines                         []sharecard.Passage
	background, picture           string
}

func pageText(markdown string) []sharecard.Passage {
	text := markdownImage.ReplaceAllString(withoutMarkers(buttonLine.ReplaceAllString(markdown, "")), "")
	rows := strings.Split(text, "\n")
	out := []sharecard.Passage{}
	for i, row := range rows {
		row = strings.TrimSpace(row)
		if row == "" || tableRule.MatchString(row) {
			continue
		}
		if strings.HasPrefix(row, "|") {
			if i+1 < len(rows) && tableRule.MatchString(strings.TrimSpace(rows[i+1])) {
				continue
			}
			cells := []string{}
			for _, c := range strings.Split(strings.Trim(row, "|"), "|") {
				if c = plainWords(c); c != "" {
					cells = append(cells, c)
				}
			}
			if len(cells) > 0 {
				out = append(out, sharecard.Passage{Text: strings.Join(cells, "  ·  ")})
			}
			continue
		}
		words := plainWords(markdownLead.ReplaceAllString(row, ""))
		switch {
		case words == "":
		case bulletLead.MatchString(row):
			out = append(out, sharecard.Passage{Text: "• " + words})
		case strings.HasPrefix(row, "#"):
			out = append(out, sharecard.Passage{Text: words, Heading: true})
		default:
			out = append(out, sharecard.Passage{Text: words})
		}
	}
	return out
}

func plainWords(s string) string {
	return strings.Join(strings.Fields(markdownMarks.Replace(markdownLink.ReplaceAllString(s, "$1"))), " ")
}

func pageBlurb(lines []sharecard.Passage) string {
	sentences := []string{}
	for _, p := range lines {
		text := strings.TrimPrefix(p.Text, "• ")
		if !strings.ContainsAny(text[len(text)-1:], ".!?:…") {
			text += "."
		}
		sentences = append(sentences, text)
	}
	return blurb(strings.Join(sentences, " "))
}

func (v visitorView) upcomingPartyNames(c store.Row, today string) ([]string, int) {
	parties := []store.Row{}
	for _, g := range sortedBy(v.parties, "start", false) {
		if v.celebrationOf(g)["id"] == c["id"] && g["start"] != "" && g["start"][:min(len(g["start"]), len(DateLayout))] >= today {
			parties = append(parties, g)
		}
	}
	out := []string{}
	for _, g := range parties[:min(len(parties), partiesNamed)] {
		out = append(out, g["name"])
	}
	return out, len(parties) - len(out)
}

func moreParties(n int) string {
	if n == 1 {
		return "1 more party"
	}
	return strconv.Itoa(n) + " more parties"
}

func (v visitorView) latest() store.Row {
	if all := sortedBy(v.celebrations, "start", true); len(all) > 0 {
		return all[0]
	}
	return nil
}

func (v visitorView) celebrationPageCard(c store.Row, slug string) *cardPage {
	if c == nil || strings.HasPrefix(slug, "_") {
		return nil
	}
	for _, page := range v.m.Table("CELEBRATION_PAGE").Referencing("group", c["id"]) {
		if page["slug"] == strings.ToLower(slug) && page["audience"] == "" {
			return &cardPage{key: page["id"], celebration: c["id"], title: page["title"], lines: pageText(page["body"])}
		}
	}
	return nil
}

func (m *Model) celebrationPageOwned(c store.Row, slug string) bool {
	for _, page := range m.Table("CELEBRATION_PAGE").Referencing("group", c["id"]) {
		if page["slug"] == strings.ToLower(slug) {
			return true
		}
	}
	return false
}

func (v visitorView) invitePageCard(id string) *cardPage {
	page, ok := v.m.Table("INVITE_PAGE").Get(id)
	if !ok {
		return nil
	}
	if _, shown := v.invitations[page["group"]]; !shown {
		return nil
	}
	for _, c := range sortedBy(v.celebrations, "start", true) {
		if c["invitation"] == page["group"] {
			return &cardPage{key: page["id"], celebration: c["id"], title: page["title"], lines: pageText(page["body"]), background: page["background"], picture: page["picture"]}
		}
	}
	return nil
}

func (v visitorView) sectionCard(c store.Row, section string) *cardPage {
	if c == nil {
		return nil
	}
	switch section {
	case "parties":
		names, rest := v.upcomingPartyNames(c, time.Now().In(School).Format(DateLayout))
		card := &cardPage{key: c["id"] + "-parties", celebration: c["id"], title: partiesTitle, desc: partiesAbout, lines: []sharecard.Passage{{Text: partiesNone}}}
		if len(names) == 0 {
			return card
		}
		card.lines = nil
		for _, name := range names {
			card.lines = append(card.lines, sharecard.Passage{Text: name})
		}
		if rest > 0 {
			card.lines = append(card.lines, sharecard.Passage{Text: "and " + moreParties(rest), Heading: true})
			names = append(names, moreParties(rest))
		}
		card.desc = "Take tickets to " + joinNames(names) + "."
		return card
	case "host":
		title := hostTitle
		for _, row := range v.m.Table("CELEBRATION_PAGE").Referencing("group", c["id"]) {
			if row["slug"] == "_donate" && row["title"] != "" && row["title"] != "_donate" {
				title = row["title"]
			}
		}
		return &cardPage{key: c["id"] + "-host", celebration: c["id"], title: title, lines: []sharecard.Passage{{Text: hostWords}}}
	}
	return nil
}

func (m *Model) sharedPage(r *http.Request) *cardPage {
	v := m.visitorView()
	if id := r.URL.Query().Get("page"); id != "" {
		return v.invitePageCard(id)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case len(parts) == 1 && (parts[0] == "host" || parts[0] == "parties"):
		return v.sectionCard(v.latest(), parts[0])
	case len(parts) == 1 && parts[0] != "":
		for _, c := range sortedBy(v.celebrations, "start", true) {
			if v.m.celebrationPageOwned(c, parts[0]) {
				return v.celebrationPageCard(c, parts[0])
			}
		}
	case len(parts) == 3 && parts[0] == "celebrations":
		c := m.celebrationAt(r.URL.Path)
		if c == nil {
			return nil
		}
		c = v.celebrations[c["id"]]
		if card := v.sectionCard(c, parts[2]); card != nil {
			return card
		}
		return v.celebrationPageCard(c, parts[2])
	}
	return nil
}

func (m *Model) cardPageAt(key string) *cardPage {
	v := m.visitorView()
	switch {
	case strings.HasPrefix(key, InvitePagePrefix):
		return v.invitePageCard(key)
	case strings.HasPrefix(key, CelebrationPagePrefix):
		page, ok := m.Table("CELEBRATION_PAGE").Get(key)
		if !ok {
			return nil
		}
		return v.celebrationPageCard(v.celebrations[page["group"]], page["slug"])
	}
	id, section, ok := strings.Cut(key, "-")
	if !ok {
		return nil
	}
	return v.sectionCard(v.celebrations[id], section)
}

func (p *PartyPages) pageHead(m *Model, page *cardPage, r *http.Request, origin string) string {
	desc := cmp.Or(page.desc, pageBlurb(page.lines))
	if c, ok := m.Table("GROUP").Get(page.celebration); ok && desc == "" {
		desc = c["name"]
	}
	return p.style.PreviewTags(page.title, desc, origin+r.URL.RequestURI(), origin+"/open/share/"+page.key+".png")
}

func (p *PartyPages) pageCard(w http.ResponseWriter, r *http.Request, m *Model, page *cardPage) {
	c, _ := m.Table("GROUP").Get(page.celebration)
	if inv := m.celebrationInvitation(c); inv != nil {
		l := lookOf(inv)
		if c["theme"] != "" {
			l = look{theme: c["theme"]}
		}
		p.art.invitationCard(w, r, m, inv, l, false, page)
		return
	}
	card := sharecard.Card{Kicker: c["name"], Title: page.title, Subtitle: pageBlurb(page.lines)}
	p.style.Serve(w, r, card, page.key, c["name"], page.title, card.Subtitle)
}
