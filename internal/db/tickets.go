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
	"heliosian/internal/cells"
	"heliosian/internal/mail"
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

func (m *Model) newGuestEdits(event store.Row, as, name, buyer, at string, child bool, answers []guestAnswer) ([]Edit, error) {
	person := map[string]any{"source": "guest", "name_long_override": name}
	if child {
		person["child"] = true
	}
	guest := "@" + as
	edits := []Edit{
		{Insert: "PERSON", As: as, Row: person},
		{Insert: "MEMBER", Row: map[string]any{"group": event["id"], "person": guest, "member": "yes", "guest_of": buyer, "added_by": buyer, "added": at}},
	}
	if event["rsvp_yes"] != "" {
		edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": event["rsvp_yes"], "person": guest, "member": "yes", "added_by": buyer, "added": at}})
	}
	answered, err := m.guestAnswerEdits(event, guest, buyer, at, child, answers)
	if err != nil {
		return nil, err
	}
	return append(edits, answered...), nil
}

type rsvpGuest struct {
	Event   string        `json:"event"`
	Name    string        `json:"name"`
	Child   bool          `json:"child"`
	Answers []guestAnswer `json:"answers"`
}

func (m *Model) rsvpGuestEdits(event store.Row, by string, ask rsvpGuest, now time.Time) ([]Edit, error) {
	tickets := m.offered(event["id"], "ticket")
	closed := event["sales_closed"] == "Yes"
	ticketed := closed && slices.ContainsFunc(tickets, func(t store.Row) bool { return agesFit(t["ages"], ask.Child, true) })
	selling := !closed && len(tickets) > 0
	if event["status"] != "open" || event["rsvp_yes"] == "" || passed(event, now) || selling || (!ticketed && !m.bringsGuests(event)) {
		return nil, access.Forbidden("that event isn't taking guests without a ticket")
	}
	if !slices.ContainsFunc(m.householdOf(by), func(p string) bool { return m.effectivelyIn(event["id"], p) || m.effectivelyIn(event["rsvp_yes"], p) }) {
		return nil, access.Forbidden("answer for your family before adding a guest")
	}
	name := strings.Join(strings.Fields(ask.Name), " ")
	if name == "" {
		return nil, access.Invalid("name your guest")
	}
	brought := 0
	for _, row := range m.Table("MEMBER").Referencing("group", event["id"]) {
		if row["guest_of"] != by || memberAs(row) != "yes" {
			continue
		}
		if strings.EqualFold(m.nameOf(row["person"]), name) {
			return nil, access.Invalid("%s is already your guest", name)
		}
		brought++
	}
	if brought >= ticketsMax {
		return nil, access.Invalid("bring at most %d guests", ticketsMax)
	}
	return m.newGuestEdits(event, "guest", name, by, stamp(now), ask.Child, ask.Answers)
}

func (iv *Invitations) addRSVPGuest(ctx context.Context, m *Model, env Env, _ access.Actor, ask rsvpGuest) (struct{}, error) {
	none := struct{}{}
	if err := iv.mayBuy(ctx, m, env, ask.Event); err != nil {
		return none, err
	}
	now := time.Now()
	_, err := iv.s.Transact(ctx, access.System(ticketSystem), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, ok := m.Table("GROUP").Get(ask.Event)
		if !ok {
			return access.Missing("no event %s", ask.Event)
		}
		edits, err := m.rsvpGuestEdits(g, env.Viewer, ask, now)
		if err != nil {
			return err
		}
		_, err = stageEdits(iv.s, tx, Env{System: ticketSystem, Viewer: env.Viewer, Now: now}, edits, "tickets", true)
		return err
	})
	if err != nil {
		return none, err
	}
	slog.InfoContext(ctx, "tickets: added a guest without a ticket", "event", ask.Event)
	return none, nil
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
	Owed    []string     `json:"owed"`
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

type ticketsBought struct {
	Tickets int      `json:"tickets"`
	Pay     string   `json:"pay,omitempty"`
	Notes   []string `json:"notes,omitempty"`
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

func forSale(g store.Row) bool {
	return g["status"] == "open" && g["sales_closed"] != "Yes"
}

func (m *Model) ticketType(event, id string) (store.Row, bool) {
	ticket, ok := m.Table("GROUP").Get(id)
	if !ok || ticket["parent"] != event || ticket["kind"] != "ticket" {
		return nil, false
	}
	return ticket, true
}

func (m *Model) offered(event, kind string) []store.Row {
	return slices.DeleteFunc(m.sold(event, kind), func(g store.Row) bool { return !forSale(g) })
}

func (m *Model) salesStopped(p store.Row) bool {
	if p["status"] != "" || p["stripe_invoice"] != "" {
		return false
	}
	g, _ := m.Table("GROUP").Get(p["group"])
	if g["kind"] != "ticket" && g["kind"] != "item" {
		return false
	}
	return g["sales_closed"] == "Yes"
}

func (m *Model) stoppedPicks(event, person string, household []string) ([]store.Row, bool) {
	picks := m.tentativePicks(event, person)
	held := 0
	for _, t := range m.Table("GROUP").Referencing("parent", event) {
		if row, ok := m.Table("MEMBER").Find(t["id"], person); t["kind"] == "ticket" && ok && memberAs(row) == "yes" {
			held++
		}
	}
	other := slices.ContainsFunc(picks, func(p store.Row) bool { return !m.salesStopped(p) || !slices.Contains(household, p["person"]) })
	return picks, held > 0 && held == len(picks) && !other
}

func (m *Model) tentative(p store.Row) bool {
	if p["for"] == "" || p["status"] != "" || p["stripe_invoice"] != "" {
		return false
	}
	g, _ := m.Table("GROUP").Get(p["group"])
	return g["kind"] == "ticket"
}

func (m *Model) placesTaken(ticket string) int {
	g := store.Row{"id": ticket}
	n := 0
	for _, row := range m.Table("MEMBER").Referencing("group", ticket) {
		if p, billed := m.paymentFor(g, row["person"]); memberAs(row) == "yes" && (!billed || !m.tentative(p)) {
			n++
		}
	}
	return n
}

// The No's own stamp decides, in whatever moment form the sheet stores, in school time. A worker or pay link that runs after the event passed still cancels a pick declined before then.
func (m *Model) declined(p store.Row) bool {
	t, _ := m.Table("GROUP").Get(p["group"])
	event, _ := m.Table("GROUP").Get(t["parent"])
	no, ok := m.Table("MEMBER").Find(event["rsvp_no"], p["for"])
	if event["rsvp_no"] == "" || !ok || memberAs(no) != "yes" {
		return false
	}
	at, err := cells.WhenIn(no["added"], School)
	bought, boughtErr := cells.WhenIn(p["added"], School)
	return err == nil && boughtErr == nil && !at.Before(bought) && !passed(event, at)
}

func (m *Model) ticketHolder(event, person string) bool {
	for _, t := range m.Table("GROUP").Referencing("parent", event) {
		if t["kind"] != "ticket" {
			continue
		}
		if row, ok := m.Table("MEMBER").Find(t["id"], person); ok && memberAs(row) == "yes" {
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
			if m.salesStopped(payment) {
				continue
			}
			l.Heading = "Your ticket still needs payment"
			l.Intro = "Your RSVP was recorded. Your ticket isn't held for you until it's paid for."
			l.Picture = ""
			if payment["person"] == person && payment["status"] == "" {
				l.Pay = "Pay for your ticket"
				l.PayLink = iv.config.Origin("celebrate") + PayPath(iv.config.PayKey, []string{payment["id"]})
			}
			return true
		}
		if !forSale(ticket) || !agesFit(ticket["ages"], kid, visitor) {
			continue
		}
		if centsOf(ticket["price"]) > 0 && !variablePrice(ticket) {
			paidType = true
		} else {
			freeType = true
		}
		capacity, _ := strconv.Atoi(ticket["capacity"])
		available = available || capacity <= 0 || m.placesTaken(ticket["id"]) < capacity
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
	case g["status"] != "open" || passed(g, time.Now()):
		l.Intro = "Your RSVP was recorded. You need a ticket to attend. Ticket sales are closed."
	case g["sales_closed"] == "Yes":
		l.Intro = "Your RSVP was recorded. You need a ticket to attend. Contact the hosts for tickets."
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

// ticketEdits writes an order for buyer: each ticket a membership of its type, for someone in the buyer's household or a guest
// named here, of the ticket's ages, and with room; each paid ticket and item a payment the buyer owes. paid lists the payment edits.
func (m *Model) ticketEdits(event store.Row, buyer string, order ticketOrder, at string, held map[string]int) (edits []Edit, paid []int, err error) {
	items := map[string]store.Row{}
	for _, it := range m.offered(event["id"], "item") {
		items[it["id"]] = it
	}
	household := m.householdOf(buyer)
	holders := []string{}
	taken := map[string]int{}
	for i, pick := range order.Tickets {
		t, ok := m.ticketType(event["id"], pick.Type)
		if !ok || !forSale(t) {
			return nil, nil, access.Invalid("%s doesn't sell that ticket", event["name"])
		}
		holder := pick.Person
		name := strings.Join(strings.Fields(pick.Name), " ")
		switch {
		case holder != "":
			if !slices.Contains(household, holder) && !m.ownGuest(event["id"], holder, buyer) {
				return nil, nil, access.Forbidden("take tickets for your household or your guests, or name a new guest")
			}
			stopped, replaced := m.stoppedPicks(event["id"], holder, household)
			if slices.Contains(holders, holder) || (m.ticketHolder(event["id"], holder) && !replaced) {
				return nil, nil, access.Invalid("%s already has a ticket", m.nameOf(holder))
			}
			if replaced {
				edits = append(edits, m.dropPicks(stopped, t["id"])...)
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
			holder = "@" + as
			added, err := m.newGuestEdits(event, as, name, buyer, at, pick.Child, pick.Answers)
			if err != nil {
				return nil, nil, err
			}
			edits = append(edits, added...)
		default:
			return nil, nil, access.Invalid("say who each ticket is for")
		}
		taken[t["id"]]++
		cents, err := paidCents(t, pick.Amount)
		if err != nil {
			return nil, nil, err
		}
		if err := m.ticketRoom(t, taken[t["id"]], cents, held); err != nil {
			return nil, nil, err
		}
		if cents > 0 {
			paid = append(paid, len(edits))
			edits = append(edits, Edit{Insert: "PAYMENT", Row: map[string]any{"person": buyer, "for": holder, "group": t["id"], "amount": dollarsOf(cents), "added": at}})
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
				edits = append(edits, Edit{Insert: "PAYMENT", Row: map[string]any{"person": buyer, "group": it["id"], "amount": dollarsOf(cents), "added": at}})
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

func (m *Model) ownGuest(event, person, by string) bool {
	row, ok := m.Table("MEMBER").Find(event, person)
	return ok && memberAs(row) == "yes" && row["guest_of"] == by
}

func (m *Model) ticketRoom(t store.Row, taking, cents int, held map[string]int) error {
	capacity, _ := strconv.Atoi(t["capacity"])
	if capacity <= 0 {
		return nil
	}
	if cents == 0 {
		count, checked := held[t["id"]]
		if !checked {
			return access.Refuse(http.StatusConflict, "Ticket availability changed during checkout")
		}
		taking += count
	}
	if m.placesTaken(t["id"])+taking > capacity {
		return access.Invalid("%s tickets are sold out", t["name"])
	}
	return nil
}

func (iv *Invitations) heldForFree(ctx context.Context, event string, picks []ticketPick, now time.Time) (map[string]int, error) {
	m := iv.s.Model()
	held := map[string]int{}
	if g, _ := m.Table("GROUP").Get(event); takingOrders(g, now) != nil {
		return held, nil
	}
	for _, pick := range picks {
		if _, counted := held[pick.Type]; counted {
			continue
		}
		t, ok := m.ticketType(event, pick.Type)
		if capacity, _ := strconv.Atoi(t["capacity"]); !ok || !forSale(t) || capacity <= 0 {
			continue
		}
		if cents, err := paidCents(t, pick.Amount); err != nil || cents > 0 {
			continue
		}
		n, err := iv.config.Checkout.inCheckout(ctx, m, t["id"], nil)
		if err != nil {
			return nil, err
		}
		held[t["id"]] = n
	}
	return held, nil
}

type ticketChange struct {
	Event  string `json:"event"`
	Person string `json:"person"`
	Type   string `json:"type"`
	Amount string `json:"amount"`
}

func (m *Model) tentativePicks(event, person string) []store.Row {
	out := []store.Row{}
	for _, t := range m.Table("GROUP").Referencing("parent", event) {
		if t["kind"] != "ticket" {
			continue
		}
		for _, p := range m.Table("PAYMENT").Referencing("group", t["id"]) {
			if p["for"] == person && m.tentative(p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func (m *Model) dropPicks(picks []store.Row, keep string) []Edit {
	edits := []Edit{}
	for _, p := range picks {
		edits = append(edits, Edit{Set: p["id"], Cells: map[string]any{"status": "cancelled"}})
		if row, ok := m.Table("MEMBER").Find(p["group"], p["for"]); ok && p["group"] != keep {
			edits = append(edits, Edit{Delete: row["id"]})
		}
	}
	return edits
}

func (iv *Invitations) changeTicket(ctx context.Context, m *Model, env Env, _ access.Actor, ask ticketChange) (struct{}, error) {
	none := struct{}{}
	if err := iv.mayBuy(ctx, m, env, ask.Event); err != nil {
		return none, err
	}
	checkout := iv.config.Checkout
	checkout.places.Lock()
	defer checkout.places.Unlock()
	if g, _ := iv.s.Model().Table("GROUP").Get(ask.Event); passed(g, time.Now()) {
		return none, access.Forbidden("this event has happened")
	}
	picks := iv.s.Model().tentativePicks(ask.Event, ask.Person)
	if len(picks) == 0 {
		return none, access.Refuse(http.StatusConflict, "there's no unpaid ticket there to change; it may have just been paid")
	}
	household := iv.s.Model().householdOf(env.Viewer)
	for _, p := range picks {
		if !slices.Contains(household, p["person"]) {
			return none, access.Forbidden("only the household paying for a ticket changes it")
		}
	}
	now := time.Now()
	held, err := iv.heldForFree(ctx, ask.Event, []ticketPick{{Type: ask.Type, Amount: ask.Amount}}, now)
	if err != nil {
		return none, err
	}
	if edits, err := iv.s.Model().changeEdits(ask, env.Viewer, picks, held, now); err != nil || len(edits) == 0 {
		return none, err
	}
	if err := checkout.closeCheckouts(ctx, picks); err != nil {
		return none, err
	}
	_, err = iv.s.Transact(ctx, access.System(ticketSystem), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		picks := m.tentativePicks(ask.Event, ask.Person)
		if len(picks) == 0 {
			return access.Refuse(http.StatusConflict, "that ticket has just been paid")
		}
		edits, err := m.changeEdits(ask, env.Viewer, picks, held, now)
		if err != nil {
			return err
		}
		_, err = stageEdits(iv.s, tx, Env{System: ticketSystem, Viewer: env.Viewer, Now: now}, edits, "tickets", true)
		return err
	})
	if err != nil {
		return none, err
	}
	slog.InfoContext(ctx, "tickets: changed an unpaid pick", "event", ask.Event, "person", ask.Person, "ticket", ask.Type)
	return none, nil
}

func (m *Model) changeEdits(ask ticketChange, buyer string, picks []store.Row, held map[string]int, now time.Time) ([]Edit, error) {
	if ask.Type == "" {
		return m.dropPicks(picks, ""), nil
	}
	if cents, ok := amountCents(ask.Amount); len(picks) == 1 && picks[0]["group"] == ask.Type && (ask.Amount == "" || (ok && cents == centsOf(picks[0]["amount"]))) {
		return nil, nil
	}
	event, _ := m.Table("GROUP").Get(ask.Event)
	if err := takingOrders(event, now); err != nil {
		return nil, err
	}
	t, ok := m.ticketType(event["id"], ask.Type)
	if !ok || !forSale(t) {
		return nil, access.Invalid("%s doesn't sell that ticket", event["name"])
	}
	person, _ := m.Table("PERSON").Get(ask.Person)
	if !agesFit(t["ages"], m.isKid(ask.Person), person["source"] == "guest") {
		return nil, access.Invalid("%s can't hold a %s ticket", m.nameOf(ask.Person), t["name"])
	}
	cents, err := paidCents(t, ask.Amount)
	if err != nil {
		return nil, err
	}
	if err := m.ticketRoom(t, 1, cents, held); err != nil {
		return nil, err
	}
	edits := m.dropPicks(picks, t["id"])
	at := stamp(now)
	if cents > 0 {
		edits = append(edits, Edit{Insert: "PAYMENT", Row: map[string]any{"person": buyer, "for": ask.Person, "group": t["id"], "amount": dollarsOf(cents), "added": at}})
	}
	if _, kept := m.Table("MEMBER").Find(t["id"], ask.Person); !kept {
		row := map[string]any{"group": t["id"], "person": ask.Person, "member": "yes", "added_by": buyer, "added": at}
		if !slices.Contains(m.householdOf(buyer), ask.Person) {
			row["guest_of"] = buyer
		}
		edits = append(edits, Edit{Insert: "MEMBER", Row: row})
	}
	return edits, nil
}

func (iv *Invitations) closeStopped(ctx context.Context) {
	m := iv.s.Model()
	for _, p := range m.Table("PAYMENT").All() {
		if p["stripe_checkout"] == "" || !m.salesStopped(p) {
			continue
		}
		if err := iv.closeStoppedCheckout(ctx, p["id"]); err != nil {
			slog.ErrorContext(ctx, "tickets: close the checkout of something taken off sale", "payment", p["id"], "error", err)
		}
	}
}

func (iv *Invitations) closeStoppedCheckout(ctx context.Context, payment string) error {
	checkout := iv.config.Checkout
	checkout.places.Lock()
	defer checkout.places.Unlock()
	m := iv.s.Model()
	row, ok := m.Table("PAYMENT").Get(payment)
	if !ok || row["stripe_checkout"] == "" || !m.salesStopped(row) {
		return nil
	}
	session, err := checkout.config.Stripe.Get(ctx, row["stripe_checkout"])
	if err != nil || session.Status == "complete" {
		return err
	}
	if session.Status == "open" {
		if _, err := checkout.config.Stripe.Expire(ctx, session.ID); err != nil {
			return err
		}
	}
	_, err = Write(ctx, iv.s, access.System(stripeSystem), Env{System: stripeSystem, Now: time.Now()}, Batch{Batch: []Edit{{Set: payment, Cells: map[string]any{"stripe_checkout": ""}}}})
	return err
}

func (iv *Invitations) dropDeclined(ctx context.Context) {
	for _, p := range iv.s.Model().Table("PAYMENT").All() {
		m := iv.s.Model()
		if !m.tentative(p) || !m.declined(p) {
			continue
		}
		if err := iv.dropDeclinedPick(ctx, p["id"]); err != nil {
			slog.ErrorContext(ctx, "tickets: drop the unpaid pick of someone not coming", "payment", p["id"], "error", err)
		}
	}
}

func (iv *Invitations) dropDeclinedPick(ctx context.Context, payment string) error {
	checkout := iv.config.Checkout
	checkout.places.Lock()
	defer checkout.places.Unlock()
	row, ok := iv.s.Model().Table("PAYMENT").Get(payment)
	if !ok {
		return nil
	}
	if err := checkout.closeCheckouts(ctx, []store.Row{row}); err != nil {
		return err
	}
	_, err := iv.s.Transact(ctx, access.System(ticketSystem), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		p, ok := m.Table("PAYMENT").Get(payment)
		if !ok || !m.tentative(p) || !m.declined(p) {
			return nil
		}
		_, err := stageEdits(iv.s, tx, Env{System: ticketSystem, Now: time.Now()}, m.dropPicks([]store.Row{p}, ""), "tickets", true)
		return err
	})
	return err
}

type ticketsAsk struct {
	Event string `json:"event"`
}

type ticketPlaces struct {
	SoldOut []string `json:"soldOut"`
}

func (iv *Invitations) soldOut(ctx context.Context, m *Model, env Env, _ access.Actor, ask ticketsAsk) (ticketPlaces, error) {
	out := ticketPlaces{SoldOut: []string{}}
	if err := iv.mayBuy(ctx, m, env, ask.Event); err != nil {
		return out, err
	}
	for _, t := range m.sold(ask.Event, "ticket") {
		if m.ticketRoom(t, 1, 1, nil) != nil {
			out.SoldOut = append(out.SoldOut, t["id"])
		}
	}
	return out, nil
}

func (iv *Invitations) mayBuy(ctx context.Context, m *Model, env Env, event string) error {
	g, ok := m.Table("GROUP").Get(event)
	if !ok || g["kind"] != "event" {
		return access.Missing("no event %s", event)
	}
	visible, err := m.passes(ctx, env, "GROUP", g["id"], "(and (visible @row) (not (student @viewer)))")
	if err != nil {
		return err
	}
	if !visible {
		return access.Forbidden("you can't buy tickets to that")
	}
	return nil
}

func takingOrders(g store.Row, now time.Time) error {
	if g["status"] != "open" {
		return access.Forbidden("that event isn't taking orders")
	}
	if passed(g, now) {
		return access.Forbidden("this event has happened")
	}
	return nil
}

func offeredWithRSVP(g store.Row, now time.Time) error {
	if g["sales_closed"] == "Yes" {
		return access.Forbidden("that event isn't taking tickets")
	}
	return takingOrders(g, now)
}

func (iv *Invitations) buyTickets(ctx context.Context, m *Model, env Env, actor access.Actor, order ticketOrder) (ticketsBought, error) {
	if g, _ := m.Table("GROUP").Get(order.Event); g["rsvp_style"] == "party" {
		return ticketsBought{}, access.Forbidden("donate from the RSVP on the invitation")
	}
	if err := iv.mayBuy(ctx, m, env, order.Event); err != nil {
		return ticketsBought{}, err
	}
	owed, err := m.owedBy(ctx, env, order.Owed)
	if err != nil {
		return ticketsBought{}, err
	}
	order.Owed = owed
	return iv.sell(ctx, order.Event, env.Viewer, order, time.Now())
}

func (iv *Invitations) sell(ctx context.Context, event, buyer string, order ticketOrder, now time.Time) (ticketsBought, error) {
	var bought ticketsBought
	var payments []string
	iv.config.Checkout.places.Lock()
	defer iv.config.Checkout.places.Unlock()
	held, err := iv.heldForFree(ctx, event, order.Tickets, now)
	if err != nil {
		return ticketsBought{}, err
	}
	_, err = iv.s.Transact(ctx, access.System(ticketSystem), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, ok := m.Table("GROUP").Get(event)
		if !ok {
			return access.Forbidden("that event isn't taking tickets")
		}
		if err := takingOrders(g, now); err != nil {
			return err
		}
		edits, paid, err := m.ticketEdits(g, buyer, order, stamp(now), held)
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
	if due := append(slices.Clone(payments), order.Owed...); len(due) > 0 {
		bought.Pay = PayPath(iv.config.PayKey, due)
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
			if memberAs(mem) != "yes" || (mem["added_by"] != buyer && mem["person"] != buyer) {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s · %s", m.placeName(mem["person"]), t["name"]))
		}
	}
	tickets := len(lines)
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
		l.Rows = append(l.Rows, [2]string{"Total", "$" + dollarsOf(total)})
		l.Pay = "Pay $" + dollarsOf(total)
		l.PayLink = iv.config.Origin("celebrate") + PayPath(iv.config.PayKey, payments)
		l.Footnote = "If you've already paid, Stripe has emailed your receipt and there's nothing more to do."
	}
	if tickets == 0 {
		subject = "Your support: " + g["name"]
		l.Heading = "Your support"
		l.Intro = fmt.Sprintf("%s - here's what you chose to give for %s.", m.greeting(buyer), g["name"])
		l.Rows[0][0] = "Support"
	}
	if g["rsvp_style"] == "party" {
		subject = "Your donation: " + g["name"]
		l.Heading = "Your donation"
		l.Intro = seatConfirmation(m, g, buyer, m.answerOf(g, buyer)) + " Pay below to complete your donation."
		l.Rows[0][0] = "Donation"
		l.PayLink = iv.config.Origin("gather") + PayPath(iv.config.PayKey, payments)
	}
	if unpaidTicket {
		subject = "Pay for your tickets to " + g["name"]
		l.Heading = "Pay for your tickets"
		l.Intro = fmt.Sprintf("Your order for %s includes tickets that still need payment. A ticket isn't held until it's paid for, so pay below to complete your purchase.", g["name"])
		l.Picture = ""
	}
	iv.sendNow(ctx, m, g, "notice", []string{buyer}, l.Message(subject, nil, nil, nil))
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
	SoldOut   bool   `json:"soldOut,omitempty"`
}

func (m *Model) soldToVisitors(event string) []extSold {
	out := []extSold{}
	if g, _ := m.Table("GROUP").Get(event); g["sales_closed"] == "Yes" {
		return out
	}
	return append(m.soldAs(event, "ticket"), m.soldAs(event, "item")...)
}

func (m *Model) soldAs(event, kind string) []extSold {
	out := []extSold{}
	for _, g := range m.offered(event, kind) {
		out = append(out, extSold{ID: g["id"], Kind: kind, Name: g["name"], Price: g["price"], Suggested: g["pricing"] == "suggested", Ages: g["ages"], About: g["description"], PerPerson: g["per_person"],
			SoldOut: kind == "ticket" && m.ticketRoom(g, 1, 1, nil) != nil})
	}
	return out
}
