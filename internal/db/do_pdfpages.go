package db

import (
	"bytes"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/store"
)

func registerPDFPages(mux *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens) {
	mux.HandleFunc("POST /api/do/pdf-page", formAction(s, tokens, fileLimit+1<<20, "the page", func(r *http.Request, m *Model, env Env, actor access.Actor) (stored, error) {
		if !m.whole(env) {
			return stored{}, access.Forbidden("upload pdf pages in import mode")
		}
		page, err := strconv.Atoi(r.FormValue("page"))
		total, totalErr := strconv.Atoi(r.FormValue("pages"))
		if err != nil || totalErr != nil || page < 1 || total < page {
			return stored{}, access.Invalid("page and pages must name a page from 1 through the total")
		}
		id, original := r.FormValue("document"), r.FormValue("content")
		doc, found := m.Table("DOCUMENT").Get(id)
		content, _ := m.Table("CONTENT").Get(doc["content"])
		if !found || original == "" || doc["content"] != original || baseType(content["mime"]) != pdfType {
			return stored{}, access.Invalid("the document must still hold the pdf drawn")
		}
		file, _, err := r.FormFile("picture")
		if err != nil {
			return stored{}, access.Invalid("the picture is required")
		}
		defer file.Close()
		raw, err := io.ReadAll(file)
		if err != nil {
			return stored{}, access.Invalid("could not read the page")
		}
		if err := blob.Check(raw); err != nil {
			return stored{}, access.Invalid("the page: %v", err)
		}
		if err := s.Work.Do(r.Context(), func() error {
			if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
				return access.Invalid("the page must be a png: %v", err)
			}
			return nil
		}); err != nil {
			return stored{}, err
		}
		kept, err := keepBytes(r.Context(), m, pics.bucket, "image/png", raw)
		if err != nil {
			return stored{}, err
		}
		_, err = s.Transact(r.Context(), actor, func(tx *store.Tx[Model]) error {
			m := s.In(tx)
			if !m.whole(env) {
				return access.Forbidden("upload pdf pages in import mode")
			}
			now, found := m.Table("DOCUMENT").Get(id)
			if !found || now["content"] != original {
				return access.Invalid("the document no longer holds the pdf drawn")
			}
			count := strconv.Itoa(total)
			if now["page_count"] != "" && now["page_count"] != count {
				return access.Invalid("the pdf was previously reported to have %s pages", now["page_count"])
			}
			seen := map[string]bool{}
			existing := ""
			for _, child := range m.Table("DOCUMENT").Referencing("parent", id) {
				if child["relation"] != "page" {
					continue
				}
				seen[child["first_page"]] = true
				if child["first_page"] == strconv.Itoa(page) {
					existing = child["content"]
				}
			}
			if existing != "" {
				old, _ := m.Table("CONTENT").Get(existing)
				if old["hash"] != kept.hash {
					return access.Invalid("page %d already holds different pixels", page)
				}
				return nil
			}
			if page != len(seen)+1 {
				return access.Invalid("upload pdf pages in order; the next page is %d", len(seen)+1)
			}
			if now["rendered"] != "" {
				return access.Invalid("the pdf's pages are already complete")
			}
			at := stamp(time.Now())
			writes := &pendingWrites{}
			content, err := writes.content(m, kept)
			if err != nil {
				return err
			}
			number := strconv.Itoa(page)
			writes.add(Edit{Insert: "DOCUMENT", Row: map[string]any{"parent": id, "relation": "page", "content": content, "first_page": number, "last_page": number, "name": spanName(page, page, total), "order": fmt.Sprintf("%020d1", page), "extracted": at}})
			set := map[string]any{"page_count": count}
			if page == total {
				set["rendered"] = at
			}
			writes.add(Edit{Set: id, Cells: set})
			_, err = stageEdits(s, tx, env, writes.edits, "pdf page", true)
			return err
		})
		if err != nil {
			return stored{}, err
		}
		return stored{Result: []string{id}, Hash: blob.Hash(raw)}, nil
	}))
}
