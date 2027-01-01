package auth

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func opened(t *testing.T, u siteUse, start string, days int, sites ...string) siteUse {
	t.Helper()
	at, err := time.Parse(dayLayout, start)
	if err != nil {
		t.Fatal(err)
	}
	for i := range days {
		for _, s := range sites {
			u.open(s, at.AddDate(0, 0, i).Format(dayLayout))
			u = parseSiteUse(u.String(), u.owner)
		}
	}
	return u
}

func TestTheBarFollowsUseOnceAWeek(t *testing.T) {
	fresh := parseSiteUse("", "me")
	if !slices.Equal(fresh.order, siteOrder) {
		t.Fatalf("someone new sees %v", fresh.order)
	}
	first := opened(t, fresh, "2026-10-01", 7, "gather")
	if !slices.Equal(first.order, siteOrder) {
		t.Errorf("the bar moved within the first week: %v", first.order)
	}
	week := opened(t, first, "2026-10-08", 1, "loop")
	if week.order[0] != "gather" || week.order[1] != "who" {
		t.Errorf("a week of Gather made the bar %v", week.order)
	}
	held := opened(t, week, "2026-10-09", 6, "loop", "wiki")
	if !slices.Equal(held.order, week.order) {
		t.Errorf("the bar moved twice in a week: %v", held.order)
	}
	next := opened(t, held, "2026-10-15", 1, "who")
	if want := []string{"loop", "wiki", "gather", "who"}; !slices.Equal(next.order[:4], want) {
		t.Errorf("a week later the bar is %v, want it to start %v", next.order, want)
	}
}

func TestOldVisitsFadeForSomeoneWhoVisitsDaily(t *testing.T) {
	tried := opened(t, parseSiteUse("", "me"), "2026-01-01", 2, "ask")
	year := opened(t, tried, "2026-01-03", 360, "who")
	if year.score["ask"] > 0.01 {
		t.Errorf("two visits a year ago still score %v", year.score["ask"])
	}
	recent := opened(t, year, "2026-12-29", 7, "gather")
	if slices.Index(recent.order, "gather") > slices.Index(recent.order, "ask") {
		t.Errorf("a site left for a year is ahead of one in use: %v", recent.order)
	}
}

func TestASavedHistoryGetsAQuietFirstWeek(t *testing.T) {
	saved := parseSiteUse("me|2026-09-30|2026-09-01|who:when:team:celebrate:loop:wiki:ask:gather:birthday:admin:mcp|gather~90|gather", "me")
	first := opened(t, saved, "2026-10-01", 7, "loop")
	if !slices.Equal(first.order, siteOrder) {
		t.Errorf("a saved history was sorted within its first week: %v", first.order)
	}
	if week := opened(t, first, "2026-10-08", 1, "loop"); week.order[0] != "gather" {
		t.Errorf("a week later the bar is %v", week.order)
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
