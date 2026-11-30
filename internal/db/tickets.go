package db

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/mail"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const (
	ticketSystem   = "tickets"
	ticketsMax     = 20
	stripeMinCents = 50
	// Stripe Checkout takes at most 100 lines, one per payment.
	checkoutLinesMax = 100
)

type ticketPick struct {
	Type    string        `json:"type"`
	Person  string        `json:"person"`
	Name    string        `json:"name"`
	Child   bool          `json:"child"`
	Amount  string        `json:"amount"`
	Answers []guestAnswer `json:"answers"`
}

type guestAnswer struct {
	Question string `json:"question"`
	Value    string `json:"value"`
}

func (m *Model) guestAnswerEdits(event store.Row, guest, buyer, at string, child bool, answers []guestAnswer) ([]Edit, error) {
	edits := []Edit{}
	for _, a := range answers {
		q, ok := m.Table("QUESTION").Get(a.Question)
		if !ok || q["group"] != event["id"] {
			return nil, access.Invalid("%s doesn't ask that", event["name"])
		}
		if q["asked"] == "household" || (q["asked"] == "adults" && child) || (q["asked"] == "kids" && !child) {
			return nil, access.Invalid("%q isn't asked of that guest", q["text"])
		}
		value := strings.TrimSpace(a.Value)
		if value == "" {
			continue
		}
		edits = append(edits, Edit{Insert: "ANSWER", Row: map[string]any{"question": q["id"], "person": guest, "value": value, "added": at, "added_by": buyer}})
	}
	return edits, nil
}

type itemPick struct {
	Item     string `json:"item"`
	Quantity int    `json:"quantity"`
	Amount   string `json:"amount"`
}

type ticketOrder struct {
	Event   string       `json:"event"`
	Tickets []ticketPick `json:"tickets"`
	Items   []itemPick   `json:"items"`
}

func (m *Model) itemsBought(item, buyer string) int {
	n := 0
	for _, p := range m.Table("PAYMENT").Referencing("group", item) {
		if p["person"] == buyer && p["status"] != "cancelled" {
			n++
		}
	}
	return n
}

type visitorTicketOrder struct {
	ticketOrder
	Name  string `json:"name"`
	Email string `json:"email"`
}

type ticketsBought struct {
	Tickets int    `json:"tickets"`
	Pay     string `json:"pay,omitempty"`
}

func (m *Model) sold(event, kind string) []store.Row {
	out := []store.Row{}
	for _, g := range m.Table("GROUP").Referencing("parent", event) {
		if g["kind"] == kind && g["status"] == "open" {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(x, y store.Row) int {
		return cmp.Or(strings.Compare(x["order"], y["order"]), strings.Compare(x["id"], y["id"]))
	})
	return out
}

func (m *Model) ticketHolder(event, person string) bool {
	for _, t := range m.sold(event, "ticket") {
		if row, ok := m.Table("MEMBER").Find(t["id"], person); ok && row["member"] == "yes" {
			return true
		}
	}
	return false
}

func (iv *Invitations) rsvpTicketNotice(m *Model, g store.Row, person string, l *mail.Letter) bool {
	children := m.Table("GROUP").Referencing("parent", g["id"])
	if len(children) == 0 {
		return false
	}
	p, _ := m.Table("PERSON").Get(person)
	kid, visitor := m.isKid(person), p["source"] == "guest"
	paidType, freeType, available := false, false, false
	for _, ticket := range children {
		if ticket["kind"] != "ticket" {
			continue
		}
		if row, ok := m.Table("MEMBER").Find(ticket["id"], person); ok && memberAs(row) == "yes" {
			payment, billed := m.paymentFor(ticket, person)
			if !billed || payment["status"] == "paid" {
				return false
			}
			l.Heading = "Your ticket still needs payment"
			l.Intro = "Your RSVP was recorded. A ticket is reserved for you and payment is still due."
			l.Picture = ""
			if payment["person"] == person && payment["status"] == "" {
				l.Pay = "Pay for your ticket"
				l.PayLink = iv.config.Origin("celebrate") + PayPath(iv.config.PayKey, []string{payment["id"]})
			}
			return true
		}
		if ticket["status"] != "open" || !agesFit(ticket["ages"], kid, visitor) {
			continue
		}
		if centsOf(ticket["price"]) > 0 && !variablePrice(ticket) {
			paidType = true
		} else {
			freeType = true
		}
		capacity, _ := strconv.Atoi(ticket["capacity"])
		available = available || capacity <= 0 || m.directMemberCount(ticket["id"]) < capacity
	}
	if !paidType {
		return false
	}
	l.Heading = "You don't have a ticket yet"
	l.Intro = "Your RSVP was recorded. You need to buy and pay for a ticket to attend."
	if freeType {
		l.Intro = "Your RSVP was recorded. Choose a ticket for yourself and pay if your selection has a price."
	}
	l.Picture = ""
	_, public := m.publicInvitation(g["id"])
	switch {
	case g["sales_closed"] == "Yes" || g["status"] != "open" || passed(g, time.Now()):
		l.Intro = "Your RSVP was recorded. You need a ticket to attend. Ticket sales are closed."
	case !available:
		l.Intro = "Your RSVP was recorded. You need a ticket to attend. Tickets are currently sold out."
	case m.students()[person]:
		l.Intro = "Your RSVP was recorded. Ask a parent to buy your ticket."
		if freeType {
			l.Intro = "Your RSVP was recorded. Ask a parent to get your ticket and pay if it has a price."
		}
	case visitor && !public || g["theme"] == "":
		l.Intro += " Contact the hosts for tickets."
	default:
		purchase := iv.config.Origin(iv.appOf(g)) + g["path"]
		button := "Buy tickets"
		if freeType {
			button = "Get tickets"
		}
		if l.Path == purchase {
			l.Button = button
		} else {
			l.Pay, l.PayLink = button, purchase
		}
	}
	return true
}

func agesFit(ages string, kid, guest bool) bool {
	switch ages {
	case "adults":
		return !kid
	case "kids":
		return kid || guest
	}
	return true
}

func variablePrice(g store.Row) bool {
	return g["pricing"] == "suggested" || (g["kind"] == "item" && g["price"] == "")
}

func amountCents(text string) (int, bool) {
	clean := strings.NewReplacer("$", "", ",", "", " ", "").Replace(strings.TrimSpace(text))
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil || f < 0 || f > 1e6 {
		return 0, false
	}
	return int(f*100 + 0.5), true
}

func paidCents(g store.Row, amount string) (int, error) {
	cents := centsOf(g["price"])
	if variablePrice(g) && strings.TrimSpace(amount) != "" {
		c, ok := amountCents(amount)
		if !ok {
			return 0, access.Invalid("%q isn't an amount to pay for %s", amount, g["name"])
		}
		cents = c
	}
	if cents > 0 && cents < stripeMinCents {
		return 0, access.Invalid("pay at least $0.50 for %s, or nothing", g["name"])
	}
	return cents, nil
}

func dollars(cents int) string {
	return strconv.FormatFloat(float64(cents)/100, 'f', -1, 64)
}

// ticketEdits writes an order for buyer: each ticket a membership of its type, for someone in the buyer's household or a guest
// named here, of the ticket's ages, and with room; each paid ticket and item a payment the buyer owes. paid lists the payment edits.
func (m *Model) ticketEdits(event store.Row, buyer string, order ticketOrder, at string) (edits []Edit, paid []int, err error) {
	types, items := map[string]store.Row{}, map[string]store.Row{}
	for _, t := range m.sold(event["id"], "ticket") {
		types[t["id"]] = t
	}
	for _, it := range m.sold(event["id"], "item") {
		items[it["id"]] = it
	}
	household := m.householdOf(buyer)
	holders := []string{}
	taken := map[string]int{}
	for i, pick := range order.Tickets {
		t, ok := types[pick.Type]
		if !ok {
			return nil, nil, access.Invalid("%s doesn't sell that ticket", event["name"])
		}
		holder := pick.Person
		name := strings.Join(strings.Fields(pick.Name), " ")
		switch {
		case holder != "":
			if !slices.Contains(household, holder) {
				return nil, nil, access.Forbidden("take tickets for your household, or name a guest")
			}
			if slices.Contains(holders, holder) || m.ticketHolder(event["id"], holder) {
				return nil, nil, access.Invalid("%s already has a ticket", m.nameOf(holder))
			}
			p, _ := m.Table("PERSON").Get(holder)
			if !agesFit(t["ages"], m.isKid(holder), p["source"] == "guest") {
				return nil, nil, access.Invalid("%s can't hold a %s ticket", m.nameOf(holder), t["name"])
			}
			holders = append(holders, holder)
		case name != "":
			if !agesFit(t["ages"], pick.Child, true) {
				return nil, nil, access.Invalid("%s is a child and can't hold a %s ticket", name, t["name"])
			}
			as := "t" + strconv.Itoa(i)
			guest := map[string]any{"source": "guest", "name_long_override": name}
			if pick.Child {
				guest["child"] = true
			}
			edits = append(edits, Edit{Insert: "PERSON", As: as, Row: guest})
			holder = "@" + as
			edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": event["id"], "person": holder, "member": "yes", "guest_of": buyer, "added_by": buyer, "added": at}})
			if event["rsvp_yes"] != "" {
				edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": event["rsvp_yes"], "person": holder, "member": "yes", "added_by": buyer, "added": at}})
			}
			answered, err := m.guestAnswerEdits(event, holder, buyer, at, pick.Child, pick.Answers)
			if err != nil {
				return nil, nil, err
			}
			edits = append(edits, answered...)
		default:
			return nil, nil, access.Invalid("say who each ticket is for")
		}
		taken[t["id"]]++
		capacity, _ := strconv.Atoi(t["capacity"])
		if capacity > 0 && m.directMemberCount(t["id"])+taken[t["id"]] > capacity {
			return nil, nil, access.Invalid("%s tickets are sold out", t["name"])
		}
		cents, err := paidCents(t, pick.Amount)
		if err != nil {
			return nil, nil, err
		}
		if cents > 0 {
			paid = append(paid, len(edits))
			edits = append(edits, Edit{Insert: "PAYMENT", Row: map[string]any{"person": buyer, "for": holder, "group": t["id"], "amount": dollars(cents), "added": at}})
		}
		row := map[string]any{"group": t["id"], "person": holder, "member": "yes", "added_by": buyer, "added": at}
		if !slices.Contains(household, holder) {
			row["guest_of"] = buyer
		}
		edits = append(edits, Edit{Insert: "MEMBER", Row: row})
	}
	taking := map[string]int{}
	for _, pick := range order.Items {
		it, ok := items[pick.Item]
		if !ok {
			return nil, nil, access.Invalid("%s doesn't sell that", event["name"])
		}
		count := pick.Quantity
		if variablePrice(it) {
			count = 1
		}
		if count < 0 || count > ticketsMax {
			return nil, nil, access.Invalid("choose between 0 and %d of %s", ticketsMax, it["name"])
		}
		taking[it["id"]] += count
		if most, _ := strconv.Atoi(it["per_person"]); most > 0 && m.itemsBought(it["id"], buyer)+taking[it["id"]] > most {
			return nil, nil, access.Invalid("take at most %d of %s", most, it["name"])
		}
		cents, err := paidCents(it, pick.Amount)
		if err != nil {
			return nil, nil, err
		}
		for range count {
			if cents > 0 {
				paid = append(paid, len(edits))
				edits = append(edits, Edit{Insert: "PAYMENT", Row: map[string]any{"person": buyer, "group": it["id"], "amount": dollars(cents), "added": at}})
			}
		}
	}
	if len(order.Tickets) > ticketsMax {
		return nil, nil, access.Invalid("take at most %d tickets at once", ticketsMax)
	}
	if len(paid) > checkoutLinesMax {
		return nil, nil, access.Invalid("buy at most %d things at once", checkoutLinesMax)
	}
	if len(edits) == 0 {
		return nil, nil, access.Invalid("choose a ticket or something to buy")
	}
	return edits, paid, nil
}

func (iv *Invitations) buyTickets(ctx context.Context, m *Model, env Env, actor access.Actor, order ticketOrder) (ticketsBought, error) {
	g, ok := m.Table("GROUP").Get(order.Event)
	if !ok || g["kind"] != "event" {
		return ticketsBought{}, access.Missing("no event %s", order.Event)
	}
	visible, err := m.passes(ctx, env, "GROUP", g["id"], "(and (visible @row) (not (student @viewer)))")
	if err != nil {
		return ticketsBought{}, err
	}
	if !visible {
		return ticketsBought{}, access.Forbidden("you can't buy tickets to that")
	}
	return iv.sell(ctx, g["id"], env.Viewer, order, time.Now())
}

func (iv *Invitations) sell(ctx context.Context, event, buyer string, order ticketOrder, now time.Time) (ticketsBought, error) {
	var bought ticketsBought
	var payments []string
	_, err := iv.s.Transact(ctx, access.System(ticketSystem), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, ok := m.Table("GROUP").Get(event)
		if !ok || g["status"] != "open" || g["sales_closed"] == "Yes" {
			return access.Forbidden("that event isn't taking tickets")
		}
		if last := cmp.Or(g["end"], g["start"]); last != "" && last[:min(len(last), len(DateLayout))] < now.In(School).Format(DateLayout) {
			return access.Forbidden("this event has happened")
		}
		edits, paid, err := m.ticketEdits(g, buyer, order, stamp(now))
		if err != nil {
			return err
		}
		ids, err := stageEdits(iv.s, tx, Env{System: ticketSystem, Viewer: buyer, Now: now}, edits, "tickets", true)
		if err != nil {
			return err
		}
		for _, i := range paid {
			payments = append(payments, ids[i])
		}
		bought.Tickets = len(order.Tickets)
		return nil
	})
	if err != nil {
		return ticketsBought{}, err
	}
	if len(payments) > 0 {
		bought.Pay = PayPath(iv.config.PayKey, payments)
	}
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(event)
	go iv.ticketsLetter(context.WithoutCancel(ctx), m, g, buyer, payments, now)
	slog.InfoContext(ctx, "tickets: sold", "event", event, "tickets", bought.Tickets, "payments", len(payments))
	return bought, nil
}

func (iv *Invitations) ticketsLetter(ctx context.Context, m *Model, g store.Row, buyer string, payments []string, now time.Time) {
	lines := []string{}
	total := 0
	unpaidTicket := false
	for _, t := range m.sold(g["id"], "ticket") {
		for _, mem := range m.Table("MEMBER").Referencing("group", t["id"]) {
			if mem["member"] != "yes" || (mem["added_by"] != buyer && mem["person"] != buyer) {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s · %s", m.placeName(mem["person"]), t["name"]))
		}
	}
	for _, id := range payments {
		row, _ := m.Table("PAYMENT").Get(id)
		total += centsOf(row["amount"])
		if row["for"] != "" && row["status"] == "" {
			unpaidTicket = true
		}
		if row["for"] == "" {
			it, _ := m.Table("GROUP").Get(row["group"])
			lines = append(lines, fmt.Sprintf("%s · $%s", it["name"], row["amount"]))
		}
	}
	l := iv.letter(g, iv.config.Origin(iv.appOf(g))+g["path"])
	subject := "Your tickets: " + g["name"]
	l.Heading = "Your tickets"
	l.Intro = fmt.Sprintf("%s - here's what you have for %s.", m.greeting(buyer), g["name"])
	l.Rows = [][2]string{{"Tickets", strings.Join(lines, "\n")}}
	l.Button = "Open the invitation"
	if total > 0 {
		l.Rows = append(l.Rows, [2]string{"Total", "$" + dollars(total)})
		l.Pay = "Pay $" + dollars(total)
		l.PayLink = iv.config.Origin("celebrate") + PayPath(iv.config.PayKey, payments)
		l.Footnote = "If you've already paid, Stripe has emailed your receipt and there's nothing more to do."
	}
	if unpaidTicket {
		subject = "Pay for your tickets to " + g["name"]
		l.Heading = "Pay for your tickets"
		l.Intro = fmt.Sprintf("Your order for %s includes tickets that still need payment. Pay below to complete your purchase.", g["name"])
		l.Picture = ""
	}
	iv.sendNow(ctx, m, g, "notice", []string{buyer}, l.Message(subject, nil, nil, nil))
}

func (iv *Invitations) visitorTickets(w http.ResponseWriter, r *http.Request) {
	var order visitorTicketOrder
	if !serve.Decode(w, r, &order) {
		return
	}
	check := visitorOrder{Name: order.Name, Email: order.Email, People: []string{order.Name}}
	address, err := check.checked()
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	now := time.Now()
	key := r.PathValue("key")
	if err := iv.limits.check(address, key, now); err != nil {
		serve.Error(w, r, err)
		return
	}
	m := iv.s.Model()
	g, ok := m.publicInvitation(key)
	if !ok {
		serve.Error(w, r, access.Missing("that invitation is not open to everyone"))
		return
	}
	buyer := m.personAt(address)
	if buyer == "" {
		ids, err := Write(r.Context(), iv.s, access.System(ticketSystem), Env{System: ticketSystem, Now: now}, Batch{Batch: []Edit{
			{Insert: "PERSON", As: "buyer", Row: map[string]any{"source": "guest", "name_long_override": check.Name}},
			{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@buyer", "address": address, "primary": true, "source": "guest"}},
		}})
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		buyer = ids[0]
	}
	for i, t := range order.Tickets {
		order.Tickets[i].Person = ""
		if strings.EqualFold(strings.Join(strings.Fields(t.Name), " "), check.Name) {
			order.Tickets[i].Person, order.Tickets[i].Name = buyer, ""
		}
	}
	order.Event = g["id"]
	bought, err := iv.sell(r.Context(), g["id"], buyer, order.ticketOrder, now)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	serve.Write(w, r, http.StatusOK, bought)
}

type extSold struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Price     string `json:"price,omitempty"`
	Suggested bool   `json:"suggested,omitempty"`
	Ages      string `json:"ages,omitempty"`
	About     string `json:"about,omitempty"`
	PerPerson string `json:"perPerson,omitempty"`
}

func (m *Model) soldToVisitors(event string) []extSold {
	out := []extSold{}
	if g, _ := m.Table("GROUP").Get(event); g["sales_closed"] == "Yes" {
		return out
	}
	for _, kind := range []string{"ticket", "item"} {
		for _, g := range m.sold(event, kind) {
			out = append(out, extSold{ID: g["id"], Kind: kind, Name: g["name"], Price: g["price"], Suggested: g["pricing"] == "suggested", Ages: g["ages"], About: g["description"], PerPerson: g["per_person"]})
		}
	}
	return out
}
