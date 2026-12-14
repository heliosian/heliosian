package db

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"heliosian/internal/auth"
)

func newSeatRSVPHarness(t *testing.T) *visitorHarness {
	t.Helper()
	h := newVisitorHarness(t)
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	edits := []Edit{}
	for _, answer := range answerColumns {
		for _, row := range m.Table("MEMBER").Referencing("group", g[answer.column]) {
			edits = append(edits, Edit{Delete: row["id"]})
		}
	}
	apply(t, h.s, edits)
	return h
}

func TestPartyRSVPKeepsOneContactAndReusesAnUnpaidDonation(t *testing.T) {
	h := newSeatRSVPHarness(t)
	ids := apply(t, h.s, []Edit{
		{Set: gala, Cells: map[string]any{"rsvp_style": "party"}},
		{Insert: "GROUP", Row: map[string]any{"parent": gala, "kind": "item", "status": "open", "name": "Donation", "price": "25", "pricing": "suggested", "donation_amounts": "25\n50"}},
	})
	const email = "jordan.whitfield@heliosschool.org"
	key := []byte("test")
	account := auth.New("example.test", "test", key, auth.Login{}, func(address string) bool {
		return h.s.Model().SignedIn(address) != ""
	}, nil, NewSessions(h.s))
	h.iv.RegisterSeatRSVP(h.mux, account)

	send := func(method, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/open/invitation/"+gala+"/seat-rsvp", strings.NewReader(body))
		if signedIn {
			r.AddCookie(seatTestCookie(t, key, auth.InvitationIdentity{Email: email, Name: "Rowan", Subject: "school"}, true))
		}
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, r)
		return rec
	}
	state := func() seatRSVP {
		t.Helper()
		rec := send("GET", "", true)
		var got seatRSVP
		if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("read RSVP: %d %s", rec.Code, rec.Body)
		}
		return got
	}
	submit := func(body string) ticketsBought {
		t.Helper()
		rec := send("POST", body, true)
		var got ticketsBought
		if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("save RSVP: %d %s", rec.Code, rec.Body)
		}
		return got
	}
	if got := send("POST", `{"seats":4}`, false); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous RSVP got %d", got.Code)
	}
	before := state()
	if before.Donation == nil || before.Donation.Default != 2500 || len(before.Donation.Amounts) != 2 {
		t.Fatalf("initial donation options: %+v", before.Donation)
	}
	first := submit(`{"seats":4,"donationCents":2500}`)
	again := submit(`{"seats":3,"donationCents":2500}`)
	if first.Pay == "" || first.Pay != again.Pay {
		t.Fatalf("retry made a different payable donation: first=%+v, retry=%+v", first, again)
	}
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	person := m.personAt(email)
	row, ok := m.Table("MEMBER").Find(g["rsvp_yes"], person)
	if !ok || row["seats"] != "3" {
		t.Fatalf("Coming membership: %v", row)
	}
	payments := m.Table("PAYMENT").Referencing("group", ids[1])
	if len(payments) != 1 || payments[0]["person"] != person {
		t.Fatalf("donation rows for the existing guest: %v", payments)
	}
	apply(t, h.s, []Edit{{Set: payments[0]["id"], Cells: map[string]any{"status": "paid"}}})
	otherSession := func(method, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/open/invitation/"+gala+"/seat-rsvp", strings.NewReader(body))
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.mux.ServeHTTP(w, r)
		return w
	}
	reassigned := seatTestCookie(t, key, auth.InvitationIdentity{Email: email, Name: "New owner", Subject: "replacement-school"}, true)
	w := otherSession("GET", "", reassigned)
	var replacement seatRSVP
	if err := json.Unmarshal(w.Body.Bytes(), &replacement); w.Code != http.StatusOK || err != nil || replacement.Seats != nil || replacement.Donated != 0 {
		t.Fatalf("reassigned school address inherited RSVP state: %d %s", w.Code, w.Body)
	}
	if w := otherSession("POST", `{"seats":1}`, reassigned); w.Code != http.StatusOK {
		t.Fatalf("replacement account could not make its own reservation: %d %s", w.Code, w.Body)
	}
	legacy := &http.Cookie{Name: "session", Value: auth.Token(key, email, time.Now())}
	w = otherSession("GET", "", legacy)
	var anonymous seatRSVP
	if err := json.Unmarshal(w.Body.Bytes(), &anonymous); w.Code != http.StatusOK || err != nil || anonymous.ClientID == "" || anonymous.Seats != nil || anonymous.Donated != 0 {
		t.Fatalf("old school cookie skipped Google RSVP sign-in: %d %s", w.Code, w.Body)
	}
	if w := otherSession("POST", `{"seats":1}`, legacy); w.Code != http.StatusUnauthorized {
		t.Fatalf("old school cookie could write RSVP state: %d %s", w.Code, w.Body)
	}
	if got := state(); got.Seats == nil || *got.Seats != 3 || got.Donated != 2500 {
		t.Fatalf("another school session changed the original RSVP: %+v", got)
	}
	if noPayment := submit(`{"seats":0}`); noPayment.Pay != "" {
		t.Fatalf("a zero-seat update offered checkout: %+v", noPayment)
	}
	got := state()
	if got.Seats == nil || *got.Seats != 0 || got.Donated != 2500 {
		t.Fatalf("zero seats and paid donation must both survive a return: %+v", got)
	}
	if later := submit(`{"seats":0,"donationCents":2500}`); later.Pay == "" || later.Pay == first.Pay {
		t.Fatalf("a new donation after payment should have its own checkout: %+v", later)
	}
	if got := h.post(map[string]any{"name": "Rowan Ashdown", "email": email, "answer": "yes"}); got.Code == http.StatusOK {
		t.Fatalf("the named RSVP changed a party-size invitation: %s", got.Body)
	}
}

func seatTestCookie(t *testing.T, key []byte, account auth.InvitationIdentity, school bool) *http.Cookie {
	t.Helper()
	name, event := "session", ""
	if !school {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("invitation sessions"))
		key = mac.Sum(nil)
		name, event = "invitation_session", gala
	}
	session, err := json.Marshal(map[string]any{
		"email": account.Email, "name": account.Name, "sub": account.Subject, "event": event,
		"issued": time.Now().Unix(), "authoritative_email": account.AuthoritativeEmail,
	})
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(session)
	token, err := json.Marshal(map[string]any{"session": json.RawMessage(session), "signature": base64.RawURLEncoding.EncodeToString(mac.Sum(nil))})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: name, Value: base64.RawURLEncoding.EncodeToString(token)}
}

func TestPartyRSVPGoogleIdentityIsBoundWithTheAnswer(t *testing.T) {
	h := newSeatRSVPHarness(t)
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"rsvp_style": "party"}}})
	key := []byte("test")
	h.iv.RegisterSeatRSVP(h.mux, auth.New("example.test", "test", key, auth.Login{}, func(string) bool { return false }, nil, NewSessions(h.s)))
	send := func(method, body string, identity auth.InvitationIdentity, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/open/invitation/"+gala+"/seat-rsvp", strings.NewReader(body))
		r.AddCookie(seatTestCookie(t, key, identity, false))
		w := httptest.NewRecorder()
		h.mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s for %s: got %d, want %d: %s", method, identity.Subject, w.Code, want, w.Body)
		}
		return w
	}
	state := func(identity auth.InvitationIdentity) *int {
		t.Helper()
		r := send("GET", "", identity, http.StatusOK)
		var got seatRSVP
		if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
			t.Fatalf("read state: %s", r.Body)
		}
		return got.Seats
	}
	contact := func(identity auth.InvitationIdentity) map[string]string {
		t.Helper()
		row, err := h.s.Model().seatAccountPerson(identity)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	email := "rowan.ashdown@example.org"
	directory := auth.InvitationIdentity{Subject: "directory", Email: email, Name: "New Google Name", AuthoritativeEmail: true}
	guest := auth.InvitationIdentity{Subject: "guest", Email: email, Name: "Google Guest"}
	send("POST", `{"seats":2,"donationCents":2500}`, directory, http.StatusBadRequest)
	if contact(directory)["google_subject"] != "" {
		t.Fatal("failed RSVP bound a Google identity")
	}
	send("POST", `{"seats":2}`, directory, http.StatusOK)
	if row := contact(directory); row["id"] != parent || row["google_subject"] != googleSubject(directory) || row["name_show"] != "Rowan Ashdown" {
		t.Fatalf("authoritative sign-in did not bind the original directory person: %v", row)
	}
	if got := state(guest); got != nil {
		t.Fatalf("the same contact address retrieved another person's RSVP: %d", *got)
	}
	send("POST", `{"seats":4,"email":"forged@example.com"}`, guest, http.StatusOK)
	if row := contact(guest); row["id"] == "" || row["id"] == parent || row["name_show"] != guest.Name || h.s.Model().addressOf(row["id"]) != email {
		t.Fatalf("independent guest contact: %v", row)
	}
	if h.s.Model().personAt(email) != parent {
		t.Fatal("an independent Google guest changed email-based identity")
	}
	if got := state(directory); got == nil || *got != 2 {
		t.Fatalf("guest RSVP changed the directory person's answer: %v", got)
	}
	guest.Email = "changed@example.net"
	if got := state(guest); got == nil || *got != 4 {
		t.Fatalf("the same Google account lost its RSVP after an address change: %v", got)
	}
	other := directory
	other.Subject = "other"
	if got := state(other); got != nil {
		t.Fatal("a second authoritative account could claim a bound directory person")
	}
	send("POST", `{"seats":0}`, other, http.StatusOK)
	if row := contact(other); row["id"] == "" || row["id"] == parent || row["id"] == contact(guest)["id"] {
		t.Fatalf("the second authoritative account did not get its own contact: %v", row)
	}
}

func TestPartyRSVPSchoolSessionResumesAnExistingGuestReservation(t *testing.T) {
	h := newSeatRSVPHarness(t)
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"rsvp_style": "party"}}})
	key := []byte("test")
	h.iv.RegisterSeatRSVP(h.mux, auth.New("example.test", "test", key, auth.Login{}, func(email string) bool {
		return h.s.Model().SignedIn(email) != ""
	}, nil, NewSessions(h.s)))
	account := auth.InvitationIdentity{Subject: "new-staff", Email: "incoming@heliosschool.org", Name: "Incoming Teacher", AuthoritativeEmail: true}
	school := false
	send := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/open/invitation/"+gala+"/seat-rsvp", strings.NewReader(body))
		r.AddCookie(seatTestCookie(t, key, account, school))
		w := httptest.NewRecorder()
		h.mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s RSVP: %d %s", method, w.Code, w.Body)
		}
		return w
	}
	send("POST", `{"seats":4}`)
	bound, ok := h.s.Model().Table("PERSON").Distinct("google_subject", googleSubject(account))
	if !ok || bound["source"] != "guest" {
		t.Fatalf("reservation before directory access: %v", bound)
	}
	apply(t, h.s, []Edit{{Insert: "PERSON_EMAIL", Row: map[string]any{"person": staff, "address": account.Email, "source": "manual"}}})
	school = true
	var state seatRSVP
	if r := send("GET", ""); json.Unmarshal(r.Body.Bytes(), &state) != nil || state.Seats == nil || *state.Seats != 4 {
		t.Fatalf("return using only school session did not load four seats: %s", r.Body)
	}
	send("POST", `{"seats":3}`)
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	answers := m.Table("MEMBER").Referencing("group", g["rsvp_yes"])
	if len(answers) != 1 || answers[0]["person"] != bound["id"] || answers[0]["seats"] != "3" {
		t.Fatalf("changing the RSVP after directory access: %v", answers)
	}
}

func TestPartyRSVPBoundContactsMustRemainActiveAndVisible(t *testing.T) {
	h := newSeatRSVPHarness(t)
	ids := apply(t, h.s, []Edit{
		{Set: gala, Cells: map[string]any{"rsvp_style": "party"}},
		{Insert: "GROUP", Row: map[string]any{"parent": gala, "kind": "item", "status": "open", "name": "Donation", "price": "25", "pricing": "suggested"}},
	})
	key := []byte("test")
	h.iv.RegisterSeatRSVP(h.mux, auth.New("example.test", "test", key, auth.Login{}, func(string) bool { return false }, nil, NewSessions(h.s)))
	account := auth.InvitationIdentity{Subject: "directory", Email: "rowan.ashdown@example.org", Name: "Rowan", AuthoritativeEmail: true}
	send := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/open/invitation/"+gala+"/seat-rsvp", strings.NewReader(body))
		r.AddCookie(seatTestCookie(t, key, account, false))
		w := httptest.NewRecorder()
		h.mux.ServeHTTP(w, r)
		return w
	}
	if w := send("POST", `{"seats":4,"donationCents":2500}`); w.Code != http.StatusOK {
		t.Fatalf("save active contact's RSVP: %d %s", w.Code, w.Body)
	}
	payments := h.s.Model().Table("PAYMENT").Referencing("group", ids[1])
	if len(payments) != 1 {
		t.Fatalf("active contact's donation: %v", payments)
	}
	apply(t, h.s, []Edit{{Set: payments[0]["id"], Cells: map[string]any{"status": "paid"}}})
	for _, state := range []map[string]any{{"deactivated": stamp(testNow)}, {"deactivated": "", "hidden": true}, {"hidden": false, "consent": "withheld"}} {
		apply(t, h.s, []Edit{{Set: parent, Cells: state}})
		for _, method := range []string{"GET", "POST"} {
			if w := send(method, `{"seats":1}`); w.Code != http.StatusForbidden {
				t.Fatalf("%s with directory state %v: %d %s", method, state, w.Code, w.Body)
			}
		}
	}
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	answers := m.Table("MEMBER").Referencing("group", g["rsvp_yes"])
	if len(answers) != 1 || answers[0]["person"] != parent || answers[0]["seats"] != "4" {
		t.Fatalf("blocked accounts changed historical reservations: %v", answers)
	}
}

func TestPartyRSVPSpoofViewsTargetAndRefusesWrites(t *testing.T) {
	h := newSeatRSVPHarness(t)
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"rsvp_style": "party"}}})
	key := []byte("test")
	const admin = "jordan.whitfield@heliosschool.org"
	const target = "maya.lindqvist@example.org"
	spoof := &auth.Spoof{
		Allowed: func(email string) bool { return email == admin },
		Person: func(email string) (auth.Person, bool) {
			address, name, ok := h.s.Model().SignedInAs(email)
			return auth.Person{Email: address, Name: name}, ok
		},
	}
	accounts := auth.New("example.test", "test", key, auth.Login{}, func(string) bool { return true }, nil, NewSessions(h.s))
	accounts.Spoof = spoof
	h.iv.RegisterSeatRSVP(h.mux, accounts)
	send := func(method, suffix, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/open/invitation/"+gala+"/seat-rsvp"+suffix, strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.mux.ServeHTTP(w, r)
		return w
	}
	native := seatTestCookie(t, key, auth.InvitationIdentity{Email: admin, Name: "Sample", Subject: "admin"}, true)
	google := seatTestCookie(t, key, auth.InvitationIdentity{Email: target, Name: "Sample", Subject: "target", AuthoritativeEmail: true}, false)
	if w := send("POST", "", `{"seats":3}`, native); w.Code != http.StatusOK {
		t.Fatalf("save real user's RSVP: %d %s", w.Code, w.Body)
	}
	if w := send("POST", "", `{"seats":5}`, google); w.Code != http.StatusOK {
		t.Fatalf("save target's RSVP: %d %s", w.Code, w.Body)
	}
	viewAs := &http.Cookie{Name: "spoof", Value: auth.SpoofToken(key, admin, target, time.Now().Add(time.Hour))}
	read := func(cookies ...*http.Cookie) seatRSVP {
		t.Helper()
		w := send("GET", "", "", cookies...)
		var state seatRSVP
		if err := json.Unmarshal(w.Body.Bytes(), &state); w.Code != http.StatusOK || err != nil {
			t.Fatalf("read RSVP: %d %s", w.Code, w.Body)
		}
		return state
	}
	state := read(native, viewAs, seatTestCookie(t, key, auth.InvitationIdentity{Email: admin, Name: "Sample", Subject: "different"}, false))
	if !state.ReadOnly || state.Seats == nil || *state.Seats != 5 || state.ClientID != "" {
		t.Fatalf("Spoof Mode RSVP: %+v", state)
	}
	for _, suffix := range []string{"", "/sign-in"} {
		if w := send("POST", suffix, `{"seats":8}`, native, viewAs); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "read-only in Spoof Mode") {
			t.Fatalf("Spoof Mode POST %s: %d %s", suffix, w.Code, w.Body)
		}
	}
	bad := &http.Cookie{Name: "spoof", Value: auth.SpoofToken([]byte("wrong"), admin, target, time.Now().Add(time.Hour))}
	if state := read(native, bad); state.ReadOnly || state.Seats == nil || *state.Seats != 3 {
		t.Fatalf("forged spoof cookie affected the real user's RSVP: %+v", state)
	}
}

func TestPartyRSVPStyleLocksOnlyAfterAnAnswer(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, column string
	}{
		{"named to party", "", "party", "rsvp_maybe"},
		{"party to named", "party", "", "rsvp_no"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSeatRSVPHarness(t)
			ids := apply(t, h.s, []Edit{
				{Insert: "GROUP", Row: map[string]any{"parent": gala, "kind": "group", "status": "open", "name": "Answer"}},
			})
			group := ids[0]
			apply(t, h.s, []Edit{
				{Set: gala, Cells: map[string]any{"rsvp_style": tc.before, tc.column: group}},
				{Insert: "MEMBER", Row: map[string]any{"group": group, "person": parent, "opened": stamp(testNow)}},
			})
			switchStyle := Edit{Set: gala, Cells: map[string]any{"rsvp_style": tc.after}}
			apply(t, h.s, []Edit{switchStyle})
			apply(t, h.s, []Edit{
				{Set: gala, Cells: map[string]any{"rsvp_style": tc.before}},
				{Set: memberRow(t, h.s, group, parent), Cells: map[string]any{"member": "yes"}},
			})
			if _, err := applyErr(h.s, []Edit{switchStyle}); err == nil || !strings.Contains(err.Error(), "once guests have answered") {
				t.Fatalf("change RSVP style after a saved answer: %v", err)
			}
		})
	}
}
