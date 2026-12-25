package db

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"heliosian/internal/access"
	"heliosian/internal/blob"
	"heliosian/internal/cells"
	"heliosian/internal/parallel"
	"heliosian/internal/store"
	"heliosian/internal/tomarkdown"
	"heliosian/internal/workload"
)

const (
	thumbnailActor = "thumbnail"
	thumbnailTries = 3
)

type drawFunc func(ctx context.Context, raw []byte, page string, work *workload.Scheduler) ([]byte, error)

var drawers = map[string]drawFunc{
	"text/html":  drawPage,
	"image/jpeg": drawImage,
	"image/png":  drawImage,
	"image/gif":  drawImage,
	"image/bmp":  drawImage,
	"image/webp": drawImage,
}

var pageImageProperties = []string{"og:image", "og:image:url", "og:image:secure_url", "twitter:image"}

type thumbnailAttempts struct {
	mu       sync.Mutex
	failures map[[2]string]int
}

func (a *thumbnailAttempts) failed(key [2]string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failures == nil {
		a.failures = map[[2]string]int{}
	}
	a.failures[key]++
	return a.failures[key]
}

func (a *thumbnailAttempts) exhausted(key [2]string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.failures[key] >= thumbnailTries
}

type Thumbnailer struct {
	s      *Store
	bucket *blob.Bucket
	in     *inbox
}

func StartThumbnailer(s *Store, bucket *blob.Bucket) {
	t := &Thumbnailer{s: s, bucket: bucket, in: s.Model().services.inbox(thumbnailInbox)}
	go t.run()
	s.OnTick(t.in.wake.poke)
	t.in.wake.poke()
}

func (t *Thumbnailer) run() {
	for range t.in.wake {
		t.in.take()
		for _, doc := range t.pending() {
			id, key := doc["id"], thumbnailKey(doc)
			start := time.Now()
			drawn := false
			err := parallel.Caught(func() (err error) {
				drawn, err = t.make(doc)
				return err
			})
			if err != nil {
				tries := t.s.Model().services.thumbnails.failed(key)
				if tries >= thumbnailTries {
					slog.Error("thumbnail, left until a restart", "document", id, "content", doc["content"], "tries", tries, "error", err)
					continue
				}
				slog.Warn("thumbnail, to be tried again", "document", id, "content", doc["content"], "tries", tries, "error", err)
				continue
			}
			slog.Info("thumbnail: made", "document", id, "drawn", drawn, "took", time.Since(start).Round(time.Millisecond))
		}
	}
}

func (t *Thumbnailer) pending() []store.Row {
	m := t.s.Model()
	contents := m.Table("CONTENT")
	out := []store.Row{}
	for _, doc := range m.Table("DOCUMENT").All() {
		if doc["content"] == "" || doc["thumbnailed"] != "" || m.services.thumbnails.exhausted(thumbnailKey(doc)) {
			continue
		}
		c, ok := contents.Get(doc["content"])
		if !ok {
			continue
		}
		if _, ok := drawers[baseType(c["mime"])]; ok {
			out = append(out, doc)
		}
	}
	return out
}

func thumbnailKey(doc store.Row) [2]string {
	return [2]string{doc["id"], doc["content"]}
}

func (t *Thumbnailer) make(doc store.Row) (bool, error) {
	ctx := context.Background()
	m := t.s.Model()
	content, _ := m.Table("CONTENT").Get(doc["content"])
	if strings.HasPrefix(baseType(content["mime"]), "image/") {
		for _, other := range m.Table("DOCUMENT").Referencing("content", doc["content"]) {
			if other["thumbnail"] == "" || other["thumbnailed"] == "" {
				continue
			}
			thumb, _ := m.Table("CONTENT").Get(other["thumbnail"])
			kept := madeBytes{hash: thumb["hash"], mime: thumb["mime"]}
			return true, setThumbnail(ctx, t.s, access.System(thumbnailActor), serverEnv(thumbnailActor, time.Now()), doc, kept)
		}
	}
	raw, mimeType, err := m.contentBytes(ctx, t.bucket, doc["content"])
	if err != nil {
		return false, err
	}
	thumb, err := drawers[baseType(mimeType)](ctx, raw, doc["url"], t.s.Work)
	if err != nil {
		return false, err
	}
	return thumb != nil, saveThumbnail(ctx, t.s, t.bucket, access.System(thumbnailActor), serverEnv(thumbnailActor, time.Now()), doc, thumb)
}

func saveThumbnail(ctx context.Context, s *Store, bucket *blob.Bucket, actor access.Actor, env Env, doc store.Row, thumb []byte) error {
	var kept madeBytes
	if thumb != nil {
		var err error
		if kept, err = keepBytes(ctx, s.Model(), bucket, "image/jpeg", thumb); err != nil {
			return err
		}
	}
	return setThumbnail(ctx, s, actor, env, doc, kept)
}

func setThumbnail(ctx context.Context, s *Store, actor access.Actor, env Env, doc store.Row, kept madeBytes) error {
	_, err := commitEdits(ctx, s, actor, env, thumbnailActor, func(m *Model, w *pendingWrites) error {
		now, ok := m.Table("DOCUMENT").Get(doc["id"])
		if !ok || now["content"] != doc["content"] || (now["thumbnailed"] != "" && (now["thumbnail"] != "" || kept.hash == "")) {
			return nil
		}
		set := map[string]any{"thumbnailed": stamp(time.Now())}
		if kept.hash != "" {
			id, err := w.content(m, kept)
			if err != nil {
				return err
			}
			set["thumbnail"] = id
		}
		w.add(Edit{Set: doc["id"], Cells: set})
		return nil
	})
	return err
}

func drawImage(ctx context.Context, raw []byte, _ string, work *workload.Scheduler) ([]byte, error) {
	return workload.Run(ctx, work, func() ([]byte, error) { return blob.Thumbnail(raw) })
}

func drawPage(ctx context.Context, raw []byte, page string, work *workload.Scheduler) ([]byte, error) {
	src, err := pageImage(raw, page)
	if err != nil || src == "" {
		return nil, err
	}
	got, err := fetchFrom(ctx, store.Row{"relation": "image", "url": src}, src, false, fetchLimit, work)
	if err != nil {
		return nil, fmt.Errorf("fetch its picture %s: %w", ShortSource(src), err)
	}
	if got.stop != "" {
		slog.Info("thumbnail: the page's picture is not kept", "url", ShortSource(src), "fetch", got.stop, "why", got.why)
		return nil, nil
	}
	return drawImage(ctx, got.body, "", work)
}

func pageImage(raw []byte, page string) (string, error) {
	doc, err := tomarkdown.Parse(string(raw))
	if err != nil {
		return "", err
	}
	base, err := url.Parse(page)
	if err != nil {
		return "", nil
	}
	found := map[string]string{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		name, content, href := "", "", ""
		for _, attr := range n.Attr {
			switch strings.ToLower(attr.Key) {
			case "property", "name":
				name = strings.ToLower(strings.TrimSpace(attr.Val))
			case "content":
				content = strings.TrimSpace(attr.Val)
			case "href":
				href = strings.TrimSpace(attr.Val)
			}
		}
		if n.Data == "base" && href != "" {
			if b, err := url.Parse(href); err == nil {
				base = base.ResolveReference(b)
			}
		}
		if _, ok := found[name]; n.Data == "meta" && !ok && content != "" {
			found[name] = content
		}
	}
	for _, property := range pageImageProperties {
		src, ok := found[property]
		if !ok {
			continue
		}
		ref, err := url.Parse(src)
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref).String()
		if cells.URL(abs, false) == nil {
			return abs, nil
		}
	}
	return "", nil
}
