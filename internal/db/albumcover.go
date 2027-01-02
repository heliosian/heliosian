package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/googlephotos"
	"heliosian/internal/lru"
	"heliosian/internal/parallel"
	"heliosian/internal/serve"
)

const (
	albumCoverTimeout = 20 * time.Second
	albumCoverFresh   = 30 * time.Minute
	albumCoverMissed  = 2 * time.Minute
	albumCoversKept   = 64 << 20
	albumCoversAtOnce = 8
	albumCoversCached = "private, max-age=1800, stale-while-revalidate=86400"
)

var albumCoverSides = map[string]int{"256": 256, "400": 400, "600": 600, "1000": 1000}

type albumCover struct {
	kind  string
	etag  string
	image []byte
	read  time.Time
}

func (c albumCover) stale() bool {
	if c.kind == "" {
		return time.Since(c.read) > albumCoverMissed
	}
	return time.Since(c.read) > albumCoverFresh
}

type albumCoverRead struct {
	done    chan struct{}
	waiting int
	cover   albumCover
	err     error
}

type albumCovers struct {
	from    func(ctx context.Context, key string) ([]byte, error)
	missing error
	cache   string
	held    *lru.Cache[string, albumCover]
	slots   chan struct{}
	mu      sync.Mutex
	reading map[string]*albumCoverRead
}

func newAlbumCovers(from func(ctx context.Context, key string) ([]byte, error), missing error, atOnce int) *albumCovers {
	return &albumCovers{
		from:    from,
		missing: missing,
		cache:   albumCoversCached,
		held:    lru.New[string](albumCoversKept, func(c albumCover) int { return 1024 + len(c.image) }),
		slots:   make(chan struct{}, atOnce),
		reading: map[string]*albumCoverRead{},
	}
}

func (a *albumCovers) fetch(key string) (albumCover, error) {
	ctx, cancel := context.WithTimeout(context.Background(), albumCoverTimeout)
	defer cancel()
	image, err := a.from(ctx, key)
	if errors.Is(err, a.missing) {
		return albumCover{read: time.Now()}, nil
	}
	if err != nil {
		return albumCover{}, err
	}
	kind := http.DetectContentType(image)
	if !strings.HasPrefix(kind, "image/") {
		return albumCover{read: time.Now()}, nil
	}
	sum := sha256.Sum256(image)
	return albumCover{kind: kind, etag: strconv.Quote(hex.EncodeToString(sum[:8])), image: image, read: time.Now()}, nil
}

func (a *albumCovers) read(key string) *albumCoverRead {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r, ok := a.reading[key]; ok {
		r.waiting++
		return r
	}
	r := &albumCoverRead{done: make(chan struct{}), waiting: 1}
	a.reading[key] = r
	go func() {
		a.slots <- struct{}{}
		if a.abandoned(key, r) {
			<-a.slots
			return
		}
		r.err = parallel.Caught(func() error {
			cover, err := a.fetch(key)
			r.cover = cover
			return err
		})
		<-a.slots
		if r.err != nil {
			slog.Error("read an album's cover", "error", r.err)
		} else {
			a.held.Put(key, r.cover)
		}
		a.mu.Lock()
		delete(a.reading, key)
		a.mu.Unlock()
		close(r.done)
	}()
	return r
}

func (a *albumCovers) abandoned(key string, r *albumCoverRead) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.waiting > 0 {
		return false
	}
	delete(a.reading, key)
	return true
}

func (a *albumCovers) leave(r *albumCoverRead) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r.waiting--
}

func (a *albumCovers) warm(keys []string) {
	for _, key := range keys {
		if _, ok := a.held.Get(key); !ok {
			a.read(key)
		}
	}
}

func (a *albumCovers) at(ctx context.Context, key string) (albumCover, error) {
	held, ok := a.held.Get(key)
	if ok && !held.stale() {
		return held, nil
	}
	r := a.read(key)
	if ok && held.kind != "" {
		return held, nil
	}
	select {
	case <-ctx.Done():
		a.leave(r)
		return albumCover{}, ctx.Err()
	case <-r.done:
		return r.cover, r.err
	}
}

func (a *albumCovers) serve(w http.ResponseWriter, r *http.Request, key string) {
	cover, err := a.at(r.Context(), key)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	if cover.kind == "" {
		serve.Error(w, r, access.Missing("the album shows no cover"))
		return
	}
	w.Header().Set("Cache-Control", a.cache)
	w.Header().Add("Content-Security-Policy", "sandbox")
	w.Header().Set("ETag", cover.etag)
	if r.Header.Get("If-None-Match") == cover.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", cover.kind)
	w.Write(cover.image)
}

func (m *Model) albumLink(env Env, id string) string {
	if name, ok := TableOf(id); !ok || name != "GROUP" || !m.photosMember(env.Viewer) {
		return ""
	}
	t, _ := Lookup("GROUP")
	r := m.newRun(env)
	row, ok := r.table(t.Name).Get(id)
	if !ok || row["kind"] != "album" || !r.readable(t, row) {
		return ""
	}
	link, _ := t.Column("url")
	return r.guardedCell(t, row, link)
}

func (m *Model) sharedAlbums(side string) []string {
	keys := []string{}
	for _, row := range m.Table("GROUP").All() {
		if row["kind"] == "album" && row["status"] != "closed" && googlephotos.SharedAlbum(row["url"]) {
			keys = append(keys, side+"\n"+row["url"])
		}
	}
	return keys
}

func RegisterAlbumCover(mux *http.ServeMux, s *Store, tokens auth.Tokens) {
	google := &googlephotos.Covers{}
	covers := newAlbumCovers(func(ctx context.Context, key string) ([]byte, error) {
		side, link, _ := strings.Cut(key, "\n")
		return google.Read(ctx, link, albumCoverSides[side])
	}, googlephotos.ErrNoAlbum, albumCoversAtOnce)
	var first sync.Once
	mux.HandleFunc("GET /api/album-cover/{id}/{side}", func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		link := m.albumLink(env, r.PathValue("id"))
		if !googlephotos.SharedAlbum(link) {
			serve.Error(w, r, access.Missing("no Google Photos album %s", r.PathValue("id")))
			return
		}
		side := r.PathValue("side")
		if albumCoverSides[side] == 0 {
			serve.Error(w, r, access.Missing("no cover of that size"))
			return
		}
		covers.serve(w, r, side+"\n"+link)
		first.Do(func() { covers.warm(m.sharedAlbums(side)) })
	})
}
