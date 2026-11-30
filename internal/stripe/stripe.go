package stripe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	Host          = "api.stripe.com"
	eventMax      = 1 << 20
	signatureSpan = 5 * time.Minute
)

type Client struct {
	Key           string
	WebhookSecret string
}

type Line struct {
	Name  string
	Cents int
}

type Checkout struct {
	Email    string
	Lines    []Line
	Success  string
	Cancel   string
	Metadata map[string]string
	Expires  time.Time
}

type Session struct {
	ID            string            `json:"id"`
	URL           string            `json:"url"`
	Status        string            `json:"status"`
	PaymentStatus string            `json:"payment_status"`
	Metadata      map[string]string `json:"metadata"`
}

type Event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

type Invoice struct {
	ID string `json:"id"`
}

func (c *Client) call(ctx context.Context, method, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "https://"+Host+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("stripe %s %s: %s: %s", method, path, res.Status, body)
	}
	return json.Unmarshal(body, out)
}

func (c *Client) Create(ctx context.Context, co Checkout) (Session, error) {
	form := url.Values{
		"mode":                    {"payment"},
		"success_url":             {co.Success},
		"cancel_url":              {co.Cancel},
		"customer_email":          {co.Email},
		"payment_method_types[0]": {"card"},
	}
	if !co.Expires.IsZero() {
		form.Set("expires_at", strconv.FormatInt(co.Expires.Unix(), 10))
	}
	for i, l := range co.Lines {
		prefix := fmt.Sprintf("line_items[%d]", i)
		form.Set(prefix+"[quantity]", "1")
		form.Set(prefix+"[price_data][currency]", "usd")
		form.Set(prefix+"[price_data][unit_amount]", strconv.Itoa(l.Cents))
		form.Set(prefix+"[price_data][product_data][name]", l.Name)
	}
	for k, v := range co.Metadata {
		form.Set("metadata["+k+"]", v)
	}
	var s Session
	err := c.call(ctx, http.MethodPost, "/v1/checkout/sessions", form, &s)
	return s, err
}

func (c *Client) Get(ctx context.Context, id string) (Session, error) {
	var s Session
	err := c.call(ctx, http.MethodGet, "/v1/checkout/sessions/"+url.PathEscape(id), nil, &s)
	return s, err
}

func (c *Client) Expire(ctx context.Context, id string) (Session, error) {
	var s Session
	err := c.call(ctx, http.MethodPost, "/v1/checkout/sessions/"+url.PathEscape(id)+"/expire", url.Values{}, &s)
	return s, err
}

func (c *Client) Event(r *http.Request, now time.Time) (Event, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, eventMax))
	if err != nil {
		return Event{}, err
	}
	if err := Verify(c.WebhookSecret, r.Header.Get("Stripe-Signature"), body, now); err != nil {
		return Event{}, err
	}
	var e Event
	if err := json.Unmarshal(body, &e); err != nil {
		return Event{}, err
	}
	return e, nil
}

func Verify(secret, header string, body []byte, now time.Time) error {
	stamp := ""
	signatures := []string{}
	for part := range strings.SplitSeq(header, ",") {
		k, v, _ := strings.Cut(part, "=")
		switch k {
		case "t":
			stamp = v
		case "v1":
			signatures = append(signatures, v)
		}
	}
	at, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return fmt.Errorf("stripe signature has no time: %q", header)
	}
	if d := now.Sub(time.Unix(at, 0)); d > signatureSpan || d < -signatureSpan {
		return fmt.Errorf("stripe signature is %s old", d)
	}
	want := Sign(secret, stamp, body)
	for _, sig := range signatures {
		if hmac.Equal([]byte(sig), []byte(want)) {
			return nil
		}
	}
	return fmt.Errorf("stripe signature does not match")
}

func Sign(secret, stamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "." + string(body)))
	return hex.EncodeToString(mac.Sum(nil))
}

func Header(secret string, body []byte, now time.Time) string {
	stamp := strconv.FormatInt(now.Unix(), 10)
	return "t=" + stamp + ",v1=" + Sign(secret, stamp, body)
}
