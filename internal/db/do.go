package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/cells"
	"heliosian/internal/store"
)

const (
	photoLimit      = 30 << 20
	fileLimit       = 200 << 20
	formMemory      = 32 << 20
	thumbnailUpload = 20 << 20
)

type stored struct {
	Result []string `json:"result"`
	Hash   string   `json:"hash"`
}

func registerDo(mux *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens) {
	registerPDFPages(mux, s, pics, tokens)
	registerWiki(mux, s, pics, tokens)
	registerSubscription(mux, s, tokens)
	registerThemeUpload(mux, s, pics, tokens)
	registerThemeDesign(mux, s, pics, tokens)
	mux.HandleFunc("POST /api/do/photo", formAction(s, tokens, photoLimit, "the photo", func(r *http.Request, m *Model, env Env, actor access.Actor) (stored, error) {
		of := map[string]string{}
		for _, col := range []string{"person", "group", "document", "highlight"} {
			if v := r.FormValue(col); v != "" {
				of[col] = v
			}
		}
		if len(of) != 1 {
			return stored{}, access.Invalid("a photo is of a person, a group or a wiki page, or an event's highlight: send one of them")
		}
		box, err := formBox(r)
		if err != nil {
			return stored{}, err
		}
		row := store.Row{}
		maps.Copy(row, of)
		maps.Copy(row, box)
		if err := m.Authorize(env, Change{Table: "PHOTO", New: row}); err != nil {
			return stored{}, err
		}
		img, err := pictureOf(r, m, "photo")
		if err != nil {
			return stored{}, err
		}
		if photo, hash, ok := m.pagePhoto(of["document"], img); ok {
			return stored{Result: []string{photo}, Hash: hash}, nil
		}
		cells := map[string]any{}
		for k, v := range row {
			cells[k] = v
		}
		switch {
		case of["highlight"] != "":
			cells["order"] = m.nextHighlightOrder(of["highlight"])
		case of["document"] == "":
			cells["order"] = m.firstOrder(of["person"], of["group"])
		}
		ids, hash, err := writeUpload(r.Context(), s, pics, actor, env, img, func(content string) Edit {
			cells["original"] = content
			return Edit{Insert: "PHOTO", Row: cells}
		})
		if err != nil {
			return stored{}, err
		}
		slog.InfoContext(r.Context(), "added a photo", "viewer", env.Viewer, "of", of, "photo", ids[len(ids)-1], "hash", hash)
		return stored{Result: ids[len(ids)-1:], Hash: hash}, nil
	}))
	mux.HandleFunc("POST /api/do/flyer", setAction(s, pics, tokens, "the flyer", func(r *http.Request) (cellKey, error) {
		return cellKey{table: "GROUP", id: r.FormValue("group"), column: "flyer_original"}, nil
	}, func(r *http.Request, m *Model) (upload, error) {
		return pictureOf(r, m, "flyer")
	}))
	readPicture := func(r *http.Request, m *Model) (upload, error) {
		return pictureOf(r, m, "picture")
	}
	mux.HandleFunc("POST /api/do/share-picture", setAction(s, pics, tokens, "the picture", func(r *http.Request) (cellKey, error) {
		return cellKey{table: "GROUP", id: r.FormValue("group"), column: "share_picture_original"}, nil
	}, readPicture))
	mux.HandleFunc("POST /api/do/design-picture", setAction(s, pics, tokens, "the picture", func(r *http.Request) (cellKey, error) {
		part := r.FormValue("part")
		if part != "card" && part != "backdrop" {
			return cellKey{}, access.Invalid("part is card or backdrop, not %q", part)
		}
		return cellKey{table: "GROUP", id: r.FormValue("group"), column: part + "_picture_original"}, nil
	}, readPicture))
	mux.HandleFunc("POST /api/do/page-picture", setAction(s, pics, tokens, "the picture", func(r *http.Request) (cellKey, error) {
		return cellKey{table: "INVITE_PAGE", id: r.FormValue("page"), column: "picture_original"}, nil
	}, readPicture))
	mux.HandleFunc("POST /api/do/pronunciation", setAction(s, pics, tokens, "the recording", func(r *http.Request) (cellKey, error) {
		person, group := r.FormValue("person"), r.FormValue("group")
		if (person == "") == (group == "") {
			return cellKey{}, access.Invalid("a recording is of a person or of a family: send one of them")
		}
		if group != "" {
			return cellKey{table: "GROUP", id: group, column: "pronunciation_original"}, nil
		}
		return cellKey{table: "PERSON", id: person, column: "pronunciation_original"}, nil
	}, func(r *http.Request, _ *Model) (upload, error) {
		return readRecording(r)
	}))
	mux.HandleFunc("POST /api/do/file", formAction(s, tokens, fileLimit, "the file", func(r *http.Request, m *Model, env Env, actor access.Actor) (stored, error) {
		file, header, err := r.FormFile("file")
		if err != nil {
			return stored{}, access.Invalid("the file is required")
		}
		defer file.Close()
		content, err := io.ReadAll(file)
		if err != nil {
			return stored{}, access.Invalid("could not read the file")
		}
		mimeType := baseType(header.Header.Get("Content-Type"))
		if mimeType == "" || mimeType == "application/octet-stream" {
			mimeType = baseType(http.DetectContentType(content))
		}
		var root map[string]any
		var sentTo []string
		if mimeType == "message/rfc822" {
			root, sentTo, err = m.mailRoot(content)
		} else {
			root, err = fileRoot(r, mimeType)
			sentTo = r.MultipartForm.Value["sent_to"]
		}
		if err != nil {
			return stored{}, access.Invalid("%v", err)
		}
		document, hash, err := storeRoot(r.Context(), s, pics, actor, env, content, mimeType, root, sentTo, strings.TrimSpace(r.FormValue("supersedes")))
		if err != nil {
			return stored{}, err
		}
		slog.InfoContext(r.Context(), "added a file", "viewer", env.Viewer, "document", document, "hash", hash, "kind", root["kind"], "mime", mimeType)
		return stored{Result: []string{document}, Hash: hash}, nil
	}))
	mux.HandleFunc("POST /api/do/person-at", modelAction(s, tokens, func(_ context.Context, m *Model, _ Env, _ access.Actor, ask struct {
		Address string `json:"address"`
	}) (map[string]string, error) {
		return map[string]string{"person": m.personAt(ask.Address)}, nil
	}))
	mux.HandleFunc("POST /api/do/fetched", formAction(s, tokens, fetchLimit+1<<20, "what was fetched", func(r *http.Request, m *Model, env Env, actor access.Actor) (fetchedAnswer, error) {
		id := r.FormValue("document")
		doc, found := m.Table("DOCUMENT").Get(id)
		if !found || !slices.Contains(fetchedRelations, doc["relation"]) || doc["url"] == "" || doc["content"] != "" {
			return fetchedAnswer{}, access.Invalid("%q is not an image or a link still to fetch", id)
		}
		answer, err := storeFetched(r, s, pics, actor, env, id, doc["relation"])
		if err != nil {
			return fetchedAnswer{}, err
		}
		slog.InfoContext(r.Context(), "filled a linked document", "viewer", env.Viewer, "document", id, "hash", answer.Hash, "fetch", answer.Fetch, "why", answer.Why)
		return answer, nil
	}))
	mux.HandleFunc("POST /api/do/thumbnail", formAction(s, tokens, thumbnailUpload+1<<20, "the picture", func(r *http.Request, m *Model, env Env, actor access.Actor) (stored, error) {
		id := r.FormValue("document")
		doc, found := m.Table("DOCUMENT").Get(id)
		if !found || doc["content"] == "" || (doc["thumbnailed"] != "" && doc["thumbnail"] != "") {
			return stored{}, access.Invalid("%q is not a document still to thumbnail", id)
		}
		updated := maps.Clone(doc)
		updated["thumbnail"], updated["thumbnailed"] = "upload", "upload"
		if err := m.Authorize(env, Change{Table: "DOCUMENT", Old: doc, New: updated, uploaded: "upload"}); err != nil {
			return stored{}, err
		}
		if drawn := r.FormValue("content"); drawn != doc["content"] {
			return stored{}, access.Invalid("%q holds %q now, not the %q drawn", id, doc["content"], drawn)
		}
		file, _, err := r.FormFile("picture")
		if err != nil {
			return stored{}, access.Invalid("the picture is required")
		}
		defer file.Close()
		picture, err := io.ReadAll(file)
		if err != nil {
			return stored{}, access.Invalid("could not read the picture")
		}
		thumb, err := blob.Thumbnail(picture)
		if err != nil {
			return stored{}, access.Invalid("the picture: %v", err)
		}
		if err := saveThumbnail(r.Context(), s, pics.bucket, actor, env, doc, thumb, m.whole(env)); err != nil {
			return stored{}, err
		}
		slog.InfoContext(r.Context(), "added a thumbnail", "viewer", env.Viewer, "document", id, "bytes", len(thumb))
		return stored{Result: []string{id}, Hash: blob.Hash(thumb)}, nil
	}))
}

type fetchedAnswer struct {
	Result []string `json:"result"`
	Hash   string   `json:"hash,omitempty"`
	Fetch  string   `json:"fetch,omitempty"`
	Why    string   `json:"why,omitempty"`
}

func storeFetched(r *http.Request, s *Store, pics *Pictures, actor access.Actor, env Env, id, relation string) (fetchedAnswer, error) {
	stop := func(why, reason string) (fetchedAnswer, error) {
		if _, err := Write(r.Context(), s, actor, env, Batch{Batch: []Edit{{Set: id, Cells: map[string]any{"fetch": why}}}}); err != nil {
			return fetchedAnswer{}, err
		}
		return fetchedAnswer{Result: []string{id}, Fetch: why, Why: reason}, nil
	}
	file, _, err := r.FormFile("body")
	if err != nil {
		return fetchedAnswer{}, access.Invalid("the body is required")
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return fetchedAnswer{}, access.Invalid("could not read the body")
	}
	if len(content) > fetchLimit {
		return stop("refused", fmt.Sprintf("larger than %d bytes", fetchLimit))
	}
	mimeType, err := keptBody(relation, content)
	if err != nil {
		return stop("refused", err.Error())
	}
	made := madeOf(content, mimeType)
	m := s.Model()
	if _, found := m.Table("CONTENT").Find(made.hash, mimeType); !found {
		if err := m.Authorize(env, Change{Table: "CONTENT", New: made.row()}); err != nil {
			return fetchedAnswer{}, err
		}
	}
	kept, err := keepBytes(r.Context(), m, pics.bucket, mimeType, content)
	if err != nil {
		return fetchedAnswer{}, err
	}
	whole := m.whole(env)
	_, err = s.Transact(r.Context(), actor, func(tx *store.Tx[Model]) error {
		w := &pendingWrites{}
		held, err := w.content(s.In(tx), kept)
		if err != nil {
			return err
		}
		w.add(Edit{Set: id, Cells: map[string]any{"fetch": "", "content": held}})
		_, err = stageEdits(s, tx, env, w.edits, "fetched", whole)
		return err
	})
	if err != nil {
		return fetchedAnswer{}, err
	}
	return fetchedAnswer{Result: []string{id}, Hash: made.hash}, nil
}

func fileRoot(r *http.Request, mimeType string) (map[string]any, error) {
	kind := strings.TrimSpace(r.FormValue("kind"))
	switch kind {
	case "":
		kind = "file"
	case "calendar":
		if mimeType != pdfType {
			return nil, fmt.Errorf("the year calendar is a pdf, not %s", mimeType)
		}
	default:
		return nil, fmt.Errorf("kind %q is not calendar", kind)
	}
	address, published := strings.TrimSpace(r.FormValue("url")), strings.TrimSpace(r.FormValue("published"))
	if address == "" {
		return nil, fmt.Errorf("a file needs the url it came from")
	}
	if published != "" {
		if _, err := time.ParseInLocation(cells.StampFormat, published, School); err != nil {
			return nil, fmt.Errorf("published %q is not a moment like %s", published, cells.StampFormat)
		}
	}
	root := map[string]any{"kind": kind, "url": address, "published": published}
	if name := strings.TrimSpace(r.FormValue("name")); name != "" {
		root["name"] = name
	}
	return root, nil
}

func storeRoot(ctx context.Context, s *Store, pics *Pictures, actor access.Actor, env Env, content []byte, mimeType string, root map[string]any, sentTo []string, supersedes string) (string, string, error) {
	made := madeOf(content, mimeType)
	hash := made.hash
	m := s.Model()
	if err := m.Authorize(env, Change{Table: "DOCUMENT", New: store.Row{"kind": root["kind"].(string)}}); err != nil {
		return "", "", err
	}
	if supersedes != "" {
		old, ok := m.Table("DOCUMENT").Get(supersedes)
		if !ok {
			return "", "", access.Invalid("no document %s to supersede", supersedes)
		}
		if old["kind"] != root["kind"] || old["parent"] != "" || mimeType == "message/rfc822" {
			return "", "", access.Invalid("supersedes must name a root of the same kind as the imported file")
		}
	}
	existing, found := m.Table("CONTENT").Find(hash, mimeType)
	if found {
		for _, row := range m.Table("DOCUMENT").Referencing("content", existing["id"]) {
			if row["parent"] != "" || row["kind"] != root["kind"] || (mimeType != "message/rfc822" && row["url"] != root["url"]) {
				continue
			}
			return row["id"], hash, addSentTo(ctx, s, actor, env, row["id"], sentTo, supersedes)
		}
	}
	edits := []Edit{}
	root["content"] = existing["id"]
	if !found {
		if err := m.Authorize(env, Change{Table: "CONTENT", New: made.row()}); err != nil {
			return "", "", err
		}
		if _, err := keepBytes(ctx, m, pics.bucket, mimeType, content); err != nil {
			return "", "", err
		}
		edits = append(edits, made.insert("content"))
		root["content"] = "@content"
	}
	edits = append(edits, Edit{Insert: "DOCUMENT", As: "document", Row: root})
	at := len(edits) - 1
	for _, group := range sentTo {
		edits = append(edits, Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": "@document", "group": group, "relation": "sent_to"}})
	}
	if supersedes != "" {
		edits = append(edits, Edit{Set: supersedes, Cells: map[string]any{"superseded_by": "@document"}})
	}
	ids, err := Write(ctx, s, actor, env, Batch{Batch: edits})
	if err != nil {
		return "", "", err
	}
	return ids[at], hash, nil
}

func addSentTo(ctx context.Context, s *Store, actor access.Actor, env Env, document string, sentTo []string, supersedes string) error {
	held := map[string]bool{}
	for _, group := range s.Model().sentTo(document) {
		held[group] = true
	}
	edits := []Edit{}
	for _, group := range sentTo {
		if !held[group] {
			edits = append(edits, Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": document, "group": group, "relation": "sent_to"}})
		}
	}
	if supersedes != "" && supersedes != document {
		previous, _ := s.Model().Table("DOCUMENT").Get(document)
		if previous["superseded_by"] == supersedes {
			edits = append(edits, Edit{Set: document, Cells: map[string]any{"superseded_by": ""}})
		}
		edits = append(edits, Edit{Set: supersedes, Cells: map[string]any{"superseded_by": document}})
	}
	if len(edits) == 0 {
		return nil
	}
	_, err := Write(ctx, s, actor, env, Batch{Batch: edits})
	return err
}

func FileMail(ctx context.Context, s *Store, pics *Pictures, raw []byte) (string, error) {
	m := s.Model()
	root, sentTo, err := m.mailRoot(raw)
	if errors.Is(err, errLoopMail) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	env := Env{System: "mail", Now: time.Now()}
	sender, err := senderOf(raw)
	if err != nil {
		return "", err
	}
	copied, err := m.copyOf(ctx, pics.bucket, root["name"].(string), root["published"].(string), sender)
	if err != nil {
		return "", err
	}
	if copied != "" {
		slog.InfoContext(ctx, "filed mail: a copy of mail already filed", "document", copied, "groups", len(sentTo))
		return copied, addSentTo(ctx, s, access.System(env.System), env, copied, sentTo, "")
	}
	document, hash, err := storeRoot(ctx, s, pics, access.System(env.System), env, raw, "message/rfc822", root, sentTo, "")
	if err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "filed mail", "document", document, "hash", hash, "groups", len(sentTo))
	return document, nil
}

type upload struct {
	content  []byte
	mimeType string
	held     string
}

func pictureOf(r *http.Request, m *Model, field string) (upload, error) {
	id := r.FormValue("stock")
	if id == "" {
		return readImage(r, field)
	}
	row, ok := m.Table("STOCK").Get(id)
	if !ok || row["picture"] == "" {
		return upload{}, access.Invalid("%q is no stock picture someone picked", id)
	}
	return upload{held: row["picture"]}, nil
}

func readImage(r *http.Request, field string) (upload, error) {
	file, _, err := r.FormFile(field)
	if err != nil {
		return upload{}, access.Invalid("the %s is required", field)
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return upload{}, access.Invalid("could not read the %s", field)
	}
	mimeType := http.DetectContentType(content)
	if _, ok := blob.ImageExtensions[mimeType]; !ok {
		return upload{}, access.Invalid("%s is not a supported %s", mimeType, field)
	}
	if err := blob.Check(content); err != nil {
		return upload{}, access.Invalid("could not read the %s: %v", field, err)
	}
	return upload{content: content, mimeType: mimeType}, nil
}

func readRecording(r *http.Request) (upload, error) {
	file, header, err := r.FormFile("recording")
	if err != nil {
		return upload{}, access.Invalid("the recording is required")
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil || len(content) == 0 {
		return upload{}, access.Invalid("could not read the recording")
	}
	declared := header.Header.Get("Content-Type")
	mimeType, _, ok := blob.AudioType(declared)
	if !ok {
		return upload{}, access.Invalid("%s is not a supported recording", declared)
	}
	return upload{content: content, mimeType: mimeType}, nil
}

func (m *Model) pagePhoto(document string, up upload) (string, string, bool) {
	if document == "" {
		return "", "", false
	}
	content, ok := m.Table("CONTENT").Get(up.held)
	if !ok {
		content, ok = m.Table("CONTENT").Find(blob.Hash(up.content), up.mimeType)
	}
	if !ok {
		return "", "", false
	}
	photo, ok := m.Table("PHOTO").Find("", "", document, "", content["id"])
	return photo["id"], content["hash"], ok
}

func writeUpload(ctx context.Context, s *Store, pics *Pictures, actor access.Actor, env Env, up upload, edit func(content string) Edit) ([]string, string, error) {
	attach := func(content string) Edit {
		e := edit(content)
		e.uploaded = content
		return e
	}
	if up.held != "" {
		row, _ := s.Model().Table("CONTENT").Get(up.held)
		ids, err := Write(ctx, s, actor, env, Batch{Batch: []Edit{attach(up.held)}})
		return ids, row["hash"], err
	}
	kept, err := keepBytes(ctx, s.Model(), pics.bucket, up.mimeType, up.content)
	if err != nil {
		return nil, "", err
	}
	whole := s.Model().whole(env)
	var ids []string
	_, err = s.Transact(ctx, actor, func(tx *store.Tx[Model]) error {
		w := &pendingWrites{}
		content, err := w.content(s.In(tx), kept)
		if err != nil {
			return err
		}
		w.add(attach(content))
		written, err := stageEdits(s, tx, env, w.edits, "batch", whole)
		ids = written
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return ids, kept.hash, nil
}

func setAction(s *Store, pics *Pictures, tokens auth.Tokens, what string, cellOf func(*http.Request) (cellKey, error), read func(*http.Request, *Model) (upload, error)) http.HandlerFunc {
	return formAction(s, tokens, photoLimit, what, func(r *http.Request, m *Model, env Env, actor access.Actor) (stored, error) {
		cell, err := cellOf(r)
		if err != nil {
			return stored{}, err
		}
		old, found := m.Shown(cell.table).Get(cell.id)
		if !found {
			return stored{}, access.Invalid("no %s %s", cell.table, cell.id)
		}
		updated := maps.Clone(old)
		updated[cell.column] = "upload"
		if err := m.Authorize(env, Change{Table: cell.table, Old: old, New: updated, uploaded: "upload"}); err != nil {
			return stored{}, err
		}
		up, err := read(r, m)
		if err != nil {
			return stored{}, err
		}
		ids, hash, err := writeUpload(r.Context(), s, pics, actor, env, up, func(content string) Edit {
			return Edit{Set: cell.id, Cells: map[string]any{cell.column: content}}
		})
		if err != nil {
			return stored{}, err
		}
		slog.InfoContext(r.Context(), "set an upload", "viewer", env.Viewer, "of", cell.id, "column", cell.column, "hash", hash)
		return stored{Result: ids[len(ids)-1:], Hash: hash}, nil
	})
}

func formBox(r *http.Request) (store.Row, error) {
	names := cropColumns
	values := []string{}
	for _, name := range names {
		values = append(values, strings.TrimSpace(r.FormValue(name)))
	}
	if !slices.ContainsFunc(values, func(v string) bool { return v != "" }) {
		return store.Row{}, nil
	}
	out := store.Row{}
	for i, v := range values {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || (i >= 2 && n == 0) {
			return nil, access.Invalid("a crop box is %s, whole numbers with a width and height above zero", strings.Join(names, ", "))
		}
		out[names[i]] = v
	}
	return out, nil
}

func (m *Model) firstOrder(person, group string) string {
	of, id := "person", person
	if group != "" {
		of, id = "group", group
	}
	first := ""
	for _, row := range m.Table("PHOTO").Referencing(of, id) {
		if o := row["order"]; o != "" && (first == "" || o < first) {
			first = o
		}
	}
	return store.Before(first)
}
