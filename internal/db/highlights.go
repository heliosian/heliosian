package db

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/googlephotos"
	"heliosian/internal/parallel"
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

func (m *Model) nextHighlightOrder(event string) string {
	last := ""
	for _, row := range m.Table("PHOTO").Referencing("highlight", event) {
		last = max(last, row["order"])
	}
	return store.After(last, 1)[0]
}

func (h *Highlights) allowed(m *Model, env Env, event string) error {
	g, ok := m.Shown("GROUP").Get(event)
	if !ok || g["kind"] != "event" {
		return access.Missing("no event %s", event)
	}
	return m.Authorize(env, Change{Table: "PHOTO", New: store.Row{"highlight": event}})
}

type highlightsAsk struct {
	Group string `json:"group"`
	Token string `json:"token"`
}

func (h *Highlights) Register(api *http.ServeMux, tokens auth.Tokens) {
	api.HandleFunc("POST /api/do/highlights-sign-in", modelAction(h.s, tokens, func(ctx context.Context, m *Model, env Env, _ access.Actor, ask highlightsAsk) (map[string]string, error) {
		if err := h.allowed(m, env, ask.Group); err != nil {
			return nil, err
		}
		address, err := h.config.Photos.SignInURL(ctx, h.config.Origin("gather")+HighlightsConnectedPath, ask.Group)
		if err != nil {
			return nil, err
		}
		h.mu.Lock()
		delete(h.picks, env.Viewer+"/"+ask.Group)
		h.mu.Unlock()
		return map[string]string{"url": address}, nil
	}))
	api.HandleFunc("POST /api/do/highlights-pick", modelAction(h.s, tokens, func(ctx context.Context, m *Model, env Env, actor access.Actor, ask highlightsAsk) (map[string]string, error) {
		if ask.Token == "" {
			return nil, access.Invalid("the Google sign-in's token is required")
		}
		if err := h.allowed(m, env, ask.Group); err != nil {
			return nil, err
		}
		session, err := googlephotos.CreateSession(ctx, ask.Token, highlightsMost)
		if err != nil {
			return nil, err
		}
		pick := &highlightPick{State: "picking"}
		h.mu.Lock()
		h.picks[env.Viewer+"/"+ask.Group] = pick
		h.mu.Unlock()
		slog.InfoContext(ctx, "opened a google photos picker", "viewer", env.Viewer, "event", ask.Group, "session", session.ID)
		go func() {
			err := parallel.Caught(func() error {
				h.follow(env, actor, ask.Group, ask.Token, session, pick)
				return nil
			})
			if err != nil {
				h.fail(pick, ask.Group, err)
			}
		}()
		return map[string]string{"picker": session.Picker}, nil
	}))
	api.HandleFunc("POST /api/do/highlights-status", modelAction(h.s, tokens, func(_ context.Context, _ *Model, env Env, _ access.Actor, ask highlightsAsk) (highlightPick, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if pick, ok := h.picks[env.Viewer+"/"+ask.Group]; ok {
			return *pick, nil
		}
		return highlightPick{}, nil
	}))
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
	order := m.nextHighlightOrder(event)
	_, _, err = writeUpload(ctx, h.s, h.pics, actor, env, upload{content: content, mimeType: mimeType}, func(c string) Edit {
		return Edit{Insert: "PHOTO", Row: map[string]any{"highlight": event, "order": order, "original": c}}
	})
	return err
}
