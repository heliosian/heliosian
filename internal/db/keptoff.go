package db

import (
	"cmp"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/store"
)

func (m *Model) checkKeptOff(c Change, actor string) error {
	if c.Table != "MEMBER" || c.New["member"] != "yes" || c.Old["member"] == "yes" && c.Old["person"] == c.New["person"] {
		return nil
	}
	actor = cmp.Or(actor, c.New["added_by"])
	person, _ := m.Table("PERSON").Get(c.New["person"])
	for _, thing := range m.placesOf(c.New["group"]) {
		off, cannot := person["id"], "answer or take a place"
		if !m.hostsKeepOff(thing, off) {
			off, cannot = actor, "bring a guest"
			if person["source"] != "guest" || !m.hostsKeepOff(thing, off) {
				continue
			}
		}
		who, they := "You are", "you"
		if off != actor {
			who, they = m.nameOf(off)+" is", "they"
		}
		return access.Forbidden("%s no longer on the guest list for %s, so %s can't %s. Please contact the hosts.", who, thing["name"], they, cannot)
	}
	return nil
}

func (m *Model) placesOf(group string) []store.Row {
	groups := m.Table("GROUP")
	g, _ := groups.Get(group)
	out := []store.Row{g}
	if answered, ok := m.answeredFor(group); ok {
		out = append(out, answered)
	}
	if g["kind"] == "ticket" {
		event, _ := groups.Get(g["parent"])
		out = append(out, event)
	}
	return append(out, groups.Referencing("waitlist", group)...)
}

// Whoever runs an event can put themselves back, so taking themselves off its guest list keeps them from nothing.
func (m *Model) hostsKeepOff(g store.Row, person string) bool {
	row, ok := m.Table("MEMBER").Find(g["id"], person)
	if !ok || row["member"] != "excluded" || g["kind"] != "event" && g["kind"] != "party" {
		return false
	}
	return !m.newRun(Env{Viewer: person, Now: time.Now()}).groupHolds(runsList, g)
}
