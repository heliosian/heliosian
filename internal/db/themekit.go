package db

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const themeKitDir = "web/gather/themekit/"

func prettyJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	return buf.Bytes(), err
}

func themeKitText() ([]byte, error) {
	page, err := os.ReadFile(themeKitDir + "kit.md")
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(themeKitDir + "examples/*.json")
	if err != nil {
		return nil, err
	}
	var examples strings.Builder
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		d, err := storedDesign(string(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: %v", file, err)
		}
		names, err := pictureNames(d)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", file, err)
		}
		pictures := "It uses no picture files."
		if len(names) > 0 {
			pictures = "Picture files it names: " + strings.Join(names, ", ") + "."
		}
		fmt.Fprintf(&examples, "### %s\n\n%s\n\n```json\n%s\n```\n\n", d["name"], pictures, strings.TrimSpace(string(raw)))
	}
	out := string(page)
	for placeholder, value := range map[string]string{"{{STANDARD}}": strings.TrimSpace(string(themeBaseJSON)), "{{EXAMPLES}}": strings.TrimSpace(examples.String())} {
		if !strings.Contains(out, placeholder) {
			return nil, fmt.Errorf("kit.md has no %s", placeholder)
		}
		out = strings.Replace(out, placeholder, value, 1)
	}
	return []byte(out), nil
}

func (a *InvitationArt) themeKit(w http.ResponseWriter, r *http.Request) {
	text, err := themeKitText()
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="helios-theme-kit.md"`)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(text)
}

func (a *InvitationArt) themePackage(ctx context.Context, m *Model, row store.Row) (map[string][]byte, error) {
	design, err := storedDesign(row["design"])
	if err != nil {
		return nil, err
	}
	pkg := map[string]any{"key": row["key"], "name": row["name"], "blurb": row["blurb"]}
	for k, v := range design {
		pkg[k] = v
	}
	raw, err := prettyJSON(pkg)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"theme.json": raw}
	for _, pic := range m.Table("THEME_PICTURE").Referencing("theme", row["id"]) {
		data, _, err := m.contentBytes(ctx, a.pics.bucket, pic["picture"])
		if err != nil {
			return nil, err
		}
		files[pic["name"]] = data
	}
	return files, nil
}

func (a *InvitationArt) themeDownload(w http.ResponseWriter, r *http.Request) {
	m := a.pics.s.Model()
	row, ok := m.Table("THEME").Get(r.URL.Query().Get("theme"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	files, err := a.themePackage(r.Context(), m, row)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := z.Create(name)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		f.Write(files[name])
	}
	if err := z.Close(); err != nil {
		serve.Error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+row["key"]+`.zip"`)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(buf.Bytes())
}
