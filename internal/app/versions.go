package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"heliosian/internal/logging"
)

const (
	versionLength = 10
	keptForGood   = "private, max-age=31536000, immutable"
)

var (
	linkedAsset = regexp.MustCompile(`((?:src|href)=")(/[\w./-]+\.\w+)(")`)
	styledAsset = regexp.MustCompile(`(url\(['"]?)(/[\w./-]+\.\w+)(['"]?\))`)
	quotedImage = regexp.MustCompile(`(['"])(/[\w./-]+\.(?:png|jpg|webp|svg))(['"])`)
	firstModule = regexp.MustCompile(`<link rel="modulepreload"|<script`)
)

type asset struct {
	version string
	body    []byte
}

type assetSet struct {
	print     string
	files     map[string]asset
	importMap []byte
	policy    string
}

func (s *assetSet) stamp(body []byte, refs *regexp.Regexp) []byte {
	return refs.ReplaceAllFunc(body, func(found []byte) []byte {
		m := refs.FindSubmatch(found)
		a, ok := s.files[string(m[2])]
		if !ok {
			return found
		}
		return joined(m[1], m[2], []byte("?v="+a.version), m[3])
	})
}

func joined(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

func (s *assetSet) page(body []byte) []byte {
	out := s.stamp(s.stamp(body, linkedAsset), styledAsset)
	if !bytes.Contains(out, []byte(`type="module"`)) {
		return out
	}
	at := firstModule.FindIndex(out)[0]
	return joined(out[:at], []byte(`<script type="importmap">`), s.importMap, []byte("</script>\n"), out[at:])
}

func contentVersion(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])[:versionLength]
}

type assets struct {
	roots []string
	mu    sync.Mutex
	set   *assetSet
}

func (a *assets) current() *assetSet {
	a.mu.Lock()
	defer a.mu.Unlock()
	names := map[string]string{}
	print := sha256.New()
	for _, root := range a.roots {
		err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
			if os.IsNotExist(err) && name == root {
				return nil
			}
			if err != nil || d.IsDir() || path.Ext(name) == ".html" {
				return err
			}
			url := filepath.ToSlash(strings.TrimPrefix(name, root))
			if _, shadowed := names[url]; shadowed {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			names[url] = name
			print.Write([]byte(name + info.ModTime().String() + "\n"))
			return nil
		})
		if err != nil {
			logging.Fatal("list web files", "root", root, "error", err)
		}
	}
	now := hex.EncodeToString(print.Sum(nil))
	if a.set == nil || a.set.print != now {
		a.set = readAssets(names, now)
	}
	return a.set
}

func readAssets(names map[string]string, print string) *assetSet {
	set := &assetSet{print: print, files: map[string]asset{}}
	text := map[string]*regexp.Regexp{".css": styledAsset, ".js": quotedImage}
	read := map[string][]byte{}
	for url, name := range names {
		body, err := os.ReadFile(name)
		if err != nil {
			logging.Fatal("read web file", "name", name, "error", err)
		}
		if text[path.Ext(url)] != nil {
			read[url] = body
			continue
		}
		set.files[url] = asset{version: contentVersion(body)}
	}
	stamped := map[string]asset{}
	for url, body := range read {
		body = set.stamp(body, text[path.Ext(url)])
		stamped[url] = asset{version: contentVersion(body), body: body}
	}
	imports := map[string]string{}
	for url, a := range stamped {
		set.files[url] = a
		if path.Ext(url) == ".js" {
			imports[url] = url + "?v=" + a.version
		}
	}
	listed, err := json.Marshal(map[string]any{"imports": imports})
	if err != nil {
		logging.Fatal("write import map", "error", err)
	}
	sum := sha256.Sum256(listed)
	set.importMap = listed
	set.policy = "script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	return set
}

type versionedWriter struct {
	http.ResponseWriter
	r       *http.Request
	set     *assetSet
	asset   asset
	known   bool
	held    string
	decided bool
	drop    bool
	page    *bytes.Buffer
}

func (w *versionedWriter) WriteHeader(status int) {
	if w.decided {
		return
	}
	w.decided = true
	h := w.Header()
	switch {
	case status != http.StatusOK:
	case w.known:
		if w.r.URL.Query().Get("v") == w.asset.version {
			h.Set("Cache-Control", keptForGood)
		}
		if w.asset.body != nil {
			w.drop = true
			w.send(w.asset.body, w.asset.version)
			return
		}
		if w.fresh(h.Get("ETag")) {
			w.drop = true
			return
		}
	case strings.HasPrefix(h.Get("Content-Type"), "text/html"):
		w.page = &bytes.Buffer{}
		return
	case w.fresh(h.Get("ETag")):
		w.drop = true
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *versionedWriter) fresh(etag string) bool {
	if etag == "" || !strings.Contains(w.held, etag) {
		return false
	}
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(http.StatusNotModified)
	return true
}

func (w *versionedWriter) send(body []byte, version string) {
	w.Header().Del("Content-Length")
	w.Header().Del("Accept-Ranges")
	if w.Header().Get("ETag") != "" {
		w.Header().Set("ETag", `"`+version+`"`)
		if w.fresh(`"` + version + `"`) {
			return
		}
	}
	w.ResponseWriter.WriteHeader(http.StatusOK)
	if w.r.Method != http.MethodHead {
		w.ResponseWriter.Write(body)
	}
}

func (w *versionedWriter) Write(b []byte) (int, error) {
	if !w.decided {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.page != nil {
		return w.page.Write(b)
	}
	if w.drop {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

func (w *versionedWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *versionedWriter) finish() {
	if w.page == nil {
		return
	}
	h := w.Header()
	body := w.set.page(w.page.Bytes())
	if bytes.Contains(body, w.set.importMap) {
		h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "script-src 'self'", w.set.policy, 1))
	}
	w.send(body, contentVersion(body))
}

func Versioned(app string, next http.Handler) http.Handler {
	files := &assets{roots: []string{"web/public/" + app, "web/public/common", "web/" + app, "web/common"}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		set := files.current()
		known, ok := set.files[r.URL.Path]
		if !ok && !strings.Contains(r.Header.Get("Accept"), "text/html") {
			next.ServeHTTP(w, r)
			return
		}
		vw := &versionedWriter{ResponseWriter: w, r: r, set: set, asset: known, known: ok, held: r.Header.Get("If-None-Match")}
		plain := r.Clone(r.Context())
		plain.Header.Del("If-None-Match")
		next.ServeHTTP(vw, plain)
		vw.finish()
	})
}
