package db

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color/palette"
	"image/gif"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"heliosian/internal/blob"
)

const theoParty = "grp00000009001"

func animatedGIF(t *testing.T, frames int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for range frames {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 16, 16), palette.Plan9))
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func postDesignPicture(t *testing.T, s *Store, pics *Pictures, picture []byte) *httptest.ResponseRecorder {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	form.WriteField("group", theoParty)
	form.WriteField("part", "card")
	part, _ := form.CreateFormFile("picture", "picture")
	part.Write(picture)
	form.Close()
	mux := http.NewServeMux()
	Register(mux, s, pics, testTokens)
	r := httptest.NewRequest(http.MethodPost, "/api/do/design-picture", body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	serveAs(mux, rec, r, maya)
	return rec
}

func TestAnAnimatedCardPictureKeepsMoving(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	for _, c := range []struct {
		name    string
		picture []byte
		want    string
	}{{"an animated GIF", animatedGIF(t, 3), "image/gif"}, {"a GIF that holds still", animatedGIF(t, 1), "image/jpeg"}, {"a see-through PNG", pngOf(t, 8), "image/png"}} {
		if rec := postDesignPicture(t, s, pics, c.picture); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if err := pics.make(t.Context(), theoParty); err != nil {
			t.Fatalf("making %s: %v", c.name, err)
		}
		g, _ := s.Model().Table("GROUP").Get(theoParty)
		if made, _ := s.Model().Table("CONTENT").Get(g["card_picture"]); made["mime"] != c.want {
			t.Errorf("%s became %q, want %q", c.name, made["mime"], c.want)
		}
	}
}

func TestAThemesAnimatedPictureKeepsMoving(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	theme := map[string]any{"key": "stars", "name": "Stars", "page": map[string]any{"backdrop": `url("stars.gif") center / cover, #101830`}}
	if rec := postTheme(t, s, pics, s.Model().addressOf(staff), theme, map[string][]byte{"stars.gif": animatedGIF(t, 3)}); rec.Code != http.StatusOK {
		t.Fatalf("a theme with an animated picture: %d %s", rec.Code, rec.Body)
	}
	row, _ := s.Model().Table("THEME").Find("stars", staff)
	pictures := s.Model().Table("THEME_PICTURE").Referencing("theme", row["id"])
	if len(pictures) != 1 {
		t.Fatalf("the theme's pictures are %v", pictures)
	}
	if err := pics.make(t.Context(), pictures[0]["id"]); err != nil {
		t.Fatal(err)
	}
	picture, _ := s.Model().Table("THEME_PICTURE").Get(pictures[0]["id"])
	if made, _ := s.Model().Table("CONTENT").Get(picture["picture"]); made["mime"] != "image/gif" {
		t.Errorf("the theme's animated picture became %q", made["mime"])
	}
}

func TestAFittingGIFThemePictureChangesItsCacheAddress(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	theme := map[string]any{"key": "orbit", "name": "Orbit", "page": map[string]any{"backdrop": `url("orbit.gif") center / cover, #101830`}}
	if rec := postTheme(t, s, pics, s.Model().addressOf(staff), theme, map[string][]byte{"orbit.gif": animatedGIF(t, 3)}); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	row, _ := s.Model().Table("THEME").Find("orbit", staff)
	pictures := s.Model().Table("THEME_PICTURE").Referencing("theme", row["id"])
	if len(pictures) != 1 {
		t.Fatalf("the theme's pictures are %v", pictures)
	}
	if err := pics.make(t.Context(), pictures[0]["id"]); err != nil {
		t.Fatal(err)
	}
	picture, _ := s.Model().Table("THEME_PICTURE").Get(pictures[0]["id"])
	if picture["picture"] == "" || picture["picture"] != picture["original"] {
		t.Fatalf("the kept GIF is %s from %s", picture["picture"], picture["original"])
	}
	open := http.NewServeMux()
	NewInvitationArt(pics).RegisterThemes(open)
	rec := httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/open/themes?ids="+row["id"], nil))
	var shown struct {
		Themes []shownTheme `json:"themes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &shown); err != nil || len(shown.Themes) != 1 {
		t.Fatalf("themes: %d %s", rec.Code, rec.Body)
	}
	want := themePictureRoute + picture["id"] + "?c=" + picture["original"] + ".gif"
	if backdrop := designValue(shown.Themes[0].Design, "page.backdrop"); !strings.Contains(backdrop, want) {
		t.Fatalf("the backdrop is %s, want %s", backdrop, want)
	}
	rec = httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, want, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("the new address: %d %s", rec.Code, rec.Header().Get("Cache-Control"))
	}
	rec = httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, themePictureRoute+picture["id"]+"?c="+picture["original"], nil))
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("the old address is %s", rec.Header().Get("Cache-Control"))
	}
}

func TestASanitizedGIFThemePictureChangesItsCacheAddress(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	plain := animatedGIF(t, 3)
	comment := []byte{0x21, 0xFE, 0x03, 'a', 'b', 'c', 0x00}
	tagged := append(append([]byte{}, plain[:len(plain)-1]...), comment...)
	tagged = append(tagged, 0x3B)
	theme := map[string]any{"key": "comet", "name": "Comet", "page": map[string]any{"backdrop": `url("comet.gif") center / cover, #101830`}}
	if rec := postTheme(t, s, pics, s.Model().addressOf(staff), theme, map[string][]byte{"comet.gif": tagged}); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	row, _ := s.Model().Table("THEME").Find("comet", staff)
	pictures := s.Model().Table("THEME_PICTURE").Referencing("theme", row["id"])
	if len(pictures) != 1 {
		t.Fatalf("the theme's pictures are %v", pictures)
	}
	id := pictures[0]["id"]
	if err := pics.make(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	picture, _ := s.Model().Table("THEME_PICTURE").Get(id)
	kept := picture["picture"]
	if kept == "" || kept == picture["original"] {
		t.Fatalf("dropping the comment kept %s, the upload is %s", kept, picture["original"])
	}
	plantLargerGIF(t, s, id, "picture")
	picture, _ = s.Model().Table("THEME_PICTURE").Get(id)
	if got := themePictureToken(s.Model(), picture); got != picture["original"] {
		t.Fatalf("while the redraw is larger, the address is %s", got)
	}
	before := themeBackdrop(t, pics, row["id"])
	if !strings.Contains(before, "?c="+picture["original"]+"\"") {
		t.Fatalf("before the replacement the backdrop is %s", before)
	}
	if err := pics.make(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	picture, _ = s.Model().Table("THEME_PICTURE").Get(id)
	if picture["picture"] != kept {
		t.Fatalf("the replacement is %s, want %s", picture["picture"], kept)
	}
	if got := themePictureToken(s.Model(), picture); got != kept {
		t.Fatalf("after the comment is dropped, the address is %s", got)
	}
	after := themeBackdrop(t, pics, row["id"])
	want := themePictureRoute + id + "?c=" + kept
	if !strings.Contains(after, want) || strings.Contains(after, "?c="+picture["original"]) {
		t.Fatalf("after the replacement the backdrop is %s", after)
	}
	open := http.NewServeMux()
	NewInvitationArt(pics).RegisterThemes(open)
	rec := httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, want, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("the new address: %d %s", rec.Code, rec.Header().Get("Cache-Control"))
	}
	rec = httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, themePictureRoute+id+"?c="+picture["original"], nil))
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("the old address is %s", rec.Header().Get("Cache-Control"))
	}
}

func themeBackdrop(t *testing.T, pics *Pictures, theme string) string {
	t.Helper()
	open := http.NewServeMux()
	NewInvitationArt(pics).RegisterThemes(open)
	rec := httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/open/themes?ids="+theme, nil))
	var shown struct {
		Themes []shownTheme `json:"themes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &shown); err != nil || len(shown.Themes) != 1 {
		t.Fatalf("themes: %d %s", rec.Code, rec.Body)
	}
	return designValue(shown.Themes[0].Design, "page.backdrop")
}

func quietPictures(s *Store) *Pictures {
	return &Pictures{s: s, bucket: blob.NewMemoryBucket(), waiting: map[string]bool{}, urgent: map[string]bool{}, changed: make(chan struct{}), failed: map[string]error{}, wake: newWake(), rush: newWake()}
}

func wideGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for range 2 {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9))
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func plantLargerGIF(t *testing.T, s *Store, rowID, column string) string {
	t.Helper()
	hash := "bloated-" + column
	ids := apply(t, s, []Edit{{Insert: "CONTENT", Row: map[string]any{"hash": hash, "blob": "content/" + hash, "mime": "image/gif", "size": "99999999"}}})
	apply(t, s, []Edit{{Set: rowID, Cells: map[string]any{column: ids[0]}}})
	return ids[0]
}

func TestAnAlreadyMadeGIFShrinksWhenTheOriginalFits(t *testing.T) {
	s := sample(t)
	pics := quietPictures(s)
	if rec := postDesignPicture(t, s, pics, animatedGIF(t, 3)); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	if err := pics.make(t.Context(), theoParty); err != nil {
		t.Fatal(err)
	}
	g, _ := s.Model().Table("GROUP").Get(theoParty)
	kept := g["card_picture"]
	bloated := plantLargerGIF(t, s, theoParty, "card_picture")
	col := madeColumn{"GROUP", "card_picture_original", "card_picture"}
	g, _ = s.Model().Table("GROUP").Get(theoParty)
	if !madeGIFLarger(s.Model(), col, g) {
		t.Fatal("a larger made GIF was not seen")
	}
	pics.queueStartup()
	pics.mu.Lock()
	queued := slices.Contains(pics.pending, theoParty)
	pics.mu.Unlock()
	if !queued {
		t.Fatal("startup left the larger GIF")
	}
	if err := pics.make(t.Context(), theoParty); err != nil {
		t.Fatal(err)
	}
	g, _ = s.Model().Table("GROUP").Get(theoParty)
	if g["card_picture"] == bloated {
		t.Fatal("the made GIF stayed larger than the original")
	}
	made, _ := s.Model().Table("CONTENT").Get(g["card_picture"])
	prev, _ := s.Model().Table("CONTENT").Get(kept)
	if made["hash"] != prev["hash"] || made["mime"] != "image/gif" {
		t.Fatalf("card picture became %s %s, was %s %s", made["mime"], made["hash"], prev["mime"], prev["hash"])
	}
	if madeGIFLarger(s.Model(), col, g) {
		t.Fatal("the made GIF is still larger")
	}
}

func TestAnOversizeGIFIsNotRedrawnAgain(t *testing.T) {
	s := sample(t)
	pics := quietPictures(s)
	if rec := postDesignPicture(t, s, pics, wideGIF(t, 1300, 2)); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	if err := pics.make(t.Context(), theoParty); err != nil {
		t.Fatal(err)
	}
	bloated := plantLargerGIF(t, s, theoParty, "card_picture")
	if err := pics.make(t.Context(), theoParty); err != nil {
		t.Fatal(err)
	}
	g, _ := s.Model().Table("GROUP").Get(theoParty)
	if g["card_picture"] != bloated {
		t.Fatal("an oversize GIF was redrawn again")
	}
}
