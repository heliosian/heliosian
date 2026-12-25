package db

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/serve"
	"heliosian/internal/store"
	"heliosian/internal/stripe"
)

const StripeHookPath = "/open/payments/stripe"

const (
	stripeSystem = "stripe"
	payPrefix    = "pay|"
	metadataMax  = 490
	// Stripe's shortest checkout is 30 minutes.
	checkoutHold = 31 * time.Minute
)

type CheckoutConfig struct {
	Stripe *stripe.Client
	Key    []byte
	Origin func(app string) string
}

type Checkout struct {
	s      *Store
	config CheckoutConfig
	places sync.Mutex
}

func NewCheckout(s *Store, config CheckoutConfig) *Checkout {
	return &Checkout{s: s, config: config}
}

func PayPath(key []byte, payments []string) string {
	payload := payPrefix + strings.Join(payments, ",")
	return "/open/pay/" + auth.Sign(key, payload)
}

func payToken(key []byte, token string) ([]string, bool) {
	payload, ok := auth.Signed(key, token)
	if !ok {
		return nil, false
	}
	ids, ok := strings.CutPrefix(payload, payPrefix)
	if !ok || ids == "" {
		return nil, false
	}
	return strings.Split(ids, ","), true
}

type placeHold struct {
	*Checkout
}

func (c *Checkout) hold() placeHold {
	c.places.Lock()
	return placeHold{c}
}

func (h placeHold) release() {
	h.places.Unlock()
}

func (c *Checkout) RegisterAPI(api *http.ServeMux, tokens auth.Tokens) {
	api.HandleFunc("POST /api/do/checkout", modelAction(c.s, tokens, func(ctx context.Context, m *Model, env Env, _ access.Actor, ask struct {
		Payments []string `json:"payments"`
	}) (map[string]string, error) {
		owed, err := m.owedBy(ctx, env, ask.Payments)
		if err != nil {
			return nil, err
		}
		if len(owed) == 0 {
			return nil, access.Invalid("nothing there is yours to pay")
		}
		return map[string]string{"pay": PayPath(c.config.Key, owed)}, nil
	}))
}

func (c *Checkout) RegisterPay(mux *http.ServeMux) {
	mux.HandleFunc("GET /open/pay/{token}", c.pay)
}

func (c *Checkout) RegisterHook(mux *http.ServeMux) {
	mux.HandleFunc("POST "+StripeHookPath, c.event)
}

func (m *Model) owedBy(ctx context.Context, env Env, ids []string) ([]string, error) {
	quoted := []string{}
	for _, id := range ids {
		quoted = append(quoted, strconv.Quote(id))
	}
	if len(quoted) == 0 {
		return nil, nil
	}
	q, err := Parse(fmt.Sprintf("(from PAYMENT @p (where (in id %s) (blank status) (in person (household @viewer))))", strings.Join(quoted, " ")))
	if err != nil {
		return nil, err
	}
	result := m.Run(ctx, q, env)
	return result.IDs, result.Err
}

func (m *Model) owedRows(ids []string) []store.Row {
	out := []store.Row{}
	for _, id := range ids {
		if row, ok := m.Table("PAYMENT").Get(id); ok && row["status"] == "" {
			out = append(out, row)
		}
	}
	return out
}

func (m *Model) paymentLine(row store.Row) stripe.Line {
	g, _ := m.Table("GROUP").Get(row["group"])
	name := cmp.Or(row["name"], g["name"])
	if g["kind"] == "ticket" || g["kind"] == "item" {
		event, _ := m.Table("GROUP").Get(g["parent"])
		name = event["name"] + " · " + g["name"]
	}
	if row["for"] != "" {
		name = fmt.Sprintf("%s ticket · %s", name, m.placeName(row["for"]))
	}
	return stripe.Line{Name: name, Cents: centsOf(row["amount"])}
}

func (c *Checkout) paidReturn(m *Model, ids []string) string {
	for _, id := range ids {
		row, ok := m.Table("PAYMENT").Get(id)
		if !ok {
			continue
		}
		g, ok := m.Table("GROUP").Get(row["group"])
		if g["kind"] == "ticket" || g["kind"] == "item" {
			event, _ := m.Table("GROUP").Get(g["parent"])
			return c.config.Origin(eventApp(event)) + event["path"]
		}
		if ok && g["href"] != "" {
			return g["href"]
		}
	}
	return ""
}

func (c *Checkout) pay(w http.ResponseWriter, r *http.Request) {
	ids, ok := payToken(c.config.Key, r.PathValue("token"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	m := c.s.Model()
	back := c.paidReturn(m, ids)
	if back == "" {
		http.NotFound(w, r)
		return
	}
	owed := m.owedRows(ids)
	if len(owed) == 0 {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	url, err := c.open(r.Context(), ids, back, r.URL.Path)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

func (c *Checkout) open(ctx context.Context, ids []string, back, link string) (string, error) {
	hold := c.hold()
	defer hold.release()
	m := c.s.Model()
	owed := m.owedRows(ids)
	opened := []string{}
	for _, row := range owed {
		if row["stripe_checkout"] != "" && !slices.Contains(opened, row["stripe_checkout"]) {
			opened = append(opened, row["stripe_checkout"])
		}
	}
	if len(owed) > checkoutLinesMax {
		return "", access.Invalid("that's more than %d things to pay at once; pay them from each purchase's email", checkoutLinesMax)
	}
	live := []stripe.Session{}
	for _, id := range opened {
		session, err := c.config.Stripe.Get(ctx, id)
		if err != nil {
			return "", err
		}
		switch session.Status {
		case "complete":
			covers := metadataPayments(session.Metadata)
			owed = slices.DeleteFunc(owed, func(row store.Row) bool { return slices.Contains(covers, row["id"]) })
		case "open":
			live = append(live, session)
		}
	}
	if len(owed) == 0 {
		return back, nil
	}
	payable, limited, err := hold.payable(ctx, m, owed)
	if err != nil {
		return "", err
	}
	reuse := ""
	for _, session := range live {
		if reuse == "" && sameSet(metadataPayments(session.Metadata), payable) {
			reuse = session.URL
			continue
		}
		if _, err := c.config.Stripe.Expire(ctx, session.ID); err != nil {
			return "", err
		}
	}
	if reuse != "" {
		return reuse, nil
	}
	if len(payable) == 0 {
		return "", access.Refuse(http.StatusConflict, "These tickets can't be paid for right now: they are off sale or sold out, someone else is paying for the last place, or their holder isn't coming. A place held in someone's checkout frees up within about half an hour.")
	}
	paying := []string{}
	lines := []stripe.Line{}
	for _, row := range payable {
		paying = append(paying, row["id"])
		lines = append(lines, m.paymentLine(row))
	}
	ask := stripe.Checkout{
		Email:    m.addressOf(payable[0]["person"]),
		Lines:    lines,
		Success:  back + "?paid=1",
		Cancel:   back + "?unpaid=" + strings.TrimPrefix(link, "/open/pay/"),
		Metadata: paymentMetadata(paying),
	}
	if limited {
		ask.Expires = time.Now().Add(checkoutHold)
	}
	session, err := c.config.Stripe.Create(ctx, ask)
	if err != nil {
		return "", err
	}
	_, err = serverBuildFor(ctx, c.s, access.Asked(stripeSystem), stripeSystem, func(m *Model, w *pendingWrites) error {
		if len(m.owedRows(paying)) < len(paying) {
			return access.Refuse(http.StatusConflict, "One of these has just been paid or cancelled. Open the link again for what's left.")
		}
		for _, id := range paying {
			w.add(Edit{Set: id, Cells: map[string]any{"stripe_checkout": session.ID}})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "checkout: opened", "session", session.ID, "payments", len(paying))
	return session.URL, nil
}

func (h placeHold) payable(ctx context.Context, m *Model, owed []store.Row) (out []store.Row, limited bool, err error) {
	asked := map[string]bool{}
	for _, row := range owed {
		asked[row["id"]] = true
	}
	left := map[string]int{}
	for _, row := range owed {
		if m.salesStopped(row) {
			continue
		}
		if !m.tentative(row) {
			out = append(out, row)
			continue
		}
		if m.declined(row) {
			continue
		}
		g, _ := m.Table("GROUP").Get(row["group"])
		capacity, _ := strconv.Atoi(g["capacity"])
		if capacity <= 0 {
			out = append(out, row)
			continue
		}
		if _, counted := left[g["id"]]; !counted {
			held, err := h.inCheckout(ctx, m, g["id"], asked)
			if err != nil {
				return nil, false, err
			}
			left[g["id"]] = capacity - m.placesTaken(g["id"]) - held
		}
		if left[g["id"]] > 0 {
			left[g["id"]]--
			out = append(out, row)
			limited = true
		}
	}
	return out, limited, nil
}

func (h placeHold) inCheckout(ctx context.Context, m *Model, ticket string, except map[string]bool) (int, error) {
	holding := map[string]bool{}
	held := 0
	for _, row := range m.Table("PAYMENT").Referencing("group", ticket) {
		id := row["stripe_checkout"]
		if id == "" || except[row["id"]] || !m.tentative(row) {
			continue
		}
		live, asked := holding[id]
		if !asked {
			session, err := h.config.Stripe.Get(ctx, id)
			if err != nil {
				return 0, err
			}
			live = session.Status != "expired"
			holding[id] = live
		}
		if live {
			held++
		}
	}
	return held, nil
}

func (h placeHold) closeCheckout(ctx context.Context, id string) (closed bool, err error) {
	session, err := h.config.Stripe.Get(ctx, id)
	if err != nil || session.Status == "complete" {
		return false, err
	}
	if session.Status == "open" {
		_, err = h.config.Stripe.Expire(ctx, session.ID)
	}
	return err == nil, err
}

func (h placeHold) closeCheckouts(ctx context.Context, rows []store.Row) error {
	for _, row := range rows {
		if row["stripe_checkout"] == "" {
			continue
		}
		closed, err := h.closeCheckout(ctx, row["stripe_checkout"])
		if err != nil {
			return err
		}
		if !closed {
			return access.Refuse(http.StatusConflict, "a payment for that ticket has gone through or is processing, so it can't be changed")
		}
	}
	return nil
}

func sameSet(ids []string, rows []store.Row) bool {
	if len(ids) != len(rows) {
		return false
	}
	for _, row := range rows {
		if !slices.Contains(ids, row["id"]) {
			return false
		}
	}
	return true
}

func paymentMetadata(ids []string) map[string]string {
	out := map[string]string{}
	part := ""
	for _, id := range ids {
		if len(part)+len(id)+1 > metadataMax {
			out["payments"+strconv.Itoa(len(out))] = part
			part = ""
		}
		part = strings.TrimPrefix(part+","+id, ",")
	}
	out["payments"+strconv.Itoa(len(out))] = part
	return out
}

func metadataPayments(meta map[string]string) []string {
	out := []string{}
	for i := 0; meta["payments"+strconv.Itoa(i)] != ""; i++ {
		out = append(out, strings.Split(meta["payments"+strconv.Itoa(i)], ",")...)
	}
	return out
}

func (c *Checkout) event(w http.ResponseWriter, r *http.Request) {
	e, err := c.config.Stripe.Event(r, time.Now())
	if err != nil {
		slog.WarnContext(r.Context(), "checkout: refused a stripe event", "error", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := c.settle(r.Context(), e); err != nil {
		slog.ErrorContext(r.Context(), "checkout: settle a stripe event", "event", e.ID, "type", e.Type, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (c *Checkout) settle(ctx context.Context, e stripe.Event) error {
	done, err := serverBuildFor(ctx, c.s, access.Asked(stripeSystem), stripeSystem, func(m *Model, w *pendingWrites) error {
		return m.settle(ctx, w, e)
	})
	if err != nil || len(done.ids) == 0 {
		return err
	}
	slog.InfoContext(ctx, "checkout: marked paid", "event", e.ID, "type", e.Type, "payments", len(done.ids))
	return nil
}

func (m *Model) settle(ctx context.Context, w *pendingWrites, e stripe.Event) error {
	switch e.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		var session stripe.Session
		if err := json.Unmarshal(e.Data.Object, &session); err != nil {
			return err
		}
		if session.PaymentStatus != "paid" {
			return nil
		}
		for _, id := range metadataPayments(session.Metadata) {
			row, ok := m.Table("PAYMENT").Get(id)
			if !ok {
				return fmt.Errorf("checkout %s paid for %s, which is not here yet", session.ID, id)
			}
			switch {
			case row["status"] == "paid" && row["stripe_checkout"] == session.ID:
			case row["status"] == "paid" || row["status"] == "cancelled":
				slog.ErrorContext(ctx, "checkout: paid for a payment already paid or cancelled; refund it", "session", session.ID, "payment", id, "status", row["status"], "before", cmp.Or(row["stripe_checkout"], row["stripe_invoice"]))
			default:
				w.add(Edit{Set: id, Cells: map[string]any{"status": "paid", "stripe_checkout": session.ID}})
			}
		}
	case "checkout.session.async_payment_failed":
		var session stripe.Session
		if err := json.Unmarshal(e.Data.Object, &session); err != nil {
			return err
		}
		for _, id := range metadataPayments(session.Metadata) {
			if row, ok := m.Table("PAYMENT").Get(id); ok && row["status"] == "" && row["stripe_checkout"] == session.ID {
				w.add(Edit{Set: id, Cells: map[string]any{"stripe_checkout": ""}})
			}
		}
	case "invoice.paid":
		var invoice stripe.Invoice
		if err := json.Unmarshal(e.Data.Object, &invoice); err != nil {
			return err
		}
		for _, row := range m.Table("PAYMENT").All() {
			if invoice.ID != "" && row["stripe_invoice"] == invoice.ID && (row["status"] == "" || row["status"] == "requested") {
				w.add(Edit{Set: row["id"], Cells: map[string]any{"status": "paid"}})
			}
		}
	}
	return nil
}
