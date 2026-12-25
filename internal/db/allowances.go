package db

import (
	"errors"
	"sync"
	"sync/atomic"

	"heliosian/internal/store"
)

const (
	QueryLimit = 256 << 10
	queryHolds = 256 << 20
	holdStep   = 256 << 10
	// Reading a query can hold this many times its length.
	readingHolds = 128
	// Each query a request runs keeps an answer of its own, even an empty one, and its own timings when it is traced.
	runHolds   = 2 << 10
	traceHolds = 32 << 10
	// A row or column found readable is remembered until the run ends.
	readableHolds = 96
	// A list of rows gathered to look through is let go once it has been.
	listedHolds = 16
	// An answer is encoded into a buffer that is copied as it grows, then copied whole to be sent.
	sendingHolds = 3
)

// rowHolds is what a row of so many cells holds in an answer: its map, which takes room for eight cells from the start, its
// ID in the list and its place in each map of rows.
func rowHolds(cells int) int {
	return 480 + 64*max(cells-8, 0)
}

var errHolds = errors.New("the query holds too much at once, counting any others of yours still running; narrow it with a where that names the rows it needs, or ask for fewer columns")

type allowances struct {
	mu       sync.Mutex
	byViewer map[string]*share
}

type share struct {
	held     atomic.Int64
	requests int
}

// use is what one request holds of its viewer's share: one limit for all they run at once, so that sending a query many
// times over holds no more than sending it once.
type use struct {
	share *share
	held  atomic.Int64
}

func (a *allowances) use(viewer string) (*use, func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byViewer == nil {
		a.byViewer = map[string]*share{}
	}
	of := a.byViewer[viewer]
	if of == nil {
		of = &share{}
		a.byViewer[viewer] = of
	}
	of.requests++
	u := &use{share: of}
	return u, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		of.held.Add(-u.held.Load())
		if of.requests--; of.requests == 0 {
			delete(a.byViewer, viewer)
		}
	}
}

func (u *use) add(bytes int) error {
	u.held.Add(int64(bytes))
	if u.share.held.Add(int64(bytes)) > queryHolds {
		return errHolds
	}
	return nil
}

// Reading counts a query of this many bytes, and what it is answered with, against its viewer's share until done is called.
func (m *Model) Reading(env Env, bytes int) (counted Env, done func(), err error) {
	env.use, done = m.services.allowances.use(env.Viewer)
	return env, done, env.use.add(bytes * readingHolds)
}

// Sending counts an answer's encoding against its viewer's share before it is made. A row is sent once however many of a
// request's queries answer it, but its ID is sent for each.
func (e Env) Sending(resources map[string]map[string]store.Row, ids ...[]string) error {
	size := 0
	for _, list := range ids {
		for _, id := range list {
			size += len(id) + 3
		}
	}
	for _, rows := range resources {
		for id, row := range rows {
			size += len(id) + 6
			for column, v := range row {
				size += len(column) + len(v) + 6
			}
		}
	}
	return e.use.add(size * sendingHolds)
}
