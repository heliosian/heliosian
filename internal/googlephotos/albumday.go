package googlephotos

import (
	"context"
	"html"
	"regexp"
	"strings"
	"time"
)

var (
	previewTitle = regexp.MustCompile(`<meta property="og:title" content="([^"]*)"`)
	lastDay      = regexp.MustCompile(`(?:([A-Z][a-z]{2}) \d{1,2}[\s\p{Z}]*–[\s\p{Z}]*)?(?:([A-Z][a-z]{2}) )?(\d{1,2})(?:, (\d{4}))?\s*📸?\s*$`)
)

func AlbumDay(ctx context.Context, address string, today time.Time) (string, error) {
	if !SharedAlbum(address) {
		return "", ErrNoAlbum
	}
	page, err := fetched(ctx, albumClient, address, albumPageMax)
	if err != nil {
		return "", err
	}
	named := previewTitle.FindSubmatch(page)
	if named == nil {
		return "", ErrNoAlbum
	}
	return dayIn(html.UnescapeString(string(named[1])), today), nil
}

func dayIn(title string, today time.Time) string {
	at := strings.LastIndex(title, " · ")
	if at < 0 {
		return ""
	}
	said := lastDay.FindStringSubmatch(title[at:])
	if said == nil {
		return ""
	}
	month, year := said[2], said[4]
	if month == "" {
		month = said[1]
	}
	if year == "" {
		year = today.Format("2006")
	}
	day, err := time.Parse("Jan 2 2006", month+" "+said[3]+" "+year)
	if err != nil {
		return ""
	}
	if said[4] == "" && day.Format(time.DateOnly) > today.Format(time.DateOnly) {
		day = day.AddDate(-1, 0, 0)
	}
	return day.Format(time.DateOnly)
}
