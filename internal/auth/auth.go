package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"google.golang.org/api/idtoken"

	"heliosian/internal/serve"
)

const (
	Domain        = "heliosschool.org"
	cookieName    = "session"
	sessionLength = 30 * 24 * time.Hour
)

type contextKey struct{}

type Sessions interface {
	SignedOut(email string) (time.Time, bool)
	SignOut(ctx context.Context, email string) error
}

type Login struct {
	Title string
}

const loginTemplate = "web/templates/login.html"

type Auth struct {
	domain    string
	clientID  string
	key       []byte
	page      Login
	member    func(email string) bool
	nonMember []string
	sessions  Sessions
	Preview   func(r *http.Request) string
	Visitors  http.Handler
	Spoof     *Spoof
}

const SignInPath = "/signin"

const OptInPath = "/optin"

func New(domain, clientID string, key []byte, login Login, member func(email string) bool, nonMember []string, sessions Sessions) *Auth {
	return &Auth{domain: domain, clientID: clientID, key: key, page: login, member: member, nonMember: nonMember, sessions: sessions}
}

func (a *Auth) Fixed(email string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if passed(r) {
			next.ServeHTTP(w, r.WithContext(slot(r.Context(), identity{open: true})))
			return
		}
		id := a.resolve(r, email)
		id.since = time.Now()
		a.admit(w, r, id, next)
	})
}

const noAccessPage = "web/public/common/no-access.html"

func (a *Auth) admit(w http.ResponseWriter, r *http.Request, id identity, next http.Handler) {
	if !a.member(id.effective) && r.URL.Path != "/auth/logout" && !slices.Contains(a.nonMember, r.URL.Path) {
		a.deny(w, r)
		return
	}
	a.countSite(w, r, id)
	next.ServeHTTP(w, r.WithContext(slot(r.Context(), id)))
}

func fetched(path string) bool {
	return strings.Contains(path, "/api/")
}

func (a *Auth) deny(w http.ResponseWriter, r *http.Request) {
	if fetched(r.URL.Path) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	page, err := os.ReadFile(noAccessPage)
	if err != nil {
		slog.ErrorContext(r.Context(), "read the no-access page", "error", err)
		http.Error(w, "no-access page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	if _, err := w.Write(page); err != nil {
		slog.ErrorContext(r.Context(), "write the no-access page", "error", err)
	}
}

func Public(r *http.Request) bool {
	path := r.URL.Path
	return path == "/auth/login" || path == "/auth/client" || strings.HasPrefix(path, "/hooks/") || strings.HasPrefix(path, "/open/") || strings.HasPrefix(path, "/ext/") ||
		strings.HasPrefix(path, "/.well-known/") || path == "/oauth/register" || path == "/oauth/token" || path == "/mcp" ||
		(path == "/" && r.Method == http.MethodPost)
}

func Bearer(r *http.Request) (string, bool) {
	if r.URL.Path != "/api/q" && r.URL.Path != "/api/queues" && !strings.HasPrefix(r.URL.Path, "/api/do/") && !strings.HasPrefix(r.URL.Path, "/api/blob/") {
		return "", false
	}
	return strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func passed(r *http.Request) bool {
	_, bearer := Bearer(r)
	return Public(r) || bearer
}

type session struct {
	Email              string `json:"email"`
	Issued             int64  `json:"issued"`
	Name               string `json:"name,omitempty"`
	Event              string `json:"event,omitempty"`
	Subject            string `json:"sub,omitempty"`
	AuthoritativeEmail bool   `json:"authoritative_email,omitempty"`
}

type token struct {
	Session   json.RawMessage `json:"session"`
	Signature string          `json:"signature"`
}

func Token(key []byte, email string, issued time.Time) string {
	return signedSession(key, session{Email: email, Issued: issued.Unix()})
}

func signedSession(key []byte, s session) string {
	payload, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	value, err := json.Marshal(token{Session: payload, Signature: sign(key, string(payload))})
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(value)
}

func sign(key []byte, payload string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func verify(key []byte, payload, signature string) bool {
	return hmac.Equal([]byte(sign(key, payload)), []byte(signature))
}

func Derive(key []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

func Sign(key []byte, payload string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sign(key, payload)
}

func Signed(key []byte, token string) (string, bool) {
	encoded, signature, found := strings.Cut(token, ".")
	if !found {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || !verify(key, string(raw), signature) {
		return "", false
	}
	return string(raw), true
}

func (a *Auth) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/client", serve.JSON(a.client))
	mux.HandleFunc("POST /auth/login", a.login)
	mux.HandleFunc("POST /auth/logout", a.logout)
	a.RegisterSpoof(mux)
}

func (a *Auth) client(r *http.Request, _ serve.None) (map[string]string, error) {
	return map[string]string{"clientId": a.clientID}, nil
}

func (a *Auth) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if passed(r) {
			next.ServeHTTP(w, r.WithContext(slot(r.Context(), identity{open: true})))
			return
		}
		s := a.schoolSession(r)
		email := s.Email
		if email == "" {
			w.Header().Set("Cache-Control", "no-store")
			slog.InfoContext(r.Context(), "signed out", "path", r.URL.Path, "page", page(r),
				"dest", r.Header.Get("Sec-Fetch-Dest"), "mode", r.Header.Get("Sec-Fetch-Mode"), "site", r.Header.Get("Sec-Fetch-Site"))
			if a.Visitors != nil && !fetched(r.URL.Path) && r.URL.Path != SignInPath {
				a.Visitors.ServeHTTP(w, r.WithContext(slot(r.Context(), identity{open: true, signIn: a.signedOut})))
				return
			}
			a.signedOut(w, r)
			return
		}
		if r.URL.Path == SignInPath {
			http.Redirect(w, r, returnPath(r.URL.Query().Get("next")), http.StatusSeeOther)
			return
		}
		id := a.resolve(r, email)
		id.since = time.Unix(s.Issued, 0)
		a.admit(w, r, id, next)
	})
}

var assetDests = map[string]bool{
	"style": true, "script": true, "image": true, "font": true,
	"audio": true, "video": true, "track": true, "manifest": true,
	"object": true, "embed": true,
	"worker": true, "sharedworker": true, "serviceworker": true,
}

func page(r *http.Request) bool {
	if fetched(r.URL.Path) {
		return false
	}
	return !assetDests[r.Header.Get("Sec-Fetch-Dest")]
}

func (a *Auth) cookieDomain(host string) string {
	host, _, _ = strings.Cut(host, ":")
	if host == a.domain {
		return a.domain
	}
	label, ok := strings.CutSuffix(host, "."+a.domain)
	if !ok || strings.Contains(label, ".") {
		return ""
	}
	return a.domain
}

func (a *Auth) signedOut(w http.ResponseWriter, r *http.Request) {
	if !page(r) {
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return
	}
	a.splash(w, r)
}

func SignInPage(w http.ResponseWriter, r *http.Request) {
	identityOf(r.Context()).signIn(w, r)
}

func (a *Auth) splash(w http.ResponseWriter, r *http.Request) {
	head := ""
	if a.Preview != nil {
		head = a.Preview(r)
	}
	page, err := template.ParseFiles(loginTemplate)
	if err != nil {
		slog.ErrorContext(r.Context(), "read the login page", "error", err)
		http.Error(w, "login page unavailable", http.StatusInternalServerError)
		return
	}
	var body bytes.Buffer
	if err := page.Execute(&body, struct {
		Login
		Head template.HTML
	}{a.page, template.HTML(head)}); err != nil {
		slog.ErrorContext(r.Context(), "render the login page", "error", err)
		http.Error(w, "login page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	serve.Content(w, r, loginTemplate, body.Bytes())
}

func sameOrigin(w http.ResponseWriter, r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if site == "same-origin" || site == "none" {
		return true
	}
	http.Error(w, "cross-site request refused", http.StatusForbidden)
	return false
}

func (a *Auth) googleAccount(w http.ResponseWriter, r *http.Request) *idtoken.Payload {
	if !sameOrigin(w, r) {
		return nil
	}
	csrf, err := r.Cookie("g_csrf_token")
	if err != nil || csrf.Value == "" || csrf.Value != r.FormValue("g_csrf_token") {
		http.Error(w, "csrf check failed", http.StatusBadRequest)
		return nil
	}
	return a.googleCredential(w, r, r.FormValue("credential"))
}

func (a *Auth) googleCredential(w http.ResponseWriter, r *http.Request, credential string) *idtoken.Payload {
	payload, err := idtoken.Validate(r.Context(), credential, a.clientID)
	if err != nil {
		slog.ErrorContext(r.Context(), "validate id token", "error", err)
		http.Error(w, "invalid credential", http.StatusUnauthorized)
		return nil
	}
	if (payload.Issuer != "https://accounts.google.com" && payload.Issuer != "accounts.google.com") || payload.Subject == "" {
		http.Error(w, "Google did not verify this account", http.StatusForbidden)
		return nil
	}
	return payload
}

func googleDisplayName(payload *idtoken.Payload, email string) string {
	name, _ := payload.Claims["name"].(string)
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	name, _, _ = strings.Cut(email, "@")
	return name
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	payload := a.googleAccount(w, r)
	if payload == nil {
		return
	}
	email, _ := payload.Claims["email"].(string)
	verified, _ := payload.Claims["email_verified"].(bool)
	hd, _ := payload.Claims["hd"].(string)
	if !verified || hd != Domain || !strings.HasSuffix(email, "@"+Domain) {
		http.Error(w, "account is not in the school domain", http.StatusForbidden)
		return
	}
	a.signIn(w, r, session{Email: email, Subject: payload.Subject, Name: googleDisplayName(payload, email)})
}

func (a *Auth) signIn(w http.ResponseWriter, r *http.Request, s session) {
	a.setSession(w, r, s)
	w.Header().Set("Location", returnPath(r.URL.Query().Get("next")))
	w.WriteHeader(http.StatusSeeOther)
}

func returnPath(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	return next
}

func setCookie(w http.ResponseWriter, name, value, domain string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		Domain:   domain,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func (a *Auth) setSession(w http.ResponseWriter, r *http.Request, s session) {
	s.Issued = time.Now().Unix()
	setCookie(w, cookieName, signedSession(a.key, s), a.cookieDomain(r.Host), int(sessionLength.Seconds()))
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(w, r) {
		return
	}
	if err := a.sessions.SignOut(r.Context(), RealEmail(r)); err != nil {
		slog.ErrorContext(r.Context(), "record sign-out", "error", err)
		http.Error(w, "sign-out not recorded", http.StatusInternalServerError)
		return
	}
	domain := a.cookieDomain(r.Host)
	for _, name := range []string{cookieName, spoofCookie} {
		setCookie(w, name, "", domain, -1)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *Auth) schoolSession(r *http.Request) session {
	s, ok := a.readSession(r, cookieName, a.key)
	if !ok || s.Event != "" || !strings.HasSuffix(s.Email, "@"+Domain) {
		return session{}
	}
	return s
}

func (a *Auth) readSession(r *http.Request, name string, key []byte) (session, bool) {
	cookie, err := r.Cookie(name)
	if err != nil {
		return session{}, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return session{}, false
	}
	var t token
	if err := json.Unmarshal(decoded, &t); err != nil {
		return session{}, false
	}
	if !verify(key, string(t.Session), t.Signature) {
		return session{}, false
	}
	var s session
	if err := json.Unmarshal(t.Session, &s); err != nil {
		return session{}, false
	}
	if time.Now().Unix() > s.Issued+int64(sessionLength.Seconds()) {
		return session{}, false
	}
	if out, ok := a.sessions.SignedOut(s.Email); ok && s.Issued <= out.Unix() {
		return session{}, false
	}
	return s, true
}
