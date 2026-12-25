package db

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"heliosian/internal/blob"
)

func TestAPersonsPictureIsMadeWhileRequestsRun(t *testing.T) {
	for _, c := range []struct {
		name, as string
		prompt   bool
	}{{"person", superAdmin, true}, {"import", importing, false}} {
		t.Run(c.name, func(t *testing.T) {
			s := sample(t)
			pics := NewPictures(s, blob.NewMemoryBucket())
			rec := addPhoto(t, s, pics, c.as, staff, pngOf(t, 5))
			if rec.Code != http.StatusOK {
				t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
			}
			var stored stored
			if err := json.Unmarshal(rec.Body.Bytes(), &stored); err != nil {
				t.Fatal(err)
			}
			release := s.Work.Foreground()
			defer release()
			go pics.run()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			start := time.Now()
			err := pics.wait(ctx, stored.Result[0], func(m *Model) (bool, bool) { return m.pictureMade(setupEnv, stored.Result[0], "image") })
			t.Logf("waited %s: %v", time.Since(start).Round(time.Millisecond), err)
			if c.prompt && err != nil {
				t.Fatalf("a person's picture waited on another request: %v", err)
			}
			if !c.prompt && err == nil {
				t.Fatal("an import's picture ran ahead of a request")
			}
		})
	}
}

func TestASearchsPicturesAreKeptWhileRequestsRun(t *testing.T) {
	s := sample(t)
	st := NewStock(s, blob.NewMemoryBucket())
	release := s.Work.Foreground()
	defer release()
	ids := st.Remember([]StockHit{{Source: "Pexels", SourceID: "42", PreviewURL: "https://example.org/thumb", URL: "https://example.org/full"}})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	err := st.wait(ctx, ids[0])
	t.Logf("waited %s: %v", time.Since(start).Round(time.Millisecond), err)
	if err != nil {
		t.Fatalf("a search's pictures waited on another request: %v", err)
	}
}

func TestAPersonsPictureIsMadeWhileAnImportWaits(t *testing.T) {
	s := sample(t)
	pics := NewPictures(s, blob.NewMemoryBucket())
	waiting := addPhoto(t, s, pics, importing, staff, pngOf(t, 5))
	if waiting.Code != http.StatusOK {
		t.Fatalf("import: %d %s", waiting.Code, waiting.Body.String())
	}
	release := s.Work.Foreground()
	defer release()
	go pics.run()
	deadline := time.Now().Add(time.Second)
	for {
		pics.mu.Lock()
		taken := len(pics.pending) == 0
		pics.mu.Unlock()
		if taken {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the worker never took the import")
		}
		time.Sleep(time.Millisecond)
	}
	rec := addPhoto(t, s, pics, superAdmin, staff, pngOf(t, 6))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var stored stored
	if err := json.Unmarshal(rec.Body.Bytes(), &stored); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	err := pics.wait(ctx, stored.Result[0], func(m *Model) (bool, bool) { return m.pictureMade(setupEnv, stored.Result[0], "image") })
	t.Logf("waited %s: %v", time.Since(start).Round(time.Millisecond), err)
	if err != nil {
		t.Fatalf("a person's picture waited behind an import: %v", err)
	}
}
