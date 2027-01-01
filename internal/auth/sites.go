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
	owner    string
	day      string
	arranged string
	order    []string
	score    map[string]float64
	counted  []string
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
	u.day = fields[1]
	if day, ok := strings.CutPrefix(fields[2], "w"); ok {
		u.arranged = day
	}
	order := []string{}
	for _, key := range append(strings.Split(fields[3], ":"), siteOrder...) {
		if slices.Contains(siteOrder, key) && !slices.Contains(order, key) {
			order = append(order, key)
		}
	}
	u.order = order
	for _, part := range strings.Split(fields[4], ":") {
		key, tenths, _ := strings.Cut(part, "~")
		if n, err := strconv.ParseFloat(tenths, 64); err == nil && n > 0 && slices.Contains(siteOrder, key) {
			u.score[key] = n / 10
		}
	}
	u.counted = strings.Split(fields[5], ":")
	return u
}

func (u siteUse) String() string {
	scores := []string{}
	for _, key := range siteOrder {
		if n := u.score[key] * 10; n > 0 {
			scores = append(scores, key+"~"+strconv.FormatFloat(n, 'f', -1, 64))
		}
	}
	return strings.Join([]string{u.owner, u.day, "w" + u.arranged, strings.Join(u.order, ":"), strings.Join(scores, ":"), strings.Join(u.counted, ":")}, "|")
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
		if u.arranged != "" && daysApart(u.arranged, day) >= sitesSettled {
			u.arrange()
			u.arranged = day
		}
	}
	if u.arranged == "" {
		u.arranged = day
	}
	u.counted = append(u.counted, site)
	u.score[site]++
	return true
}

func (u *siteUse) arrange() {
	slices.SortStableFunc(u.order, func(a, b string) int { return cmp.Compare(u.score[b], u.score[a]) })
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
