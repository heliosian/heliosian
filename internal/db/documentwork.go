package db

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	netmail "net/mail"
	"slices"
	"time"

	"heliosian/internal/blob"
	"heliosian/internal/parallel"
	"heliosian/internal/store"
)

const (
	askBackoff = 30 * time.Second
	mailLimit  = 24 << 10
)

var errAskAgain = errors.New("asking again may answer")

func (in *inbox) readDocuments(name string, pending func() []string, read func(id string) error) {
	skipped := map[string]bool{}
	for range in.wake {
		in.take()
		again := false
		for _, id := range pending() {
			if skipped[id] {
				continue
			}
			err := parallel.Caught(func() error { return read(id) })
			if errors.Is(err, errAskAgain) {
				slog.Error(name+": to be asked again", "document", id, "error", err)
				time.Sleep(askBackoff)
				again = true
				continue
			}
			if err != nil {
				skipped[id] = true
				slog.Error(name+": left until a restart", "document", id, "error", err)
			}
		}
		if again {
			in.wake.poke()
		}
	}
}

func (m *Model) mailHeader(ctx context.Context, bucket *blob.Bucket, root store.Row) (netmail.Header, error) {
	raw, _, err := m.contentBytes(ctx, bucket, root["content"])
	if err != nil {
		return nil, err
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return msg.Header, nil
}

func (m *Model) mailMarkdown(ctx context.Context, bucket *blob.Bucket, root store.Row) (string, bool, error) {
	body, ready := m.bodyMarkdown(root)
	if body == "" {
		return "", ready, nil
	}
	text, _, err := m.contentBytes(ctx, bucket, body)
	if err != nil {
		return "", false, err
	}
	return string(text[:min(len(text), mailLimit)]), true, nil
}

func (m *Model) bodyMarkdown(root store.Row) (string, bool) {
	if root["extracted"] == "" {
		return "", false
	}
	docs, contents := m.Table("DOCUMENT"), m.Table("CONTENT")
	parts := docs.Referencing("parent", root["id"])
	slices.SortFunc(parts, store.ByOrder)
	bodies := map[string]string{}
	for _, part := range parts {
		content, _ := contents.Get(part["content"])
		kind := baseType(content["mime"])
		if kind != "text/html" && kind != "text/plain" {
			continue
		}
		if part["extracted"] == "" {
			return "", false
		}
		if _, seen := bodies[kind]; seen {
			continue
		}
		for _, extract := range docs.Referencing("parent", part["id"]) {
			if extract["relation"] == "extract" {
				bodies[kind] = extract["content"]
			}
		}
	}
	if id, ok := bodies["text/html"]; ok {
		return id, true
	}
	return bodies["text/plain"], true
}
