package db

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"heliosian/internal/mail"
	"heliosian/internal/parallel"
	"heliosian/internal/store"
)

type Deliveries struct {
	s          *Store
	signingKey string
	mu         sync.Mutex
	pending    []Edit
	flushing   bool
}

func NewDeliveries(s *Store, signingKey string) *Deliveries {
	return &Deliveries{s: s, signingKey: signingKey}
}

func (d *Deliveries) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /hooks/events", d.events)
}

func mailed() map[string]any {
	return map[string]any{"sent": stamp(time.Now())}
}

func noAddress() map[string]any {
	return map[string]any{"sent": stamp(time.Now()), "detail": "no address to send to"}
}

func notMailed(detail string) map[string]any {
	return map[string]any{"failed": stamp(time.Now()), "detail": detail}
}

func (m *Model) unsentCopies(message string) []string {
	out := []string{}
	for _, r := range m.Table("RECIPIENT").Referencing("message", message) {
		if r["sent"] == "" && r["failed"] == "" {
			out = append(out, r["id"])
		}
	}
	return out
}

func (m *Model) queuedCopies(ours func(msg store.Row) bool) []string {
	out := []string{}
	for _, msg := range m.Table("MESSAGE").All() {
		if msg["direction"] == "out" && ours(msg) {
			out = append(out, m.unsentCopies(msg["id"])...)
		}
	}
	return out
}

func sendQueued(ctx context.Context, s *Store, job string, copies []string, send func(m *Model, msg, r store.Row) (map[string]any, error)) bool {
	if len(copies) == 0 {
		return true
	}
	s.Flush()
	for _, id := range copies {
		recorded := true
		open := s.UnlessDraining(func() { recorded = sendCopy(ctx, s, job, id, send) })
		if !open || !recorded {
			return false
		}
	}
	return true
}

func sendCopy(ctx context.Context, s *Store, job, id string, send func(m *Model, msg, r store.Row) (map[string]any, error)) bool {
	m := s.Model()
	r, ok := m.Table("RECIPIENT").Get(id)
	if !ok || r["sent"] != "" || r["failed"] != "" {
		return true
	}
	msg, _ := m.Table("MESSAGE").Get(r["message"])
	log := slog.With("job", job, "recipient", id, "message", msg["id"], "kind", msg["kind"])
	cells, err := parallel.Read(func() (map[string]any, error) { return send(m, msg, r) })
	if err != nil {
		log.ErrorContext(ctx, "queued mail: not sent", "error", err)
		return true
	}
	if cells == nil {
		return true
	}
	if _, err := serverWrite(ctx, s, job, []Edit{{Set: id, Cells: cells}}); err != nil {
		log.ErrorContext(ctx, "queued mail: not recorded", "error", err)
		return false
	}
	return true
}

func (m *Model) sendShared(ctx context.Context, s *Store, sender *mail.Mailgun, system, group, kind string, people []string, msg mail.Message) error {
	to := []string{}
	for _, p := range people {
		if !slices.Contains(to, p) && m.addressOf(p) != "" {
			to = append(to, p)
		}
	}
	done, err := serverWrite(ctx, s, system, queuedMail(map[string]any{"kind": kind, "group": group, "subject": msg.Subject}, to, time.Now()))
	if err != nil {
		return fmt.Errorf("record mail: %w", err)
	}
	message := done.id("@mail")
	headers := map[string]string{"Message-Id": mail.MessageID(message, sender.From())}
	maps.Copy(headers, msg.Headers)
	msg.Headers = headers
	raw, err := mail.Compose(sender.From(), msg)
	if err != nil {
		return err
	}
	sent := []Edit{}
	for _, c := range s.Model().Table("RECIPIENT").Referencing("message", message) {
		id := c["id"]
		if err := sender.SendCopy(ctx, sender.From(), []string{m.addressOf(c["person"])}, raw, id); err != nil {
			slog.ErrorContext(ctx, "mail: copy not sent", "recipient", id, "error", err)
			sent = append(sent, Edit{Set: id, Cells: notMailed(err.Error())})
			continue
		}
		sent = append(sent, Edit{Set: id, Cells: mailed()})
	}
	if _, err := serverWrite(ctx, s, system, sent); err != nil {
		return fmt.Errorf("record sends: %w", err)
	}
	return nil
}

func (d *Deliveries) events(w http.ResponseWriter, r *http.Request) {
	e, ok := mail.Delivery(w, r, d.signingKey)
	if !ok {
		return
	}
	detail := e.Status.Description
	if detail == "" {
		detail = e.Status.Message
	}
	if detail == "" {
		detail = e.Reason
	}
	id := e.Variables[mail.CopyVariable]
	if _, ok := d.s.Model().Table("RECIPIENT").Get(id); !ok {
		w.WriteHeader(http.StatusOK)
		return
	}
	when := stamp(time.UnixMilli(int64(e.Timestamp * 1000)))
	switch {
	case e.Event == "delivered":
		d.record(Edit{Set: id, Cells: map[string]any{"delivered": when}})
	case e.Event == "failed" && e.Severity == "permanent":
		d.record(Edit{Set: id, Cells: map[string]any{"failed": when, "detail": detail}})
	default:
		slog.WarnContext(r.Context(), "deliveries: delivery trouble", "event", e.Event, "recipient", id, "to", e.Recipient, "detail", detail)
	}
	w.WriteHeader(http.StatusOK)
}

func (d *Deliveries) record(e Edit) {
	d.mu.Lock()
	d.pending = append(d.pending, e)
	start := !d.flushing
	d.flushing = true
	d.mu.Unlock()
	if start {
		go d.flush()
	}
}

func (d *Deliveries) flush() {
	for {
		d.mu.Lock()
		edits := d.pending
		d.pending = nil
		if len(edits) == 0 {
			d.flushing = false
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
		if _, err := serverWrite(context.Background(), d.s, mailerSystem, edits); err != nil {
			slog.Error("deliveries: not recorded", "edits", len(edits), "error", err)
		}
	}
}
