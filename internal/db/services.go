package db

import (
	"sync"
	"sync/atomic"

	"heliosian/internal/store"
)

type inboxName int

const (
	mailInbox inboxName = iota
	picturesInbox
	searchInbox
	warmInbox
	consentInbox
	fetchInbox
	classifyInbox
	extractInbox
	geocodeInbox
	sweepInbox
	inviteInbox
	birthdayInbox
	digestInbox
	thumbnailInbox
	inboxCount
)

var idleInboxes = []inboxName{consentInbox, fetchInbox, classifyInbox, extractInbox, geocodeInbox, sweepInbox, digestInbox, thumbnailInbox}

type services struct {
	inboxes    [inboxCount]*inbox
	writes     atomic.Uint64
	thumbnails thumbnailAttempts
	themes     sync.Mutex
	allowances allowances
}

// A tiny zip can unpack to a theme's whole limit, so one theme is unpacked and kept at a time.
func (sv *services) oneTheme() func() {
	sv.themes.Lock()
	return sv.themes.Unlock
}

type heldWrite struct {
	write uint64
	by    map[*inbox][]delivery
	order []*inbox
}

func newServices(index *SearchIndex) *services {
	sv := &services{}
	for i := range sv.inboxes {
		sv.inboxes[i] = &inbox{wake: newWake()}
	}
	sv.inboxes[searchInbox].wake = index.poke
	return sv
}

func (sv *services) inbox(name inboxName) *inbox {
	return sv.inboxes[name]
}

func (sv *services) collect(tx *store.Tx[Model], in *inbox, d delivery) {
	h := tx.Value(sv, func() any {
		h := &heldWrite{write: sv.writes.Add(1), by: map[*inbox][]delivery{}}
		tx.Swapped(func() {
			for _, in := range h.order {
				in.deliver(h.by[in]...)
			}
		})
		return h
	}).(*heldWrite)
	if _, ok := h.by[in]; !ok {
		h.order = append(h.order, in)
	}
	d.write = h.write
	h.by[in] = append(h.by[in], d)
}

type delivery struct {
	change Change
	env    Env
	write  uint64
}

type inbox struct {
	mu      sync.Mutex
	pending []delivery
	wake    wake
}

func (in *inbox) deliver(ds ...delivery) {
	in.mu.Lock()
	in.pending = append(in.pending, ds...)
	in.mu.Unlock()
	in.wake.poke()
}

func (in *inbox) take() []delivery {
	in.mu.Lock()
	defer in.mu.Unlock()
	out := in.pending
	in.pending = nil
	return out
}

func (in *inbox) giveBack(ds []delivery) {
	in.mu.Lock()
	in.pending = append(ds, in.pending...)
	in.mu.Unlock()
}

func StartIdleWorkers(s *Store) {
	for _, name := range idleInboxes {
		in := s.Model().services.inbox(name)
		go func() {
			for range in.wake {
				in.take()
			}
		}()
	}
}

type wake chan struct{}

func newWake() wake {
	return make(wake, 1)
}

func (w wake) poke() {
	select {
	case w <- struct{}{}:
	default:
	}
}
