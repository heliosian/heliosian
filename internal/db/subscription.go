package db

import (
	"context"
	"log/slog"
	"net/http"

	"heliosian/internal/access"
	"heliosian/internal/auth"
)

func registerSubscription(mux *http.ServeMux, s *Store, tokens auth.Tokens) {
	mux.HandleFunc("POST /api/do/subscription", modelAction(s, tokens, func(ctx context.Context, m *Model, env Env, _ access.Actor, asked struct {
		Group      string `json:"group"`
		Subscribed bool   `json:"subscribed"`
	}) (written, error) {
		g, found := m.Table("GROUP").Get(asked.Group)
		if !found || !groupOpen(g) || !(m.effectivelyIn(g["id"], env.Viewer) || m.unsubscribed(g, env.Viewer)) {
			return written{}, access.Missing("you are not in a group %s", asked.Group)
		}
		edits := m.unsubscribeEdits(g, env.Viewer, "Unsubscribed in Loop")
		if asked.Subscribed {
			edits = m.resubscribeEdits(g, env.Viewer)
		}
		if len(edits) > 0 {
			if _, err := Write(ctx, s, access.System(mailerSystem), Env{System: mailerSystem, Now: env.Now}, Batch{Batch: edits}); err != nil {
				return written{}, err
			}
		}
		slog.InfoContext(ctx, "list mail: subscription set", "group", g["id"], "person", env.Viewer, "subscribed", asked.Subscribed)
		return written{Result: []string{g["id"]}}, nil
	}))
}
