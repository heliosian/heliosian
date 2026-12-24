package db

import (
	"context"
	"log/slog"
	"time"
)

const celebrationJob = "celebration closing"

func StartCelebrationClosing(s *Store) {
	kick := newWake()
	go func() {
		for range kick {
			closePassedCelebrations(context.Background(), s, time.Now().In(School))
		}
	}()
	s.OnTick(kick.poke)
	kick.poke()
}

func closePassedCelebrations(ctx context.Context, s *Store, now time.Time) {
	done, err := serverBuild(ctx, s, celebrationJob, func(m *Model, w *pendingWrites) error {
		for _, c := range m.celebrations() {
			if c["adding"] != "" && Ended(c, now) {
				w.add(Edit{Set: c["id"], Cells: map[string]any{"adding": ""}})
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("celebrations: stop taking parties", "error", err)
		return
	}
	if len(done.ids) > 0 {
		slog.Info("celebrations: stopped taking parties once passed", "celebrations", done.ids)
	}
}
