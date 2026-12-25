package intercept

import (
	"bytes"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/jpeg"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"heliosian/internal/googlephotos"
	"heliosian/internal/logging"
)

const SamplePhotos = 8

type samplePick struct {
	googlephotos.Session
	picked []int
}

type samplePhotos struct {
	page     string
	mu       sync.Mutex
	sessions map[string]*samplePick
	next     int
}

func Photos() (accounts, picker http.Handler) {
	s := &samplePhotos{sessions: map[string]*samplePick{}}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		logging.Fatal("intercept: listen for the sample google photos pages", "error", err)
	}
	s.page = "http://" + listener.Addr().String()
	pages := http.NewServeMux()
	pages.HandleFunc("GET /o/oauth2/v2/auth", s.consent)
	pages.HandleFunc("GET /pick/{id}", s.pickerPage)
	pages.HandleFunc("GET /pick/{id}/autoclose", s.pickerPage)
	pages.HandleFunc("POST /pick/{id}", s.choose)
	pages.HandleFunc("POST /pick/{id}/autoclose", s.choose)
	pages.HandleFunc("GET /picture/{n}", s.picture)
	go func() {
		logging.Fatal("intercept: serve the sample google photos pages", "error", http.Serve(listener, pages))
	}()
	login := http.NewServeMux()
	login.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"authorization_endpoint": s.page + "/o/oauth2/v2/auth"})
	})
	api := http.NewServeMux()
	api.HandleFunc("POST /v1/sessions", s.create)
	api.HandleFunc("GET /v1/sessions/{id}", s.get)
	api.HandleFunc("DELETE /v1/sessions/{id}", s.remove)
	api.HandleFunc("GET /v1/mediaItems", s.items)
	api.HandleFunc("GET /sample/{file}", s.download)
	return login, api
}

func bearer(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sample-") {
		http.Error(w, `{"error":{"code":401,"message":"Request had invalid authentication credentials."}}`, http.StatusUnauthorized)
		return false
	}
	return true
}

var consentPage = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Sample Google sign-in</title>
<style>body{font:16px/1.5 system-ui,sans-serif;margin:0;background:#f1f3f4;color:#202124}main{max-width:420px;margin:48px auto;background:#fff;border-radius:12px;padding:32px;box-shadow:0 1px 3px rgba(0,0,0,.2)}
h1{font-size:22px;font-weight:500;margin:0 0 12px}p{margin:0 0 16px}.note{font-size:13px;color:#5f6368}a.b{display:inline-block;padding:10px 22px;border-radius:20px;text-decoration:none;margin-right:8px}
.allow{background:#1a73e8;color:#fff}.cancel{color:#1a73e8}</style></head>
<body><main><h1>Sample Google sign-in</h1><p>Helios wants to see the photos and videos you pick in Google Photos.</p>
<p class="note">This is the dev server's stand-in for Google; nothing leaves this computer.</p>
<a class="b allow" href="{{.Allow}}">Allow</a><a class="b cancel" href="{{.Cancel}}">Cancel</a></main></body></html>`))

func (s *samplePhotos) consent(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back := q.Get("redirect_uri")
	if back == "" || q.Get("response_type") != "token" || q.Get("scope") != googlephotos.Scope {
		http.Error(w, "Error 400: invalid_request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.next++
	token := fmt.Sprintf("sample-%d", s.next)
	s.mu.Unlock()
	allow := url.Values{"access_token": {token}, "token_type": {"Bearer"}, "expires_in": {"3599"}, "scope": {googlephotos.Scope}, "state": {q.Get("state")}}
	cancel := url.Values{"error": {"access_denied"}, "state": {q.Get("state")}}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := consentPage.Execute(w, map[string]template.URL{"Allow": template.URL(back + "#" + allow.Encode()), "Cancel": template.URL(back + "#" + cancel.Encode())}); err != nil {
		slog.Error("intercepted google photos: draw the sample sign-in", "error", err)
	}
}

func (s *samplePhotos) create(w http.ResponseWriter, r *http.Request) {
	if !bearer(w, r) {
		return
	}
	s.mu.Lock()
	s.next++
	id := fmt.Sprintf("sample-session-%d", s.next)
	pick := &samplePick{Session: googlephotos.Session{ID: id, Picker: s.page + "/pick/" + id, Polling: googlephotos.Polling{Interval: "1s", Timeout: "600s"}}}
	s.sessions[id] = pick
	session := pick.Session
	s.mu.Unlock()
	slog.Info("intercepted google photos: opened a sample picker", "session", id, "url", session.Picker)
	writeJSON(w, session)
}

func (s *samplePhotos) session(w http.ResponseWriter, id string) (*samplePick, bool) {
	pick, ok := s.sessions[id]
	if !ok {
		http.Error(w, `{"error":{"code":404,"message":"Session not found."}}`, http.StatusNotFound)
	}
	return pick, ok
}

func (s *samplePhotos) get(w http.ResponseWriter, r *http.Request) {
	if !bearer(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if pick, ok := s.session(w, r.PathValue("id")); ok {
		session := pick.Session
		if session.ItemsSet {
			session.Polling = googlephotos.Polling{}
		}
		writeJSON(w, session)
	}
}

func (s *samplePhotos) remove(w http.ResponseWriter, r *http.Request) {
	if !bearer(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.session(w, r.PathValue("id")); ok {
		delete(s.sessions, r.PathValue("id"))
		writeJSON(w, map[string]any{})
	}
}

func (s *samplePhotos) items(w http.ResponseWriter, r *http.Request) {
	if !bearer(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pick, ok := s.session(w, r.URL.Query().Get("sessionId"))
	if !ok {
		return
	}
	if !pick.ItemsSet {
		http.Error(w, `{"error":{"code":400,"message":"Media items not yet set."}}`, http.StatusBadRequest)
		return
	}
	items := []googlephotos.Item{}
	for _, n := range pick.picked {
		items = append(items, googlephotos.Item{ID: fmt.Sprintf("sample-photo-%d", n), Type: "PHOTO", File: googlephotos.File{
			BaseURL: fmt.Sprintf("https://%s/sample/%d", googlephotos.Host, n), MimeType: "image/jpeg", Filename: fmt.Sprintf("sample-%d.jpg", n),
		}})
	}
	writeJSON(w, map[string]any{"mediaItems": items})
}

var pickerPage = template.Must(template.New("picker").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Sample Google Photos</title>
<style>body{font:16px/1.5 system-ui,sans-serif;margin:0;background:#fff;color:#202124}header{display:flex;align-items:center;justify-content:space-between;padding:12px 20px;border-bottom:1px solid #dadce0}
h1{font-size:18px;font-weight:500;margin:0}.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(160px,1fr));gap:4px;padding:16px}
label{position:relative;display:block;cursor:pointer}label img{width:100%;aspect-ratio:4/3;object-fit:cover;display:block}input{position:absolute;top:8px;left:8px;width:22px;height:22px}
button{background:#1a73e8;color:#fff;border:0;border-radius:20px;padding:10px 24px;font-size:15px;cursor:pointer}.note{padding:0 20px;font-size:13px;color:#5f6368}</style></head>
<body><form method="post"><header><h1>Sample Google Photos: Spring Celebration album</h1><button type="submit">Done</button></header>
<p class="note">The dev server's stand-in for Google Photos' picker. Select the highlights, then Done.</p>
<div class="grid">{{range .}}<label><input type="checkbox" name="photo" value="{{.}}"><img src="/picture/{{.}}" alt="Sample photo {{.}}"></label>{{end}}</div></form></body></html>`))

func (s *samplePhotos) pickerPage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	_, ok := s.session(w, r.PathValue("id"))
	s.mu.Unlock()
	if !ok {
		return
	}
	numbers := []int{}
	for n := range SamplePhotos {
		numbers = append(numbers, n+1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pickerPage.Execute(w, numbers); err != nil {
		slog.Error("intercepted google photos: draw the sample picker", "error", err)
	}
}

func (s *samplePhotos) choose(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	picked := []int{}
	for _, v := range r.PostForm["photo"] {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > SamplePhotos {
			http.Error(w, "no sample photo "+v, http.StatusBadRequest)
			return
		}
		if !slices.Contains(picked, n) {
			picked = append(picked, n)
		}
	}
	if !s.pick(r.PathValue("id"), picked) {
		http.Error(w, "no session "+r.PathValue("id"), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if strings.HasSuffix(r.URL.Path, "/autoclose") {
		fmt.Fprint(w, `<!doctype html><title>Done</title><p>Done. You can close this window.</p><script>window.close()</script>`)
		return
	}
	fmt.Fprint(w, `<!doctype html><title>Done</title><p>Done. Go back to Helios to see your highlights.</p>`)
}

func (s *samplePhotos) pick(id string, picked []int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pick, ok := s.sessions[id]
	if !ok {
		return false
	}
	pick.picked, pick.ItemsSet = picked, true
	slog.Info("intercepted google photos: picked sample photos", "session", id, "photos", picked)
	return true
}

func (s *samplePhotos) picture(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 || n > SamplePhotos {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(SamplePicture(n, 480, 360))
}

func (s *samplePhotos) download(w http.ResponseWriter, r *http.Request) {
	if !bearer(w, r) {
		return
	}
	name, size, _ := strings.Cut(r.PathValue("file"), "=")
	n, err := strconv.Atoi(name)
	if err != nil || n < 1 || n > SamplePhotos || size == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(SamplePicture(n, 1600, 1200))
}

func SamplePicture(n, width, height int) []byte {
	skies := []color.RGBA{{0x2b, 0x5d, 0x9c, 255}, {0xe0, 0x7a, 0x5f, 255}, {0x3d, 0x40, 0x5b, 255}, {0x81, 0xb2, 0x9a, 255}, {0xf2, 0xcc, 0x8f, 255}, {0x6d, 0x59, 0x7a, 255}, {0x1f, 0x7a, 0x8c, 255}, {0xb5, 0x65, 0x76, 255}}
	sky := skies[(n-1)%len(skies)]
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	sunX, sunY, sunR := width*(2+n%5)/8, height/3, height/7
	for y := range height {
		for x := range width {
			t := float64(y) / float64(height)
			c := color.RGBA{uint8(float64(sky.R) * (1 - t*0.5)), uint8(float64(sky.G) * (1 - t*0.4)), uint8(float64(sky.B) * (1 - t*0.3)), 255}
			if dx, dy := x-sunX, y-sunY; dx*dx+dy*dy < sunR*sunR {
				c = color.RGBA{0xff, 0xe6, 0x9a, 255}
			}
			hill := height*2/3 + int(float64(height/8)*math.Sin(float64(x)/float64(width)*5+float64(n)))
			if y > hill {
				c = color.RGBA{0x2f, 0x5d, 0x3a + uint8(n*9), 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 82}); err != nil {
		panic(err)
	}
	return out.Bytes()
}
