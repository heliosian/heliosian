package db

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"heliosian/internal/mail"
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
			sent = append(sent, Edit{Set: id, Cells: map[string]any{"failed": stamp(time.Now()), "detail": err.Error()}})
			continue
		}
		sent = append(sent, Edit{Set: id, Cells: map[string]any{"sent": stamp(time.Now())}})
	}
	if _, err := serverWrite(ctx, s, system, sent); err != nil {
		return fmt.Errorf("record sends: %w", err)
	}
	return nil
}

func (d *Deliveries) events(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxEventBody))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var event struct {
		Signature struct {
			Timestamp string `json:"timestamp"`
			Token     string `json:"token"`
			Signature string `json:"signature"`
		} `json:"signature"`
		Data struct {
			Event     string            `json:"event"`
			Timestamp float64           `json:"timestamp"`
			Severity  string            `json:"severity"`
			Recipient string            `json:"recipient"`
			Reason    string            `json:"reason"`
			Variables map[string]string `json:"user-variables"`
			Status    struct {
				Message     string `json:"message"`
				Description string `json:"description"`
			} `json:"delivery-status"`
		} `json:"event-data"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}
	if err := mail.VerifyMailgun(d.signingKey, event.Signature.Timestamp, event.Signature.Token, event.Signature.Signature, time.Now()); err != nil {
		slog.WarnContext(r.Context(), "deliveries: event call refused", "error", err)
		http.Error(w, "signature", http.StatusNotAcceptable)
		return
	}
	e := event.Data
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
