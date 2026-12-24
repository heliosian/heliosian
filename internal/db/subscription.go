package db

import (
	"context"
	"log/slog"
	"net/http"

	"heliosian/internal/access"
	"heliosian/internal/auth"
)

func registerSubscription(mux *http.ServeMux, s *Store, tokens auth.Tokens) {
	mux.HandleFunc("POST /api/do/subscription", modelAction(s, tokens, func(ctx context.Context, _ *Model, env Env, _ access.Actor, asked struct {
		Group      string `json:"group"`
		Subscribed bool   `json:"subscribed"`
	}) (written, error) {
		_, err := serverBuild(ctx, s, mailerSystem, func(m *Model, w *pendingWrites) error {
			g := m.openList(asked.Group)
			if g == nil || !(m.effectivelyIn(g["id"], env.Viewer) || m.unsubscribed(g, env.Viewer)) {
				return access.Missing("you are not in a group %s", asked.Group)
			}
			if asked.Subscribed {
				w.edits = m.resubscribeEdits(g, env.Viewer)
				return nil
			}
			w.edits = m.unsubscribeEdits(g, env.Viewer, "Unsubscribed in Loop")
			return nil
		})
		if err != nil {
			return written{}, err
		}
		slog.InfoContext(ctx, "list mail: subscription set", "group", asked.Group, "person", env.Viewer, "subscribed", asked.Subscribed)
		return written{Result: []string{asked.Group}}, nil
	}))
}
