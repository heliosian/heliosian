package db

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

type themeEdit struct {
	themeUpload
	theme, event string
	copy         bool
}

func readThemeEdit(r *http.Request, m *Model) (themeEdit, error) {
	e := themeEdit{theme: r.FormValue("theme"), event: r.FormValue("event"), copy: r.FormValue("copy") == "yes"}
	if e.event != "" && !e.copy {
		return themeEdit{}, access.Invalid("an event takes a theme's copy, not the theme saved in place")
	}
	e.name, e.blurb = strings.TrimSpace(r.FormValue("name")), strings.TrimSpace(r.FormValue("blurb"))
	if e.name == "" {
		return themeEdit{}, access.Invalid("a theme needs a name")
	}
	d, err := storedDesign(r.FormValue("design"))
	if err != nil {
		return themeEdit{}, access.Invalid("%v", err)
	}
	if err := standardDesign(d); err != nil {
		return themeEdit{}, access.Invalid("%v", err)
	}
	e.design, e.pictures = d, map[string]upload{}
	files, err := droppedFiles(r)
	if err != nil {
		return themeEdit{}, err
	}
	kept := []string{}
	for _, pic := range m.Table("THEME_PICTURE").Referencing("theme", e.theme) {
		kept = append(kept, pic["name"])
	}
	if err := e.withPictures(files, kept); err != nil {
		return themeEdit{}, err
	}
	return e, nil
}

func registerThemeDesign(mux *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens) {
	mux.HandleFunc("POST /api/do/theme-design", func(w http.ResponseWriter, r *http.Request) {
		env, actor, ok := caller(w, r, s.Model(), tokens)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, fileLimit)
		if err := r.ParseMultipartForm(formMemory); err != nil {
			serve.Error(w, r, access.Invalid("send the theme as multipart form data: %v", err))
			return
		}
		e, err := readThemeEdit(r, s.Model())
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		kept := map[string]madeBytes{}
		for name, up := range e.pictures {
			if kept[name], err = keepBytes(r.Context(), s.Model(), pics.bucket, up.mimeType, up.content); err != nil {
				serve.Error(w, r, err)
				return
			}
		}
		design, _ := json.Marshal(e.design)
		named, _ := pictureNames(e.design)
		whole := s.Model().whole(env)
		var ids []string
		_, err = s.Transact(r.Context(), actor, func(tx *store.Tx[Model]) error {
			m := s.In(tx)
			src, found := m.Table("THEME").Get(e.theme)
			if !found || !m.newRun(env).idReadable(e.theme) {
				return access.Missing("no theme %s", e.theme)
			}
			old := map[string]store.Row{}
			for _, pic := range m.Table("THEME_PICTURE").Referencing("theme", src["id"]) {
				old[pic["name"]] = pic
			}
			for _, name := range named {
				if _, ok := kept[name]; !ok && old[name] == nil {
					return access.Invalid("the design names %s; add the picture", name)
				}
			}
			wr := &pendingWrites{}
			cells := map[string]any{"name": e.name, "blurb": e.blurb, "design": string(design)}
			theme := src["id"]
			if e.copy {
				cells["key"], cells["added_by"] = freeThemeKey(m, src["key"], env.Viewer), env.Viewer
				theme = wr.add(Edit{Insert: "THEME", Row: cells})
				for _, name := range named {
					if _, fresh := kept[name]; !fresh && old[name] != nil {
						pic := old[name]
						wr.server(Edit{Insert: "THEME_PICTURE", Row: map[string]any{"theme": theme, "name": name, "original": pic["original"], "picture": pic["picture"]}})
					}
				}
				if e.event != "" {
					g, ok := m.Table("GROUP").Get(e.event)
					if !ok {
						return access.Missing("no event %s", e.event)
					}
					drawn := map[string]any{"theme": theme}
					for _, col := range []string{"envelope", "seal", "liner"} {
						if g[col] == src["id"] {
							drawn[col] = theme
						}
					}
					wr.add(Edit{Set: e.event, Cells: drawn})
				}
			} else {
				admin, err := m.gatherAdmin(r.Context(), env)
				if err != nil {
					return err
				}
				if !admin {
					return access.Forbidden("only Gather's admins save over a theme; save a copy of your own")
				}
				wr.add(Edit{Set: theme, Cells: cells})
				for name, pic := range old {
					if !slices.Contains(named, name) {
						wr.add(Edit{Delete: pic["id"]})
					}
				}
			}
			for name, b := range kept {
				content, err := wr.content(m, b)
				if err != nil {
					return err
				}
				if pic := old[name]; pic != nil && !e.copy {
					if pic["original"] != content {
						wr.add(Edit{Set: pic["id"], Cells: map[string]any{"original": content}, uploaded: content})
					}
					continue
				}
				wr.add(Edit{Insert: "THEME_PICTURE", Row: map[string]any{"theme": theme, "name": name, "original": content}, uploaded: content})
			}
			written, err := stageEdits(s, tx, env, wr.edits, "theme", whole)
			ids = written
			return err
		})
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		slog.InfoContext(r.Context(), "saved a theme's design", "viewer", env.Viewer, "theme", e.theme, "copy", e.copy, "saved", ids[0], "pictures", len(kept))
		serve.Write(w, r, http.StatusOK, stored{Result: ids[:1]})
	})
}
