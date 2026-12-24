package db

import (
	"time"

	"heliosian/internal/store"
)

func stageContentSweep(s *Store, tx *store.Tx[Model], gone []store.Row) error {
	w := &pendingWrites{}
	for _, row := range gone {
		w.add(Edit{Delete: row["id"]})
	}
	_, err := stageEdits(s, tx, serverEnv(sweepActor, time.Now()), w.edits, sweepActor)
	return err
}
