package db

import (
	"bytes"
	"context"
	"image"
	_ "image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"heliosian/internal/access"
	"heliosian/internal/blob"
	"heliosian/internal/store"
	"heliosian/internal/testkit"
)

func partyPagesOf(s *Store, bucket *blob.Bucket) *PartyPages {
	art := NewInvitationArt(NewPictures(s, bucket))
	return NewPartyPages(s, bucket, PartyCardStyle(func() string { return "Helios Celebrate" }, func() string { return "Fun(d)raiser Parties" }), art, []byte("pay"))
}

const gala = "grp00000009101"

func pictureFreeGala(t *testing.T, s *Store) {
	t.Helper()
	googleFonts()
	apply(t, s, []Edit{{Set: gala, Cells: map[string]any{"theme": larpTheme}}})
}

func TestPartyPreviewsAndShareCards(t *testing.T) {
	s := sample(t)
	pictureFreeGala(t, s)
	pages := partyPagesOf(s, blob.NewMemoryBucket())
	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	testkit.Previews(t, pages.PreviewHead,
		testkit.Preview{URL: "https://celebrate.heliosian.com/g/taco-night", Want: []string{
			`og:title" content="Taco Night"`, `og:url" content="https://celebrate.heliosian.com/g/taco-night"`,
			`og:image" content="https://celebrate.heliosian.com/open/share/` + tacoNight + `.png"`, `Saturday, March 6 · 6:00 – 9:00 PM — Montara — A taco bar`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/g/" + tacoNight, Want: []string{`og:title" content="Taco Night"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/my", Want: []string{
			`og:title" content="Greetings, Earthlings"`, `og:url" content="https://celebrate.heliosian.com/my"`,
			`og:image" content="https://celebrate.heliosian.com/open/share/` + gala + `.png"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/celebrations/" + celebration, Want: []string{
			`og:title" content="Greetings, Earthlings"`, `og:url" content="https://celebrate.heliosian.com/celebrations/` + celebration + `"`,
			`og:image" content="https://celebrate.heliosian.com/open/share/` + gala + `.png"`}},
	)
	testkit.Cards(t, mux, []string{"/open/share/" + tacoNight + ".png", "/open/share/upcoming.png", "/open/share/" + gala + ".png", "/open/share/" + celebration + ".png"}, "/open/share/grp00000000040.png", "/open/share/grp00000009041.png")
	apply(t, s, []Edit{{Set: celebration, Cells: map[string]any{"invitation": ""}}})
	testkit.Previews(t, pages.PreviewHead, testkit.Preview{URL: "https://celebrate.heliosian.com/my", Want: []string{
		`og:title" content="Upcoming Parties"`, `og:image" content="https://celebrate.heliosian.com/open/share/upcoming.png"`,
		`Next up: Taco Night — Saturday, March 6 · 6:00 – 9:00 PM — Montara`}})
	apply(t, s, []Edit{{Set: tacoNight, Cells: map[string]any{"join": "none"}}})
	testkit.Previews(t, pages.PreviewHead, testkit.Preview{URL: "https://celebrate.heliosian.com/", Want: []string{
		`og:description" content="Fun(d)raiser parties for the Helios community."`}})
}

func TestAnInvitationsOwnPictureIsItsLinkPreview(t *testing.T) {
	s := sample(t)
	pictureFreeGala(t, s)
	bucket := blob.NewMemoryBucket()
	pics := NewPictures(s, bucket)
	go pics.run()
	if rec := postFile(t, s, pics, s.Model().addressOf(parent), "share-picture", map[string]string{"group": gala}, "picture", pngOf(t, 40)); rec.Code == http.StatusOK {
		t.Fatal("a guest set an invitation's link preview picture")
	}
	if rec := postFile(t, s, pics, s.Model().addressOf(staff), "share-picture", map[string]string{"group": gala}, "picture", pngOf(t, 40)); rec.Code != http.StatusOK {
		t.Fatalf("an invitation's host can't set its link preview picture: %d %s", rec.Code, rec.Body)
	}
	if err := pics.make(t.Context(), gala); err != nil {
		t.Fatal(err)
	}
	party := partyPagesOf(s, bucket)
	celebrateMux := http.NewServeMux()
	party.Register(celebrateMux)
	gatherMux := http.NewServeMux()
	NewWhenPages(s, bucket, whenStyle(), NewInvitationArt(pics)).RegisterGather(gatherMux)
	t.Chdir("../..")
	testkit.Previews(t, party.PreviewHead, testkit.Preview{URL: "https://celebrate.heliosian.com/celebrations/" + celebration, Want: []string{
		`og:title" content="Greetings, Earthlings"`, `og:image" content="https://celebrate.heliosian.com/open/share/` + gala + `.png"`}})
	get := func(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if _, format, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); rec.Code != http.StatusOK || err != nil || rec.Header().Get("Content-Type") != "image/"+format {
			t.Fatalf("%s: %d, %s sent as %s: %v", path, rec.Code, format, rec.Header().Get("Content-Type"), err)
		}
		return rec
	}
	shown := get(celebrateMux, "/open/share/"+gala+".png").Body.Bytes()
	img, _, err := image.Decode(bytes.NewReader(shown))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
		t.Errorf("the invitation's picture is %v, not 1200 × 630", b)
	}
	if !bytes.Equal(get(gatherMux, "/open/share/"+gala+".png").Body.Bytes(), shown) {
		t.Error("a link to the invitation on Gather previews something other than its own picture")
	}
	if !bytes.Equal(get(celebrateMux, "/open/share/"+celebration+".png").Body.Bytes(), shown) {
		t.Error("the celebration's own preview address no longer shows its invitation's picture")
	}
	drawn := get(gatherMux, "/open/share/drawn/"+gala+".png")
	if bytes.Equal(drawn.Body.Bytes(), shown) {
		t.Error("the standard preview is the uploaded picture")
	}
	if got := drawn.Header().Get("Content-Disposition"); got != "" {
		t.Errorf("the standard preview, drawn in mail and on the page, comes as %q", got)
	}
	download := get(gatherMux, "/open/share/download/"+gala+".png")
	named := download.Header().Get("Content-Disposition")
	if !bytes.Equal(download.Body.Bytes(), drawn.Body.Bytes()) || !strings.HasPrefix(named, "attachment") || !strings.HasSuffix(named, `-link-preview.jpg"`) {
		t.Errorf("Download the standard one gives %q", named)
	}
	if _, format, err := image.DecodeConfig(download.Body); err != nil || format != "jpeg" {
		t.Errorf("Download the standard one is %s: %v", format, err)
	}
}

func TestACelebrationWithoutAnInvitationPreviewsItsOwnPicture(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": "grp00000000009", "person": staff, "member": "yes"}},
		{Set: celebration, Cells: map[string]any{"invitation": ""}},
	})
	bucket := blob.NewMemoryBucket()
	pics := NewPictures(s, bucket)
	go pics.run()
	if rec := postFile(t, s, pics, s.Model().addressOf(staff), "share-picture", map[string]string{"group": celebration}, "picture", pngOf(t, 40)); rec.Code != http.StatusOK {
		t.Fatalf("a Celebrate admin can't set a celebration's link preview picture: %d %s", rec.Code, rec.Body)
	}
	if err := pics.make(t.Context(), celebration); err != nil {
		t.Fatal(err)
	}
	pages := partyPagesOf(s, bucket)
	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	testkit.Previews(t, pages.PreviewHead, testkit.Preview{URL: "https://celebrate.heliosian.com/celebrations/" + celebration, Want: []string{
		`og:image" content="https://celebrate.heliosian.com/open/share/` + celebration + `.png"`}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/share/"+celebration+".png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("the celebration's picture: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	img, _, err := image.Decode(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
		t.Errorf("the celebration's picture is %v, not 1200 × 630", b)
	}
}

func TestAPastCelebrationsGuestsAreForItsHostsAlone(t *testing.T) {
	const teacher = "per00000020007"
	s := sample(t)
	apply(t, s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": "grp00000000522", "person": guest, "member": "yes"}}})
	guests := func(viewer string) []string {
		t.Helper()
		listed := ids(as(t, s, viewer, `(from MEMBER (where (= group "`+tacoNight+`")))`), "person")
		if effective := ids(as(t, s, viewer, `(from EFFECTIVE_MEMBER (where (= group "`+tacoNight+`")))`), "person"); !slices.Equal(effective, listed) {
			t.Errorf("%s sees the party's effective members %v beside its members %v", viewer, effective, listed)
		}
		return listed
	}
	if got := guests(teacher); !slices.Equal(got, []string{parent}) {
		t.Fatalf("the latest celebration's party shows its guests as %v", got)
	}
	apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "celebration", "parent": "grp00000000013", "name": "Spring Celebration 2028", "status": "open", "start": "2028-03-04 17:30"}}})
	if got := guests(teacher); len(got) != 0 {
		t.Errorf("a past celebration's party shows its guests to someone not hosting: %v", got)
	}
	if err := s.Model().Authorize(Env{Viewer: teacher, Now: testNow}, Change{Table: "GROUP", New: store.Row{"kind": "group", "status": "open", "added_by": teacher, "eligible": tacoNight}}); err == nil {
		t.Error("someone not hosting makes a group only a past party's guests may join")
	}
	if got := guests(guest); !slices.Equal(got, []string{parent}) {
		t.Errorf("a past celebration's party hides its guests from its host: %v", got)
	}
	if got := guests(parent); !slices.Equal(got, []string{parent}) {
		t.Errorf("a past celebration's party hides a family's own ticket: %v", got)
	}
	add := func() error {
		_, err := Write(t.Context(), s, access.Actor{Email: "maya.lindqvist@example.org"}, Env{Viewer: guest, Now: testNow}, Batch{Batch: []Edit{{Insert: "MEMBER", Row: map[string]any{"group": tacoNight, "person": teacher, "member": "yes", "added_by": guest}}}})
		return err
	}
	if err := add(); err != nil {
		t.Fatalf("a host can't add an attendee to a past celebration's party still to come: %v", err)
	}
	apply(t, s, []Edit{{Delete: ids(as(t, s, staff, `(from MEMBER (where (= group "`+tacoNight+`") (= person "`+teacher+`")))`), "id")[0]}, {Set: tacoNight, Cells: map[string]any{"start": "2026-03-07 18:00", "end": "2026-03-07 21:00"}}})
	if err := add(); err == nil {
		t.Error("a host added an attendee to a past celebration's party that has happened")
	}
}

func TestABuyerStillReadsTheirGuestAtAPastCelebrationsParty(t *testing.T) {
	const teacher = "per00000020007"
	s := sample(t)
	own, _ := s.Model().Table("MEMBER").Find(tacoNight, parent)
	pat := apply(t, s, []Edit{
		{Insert: "PERSON", As: "pat", Row: map[string]any{"source": "guest", "name_long_override": "Pat Visitor"}},
		{Insert: "MEMBER", Row: map[string]any{"group": tacoNight, "person": "@pat", "member": "yes", "guest_of": parent, "added_by": parent}},
		{Insert: "PAYMENT", Row: map[string]any{"group": tacoNight, "person": parent, "for": "@pat", "amount": "25", "added": "2026-11-03 12:00:00"}},
		{Insert: "GROUP", Row: map[string]any{"kind": "celebration", "parent": "grp00000000013", "name": "Spring Celebration 2028", "status": "open", "start": "2028-03-04 17:30"}},
		{Delete: own["id"]},
	})[0]
	for _, viewer := range []string{parent, teacher} {
		if got := ids(as(t, s, viewer, `(from PERSON (where (= id "`+pat+`")))`), "name_show"); !slices.Equal(got, []string{"Pat Visitor"}) {
			t.Errorf("%s reads the guest as %v", viewer, got)
		}
	}
	for table, column := range map[string]string{"MEMBER": "person", "PAYMENT": "for"} {
		query := `(from ` + table + ` (where (= group "` + tacoNight + `") (= ` + column + ` "` + pat + `")))`
		if got := ids(as(t, s, parent, query), column); !slices.Equal(got, []string{pat}) {
			t.Errorf("the buyer's %s names %v", table, got)
		}
		if got := ids(as(t, s, teacher, query), column); len(got) != 0 {
			t.Errorf("someone not hosting reads the guest's %s", table)
		}
	}
}

func TestAnInvitationsCoHostsRunItsCelebration(t *testing.T) {
	const cohost, other = "per00000020007", "per00000020008"
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": "grp00000009102", "person": cohost, "member": "yes"}},
		{Insert: "GROUP", As: "p", Row: map[string]any{"kind": "party", "parent": celebration, "name": "Pending Picnic", "status": "pending", "visible_to": "grp00000000004", "join": "direct"}},
	})
	pending := ids(as(t, s, cohost, `(from GROUP (where (= name "Pending Picnic")))`), "id")
	if len(pending) != 1 {
		t.Fatalf("a co-host of the celebration's invitation sees its pending parties as %v", pending)
	}
	if got := ids(as(t, s, other, `(from GROUP (where (= name "Pending Picnic")))`), "id"); len(got) != 0 {
		t.Errorf("someone who isn't a co-host sees a pending party: %v", got)
	}
	write := func(viewer string, e Edit) error {
		_, err := Write(t.Context(), s, access.Actor{Email: "x@example.org"}, Env{Viewer: viewer, Now: testNow}, Batch{Batch: []Edit{e}})
		return err
	}
	if err := write(other, Edit{Set: pending[0], Cells: map[string]any{"status": "open"}}); err == nil {
		t.Error("someone who isn't a co-host approved a party")
	}
	if err := write(cohost, Edit{Set: pending[0], Cells: map[string]any{"status": "open"}}); err != nil {
		t.Errorf("a co-host can't approve a party of their celebration: %v", err)
	}
	if err := write(cohost, Edit{Set: celebration, Cells: map[string]any{"sales_closed": true}}); err != nil {
		t.Errorf("a co-host can't take their celebration's tickets off sale: %v", err)
	}
	if err := write(other, Edit{Set: celebration, Cells: map[string]any{"sales_closed": false}}); err == nil {
		t.Error("someone who isn't a co-host changed a celebration")
	}
	if err := write(cohost, Edit{Set: celebration, Cells: map[string]any{"invitation": ""}}); err == nil {
		t.Error("a co-host unlinked their celebration's invitation, which only admins do")
	}
}

func TestACelebrationsSiteThemeDressesItsShareCard(t *testing.T) {
	s := sample(t)
	pictureFreeGala(t, s)
	pages := partyPagesOf(s, blob.NewMemoryBucket())
	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	get := func() *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/share/"+gala+".png", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatalf("the invitation's card: %d %s", rec.Code, rec.Header().Get("Content-Type"))
		}
		return rec
	}
	invitations := get()
	apply(t, s, []Edit{{Set: celebration, Cells: map[string]any{"theme": plainTheme}}})
	dressed := get()
	if invitations.Header().Get("ETag") == dressed.Header().Get("ETag") || bytes.Equal(invitations.Body.Bytes(), dressed.Body.Bytes()) {
		t.Fatal("the celebration's own theme did not change its share card")
	}
}

var missedPictureRun int

func TestAMissedPictureIsDrawnAfterTheReadWorks(t *testing.T) {
	missedPictureRun++
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	pages := partyPagesOf(s, bucket)
	picture := pngOf(t, 48)
	hash := blob.Hash(picture)
	apply(t, s, []Edit{
		{Insert: "CONTENT", As: "poster", Row: map[string]any{"hash": hash, "blob": "content/" + hash, "mime": "image/png", "size": strconv.Itoa(len(picture))}},
		{Set: tacoNight, Cells: map[string]any{"flyer": "@poster", "subtitle": "A taco bar " + strconv.Itoa(missedPictureRun)}},
	})
	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	get := func(etag string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "/open/share/"+tacoNight+".png", nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	missed := get("")
	if missed.Code != http.StatusOK || missed.Header().Get("Content-Type") != "image/jpeg" || missed.Body.Len() == 0 {
		t.Fatalf("missing picture: %d %s, %d bytes", missed.Code, missed.Header().Get("Content-Type"), missed.Body.Len())
	}
	generation, err := bucket.Put(context.Background(), "content/"+hash, "image/png", picture, 0)
	if err != nil {
		t.Fatal(err)
	}
	shown := get(missed.Header().Get("ETag"))
	if shown.Code != http.StatusOK || bytes.Equal(missed.Body.Bytes(), shown.Body.Bytes()) || missed.Header().Get("ETag") == shown.Header().Get("ETag") {
		t.Fatalf("after the picture loaded: %d, same card %v, etag %s then %s", shown.Code, bytes.Equal(missed.Body.Bytes(), shown.Body.Bytes()), missed.Header().Get("ETag"), shown.Header().Get("ETag"))
	}
	if err := bucket.Remove(context.Background(), "content/"+hash, generation); err != nil {
		t.Fatal(err)
	}
	kept := get("")
	if kept.Code != http.StatusOK || !bytes.Equal(shown.Body.Bytes(), kept.Body.Bytes()) {
		t.Fatalf("the drawn picture was not kept: %d, same bytes %v", kept.Code, bytes.Equal(shown.Body.Bytes(), kept.Body.Bytes()))
	}
}

func TestAPhotoAndAFlyerOfTheSamePictureDrawDifferentCards(t *testing.T) {
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	pages := partyPagesOf(s, bucket)
	picture := pngOf(t, 64)
	hash := blob.Hash(picture)
	if _, err := bucket.Put(context.Background(), "content/"+hash, "image/png", picture, 0); err != nil {
		t.Fatal(err)
	}
	ids := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "pic", Row: map[string]any{"hash": hash, "blob": "content/" + hash, "mime": "image/png", "size": strconv.Itoa(len(picture))}},
		{Insert: "PHOTO", Row: map[string]any{"group": tacoNight, "original": "@pic", "reencode": "@pic", "ready": "Yes", "order": "m"}},
	})
	pic := ids[0]
	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	get := func() *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/share/"+tacoNight+".png", nil))
		return rec
	}
	cropped := get()
	apply(t, s, []Edit{{Set: tacoNight, Cells: map[string]any{"flyer": pic}}})
	full := get()
	if cropped.Code != http.StatusOK || full.Code != http.StatusOK || bytes.Equal(cropped.Body.Bytes(), full.Body.Bytes()) || cropped.Header().Get("ETag") == full.Header().Get("ETag") {
		t.Fatalf("photo then flyer: %d %d, same card %v, etag %s and %s", cropped.Code, full.Code, bytes.Equal(cropped.Body.Bytes(), full.Body.Bytes()), cropped.Header().Get("ETag"), full.Header().Get("ETag"))
	}
	apply(t, s, []Edit{{Set: tacoNight, Cells: map[string]any{"flyer": ""}}})
	again := get()
	if again.Code != http.StatusOK || !bytes.Equal(cropped.Body.Bytes(), again.Body.Bytes()) || again.Header().Get("ETag") != cropped.Header().Get("ETag") {
		t.Fatalf("back to the photo: %d, same card %v, etag %s want %s", again.Code, bytes.Equal(cropped.Body.Bytes(), again.Body.Bytes()), again.Header().Get("ETag"), cropped.Header().Get("ETag"))
	}
}

func TestPartyAddressesRedirectAndServeTheShell(t *testing.T) {
	s := sample(t)
	apply(t, s, []Edit{
		{Insert: "ALIAS", Row: map[string]any{"alias": "P001", "target": tacoNight, "hidden": true}},
		{Insert: "REDIRECT", Row: map[string]any{"app": "celebrate", "old": "/parties/ha725m8r", "new": "/g/taco-night"}},
		{Insert: "REDIRECT", Row: map[string]any{"app": "team", "old": "/parties/teamonly", "new": "/g/taco-night"}},
	})
	pages := partyPagesOf(s, blob.NewMemoryBucket())
	handler := pages.Redirected(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, c := range []struct {
		path   string
		status int
		to     string
	}{
		{"/g/P001", http.StatusMovedPermanently, "https://example.com/g/taco-night"},
		{"/g/P001?x=1", http.StatusMovedPermanently, "https://example.com/g/taco-night?x=1"},
		{"/g/" + tacoNight, http.StatusMovedPermanently, "https://example.com/g/taco-night"},
		{"/g/Taco-Night/", http.StatusMovedPermanently, "https://example.com/g/taco-night"},
		{"/parties/ha725m8r", http.StatusFound, "https://example.com/g/taco-night"},
		{"/parties/HA725M8R/", http.StatusFound, "https://example.com/g/taco-night"},
		{"/g/taco-night", http.StatusTeapot, ""},
		{"/p/taco-night", http.StatusTeapot, ""},
		{"/parties/teamonly", http.StatusTeapot, ""},
		{"/g/" + celebration, http.StatusTeapot, ""},
		{"/g/nothing", http.StatusTeapot, ""},
		{"/celebrations/sc-2026", http.StatusTeapot, ""},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))
		if rec.Code != c.status || rec.Header().Get("Location") != c.to {
			t.Errorf("%s: %d %q, want %d %q", c.path, rec.Code, rec.Header().Get("Location"), c.status, c.to)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/g/P001", nil))
	if rec.Code != http.StatusTeapot {
		t.Errorf("a POST is redirected: %d", rec.Code)
	}

	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	for _, path := range []string{"/", "/g/taco-night", "/celebrations/sc-2026", "/my", "/my/rowan", "/hosting", "/guests", "/questions", "/notes", "/admin"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("%s: %d, not the page", path, rec.Code)
		}
	}
}

func TestDescriptionsLoseTheirChipsAndCalloutMarkers(t *testing.T) {
	description := "> [!chip] Parents & Kids\n\nA cozy evening of fondue.\n\n> [!note] 📣 Good to know\n> Drop-off is okay."
	if got, want := withoutMarkers(description), "A cozy evening of fondue.\n\n> 📣 Good to know\n> Drop-off is okay."; got != want {
		t.Errorf("withoutMarkers = %q, want %q", got, want)
	}
	if got, want := blurb(description), "A cozy evening of fondue. 📣 Good to know Drop-off is okay."; got != want {
		t.Errorf("blurb = %q, want %q", got, want)
	}
}
