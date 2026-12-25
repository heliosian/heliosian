package db

import (
	"cmp"
	"encoding/json"
	"image/color"
	"net/http"
	"os"
	"slices"
	"strings"

	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/serve"
	"heliosian/internal/sharecard"
	"heliosian/internal/store"
)

const (
	whenHeader         = "web/public/when/brand/default-header.jpg"
	gatherVisitorShell = "web/public/gather/ext.html"
	whenAbout          = "One calendar for everything at Helios: every school day, early dismissal and break for your classrooms, every event from the school, the HCA and Helios Celebrate, and calendars you save and subscribe to in your own app."
)

var sharedKinds = []string{"event", "party", "activity"}

func WhenCardStyle(name, tagline func() string) *sharecard.Style {
	palette := sharecard.Standard
	palette.Brand = color.RGBA{0x0e, 0x4d, 0x54, 0xff}
	palette.Yellow = color.RGBA{0xe8, 0xa3, 0x3d, 0xff}
	return &sharecard.Style{Palette: palette, Name: name, Tagline: tagline, Wordmark: "Helios When", Mark: "web/public/when/brand/logo-mark.png"}
}

type WhenPages struct {
	s      *Store
	bucket *blob.Bucket
	style  *sharecard.Style
	art    *InvitationArt
}

func NewWhenPages(s *Store, bucket *blob.Bucket, style *sharecard.Style, art *InvitationArt) *WhenPages {
	return &WhenPages{s: s, bucket: bucket, style: style, art: art}
}

func (p *WhenPages) Register(mux *http.ServeMux) {
	p.registerCards(mux)
	mux.HandleFunc("GET /ext/{token}", p.extPage("web/public/when/ext.html"))
}

func (p *WhenPages) RegisterGather(mux *http.ServeMux) {
	p.registerCards(mux)
	mux.HandleFunc("GET /ext/{token}", p.extPage(gatherVisitorShell))
	mux.HandleFunc("GET /preview/{token}", p.extPage(gatherVisitorShell))
	mux.HandleFunc("GET /open/envelope/{id}", p.art.envelopePicture)
	p.art.RegisterThemes(mux)
}

func (p *WhenPages) RegisterCelebrate(mux *http.ServeMux) {
	mux.HandleFunc("GET /ext/{token}", p.extPage(gatherVisitorShell))
	mux.HandleFunc("GET /open/envelope/{id}", p.art.envelopePicture)
}

func (p *WhenPages) GatherVisitors(iv *Invitations) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /g/{key}", func(w http.ResponseWriter, r *http.Request) {
		m := p.s.Model()
		g, ok := m.publicInvitation(r.PathValue("key"))
		if !ok {
			auth.SignInPage(w, r)
			return
		}
		p.writeVisitorInvitation(w, r, iv, m, g)
	})
	mux.HandleFunc("/", auth.SignInPage)
	return mux
}

func (p *WhenPages) SeatInvitations(iv *Invitations) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		pages := http.NewServeMux()
		pages.HandleFunc("GET /g/{key}", func(w http.ResponseWriter, r *http.Request) {
			m := p.s.Model()
			if g, ok := m.publicInvitation(r.PathValue("key")); ok && g["rsvp_style"] == "party" {
				p.writeVisitorInvitation(w, r, iv, m, g)
				return
			}
			next.ServeHTTP(w, r)
		})
		pages.Handle("/", next)
		return pages
	}
}

func (p *WhenPages) SeatInvitationLinks(next http.Handler) http.Handler {
	pages := http.NewServeMux()
	pages.HandleFunc("GET /g/{key}", func(w http.ResponseWriter, r *http.Request) {
		if g, ok := p.s.Model().publicInvitation(r.PathValue("key")); ok && g["rsvp_style"] == "party" {
			http.Redirect(w, r, g["href"], http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
	pages.Handle("/", next)
	return pages
}

type visitorInvitation struct {
	View   extView      `json:"view"`
	Themes []shownTheme `json:"themes"`
}

func (p *WhenPages) writeVisitorInvitation(w http.ResponseWriter, r *http.Request, iv *Invitations, m *Model, g store.Row) {
	page, err := os.ReadFile(gatherVisitorShell)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	themes, err := m.shownThemes(g["theme"], g["envelope"], g["seal"], g["liner"])
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	shown, err := json.Marshal(visitorInvitation{View: iv.publicView(r, m, g), Themes: themes})
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	strings.NewReplacer(
		`<html lang="en">`, `<html lang="en" data-visitor>`,
		"<!--preview-->", p.head(g, "https://"+r.Host),
		"</head>", `<script type="application/json" id="invitation">`+string(shown)+"</script></head>",
	).WriteString(w, string(page))
}

func (p *WhenPages) registerCards(mux *http.ServeMux) {
	mux.HandleFunc("GET /open/share/upcoming.png", p.shareUpcoming)
	mux.HandleFunc("GET /open/share/{id}", p.shareCard)
	mux.HandleFunc("GET /open/share/drawn/{id}", p.drawnCard)
	mux.HandleFunc("GET /open/share/download/{id}", p.downloadCard)
}

func (m *Model) sharedGroup(key string) store.Row {
	g, ok := m.Table("GROUP").Get(key)
	if !ok {
		g = m.groupAt(key)
	}
	if !slices.Contains(sharedKinds, g["kind"]) {
		return nil
	}
	return g
}

func (p *WhenPages) PreviewHead(r *http.Request) string {
	origin := "https://" + r.Host
	key, ok := strings.CutPrefix(r.URL.Path, "/g/")
	if g := p.s.Model().sharedGroup(key); ok && g != nil {
		return p.head(g, origin)
	}
	return p.style.PreviewTags(p.style.Name(), whenAbout, origin+"/", origin+"/open/share/upcoming.png")
}

func (p *WhenPages) head(g store.Row, origin string) string {
	return p.style.PreviewTags(g["name"], eventBlurb(g), origin+g["path"], origin+"/open/share/"+g["id"]+".png")
}

func (p *WhenPages) extPage(shell string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := os.ReadFile(shell)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		m := p.s.Model()
		head := ""
		if _, g, ok := m.invitedGroup(r.PathValue("token")); ok {
			if g["rsvp_style"] == "party" {
				http.Redirect(w, r, g["href"], http.StatusSeeOther)
				return
			}
			head = p.head(g, "https://"+r.Host)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write([]byte(strings.Replace(string(page), "<!--preview-->", head, 1)))
	}
}

func (p *WhenPages) shareUpcoming(w http.ResponseWriter, r *http.Request) {
	p.style.Serve(w, r, sharecard.Card{
		Kicker: "One calendar for everything at Helios",
		Title:  "The school year, day by day",
		Lines: []sharecard.Line{
			{Icon: "calendar", Text: "School days, dismissals and breaks"},
			{Icon: "clock", Text: "Events, parties and HCA sign-ups"},
			{Icon: "pin", Text: "Calendars you save and subscribe to"},
		},
		Button:  "Open Helios When",
		Picture: sharecard.File(whenHeader),
	})
}

func (p *WhenPages) shareCard(w http.ResponseWriter, r *http.Request) {
	m := p.s.Model()
	g := m.sharedGroup(strings.TrimSuffix(r.PathValue("id"), ".png"))
	if g == nil {
		http.NotFound(w, r)
		return
	}
	if g["share_picture"] != "" {
		p.art.sharePicture(w, r, m, g["share_picture"])
		return
	}
	p.drawn(w, r, m, g)
}

func (p *WhenPages) drawnCard(w http.ResponseWriter, r *http.Request) {
	m := p.s.Model()
	g := m.sharedGroup(strings.TrimSuffix(r.PathValue("id"), ".png"))
	if g == nil {
		http.NotFound(w, r)
		return
	}
	p.drawn(w, r, m, g)
}

func (p *WhenPages) downloadCard(w http.ResponseWriter, r *http.Request) {
	m := p.s.Model()
	g := m.sharedGroup(strings.TrimSuffix(r.PathValue("id"), ".png"))
	if g == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+cmp.Or(g["slug"], g["id"])+`-link-preview.jpg"`)
	p.drawn(w, r, m, g)
}

func (p *WhenPages) drawn(w http.ResponseWriter, r *http.Request, m *Model, g store.Row) {
	if g["theme"] != "" {
		p.art.invitationCard(w, r, m, g, lookOf(g), true, nil)
		return
	}
	content, whole := m.sharedPicture(g)
	day, hours := whenLines(g)
	button := map[string]string{"event": "RSVP", "party": "See the Party", "activity": "Sign Up"}[g["kind"]]
	picture := sharecard.File(whenHeader)
	if content != "" {
		picture = m.cardPicture(r.Context(), p.bucket, "when pages", g, content)
	}
	p.style.Serve(w, r, sharecard.Card{Kicker: m.topCategory(g), Title: g["name"], Lines: whenCardLines(day, hours, whereWords(g)), Button: button, Picture: picture, Whole: whole})
}

func (m *Model) sharedPicture(g store.Row) (string, bool) {
	if g["flyer"] != "" {
		return g["flyer"], true
	}
	groups := m.Table("GROUP")
	for n, ok := g, true; ok; n, ok = groups.Get(n["parent"]) {
		if image := m.groupPhoto(n["id"]); image != "" {
			return image, false
		}
	}
	return "", false
}

func (m *Model) topCategory(g store.Row) string {
	top := ""
	groups := m.Table("GROUP")
	for n, ok := groups.Get(g["parent"]); ok; n, ok = groups.Get(n["parent"]) {
		if n["kind"] == "category" {
			top = n["name"]
		}
	}
	return top
}
