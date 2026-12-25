package db

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/store"
)

const birthdayApp = "birthday"

type birthdayTerms struct {
	yearStart        time.Time
	askLead, dueLead int
}

func readBirthdayTerms(settings []store.Row) (birthdayTerms, error) {
	values := map[string]string{}
	for _, row := range settings {
		if row["app"] == birthdayApp {
			values[row["key"]] = row["value"]
		}
	}
	var terms birthdayTerms
	var err error
	if terms.yearStart, err = time.Parse("01-02", values["Year Start"]); err != nil {
		return birthdayTerms{}, fmt.Errorf("Staff Birthdays' Year Start is a month and day like 08-14, not %q", values["Year Start"])
	}
	for key, days := range map[string]*int{"Request Lead Days": &terms.askLead, "Due By Lead Days": &terms.dueLead} {
		if *days, err = strconv.Atoi(values[key]); err != nil {
			return birthdayTerms{}, fmt.Errorf("Staff Birthdays' %s is a whole number, not %q", key, values[key])
		}
	}
	return terms, nil
}

func checkBirthdayTerms(_, config Sheet) error {
	_, err := readBirthdayTerms(config["SETTING"].rows)
	return err
}

func (m *Model) birthdayTerms() birthdayTerms {
	terms, err := readBirthdayTerms(m.Table("SETTING").All())
	if err != nil {
		panic("db: " + err.Error())
	}
	return terms
}

func (m *Model) birthdayRows() []store.Row {
	terms := m.birthdayTerms()
	issues := map[int][]store.Row{}
	for _, g := range m.Shown("GROUP").Referencing("parent", m.Setting(birthdayApp, "Newsletter")) {
		day, ok := dayOf(g["start"])
		if !ok {
			continue
		}
		year := birthdaySchoolYear(day, terms.yearStart)
		issues[year] = append(issues[year], store.Row{"id": g["id"], "start": day.Format(time.DateOnly)})
	}
	for _, list := range issues {
		slices.SortFunc(list, func(a, b store.Row) int { return strings.Compare(a["start"], b["start"]) })
	}
	records := map[string]string{}
	for _, y := range m.Shown("BIRTHDAY_YEAR").All() {
		records[y["person"]+"|"+y["year"]] = y["id"]
	}
	out := []store.Row{}
	for _, p := range m.Shown("PERSON").All() {
		born, ok := dayOf(p["birthday"])
		if !ok || p["source"] == "guest" {
			continue
		}
		for year, list := range issues {
			on := occurrence(year, terms.yearStart, born)
			issue := list[0]
			for _, i := range list {
				if i["start"] < on.Format(time.DateOnly) {
					issue = i
				}
			}
			sent, _ := dayOf(issue["start"])
			y := strconv.Itoa(year)
			out = append(out, store.Row{
				"id": Derive(BirthdayPrefix, p["id"], y), "person": p["id"], "year": y, "day": on.Format(time.DateOnly),
				"newsletter": issue["id"], "ask_by": sent.AddDate(0, 0, -terms.askLead).Format(time.DateOnly),
				"due_by": sent.AddDate(0, 0, -terms.dueLead).Format(time.DateOnly), "record": records[p["id"]+"|"+y],
			})
		}
	}
	return out
}

func dayOf(cell string) (time.Time, bool) {
	if len(cell) < len(time.DateOnly) {
		return time.Time{}, false
	}
	t, err := time.Parse(time.DateOnly, cell[:len(time.DateOnly)])
	return t, err == nil
}

func birthdaySchoolYear(day, start time.Time) int {
	if day.Format("01-02") < start.Format("01-02") {
		return day.Year() - 1
	}
	return day.Year()
}

func occurrence(year int, start, born time.Time) time.Time {
	y := year
	if born.Format("01-02") < start.Format("01-02") {
		y++
	}
	t := time.Date(y, born.Month(), born.Day(), 0, 0, 0, 0, time.UTC)
	if t.Month() != born.Month() {
		t = t.AddDate(0, 0, -1)
	}
	return t
}
