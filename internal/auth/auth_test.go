package auth

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPublicPaths(t *testing.T) {
	for _, c := range []struct {
		method, path string
		public       bool
	}{
		{"POST", "/", true},
		{"GET", "/", false},
		{"POST", "/mcp", true},
		{"GET", "/.well-known/openid-configuration", true},
		{"POST", "/oauth/token", true},
		{"GET", "/oauth/authorize", false},
		{"POST", "/api/mcp/approve", false},
	} {
		if got := Public(httptest.NewRequest(c.method, c.path, nil)); got != c.public {
			t.Errorf("%s %s public = %v", c.method, c.path, got)
		}
	}
}

func everyone(string) bool { return true }

type sessions struct {
	out    map[string]time.Time
	ended  []string
	refuse error
}

func noSessions() *sessions { return &sessions{out: map[string]time.Time{}} }

func (s *sessions) SignedOut(email string) (time.Time, bool) {
	at, ok := s.out[email]
	return at, ok
}

func (s *sessions) SignOut(_ context.Context, email string) error {
	if s.refuse != nil {
		return s.refuse
	}
	s.ended = append(s.ended, email)
	s.out[email] = time.Now()
	return nil
}

func TestLogoutClearsTheDomain(t *testing.T) {
	ended := noSessions()
	a := New("heliosiandev.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, ended)
	req := httptest.NewRequest(http.MethodPost, "https://hca.heliosiandev.com/auth/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req = req.WithContext(slot(req.Context(), identity{real: "admin@heliosschool.org", effective: "parent@heliosschool.org"}))
	rec := httptest.NewRecorder()
	a.logout(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("got %d, want redirect", rec.Code)
	}
	if len(ended.ended) != 1 || ended.ended[0] != "admin@heliosschool.org" {
		t.Errorf("signed out %v, want the admin alone", ended.ended)
	}
	domains := map[string]map[string]bool{cookieName: {}, spoofCookie: {}}
	for _, c := range rec.Result().Cookies() {
		if domains[c.Name] == nil || c.MaxAge != -1 || !c.Secure || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("unexpected deletion cookie %+v", c)
			continue
		}
		domains[c.Name][c.Domain] = true
	}
	for name, cleared := range domains {
		if !cleared["heliosiandev.com"] || len(cleared) != 1 {
			t.Errorf("%s: cleared domains %v, want the domain alone", name, cleared)
		}
	}
}

func TestSignInAndOutRefuseOtherSites(t *testing.T) {
	s := noSessions()
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, s)
	for _, site := range []string{"cross-site", "same-site", ""} {
		for _, path := range []string{"/auth/login", "/auth/logout"} {
			req := httptest.NewRequest(http.MethodPost, "https://who.heliosian.com"+path, nil)
			if site != "" {
				req.Header.Set("Sec-Fetch-Site", site)
			}
			req.AddCookie(&http.Cookie{Name: "g_csrf_token", Value: "t"})
			req = req.WithContext(slot(req.Context(), identity{real: "parent@heliosschool.org", effective: "parent@heliosschool.org"}))
			rec := httptest.NewRecorder()
			if path == "/auth/login" {
				a.login(rec, req)
			} else {
				a.logout(rec, req)
			}
			if rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
				t.Errorf("%s from %q: got %d with %d cookies, want 403 and none", path, site, rec.Code, len(rec.Result().Cookies()))
			}
		}
	}
	if len(s.ended) != 0 {
		t.Errorf("signed out %v, want no one", s.ended)
	}
}

func TestSignInReturnsOnlyToThisSite(t *testing.T) {
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	for next, want := range map[string]string{
		"":                          "/",
		"/":                         "/",
		"/p/abc":                    "/p/abc",
		"/g/staff?tab=2#top":        "/g/staff?tab=2#top",
		"/p#/../\\evil.com":         "/p#/../\\evil.com",
		"/p/../\\evil.com":          "/p/../\\evil.com",
		"https://evil.com/":         "/",
		"//evil.com/":               "/",
		"/\\evil.com":               "/",
		"evil.com":                  "/",
		"javascript:alert(1)":       "/",
		"/\t/evil.com":              "/",
		"https://who.heliosian.com": "/",
	} {
		req := httptest.NewRequest(http.MethodPost, "https://who.heliosian.com/auth/login?next="+url.QueryEscape(next), nil)
		rec := httptest.NewRecorder()
		a.signIn(rec, req, session{Email: "parent@heliosschool.org"})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
			t.Errorf("next %q: got %d to %q, want 303 to %q", next, rec.Code, rec.Header().Get("Location"), want)
		}
	}
}

func TestBearerPassesOnlyToTheDataAPI(t *testing.T) {
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	reached := ""
	handler := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = r.URL.Path
	}))
	for path, through := range map[string]bool{"/api/q": true, "/api/queues": true, "/api/do/photo": true, "/api/blob/pho00000000001/thumbnail": true, "/api/do": false, "/api/people": false, "/people": false} {
		reached = ""
		req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com"+path, nil)
		req.Header.Set("Authorization", "Bearer anything")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		handler.ServeHTTP(httptest.NewRecorder(), req)
		if (reached == path) != through {
			t.Errorf("a bearer request to %s reached the app: %v", path, reached == path)
		}
	}
}

func TestABearerRequestGetsASlotTheTokenCheckFills(t *testing.T) {
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	for name, handler := range map[string]func(http.Handler) http.Handler{"wrapped": a.Wrap, "fixed": func(next http.Handler) http.Handler { return a.Fixed("sample@heliosschool.org", next) }} {
		var got identity
		h := handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if RealEmail(r) != "" || Email(r) != "" {
				t.Errorf("%s: a bearer request reached the app as %q", name, RealEmail(r))
			}
			Identify(r, "admin@heliosschool.org", "parent@heliosschool.org")
			got = identity{real: RealEmail(r), effective: Email(r)}
			if Spoofing(r) != "parent@heliosschool.org" {
				t.Errorf("%s: spoofing = %q", name, Spoofing(r))
			}
		}))
		req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/api/q", nil)
		req.Header.Set("Authorization", "Bearer anything")
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got.real != "admin@heliosschool.org" || got.effective != "parent@heliosschool.org" {
			t.Errorf("%s: after Identify, real %q as %q", name, got.real, got.effective)
		}
	}
	bare := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/api/q", nil)
	Identify(bare, "admin@heliosschool.org", "admin@heliosschool.org")
	if RealEmail(bare) != "" {
		t.Errorf("a request that never passed the gate took an identity: %q", RealEmail(bare))
	}
	var session identity
	a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Identify(r, "admin@heliosschool.org", "other@heliosschool.org")
		session = identity{real: RealEmail(r), effective: Email(r)}
	})).ServeHTTP(httptest.NewRecorder(), signedIn("parent@heliosschool.org"))
	if session.real != "parent@heliosschool.org" || session.effective != "parent@heliosschool.org" {
		t.Errorf("a session's identity was rewritten to real %q as %q", session.real, session.effective)
	}
}

func signedIn(email string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/api/q", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: Token([]byte("key"), email, time.Now())})
	return req
}

func TestSignedOutGetsTheLoginPageOnlyForAPage(t *testing.T) {
	t.Chdir("../..")
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	handler := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s reached the app signed out", r.URL.Path)
	}))
	cases := []struct {
		path     string
		dest     string
		wantPage bool
	}{
		{"/people", "document", true},
		{"/people", "", true},
		{"/", "empty", true},
		{"/people", "made-up", true},
		{"/style.css", "style", false},
		{"/app.js", "script", false},
		{"/swoosh.png", "image", false},
		{"/fonts/missing.woff2", "font", false},
		{"/manifest.webmanifest", "manifest", false},
		{"/sw.js", "serviceworker", false},
		{"/api/people", "empty", false},
		{"/api/people", "document", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com"+c.path, nil)
		if c.dest != "" {
			req.Header.Set("Sec-Fetch-Dest", c.dest)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		gotPage := rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "/login.js")
		if gotPage != c.wantPage || (!c.wantPage && rec.Code != http.StatusUnauthorized) {
			t.Errorf("%s as %q: got %d, want the login page %v", c.path, c.dest, rec.Code, c.wantPage)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s as %q: Cache-Control %q, want no-store", c.path, c.dest, got)
		}
	}
}

func TestVisitorsGetTheAppsPagesButNotItsData(t *testing.T) {
	t.Chdir("../..")
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Celebrate"}, everyone, nil, noSessions())
	a.Visitors = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("visitor " + r.URL.Path))
	})
	handler := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s reached the app signed out", r.URL.Path)
	}))
	for path, want := range map[string]string{"/g/taco-night": "visitor", "/app.js": "visitor", "/api/q": "unauthenticated", "/signin": "/login.js"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://celebrate.heliosian.com"+path, nil))
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s signed out: %d %q, want %q", path, rec.Code, rec.Body.String()[:min(rec.Body.Len(), 80)], want)
		}
	}
}

func TestVisitorsHandOnToTheSignInPage(t *testing.T) {
	t.Chdir("../..")
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Gather"}, everyone, nil, noSessions())
	a.Preview = func(r *http.Request) string { return `<meta property="og:title" content="` + r.URL.Path + `">` }
	a.Visitors = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/g/open" {
			w.Write([]byte("visitor"))
			return
		}
		SignInPage(w, r)
	})
	handler := a.Wrap(http.NotFoundHandler())
	for path, want := range map[string]string{"/g/open": "visitor", "/g/invite-only": `content="/g/invite-only"`} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://gather.heliosian.com"+path, nil))
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s signed out: %d %q, want %q", path, rec.Code, rec.Body.String()[:min(rec.Body.Len(), 80)], want)
		}
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "https://gather.heliosian.com/missing.js", nil)
	r.Header.Set("Sec-Fetch-Dest", "script")
	handler.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("a script handed on signed out answers %d", rec.Code)
	}
}

func TestLoginPageFillsEachApp(t *testing.T) {
	t.Chdir("../..")
	page := func(a *Auth) string {
		req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/people", nil)
		rec := httptest.NewRecorder()
		a.Wrap(http.NotFoundHandler()).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login page: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	who := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	who.Preview = func(*http.Request) string { return `<meta property="og:title" content="Sam">` }
	body := page(who)
	for _, want := range []string{"<title>Helios Who?</title>", `alt="Helios Who?"`, `href="/brand/splash/splash-390x844-3x-portrait.png"`, `<meta property="og:title" content="Sam">`, "/brand/logo-lockup-light.png", "/login.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("who's login page lacks %s:\n%s", want, body)
		}
	}
	if got := strings.Count(body, "apple-touch-startup-image"); got != 32 {
		t.Errorf("who's splash links: %d, want 32", got)
	}
	loop := page(New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Loop"}, everyone, nil, noSessions()))
	if strings.Count(loop, "apple-touch-startup-image") != 32 || !strings.Contains(loop, "<title>Helios Loop</title>") {
		t.Errorf("loop's login page:\n%s", loop)
	}
}

func TestSignInSetsOneCookie(t *testing.T) {
	key := []byte("key")
	a := New("heliosian.com", "client", key, Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	set := func(host string) map[string]*http.Cookie {
		req := httptest.NewRequest(http.MethodPost, "https://"+host+"/auth/login", nil)
		rec := httptest.NewRecorder()
		a.setSession(rec, req, session{Email: "parent@heliosschool.org"})
		out := map[string]*http.Cookie{}
		for _, c := range rec.Result().Cookies() {
			if c.Name != cookieName {
				t.Errorf("%s: unexpected cookie %+v", host, c)
				continue
			}
			out[c.Domain] = c
		}
		return out
	}
	got := set("who.heliosian.com")
	if len(got) != 1 || got["heliosian.com"] == nil {
		t.Fatalf("who: set cookies for domains %v, want the domain alone", got)
	}
	if c := got["heliosian.com"]; c.MaxAge != int(sessionLength.Seconds()) || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("who: domain cookie %+v, want the session", c)
	}
	req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/api/people", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: got["heliosian.com"].Value})
	if s := a.schoolSession(req); s.Email != "parent@heliosschool.org" {
		t.Errorf("who: the set cookie reads as %q", s.Email)
	}
	got = set("who.heliosiandev.com:8080")
	if len(got) != 1 || got[""] == nil || got[""].MaxAge != int(sessionLength.Seconds()) {
		t.Errorf("dev host: set cookies for domains %v, want the host-only session alone", got)
	}
}

func bareToken(key []byte, email string, expiry time.Time) string {
	payload := email + "|" + strconv.FormatInt(expiry.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sign(key, payload)
}

func TestSessionEndsAtSignOut(t *testing.T) {
	key := []byte("key")
	out := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	s := noSessions()
	s.out["parent@heliosschool.org"] = out
	a := New("heliosian.com", "client", key, Login{Title: "Helios Who?"}, everyone, nil, s)
	handler := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	cases := []struct {
		name     string
		token    string
		wantCode int
	}{
		{"issued before the sign-out", Token(key, "parent@heliosschool.org", out.Add(-time.Second)), http.StatusUnauthorized},
		{"issued at the sign-out", Token(key, "parent@heliosschool.org", out), http.StatusUnauthorized},
		{"issued after the sign-out", Token(key, "parent@heliosschool.org", out.Add(time.Second)), http.StatusTeapot},
		{"someone never signed out", Token(key, "other@heliosschool.org", out.Add(-time.Hour)), http.StatusTeapot},
		{"run out", Token(key, "other@heliosschool.org", time.Now().Add(-sessionLength-time.Second)), http.StatusUnauthorized},
		{"another key", Token([]byte("other"), "other@heliosschool.org", time.Now()), http.StatusUnauthorized},
		{"the old shape", bareToken(key, "other@heliosschool.org", time.Now().Add(20*24*time.Hour)), http.StatusUnauthorized},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/api/people", nil)
			req.AddCookie(&http.Cookie{Name: cookieName, Value: c.token})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != c.wantCode {
				t.Errorf("got %d, want %d", rec.Code, c.wantCode)
			}
		})
	}
	s.refuse = context.Canceled
	req := httptest.NewRequest(http.MethodPost, "https://who.heliosian.com/auth/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req = req.WithContext(slot(req.Context(), identity{real: "parent@heliosschool.org", effective: "parent@heliosschool.org"}))
	rec := httptest.NewRecorder()
	a.logout(rec, req)
	if rec.Code != http.StatusInternalServerError || len(rec.Result().Cookies()) != 0 {
		t.Errorf("refused sign-out: got %d with %d cookies, want 500 and none", rec.Code, len(rec.Result().Cookies()))
	}
}

func TestSpoofResolvesTheTargetOnlyWhenItHolds(t *testing.T) {
	key := []byte("key")
	a := New("heliosian.com", "client", key, Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	allowed := map[string]bool{"admin@heliosschool.org": true}
	a.Spoof = &Spoof{
		Allowed: func(email string) bool { return allowed[email] },
		Person: func(email string) (Person, bool) {
			if email == "parent@heliosschool.org" || email == "alias@heliosschool.org" {
				return Person{Email: "parent@heliosschool.org", Name: "A Parent"}, true
			}
			return Person{}, false
		},
	}
	var got identity
	handler := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = identity{real: RealEmail(r), effective: Email(r)}
	}))
	issued := time.Now()
	expiry := issued.Add(time.Hour)
	cases := []struct {
		name    string
		session string
		spoof   string
		wantAs  string
	}{
		{"a valid spoof", "admin@heliosschool.org", SpoofToken(key, "admin@heliosschool.org", "parent@heliosschool.org", expiry), "parent@heliosschool.org"},
		{"an alias resolves", "admin@heliosschool.org", SpoofToken(key, "admin@heliosschool.org", "alias@heliosschool.org", expiry), "parent@heliosschool.org"},
		{"another admin's spoof", "other@heliosschool.org", SpoofToken(key, "admin@heliosschool.org", "parent@heliosschool.org", expiry), "other@heliosschool.org"},
		{"an unlisted target", "admin@heliosschool.org", SpoofToken(key, "admin@heliosschool.org", "nobody@heliosschool.org", expiry), "admin@heliosschool.org"},
		{"a run-out spoof", "admin@heliosschool.org", SpoofToken(key, "admin@heliosschool.org", "parent@heliosschool.org", time.Now().Add(-time.Minute)), "admin@heliosschool.org"},
		{"a forged spoof", "admin@heliosschool.org", SpoofToken([]byte("other"), "admin@heliosschool.org", "parent@heliosschool.org", expiry), "admin@heliosschool.org"},
		{"no spoof", "admin@heliosschool.org", "", "admin@heliosschool.org"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com/people", nil)
			req.AddCookie(&http.Cookie{Name: cookieName, Value: Token(key, c.session, issued)})
			if c.spoof != "" {
				req.AddCookie(&http.Cookie{Name: spoofCookie, Value: c.spoof})
			}
			got = identity{}
			handler.ServeHTTP(httptest.NewRecorder(), req)
			if got.real != c.session || got.effective != c.wantAs {
				t.Errorf("got real %q as %q, want real %q as %q", got.real, got.effective, c.session, c.wantAs)
			}
		})
	}
}

func TestWrapAdmitsOnlyMembers(t *testing.T) {
	t.Chdir("../..")
	key := []byte("key")
	members := map[string]bool{"parent@heliosschool.org": true, "admin@heliosschool.org": true}
	a := New("heliosian.com", "client", key, Login{Title: "Helios Who?"}, func(email string) bool { return members[email] }, []string{"/optin"}, noSessions())
	a.Spoof = &Spoof{
		Allowed: func(email string) bool { return email == "admin@heliosschool.org" },
		Person:  func(email string) (Person, bool) { return Person{Email: email}, true },
	}
	served := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served++
		w.WriteHeader(http.StatusTeapot)
	})
	issued := time.Now()
	expiry := issued.Add(time.Hour)
	call := func(handler http.Handler, session, spoof, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "https://who.heliosian.com"+path, nil)
		if session != "" {
			req.AddCookie(&http.Cookie{Name: cookieName, Value: Token(key, session, issued)})
		}
		if spoof != "" {
			req.AddCookie(&http.Cookie{Name: spoofCookie, Value: SpoofToken(key, session, spoof, expiry)})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	cases := []struct {
		name     string
		handler  http.Handler
		session  string
		spoof    string
		path     string
		wantCode int
		wantPage bool
	}{
		{"a member's page", a.Wrap(next), "parent@heliosschool.org", "", "/people", http.StatusTeapot, false},
		{"a member's api", a.Wrap(next), "parent@heliosschool.org", "", "/api/people", http.StatusTeapot, false},
		{"an unlisted page", a.Wrap(next), "left@heliosschool.org", "", "/people", http.StatusForbidden, true},
		{"an unlisted static file", a.Wrap(next), "left@heliosschool.org", "", "/app.js", http.StatusForbidden, true},
		{"an unlisted api", a.Wrap(next), "left@heliosschool.org", "", "/api/people", http.StatusForbidden, false},
		{"an unlisted admin", a.Wrap(next), "left@heliosschool.org", "", "/api/admin-lists", http.StatusForbidden, false},
		{"an unlisted sign-out", a.Wrap(next), "left@heliosschool.org", "", "/auth/logout", http.StatusTeapot, false},
		{"an unlisted opt-in", a.Wrap(next), "left@heliosschool.org", "", "/optin", http.StatusTeapot, false},
		{"an unlisted public path", a.Wrap(next), "left@heliosschool.org", "", "/open/share/about.png", http.StatusTeapot, false},
		{"an admin viewing as a member", a.Wrap(next), "admin@heliosschool.org", "parent@heliosschool.org", "/people", http.StatusTeapot, false},
		{"an admin viewing as someone dropped", a.Wrap(next), "admin@heliosschool.org", "dropped@heliosschool.org", "/people", http.StatusForbidden, true},
		{"a fixed member", a.Fixed("parent@heliosschool.org", next), "", "", "/people", http.StatusTeapot, false},
		{"a fixed stranger", a.Fixed("left@heliosschool.org", next), "", "", "/people", http.StatusForbidden, true},
		{"a fixed stranger's public path", a.Fixed("left@heliosschool.org", next), "", "", "/open/share/about.png", http.StatusTeapot, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := served
			rec := call(c.handler, c.session, c.spoof, c.path)
			if rec.Code != c.wantCode {
				t.Errorf("got %d, want %d", rec.Code, c.wantCode)
			}
			if c.wantCode == http.StatusTeapot && served != before+1 {
				t.Errorf("served %d, want the handler reached", served-before)
			}
			if c.wantCode != http.StatusTeapot && served != before {
				t.Errorf("served %d, want the handler never reached", served-before)
			}
			if gotPage := strings.Contains(rec.Body.String(), "/optin"); gotPage != c.wantPage {
				t.Errorf("no-access page in body = %v, want %v", gotPage, c.wantPage)
			}
		})
	}
}

func TestSetSpoofKeepsTheRecentFive(t *testing.T) {
	key := []byte("key")
	a := New("heliosiandev.com", "client", key, Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	a.Spoof = &Spoof{
		Allowed: func(email string) bool { return email == "admin@heliosschool.org" },
		Person: func(email string) (Person, bool) {
			if strings.HasPrefix(email, "p") {
				return Person{Email: email, Name: "Person " + email}, true
			}
			return Person{}, false
		},
	}
	post := func(as, body, recent string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "https://who.heliosiandev.com/auth/spoof", strings.NewReader(body))
		req = req.WithContext(slot(req.Context(), identity{real: as, effective: as}))
		if recent != "" {
			req.AddCookie(&http.Cookie{Name: recentCookie, Value: recent})
		}
		rec := httptest.NewRecorder()
		a.setSpoof(rec, req)
		return rec
	}
	cookies := func(rec *httptest.ResponseRecorder) map[string]*http.Cookie {
		out := map[string]*http.Cookie{}
		for _, c := range rec.Result().Cookies() {
			out[c.Name] = c
		}
		return out
	}
	rec := post("admin@heliosschool.org", `{"email":"p3@heliosschool.org"}`, "p1@heliosschool.org|p2@heliosschool.org|p3@heliosschool.org|p4@heliosschool.org|p5@heliosschool.org")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("start: got %d %s", rec.Code, rec.Body)
	}
	set := cookies(rec)
	if real, target, ok := a.spoofFields(set[spoofCookie].Value); !ok || real != "admin@heliosschool.org" || target != "p3@heliosschool.org" || set[spoofCookie].Domain != "heliosiandev.com" {
		t.Errorf("spoof cookie %+v reads %q as %q %v", set[spoofCookie], real, target, ok)
	}
	if got := set[recentCookie].Value; got != "p3@heliosschool.org|p1@heliosschool.org|p2@heliosschool.org|p4@heliosschool.org|p5@heliosschool.org" {
		t.Errorf("recent = %q, want p3 moved to the front", got)
	}
	rec = post("admin@heliosschool.org", `{"email":"p6@heliosschool.org"}`, set[recentCookie].Value)
	if got := cookies(rec)[recentCookie].Value; got != "p6@heliosschool.org|p3@heliosschool.org|p1@heliosschool.org|p2@heliosschool.org|p4@heliosschool.org" {
		t.Errorf("recent = %q, want p6 in front and p5 dropped", got)
	}
	rec = post("admin@heliosschool.org", `{"email":""}`, "")
	if c := cookies(rec)[spoofCookie]; rec.Code != http.StatusNoContent || c == nil || c.MaxAge != -1 {
		t.Errorf("stop: got %d, spoof cookie %+v, want it cleared", rec.Code, c)
	}
	if rec := post("admin@heliosschool.org", `{"email":"nobody@heliosschool.org"}`, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unlisted target: got %d, want 400", rec.Code)
	}
	if rec := post("parent@heliosschool.org", `{"email":"p1@heliosschool.org"}`, ""); rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
		t.Errorf("not allowed: got %d with %d cookies, want 403 and none", rec.Code, len(rec.Result().Cookies()))
	}
}

func TestCookieDomain(t *testing.T) {
	production := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	cases := map[string]string{
		"who.heliosian.com":         "heliosian.com",
		"who.heliosian.com:8080":    "heliosian.com",
		"heliosian.com":             "heliosian.com",
		"www.heliosian.com":         "heliosian.com",
		"who.heliosiandev.com":      "",
		"who.lab.heliosian.com":     "",
		"who.heliosian.com.example": "",
		"localhost:8080":            "",
	}
	for host, want := range cases {
		if got := production.cookieDomain(host); got != want {
			t.Errorf("%s: got %q, want %q", host, got, want)
		}
	}
	dev := New("heliosiandev.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	if got := dev.cookieDomain("who.heliosiandev.com:8080"); got != "heliosiandev.com" {
		t.Errorf("dev: got %q, want heliosiandev.com", got)
	}
	if got := dev.cookieDomain("who.heliosian.com"); got != "" {
		t.Errorf("dev on production's name: got %q, want host-only", got)
	}
}

func TestQuanFor(t *testing.T) {
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	a.Spoof = &Spoof{Allowed: func(email string) bool { return email == "admin@heliosschool.org" }}
	for email, want := range map[string]bool{
		"admin@heliosschool.org":            true,
		"quan.tran@heliosschool.org":        true,
		"Marquand@example.org":              true,
		"jordan.whitfield@heliosschool.org": false,
	} {
		if got := a.QuanFor(email); got != want {
			t.Errorf("QuanFor(%q) = %v, want %v", email, got, want)
		}
	}
}
