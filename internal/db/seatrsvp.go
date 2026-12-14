package db

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const seatLimit = 8

var donationAmount = regexp.MustCompile(`^\$?(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:\.[0-9]{1,2})?$`)

type seatRSVP struct {
	ClientID string        `json:"clientId,omitempty"`
	Seats    *int          `json:"seats"`
	Limit    int           `json:"limit"`
	Donated  int           `json:"donated"`
	Donation *seatDonation `json:"donation,omitempty"`
	Manage   string        `json:"manage,omitempty"`
	ReadOnly bool          `json:"readOnly,omitempty"`
}

type seatDonation struct {
	Name    string `json:"name"`
	About   string `json:"about,omitempty"`
	Default int    `json:"default"`
	Amounts []int  `json:"amounts"`
}

type seatOrder struct {
	Seats    *int `json:"seats"`
	Donation int  `json:"donationCents"`
}

func (iv *Invitations) RegisterSeatRSVP(mux *http.ServeMux, accounts *auth.Auth) {
	iv.seats = accounts
	const path = "/open/invitation/{key}/seat-rsvp"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		m := iv.s.Model()
		g, ok := m.publicInvitation(r.PathValue("key"))
		if !ok || g["rsvp_style"] != "party" {
			serve.Error(w, r, access.Missing("this invitation does not take party-size RSVPs"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		account := accounts.InvitationAccount(r, g["id"])
		person, err := m.seatAccountPerson(account)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		serve.Write(w, r, http.StatusOK, m.seatRSVP(g, account, person["id"], accounts.InvitationClient()))
	})
	mux.HandleFunc("POST "+path+"/sign-in", func(w http.ResponseWriter, r *http.Request) {
		g, ok := iv.s.Model().publicInvitation(r.PathValue("key"))
		if !ok || g["rsvp_style"] != "party" {
			serve.Error(w, r, access.Missing("this invitation does not take party-size RSVPs"))
			return
		}
		accounts.SignInInvitation(w, r, g["id"])
	})
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		iv.submitSeats(w, r, accounts)
	})
}

func (m *Model) seatInvitation(key string, now time.Time) (store.Row, error) {
	g, err := m.visitorRSVPEvent(key, now)
	if err != nil {
		return nil, err
	}
	if g["rsvp_style"] != "party" {
		return nil, access.Missing("this invitation takes individual RSVPs")
	}
	return g, nil
}

func (m *Model) seatDonation(g store.Row) store.Row {
	if g["sales_closed"] == "Yes" {
		return nil
	}
	for _, item := range m.offered(g["id"], "item") {
		if variablePrice(item) {
			return item
		}
	}
	return nil
}

func donationAmounts(raw string) ([]int, error) {
	out := []int{}
	for _, field := range strings.Split(raw, "\n") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		cents, ok := amountCents(field)
		if !donationAmount.MatchString(field) || !ok || cents < stripeMinCents || slices.Contains(out, cents) {
			return nil, access.Invalid("enter distinct donation amounts of at least $0.50, one per line")
		}
		out = append(out, cents)
	}
	return out, nil
}

func reservedSeats(row store.Row) int {
	if n, _ := strconv.Atoi(row["seats"]); n > 0 {
		return n
	}
	return 1
}

func googleSubject(account auth.InvitationIdentity) string {
	return hex.EncodeToString([]byte(account.Subject))
}

func (m *Model) seatAccountPerson(account auth.InvitationIdentity) (store.Row, error) {
	if account.ReadOnly {
		return m.activePerson(m.PersonOf(account.Email)), nil
	}
	if account.Subject == "" {
		return nil, nil
	}
	if bound, ok := m.Table("PERSON").Distinct("google_subject", googleSubject(account)); ok {
		row := m.activePerson(bound["id"])
		if row == nil {
			return nil, access.Forbidden("the contact linked to this Google account is no longer active")
		}
		return row, nil
	}
	if !account.AuthoritativeEmail {
		return nil, nil
	}
	directory := m.activePerson(m.PersonOf(account.Email))
	if directory["google_subject"] != "" {
		return nil, nil
	}
	return directory, nil
}

func (m *Model) seatAccountEdits(account auth.InvitationIdentity, address, name string) (string, *Edit, error) {
	row, err := m.seatAccountPerson(account)
	if err != nil {
		return "", nil, err
	}
	if row == nil {
		return "@visitor", &Edit{Insert: "PERSON", As: "visitor", Row: map[string]any{
			"source": "guest", "name_long_override": name, "google_subject": googleSubject(account), "google_email": address,
		}}, nil
	}
	if row["google_subject"] == "" {
		return row["id"], &Edit{Set: row["id"], Cells: map[string]any{"google_subject": googleSubject(account)}}, nil
	}
	if row["google_email"] != "" && row["google_email"] != address {
		return row["id"], &Edit{Set: row["id"], Cells: map[string]any{"google_email": address}}, nil
	}
	return row["id"], nil, nil
}

func (m *Model) seatRSVP(g store.Row, account auth.InvitationIdentity, person, client string) seatRSVP {
	state := seatRSVP{Limit: seatLimit, ReadOnly: account.ReadOnly}
	if account.Email == "" {
		state.ClientID = client
		return state
	}
	if person != "" {
		switch m.answerOf(g, person) {
		case "yes":
			row, _ := m.Table("MEMBER").Find(g["rsvp_yes"], person)
			seats := reservedSeats(row)
			state.Seats = &seats
		case "no":
			state.Seats = new(int)
		}
	}
	if person != "" && person == m.SignedIn(account.Email) && slices.Contains(m.hostsOf(g), person) {
		state.Manage = g["path"] + "/manage"
	}
	for _, item := range m.sold(g["id"], "item") {
		for _, payment := range m.Table("PAYMENT").Referencing("group", item["id"]) {
			if payment["person"] == person && payment["status"] == "paid" {
				state.Donated += centsOf(payment["amount"])
			}
		}
	}
	state.Donation = m.seatDonationOptions(g)
	return state
}

func (m *Model) seatDonationOptions(g store.Row) *seatDonation {
	item := m.seatDonation(g)
	if item == nil {
		return nil
	}
	price := centsOf(item["price"])
	presets, _ := donationAmounts(item["donation_amounts"])
	if price > 0 && !slices.Contains(presets, price) {
		presets = append([]int{price}, presets...)
	}
	return &seatDonation{Name: item["name"], About: item["description"], Default: price, Amounts: presets}
}

func (iv *Invitations) submitSeats(w http.ResponseWriter, r *http.Request, accounts *auth.Auth) {
	now := time.Now()
	m := iv.s.Model()
	g, err := m.seatInvitation(r.PathValue("key"), now)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	account := accounts.InvitationAccount(r, g["id"])
	if account.ReadOnly {
		serve.Error(w, r, access.Forbidden("RSVP is read-only in Spoof Mode"))
		return
	}
	if account.Subject == "" {
		http.Error(w, "sign in to RSVP", http.StatusUnauthorized)
		return
	}
	var order seatOrder
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, queryLimit)).Decode(&order); err != nil || order.Seats == nil || *order.Seats < 0 || *order.Seats > seatLimit || order.Donation < 0 || order.Donation > 100_000_000 {
		serve.Error(w, r, access.Invalid("choose between 0 and %d seats and a donation amount", seatLimit))
		return
	}
	ask := visitorAnswerAsk{Answer: "yes", seats: order.Seats, donation: order.Donation, account: account}
	if *order.Seats == 0 {
		ask.Answer = "no"
	}
	visitor := visitorOrder{Name: account.Name, Email: account.Email, People: []string{account.Name}}
	address, err := visitor.checked()
	if err == nil {
		err = iv.limits.check(address, g["id"], now)
	}
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	bought, err := iv.visitorAnswer(r, g["id"], address, ask, visitor.People, now)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	serve.Write(w, r, http.StatusOK, bought)
}

func (m *Model) checkSeatRSVPChange(c Change) error {
	row := c.New
	if row == nil {
		return nil
	}
	switch c.Table {
	case "MEMBER":
		if row["seats"] == "" {
			return nil
		}
		n, err := strconv.Atoi(row["seats"])
		if err != nil || n < 1 || n > seatLimit || memberAs(row) != "yes" || len(m.Table("GROUP").Referencing("rsvp_yes", row["group"])) == 0 {
			return access.Invalid("only a Coming membership can reserve between 1 and %d seats", seatLimit)
		}
	case "GROUP":
		if c.Old != nil && c.Old["rsvp_style"] != row["rsvp_style"] {
			for _, answer := range answerColumns {
				if group := c.Old[answer.column]; group != "" && m.directMemberCount(group) > 0 {
					return access.Invalid("the RSVP style can’t change once guests have answered")
				}
			}
		}
		if row["donation_amounts"] != "" {
			if row["kind"] != "item" || !variablePrice(row) {
				return access.Invalid("only a variable-price add-on has donation amounts")
			}
			if _, err := donationAmounts(row["donation_amounts"]); err != nil {
				return err
			}
		}
		event := row
		if row["kind"] == "ticket" || row["kind"] == "item" {
			event, _ = m.Table("GROUP").Get(row["parent"])
		}
		if event["rsvp_style"] != "party" {
			return nil
		}
		if event["kind"] != "event" || event["theme"] == "" || event["visible_to"] != m.slugGroup("everyone") {
			return access.Invalid("party-size RSVP needs a Gather invitation visible to anyone with the link")
		}
		if len(m.offered(event["id"], "ticket")) > 0 {
			return access.Invalid("take tickets off sale before using party-size RSVP")
		}
		items := m.offered(event["id"], "item")
		if len(items) > 1 {
			return access.Invalid("party-size RSVP takes one donation add-on")
		}
		for _, item := range items {
			if !variablePrice(item) || item["per_person"] != "" {
				return access.Invalid("the donation add-on must let guests choose the amount and give again")
			}
			if item["price"] != "" {
				cents, ok := amountCents(item["price"])
				if !donationAmount.MatchString(item["price"]) || !ok || cents < stripeMinCents || cents != centsOf(item["price"]) {
					return access.Invalid("set a default donation of at least $0.50, or leave it blank")
				}
			}
		}
	}
	return nil
}

func seatConfirmation(m *Model, g store.Row, person, answer string) string {
	if answer == "yes" {
		row, _ := m.Table("MEMBER").Find(g["rsvp_yes"], person)
		seats := reservedSeats(row)
		word := "seats"
		if seats == 1 {
			word = "seat"
		}
		return fmt.Sprintf("You reserved %d %s for %s.", seats, word, g["name"])
	}
	return fmt.Sprintf("You RSVP’d for 0 seats for %s.", g["name"])
}
