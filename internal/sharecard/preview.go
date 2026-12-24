package sharecard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"strings"

	"heliosian/internal/lru"
	"heliosian/internal/serve"
)

func (s *Style) PreviewTags(title, desc, url, image string) string {
	tags := [][2]string{
		{"og:type", "website"},
		{"og:site_name", s.Name()},
		{"og:title", title},
		{"og:description", desc},
		{"og:url", url},
		{"og:image", image},
		{"og:image:width", fmt.Sprint(Width)},
		{"og:image:height", fmt.Sprint(Height)},
		{"twitter:card", "summary_large_image"},
		{"twitter:title", title},
		{"twitter:description", desc},
		{"twitter:image", image},
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, t := range tags {
		attr := "property"
		if strings.HasPrefix(t[0], "twitter:") {
			attr = "name"
		}
		fmt.Fprintf(&b, `<meta %s="%s" content="%s">`+"\n", attr, t[0], html.EscapeString(t[1]))
	}
	fmt.Fprintf(&b, `<meta name="description" content="%s">`+"\n", html.EscapeString(desc))
	return b.String()
}

type Picture struct {
	Name string
	Load func() ([]byte, error) `json:"-"`
}

func (p Picture) read() ([]byte, error) {
	if p.Name == "" {
		return nil, nil
	}
	return p.Load()
}

func File(path string) Picture {
	return Picture{Name: path, Load: func() ([]byte, error) { return os.ReadFile(path) }}
}

const (
	cardCacheBudget = 32 << 20
	cardQuality     = 90
)

var cardCache = newCardCache()

func newCardCache() *lru.Cache[string, []byte] {
	return lru.New[string, []byte](cardCacheBudget, func(card []byte) int { return len(card) })
}

func tagOf(drawn ...any) string {
	shape, _ := json.Marshal(drawn)
	sum := sha256.Sum256(shape)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

func encodeCard(img *image.RGBA) ([]byte, error) {
	var out bytes.Buffer
	if !img.Opaque() {
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: cardQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeCard(w http.ResponseWriter, etag string, card []byte) {
	w.Header().Set("Content-Type", http.DetectContentType(card))
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(card)
}

func answered(w http.ResponseWriter, r *http.Request, etag string) bool {
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	card, ok := cardCache.Get(etag)
	if !ok {
		return false
	}
	writeCard(w, etag, card)
	return true
}

func serveDrawn(w http.ResponseWriter, r *http.Request, etag string, card []byte, err error) {
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	cardCache.Put(etag, card)
	writeCard(w, etag, card)
}

func (s *Style) Serve(w http.ResponseWriter, r *http.Request, c Card) {
	name, tagline := s.Name(), s.Tagline()
	etag := tagOf("card", s.Palette, s.Wordmark, s.Mark, s.Lockup, s.Corner, name, tagline, c)
	if answered(w, r, etag) {
		return
	}
	picture, err := c.Picture.read()
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	if c.Picture.Name != "" && len(picture) == 0 {
		c.Picture = Picture{}
		s.Serve(w, r, c)
		return
	}
	card, err := s.draw(c, picture, tagline)
	serveDrawn(w, r, etag, card, err)
}

type About struct {
	Style   *Style
	Desc    string
	Listing Listing
	Button  string
}

func (a *About) PreviewHead(r *http.Request) string {
	origin := "https://" + r.Host
	return a.Style.PreviewTags(a.Style.Name(), a.Style.Tagline()+". "+a.Desc, origin+"/", origin+"/open/share/about.png")
}

func (a *About) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	card := Card{Title: a.Style.Name(), Subtitle: a.Style.Tagline(), Button: a.Button, Listing: &a.Listing}
	a.Style.Serve(w, r, card)
}
