package db

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/parallel"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const visitorReplies = "visitor replies"

func (m *Model) publicInvitation(key string) (store.Row, bool) {
	g := m.sharedGroup(key)
	if g == nil || !m.openToEveryone(g) {
		return nil, false
	}
	return g, true
}

func (m *Model) openToEveryone(g store.Row) bool {
	return g["kind"] == "event" && g["theme"] != "" && g["status"] != "closed" && g["visible_to"] == m.slugGroup("everyone")
}

func (m *Model) visitorRSVPEvent(key string, now time.Time) (store.Row, error) {
	g, ok := m.publicInvitation(key)
	if !ok || g["status"] == "cancelled" {
		return nil, access.Forbidden("that invitation isn't open to everyone")
	}
	if passed(g, now) {
		return nil, access.Forbidden("this event has passed")
	}
	return g, nil
}

func (m *Model) bringsGuests(g store.Row) bool {
	return g["join"] == "others" && (g["eligible"] == "" || g["eligible"] == g["id"])
}

func (iv *Invitations) RegisterVisitorPages(mux *http.ServeMux) {
	mux.HandleFunc("GET /open/invitation/{key}", serve.NoStore(serve.JSON(iv.visitorView)))
	mux.HandleFunc("GET /open/invitation/{key}/picture/{part}", iv.visitorPicture)
	mux.HandleFunc("GET /open/invitation/{key}/page/{page}/picture", iv.visitorPagePicture)
	mux.HandleFunc("POST /open/invitation/{key}/rsvp", serve.JSON(iv.visitorRSVP))
	mux.HandleFunc("GET /open/invitation/{key}/support", serve.NoStore(serve.JSON(iv.visitorSupport)))
	mux.HandleFunc("POST /open/invitation/{key}/support", serve.JSON(iv.visitorGive))
}

type supportAsk struct {
	Name  string     `json:"name"`
	Email string     `json:"email"`
	Items []itemPick `json:"items"`
}

func (iv *Invitations) visitorSupport(r *http.Request, _ serve.None) (map[string][]extSold, error) {
	m := iv.s.Model()
	g, err := m.visitorRSVPEvent(r.PathValue("key"), time.Now())
	if err != nil {
		return nil, err
	}
	if g["rsvp_style"] == "party" {
		return nil, access.Forbidden("donate from the RSVP on the invitation")
	}
	return map[string][]extSold{"items": m.soldAs(g["id"], "item")}, nil
}

func (iv *Invitations) visitorGive(r *http.Request, ask supportAsk) (ticketsBought, error) {
	order := visitorOrder{Name: ask.Name, Email: ask.Email, People: []string{ask.Name}}
	address, err := order.checked()
	if err != nil {
		return ticketsBought{}, err
	}
	now := time.Now()
	key := r.PathValue("key")
	g, err := iv.s.Model().visitorRSVPEvent(key, now)
	if err != nil {
		return ticketsBought{}, err
	}
	if err := iv.limits.check(address, g, now); err != nil {
		return ticketsBought{}, err
	}
	bought, err := iv.give(r.Context(), key, address, order.Name, ask.Items, now)
	if err != nil {
		return ticketsBought{}, err
	}
	slog.InfoContext(r.Context(), "invitations: support given signed out", "invitation", key)
	return bought, nil
}

func (iv *Invitations) give(ctx context.Context, key, address, name string, picks []itemPick, now time.Time) (ticketsBought, error) {
	var event, buyer string
	var payments []string
	_, err := iv.s.Transact(ctx, access.Asked(visitorReplies), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, err := m.visitorRSVPEvent(key, now)
		if err != nil {
			return err
		}
		if g["rsvp_style"] == "party" {
			return access.Forbidden("donate from the RSVP on the invitation")
		}
		if err := takingOrders(g, now); err != nil {
			return err
		}
		event = g["id"]
		buyer, err = stageGuestBuyer(iv.s, tx, serverEnv(visitorReplies, now), address, name, "visitor support")
		if err != nil {
			return err
		}
		payments, err = stageOrder(iv.s, tx, g, buyer, ticketOrder{Event: g["id"], Items: picks}, nil, now)
		if err == nil && len(payments) == 0 {
			return access.Invalid("choose something to give")
		}
		return err
	})
	if err != nil {
		return ticketsBought{}, err
	}
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(event)
	go parallel.Alone(func() { iv.ticketsLetter(context.WithoutCancel(ctx), m, g, buyer, payments, now) })
	return ticketsBought{Pay: PayPath(iv.config.PayKey, payments)}, nil
}

func (iv *Invitations) visitorView(r *http.Request, _ serve.None) (extView, error) {
	m := iv.s.Model()
	g, ok := m.publicInvitation(r.PathValue("key"))
	if !ok {
		return extView{}, access.Missing("that invitation is not open to everyone")
	}
	return iv.publicView(r, m, g), nil
}

func (iv *Invitations) publicView(r *http.Request, m *Model, g store.Row) extView {
	base := "/open/invitation/" + g["id"]
	view := m.eventView(g, time.Now(), func(part string) string { return base + "/picture/" + part + "?c=" + g[part+"_picture"] }, func(p store.Row) string {
		return base + "/page/" + p["id"] + "/picture?c=" + p["picture"]
	})
	if g["rsvp_style"] == "party" {
		view.SeatRSVP = base + "/seat-rsvp"
		if account := iv.accounts.InvitationAccount(r, g["id"]); account.Subject == "" && !account.ReadOnly {
			view = extView{Title: view.Title, Theme: view.Theme, Envelope: view.Envelope, Seal: view.Seal, Liner: view.Liner, Design: view.Design, CardPicture: view.CardPicture, Backdrop: view.Backdrop, SeatRSVP: view.SeatRSVP, SignIn: true, Hosts: []string{}, Brought: []extPerson{}, Family: []extPerson{}, Pages: []extPage{}, Notes: []extNote{}, Questions: []extQuestion{}, Replies: []extReply{}}
		}
	} else {
		view.Guests = m.bringsGuests(g)
		view.Questions = m.questionViews(g)
		view.Sold = m.soldToVisitors(g["id"])
	}
	return view
}

func (iv *Invitations) visitorPicture(w http.ResponseWriter, r *http.Request) {
	m := iv.s.Model()
	g, ok := m.publicInvitation(r.PathValue("key"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	iv.outsidePicture(w, r, m, g)
}

func (iv *Invitations) visitorPagePicture(w http.ResponseWriter, r *http.Request) {
	m := iv.s.Model()
	g, ok := m.publicInvitation(r.PathValue("key"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	iv.outsidePagePicture(w, r, m, g)
}

type visitorGuest struct {
	Name  string `json:"name"`
	Child bool   `json:"child"`
}

type visitorTicket struct {
	Type   string `json:"type"`
	Person string `json:"person"`
	Amount string `json:"amount"`
}

type visitorAnswerAsk struct {
	Name     string          `json:"name"`
	Email    string          `json:"email"`
	Answer   string          `json:"answer"`
	Guests   []visitorGuest  `json:"guests"`
	Replies  []extReply      `json:"replies"`
	Tickets  []visitorTicket `json:"tickets"`
	Items    []itemPick      `json:"items"`
	seats    *int
	donation int
	account  auth.InvitationIdentity
}

func (ask visitorAnswerAsk) ordering() bool {
	return len(ask.Tickets)+len(ask.Items) > 0 || ask.donation > 0
}

func (ask visitorAnswerAsk) holders() (map[string]bool, error) {
	people := map[string]bool{"": true}
	for i := range ask.Guests {
		people["guest"+strconv.Itoa(i)] = true
	}
	holding := map[string]bool{}
	for _, t := range ask.Tickets {
		if !people[t.Person] || holding[t.Person] {
			return nil, access.Invalid("take at most one ticket each, for yourself or a guest you're bringing")
		}
		holding[t.Person] = true
	}
	if len(ask.Tickets) > 0 && ask.Answer != "yes" {
		return nil, access.Invalid("tickets are for those coming; answer yes to take one")
	}
	return holding, nil
}

func (iv *Invitations) visitorRSVP(r *http.Request, ask visitorAnswerAsk) (ticketsBought, error) {
	order := visitorOrder{Name: ask.Name, Email: ask.Email, People: []string{ask.Name}}
	for _, guest := range ask.Guests {
		order.People = append(order.People, guest.Name)
	}
	address, err := order.checked()
	if err != nil {
		return ticketsBought{}, err
	}
	if len(order.People) != len(ask.Guests)+1 {
		return ticketsBought{}, access.Invalid("give each guest a name")
	}
	for _, reply := range ask.Replies {
		if len([]rune(reply.Value)) > visitorNoteMax {
			return ticketsBought{}, access.Invalid("keep each answer under %d characters", visitorNoteMax)
		}
	}
	now := time.Now()
	key := r.PathValue("key")
	g, err := iv.s.Model().visitorRSVPEvent(key, now)
	if err != nil {
		return ticketsBought{}, err
	}
	if err := iv.limits.check(address, g, now); err != nil {
		return ticketsBought{}, err
	}
	bought, err := iv.visitorAnswer(r.Context(), key, address, ask, order.People, now)
	if err != nil {
		return ticketsBought{}, err
	}
	slog.InfoContext(r.Context(), "invitations: answered signed out", "invitation", key, "answer", ask.Answer, "people", len(order.People), "tickets", bought.Tickets)
	return bought, nil
}

func (iv *Invitations) visitorAnswer(ctx context.Context, key, address string, ask visitorAnswerAsk, names []string, now time.Time) (ticketsBought, error) {
	holding, err := ask.holders()
	if err != nil {
		return ticketsBought{}, err
	}
	var held map[string]int
	if ask.ordering() {
		hold := iv.config.Checkout.hold()
		defer hold.release()
		g, err := iv.s.Model().visitorRSVPEvent(key, now)
		if err != nil {
			return ticketsBought{}, err
		}
		key = g["id"]
		picks := []ticketPick{}
		if offeredWithRSVP(g, now) == nil {
			for _, t := range ask.Tickets {
				picks = append(picks, ticketPick{Type: t.Type, Amount: t.Amount})
			}
		}
		if held, err = hold.heldForFree(ctx, g["id"], picks, now); err != nil {
			return ticketsBought{}, err
		}
	}
	var event, buyer string
	var payments, notes []string
	var taken int
	var retry bool
	_, err = iv.s.Transact(ctx, access.Asked(visitorReplies), func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, err := m.visitorRSVPEvent(key, now)
		if err != nil {
			return err
		}
		if (g["rsvp_style"] == "party") != (ask.seats != nil) {
			return access.Invalid("use the RSVP on the invitation")
		}
		if ask.Answer != "yes" && ask.Answer != "no" && !(ask.Answer == "maybe" && g["maybe"] == "Yes") {
			return access.Invalid("answer yes or no, not %q", ask.Answer)
		}
		ticketGuests := false
		for i := range ask.Guests {
			if !m.bringsGuests(g) {
				if !holding["guest"+strconv.Itoa(i)] {
					return access.Forbidden("this invitation doesn't take guests")
				}
				ticketGuests = true
			}
		}
		ordering := ask.ordering()
		if ordering {
			if err := offeredWithRSVP(g, now); err != nil {
				if ticketGuests || ask.seats != nil {
					return err
				}
				ordering = false
				notes = []string{"Tickets aren’t on sale right now, so none were added."}
			}
		}
		at := stamp(now)
		edits := answerGroupEdits(g)
		var person string
		if ask.seats == nil {
			person = m.visitorPersonAt(address)
		} else {
			var binding *Edit
			person, binding, err = m.seatAccountEdits(ask.account, address, names[0])
			if err != nil {
				return err
			}
			if binding != nil {
				edits = append(edits, *binding)
			}
		}
		family := ""
		if person == "" {
			person = "@visitor"
			edits = append(edits, guestPersonEdits("visitor", names[0], address, false)...)
		} else if !strings.HasPrefix(person, "@") {
			if f, ok := m.familyOf(person); ok {
				family = f["id"]
			}
		}
		if !strings.HasPrefix(person, "@") && m.keptOff(g, person) {
			if ask.seats != nil {
				return access.Forbidden("this invitation is not taking your RSVP")
			}
			if ask.ordering() {
				notes = []string{"We couldn’t add your tickets or support. Contact the hosts."}
			}
			return nil
		}
		if strings.HasPrefix(person, "@") {
			edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": person, "member": "yes", "added_by": person, "added": at}})
		} else {
			edits = append(edits, m.visitorListing(g, person, at)...)
		}
		if _, ok := m.currentCopies(g["id"])[person]; !ok {
			edits = append(edits, invitationEdits(g["id"], "", "skip", []string{person}, now)...)
		}
		current, _ := m.Table("MEMBER").Find(g["rsvp_yes"], person)
		if ask.seats == nil || m.answerOf(g, person) != ask.Answer || (*ask.seats > 0 && reservedSeats(current) != *ask.seats) {
			edits = append(edits, m.answerEdits(g, person, ask.Answer, person, now)...)
			if ask.seats != nil && *ask.seats > 0 {
				edits[len(edits)-1].Row["seats"] = strconv.Itoa(*ask.seats)
			}
		}
		kept := map[int]string{}
		oldGuests := []string{}
		if ask.seats == nil {
			oldGuests = m.broughtGuests(g, person)
		}
		for _, old := range oldGuests {
			p, _ := m.Table("PERSON").Get(old)
			again := -1
			for i, guest := range ask.Guests {
				if _, taken := kept[i]; !taken && strings.EqualFold(m.nameOf(old), names[i+1]) && guest.Child == (p["child"] == "Yes") {
					again = i
					break
				}
			}
			if again >= 0 {
				kept[again] = old
				continue
			}
			if m.ticketsHeld(g["id"], old) > 0 {
				continue
			}
			edits = append(edits, m.clearAnswerEdits(g, old)...)
			if row, ok := m.Table("MEMBER").Find(g["id"], old); ok {
				edits = append(edits, Edit{Delete: row["id"]})
			}
		}
		people := map[string]string{"": person}
		for i, guest := range ask.Guests {
			who, ok := kept[i]
			if !ok {
				as := "guest" + strconv.Itoa(i)
				who = "@" + as
				edits = append(edits, guestPersonEdits(as, names[i+1], "", guest.Child)...)
				edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": who, "member": "yes", "guest_of": person, "added_by": person, "added": at}})
			}
			edits = append(edits, m.answerEdits(g, who, ask.Answer, person, now)...)
			people["guest"+strconv.Itoa(i)] = who
		}
		replies, err := m.visitorReplyEdits(g, ask.Replies, people, &family, person, at)
		if err != nil {
			return err
		}
		if family == "@family" {
			edits = append(edits, guestFamilyEdits([]string{person})...)
		}
		edits = append(edits, replies...)
		done, err := stageEdits(iv.s, tx, serverEnv(visitorReplies, now), edits, "visitor rsvp")
		if err != nil || !ordering {
			return err
		}
		ids := map[string]string{}
		for slot, who := range people {
			ids[slot] = done.id(who)
		}
		typed := map[string]string{"": names[0]}
		for i := range ask.Guests {
			typed["guest"+strconv.Itoa(i)] = names[i+1]
		}
		event, buyer = g["id"], ids[""]
		if ask.donation > 0 {
			m = iv.s.In(tx)
			item := m.seatDonation(g)
			if item == nil {
				return access.Invalid("this invitation is not taking donations")
			}
			for _, payment := range m.Table("PAYMENT").Referencing("group", item["id"]) {
				if payment["person"] == buyer && payment["status"] == "" && centsOf(payment["amount"]) == ask.donation {
					payments, retry = []string{payment["id"]}, true
					return nil
				}
			}
			ask.Items = []itemPick{{Item: item["id"], Amount: amountCell(ask.donation)}}
		}
		payments, taken, notes, err = iv.stageVisitorOrder(tx, event, buyer, ask, ids, typed, held, now)
		return err
	})
	if err != nil {
		return ticketsBought{}, err
	}
	bought := ticketsBought{Tickets: taken, Notes: notes}
	if event == "" || (taken == 0 && len(payments) == 0) {
		return bought, nil
	}
	if len(payments) > 0 {
		bought.Pay = PayPath(iv.config.PayKey, payments)
	}
	if !retry {
		m := iv.s.Model()
		g, _ := m.Table("GROUP").Get(event)
		go parallel.Alone(func() { iv.ticketsLetter(context.WithoutCancel(ctx), m, g, buyer, payments, now) })
	}
	return bought, nil
}

func (iv *Invitations) stageVisitorOrder(tx *store.Tx[Model], event, buyer string, ask visitorAnswerAsk, ids, typed map[string]string, held map[string]int, now time.Time) (payments []string, taken int, notes []string, err error) {
	m := iv.s.In(tx)
	g, _ := m.Table("GROUP").Get(event)
	order := ticketOrder{Event: event}
	for _, pick := range ask.Items {
		if it, ok := m.Table("GROUP").Get(pick.Item); ok && it["parent"] == event && it["kind"] == "item" && !forSale(it) {
			notes = append(notes, fmt.Sprintf("%s isn’t on sale, so it wasn’t added.", it["name"]))
			continue
		}
		order.Items = append(order.Items, pick)
	}
	taking := map[string]int{}
	for _, t := range ask.Tickets {
		kind, ok := m.ticketType(event, t.Type)
		if !ok {
			return nil, 0, nil, access.Invalid("%s doesn't sell that ticket", g["name"])
		}
		holder := ids[t.Person]
		skippable := t.Person == "" || m.bringsGuests(g)
		if _, replaced := m.stoppedPicks(event, holder, []string{buyer}); !replaced && m.ticketsHeld(event, holder) > 0 {
			picks := m.tentativePicks(event, holder)
			if len(picks) != 1 || picks[0]["group"] != t.Type || picks[0]["person"] != buyer {
				notes = append(notes, fmt.Sprintf("%s already has a ticket, so we didn’t add another.", typed[t.Person]))
			} else if cents, ok := amountCents(t.Amount); t.Amount != "" && !(ok && cents == centsOf(picks[0]["amount"])) {
				notes = append(notes, fmt.Sprintf("%s already has this ticket, unpaid, at %s, and we didn’t change the amount. You can pay it from the link in your tickets email.", typed[t.Person], dollars(centsOf(picks[0]["amount"]))))
			} else {
				payments = append(payments, picks[0]["id"])
			}
			continue
		}
		if !forSale(kind) && skippable {
			notes = append(notes, fmt.Sprintf("That ticket isn’t on sale, so %s doesn’t have one.", typed[t.Person]))
			continue
		}
		if p, _ := m.Table("PERSON").Get(holder); ok && !agesFit(kind["ages"], m.isKid(holder), p["source"] == "guest") {
			if !skippable {
				return nil, 0, nil, access.Invalid("%s can't hold a %s ticket", typed[t.Person], kind["name"])
			}
			notes = append(notes, fmt.Sprintf("%s can’t hold a %s ticket, so none was added for them.", typed[t.Person], kind["name"]))
			continue
		}
		if skippable {
			cents, err := paidCents(kind, t.Amount)
			if err != nil {
				return nil, 0, nil, err
			}
			if err := m.ticketRoom(kind, taking[t.Type]+1, cents, held); err != nil {
				notes = append(notes, fmt.Sprintf("%s, so %s doesn’t have one.", err, typed[t.Person]))
				continue
			}
		}
		taking[t.Type]++
		order.Tickets = append(order.Tickets, ticketPick{Type: t.Type, Person: holder, Amount: t.Amount})
	}
	if len(order.Tickets)+len(order.Items) == 0 {
		return payments, 0, notes, nil
	}
	due, err := stageOrder(iv.s, tx, g, buyer, order, held, now)
	if err != nil {
		return nil, 0, nil, err
	}
	return append(payments, due...), len(order.Tickets), notes, nil
}

func (m *Model) visitorReplyEdits(g store.Row, replies []extReply, people map[string]string, familyID *string, by, at string) ([]Edit, error) {
	edits := []Edit{}
	given := map[[2]string]bool{}
	for _, reply := range replies {
		q, ok := m.Table("QUESTION").Get(reply.Question)
		if !ok || q["group"] != g["id"] {
			return nil, access.Missing("that question is not on this invitation")
		}
		person, family := "", ""
		if q["asked"] == "household" {
			if reply.Person != "" || reply.Family == "" {
				return nil, access.Invalid("a question for the family is answered for the family")
			}
			if *familyID == "" {
				*familyID = "@family"
			}
			family = *familyID
		} else {
			who, ok := people[reply.Person]
			if !ok || reply.Family != "" {
				return nil, access.Invalid("answer for yourself or a guest you're bringing")
			}
			person = who
		}
		answer := [2]string{q["id"], person + family}
		if given[answer] {
			return nil, access.Invalid("answer each question once for each person")
		}
		given[answer] = true
		edits = append(edits, m.replyEdits(q["id"], person, family, reply.Value, by, at)...)
	}
	return edits, nil
}

func (m *Model) visitorListing(g store.Row, person, at string) []Edit {
	row, member := m.Table("MEMBER").Find(g["id"], person)
	if member && row["member"] == "cancelled" {
		return []Edit{{Set: row["id"], Cells: map[string]any{"member": "yes", "added": at}}}
	}
	if m.effectivelyIn(g["id"], person) {
		return nil
	}
	return []Edit{{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": person, "member": "yes", "added": at}}}
}

func (iv *Invitations) visitorConfirmation(ctx context.Context, m *Model, g store.Row, person, answer string) {
	l := iv.letter(g, iv.guestLink(m, g, person, m.copiesOf(g["id"])[person]["token"]))
	l.Heading = "Thanks for your RSVP"
	l.Intro = fmt.Sprintf("You answered %s to %s. To change your answer, your guests or your answers to the hosts' questions, open your invitation.", answerWord(answer), g["name"])
	if g["rsvp_style"] == "party" {
		l.Intro = seatConfirmation(m, g, person, answer) + " Open your invitation to update your RSVP."
	}
	l.Button = "Open your invitation"
	subject := "Your RSVP: " + g["name"]
	msg := l.Message(subject, nil, nil, nil)
	if answer == "yes" {
		msg, _ = iv.goingLetter(m, g, person, l, subject)
	}
	iv.sendNow(ctx, m, g, "notice", []string{person}, msg)
}

func answerWord(answer string) string {
	switch answer {
	case "yes":
		return "Yes"
	case "maybe":
		return "Maybe"
	}
	return "No"
}
