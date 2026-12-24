package db

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

type extQuestion struct {
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	Kind      string   `json:"kind"`
	Choices   []string `json:"choices"`
	Asked     string   `json:"asked"`
	Required  bool     `json:"required"`
	GoingOnly bool     `json:"goingOnly"`
}

type extReply struct {
	Question string `json:"question"`
	Person   string `json:"person,omitempty"`
	Family   string `json:"family,omitempty"`
	Value    string `json:"value"`
}

type extFamily struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (m *Model) isKid(person string) bool {
	if m.students()[person] {
		return true
	}
	p, ok := m.Table("PERSON").Get(person)
	return ok && p["child"] == "Yes"
}

func (m *Model) questionsOf(g store.Row) []store.Row {
	rows := slices.Clone(m.Table("QUESTION").Referencing("group", g["id"]))
	slices.SortFunc(rows, store.ByOrder)
	return rows
}

func (m *Model) familyOf(person string) (store.Row, bool) {
	families := m.familiesOf(person)
	if len(families) == 0 {
		return nil, false
	}
	return m.Table("GROUP").Get(families[0])
}

func (m *Model) answersFor(g store.Row, person string) []string {
	return append(m.householdOnList(g, person), m.broughtGuests(g, person)...)
}

func (m *Model) questionViews(g store.Row) []extQuestion {
	questions := []extQuestion{}
	for _, q := range m.questionsOf(g) {
		choices := []string{}
		for _, c := range strings.Split(q["choices"], "\n") {
			if c = strings.TrimSpace(c); c != "" {
				choices = append(choices, c)
			}
		}
		questions = append(questions, extQuestion{ID: q["id"], Text: q["text"], Kind: q["kind"], Choices: choices, Asked: q["asked"], Required: q["required"] == "Yes", GoingOnly: q["going_only"] == "Yes"})
	}
	return questions
}

func (m *Model) extQuestions(g store.Row, person string) ([]extQuestion, []extReply, *extFamily) {
	questions := m.questionViews(g)
	replies := []extReply{}
	party := m.answersFor(g, person)
	family, hasFamily := m.familyOf(person)
	for _, q := range questions {
		for _, a := range m.Table("ANSWER").Referencing("question", q.ID) {
			if slices.Contains(party, a["person"]) || (hasFamily && a["family"] == family["id"]) {
				replies = append(replies, extReply{Question: q.ID, Person: a["person"], Family: a["family"], Value: a["value"]})
			}
		}
	}
	if !hasFamily {
		return questions, replies, nil
	}
	return questions, replies, &extFamily{ID: family["id"], Name: family["name"]}
}

func (m *Model) replyEdits(question, person, family, value, by, at string) []Edit {
	cells := map[string]any{"value": value, "added": at, "added_by": by}
	for _, a := range m.Table("ANSWER").Referencing("question", question) {
		if a["person"] != person || a["family"] != family {
			continue
		}
		if value == "" {
			return []Edit{{Delete: a["id"]}}
		}
		return []Edit{{Set: a["id"], Cells: cells}}
	}
	if value == "" {
		return nil
	}
	cells["question"], cells["person"], cells["family"] = question, person, family
	return []Edit{{Insert: "ANSWER", Row: cells}}
}

func (iv *Invitations) extReply(r *http.Request, ask extReply) (serve.None, error) {
	none := serve.None{}
	c, err := iv.extAnswering(r)
	if err != nil {
		return none, err
	}
	q, ok := c.m.Table("QUESTION").Get(ask.Question)
	if !ok || q["group"] != c.group["id"] {
		return none, access.Missing("that question is not on this invitation")
	}
	switch {
	case q["asked"] == "household":
		family, ok := c.m.familyOf(c.person)
		if ask.Person != "" || !ok || ask.Family != family["id"] {
			return none, access.Forbidden("a question for the family is answered once, for your own family")
		}
	case ask.Family != "" || !slices.Contains(c.m.answersFor(c.group, c.person), ask.Person):
		return none, access.Forbidden("you answer for yourself, your family and your guests")
	}
	edits := c.m.replyEdits(q["id"], ask.Person, ask.Family, ask.Value, c.person, stamp(time.Now()))
	if len(edits) == 0 {
		return none, nil
	}
	if _, err := iv.write(r.Context(), c.actor(), edits); err != nil {
		return none, err
	}
	slog.InfoContext(r.Context(), "invitations: question answered from outside", "person", c.person, "question", q["id"])
	return none, nil
}
