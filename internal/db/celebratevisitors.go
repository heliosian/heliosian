package db

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/blob"
	"heliosian/internal/mail"
	"heliosian/internal/ratelimit"
	"heliosian/internal/serve"
	"heliosian/internal/store"
	"heliosian/internal/trace"
)

const (
	visitorSystem  = "celebrate visitors"
	visitorPeople  = 20
	visitorNoteMax = 1000

	visitorPerAddress = 5
	visitorPerGroup   = 200
	visitorSpan       = time.Hour
)

var (
	visitorCelebrationColumns = []string{"id", "kind", "parent", "status", "slug", "name", "subtitle", "description", "start", "end", "location", "address", "sales_closed", "theme", "adding", "invitation", "share_picture", "visible_to", "members_visible_to", "path"}
	visitorCategoryColumns    = []string{"id", "kind", "parent", "name", "order", "slug"}
	visitorPartyColumns       = []string{"id", "kind", "parent", "status", "slug", "name", "subtitle", "description", "path", "visible_to", "members_visible_to", "join", "capacity", "minimum", "waitlist", "price", "unit", "eligible", "parent_ticket_required", "parent_attendance", "restriction", "start", "end", "all_day", "location", "flyer", "share_picture"}
	visitorInvitationColumns  = []string{"id", "kind", "name", "subtitle", "start", "end", "all_day", "location", "place", "description", "theme", "envelope", "seal", "liner", "design", "card_picture", "backdrop_picture", "hosted_by", "path", "slug", "status", "rsvp_yes", "rsvp_no", "rsvp_maybe", "maybe", "visible_to", "members_visible_to"}
	visitorPageColumns        = []string{"id", "group", "order", "title", "body", "background", "picture"}
)

type visitorView struct {
	m                                              *Model
	celebrations, categories, parties, invitations map[string]store.Row
}

func (m *Model) visitorView() visitorView {
	everyone := m.slugGroup("everyone")
	v := visitorView{m: m, celebrations: map[string]store.Row{}, categories: map[string]store.Row{}, parties: map[string]store.Row{}, invitations: map[string]store.Row{}}
	groups := m.Table("GROUP").All()
	for _, g := range groups {
		if g["kind"] == "celebration" && g["status"] != "closed" && g["visible_to"] == everyone {
			v.celebrations[g["id"]] = g
		}
	}
	for _, c := range v.celebrations {
		inv, ok := m.Table("GROUP").Get(c["invitation"])
		if ok && inv["kind"] == "event" && inv["theme"] != "" && inv["status"] != "closed" && inv["visible_to"] == everyone {
			v.invitations[inv["id"]] = inv
		}
	}
	for _, g := range groups {
		if _, ok := v.celebrations[g["parent"]]; ok && g["kind"] == "category" {
			v.categories[g["id"]] = g
		}
	}
	for _, g := range groups {
		if g["kind"] == "party" && g["status"] == "open" && g["visible_to"] == everyone && v.celebrationOf(g) != nil {
			v.parties[g["id"]] = g
		}
	}
	return v
}

func (v visitorView) celebrationOf(party store.Row) store.Row {
	if c, ok := v.celebrations[party["parent"]]; ok {
		return c
	}
	if cat, ok := v.categories[party["parent"]]; ok {
		return v.celebrations[cat["parent"]]
	}
	return nil
}

func (v visitorView) shownGroup(id string) bool {
	_, party := v.parties[id]
	_, celebration := v.celebrations[id]
	return party || celebration
}

func (v visitorView) picture(id, column string) bool {
	table, _ := TableOf(id)
	switch table {
	case "PHOTO":
		photo, ok := v.m.Table("PHOTO").Get(id)
		return ok && photo["ready"] == "Yes" && v.shownGroup(photo["group"]) && (column == "image" || column == "thumbnail")
	case "GROUP":
		if _, ok := v.invitations[id]; ok {
			return column == "card_picture" || column == "backdrop_picture"
		}
		return v.shownGroup(id) && (column == "flyer" || column == "share_picture")
	case "INVITE_PAGE":
		page, ok := v.m.Table("INVITE_PAGE").Get(id)
		_, shown := v.invitations[page["group"]]
		return ok && shown && column == "picture"
	}
	return false
}

type visitorAnswer struct {
	Results   map[string][]string                     `json:"results"`
	Resources map[string]map[string]map[string]string `json:"resources"`
	Counts    map[string]map[string]int               `json:"counts"`
}

func (a *visitorAnswer) add(name, table string, row store.Row, columns []string) {
	a.Results[name] = append(a.Results[name], row["id"])
	if a.Resources[table] == nil {
		a.Resources[table] = map[string]map[string]string{}
	}
	out := map[string]string{}
	for _, c := range columns {
		out[c] = row[c]
	}
	a.Resources[table][row["id"]] = out
}

func (m *Model) visitorAnswer() visitorAnswer {
	v := m.visitorView()
	a := visitorAnswer{Results: map[string][]string{}, Resources: map[string]map[string]map[string]string{}, Counts: map[string]map[string]int{}}
	for _, name := range []string{"celebrations", "categories", "parties", "tickets", "photos", "settings", "linked", "linkedPages", "celebrationPages", "lockedPages", "students", "adults", "top"} {
		a.Results[name] = []string{}
	}
	for _, g := range sortedBy(v.celebrations, "start", true) {
		a.add("celebrations", "GROUP", g, visitorCelebrationColumns)
	}
	for _, page := range m.Table("CELEBRATION_PAGE").All() {
		if _, ok := v.celebrations[page["group"]]; !ok {
			continue
		}
		if page["audience"] == "" {
			a.add("celebrationPages", "CELEBRATION_PAGE", page, []string{"id", "group", "slug", "title", "body", "order", "audience"})
			continue
		}
		a.add("lockedPages", "CELEBRATION_PAGE", page, []string{"id", "group", "slug"})
	}
	for _, g := range sortedBy(v.categories, "order", false) {
		a.add("categories", "GROUP", g, visitorCategoryColumns)
	}
	for _, g := range sortedBy(v.parties, "start", false) {
		a.add("parties", "GROUP", g, visitorPartyColumns)
		for _, group := range []string{g["id"], g["waitlist"]} {
			for _, mem := range m.Table("MEMBER").Referencing("group", group) {
				if group != "" && memberAs(mem) == "yes" {
					a.add("tickets", "MEMBER", store.Row{"id": mem["id"], "group": group, "member": "yes"}, []string{"id", "group", "member"})
				}
			}
		}
	}
	for _, ph := range m.Table("PHOTO").All() {
		if ph["ready"] == "Yes" && v.shownGroup(ph["group"]) {
			a.add("photos", "PHOTO", ph, []string{"id", "group", "order"})
		}
	}
	for _, s := range m.Table("SETTING").All() {
		if s["app"] == "celebrate" {
			a.add("settings", "SETTING", s, []string{"id", "app", "key", "value"})
		}
	}
	for _, inv := range v.invitations {
		a.add("linked", "GROUP", inv, visitorInvitationColumns)
		for _, page := range sortedBy(rowsByID(m.Table("INVITE_PAGE").Referencing("group", inv["id"])), "order", false) {
			a.add("linkedPages", "INVITE_PAGE", page, visitorPageColumns)
		}
		a.Counts[inv["id"]] = map[string]int{
			"guests": len(m.effectiveRows(inv["id"])),
			"yes":    answered(m, inv["rsvp_yes"]),
			"maybe":  answered(m, inv["rsvp_maybe"]),
			"no":     answered(m, inv["rsvp_no"]),
		}
	}
	for _, slug := range []string{"students", "adults"} {
		if id := m.slugGroup(slug); id != "" {
			a.add(slug, "GROUP", store.Row{"id": id, "slug": slug}, []string{"id", "slug"})
		}
	}
	if id := m.slugGroup("celebrate"); id != "" {
		top, _ := m.Table("GROUP").Get(id)
		a.add("top", "GROUP", top, []string{"id", "slug", "visible_to", "members_visible_to"})
	}
	return a
}

func answered(m *Model, group string) int {
	if group == "" {
		return 0
	}
	return m.directMemberCount(group)
}

func rowsByID(rows []store.Row) map[string]store.Row {
	out := map[string]store.Row{}
	for _, r := range rows {
		out[r["id"]] = r
	}
	return out
}

func sortedBy(rows map[string]store.Row, column string, desc bool) []store.Row {
	out := []store.Row{}
	for _, r := range rows {
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y store.Row) int {
		if desc {
			x, y = y, x
		}
		return cmp.Or(strings.Compare(x[column], y[column]), strings.Compare(x["id"], y["id"]))
	})
	return out
}

func (p *PartyPages) VisitorPages() http.Handler {
	mux := http.NewServeMux()
	for _, path := range partiesPages {
		mux.HandleFunc("GET "+path, p.visitorShell)
	}
	mux.HandleFunc("GET /{page}", p.visitorCelebrationPage)
	return mux
}

func (p *PartyPages) visitorShell(w http.ResponseWriter, r *http.Request) {
	page, err := os.ReadFile(partiesShell)
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	out := string(page)
	for from, to := range map[string]string{
		`<html lang="en">`: `<html lang="en" data-visitor>`,
		"</head>":          `<meta name="robots" content="noindex">` + p.PreviewHead(r) + "</head>",
	} {
		if !strings.Contains(out, from) {
			serve.Error(w, r, errors.New(partiesShell+" has no "+from))
			return
		}
		out = strings.Replace(out, from, to, 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	serve.Content(w, r, partiesShell, []byte(out))
}

func (p *PartyPages) visitorModel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(p.s.Model().visitorAnswer())
}

func (p *PartyPages) visitorPicture(w http.ResponseWriter, r *http.Request) {
	m := p.s.Model()
	id, column := r.PathValue("id"), r.PathValue("column")
	if !m.visitorView().picture(id, column) {
		http.NotFound(w, r)
		return
	}
	name, mimeType, ok := m.BlobCell(trace.New("visitor picture"), Env{System: visitorSystem, Now: time.Now()}, id, column)
	if !ok {
		http.NotFound(w, r)
		return
	}
	etag := strconv.Quote(name)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", etag)
	w.Header().Add("Content-Security-Policy", "sandbox")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	content, _, err := p.bucket.Get(r.Context(), name)
	if errors.Is(err, blob.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Write(content)
}

type visitorOrder struct {
	Party  string   `json:"party"`
	Name   string   `json:"name"`
	Email  string   `json:"email"`
	People []string `json:"people"`
	Note   string   `json:"note"`
}

type visitorTaken struct {
	Tickets int    `json:"tickets"`
	Waiting int    `json:"waiting"`
	Pay     string `json:"pay,omitempty"`
}

func (o *visitorOrder) checked() (string, error) {
	o.Name = strings.Join(strings.Fields(o.Name), " ")
	o.Note = strings.TrimSpace(o.Note)
	address := mail.Normalize(o.Email)
	if o.Name == "" {
		return "", access.Invalid("give your name")
	}
	if mail.AddressOf(address) != address || !strings.Contains(address, "@") {
		return "", access.Invalid("%q is not an email address", o.Email)
	}
	people := []string{}
	for _, name := range o.People {
		if name = strings.Join(strings.Fields(name), " "); name != "" {
			people = append(people, name)
		}
	}
	if len(people) == 0 || len(people) > visitorPeople {
		return "", access.Invalid("name between 1 and %d people coming", visitorPeople)
	}
	if len([]rune(o.Note)) > visitorNoteMax {
		return "", access.Invalid("keep the note under %d characters", visitorNoteMax)
	}
	o.People = people
	return address, nil
}

func (p *PartyPages) visitorTickets(w http.ResponseWriter, r *http.Request) {
	var order visitorOrder
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, queryLimit)).Decode(&order); err != nil {
		serve.Error(w, r, access.Invalid("send {\"party\", \"name\", \"email\", \"people\": [...], \"note\"}: %v", err))
		return
	}
	address, err := order.checked()
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	if err := p.limits.check(address, order.Party, time.Now()); err != nil {
		serve.Error(w, r, err)
		return
	}
	taken, err := p.takeTickets(r, order, address, time.Now())
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "celebrate: tickets taken signed out", "party", order.Party, "tickets", taken.Tickets, "waiting", taken.Waiting)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(taken)
}

func (p *PartyPages) takeTickets(r *http.Request, order visitorOrder, address string, now time.Time) (visitorTaken, error) {
	var taken visitorTaken
	_, err := p.s.Transact(r.Context(), access.System(visitorSystem), func(tx *store.Tx[Model]) error {
		m := p.s.In(tx)
		v := m.visitorView()
		g, ok := v.parties[order.Party]
		if !ok {
			return access.Forbidden("that party isn't open to everyone")
		}
		if v.celebrationOf(g)["sales_closed"] == "Yes" {
			return access.Forbidden("tickets are not on sale")
		}
		if g["join"] != "direct" {
			return access.Forbidden("this party isn't taking tickets")
		}
		if last := cmp.Or(g["end"], g["start"]); last != "" && last[:min(len(last), len(DateLayout))] < now.In(School).Format(DateLayout) {
			return access.Forbidden("this party has happened")
		}
		buyer := ""
		if row, ok := m.Table("PERSON_EMAIL").Find(address, "Yes"); ok {
			buyer = row["person"]
		}
		if buyer == "" {
			ids, err := stageEdits(p.s, tx, Env{System: visitorSystem, Now: now}, []Edit{
				{Insert: "PERSON", As: "buyer", Row: map[string]any{"source": "guest", "name_long_override": order.Name}},
				{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@buyer", "address": address, "primary": true, "source": "guest"}},
			}, "visitor", true)
			if err != nil {
				return err
			}
			buyer = ids[0]
			m = p.s.In(tx)
		}
		capacity, _ := strconv.Atoi(g["capacity"])
		sold := m.directMemberCount(g["id"])
		at := stamp(now)
		edits := []Edit{}
		paid := []int{}
		for i, name := range order.People {
			holder := buyer
			if i > 0 || !strings.EqualFold(name, order.Name) {
				as := "g" + strconv.Itoa(i)
				edits = append(edits, Edit{Insert: "PERSON", As: as, Row: map[string]any{"source": "guest", "name_long_override": name}})
				holder = "@" + as
			}
			row := map[string]any{"person": holder, "member": "yes", "added_by": buyer, "added": at}
			if holder != buyer {
				row["guest_of"] = buyer
			}
			if order.Note != "" {
				row["note"] = order.Note
			}
			if capacity == 0 || sold+taken.Tickets < capacity {
				if g["price"] != "" {
					paid = append(paid, len(edits))
					edits = append(edits, Edit{Insert: "PAYMENT", Row: map[string]any{"person": buyer, "for": holder, "group": g["id"], "amount": g["price"], "added": at}})
				}
				row["group"] = g["id"]
				edits = append(edits, Edit{Insert: "MEMBER", Row: row})
				taken.Tickets++
				continue
			}
			if g["waitlist"] == "" {
				return access.Forbidden("only %d tickets are left", capacity-sold)
			}
			row["group"] = g["waitlist"]
			edits = append(edits, Edit{Insert: "MEMBER", Row: row})
			taken.Waiting++
		}
		ids, err := stageEdits(p.s, tx, Env{System: visitorSystem, Viewer: buyer, Now: now}, edits, "visitor tickets", true)
		if err != nil {
			return err
		}
		payments := []string{}
		for _, i := range paid {
			payments = append(payments, ids[i])
		}
		if len(payments) > 0 {
			taken.Pay = PayPath(p.payKey, payments)
		}
		return nil
	})
	return taken, err
}

type visitorLimits struct {
	byAddress, byGroup *ratelimit.Limiter
}

func newVisitorLimits() visitorLimits {
	return visitorLimits{byAddress: ratelimit.New(visitorPerAddress, visitorSpan), byGroup: ratelimit.New(visitorPerGroup, visitorSpan)}
}

func (l visitorLimits) check(address, group string, now time.Time) error {
	if !l.byAddress.Allow(address, now) || !l.byGroup.Allow(group, now) {
		return access.Refuse(http.StatusTooManyRequests, "that's a lot of requests in an hour; please try again later")
	}
	return nil
}
