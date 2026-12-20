package db

import (
	"cmp"
	"fmt"
	"heliosian/internal/cells"
	"heliosian/internal/store"
	"time"
)

func SchoolYearStart(at time.Time) int {
	year := at.Year()
	if at.Month() < time.July {
		year--
	}
	return year
}

func SchoolYear(date string) string {
	at, err := time.ParseInLocation(time.DateOnly, cells.Day(date), School)
	if err != nil {
		return ""
	}
	year := SchoolYearStart(at)
	return fmt.Sprintf("%d-%d", year, year+1)
}

func Ended(g store.Row, now time.Time) bool {
	last := cells.Day(cmp.Or(g["end"], g["start"]))
	return last != "" && last < now.In(School).Format(time.DateOnly)
}
