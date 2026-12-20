package db

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/blob"
	"heliosian/internal/store"
	"heliosian/internal/workload"
)

func (m *Model) groupPhoto(group string) string {
	photos := m.Table("PHOTO").Referencing("group", group)
	slices.SortStableFunc(photos, store.ByOrder)
	for _, ph := range photos {
		if ph["image"] != "" {
			return ph["image"]
		}
	}
	return ""
}

var movingPictures = []string{"card_picture", "backdrop_picture", "picture"}

type madeColumn struct {
	table, original, made string
}

var (
	cropColumns  = []string{"crop_left", "crop_top", "crop_width", "crop_height"}
	photoInputs  = append([]string{"original"}, cropColumns...)
	photoOutputs = []string{"reencode", "crop", "thumbnail"}

	madeColumns = []madeColumn{
		{"PERSON", "pronunciation_original", "pronunciation"},
		{"GROUP", "pronunciation_original", "pronunciation"},
		{"GROUP", "flyer_original", "flyer"},
		{"GROUP", "share_picture_original", "share_picture"},
		{"GROUP", "card_picture_original", "card_picture"},
		{"GROUP", "backdrop_picture_original", "backdrop_picture"},
		{"INVITE_PAGE", "picture_original", "picture"},
		{"THEME_PICTURE", "original", "picture"},
	}
)

type Pictures struct {
	s       *Store
	bucket  *blob.Bucket
	mu      sync.Mutex
	pending []string
	waiting map[string]bool
	urgent  map[string]bool
	changed chan struct{}
	failed  map[string]error
	wake    wake
	rush    wake
}

func NewPictures(s *Store, bucket *blob.Bucket) *Pictures {
	p := &Pictures{s: s, bucket: bucket, waiting: map[string]bool{}, urgent: map[string]bool{}, changed: make(chan struct{}), failed: map[string]error{}, wake: newWake(), rush: newWake()}
	in := s.Model().services.inbox(picturesInbox)
	go func() {
		for range in.wake {
			for _, d := range in.take() {
				if remake(d.change) || remade(d.change) {
					p.enqueue(d.change.New["id"], d.env.System == "" && d.env.Mode != "import")
				}
			}
			p.mu.Lock()
			p.notify()
			p.mu.Unlock()
		}
	}()
	return p
}

func (p *Pictures) Start() {
	go p.run()
	queued, made := p.queueStartup()
	slog.Info("pictures: queued photos, recordings and flyers not ready at startup", "queued", queued, "made", made)
}

func (p *Pictures) queueStartup() (queued, made int) {
	for _, row := range p.s.Model().Table("PHOTO").All() {
		if row["ready"] == "" {
			p.enqueue(row["id"], false)
			queued++
		}
	}
	for _, m := range madeColumns {
		for _, row := range p.s.Model().Table(m.table).All() {
			if row[m.original] == "" {
				continue
			}
			if row[m.made] == "" || madeGIFLarger(p.s.Model(), m, row) {
				p.enqueue(row["id"], false)
				made++
			}
		}
	}
	return queued, made
}

func madeGIFLarger(m *Model, col madeColumn, row store.Row) bool {
	if !slices.Contains(movingPictures, col.made) || row[col.original] == "" || row[col.made] == "" {
		return false
	}
	orig, okO := m.Table("CONTENT").Get(row[col.original])
	made, okM := m.Table("CONTENT").Get(row[col.made])
	if !okO || !okM || orig["mime"] != "image/gif" || made["mime"] != "image/gif" {
		return false
	}
	origSize, errO := strconv.Atoi(orig["size"])
	madeSize, errM := strconv.Atoi(made["size"])
	return errO == nil && errM == nil && madeSize > origSize
}

func remake(c Change) bool {
	if c.Table != "PHOTO" || c.New == nil {
		return false
	}
	return c.Old == nil || slices.ContainsFunc(photoInputs, func(col string) bool { return c.Old[col] != c.New[col] })
}

func remade(c Change) bool {
	if c.New == nil {
		return false
	}
	return slices.ContainsFunc(madeColumns, func(m madeColumn) bool {
		return m.table == c.Table && c.New[m.original] != "" && (c.Old == nil || c.Old[m.original] != c.New[m.original])
	})
}

func (p *Pictures) enqueue(id string, urgent bool) {
	p.mu.Lock()
	delete(p.failed, id)
	p.urgent[id] = p.urgent[id] || urgent
	if !p.waiting[id] {
		p.waiting[id] = true
		p.pending = append(p.pending, id)
	}
	urgent = p.urgent[id]
	p.mu.Unlock()
	if urgent {
		p.rush.poke()
		return
	}
	p.wake.poke()
}

func (p *Pictures) notify() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Pictures) waitPhoto(ctx context.Context, env Env, id string) error {
	for {
		p.mu.Lock()
		changed, failed := p.changed, p.failed[id]
		p.mu.Unlock()
		m := p.s.Model()
		r := m.newRun(env)
		row, ok := r.table("PHOTO").Get(id)
		table, _ := Lookup("PHOTO")
		if !ok || !r.readable(table, row) {
			return access.Missing("no such picture")
		}
		if row["ready"] == "Yes" {
			return nil
		}
		if failed != nil {
			return errors.New("could not process that picture")
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (p *Pictures) waitMade(ctx context.Context, made madeColumn, id string) (store.Row, error) {
	for {
		p.mu.Lock()
		changed, failed := p.changed, p.failed[id]
		p.mu.Unlock()
		row, ok := p.s.Model().Table(made.table).Get(id)
		if !ok || row[made.original] == "" {
			return nil, access.Missing("no such picture")
		}
		if row[made.made] != "" {
			return row, nil
		}
		if failed != nil {
			return nil, errors.New("could not make that picture")
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (p *Pictures) next(urgent bool) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	at := slices.IndexFunc(p.pending, func(id string) bool { return p.urgent[id] == urgent })
	if at < 0 {
		return "", false
	}
	id := p.pending[at]
	p.pending = slices.Delete(p.pending, at, at+1)
	delete(p.waiting, id)
	delete(p.urgent, id)
	return id, true
}

func (p *Pictures) run() {
	go p.work(p.rush, true)
	p.work(p.wake, false)
}

func (p *Pictures) work(w wake, urgent bool) {
	for range w {
		for id, ok := p.next(urgent); ok; id, ok = p.next(urgent) {
			start := time.Now()
			err := p.make(workload.WithInteractive(context.Background(), urgent), id)
			p.mu.Lock()
			if err != nil && !p.waiting[id] {
				p.failed[id] = err
			}
			p.notify()
			p.mu.Unlock()
			if err != nil {
				slog.Error("pictures: make", "row", id, "error", err)
				continue
			}
			slog.Info("pictures: made", "row", id, "took", time.Since(start).Round(time.Millisecond))
		}
	}
}

func cropBox(row store.Row) (image.Rectangle, bool, error) {
	cells := []string{}
	for _, col := range cropColumns {
		cells = append(cells, strings.TrimSpace(row[col]))
	}
	if !slices.ContainsFunc(cells, func(s string) bool { return s != "" }) {
		return image.Rectangle{}, false, nil
	}
	n := [4]int{}
	for i, cell := range cells {
		v, err := strconv.Atoi(cell)
		if err != nil {
			return image.Rectangle{}, false, fmt.Errorf("the crop box %v is not four whole numbers", cells)
		}
		n[i] = v
	}
	return image.Rect(n[0], n[1], n[0]+n[2], n[1]+n[3]), true, nil
}

const contentFolder = "content/"

type madeBytes struct {
	hash, mime string
	size       int
	written    bool
}

func madeOf(content []byte, mimeType string) madeBytes {
	return madeBytes{hash: blob.Hash(content), mime: mimeType, size: len(content)}
}

func (b madeBytes) row() store.Row {
	return store.Row{"hash": b.hash, "blob": contentFolder + b.hash, "mime": b.mime, "size": strconv.Itoa(b.size)}
}

func (b madeBytes) insert(as string) Edit {
	row := map[string]any{}
	for k, v := range b.row() {
		row[k] = v
	}
	return Edit{Insert: "CONTENT", As: as, Row: row}
}

func keepBytes(ctx context.Context, m *Model, bucket *blob.Bucket, mimeType string, content []byte) (madeBytes, error) {
	b := madeOf(content, mimeType)
	if _, held := m.Table("CONTENT").Find(b.hash, mimeType); held {
		return b, nil
	}
	b.written = true
	name := contentFolder + b.hash
	seen := int64(0)
	for {
		_, err := bucket.Put(ctx, name, mimeType, content, seen)
		if !errors.Is(err, blob.ErrChanged) {
			return b, err
		}
		now, err := bucket.Generation(ctx, name)
		if err != nil {
			return b, err
		}
		// An object no row holds may be about to be swept: writing it again moves its generation past the
		// sweep's listing, and so does another writer's write of these same bytes since we last looked.
		if seen != 0 && now != 0 {
			return b, nil
		}
		seen = now
	}
}

func (m *Model) contentBytes(ctx context.Context, bucket *blob.Bucket, id string) ([]byte, string, error) {
	row, ok := m.Table("CONTENT").Get(id)
	if !ok {
		return nil, "", fmt.Errorf("no content %s", id)
	}
	data, _, err := bucket.Get(ctx, row["blob"])
	return data, row["mime"], err
}

func (p *Pictures) make(ctx context.Context, id string) error {
	m := p.s.Model()
	if row, ok := m.Table("PHOTO").Get(id); ok {
		return p.makePhoto(ctx, id, row)
	}
	for _, made := range madeColumns {
		row, ok := m.Table(made.table).Get(id)
		if !ok || row[made.original] == "" {
			continue
		}
		if row[made.made] != "" {
			if madeGIFLarger(m, made, row) {
				if err := p.shrinkMade(ctx, made, id, row); err != nil {
					return err
				}
			}
			continue
		}
		if err := p.makeMade(ctx, made, id, row); err != nil {
			return err
		}
	}
	return nil
}

func (p *Pictures) shrinkMade(ctx context.Context, made madeColumn, id string, row store.Row) error {
	src, _, err := p.s.Model().contentBytes(ctx, p.bucket, row[made.original])
	if err != nil {
		return err
	}
	if !blob.FitsMotion(src) {
		return nil
	}
	out, err := workload.Run(ctx, p.s.Work, func() ([]byte, error) { return blob.ScaledGIF(src) })
	if err != nil {
		return err
	}
	held, ok := p.s.Model().Table("CONTENT").Get(row[made.made])
	if !ok {
		return nil
	}
	madeSize, err := strconv.Atoi(held["size"])
	if err != nil || len(out) >= madeSize {
		return nil
	}
	return p.storeMade(ctx, made, id, row, "image/gif", out)
}

func (p *Pictures) makeMade(ctx context.Context, made madeColumn, id string, row store.Row) error {
	src, declared, err := p.s.Model().contentBytes(ctx, p.bucket, row[made.original])
	if err != nil {
		return err
	}
	var out []byte
	mimeType := "image/jpeg"
	if slices.Contains(movingPictures, made.made) && blob.Animated(src) {
		mimeType = "image/gif"
		out, err = workload.Run(ctx, p.s.Work, func() ([]byte, error) { return blob.ScaledGIF(src) })
	} else if made.made == "pronunciation" {
		mimeType = "audio/mp4"
		audio, _, ok := blob.AudioType(declared)
		if !ok {
			return fmt.Errorf("%s is %s, not a recording type", row[made.original], declared)
		}
		out, err = workload.Run(ctx, p.s.Work, func() ([]byte, error) { return blob.ReencodeRecording(audio, src) })
	} else {
		out, err = workload.Run(ctx, p.s.Work, func() ([]byte, error) {
			picture, kind, err := blob.ReencodePicture(src)
			mimeType = kind
			return picture, err
		})
	}
	if err != nil {
		return err
	}
	return p.storeMade(ctx, made, id, row, mimeType, out)
}

func (p *Pictures) storeMade(ctx context.Context, made madeColumn, id string, row store.Row, mimeType string, out []byte) error {
	kept, err := keepBytes(ctx, p.s.Model(), p.bucket, mimeType, out)
	if err != nil {
		return err
	}
	_, err = p.s.Transact(ctx, access.System("pictures"), func(tx *store.Tx[Model]) error {
		m := p.s.In(tx)
		now, ok := m.Table(made.table).Get(id)
		if !ok || now[made.original] != row[made.original] {
			return nil
		}
		w := &pendingWrites{}
		held, err := w.content(m, kept)
		if err != nil {
			return err
		}
		if now[made.made] == held {
			return nil
		}
		w.add(Edit{Set: id, Cells: map[string]any{made.made: held}})
		_, err = stageEdits(p.s, tx, Env{System: "pictures"}, w.edits, "pictures", true)
		return err
	})
	return err
}

func (p *Pictures) makePhoto(ctx context.Context, id string, row store.Row) error {
	m := p.s.Model()
	src, _, err := m.contentBytes(ctx, p.bucket, row["original"])
	if err != nil {
		return err
	}
	want := map[string]madeBytes{}
	re, err := workload.Run(ctx, p.s.Work, func() ([]byte, error) { return blob.Reencode(src) })
	if err != nil {
		return err
	}
	if want["reencode"], err = keepBytes(ctx, m, p.bucket, "image/jpeg", re); err != nil {
		return err
	}
	shown := re
	box, cropped, err := cropBox(row)
	if err != nil {
		return err
	}
	if cropped {
		if shown, err = workload.Run(ctx, p.s.Work, func() ([]byte, error) { return blob.Crop(re, box) }); err != nil {
			return err
		}
		if want["crop"], err = keepBytes(ctx, m, p.bucket, "image/jpeg", shown); err != nil {
			return err
		}
	}
	thumb, err := workload.Run(ctx, p.s.Work, func() ([]byte, error) { return blob.Thumbnail(shown) })
	if err != nil {
		return err
	}
	if want["thumbnail"], err = keepBytes(ctx, m, p.bucket, "image/jpeg", thumb); err != nil {
		return err
	}
	_, err = p.s.Transact(ctx, access.System("pictures"), func(tx *store.Tx[Model]) error {
		m := p.s.In(tx)
		now, ok := m.Table("PHOTO").Get(id)
		if !ok || slices.ContainsFunc(photoInputs, func(col string) bool { return now[col] != row[col] }) {
			return nil
		}
		w := &pendingWrites{}
		set := map[string]any{}
		for _, col := range photoOutputs {
			v := ""
			if b, ok := want[col]; ok {
				var err error
				if v, err = w.content(m, b); err != nil {
					return err
				}
			}
			if now[col] != v {
				set[col] = v
			}
		}
		if now["ready"] != "Yes" {
			set["ready"] = "Yes"
		}
		if len(set) == 0 {
			return nil
		}
		w.add(Edit{Set: id, Cells: set})
		_, err := stageEdits(p.s, tx, Env{System: "pictures"}, w.edits, "pictures", true)
		return err
	})
	return err
}
