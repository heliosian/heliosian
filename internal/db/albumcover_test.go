package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"heliosian/internal/googlephotos"
	"heliosian/internal/intercept"
)

func TestCoversNobodyWaitsForAreNotRead(t *testing.T) {
	gone := errors.New("gone")
	busy, release := make(chan struct{}), make(chan struct{})
	var passed atomic.Int32
	covers := newAlbumCovers(func(ctx context.Context, key string) ([]byte, error) {
		if key == "first" {
			close(busy)
			<-release
		}
		if key == "passed" {
			passed.Add(1)
		}
		return nil, gone
	}, gone, 1)
	first := covers.read("first")
	<-busy
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := covers.at(ctx, "passed"); !errors.Is(err, context.Canceled) {
		t.Errorf("a viewer who left got %v", err)
	}
	wanted := covers.read("wanted")
	close(release)
	<-first.done
	<-wanted.done
	if got := passed.Load(); got != 0 {
		t.Errorf("a cover nobody waits for was read %d times", got)
	}
}

func TestAlbumCoverComesFromTheSharedPage(t *testing.T) {
	s := sample(t)
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	share := http.NewServeMux()
	share.HandleFunc("GET /{id}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("id") {
		case "away":
			http.Redirect(w, r, "https://"+googlephotos.PictureHost+"/share/x", http.StatusFound)
		case "gone":
			http.NotFound(w, r)
		default:
			http.Redirect(w, r, "https://"+googlephotos.AlbumHost+"/share/"+r.PathValue("id")+"?key=k", http.StatusFound)
		}
	})
	pages := http.NewServeMux()
	pages.HandleFunc("GET /share/{id}", func(w http.ResponseWriter, r *http.Request) {
		at := map[string]string{"fair": "https://" + googlephotos.PictureHost + "/pw/a=b/one=w600-h315-p-k", "elsewhere": "https://example.org/one.jpg", "words": "https://" + googlephotos.PictureHost + "/words"}[r.PathValue("id")]
		if at != "" {
			fmt.Fprintf(w, `<html><meta property="og:image" content="%s">`, at)
		}
	})
	var reads atomic.Int32
	pictures := http.NewServeMux()
	pictures.HandleFunc("GET /pw/a=b/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") != "one=w400-h400-c-rw" {
			http.Error(w, "size", http.StatusBadRequest)
			return
		}
		reads.Add(1)
		w.Write(picture.Bytes())
	})
	pictures.HandleFunc("GET /{name}", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "no picture") })
	intercept.Install(googlephotos.ShareHost, share)
	intercept.Install(googlephotos.AlbumHost, pages)
	intercept.Install(googlephotos.PictureHost, pictures)
	mux := http.NewServeMux()
	RegisterAlbumCover(mux, s, testTokens)
	get := func(id, viewer string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		serveAs(mux, rec, httptest.NewRequest(http.MethodGet, "/api/album-cover/"+id+"/400", nil), viewer)
		return rec
	}
	link := func(id, address string) {
		apply(t, s, []Edit{{Set: id, Cells: map[string]any{"url": address}}})
	}
	for _, address := range []string{"https://photos.app.goo.gl/fair", "https://photos.google.com/share/fair?key=k"} {
		link(picnicAlbum, address)
		before := reads.Load()
		var all sync.WaitGroup
		for range 5 {
			all.Go(func() {
				rec := get(picnicAlbum, parentAddress)
				if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(rec.Body.Bytes(), picture.Bytes()) {
					t.Errorf("%s answered %d %.80s", address, rec.Code, rec.Body)
				}
			})
		}
		all.Wait()
		if got := reads.Load() - before; got != 1 {
			t.Errorf("%s was read from Google %d times for five viewers", address, got)
		}
	}
	for _, address := range []string{
		"https://photos.app.goo.gl/gone",
		"https://photos.app.goo.gl/away",
		"https://photos.app.goo.gl/bare",
		"https://photos.app.goo.gl/elsewhere",
		"https://photos.app.goo.gl/words",
		"https://photos.google.com/album/fair",
		"https://photos.app.goo.gl.example.org/x",
		"https://photos.app.goo.gl@example.org/xy",
	} {
		link(picnicAlbum, address)
		if rec := get(picnicAlbum, parentAddress); rec.Code != http.StatusNotFound {
			t.Errorf("%s answered %d %s", address, rec.Code, rec.Body)
		}
	}
	link(picnicAlbum, "https://photos.app.goo.gl/fair")
	etag := get(picnicAlbum, parentAddress).Header().Get("ETag")
	again := httptest.NewRequest(http.MethodGet, "/api/album-cover/"+picnicAlbum+"/400", nil)
	again.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	serveAs(mux, rec, again, parentAddress)
	if etag == "" || rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("a cover the browser has answered %d with %d bytes", rec.Code, rec.Body.Len())
	}
	rec = httptest.NewRecorder()
	serveAs(mux, rec, httptest.NewRequest(http.MethodGet, "/api/album-cover/"+picnicAlbum+"/5000", nil), parentAddress)
	if rec.Code != http.StatusNotFound {
		t.Errorf("a size that isn't offered answered %d", rec.Code)
	}
	link(staffAlbum, "https://photos.app.goo.gl/fair")
	for _, id := range []string{staffAlbum, "grp00000000004", "per00000000003", "nothing"} {
		if rec := get(id, parentAddress); rec.Code != http.StatusNotFound {
			t.Errorf("a parent asking for the cover of %s got %d", id, rec.Code)
		}
	}
	apply(t, s, []Edit{{Set: "app00000000013", Cells: map[string]any{"visible_to": "grp00000020043"}}})
	if rec := get(picnicAlbum, superAdmin); rec.Code != http.StatusNotFound {
		t.Errorf("a super admin outside the Photos audience asking for a Google cover got %d", rec.Code)
	}
}
