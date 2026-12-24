package db

import (
	"image/color"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"heliosian/internal/serve"
	"heliosian/internal/sharecard"
	"heliosian/internal/store"
)

type InvitationArt struct {
	pics  *Pictures
	fonts *themeFonts
}

func NewInvitationArt(pics *Pictures) *InvitationArt {
	return &InvitationArt{pics: pics, fonts: newThemeFonts(pics.bucket)}
}

func (a *InvitationArt) invitationCard(w http.ResponseWriter, r *http.Request, m *Model, g store.Row, l look, hosted bool, page *cardPage) {
	card, err := cardDesign(m, l)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	backdrop := coverPicture(m, l.theme, l.backdropPicture, designValue(card, "page.backdrop"))
	cardArt := coverPicture(m, l.theme, l.cardPicture, designValue(card, "card.art"))
	if page != nil {
		cardArt = coverPicture(m, l.theme, page.picture, designValue(card, "card.art"))
		if page.picture == "" && page.background != "" {
			cardArt = ""
		}
	}
	day, hours := themedDayAndHours(card, g)
	hosts := ""
	if names := m.hostedBy(g); hosted && names != "" {
		hosts = designValue(card, "words.hostedBy") + " " + names
	}
	v := sharecard.Invitation{
		Kicker: designValue(card, "text.kicker.words"), KickerUpper: designValue(card, "text.kicker.case") == "uppercase",
		Title: g["name"], Day: day, Hours: hours, Place: g["place"], Address: oneLine(g["location"]), Hosts: hosts,
		Wordless: l.cardPicture != "" && designAt(card, "card.words") == false, SideBySide: designValue(card, "card.details") == "side-by-side",
		BackdropPicture: m.contentPicture(r.Context(), a.pics.bucket, backdrop), CardPicture: m.contentPicture(r.Context(), a.pics.bucket, cardArt),
		DisplayFont: a.fonts.face(r.Context(), card, "title", sharecard.SiteBold), BodyFont: a.fonts.face(r.Context(), card, "day", sharecard.SiteMedium),
		KickerFont: a.fonts.face(r.Context(), card, "kicker", sharecard.SiteMedium), PlaceFont: a.fonts.face(r.Context(), card, "place", sharecard.SiteMedium),
	}
	if page != nil {
		v.Kicker, v.KickerUpper, v.Title, v.Lines, v.Wordless = g["name"], true, page.title, page.lines, false
		v.Footer = strings.Join(slices.DeleteFunc([]string{day, g["place"]}, func(s string) bool { return s == "" }), "  ·  ")
	}
	for _, c := range []struct {
		into *color.RGBA
		path string
	}{{&v.Backdrop, "page.backdrop"}, {&v.Paper, "card.background"}, {&v.Accent, "card.accent"}, {&v.Ink, "card.ink"}} {
		if *c.into, err = designColor(card, c.path); err != nil {
			serve.Error(w, r, err)
			return
		}
	}
	if page != nil && page.background != "" {
		v.Paper = hexRGBA(page.background)
	}
	for _, c := range []struct {
		into *color.RGBA
		role string
	}{{&v.KickerInk, "kicker"}, {&v.TitleInk, "title"}, {&v.DayInk, "day"}, {&v.PlaceInk, "place"}, {&v.HostsInk, "hosts"}} {
		hex, err := roleColor(card, c.role)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		*c.into = hexRGBA(hex)
	}
	sharecard.ServeInvitation(w, r, v)
}

func hexRGBA(hex string) color.RGBA {
	n, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 0xff}
}

func coverPicture(m *Model, theme, picture, layers string) string {
	if picture != "" {
		return picture
	}
	for _, layer := range strings.Split(layers, "),") {
		if !strings.Contains(layer, "cover") {
			continue
		}
		found := cssURL.FindStringSubmatch(layer + ")")
		if found == nil {
			continue
		}
		if picture, ok := m.Table("THEME_PICTURE").Find(theme, found[1]+found[2]+found[3]); ok && picture["picture"] != "" {
			return picture["picture"]
		}
	}
	return ""
}

func (a *InvitationArt) sharePicture(w http.ResponseWriter, r *http.Request, m *Model, content string) {
	sharecard.ServePicture(w, r, m.contentPicture(r.Context(), a.pics.bucket, content))
}
