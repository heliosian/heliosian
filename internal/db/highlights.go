package db

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/googlephotos"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const (
	HighlightsConnectedPath = "/photos/connected"
	highlightsMost          = 100
	highlightsCopying       = 15 * time.Minute
)

type HighlightsConfig struct {
	Photos *googlephotos.Client
	Origin func(app string) string
}

type Highlights struct {
	s      *Store
	pics   *Pictures
	config HighlightsConfig
	mu     sync.Mutex
	picks  map[string]*highlightPick
}

type highlightPick struct {
	State  string `json:"state"`
	Picked int    `json:"picked"`
	Copied int    `json:"copied"`
	Error  string `json:"error,omitempty"`
}

func NewHighlights(s *Store, pics *Pictures, config HighlightsConfig) *Highlights {
	return &Highlights{s: s, pics: pics, config: config, picks: map[string]*highlightPick{}}
}

func (m *Model) highlightOrders(event string, n int) []string {
	keys := []string{}
	for _, row := range m.Table("PHOTO").Referencing("highlight", event) {
		if row["order"] != "" {
			keys = append(keys, row["order"])
		}
	}
	slices.SortFunc(keys, store.CompareKeys)
	have := len(keys)
	keys = append(keys, slices.Repeat([]string{""}, n)...)
	return store.Order(keys)[have:]
}

func (h *Highlights) allowed(m *Model, env Env, event string) error {
	g, ok := m.Shown("GROUP").Get(event)
	if !ok || g["kind"] != "event" {
		return access.Missing("no event %s", event)
	}
	return m.Authorize(env, Change{Table: "PHOTO", New: store.Row{"highlight": event}})
}

func (h *Highlights) Register(api *http.ServeMux, tokens auth.Tokens) {
	api.HandleFunc("POST /api/do/highlights-sign-in", func(w http.ResponseWriter, r *http.Request) {
		m := h.s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		var ask struct {
			Group string `json:"group"`
		}
		if !serve.Decode(w, r, &ask) {
			return
		}
		if err := h.allowed(m, env, ask.Group); err != nil {
			serve.Error(w, r, err)
			return
		}
		address, err := h.config.Photos.SignInURL(r.Context(), h.config.Origin("gather")+HighlightsConnectedPath, ask.Group)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		h.mu.Lock()
		delete(h.picks, env.Viewer+"/"+ask.Group)
		h.mu.Unlock()
		serve.Write(w, r, http.StatusOK, map[string]string{"url": address})
	})
	api.HandleFunc("POST /api/do/highlights-pick", func(w http.ResponseWriter, r *http.Request) {
		m := h.s.Model()
		env, actor, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		var ask struct {
			Group string `json:"group"`
			Token string `json:"token"`
		}
		if !serve.Decode(w, r, &ask) {
			return
		}
		if ask.Token == "" {
			serve.Error(w, r, access.Invalid("the Google sign-in's token is required"))
			return
		}
		if err := h.allowed(m, env, ask.Group); err != nil {
			serve.Error(w, r, err)
			return
		}
		session, err := googlephotos.CreateSession(r.Context(), ask.Token, highlightsMost)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		pick := &highlightPick{State: "picking"}
		h.mu.Lock()
		h.picks[env.Viewer+"/"+ask.Group] = pick
		h.mu.Unlock()
		slog.InfoContext(r.Context(), "opened a google photos picker", "viewer", env.Viewer, "event", ask.Group, "session", session.ID)
		go h.follow(env, actor, ask.Group, ask.Token, session, pick)
		serve.Write(w, r, http.StatusOK, map[string]string{"picker": session.Picker})
	})
	api.HandleFunc("POST /api/do/highlights-status", func(w http.ResponseWriter, r *http.Request) {
		m := h.s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		var ask struct {
			Group string `json:"group"`
		}
		if !serve.Decode(w, r, &ask) {
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		pick, ok := h.picks[env.Viewer+"/"+ask.Group]
		if !ok {
			serve.Write(w, r, http.StatusOK, highlightPick{})
			return
		}
		serve.Write(w, r, http.StatusOK, *pick)
	})
}

func (h *Highlights) update(pick *highlightPick, change func(*highlightPick)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change(pick)
}

func (h *Highlights) fail(pick *highlightPick, event string, err error) {
	slog.Error("copy google photos highlights", "event", event, "error", err)
	h.update(pick, func(p *highlightPick) {
		p.State, p.Error = "failed", err.Error()
	})
}

func (h *Highlights) follow(env Env, actor access.Actor, event, token string, session googlephotos.Session, pick *highlightPick) {
	timeout, err := time.ParseDuration(session.Polling.Timeout)
	if err != nil {
		h.fail(pick, event, fmt.Errorf("google's picker session %s has no timeout: %w", session.ID, err))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+highlightsCopying)
	defer cancel()
	deadline := time.Now().Add(timeout)
	for !session.ItemsSet {
		every, err := time.ParseDuration(session.Polling.Interval)
		if err != nil {
			h.fail(pick, event, fmt.Errorf("google's picker session %s has no poll interval: %w", session.ID, err))
			return
		}
		if time.Now().Add(every).After(deadline) {
			h.update(pick, func(p *highlightPick) { p.State = "expired" })
			return
		}
		time.Sleep(every)
		session, err = googlephotos.GetSession(ctx, token, session.ID)
		if err != nil {
			h.fail(pick, event, err)
			return
		}
	}
	items, err := googlephotos.Picked(ctx, token, session.ID)
	if err != nil {
		h.fail(pick, event, err)
		return
	}
	photos := []googlephotos.Item{}
	for _, item := range items {
		if item.Type == "PHOTO" {
			photos = append(photos, item)
		}
	}
	h.update(pick, func(p *highlightPick) { p.State, p.Picked = "copying", len(photos) })
	for _, item := range photos {
		if err := h.copy(ctx, env, actor, event, token, item); err != nil {
			h.fail(pick, event, err)
			return
		}
		h.update(pick, func(p *highlightPick) { p.Copied++ })
	}
	if err := googlephotos.DeleteSession(ctx, token, session.ID); err != nil {
		slog.Warn("delete a google photos picker session", "session", session.ID, "error", err)
	}
	slog.Info("copied google photos highlights", "viewer", env.Viewer, "event", event, "picked", len(items), "photos", len(photos))
	h.update(pick, func(p *highlightPick) { p.State = "done" })
}

func (h *Highlights) copy(ctx context.Context, env Env, actor access.Actor, event, token string, item googlephotos.Item) error {
	content, err := googlephotos.Download(ctx, token, item)
	if err != nil {
		return err
	}
	mimeType := http.DetectContentType(content)
	if _, ok := blob.ImageExtensions[mimeType]; !ok {
		return fmt.Errorf("google photos sent %s for %s, not a picture", mimeType, item.ID)
	}
	if err := blob.Check(content); err != nil {
		return fmt.Errorf("google photos sent an unreadable picture for %s: %w", item.ID, err)
	}
	m := h.s.Model()
	if kept, ok := m.Table("CONTENT").Find(blob.Hash(content), mimeType); ok {
		if _, already := m.Table("PHOTO").Find("", "", "", event, kept["id"]); already {
			return nil
		}
	}
	order := m.highlightOrders(event, 1)[0]
	_, _, err = writeUpload(ctx, h.s, h.pics, actor, env, upload{content: content, mimeType: mimeType}, func(c string) Edit {
		return Edit{Insert: "PHOTO", Row: map[string]any{"highlight": event, "order": order, "original": c}}
	})
	return err
}
