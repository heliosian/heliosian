package db

import (
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"heliosian/internal/intercept"
	"heliosian/internal/vidigami"
)

const vidigamiTestKey = "a-made-up-key-that-is-long-enough"

type vidigamiRig struct {
	get     func(path, viewer string) *httptest.ResponseRecorder
	send    func(key, body string) *httptest.ResponseRecorder
	secrets http.Handler
}

func (v vidigamiRig) versions(t *testing.T) (enabled []string) {
	t.Helper()
	rec := httptest.NewRecorder()
	v.secrets.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/"+vidigami.SecretName+"/versions", nil))
	var answer struct {
		Versions []struct{ Name, State string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	for _, v := range answer.Versions {
		if v.State == "ENABLED" {
			enabled = append(enabled, v.Name[strings.LastIndex(v.Name, "/")+1:])
		}
	}
	return enabled
}

func vidigamiServer(t *testing.T, s *Store, saved string, api func(next http.Handler) http.Handler) vidigamiRig {
	t.Helper()
	intercept.GoogleLogin(t.TempDir())
	secrets := intercept.SecretManager(vidigami.SecretName, `{"token": "`+saved+`"}`)
	intercept.Install(intercept.SecretManagerHost, secrets)
	sent, media := intercept.Vidigami()
	intercept.Install(vidigami.APIHost, api(sent))
	intercept.Install(vidigami.MediaHost, api(media))
	secret, err := vidigami.OpenSecret(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	mux, photos := http.NewServeMux(), http.NewServeMux()
	RegisterVidigami(mux, photos, s, testTokens, vidigami.New(intercept.SampleSchool, secret), vidigamiTestKey)
	return vidigamiRig{
		secrets: secrets,
		get: func(path, viewer string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			serveAs(mux, rec, httptest.NewRequest(http.MethodGet, path, nil), viewer)
			return rec
		},
		send: func(key, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(http.MethodPost, VidigamiTokenPath, strings.NewReader(body))
			r.Header.Set(VidigamiKeyHeader, key)
			rec := httptest.NewRecorder()
			photos.ServeHTTP(rec, r)
			return rec
		},
	}
}

func unchanged(next http.Handler) http.Handler { return next }

func listed(t *testing.T, rec *httptest.ResponseRecorder) []vidigami.Album {
	t.Helper()
	var out []vidigami.Album
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out == nil {
		t.Fatalf("the list answered %d %.80s", rec.Code, rec.Body)
	}
	return out
}

func listedSoon(t *testing.T, get func(path, viewer string) *httptest.ResponseRecorder) []vidigami.Album {
	t.Helper()
	for range 50 {
		if got := listed(t, get("/api/vidigami-albums", parentAddress)); len(got) > 0 {
			return got
		}
	}
	t.Fatal("no vidigami album was ever listed")
	return nil
}

func TestVidigamiNotSetUp(t *testing.T) {
	mux, photos := http.NewServeMux(), http.NewServeMux()
	RegisterVidigami(mux, photos, sample(t), testTokens, nil, "")
	for path, want := range map[string]int{
		"/api/vidigami-albums": 200, "/api/vidigami-posts": 200, "/api/vidigami-cover/a": 404,
		"/api/vidigami-photos/a": 404, "/api/vidigami-photo/a/b/small": 404, "/api/vidigami-video/a/b": 404,
	} {
		for range 2 {
			rec := httptest.NewRecorder()
			serveAs(mux, rec, httptest.NewRequest(http.MethodGet, path, nil), parentAddress)
			if rec.Code != want || want == 200 && strings.TrimSpace(rec.Body.String()) != "[]" {
				t.Errorf("%s answered %d %.80s, want %d", path, rec.Code, rec.Body, want)
			}
		}
	}
	rec := httptest.NewRecorder()
	photos.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, VidigamiTokenPath, strings.NewReader(`{"token": "x"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("a token sent before the setup answered %d, want 503", rec.Code)
	}
}

func TestVidigamiAlbums(t *testing.T) {
	s := sample(t)
	var covers atomic.Int32
	get := vidigamiServer(t, s, intercept.SampleVidigamiToken, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/0/0/square_small.jpg" {
				covers.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	}).get
	got := listedSoon(t, get)
	if len(got) != 10 || slices.ContainsFunc(got, func(a vidigami.Album) bool { return a.Name == "Staff Retreat" }) {
		t.Errorf("a parent is listed %+v", got)
	}
	want := vidigami.Album{ID: "sample-4", Name: "Harvest Fair: Pie Contest", Category: "Events", Start: "2026-11-14", Year: "2026 - 2027", URL: vidigami.Site + "sample/school/albums/sample-4", Cover: true}
	if got[0] != want {
		t.Errorf("the newest album is %+v", got[0])
	}
	if i := slices.IndexFunc(got, func(a vidigami.Album) bool { return a.ID == "sample-1" }); got[i].URL != vidigami.Site+"sample/school/pages/sample-1/" || got[i].Category != "Extra-Curriculars" || got[i].Start != "" {
		t.Errorf("a page is listed as %+v", got[i])
	}
	for range 2 {
		if rec := get("/api/vidigami-cover/sample-1", parentAddress); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
			t.Errorf("the cover answered %d %.80s", rec.Code, rec.Body)
		}
	}
	if got := covers.Load(); got != 1 {
		t.Errorf("vidigami was asked for the cover %d times, want 1", got)
	}
	for _, id := range []string{"sample-2", "sample-11", "unlisted"} {
		if rec := get("/api/vidigami-cover/"+id, parentAddress); rec.Code != http.StatusNotFound {
			t.Errorf("the cover of %s answered %d", id, rec.Code)
		}
	}
	if rec := get("/api/vidigami-photos/sample-11", parentAddress); rec.Code != http.StatusNotFound {
		t.Errorf("a private page's photos answered %d", rec.Code)
	}
	if rec := get("/api/vidigami-albums", "nobody@example.org"); rec.Code != http.StatusForbidden {
		t.Errorf("a stranger got %d", rec.Code)
	}

	apply(t, s, []Edit{{Set: parentID, Cells: map[string]any{"source": "guest"}}})
	if got := listed(t, get("/api/vidigami-albums", parentAddress)); len(got) != 0 {
		t.Errorf("a guest is listed %d albums", len(got))
	}
	if rec := get("/api/vidigami-cover/sample-1", parentAddress); rec.Code != http.StatusNotFound {
		t.Errorf("a guest asking for a cover got %d", rec.Code)
	}
}

func TestVidigamiFollowsPhotosAudience(t *testing.T) {
	s := sample(t)
	get := vidigamiServer(t, s, intercept.SampleVidigamiToken, unchanged).get
	listedSoon(t, get)
	var photos []vidigami.Photo
	if err := json.Unmarshal(get("/api/vidigami-photos/sample-1", parentAddress).Body.Bytes(), &photos); err != nil || len(photos) == 0 {
		t.Fatalf("an album opened with %d photos: %v", len(photos), err)
	}
	paths := []string{"/api/vidigami-albums", "/api/vidigami-posts", "/api/vidigami-cover/sample-1", "/api/vidigami-photos/sample-1", "/api/vidigami-photo/sample-1/" + photos[0].ID + "/small"}
	check := func(when string, want bool) {
		for _, path := range paths {
			rec := get(path, parentAddress)
			if got := rec.Code == http.StatusOK && strings.TrimSpace(rec.Body.String()) != "[]"; got != want {
				t.Errorf("%s: %s answered %d %.40q, want shown %t", when, path, rec.Code, rec.Body, want)
			}
			if rec := get(path, "nobody@example.org"); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s answered a stranger %d", when, path, rec.Code)
			}
			if rec := get(path, ""); rec.Code == http.StatusOK {
				t.Errorf("%s: %s answered someone signed out", when, path)
			}
		}
	}
	entry := s.Model().App("photos")["id"]
	if entry == "" {
		t.Fatal("the sample has no photos entry")
	}
	check("open to Everyone", true)
	apply(t, s, []Edit{{Set: entry, Cells: map[string]any{"visible_to": "grp00000020043"}}})
	check("in the app audience", true)
	apply(t, s, []Edit{{Set: entry, Cells: map[string]any{"visible_to": s.Model().slugGroup("super-admins")}}})
	check("outside the app audience", false)
	apply(t, s, []Edit{{Delete: entry}})
	check("without the Photos entry", false)
}

func TestAVidigamiTokenIsReceived(t *testing.T) {
	var saving atomic.Bool
	saving.Store(true)
	v := vidigamiServer(t, sample(t), "an-older-token-vidigami-refuses", unchanged)
	intercept.Install(intercept.SecretManagerHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !saving.Load() {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		v.secrets.ServeHTTP(w, r)
	}))
	good := `{"token": "` + intercept.SampleVidigamiToken + `"}`
	if got := listed(t, v.get("/api/vidigami-albums", parentAddress)); len(got) != 0 {
		t.Errorf("a refused token lists %d albums", len(got))
	}
	for _, c := range []struct {
		name, key, body string
		want            int
	}{
		{"no key", "", good, http.StatusUnauthorized},
		{"a wrong key", vidigamiTestKey + "x", good, http.StatusUnauthorized},
		{"no json", vidigamiTestKey, intercept.SampleVidigamiToken, http.StatusBadRequest},
		{"a short token", vidigamiTestKey, `{"token": "short"}`, http.StatusBadRequest},
		{"a line break in the token", vidigamiTestKey, `{"token": "a-token-with-a\nheader: inside-it"}`, http.StatusBadRequest},
		{"another path", vidigamiTestKey, `{"token": "` + intercept.SampleVidigamiToken + `", "path": "@elsewhere.example.com/"}`, http.StatusBadRequest},
		{"far too much", vidigamiTestKey, `{"token": "` + strings.Repeat("x", 1<<20) + `"}`, http.StatusBadRequest},
		{"a token vidigami refuses", vidigamiTestKey, `{"token": "a-token-nobody-gave-out"}`, http.StatusUnprocessableEntity},
	} {
		rec := v.send(c.key, c.body)
		if rec.Code != c.want {
			t.Errorf("%s answered %d, want %d", c.name, rec.Code, c.want)
		}
		if strings.Contains(rec.Body.String(), "nobody-gave-out") || strings.Contains(rec.Body.String(), intercept.SampleVidigamiToken) {
			t.Errorf("%s is answered with the token", c.name)
		}
	}
	saving.Store(false)
	if rec := v.send(vidigamiTestKey, good); rec.Code != http.StatusBadGateway {
		t.Errorf("a token that can't be saved answered %d", rec.Code)
	}
	if got := v.versions(t); !slices.Equal(got, []string{"1"}) {
		t.Errorf("before a good token the versions are %v", got)
	}
	saving.Store(true)
	if rec := v.send(vidigamiTestKey, good); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("a good token answered %d %.80s", rec.Code, rec.Body)
	}
	if got := v.versions(t); !slices.Equal(got, []string{"2"}) {
		t.Errorf("only the newest version should be left, not %v", got)
	}
	if got := listedSoon(t, v.get); len(got) != 10 {
		t.Errorf("the received token lists %d albums", len(got))
	}
}

func TestVidigamiPhotos(t *testing.T) {
	s := sample(t)
	var pictures atomic.Int32
	get := vidigamiServer(t, s, intercept.SampleVidigamiToken, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/512-512") {
				pictures.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	}).get
	listedSoon(t, get)
	rec := get("/api/vidigami-photos/sample-1", parentAddress)
	var photos []vidigami.Photo
	if err := json.Unmarshal(rec.Body.Bytes(), &photos); rec.Code != http.StatusOK || err != nil || len(photos) != 24 {
		t.Fatalf("a parent is given %d photos, %d %v", len(photos), rec.Code, err)
	}
	if photos[0].Width == 0 || photos[0].Taken == "" || photos[5].Kind != "video" || photos[5].Seconds == 0 {
		t.Errorf("the photos are %+v", photos[:6])
	}
	for size, side := range map[string]int{"thumb": 384, "small": 512, "medium": 1280, "large": 1600} {
		for range 2 {
			rec := get("/api/vidigami-photo/sample-1/photo-0/"+size, parentAddress)
			picture, err := jpeg.DecodeConfig(rec.Body)
			if rec.Code != http.StatusOK || err != nil || picture.Width != side {
				t.Errorf("the %s picture is %d wide, %d %v", size, picture.Width, rec.Code, err)
			}
			if cache := rec.Header().Get("Cache-Control"); !strings.HasPrefix(cache, "private") {
				t.Errorf("a picture may be kept: %q", cache)
			}
		}
	}
	if got := pictures.Load(); got != 2 {
		t.Errorf("vidigami was asked for a small picture %d times, want 2: to make it and to send it", got)
	}
	original := get("/api/vidigami-photo/sample-1/photo-0/original", parentAddress)
	if picture, err := jpeg.DecodeConfig(original.Body); original.Code != http.StatusOK || err != nil || picture.Width != 1600 || original.Header().Get("Content-Type") != "image/jpeg" || original.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("the original is %d wide, %d %v %v", picture.Width, original.Code, original.Header(), err)
	}
	for id, want := range map[string]string{"photo-0": "", "photo-1": "2026-10-05T15:55:01"} {
		rec := get("/api/vidigami-photo/sample-1/"+id+"/taken", parentAddress)
		var answer struct{ Taken string }
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); rec.Code != http.StatusOK || err != nil || answer.Taken != want {
			t.Errorf("%s was taken at %q, %d %v", id, answer.Taken, rec.Code, err)
		}
	}
	video := get("/api/vidigami-video/sample-1/photo-5", parentAddress)
	if video.Code != http.StatusOK || video.Header().Get("Content-Type") != "video/mp4" || video.Header().Get("Accept-Ranges") != "bytes" || video.Body.Len() == 0 {
		t.Errorf("the video answered %d %v", video.Code, video.Header())
	}
	paths := []string{"/api/vidigami-photos/sample-1", "/api/vidigami-photo/sample-1/photo-0/small", "/api/vidigami-photo/sample-1/photo-0/original", "/api/vidigami-photo/sample-1/photo-0/taken", "/api/vidigami-video/sample-1/photo-5"}
	for _, path := range []string{"/api/vidigami-photos/unlisted", "/api/vidigami-photo/sample-1/photo-900/small", "/api/vidigami-photo/sample-1/photo-0/huge", "/api/vidigami-photo/sample-1/photo-900/original", "/api/vidigami-photo/sample-1/photo-900/taken", "/api/vidigami-video/sample-1/photo-900"} {
		if rec := get(path, parentAddress); rec.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", path, rec.Code)
		}
	}
	for _, path := range paths {
		if rec := get(path, "nobody@example.org"); rec.Code != http.StatusForbidden {
			t.Errorf("a stranger asking for %s got %d", path, rec.Code)
		}
	}
	apply(t, s, []Edit{{Set: parentID, Cells: map[string]any{"source": "guest"}}})
	for _, path := range paths {
		if rec := get(path, parentAddress); rec.Code != http.StatusNotFound {
			t.Errorf("a guest asking for %s got %d", path, rec.Code)
		}
	}
}

func TestVidigamiPosts(t *testing.T) {
	s := sample(t)
	get := vidigamiServer(t, s, intercept.SampleVidigamiToken, unchanged).get
	listedSoon(t, get)
	read := func() []vidigami.Post {
		rec := get("/api/vidigami-posts", parentAddress)
		var posts []vidigami.Post
		if err := json.Unmarshal(rec.Body.Bytes(), &posts); rec.Code != http.StatusOK || err != nil || posts == nil {
			t.Fatalf("the posts answered %d %.80s", rec.Code, rec.Body)
		}
		return posts
	}
	posts := read()
	if len(posts) != 40 || posts[0].Album != "sample-1" || posts[7].Album != "sample-10" || posts[9].Album != "sample-4" || posts[0].By != "Rosalind Vega" || posts[0].Day == "" || posts[0].Items < len(posts[0].Photos) {
		t.Fatalf("a parent is given %+v", posts)
	}
	first := posts[0]
	if rec := get("/api/vidigami-photo/"+first.Album+"/"+first.Photos[0].ID+"/small", parentAddress); rec.Code != http.StatusOK {
		t.Errorf("a post's picture answered %d", rec.Code)
	}
	if rec := get("/api/vidigami-posts", "nobody@example.org"); rec.Code != http.StatusForbidden {
		t.Errorf("a stranger got %d", rec.Code)
	}
	apply(t, s, []Edit{{Set: parentID, Cells: map[string]any{"source": "guest"}}})
	if got := read(); len(got) != 0 {
		t.Errorf("a guest is given %d posts", len(got))
	}
}

func TestVidigamiInTrouble(t *testing.T) {
	s := sample(t)
	for name, answer := range map[string]http.HandlerFunc{
		"down":  func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusServiceUnavailable) },
		"empty": func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[{"data": {}}]`)) },
		"slow":  func(w http.ResponseWriter, r *http.Request) { time.Sleep(3 * time.Second) },
	} {
		get := vidigamiServer(t, s, intercept.SampleVidigamiToken, func(http.Handler) http.Handler { return answer }).get
		started := time.Now()
		if got := listed(t, get("/api/vidigami-albums", parentAddress)); len(got) != 0 {
			t.Errorf("%s listed %+v", name, got)
		}
		if took := time.Since(started); took > 2*time.Second {
			t.Errorf("%s kept the page waiting %s", name, took)
		}
	}
}

func TestVidigamiAlbumsOutliveATrouble(t *testing.T) {
	var down atomic.Bool
	albums := newVidigamiListing(func(context.Context) (vidigami.Listing, error) {
		if down.Load() {
			return vidigami.Listing{}, errors.New("down")
		}
		return vidigami.Listing{Albums: []vidigami.Album{{ID: "a"}}}, nil
	})
	if got := albums.at(t.Context()).Albums; len(got) != 1 {
		t.Fatalf("the first read gave %d albums", len(got))
	}
	down.Store(true)
	albums.refreshNow()
	for {
		albums.mu.Lock()
		busy, next := albums.busy, albums.next
		albums.mu.Unlock()
		if !busy {
			if wait := time.Until(next); wait <= 0 || wait > vidigamiMissed {
				t.Errorf("a failed read is tried again in %s", wait)
			}
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got := albums.at(t.Context()).Albums; len(got) != 1 {
		t.Errorf("with vidigami down %d albums are left", len(got))
	}
}
