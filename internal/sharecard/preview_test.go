package sharecard

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func isolateCardCache() func() {
	prev := cardCache
	cardCache = newCardCache()
	return func() { cardCache = prev }
}

func TestADrawnCardIsServedAgainWithoutItsPicture(t *testing.T) {
	t.Cleanup(isolateCardCache())
	t.Chdir("../..")
	style := &Style{Palette: Standard, Name: func() string { return "Helios When" }, Tagline: func() string { return "The school year" }, Wordmark: "Helios When"}
	loads := 0
	nature := File("web/wiki/backgrounds/nature.jpg")
	counted := Picture{Name: nature.Name, Load: func() ([]byte, error) {
		loads++
		return nature.Load()
	}}
	card := Card{Title: "Fall Picnic", Picture: counted, Whole: true, Lines: []Line{{Icon: "pin", Text: "The field"}}}
	get := func(c Card, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/open/share/picnic.png", nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		style.Serve(rec, req, c)
		return rec
	}
	first := get(card, "")
	if first.Code != http.StatusOK || first.Body.Len() == 0 || loads != 1 {
		t.Fatalf("first draw: %d, %d bytes, %d loads", first.Code, first.Body.Len(), loads)
	}
	second := get(card, "")
	if second.Code != http.StatusOK || !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) || loads != 1 {
		t.Fatalf("repeat: %d, same bytes %v, %d loads", second.Code, bytes.Equal(first.Body.Bytes(), second.Body.Bytes()), loads)
	}
	if again := get(card, first.Header().Get("ETag")); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("revalidation: %d, %d bytes", again.Code, again.Body.Len())
	}
	for what, change := range map[string]func(*Card){
		"kicker":   func(c *Card) { c.Kicker = "Next party" },
		"section":  func(c *Card) { c.Section = "Guides" },
		"title":    func(c *Card) { c.Title = "Spring Picnic" },
		"subtitle": func(c *Card) { c.Subtitle = "Bring a blanket" },
		"line":     func(c *Card) { c.Lines = []Line{{Icon: "pin", Text: "The gym"}} },
		"icon":     func(c *Card) { c.Lines = []Line{{Icon: "clock", Text: "The field"}} },
		"button":   func(c *Card) { c.Button = "RSVP" },
		"whole":    func(c *Card) { c.Whole = false },
		"picture":  func(c *Card) { c.Picture = File("web/wiki/backgrounds/music.jpg") },
		"listing":  func(c *Card) { c.Listing = &Listing{Items: []Item{{Title: "One"}}} },
	} {
		changed := card
		change(&changed)
		if rec := get(changed, first.Header().Get("ETag")); rec.Code != http.StatusOK || rec.Header().Get("ETag") == first.Header().Get("ETag") {
			t.Errorf("a card with another %s was answered as the first one: %d", what, rec.Code)
		}
	}
}

func TestACardKeepsTheBrandingItWasDrawnWith(t *testing.T) {
	t.Cleanup(isolateCardCache())
	t.Chdir("../..")
	name, tagline := "Helios When", "Before"
	style := &Style{
		Palette: Standard, Wordmark: "Helios When",
		Name: func() string { return name },
		Tagline: func() string {
			line := tagline
			name, tagline = "Renamed", "After"
			return line
		},
	}
	card := Card{Title: "Fall Picnic"}
	steady := func(appName, line string) *Style {
		return &Style{Palette: Standard, Wordmark: "Helios When", Name: func() string { return appName }, Tagline: func() string { return line }}
	}
	get := func(s *Style) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.Serve(rec, httptest.NewRequest("GET", "/open/share/picnic.png", nil), card)
		return rec
	}
	got := get(style)
	drawn, err := steady("Helios When", "Before").draw(card, nil, "Before")
	if err != nil {
		t.Fatal(err)
	}
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), drawn) {
		t.Fatal("the card was drawn with branding read after it changed")
	}
	if kept := get(steady("Helios When", "Before")); kept.Header().Get("ETag") != got.Header().Get("ETag") || !bytes.Equal(kept.Body.Bytes(), drawn) {
		t.Fatal("the card was not kept under the branding it was drawn with")
	}
	if renamed := get(steady("Renamed", "After")); renamed.Header().Get("ETag") == got.Header().Get("ETag") || bytes.Equal(renamed.Body.Bytes(), drawn) {
		t.Fatal("the card was stored under the branding it changed to")
	}
}

func TestServe(t *testing.T) {
	t.Chdir("../..")
	name := "Helios Test"
	about := &About{
		Style:   &Style{Palette: Standard, Name: func() string { return name }, Tagline: func() string { return "A line" }, Wordmark: "Helios Test"},
		Desc:    "What it is.",
		Listing: Listing{Heading: "Inside", Items: []Item{{Title: "One", Note: "the first"}}},
		Button:  "Open",
	}
	fetch := func(etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/open/share/about.png", nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		about.ServeHTTP(rec, r)
		return rec
	}
	rec := fetch("")
	etag := rec.Header().Get("ETag")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("Cache-Control") != "public, max-age=3600" || etag == "" || rec.Body.Len() == 0 {
		t.Fatalf("card: %d %v", rec.Code, rec.Header())
	}
	if rec := fetch(etag); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("again with its etag: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	name = "Renamed"
	if rec := fetch(etag); rec.Code != http.StatusOK || rec.Header().Get("ETag") == etag {
		t.Fatalf("after a rename: %d %s", rec.Code, rec.Header().Get("ETag"))
	}
	tags := about.PreviewHead(httptest.NewRequest("GET", "https://test.heliosian.com/any/page", nil))
	for _, want := range []string{`og:site_name" content="Renamed"`, `og:title" content="Renamed"`, `og:description" content="A line. What it is."`, `og:url" content="https://test.heliosian.com/"`, `og:image" content="https://test.heliosian.com/open/share/about.png"`} {
		if !strings.Contains(tags, want) {
			t.Fatalf("preview lacks %s:\n%s", want, tags)
		}
	}
}

func TestAPictureKeepsItsSeeThroughParts(t *testing.T) {
	t.Cleanup(isolateCardCache())
	half := image.NewNRGBA(image.Rect(0, 0, 120, 63))
	draw.Draw(half, image.Rect(0, 0, 60, 63), image.NewUniform(color.NRGBA{200, 30, 30, 255}), image.Point{}, draw.Src)
	whole := image.NewNRGBA(half.Rect)
	draw.Draw(whole, whole.Rect, image.NewUniform(color.NRGBA{200, 30, 30, 255}), image.Point{}, draw.Src)
	req := httptest.NewRequest("GET", "/open/share/picnic.png", nil)
	for _, c := range []struct {
		content, format string
		picture         image.Image
		alpha           uint32
	}{{"half", "png", half, 0}, {"whole", "jpeg", whole, 0xffff}} {
		loads := 0
		picture := Picture{Name: c.content, Load: func() ([]byte, error) {
			loads++
			var out bytes.Buffer
			err := png.Encode(&out, c.picture)
			return out.Bytes(), err
		}}
		first, again := httptest.NewRecorder(), httptest.NewRecorder()
		ServePicture(first, req, picture)
		ServePicture(again, req, picture)
		if loads != 1 {
			t.Fatalf("%s was not kept: %d loads", c.content, loads)
		}
		for _, rec := range []*httptest.ResponseRecorder{first, again} {
			img, format, err := image.Decode(rec.Body)
			if err != nil || format != c.format || rec.Header().Get("Content-Type") != "image/"+c.format {
				t.Fatalf("%s is %s sent as %s: %v", c.content, format, rec.Header().Get("Content-Type"), err)
			}
			if _, _, _, alpha := img.At(Width-10, 10).RGBA(); alpha != c.alpha {
				t.Errorf("%s has alpha %x at its right, want %x", c.content, alpha, c.alpha)
			}
		}
	}
}

func TestAPictureThatBreaksItsReaderFailsTheCardAlone(t *testing.T) {
	broken := Picture{Name: "broken", Load: func() ([]byte, error) { panic("broken picture") }}
	rec := httptest.NewRecorder()
	ServeInvitation(rec, httptest.NewRequest(http.MethodGet, "/open/share/when/event.png", nil), Invitation{BackdropPicture: broken, DisplayFont: SiteBold, BodyFont: SiteMedium, KickerFont: SiteBold, PlaceFont: SiteMedium})
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("the card answers %d", rec.Code)
	}
}
