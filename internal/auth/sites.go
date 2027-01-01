package auth

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/hosts"
)

const (
	sitesCookie  = "sites"
	sitesLength  = 400 * 24 * time.Hour
	sitesTop     = 6
	sitesHalf    = 30
	sitesSettled = 7
	dayLayout    = "2006-01-02"
)

var siteOrder = []string{"who", "when", "team", "celebrate", "loop", "wiki", "ask", "gather", "birthday", "admin", "mcp"}

var schoolZone = func() *time.Location {
	l, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		panic("auth: school time zone: " + err.Error())
	}
	return l
}()

type siteUse struct {
	owner   string
	day     string
	moved   string
	order   []string
	score   map[string]float64
	counted []string
}

func siteOwner(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(email)))
	return hex.EncodeToString(sum[:6])
}

func parseSiteUse(value, owner string) siteUse {
	u := siteUse{owner: owner, order: slices.Clone(siteOrder), score: map[string]float64{}}
	fields := strings.Split(value, "|")
	if len(fields) != 6 || fields[0] != owner {
		return u
	}
	if _, err := time.Parse(dayLayout, fields[1]); err != nil {
		return u
	}
	u.day, u.moved = fields[1], fields[2]
	order := []string{}
	for _, key := range append(strings.Split(fields[3], ":"), siteOrder...) {
		if slices.Contains(siteOrder, key) && !slices.Contains(order, key) {
			order = append(order, key)
		}
	}
	u.order = order
	for _, part := range strings.Split(fields[4], ":") {
		key, tenths, _ := strings.Cut(part, "~")
		if n, err := strconv.Atoi(tenths); err == nil && n > 0 && slices.Contains(siteOrder, key) {
			u.score[key] = float64(n) / 10
		}
	}
	u.counted = strings.Split(fields[5], ":")
	return u
}

func (u siteUse) String() string {
	scores := []string{}
	for _, key := range siteOrder {
		if n := int(math.Round(u.score[key] * 10)); n > 0 {
			scores = append(scores, key+"~"+strconv.Itoa(n))
		}
	}
	return strings.Join([]string{u.owner, u.day, u.moved, strings.Join(u.order, ":"), strings.Join(scores, ":"), strings.Join(u.counted, ":")}, "|")
}

func daysApart(from, to string) int {
	a, errA := time.Parse(dayLayout, from)
	b, errB := time.Parse(dayLayout, to)
	if errA != nil || errB != nil {
		return math.MaxInt32
	}
	return int(b.Sub(a).Hours() / 24)
}

func (u *siteUse) open(site, day string) bool {
	if u.day == day && slices.Contains(u.counted, site) {
		return false
	}
	if u.day != day {
		if u.day != "" {
			fade := math.Pow(0.5, float64(max(0, daysApart(u.day, day)))/sitesHalf)
			for key := range u.score {
				u.score[key] *= fade
			}
		}
		u.day, u.counted = day, nil
	}
	u.counted = append(u.counted, site)
	u.score[site]++
	u.arrange()
	return true
}

// A site outside the bar takes the least used one's place only when used clearly more, at most
// once a week; a place nobody uses goes to any site opened on two days.
func (u *siteUse) arrange() {
	rest := u.order[sitesTop:]
	slices.SortStableFunc(rest, func(a, b string) int { return cmp.Compare(u.score[b], u.score[a]) })
	weakest := 0
	for i, key := range u.order[:sitesTop] {
		if u.score[key] <= u.score[u.order[weakest]] {
			weakest = i
		}
	}
	low, best := u.score[u.order[weakest]], u.score[rest[0]]
	if low < 0.5 {
		if best < 1.5 {
			return
		}
	} else if best < max(low*1.5, low+3) || (u.moved != "" && daysApart(u.moved, u.day) < sitesSettled) {
		return
	}
	u.order[weakest], rest[0] = rest[0], u.order[weakest]
	u.moved = u.day
}

func (a *Auth) countSite(w http.ResponseWriter, r *http.Request, id identity) {
	dest := r.Header.Get("Sec-Fetch-Dest")
	if id.effective != id.real || r.Method != http.MethodGet || fetched(r.URL.Path) || (dest != "" && dest != "document") || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return
	}
	host, _, _ := strings.Cut(r.Host, ":")
	site, ok := hosts.AppOf(a.domain, host)
	if !ok || !slices.Contains(siteOrder, site) {
		return
	}
	value := ""
	if cookie, err := r.Cookie(sitesCookie); err == nil {
		value = cookie.Value
	}
	use := parseSiteUse(value, siteOwner(id.real))
	if !use.open(site, time.Now().In(schoolZone).Format(dayLayout)) {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: sitesCookie, Value: use.String(), Path: "/", Domain: a.cookieDomain(r.Host),
		Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: int(sitesLength.Seconds()),
	})
}
