package db

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/logging"
	"heliosian/internal/parallel"
	"heliosian/internal/serve"
	"heliosian/internal/vidigami"
)

const (
	vidigamiTimeout   = 20 * time.Second
	vidigamiReading   = 2 * time.Minute
	vidigamiFresh     = time.Hour
	vidigamiMissed    = time.Minute
	vidigamiFirstWait = 500 * time.Millisecond

	vidigamiSmallAtOnce = 24

	VidigamiTokenPath = "/hooks/vidigami-token"
	VidigamiKeyHeader = "X-Vidigami-Key"
	vidigamiTokenMax  = 16 << 10
	vidigamiKeyMin    = 32
)

func coverIDs(albums []vidigami.Album) []string {
	ids := []string{}
	for _, a := range albums {
		if a.Cover {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

type vidigamiListing struct {
	from  func(ctx context.Context) (vidigami.Listing, error)
	mu    sync.Mutex
	held  *vidigami.Listing
	next  time.Time
	busy  bool
	again bool
	first chan struct{}
}

func newVidigamiListing(from func(ctx context.Context) (vidigami.Listing, error)) *vidigamiListing {
	return &vidigamiListing{from: from, first: make(chan struct{})}
}

func (v *vidigamiListing) refresh() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.busy || time.Now().Before(v.next) {
		return
	}
	v.busy = true
	go v.read()
}

func (v *vidigamiListing) refreshNow() {
	v.mu.Lock()
	v.next, v.again = time.Time{}, v.busy
	v.mu.Unlock()
	v.refresh()
}

func (v *vidigamiListing) read() {
	listing, err := parallel.Read(func() (vidigami.Listing, error) {
		ctx, cancel := context.WithTimeout(context.Background(), vidigamiReading)
		defer cancel()
		return v.from(ctx)
	})
	v.mu.Lock()
	defer v.mu.Unlock()
	if err != nil {
		slog.Error("read vidigami", "error", err)
		v.next = time.Now().Add(vidigamiMissed)
	} else {
		v.next = time.Now().Add(vidigamiFresh)
		if v.held == nil {
			close(v.first)
		}
		v.held = &listing
	}
	v.busy = v.again
	if v.again {
		v.again = false
		go v.read()
	}
}

func (v *vidigamiListing) now() vidigami.Listing {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.held == nil {
		return vidigami.Listing{}
	}
	return *v.held
}

func (v *vidigamiListing) at(ctx context.Context) vidigami.Listing {
	v.refresh()
	v.mu.Lock()
	waits := v.held == nil && v.busy
	v.mu.Unlock()
	if waits {
		select {
		case <-ctx.Done():
		case <-v.first:
		case <-time.After(vidigamiFirstWait):
		}
	}
	return v.now()
}

func (m *Model) seesVidigami(viewer string) bool {
	person, ok := m.Table("PERSON").Get(viewer)
	return ok && person["source"] != "guest" && slices.Contains(m.membersOf(m.App("photos")["visible_to"]), viewer)
}

func vidigamiPictures(client *vidigami.Client, size string, atOnce int) *albumCovers {
	pictures := newAlbumCovers(func(ctx context.Context, key string) ([]byte, error) {
		album, photo, _ := strings.Cut(key, "\n")
		return client.Picture(ctx, album, photo, size)
	}, vidigami.ErrMissing, atOnce)
	pictures.cache = "private, max-age=86400"
	return pictures
}

func writeFile(w http.ResponseWriter, res *http.Response, kind string) {
	defer res.Body.Close()
	h := w.Header()
	for _, name := range []string{"Accept-Ranges", "Content-Length", "Content-Range"} {
		if value := res.Header.Get(name); value != "" {
			h.Set(name, value)
		}
	}
	h.Set("Cache-Control", "private, no-store")
	h.Add("Content-Security-Policy", "sandbox")
	h.Set("Content-Type", kind)
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

func receiveVidigamiToken(client *vidigami.Client, key string, received func()) http.HandlerFunc {
	want := sha256.Sum256([]byte(key))
	return func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get(VidigamiKeyHeader)))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			http.Error(w, "the key is missing or wrong", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, vidigamiTokenMax))
		if err != nil {
			http.Error(w, "the token could not be read", http.StatusBadRequest)
			return
		}
		token, err := vidigami.ParseToken(body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), vidigamiTimeout)
		defer cancel()
		err = client.Receive(ctx, token)
		if errors.Is(err, vidigami.ErrTokenRefused) {
			slog.Warn("a vidigami token was sent that vidigami refuses")
			http.Error(w, err.Error()+", so the one from before stays", http.StatusUnprocessableEntity)
			return
		}
		if err != nil {
			slog.Error("receive a vidigami token", "error", err)
			http.Error(w, "the token could not be checked or saved; send it again", http.StatusBadGateway)
			return
		}
		slog.Info("received a vidigami token")
		received()
		w.WriteHeader(http.StatusNoContent)
	}
}

func RegisterVidigami(mux, photosApp *http.ServeMux, s *Store, tokens auth.Tokens, client *vidigami.Client, key string) {
	if (client == nil) != (key == "") {
		logging.Fatal("the vidigami school and the key for sending tokens are set together or not at all")
	}
	if client != nil && len(key) < vidigamiKeyMin {
		logging.Fatal("the key for sending vidigami tokens is too short", "least", vidigamiKeyMin)
	}
	covers := newAlbumCovers(client.Cover, vidigami.ErrMissing, albumCoversAtOnce)
	listing := newVidigamiListing(func(ctx context.Context) (vidigami.Listing, error) {
		if client == nil {
			return vidigami.Listing{}, nil
		}
		read, err := client.Read(ctx)
		if err == nil {
			covers.warm(coverIDs(read.Albums))
		}
		return read, err
	})
	pictures := map[string]*albumCovers{
		"thumb":  vidigamiPictures(client, "thumb", vidigamiSmallAtOnce),
		"small":  vidigamiPictures(client, "small", vidigamiSmallAtOnce),
		"medium": vidigamiPictures(client, "medium", albumCoversAtOnce),
		"large":  vidigamiPictures(client, "large", albumCoversAtOnce),
	}
	listing.refresh()
	receive := func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "vidigami is not set up here yet", http.StatusServiceUnavailable)
	}
	if client != nil {
		receive = receiveVidigamiToken(client, key, listing.refreshNow)
	}
	photosApp.HandleFunc("POST "+VidigamiTokenPath, receive)
	mux.HandleFunc("GET /api/vidigami-albums", func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		out := []vidigami.Album{}
		if m.seesVidigami(env.Viewer) {
			out = append(out, listing.at(r.Context()).Albums...)
		}
		w.Header().Set("Cache-Control", "private, no-store")
		serve.Write(w, r, http.StatusOK, out)
	})
	mux.HandleFunc("GET /api/vidigami-posts", func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		out := []vidigami.Post{}
		if m.seesVidigami(env.Viewer) {
			out = append(out, listing.at(r.Context()).Posts...)
		}
		w.Header().Set("Cache-Control", "private, no-store")
		serve.Write(w, r, http.StatusOK, out)
	})
	mux.HandleFunc("GET /api/vidigami-cover/{id}", func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		id := r.PathValue("id")
		if !m.seesVidigami(env.Viewer) || !slices.ContainsFunc(listing.now().Albums, func(a vidigami.Album) bool { return a.ID == id && a.Cover }) {
			serve.Error(w, r, access.Missing("no vidigami cover %s", id))
			return
		}
		covers.serve(w, r, id)
	})
	photos := func(path string, answer func(w http.ResponseWriter, r *http.Request, album string) error) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			m := s.Model()
			env, _, ok := caller(w, r, m, tokens)
			if !ok {
				return
			}
			id := r.PathValue("id")
			err := vidigami.ErrMissing
			if m.seesVidigami(env.Viewer) && slices.ContainsFunc(listing.at(r.Context()).Albums, func(a vidigami.Album) bool { return a.ID == id }) {
				err = answer(w, r, id)
			}
			if errors.Is(err, vidigami.ErrMissing) {
				err = access.Missing("no such vidigami album or photo")
			}
			if err != nil {
				serve.Error(w, r, err)
			}
		})
	}
	photos("/api/vidigami-photos/{id}", func(w http.ResponseWriter, r *http.Request, album string) error {
		ctx, cancel := context.WithTimeout(r.Context(), vidigamiTimeout)
		defer cancel()
		list, err := client.Photos(ctx, album)
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "private, no-store")
		serve.Write(w, r, http.StatusOK, append([]vidigami.Photo{}, list...))
		return nil
	})
	photos("/api/vidigami-photo/{id}/{photo}/{size}", func(w http.ResponseWriter, r *http.Request, album string) error {
		sized, ok := pictures[r.PathValue("size")]
		if !ok {
			return vidigami.ErrMissing
		}
		sized.serve(w, r, album+"\n"+r.PathValue("photo"))
		return nil
	})
	photos("/api/vidigami-photo/{id}/{photo}/taken", func(w http.ResponseWriter, r *http.Request, album string) error {
		ctx, cancel := context.WithTimeout(r.Context(), vidigamiTimeout)
		defer cancel()
		taken, err := client.Taken(ctx, album, r.PathValue("photo"))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		serve.Write(w, r, http.StatusOK, map[string]string{"taken": taken})
		return nil
	})
	photos("/api/vidigami-photo/{id}/{photo}/original", func(w http.ResponseWriter, r *http.Request, album string) error {
		res, err := client.Original(r.Context(), album, r.PathValue("photo"))
		if err != nil {
			return err
		}
		kind := res.Header.Get("Content-Type")
		if !strings.HasPrefix(kind, "image/") {
			res.Body.Close()
			return fmt.Errorf("vidigami: an original photo came as %q", kind)
		}
		writeFile(w, res, kind)
		return nil
	})
	photos("/api/vidigami-video/{id}/{photo}", func(w http.ResponseWriter, r *http.Request, album string) error {
		res, err := client.Video(r.Context(), album, r.PathValue("photo"), r.Header.Get("Range"))
		if err != nil {
			return err
		}
		writeFile(w, res, "video/mp4")
		return nil
	})
}
