package db

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"heliosian/internal/auth"
	"heliosian/internal/googlephotos"
	"heliosian/internal/parallel"
	"heliosian/internal/serve"
)

const (
	albumDayFresh   = 6 * time.Hour
	albumDayMissed  = 10 * time.Minute
	albumDaysAtOnce = 4
)

type albumDay struct {
	day     string
	next    time.Time
	reading bool
}

type albumDays struct {
	now   func() time.Time
	slots chan struct{}
	mu    sync.Mutex
	held  map[string]albumDay
}

func (a *albumDays) at(link string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	held := a.held[link]
	if !held.reading && a.now().After(held.next) {
		held.reading = true
		a.held[link] = held
		go a.read(link)
	}
	return held.day
}

func (a *albumDays) read(link string) {
	a.slots <- struct{}{}
	defer func() { <-a.slots }()
	var day string
	err := parallel.Caught(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), albumCoverTimeout)
		defer cancel()
		read, err := googlephotos.AlbumDay(ctx, link, a.now())
		day = read
		return err
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil && !errors.Is(err, googlephotos.ErrNoAlbum) {
		slog.Error("read an album's day", "error", err)
		a.held[link] = albumDay{day: a.held[link].day, next: a.now().Add(albumDayMissed)}
		return
	}
	a.held[link] = albumDay{day: day, next: a.now().Add(albumDayFresh)}
}

func (a *albumDays) of(m *Model, env Env) map[string]string {
	out := map[string]string{}
	if !m.photosMember(env.Viewer) {
		return out
	}
	t, _ := Lookup("GROUP")
	url, _ := t.Column("url")
	start, _ := t.Column("start")
	r := m.newRun(env)
	for _, stored := range m.Table("GROUP").All() {
		if stored["kind"] != "album" || stored["start"] != "" || !googlephotos.SharedAlbum(stored["url"]) {
			continue
		}
		row, ok := r.table(t.Name).Get(stored["id"])
		if !ok || !r.readable(t, row) || r.guardedCell(t, row, start) != "" {
			continue
		}
		if link := r.guardedCell(t, row, url); link != "" {
			if day := a.at(link); day != "" {
				out[row["id"]] = day
			}
		}
	}
	return out
}

func RegisterAlbumDays(mux *http.ServeMux, s *Store, tokens auth.Tokens) {
	days := &albumDays{now: tokens.Now, slots: make(chan struct{}, albumDaysAtOnce), held: map[string]albumDay{}}
	for _, row := range s.Model().Table("GROUP").All() {
		if row["kind"] == "album" && row["start"] == "" && googlephotos.SharedAlbum(row["url"]) {
			days.at(row["url"])
		}
	}
	mux.HandleFunc("GET /api/album-days", func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		serve.Write(w, r, http.StatusOK, days.of(m, env))
	})
}
