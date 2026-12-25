package db

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"heliosian/internal/intercept"
	"heliosian/internal/ratelimit"
	"heliosian/internal/store"
	"heliosian/internal/stripe"
	"heliosian/internal/testkit/mailtest"
)

type visitorHarness struct {
	t      *testing.T
	s      *Store
	iv     *Invitations
	mux    *http.ServeMux
	gather *mailtest.Recorder
}

func newVisitorHarness(t *testing.T) *visitorHarness {
	t.Helper()
	s := sample(t)
	gather := mailtest.NewRecorder(mailtest.From)
	iv := &Invitations{s: s, pics: newPictures(s), limits: newVisitorLimits(visitorPerAddress), config: InvitationConfig{Checkout: NewCheckout(s, CheckoutConfig{}), Sender: gather.Mailgun, ReplyTo: whenReply, Origin: testOrigin}}
	mux := http.NewServeMux()
	iv.RegisterVisitorPages(mux)
	apply(t, s, []Edit{
		{Set: gala, Cells: map[string]any{"visible_to": "grp00000000004", "join": "others"}},
		{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "a", "text": "Any dietary needs?", "kind": "text", "asked": "everyone"}},
		{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "b", "text": "Can your family help set up?", "kind": "yes_no", "asked": "household"}},
	})
	return &visitorHarness{t: t, s: s, iv: iv, mux: mux, gather: gather}
}

func (h *visitorHarness) post(body any) *httptest.ResponseRecorder {
	h.t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/open/invitation/spring-gala/rsvp", strings.NewReader(string(raw))))
	return rec
}

func (h *visitorHarness) question(text string) string {
	for _, q := range h.s.Model().Table("QUESTION").Referencing("group", gala) {
		if q["text"] == text {
			return q["id"]
		}
	}
	h.t.Fatalf("no question %q", text)
	return ""
}

func TestVisitorsSeeAPublicInvitationWithoutPeople(t *testing.T) {
	h := newVisitorHarness(t)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/invitation/spring-gala", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("a public invitation answers a visitor with %d %s", rec.Code, rec.Body)
	}
	var view extView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Title == "" || !view.Guests || len(view.Questions) != 2 || view.Key != "" || len(view.Family) != 0 {
		t.Errorf("the visitor view reads %+v", view)
	}
	for _, name := range []string{"Rowan", "Ashdown", "per0000"} {
		if strings.Contains(rec.Body.String(), name) {
			t.Errorf("the visitor view names %s", name)
		}
	}
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"visible_to": gala}}})
	rec = httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/open/invitation/spring-gala", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("an invite-only invitation answers a visitor with %d", rec.Code)
	}
	if got := h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"}); got.Code != http.StatusForbidden {
		t.Errorf("an invite-only invitation takes a visitor's answer: %d", got.Code)
	}
}

func TestTheSignedOutPageHoldsItsInvitationAndTheme(t *testing.T) {
	h := newVisitorHarness(t)
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"description": "</script><!--preview--></head>"}}})
	art := NewInvitationArt(h.iv.pics)
	art.RegisterThemes(h.mux)
	pages := NewWhenPages(h.s, h.iv.pics.bucket, whenStyle(), art).GatherVisitors(h.iv)
	t.Chdir("../..")
	get := func(handler http.Handler, path string) string {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s answers %d %s", path, rec.Code, rec.Body)
		}
		if handler == pages && rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("a browser may keep %s: %q", path, rec.Header().Get("Cache-Control"))
		}
		return rec.Body.String()
	}
	_, after, found := strings.Cut(get(pages, "/g/spring-gala"), `<script type="application/json" id="invitation">`)
	if !found {
		t.Fatal("the page holds no invitation")
	}
	held, _, _ := strings.Cut(after, "</script>")
	var sent, asked struct{ View, Themes any }
	if err := json.Unmarshal([]byte(held), &sent); err != nil {
		t.Fatalf("the page's invitation does not read: %v: %s", err, held)
	}
	if err := json.Unmarshal([]byte(get(h.mux, "/open/invitation/spring-gala")), &asked.View); err != nil {
		t.Fatal(err)
	}
	g, _ := h.s.Model().Table("GROUP").Get(gala)
	if err := json.Unmarshal([]byte(get(h.mux, "/open/themes?ids="+strings.Join([]string{g["theme"], g["envelope"], g["seal"], g["liner"]}, ","))), &asked); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sent, asked) {
		t.Errorf("the page holds\n%+v\nand the endpoints answer\n%+v", sent, asked)
	}
}

func TestCheckoutHoldLookupsAreScopedToTheInvitation(t *testing.T) {
	h := newVisitorHarness(t)
	var lookups atomic.Int32
	intercept.Install(stripe.Host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lookups.Add(1) > 1 {
			http.Error(w, "unexpected Stripe lookup", http.StatusServiceUnavailable)
			return
		}
		json.NewEncoder(w).Encode(stripe.Session{Status: "open"})
	}))
	h.iv.config.Checkout.config.Stripe = &stripe.Client{Key: "test"}
	ticket := apply(t, h.s, []Edit{
		{Insert: "GROUP", As: "ticket", Row: map[string]any{"kind": "ticket", "parent": gala, "name": "Audience", "status": "open", "capacity": "2", "price": "20", "pricing": "suggested"}},
		{Insert: "PAYMENT", Row: map[string]any{"person": parent, "for": parent, "group": "@ticket", "amount": "20", "added": "2026-10-15 09:00", "stripe_checkout": "cs_test"}},
	})[0]
	pick := ticketPick{Type: ticket, Amount: "0"}
	now := time.Now()
	heldForFree := func(event string, picks ...ticketPick) (map[string]int, error) {
		hold := h.iv.config.Checkout.hold()
		defer hold.release()
		return hold.heldForFree(t.Context(), event, picks, now)
	}
	if held, err := heldForFree(gala, pick, pick); err != nil || held[ticket] != 1 || lookups.Load() != 1 {
		t.Fatalf("the gala counts %v with %d Stripe lookups: %v", held, lookups.Load(), err)
	}
	picnic := h.s.Model().slugGroup("fall-picnic")
	if held, err := heldForFree(picnic, pick); err != nil || len(held) != 0 || lookups.Load() != 1 {
		t.Fatalf("the picnic counts %v with %d total Stripe lookups: %v", held, lookups.Load(), err)
	}
	order := visitorAnswerAsk{Name: "Sam Rivera", Email: "sam@example.com", Answer: "yes", Tickets: []visitorTicket{{Type: ticket, Amount: "0"}}}
	for _, group := range []string{ticket, gala} {
		apply(t, h.s, []Edit{{Set: group, Cells: map[string]any{"sales_closed": true}}})
		got := h.post(order)
		if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "on sale") || lookups.Load() != 1 {
			t.Fatalf("closed sales on %s answer %d with %d total Stripe lookups: %s", group, got.Code, lookups.Load(), got.Body)
		}
		m := h.s.Model()
		email, _ := m.Table("PERSON_EMAIL").Find(order.Email, "Yes")
		event, _ := m.Table("GROUP").Get(gala)
		if m.answerOf(event, email["person"]) != "yes" || m.ticketsHeld(gala, email["person"]) > 0 {
			t.Fatalf("closed sales on %s must save the answer without a ticket", group)
		}
		if group == gala {
			apply(t, h.s, []Edit{{Set: group, Cells: map[string]any{"sales_closed": false}}})
			continue
		}
		held, err := heldForFree(gala, pick)
		if err != nil {
			t.Fatal(err)
		}
		apply(t, h.s, []Edit{{Set: group, Cells: map[string]any{"sales_closed": false}}})
		m = h.s.Model()
		reopened, _ := m.ticketType(gala, ticket)
		if err := m.ticketRoom(reopened, 1, 0, held); err == nil {
			t.Fatalf("reopening sales on %s offered a free place without checking holds", group)
		}
	}
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"visible_to": gala}}})
	got := h.post(order)
	if got.Code != http.StatusForbidden || lookups.Load() != 1 {
		t.Fatalf("the invite-only gala answers %d with %d total Stripe lookups: %s", got.Code, lookups.Load(), got.Body)
	}
}

func TestVisitorRSVPRefusesTicketTypesFromOtherEvents(t *testing.T) {
	h := newVisitorHarness(t)
	picnic := h.s.Model().slugGroup("fall-picnic")
	const title = "Picnic Childcare"
	ticket := apply(t, h.s, []Edit{
		{Insert: "GROUP", Row: map[string]any{"kind": "ticket", "parent": picnic, "name": title, "status": "open", "ages": "kids"}},
	})[0]
	got := h.post(visitorAnswerAsk{Name: "Sam Rivera", Email: "sam@example.com", Answer: "yes", Tickets: []visitorTicket{{Type: ticket}}})
	if got.Code != http.StatusBadRequest || !strings.Contains(got.Body.String(), "doesn't sell that ticket") || strings.Contains(got.Body.String(), title) {
		t.Fatalf("a ticket from another event answers %d: %s", got.Code, got.Body)
	}
}

func TestVisitorsAnswerWithGuestsAndQuestions(t *testing.T) {
	h := newVisitorHarness(t)
	diet, help := h.question("Any dietary needs?"), h.question("Can your family help set up?")
	rec := h.post(map[string]any{
		"name": "Sam Rivera", "email": "Sam@Example.com", "answer": "yes",
		"guests": []map[string]any{{"name": "Alex Rivera"}, {"name": "Kit Rivera", "child": true}},
		"replies": []map[string]any{
			{"question": diet, "person": "", "value": "vegetarian"},
			{"question": diet, "person": "guest1", "value": "no nuts"},
			{"question": help, "family": "family", "value": "yes"},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("answering signed out: %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	email, ok := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
	if !ok {
		t.Fatal("the visitor has no address on file")
	}
	sam := email["person"]
	if !m.effectivelyIn(gala, sam) || m.answerOf(g, sam) != "yes" {
		t.Errorf("the visitor is on the list %v answering %q", m.effectivelyIn(gala, sam), m.answerOf(g, sam))
	}
	guests := m.broughtGuests(g, sam)
	if len(guests) != 2 {
		t.Fatalf("the visitor brought %v", guests)
	}
	for _, p := range guests {
		if m.answerOf(g, p) != "yes" {
			t.Errorf("%s answers %q", m.nameOf(p), m.answerOf(g, p))
		}
	}
	values := map[string]bool{}
	for _, a := range m.Table("ANSWER").All() {
		if a["question"] == diet || a["question"] == help {
			values[a["value"]] = true
		}
	}
	if !values["vegetarian"] || !values["no nuts"] || !values["yes"] {
		t.Errorf("the replies saved are %v", values)
	}
	if _, ok := m.familyOf(sam); !ok {
		t.Error("the visitor's family answer made no family")
	}
	if got := invitationsTo(m, gala, sam); !slices.Equal(got, []string{"skip"}) {
		t.Errorf("the visitor's copy is %v, not one marked sent without mail", got)
	}

	rec = h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "no"})
	if rec.Code != http.StatusOK {
		t.Fatalf("answering again: %d %s", rec.Code, rec.Body)
	}
	m = h.s.Model()
	g, _ = m.Table("GROUP").Get(gala)
	if m.answerOf(g, sam) != "no" || len(m.broughtGuests(g, sam)) != 0 {
		t.Errorf("answering again left %q with guests %v", m.answerOf(g, sam), m.broughtGuests(g, sam))
	}
	if n := len(m.Table("PERSON_EMAIL").Referencing("person", sam)); n != 1 {
		t.Errorf("answering again left %d addresses on the visitor", n)
	}
	if got := invitationsTo(m, gala, sam); len(got) != 1 {
		t.Errorf("answering again made copies %v", got)
	}
}

func TestVisitorsAreRefusedBadAnswers(t *testing.T) {
	h := newVisitorHarness(t)
	for _, body := range []map[string]any{
		{"name": "Sam", "email": "sam@example.com", "answer": "maybe"},
		{"name": "Sam", "email": "sam@example.com", "answer": "perhaps"},
		{"name": "", "email": "sam@example.com", "answer": "yes"},
		{"name": "Sam", "email": "not an address", "answer": "yes"},
		{"name": "Sam", "email": "sam@example.com", "answer": "yes", "guests": []map[string]any{{"name": ""}}},
		{"name": "Sam", "email": "sam@example.com", "answer": "yes", "replies": []map[string]any{{"question": "qst00000009001", "value": "x"}}},
	} {
		if rec := h.post(body); rec.Code == http.StatusOK {
			t.Errorf("%v went through", body)
		}
	}
	apply(t, h.s, []Edit{{Set: gala, Cells: map[string]any{"join": ""}}})
	if rec := h.post(map[string]any{"name": "Sam", "email": "sam2@example.com", "answer": "yes", "guests": []map[string]any{{"name": "Alex"}}}); rec.Code != http.StatusForbidden {
		t.Errorf("guests on an invitation that takes none answer %d", rec.Code)
	}
}

func TestVisitorsAreLimitedPerAddress(t *testing.T) {
	h := newVisitorHarness(t)
	body := map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"}
	for range visitorPerAddress {
		if rec := h.post(body); rec.Code != http.StatusOK {
			t.Fatalf("an answer within the limit: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := h.post(body); rec.Code != http.StatusTooManyRequests {
		t.Errorf("an answer past the limit answers %d", rec.Code)
	}
}

func TestAVisitorIsMailedTheirRSVPWithTheirOwnPage(t *testing.T) {
	for origin, standalone := range map[string]bool{"https://celebrate.test": false, "https://gather.test": true} {
		h := newVisitorHarness(t)
		if standalone {
			apply(t, h.s, []Edit{{Set: "grp00000000520", Cells: map[string]any{"invitation": ""}}})
		}
		h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes"})
		m := h.s.Model()
		g, _ := m.Table("GROUP").Get(gala)
		email, _ := m.Table("PERSON_EMAIL").Find("sam@example.com", "Yes")
		h.iv.visitorConfirmation(context.Background(), m, g, email["person"], "yes")
		page := origin + "/ext/" + m.copiesOf(gala)[email["person"]]["token"]
		sent := h.gather.Messages()
		if len(sent) != 1 || !slices.Contains(sent[0].To, "sam@example.com") {
			t.Fatalf("%s: %d messages went out, not one confirmation to the visitor", origin, len(sent))
		}
		msg := sent[0]
		if !strings.Contains(msg.Subject, "Your RSVP") || !strings.Contains(msg.HTML, page) || !strings.Contains(msg.Text, page) || len(msg.Attachments) == 0 {
			t.Errorf("the confirmation reads %q with %d attachments and should link to %s: %s", msg.Subject, len(msg.Attachments), page, msg.Text)
		}
	}
}

func invitationsTo(m *Model, group, person string) []string {
	kinds := []string{}
	for _, msg := range m.Table("MESSAGE").Referencing("group", group) {
		for _, r := range m.Table("RECIPIENT").Referencing("message", msg["id"]) {
			if r["person"] == person {
				kinds = append(kinds, msg["kind"])
			}
		}
	}
	slices.Sort(kinds)
	return kinds
}

func TestVisitorsWithSchoolAddressesAnswerAsDirectoryPeople(t *testing.T) {
	h := newVisitorHarness(t)
	const directory = "per00000000002"
	people := h.s.Model().Table("PERSON").Len()
	for _, address := range []string{"jordan.whitfield@heliosschool.org", "Jordan.Whitfield@HeliosSchool.org", "jordan.whitfield+gala@heliosschool.org", " jordan.whitfield+a+b@heliosschool.org "} {
		rec := h.post(map[string]any{"name": "Jordan", "email": address, "answer": "yes"})
		if rec.Code != http.StatusOK {
			t.Fatalf("%q answering signed out: %d %s", address, rec.Code, rec.Body)
		}
		m := h.s.Model()
		g, _ := m.Table("GROUP").Get(gala)
		if m.answerOf(g, directory) != "yes" || !m.effectivelyIn(gala, directory) {
			t.Errorf("%q did not answer as the directory person", address)
		}
		if m.Table("PERSON").Len() != people {
			t.Fatalf("%q made a new person", address)
		}
		if _, ok := m.Table("PERSON_EMAIL").Find(mailNormalizeForTest(address), "Yes"); ok {
			t.Errorf("%q was saved as an outside guest address", address)
		}
	}

	rec := h.post(map[string]any{"name": "Nobody", "email": "nobody+x@heliosschool.org", "answer": "yes"})
	if rec.Code != http.StatusOK {
		t.Fatalf("an unknown school address: %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	if _, ok := m.Table("PERSON_EMAIL").Find("nobody+x@heliosschool.org", "Yes"); !ok {
		t.Error("an address not in the directory should stay an outside guest")
	}
	if m.Table("PERSON").Len() != people+1 {
		t.Error("an address not in the directory should make one outside guest")
	}

	rec = h.post(map[string]any{"name": "Sam", "email": "jordan.whitfield+x@example.com", "answer": "yes"})
	if rec.Code != http.StatusOK {
		t.Fatalf("an outside address: %d %s", rec.Code, rec.Body)
	}
	if h.s.Model().personAt("jordan.whitfield+x@example.com") == directory {
		t.Error("plus addresses at other domains must stay outside guests")
	}
}

func TestHiddenAndUnconsentedSchoolPlusTagsStayOutsideGuests(t *testing.T) {
	const directory = "per00000000002"
	for _, state := range []map[string]any{{"hidden": true}, {"consent": "withheld"}} {
		h := newVisitorHarness(t)
		off := []Edit{}
		for _, group := range []string{gala, "grp00000009103", "grp00000009104"} {
			if row, ok := h.s.Model().Table("MEMBER").Find(group, directory); ok {
				off = append(off, Edit{Delete: row["id"]})
			}
		}
		apply(t, h.s, off)
		apply(t, h.s, []Edit{{Set: directory, Cells: state}})
		people := h.s.Model().Table("PERSON").Len()
		rec := h.post(map[string]any{"name": "Jordan", "email": "jordan.whitfield+gala@heliosschool.org", "answer": "yes"})
		if rec.Code != http.StatusOK {
			t.Fatalf("plus-tag RSVP with directory state %v: %d %s", state, rec.Code, rec.Body)
		}
		m := h.s.Model()
		g, _ := m.Table("GROUP").Get(gala)
		if m.answerOf(g, directory) != "" {
			t.Errorf("directory state %v answered as the hidden person", state)
		}
		if _, listed := m.Table("MEMBER").Find(gala, directory); listed {
			t.Errorf("directory state %v listed the hidden person", state)
		}
		if m.Table("PERSON").Len() != people+1 {
			t.Errorf("directory state %v should make one outside guest", state)
		}
		if _, ok := m.Table("PERSON_EMAIL").Find("jordan.whitfield+gala@heliosschool.org", "Yes"); !ok {
			t.Errorf("directory state %v should keep the plus-tag as an outside guest address", state)
		}
	}
}

func TestSchoolPlusTagsDoNotAnswerAsOutsideGuestsOfTheBaseAddress(t *testing.T) {
	h := newVisitorHarness(t)
	people := h.s.Model().Table("PERSON").Len()
	rec := h.post(map[string]any{"name": "Pat", "email": "pat.guest@heliosschool.org", "answer": "yes"})
	if rec.Code != http.StatusOK {
		t.Fatalf("base school guest RSVP: %d %s", rec.Code, rec.Body)
	}
	base := h.s.Model().personAt("pat.guest@heliosschool.org")
	if base == "" {
		t.Fatal("the base school address should identify the outside guest")
	}
	rec = h.post(map[string]any{"name": "Pat", "email": "pat.guest+gala@heliosschool.org", "answer": "no"})
	if rec.Code != http.StatusOK {
		t.Fatalf("tagged school guest RSVP: %d %s", rec.Code, rec.Body)
	}
	m := h.s.Model()
	g, _ := m.Table("GROUP").Get(gala)
	if m.answerOf(g, base) != "yes" {
		t.Errorf("the tagged RSVP changed the base guest's answer to %q", m.answerOf(g, base))
	}
	tagged := m.personAt("pat.guest+gala@heliosschool.org")
	if tagged == "" || tagged == base {
		t.Errorf("the tagged address identified %q, want its own outside guest", tagged)
	}
	if m.answerOf(g, tagged) != "no" {
		t.Errorf("the tagged guest answered %q", m.answerOf(g, tagged))
	}
	if m.Table("PERSON").Len() != people+2 {
		t.Errorf("base and tagged school guests should be two people, got %d new", m.Table("PERSON").Len()-people)
	}
}

func mailNormalizeForTest(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

func TestVisitorLimitsCountAnInvitationWhateverItsSpelling(t *testing.T) {
	h := newVisitorHarness(t)
	h.iv.limits = visitorLimits{byAddress: ratelimit.New(5, time.Hour), byGroup: ratelimit.New(1, time.Hour)}
	answer := func(key, email string) int {
		raw, _ := json.Marshal(map[string]any{"name": "Sam Rivera", "email": email, "answer": "no"})
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/open/invitation/"+key+"/rsvp", strings.NewReader(string(raw))))
		return rec.Code
	}
	if got := answer("spring-gala", "a@example.com"); got != http.StatusOK {
		t.Fatalf("the first answer is %d", got)
	}
	for _, key := range []string{"spring-gala", "Spring-Gala", "%20spring-gala", gala} {
		if got := answer(key, "b@example.com"); got != http.StatusTooManyRequests {
			t.Errorf("an answer to %q past the invitation's limit is %d", key, got)
		}
	}
}

func TestVisitorLimitsChargeNothingWhenOneRefuses(t *testing.T) {
	limits := visitorLimits{byAddress: ratelimit.New(1, time.Hour), byGroup: ratelimit.New(1, time.Hour)}
	now := time.Now()
	full, other := store.Row{"id": "grp1"}, store.Row{"id": "grp2"}
	if err := limits.check("a@example.com", full, now); err != nil {
		t.Fatal(err)
	}
	if err := limits.check("b@example.com", full, now); err == nil {
		t.Fatal("a full invitation took another answer")
	}
	if err := limits.check("b@example.com", other, now); err != nil {
		t.Errorf("an answer the full invitation refused was counted against its address: %v", err)
	}
}
