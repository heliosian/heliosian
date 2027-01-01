package auth

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func opened(t *testing.T, u siteUse, start string, days int, sites ...string) siteUse {
	t.Helper()
	score := u.score
	u = parseSiteUse(u.String(), u.owner)
	u.score = maps.Clone(score)
	at, err := time.Parse(dayLayout, start)
	if err != nil {
		t.Fatal(err)
	}
	for i := range days {
		for _, s := range sites {
			u.open(s, at.AddDate(0, 0, i).Format(dayLayout))
		}
	}
	return parseSiteUse(u.String(), u.owner)
}

func TestTheBarFollowsUseSlowly(t *testing.T) {
	fresh := parseSiteUse("", "me")
	fresh.day = "2026-09-30"
	if !slices.Equal(fresh.order, siteOrder) {
		t.Fatalf("someone new sees %v", fresh.order)
	}
	once := opened(t, fresh, "2026-10-01", 1, "gather")
	if slices.Contains(once.order[:sitesTop], "gather") {
		t.Error("one day's visit put a site in the bar")
	}
	twice := opened(t, fresh, "2026-10-01", 2, "gather")
	if twice.order[5] != "gather" || !slices.Equal(twice.order[:5], siteOrder[:5]) {
		t.Errorf("two days' visits made the bar %v, want gather in the last unused place", twice.order)
	}
	settled := opened(t, fresh, "2026-10-01", 5, siteOrder[:sitesTop]...)
	near := opened(t, settled, "2026-10-06", 7, "ask")
	if !slices.Equal(near.order[:sitesTop], siteOrder[:sitesTop]) {
		t.Errorf("a site used only a little more moved the bar to %v", near.order)
	}
	clear := opened(t, near, "2026-10-13", 3, "ask", "gather")
	if clear.order[5] != "ask" {
		t.Errorf("a site used clearly more is not in the bar: %v", clear.order)
	}
	next := opened(t, clear, "2026-10-16", 1, "ask")
	next.score["gather"] = 50
	if soon := opened(t, next, "2026-10-17", 1, "gather"); slices.Contains(soon.order[:sitesTop], "gather") {
		t.Errorf("the bar moved twice in a week: %v", soon.order)
	}
	if later := opened(t, next, "2026-10-24", 1, "gather"); !slices.Contains(later.order[:sitesTop], "gather") {
		t.Errorf("a week later the bar is still %v", later.order)
	}
}

func TestSiteUseIsCountedForTheirOwnPageLoads(t *testing.T) {
	a := New("heliosian.com", "client", []byte("key"), Login{Title: "Helios Who?"}, everyone, nil, noSessions())
	a.Spoof = &Spoof{Allowed: func(e string) bool { return e == "admin@x" }, Person: func(e string) (Person, bool) { return Person{Email: e}, true }}
	load := func(url, dest, cookie string) string {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Sec-Fetch-Dest", dest)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		rec := httptest.NewRecorder()
		a.Fixed("admin@x", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		for _, c := range rec.Result().Cookies() {
			if c.Name == sitesCookie {
				if c.Domain != "heliosian.com" || !c.Secure {
					t.Errorf("the cookie is %+v", c)
				}
				return c.Value
			}
		}
		return ""
	}
	who := load("https://who.heliosian.com/people", "document", "")
	if !strings.HasSuffix(who, "|who~10|who") {
		t.Fatalf("a visit to Who? was kept as %q", who)
	}
	if strings.Contains(who, "admin@x") {
		t.Error("the cookie names its owner")
	}
	if again := load("https://who.heliosian.com/staff", "document", "sites="+who); again != "" {
		t.Errorf("a second page the same day was counted: %q", again)
	}
	if both := load("https://loop.heliosian.com/", "document", "sites="+who); !strings.HasSuffix(both, "|who~10:loop~10|who:loop") {
		t.Errorf("a second site was kept as %q", both)
	}
	other := siteOwner("someone@x") + who[strings.Index(who, "|"):]
	if mine := load("https://loop.heliosian.com/", "document", "sites="+other); !strings.HasSuffix(mine, "|loop~10|loop") {
		t.Errorf("someone else's visits were carried over: %q", mine)
	}
	for _, skip := range [][3]string{
		{"https://heliosian.com/", "document", ""},
		{"https://who.heliosian.com/api/blob/x", "document", ""},
		{"https://who.heliosian.com/app.js", "script", ""},
		{"https://who.heliosian.com/people", "document", "spoof=" + SpoofToken([]byte("key"), "admin@x", "kid@x", time.Now().Add(time.Hour))},
	} {
		if got := load(skip[0], skip[1], skip[2]); got != "" {
			t.Errorf("%v was counted: %q", skip, got)
		}
	}
}
