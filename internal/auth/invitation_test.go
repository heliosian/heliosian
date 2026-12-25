package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestInvitationSessionIsScopedToOneEvent(t *testing.T) {
	a := New("example.test", "test", []byte("test"), Login{}, everyone, nil, noSessions())
	r := httptest.NewRequest("GET", "/open/invitation/first/seat-rsvp", nil)
	s := session{Email: "guest@example.com", Name: "Guest", Event: "first", Issued: time.Now().Unix()}
	r.AddCookie(&http.Cookie{Name: invitationCookie, Value: signedSession(a.invitationKey(), s)})
	if p := a.InvitationAccount(r, "first"); p.Email != "" {
		t.Fatalf("accepted an email-only credential: %+v", p)
	}
	s.Subject = "sample"
	r.Header.Del("Cookie")
	r.AddCookie(&http.Cookie{Name: invitationCookie, Value: signedSession(a.invitationKey(), s)})
	if p := a.InvitationAccount(r, "first"); p.Email != "guest@example.com" || p.Name != "Guest" || p.Subject != "sample" {
		t.Fatalf("invitation credentials did not identify the guest: %+v", p)
	}
	if p := a.InvitationAccount(r, "second"); p.Email != "" {
		t.Fatalf("one invitation signed a guest into another: %+v", p)
	}
	if s := a.schoolSession(r); s.Email != "" {
		t.Fatalf("an invitation session became a school session: %q", s.Email)
	}
	for _, site := range []string{"", "cross-site", "same-site"} {
		r := httptest.NewRequest("POST", "/open/invitation/first/seat-rsvp/sign-in", strings.NewReader(`{"credential":"test"}`))
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		a.SignInInvitation(w, r, "first")
		if w.Code != http.StatusForbidden {
			t.Errorf("sign-in from %q got HTTP %d", site, w.Code)
		}
	}
}

func TestInvitationSignInDistinguishesAuthoritativeEmail(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	certs, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"alg": "RS256", "kty": "RSA", "kid": "invitation-test",
		"n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	prior := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prior })
	http.DefaultTransport = invitationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://www.googleapis.com/oauth2/v3/certs" {
			t.Fatalf("unexpected credential request: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(certs)))}, nil
	})
	a := New("example.test", "test-gather", []byte("test"), Login{}, func(string) bool { return false }, nil, noSessions())
	for _, tc := range []struct {
		name, email, domain, subject string
		verified, authoritative      bool
		status                       int
	}{
		{"third party", "guest@example.com", "", "sample-guest", true, false, 204},
		{"gmail", "guest@gmail.com", "", "sample-guest", true, true, 204},
		{"workspace", "guest@example.com", "example.com", "sample-guest", true, true, 204},
		{"school address at third party", "guest@" + Domain, "", "sample-guest", true, false, 204},
		{"school workspace", "guest@" + Domain, Domain, "sample-guest", true, true, 204},
		{"unverified gmail", "guest@gmail.com", "", "sample-guest", false, false, 403},
		{"missing subject", "guest@gmail.com", "", "", true, false, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims, err := json.Marshal(map[string]any{
				"iss": "https://accounts.google.com", "aud": "test-gather", "sub": tc.subject,
				"exp": time.Now().Add(time.Hour).Unix(), "email": tc.email, "email_verified": tc.verified, "name": "Sample Guest", "hd": tc.domain,
			})
			if err != nil {
				t.Fatal(err)
			}
			raw := encode([]byte(`{"alg":"RS256","typ":"JWT","kid":"invitation-test"}`)) + "." + encode(claims)
			hash := sha256.Sum256([]byte(raw))
			signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/open/invitation/first/seat-rsvp/sign-in", strings.NewReader(`{"credential":"`+raw+"."+encode(signature)+`"}`))
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			w := httptest.NewRecorder()
			a.SignInInvitation(w, r, "first")
			if w.Code != tc.status {
				t.Fatalf("invitation sign-in: %d %s", w.Code, w.Body)
			}
			cookies := w.Result().Cookies()
			if tc.status != http.StatusNoContent {
				if len(cookies) != 0 {
					t.Fatalf("refused sign-in set a cookie: %v", cookies)
				}
				return
			}
			if len(cookies) != 1 || cookies[0].Path != "/open/invitation/first" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Domain != "" {
				t.Fatalf("invitation session cookie: %v", cookies)
			}
			req := httptest.NewRequest("GET", "/open/invitation/first/seat-rsvp", nil)
			req.AddCookie(cookies[0])
			if got := a.InvitationAccount(req, "first"); got.Email != tc.email || got.Name != "Sample Guest" || got.Subject != tc.subject || got.AuthoritativeEmail != tc.authoritative {
				t.Fatalf("invitation account: %+v", got)
			}
			if tc.domain == Domain {
				school := New("example.test", "test-gather", []byte("test"), Login{}, everyone, nil, noSessions())
				form := url.Values{"credential": {raw + "." + encode(signature)}, "g_csrf_token": {"csrf"}}
				r := httptest.NewRequest("POST", "/auth/login", strings.NewReader(form.Encode()))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.Header.Set("Sec-Fetch-Site", "same-origin")
				r.AddCookie(&http.Cookie{Name: "g_csrf_token", Value: "csrf"})
				w := httptest.NewRecorder()
				school.login(w, r)
				cookies := w.Result().Cookies()
				if w.Code != http.StatusSeeOther || len(cookies) != 1 {
					t.Fatalf("school sign-in: %d %s", w.Code, w.Body)
				}
				req := httptest.NewRequest("GET", "/open/invitation/first/seat-rsvp", nil)
				req.AddCookie(cookies[0])
				if got := school.InvitationAccount(req, "first"); !got.AuthoritativeEmail || got.Subject != tc.subject || got.Email != tc.email || got.Name != "Sample Guest" {
					t.Fatalf("school session lost the Google account: %+v", got)
				}
				req.Header.Del("Cookie")
				req.AddCookie(&http.Cookie{Name: cookieName, Value: Token([]byte("test"), tc.email, time.Now())})
				if got := school.InvitationAccount(req, "first"); got.Email != "" {
					t.Fatalf("a school session without a Google account identified an RSVP guest: %+v", got)
				}
			}
		})
	}
}

type invitationTransport func(*http.Request) (*http.Response, error)

func (f invitationTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestSigningOutEndsAnInvitationSession(t *testing.T) {
	const member = "rowan@example.com"
	ended := time.Now().Add(-time.Hour)
	s := noSessions()
	s.out[member] = ended
	a := New("example.test", "test", []byte("test"), Login{}, everyone, nil, s)
	for name, tc := range map[string]struct {
		email  string
		issued time.Time
		open   bool
	}{
		"from before they signed out": {member, ended.Add(-time.Hour), false},
		"signed in again since":       {member, ended.Add(time.Minute), true},
		"a guest with no account":     {"guest@example.com", ended.Add(-time.Hour), true},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/open/invitation/first/seat-rsvp", nil)
			r.AddCookie(&http.Cookie{Name: invitationCookie, Value: signedSession(a.invitationKey(), session{Email: tc.email, Event: "first", Issued: tc.issued.Unix(), Subject: "sample"})})
			if got := a.InvitationAccount(r, "first"); (got.Subject != "") != tc.open {
				t.Fatalf("the invitation reads the session as %+v", got)
			}
		})
	}
}
