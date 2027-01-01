package app

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"heliosian/internal/serve"
)

var importMapTag = regexp.MustCompile(`<script type="importmap">(.*?)</script>`)

func versionedSite(t *testing.T) func(path, held string) *httptest.ResponseRecorder {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, body := range map[string]string{
		"web/photos/index.html":            `<head><link rel="stylesheet" href="/style.css"><link rel="modulepreload" href="/app.js"></head><script type="module" src="/app.js"></script>`,
		"web/photos/app.js":                `import './edit.js'; const mark = '/brand/mark.png';`,
		"web/photos/edit.js":               `import {a} from '/shared.js';`,
		"web/photos/style.css":             `body { background: url('/brand/mark.png'); }`,
		"web/common/shared.js":             `export const a = 1;`,
		"web/public/photos/brand/mark.png": "first picture",
	} {
		write(t, name, body)
	}
	mux := http.NewServeMux()
	serve.Pages(mux, "web/photos/index.html", "/{$}")
	site := secure(DevDomain, cacheControl(Versioned("photos", Public("photos", Files("photos", mux)))))
	return func(path, held string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "https://photos.heliosiandev.com"+path, nil)
		r.Header.Set("Accept", "text/html,*/*")
		if held != "" {
			r.Header.Set("If-None-Match", held)
		}
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, r)
		return rec
	}
}

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func importsOf(t *testing.T, page *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	m := importMapTag.FindStringSubmatch(page.Body.String())
	if m == nil {
		t.Fatalf("no import map in %s", page.Body)
	}
	sum := sha256.Sum256([]byte(m[1]))
	if want := "script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "' "; !strings.Contains(page.Header().Get("Content-Security-Policy"), want) {
		t.Errorf("the policy doesn't admit the import map: %s", page.Header().Get("Content-Security-Policy"))
	}
	var listed struct{ Imports map[string]string }
	if err := json.Unmarshal([]byte(m[1]), &listed); err != nil {
		t.Fatal(err)
	}
	return listed.Imports
}

func TestAChangedScriptGetsANewAddress(t *testing.T) {
	get := versionedSite(t)
	page := get("/", "")
	before := importsOf(t, page)
	if strings.Index(page.Body.String(), "importmap") > strings.Index(page.Body.String(), "modulepreload") {
		t.Error("the import map comes after a module")
	}
	for _, want := range []string{`rel="modulepreload" href="` + before["/app.js"] + `"`, `type="module" src="` + before["/app.js"] + `"`, `href="/style.css?v=`} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("page lacks %s: %s", want, page.Body)
		}
	}
	if again := get("/", page.Header().Get("ETag")); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("an unchanged page: %d", again.Code)
	}
	write(t, "web/photos/edit.js", `import {a} from '/shared.js'; a;`)
	changed := get("/", page.Header().Get("ETag"))
	if changed.Code != http.StatusOK {
		t.Fatalf("after a script changed the page is %d", changed.Code)
	}
	after := importsOf(t, changed)
	if after["/edit.js"] == before["/edit.js"] || after["/app.js"] != before["/app.js"] || after["/shared.js"] != before["/shared.js"] {
		t.Errorf("before %v, after %v", before, after)
	}
}

func TestOnlyTheCurrentVersionIsKept(t *testing.T) {
	get := versionedSite(t)
	at := importsOf(t, get("/", ""))["/edit.js"]
	if rec := get(at, ""); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != keptForGood {
		t.Errorf("%s: %d %q", at, rec.Code, rec.Header().Get("Cache-Control"))
	}
	for _, path := range []string{"/edit.js", "/edit.js?v=0000000000"} {
		if rec := get(path, ""); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	plain := get("/edit.js", "")
	if again := get("/edit.js", plain.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Errorf("an unchanged script: %d", again.Code)
	}
}

func TestAChangedPictureReachesWhatNamesIt(t *testing.T) {
	get := versionedSite(t)
	page := get("/", "")
	script, style := get("/app.js", "").Body.String(), get("/style.css", "").Body.String()
	for _, body := range []string{script, style} {
		if !strings.Contains(body, "/brand/mark.png?v=") {
			t.Errorf("no version on the picture in %s", body)
		}
	}
	write(t, "web/public/photos/brand/mark.png", "second picture")
	if get("/app.js", "").Body.String() == script || get("/style.css", "").Body.String() == style {
		t.Error("the picture kept its address")
	}
	if importsOf(t, get("/", ""))["/app.js"] == importsOf(t, page)["/app.js"] {
		t.Error("the script naming the picture kept its address")
	}
}
