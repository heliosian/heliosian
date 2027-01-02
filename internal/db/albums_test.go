package db

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

const (
	eventAlbums   = "grp00000009190"
	picnicAlbum   = "grp00000009200"
	staffAlbum    = "grp00000009211"
	picnicCover   = "pho00000020140"
	parentAddress = "daniel.reyes@example.org"
	parentID      = "per00000020023"
	photosAdmin   = "rowan.ashdown@example.org"
)

func albumBatch(t *testing.T, s *Store, as, batch string) int {
	t.Helper()
	return send(t, s, http.MethodPost, "application/json", as, `{"batch": [`+batch+`]}`).Code
}

func newAlbum(by, more string) string {
	return `{"insert": "GROUP", "row": {"kind": "album", "name": "Book Fair", "status": "open", "url": "https://photos.app.goo.gl/SampleBookFair", "start": "2026-11-05",
		"posting": "none", "replying": "none", "added_by": "` + by + `", "parent": "` + eventAlbums + `", "visible_to": "grp00000000004"` + more + `}}`
}

func TestAnyoneAddsAnAlbumForEveryone(t *testing.T) {
	s := sample(t)
	if code := albumBatch(t, s, parentAddress, newAlbum(parentID, "")); code != http.StatusOK {
		t.Fatalf("a parent adding an album got %d", code)
	}
	if got := as(t, s, student, `(from GROUP (where (= name "Book Fair") (= kind "album")))`); len(got) != 1 {
		t.Fatalf("a student sees %d of the parent's album", len(got))
	}
	for what, row := range map[string]string{
		"in someone else's name":  newAlbum(parent, ""),
		"for staff alone":         newAlbum(parentID, `, "visible_to": "grp00000000003"`),
		"as a category":           newAlbum(parentID, `, "url": "", "parent": ""`),
		"outside any category":    newAlbum(parentID, `, "parent": ""`),
		"under another album":     newAlbum(parentID, `, "parent": "`+picnicAlbum+`"`),
		"under a group":           newAlbum(parentID, `, "parent": "grp00000000005"`),
		"with a managers' group":  newAlbum(parentID, `, "managed_by": "grp00000000005"`),
		"with an address of ours": newAlbum(parentID, `, "slug": "book-fair"`),
	} {
		if code := albumBatch(t, s, parentAddress, row); code != http.StatusForbidden {
			t.Errorf("a parent adding an album %s got %d", what, code)
		}
	}
}

func TestAnAlbumIsKeptByWhoeverAddedItAndPhotosAdmins(t *testing.T) {
	s := sample(t)
	mine := apply(t, s, []Edit{{Insert: "GROUP", Row: map[string]any{"kind": "album", "name": "Mine", "status": "open", "url": "https://photos.app.goo.gl/SampleMine", "timing": "2026 - 2027", "posting": "none", "replying": "none", "added_by": parentID, "parent": eventAlbums, "visible_to": "grp00000000004"}}})[0]
	for _, batch := range []string{
		`{"set": "` + picnicAlbum + `", "cells": {"name": "Mine now"}}`,
		`{"set": "` + picnicAlbum + `", "cells": {"url": "https://photos.app.goo.gl/SampleOther"}}`,
		`{"delete": "` + picnicCover + `"}`,
		`{"delete": "` + picnicCover + `"}, {"delete": "` + picnicAlbum + `"}`,
		`{"set": "` + eventAlbums + `", "cells": {"name": "Parties"}}`,
		`{"set": "` + mine + `", "cells": {"visible_to": "grp00000000003"}}`,
		`{"set": "` + mine + `", "cells": {"url": ""}}`,
		`{"set": "` + mine + `", "cells": {"added_by": "` + parent + `"}}`,
	} {
		if code := albumBatch(t, s, parentAddress, batch); code != http.StatusForbidden {
			t.Errorf("a parent sending %s got %d", batch, code)
		}
	}
	for _, batch := range []string{
		`{"set": "` + mine + `", "cells": {"name": "Ours", "start": "2026-11-05", "timing": "", "parent": "grp00000009191"}}`,
		`{"delete": "` + mine + `"}`,
	} {
		if code := albumBatch(t, s, parentAddress, batch); code != http.StatusOK {
			t.Errorf("whoever added the album sending %s got %d", batch, code)
		}
	}
	for _, batch := range []string{
		newAlbum(parent, `, "visible_to": "grp00000000003"`),
		`{"insert": "GROUP", "row": {"kind": "album", "name": "Sports", "status": "open", "visible_to": "grp00000000004", "posting": "none", "replying": "none"}}`,
		`{"set": "` + staffAlbum + `", "cells": {"visible_to": "grp00000000004"}}`,
		`{"delete": "` + picnicCover + `"}, {"delete": "` + picnicAlbum + `"}`,
	} {
		if code := albumBatch(t, s, photosAdmin, batch); code != http.StatusOK {
			t.Errorf("a photos admin sending %s got %d", batch, code)
		}
	}
	if code := albumBatch(t, s, photosAdmin, `{"set": "grp00000000005", "cells": {"name": "Mine"}}`); code != http.StatusForbidden {
		t.Errorf("a photos admin renaming a group that is no album got %d", code)
	}
}

func TestAnAlbumAndItsCoverShowOnlyToItsAudience(t *testing.T) {
	s := sample(t)
	cover := apply(t, s, []Edit{{Insert: "PHOTO", Row: map[string]any{"group": staffAlbum, "order": "i", "original": "cnt00000030090"}}})[0]
	for viewer, want := range map[string]int{student: 0, parentID: 0, staff: 1} {
		if got := as(t, s, viewer, `(from GROUP (where (= id "`+staffAlbum+`")))`); len(got) != want {
			t.Errorf("%s sees %d of the staff album, want %d", viewer, len(got), want)
		}
		if got := as(t, s, viewer, `(from PHOTO (where (= id "`+cover+`")))`); len(got) != want {
			t.Errorf("%s sees %d of its cover, want %d", viewer, len(got), want)
		}
	}
}

func TestPhotosAppAudienceBoundsLinkedAlbums(t *testing.T) {
	s := sample(t)
	const (
		photosApp = "app00000000013"
		beta      = "grp00000020043"
		everyone  = "grp00000000004"
		outsider  = "imogen.achterberg@example.org"
		cover     = picnicCover + "/thumbnail"
		albums    = `(from GROUP (where (in name "Book Fair" "Fall Picnic") (= kind "album")))`
	)
	apply(t, s, []Edit{
		{Set: photosApp, Cells: map[string]any{"visible_to": beta}},
		{Set: picnicCover, Cells: map[string]any{"thumbnail": "cnt00000030090"}},
	})
	if code := albumBatch(t, s, parentAddress, newAlbum(parentID, "")); code != http.StatusOK {
		t.Fatalf("a beta member adding an Everyone album got %d", code)
	}
	if code := albumBatch(t, s, photosAdmin, newAlbum(parent, "")); code != http.StatusForbidden {
		t.Errorf("a Photos admin outside beta adding an album got %d", code)
	}

	photos := RequirePhotos(s, testTokens, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for viewer, want := range map[string]int{parentAddress: http.StatusNoContent, photosAdmin: http.StatusForbidden, superAdmin: http.StatusForbidden} {
		rec := httptest.NewRecorder()
		serveAs(photos, rec, httptest.NewRequest(http.MethodGet, "/explore", nil), viewer)
		if rec.Code != want {
			t.Errorf("%s visiting Photos got %d, want %d", viewer, rec.Code, want)
		}
	}

	pics := NewPictures(s, sampleBucket(t))
	if got := fetchBlob(t, s, pics, parentAddress, cover, ""); got.Code != http.StatusOK {
		t.Errorf("a beta member fetching the picnic cover got %d", got.Code)
	}
	checkOutside := func(want int) {
		code, out, _ := ask(t, s, "text/plain", outsider, albums)
		if code != http.StatusOK || len(out.Result) != want || slices.Contains(out.Result, picnicAlbum) {
			t.Errorf("an outsider got %d and albums %v, want %d albums without the restricted picnic", code, out.Result, want)
		}
		if got := fetchBlob(t, s, pics, outsider, cover, ""); got.Code != http.StatusNotFound {
			t.Errorf("an outsider fetching the picnic cover got %d", got.Code)
		}
	}
	checkOutside(0)
	apply(t, s, []Edit{
		{Set: picnicAlbum, Cells: map[string]any{"visible_to": beta}},
		{Set: photosApp, Cells: map[string]any{"visible_to": everyone}},
	})
	checkOutside(1)
}
