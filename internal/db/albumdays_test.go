package db

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"heliosian/internal/googlephotos"
	"heliosian/internal/intercept"
)

func TestAlbumDaysComeFromTheSharedPages(t *testing.T) {
	s := sample(t)
	share := http.NewServeMux()
	share.HandleFunc("GET /{id}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+googlephotos.AlbumHost+"/share/x", http.StatusFound)
	})
	pages := http.NewServeMux()
	pages.HandleFunc("GET /share/x", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><meta property="og:title" content="Picnic · Sep 10 – Dec 12, 2025 📸">`)
	})
	intercept.Install(googlephotos.ShareHost, share)
	intercept.Install(googlephotos.AlbumHost, pages)
	for _, id := range []string{picnicAlbum, staffAlbum} {
		apply(t, s, []Edit{{Set: id, Cells: map[string]any{"url": "https://photos.app.goo.gl/x", "start": "", "timing": "2025 - 2026"}}})
	}
	mux := http.NewServeMux()
	RegisterAlbumDays(mux, s, testTokens)
	get := func(viewer string) (int, map[string]string) {
		rec := httptest.NewRecorder()
		serveAs(mux, rec, httptest.NewRequest(http.MethodGet, "/api/album-days", nil), viewer)
		days := map[string]string{}
		json.Unmarshal(rec.Body.Bytes(), &days)
		return rec.Code, days
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, days := get(parentAddress)
		if code != http.StatusOK {
			t.Fatalf("a parent got %d", code)
		}
		if days[picnicAlbum] != "" || time.Now().After(deadline) {
			if days[picnicAlbum] != "2025-12-12" {
				t.Errorf("the picnic is on %q", days[picnicAlbum])
			}
			if days[staffAlbum] != "" {
				t.Error("a parent is told the day of an album for staff")
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if code, _ := get("nobody@example.org"); code != http.StatusForbidden {
		t.Errorf("a stranger got %d", code)
	}
}
