package intercept

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"heliosian/internal/logging"
	"heliosian/internal/stripe"
)

type sampleSession struct {
	stripe.Session
	Email   string
	Lines   []stripe.Line
	Success string
	Cancel  string
}

func (s *sampleSession) Total() string {
	cents := 0
	for _, l := range s.Lines {
		cents += l.Cents
	}
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

type sampleStripe struct {
	webhook, secret, page string
	mu                    sync.Mutex
	sessions              map[string]*sampleSession
	next                  int
}

var (
	lineField     = regexp.MustCompile(`^line_items\[(\d+)\]\[price_data\]\[(unit_amount|product_data\]\[name)\]$`)
	metadataField = regexp.MustCompile(`^metadata\[(.+)\]$`)
)

func Stripe(webhook, secret string) http.Handler {
	s := &sampleStripe{webhook: webhook, secret: secret, sessions: map[string]*sampleSession{}}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		logging.Fatal("intercept: listen for the sample checkout page", "error", err)
	}
	s.page = "http://" + listener.Addr().String()
	pages := http.NewServeMux()
	pages.HandleFunc("GET /c/{id}", s.checkoutPage)
	pages.HandleFunc("POST /c/{id}/pay", s.pay)
	go func() {
		logging.Fatal("intercept: serve the sample checkout page", "error", http.Serve(listener, pages))
	}()
	api := http.NewServeMux()
	api.HandleFunc("POST /v1/checkout/sessions", s.create)
	api.HandleFunc("GET /v1/checkout/sessions/{id}", s.get)
	api.HandleFunc("POST /v1/checkout/sessions/{id}/expire", s.expire)
	return api
}

func (s *sampleStripe) create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	lines := map[int]*stripe.Line{}
	meta := map[string]string{}
	for k, v := range r.PostForm {
		if m := lineField.FindStringSubmatch(k); m != nil {
			i, _ := strconv.Atoi(m[1])
			if lines[i] == nil {
				lines[i] = &stripe.Line{}
			}
			if m[2] == "unit_amount" {
				lines[i].Cents, _ = strconv.Atoi(v[0])
			} else {
				lines[i].Name = v[0]
			}
		}
		if m := metadataField.FindStringSubmatch(k); m != nil {
			meta[m[1]] = v[0]
		}
	}
	s.mu.Lock()
	s.next++
	id := fmt.Sprintf("cs_sample_%d_%d", time.Now().Unix(), s.next)
	session := &sampleSession{Session: stripe.Session{ID: id, URL: s.page + "/c/" + id, Status: "open", PaymentStatus: "unpaid", Metadata: meta},
		Email: r.PostForm.Get("customer_email"), Success: r.PostForm.Get("success_url"), Cancel: r.PostForm.Get("cancel_url")}
	for i := range len(lines) {
		session.Lines = append(session.Lines, *lines[i])
	}
	s.sessions[id] = session
	s.mu.Unlock()
	slog.Info("intercepted stripe: opened a sample checkout, charged nothing", "session", id, "total", session.Total(), "url", session.URL)
	writeJSON(w, session.Session)
}

func (s *sampleStripe) session(w http.ResponseWriter, r *http.Request) (*sampleSession, bool) {
	s.mu.Lock()
	session, ok := s.sessions[r.PathValue("id")]
	s.mu.Unlock()
	if !ok {
		http.Error(w, `{"error":{"message":"No such checkout.session"}}`, http.StatusNotFound)
	}
	return session, ok
}

func (s *sampleStripe) get(w http.ResponseWriter, r *http.Request) {
	if session, ok := s.session(w, r); ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		writeJSON(w, session.Session)
	}
}

func (s *sampleStripe) expire(w http.ResponseWriter, r *http.Request) {
	session, ok := s.session(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if session.Status != "open" {
		http.Error(w, `{"error":{"message":"Only Checkout Sessions with a status of open can be expired."}}`, http.StatusBadRequest)
		return
	}
	session.Status = "expired"
	writeJSON(w, session.Session)
}

var checkoutPage = template.Must(template.New("checkout").Funcs(template.FuncMap{"div": func(c int) int { return c / 100 }, "mod": func(c int) int { return c % 100 }}).Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Sample checkout</title>
<style>body{font-family:-apple-system,Segoe UI,Roboto,sans-serif;background:#f6f9fc;color:#1a1f36;margin:0;padding:40px 16px}main{max-width:440px;margin:0 auto;background:#fff;border-radius:12px;padding:28px;box-shadow:0 2px 12px rgba(0,0,0,.08)}h1{font-size:20px;margin:0 0 4px}p{color:#697386;font-size:14px}table{width:100%;border-collapse:collapse;margin:18px 0}td{padding:8px 0;border-bottom:1px solid #e3e8ee;font-size:15px}td+td{text-align:right}.total td{font-weight:700;border:0}button{width:100%;padding:12px;border:0;border-radius:8px;background:#635bff;color:#fff;font-size:16px;font-weight:600;cursor:pointer}a{display:block;text-align:center;margin-top:14px;color:#635bff;font-size:14px}</style>
</head><body><main>
<h1>Sample checkout</h1>
<p>The sample server stands in for Stripe: nothing is charged. {{.Email}}</p>
<table>{{range .Lines}}<tr><td>{{.Name}}</td><td>{{printf "$%d.%02d" (div .Cents) (mod .Cents)}}</td></tr>{{end}}
<tr class="total"><td>Total</td><td>{{.Total}}</td></tr></table>
{{if eq .Status "open"}}<form method="post" action="/c/{{.ID}}/pay"><button>Pay {{.Total}}</button></form><a href="{{.Cancel}}">Back</a>
{{else}}<p>This checkout is {{.Status}}.</p><a href="{{.Cancel}}">Back</a>{{end}}
</main></body></html>`))

func (s *sampleStripe) checkoutPage(w http.ResponseWriter, r *http.Request) {
	session, ok := s.session(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := checkoutPage.Execute(w, session); err != nil {
		slog.Error("intercepted stripe: draw the sample checkout", "error", err)
	}
}

func (s *sampleStripe) pay(w http.ResponseWriter, r *http.Request) {
	session, ok := s.session(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	if session.Status != "open" {
		s.mu.Unlock()
		http.Redirect(w, r, "/c/"+session.ID, http.StatusSeeOther)
		return
	}
	session.Status, session.PaymentStatus = "complete", "paid"
	event, err := json.Marshal(map[string]any{"id": "evt_" + session.ID, "type": "checkout.session.completed", "data": map[string]any{"object": session.Session}})
	s.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req, err := http.NewRequest(http.MethodPost, s.webhook, bytes.NewReader(event))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", stripe.Header(s.secret, event, time.Now()))
	local := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	res, err := local.Do(req)
	if err != nil {
		slog.Error("intercepted stripe: send the webhook", "url", s.webhook, "error", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	res.Body.Close()
	slog.Info("intercepted stripe: paid a sample checkout", "session", session.ID, "webhook", res.Status)
	http.Redirect(w, r, strings.ReplaceAll(session.Success, "{CHECKOUT_SESSION_ID}", session.ID), http.StatusSeeOther)
}
