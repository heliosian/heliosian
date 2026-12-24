package db

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"heliosian/internal/access"
)

const madeRefusal = "only the server writes"

func TestAMemberCannotPublishAPageAsAThemePicture(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	kept, err := keepBytes(context.Background(), s.Model(), pics.bucket, "text/html; charset=utf-8", []byte("<h1>Sign in to Heliosian</h1>"))
	if err != nil {
		t.Fatal(err)
	}
	ids := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "page", Row: kept.insert().Row},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "file", "content": "@page"}},
	})
	written, err := Write(context.Background(), s, access.Actor{Email: rowan}, Env{Viewer: parent, Now: testNow}, Batch{Batch: []Edit{
		{Insert: "THEME", As: "theme", Row: map[string]any{"key": "mine", "name": "Mine", "design": "{}", "added_by": parent}},
		{Insert: "THEME_PICTURE", Row: map[string]any{"theme": "@theme", "name": "card.png", "original": ids[0], "picture": ids[0]}},
	}})
	if err == nil {
		mux := http.NewServeMux()
		NewInvitationArt(pics).RegisterThemes(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, themePictureRoute+written[1], nil))
		t.Fatalf("anyone reads it at %s%s: %d %s %q", themePictureRoute, written[1], rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	if !strings.Contains(err.Error(), madeRefusal) {
		t.Fatal(err)
	}
}

func TestStoredBytesAreServedSandboxed(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	kept, err := keepBytes(context.Background(), s.Model(), pics.bucket, "image/png", pngOf(t, 5))
	if err != nil {
		t.Fatal(err)
	}
	picture := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "picture", Row: kept.insert().Row},
		{Insert: "THEME", As: "theme", Row: map[string]any{"key": "mine", "name": "Mine", "design": "{}", "added_by": parent}},
		{Insert: "THEME_PICTURE", Row: map[string]any{"theme": "@theme", "name": "card.png", "original": "@picture", "picture": "@picture"}},
	})[2]
	mux := http.NewServeMux()
	NewInvitationArt(pics).RegisterThemes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, themePictureRoute+picture, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pngOf(t, 5)) {
		t.Fatalf("the picture: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != "sandbox" {
		t.Fatalf("its content security policy is %q", got)
	}
}

func TestOnlyTheServerWritesWhatItMakes(t *testing.T) {
	s := sample(t)
	made := map[string]bool{}
	for _, table := range Tables {
		for _, c := range table.Columns {
			if !c.Made {
				continue
			}
			made[table.Name+"."+c.Name] = true
			err := s.Model().Authorize(Env{Viewer: parent, Now: testNow}, Change{Table: table.Name, New: map[string]string{c.Name: "anything"}})
			if err == nil || !strings.Contains(err.Error(), madeRefusal) {
				t.Errorf("a member writing %s.%s: %v", table.Name, c.Name, err)
			}
		}
	}
	for _, c := range madeColumns {
		if !made[c.table+"."+c.made] {
			t.Errorf("%s.%s is made by the server and not declared so", c.table, c.made)
		}
	}
	for _, c := range append([]string{"ready"}, photoOutputs...) {
		if !made["PHOTO."+c] {
			t.Errorf("PHOTO.%s is made by the server and not declared so", c)
		}
	}
}
