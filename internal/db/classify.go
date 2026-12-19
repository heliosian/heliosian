package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"slices"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"heliosian/internal/access"
	"heliosian/internal/blob"
	"heliosian/internal/claude"
	"heliosian/internal/store"
)

const (
	classifyActor   = "classify"
	classifyLimit   = 24 << 10
	classifyBackoff = 30 * time.Second
)

const ClassifyRevision = "2026-10-18.5"

var errAskAgain = errors.New("asking again may answer")

const classifySystem = `You read one email the Helios School community received - the school's newsletter, a notice from the school's mailer, a message to all the families or to one class - and say whom it was written to.

The school's classrooms and grades are listed with the email, and so are the classrooms its sender teaches, when they teach any. A classroom holds two grades (Condors are 5th and 6th graders), so say each as the email does. If the email is written to the families or students of particular classrooms - its greeting ("Hi Condor Families"), its sign-off, or what it is about (one class's play, trip or homework) says so - list those classrooms. If it is written to particular grades - "Dear Parents of 2nd, 4th, 6th, and 8th graders", "for our 8th graders" - list those grades, and not the classrooms that hold them. List both only when it names both ("6th graders in Condors"). The middle school is grades 5 through 8, so an email to the middle school or its families is written to Grade 5, Grade 6, Grade 7 and Grade 8. The lower school is kindergarten through grade 4, so an email to the lower school or its families is written to Kindergarten, Grade 1, Grade 2, Grade 3 and Grade 4. The Yellowstone trip is for 7th and 8th graders, so an email about it is written to Grade 7 and Grade 8. Camp Augusta is the middle school's camping trip, so an email about it is written to Grade 5, Grade 6, Grade 7 and Grade 8. Use the names given. When the email is about a classroom the sender teaches, use that classroom even if the greeting is generic. The sender's classroom assignment alone does not identify the audience of an email about a separate class or program.

Say schoolwide and list neither only when the email itself indicates an audience across the whole school, such as a school newsletter covering both the lower and middle school. A generic greeting alone does not establish a schoolwide audience. When the audience is unclear, when it is an individual or household (for example a personalized tuition or overdue library notice), or when it is a course, team or program whose membership cannot be expressed by the listed classrooms or grades, say neither schoolwide nor nobody and leave both lists empty. A Level 1 Math update addressed to math families is for that math class; the number is a course level, and the teacher's homeroom does not establish the roster. An email to one lit circle or a similarly small subgroup within a classroom is written to none of the listed groups: say nobody and leave both lists empty.`

var classifySchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"classrooms": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "the classrooms it was written to, by the names given; none for the whole school, for grades alone, or when unclear"},
		"grades":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "the grades it was written to, by the names given; none unless the email identifies grades"},
		"schoolwide": map[string]any{"type": "boolean", "description": "true only when the email itself indicates an audience across the whole school"},
		"nobody":     map[string]any{"type": "boolean", "description": "true when it is written to a small subgroup within a classroom, such as one lit circle"},
	},
	"required":             []string{"classrooms", "grades", "schoolwide", "nobody"},
	"additionalProperties": false,
}

type audience struct {
	Classrooms []string `json:"classrooms"`
	Grades     []string `json:"grades"`
	Schoolwide bool     `json:"schoolwide"`
	Nobody     bool     `json:"nobody"`
}

type Classifier struct {
	s       *Store
	bucket  *blob.Bucket
	client  anthropic.Client
	skipped map[string]bool
	in      *inbox
}

func StartClassifier(s *Store, bucket *blob.Bucket, anthropicKey string) *Classifier {
	c := &Classifier{s: s, bucket: bucket, client: anthropic.NewClient(option.WithAPIKey(anthropicKey)), skipped: map[string]bool{}, in: s.Model().services.inbox(classifyInbox)}
	go c.run()
	c.in.wake.poke()
	return c
}

func (c *Classifier) run() {
	for range c.in.wake {
		c.in.take()
		again := false
		for _, id := range c.pending() {
			start := time.Now()
			outcome, err := c.classify(id)
			if errors.Is(err, errAskAgain) {
				slog.Error("classify, to be asked again", "document", id, "error", err)
				time.Sleep(classifyBackoff)
				again = true
				continue
			}
			if err != nil {
				c.skipped[id] = true
				slog.Error("classify", "document", id, "error", err)
				continue
			}
			if outcome == "" {
				continue
			}
			slog.Info("classify: done", "document", id, "sent_to", outcome, "took", time.Since(start).Round(time.Millisecond))
		}
		if !again {
			continue
		}
		c.in.wake.poke()
	}
}

func (c *Classifier) pending() []string {
	rows := []store.Row{}
	for _, row := range c.s.Model().Table("DOCUMENT").All() {
		if classifiable(row) && !c.skipped[row["id"]] {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b store.Row) int { return strings.Compare(b["published"], a["published"]) })
	out := []string{}
	for _, row := range rows {
		out = append(out, row["id"])
	}
	return out
}

func classifiable(row store.Row) bool {
	return row["parent"] == "" && row["kind"] == "mail" && row["message"] == "" && row["classified"] < ClassifyRevision
}

func (m *Model) bodyMarkdown(root store.Row) (string, bool) {
	if root["extracted"] == "" {
		return "", false
	}
	docs, contents := m.Table("DOCUMENT"), m.Table("CONTENT")
	parts := docs.Referencing("parent", root["id"])
	slices.SortFunc(parts, func(a, b store.Row) int { return store.CompareKeys(a["order"], b["order"]) })
	bodies := map[string]string{}
	for _, part := range parts {
		content, _ := contents.Get(part["content"])
		kind := baseType(content["mime"])
		if kind != "text/html" && kind != "text/plain" {
			continue
		}
		if part["extracted"] == "" {
			return "", false
		}
		if _, seen := bodies[kind]; seen {
			continue
		}
		for _, extract := range docs.Referencing("parent", part["id"]) {
			if extract["relation"] == "extract" {
				bodies[kind] = extract["content"]
			}
		}
	}
	if id, ok := bodies["text/html"]; ok {
		return id, true
	}
	return bodies["text/plain"], true
}

func (c *Classifier) classify(id string) (string, error) {
	ctx := context.Background()
	m := c.s.Model()
	root, ok := m.Table("DOCUMENT").Get(id)
	if !ok {
		return "", nil
	}
	content, ok := m.Table("CONTENT").Get(root["content"])
	if !ok {
		return "", fmt.Errorf("its content %s is missing", root["content"])
	}
	raw, _, err := c.bucket.Get(ctx, content["blob"])
	if err != nil {
		return "", err
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	if listName(msg.Header.Get("List-Id")) != "" {
		return "through a list", c.file(id, nil)
	}
	body, ready := m.bodyMarkdown(root)
	if !ready {
		return "", nil
	}
	markdown := ""
	if body != "" {
		b, _ := m.Table("CONTENT").Get(body)
		text, _, err := c.bucket.Get(ctx, b["blob"])
		if err != nil {
			return "", err
		}
		markdown = string(text)
		if len(markdown) > classifyLimit {
			markdown = markdown[:classifyLimit]
		}
	}
	classrooms, grades := m.groupNames("classroom"), m.groupNames("grade")
	prompt := fmt.Sprintf("The school's classrooms: %s\nThe school's grades: %s\nThe classrooms its sender teaches: %s\n\nSubject: %s\nFrom: %s\nSent: %s\n\n%s",
		strings.Join(classrooms, ", "), strings.Join(grades, ", "), strings.Join(m.teaches(root["author"]), ", "),
		root["name"], msg.Header.Get("From"), root["published"], markdown)
	var out audience
	if _, err := claude.JSON(ctx, c.client, anthropic.MessageNewParams{
		Model:        claude.ClassifyModel,
		MaxTokens:    4000,
		System:       []anthropic.TextBlockParam{{Text: classifySystem}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt))},
		OutputConfig: anthropic.OutputConfigParam{Effort: claude.ClassifyEffort, Format: anthropic.JSONOutputFormatParam{Schema: classifySchema}},
	}, &out); err != nil {
		if errors.Is(err, claude.ErrFinal) {
			return "", err
		}
		return "", fmt.Errorf("%w: %w", errAskAgain, err)
	}
	if out.Nobody {
		return "nobody: deleted", c.discard(id)
	}
	schoolwide := out.Schoolwide && len(out.Classrooms) == 0 && len(out.Grades) == 0
	sentTo, err := m.audienceGroups(known(out.Classrooms, classrooms), known(out.Grades, grades), schoolwide)
	if err != nil {
		return "", err
	}
	if len(sentTo) == 0 {
		return "unresolved audience", c.file(id, sentTo)
	}
	return strings.Join(sentTo, " "), c.file(id, sentTo)
}

// A nil sentTo is mail that came through a list: its groups are the list's, so only its revision is written.
func (c *Classifier) file(id string, sentTo []string) error {
	_, err := c.s.Transact(context.Background(), access.System(classifyActor), func(tx *store.Tx[Model]) error {
		m := c.s.In(tx)
		row, ok := m.Table("DOCUMENT").Get(id)
		if !ok || !classifiable(row) {
			return nil
		}
		w := &pendingWrites{}
		w.add(Edit{Set: id, Cells: map[string]any{"classified": ClassifyRevision}})
		if sentTo != nil {
			held := []string{}
			for _, link := range m.Table("DOCUMENT_GROUP").Referencing("document", id) {
				if link["relation"] != "sent_to" {
					continue
				}
				held = append(held, link["group"])
				if !slices.Contains(sentTo, link["group"]) {
					w.add(Edit{Delete: link["id"]})
				}
			}
			for _, group := range sentTo {
				if !slices.Contains(held, group) {
					w.add(Edit{Insert: "DOCUMENT_GROUP", Row: map[string]any{"document": id, "group": group, "relation": "sent_to"}})
				}
			}
		}
		_, err := stageEdits(c.s, tx, Env{System: classifyActor}, w.edits, classifyActor, true)
		return err
	})
	return err
}

func (c *Classifier) discard(id string) error {
	_, err := c.s.Transact(context.Background(), access.System(classifyActor), func(tx *store.Tx[Model]) error {
		docs := c.s.In(tx).Table("DOCUMENT")
		order := []string{}
		var walk func(string)
		walk = func(node string) {
			for _, child := range docs.Referencing("parent", node) {
				walk(child["id"])
			}
			order = append(order, node)
		}
		walk(id)
		w := &pendingWrites{}
		for _, node := range order {
			w.add(Edit{Delete: node})
		}
		_, err := stageEdits(c.s, tx, Env{System: classifyActor}, w.edits, classifyActor, true)
		return err
	})
	return err
}

func known(named, school []string) []string {
	out := []string{}
	for _, n := range named {
		for _, s := range school {
			if strings.EqualFold(strings.TrimSpace(n), s) && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func (m *Model) groupNames(kind string) []string {
	out := []string{}
	for _, g := range m.Table("GROUP").All() {
		if g["kind"] == kind {
			out = append(out, g["name"])
		}
	}
	slices.Sort(out)
	return out
}

func (m *Model) teaches(person string) []string {
	if person == "" {
		return nil
	}
	groups := m.Table("GROUP")
	out := []string{}
	p, ok := m.Table("PERSON").Get(person)
	if !ok || p["deactivated"] != "" {
		return nil
	}
	for _, column := range []string{"classroom", "crew"} {
		g, _ := groups.Get(p[column])
		if g["kind"] == "crew" {
			g, _ = groups.Get(g["parent"])
		}
		if g["kind"] == "classroom" && !slices.Contains(out, g["name"]) {
			out = append(out, g["name"])
		}
	}
	return out
}

func (m *Model) audienceGroups(classrooms, grades []string, schoolwide bool) ([]string, error) {
	slugs := []string{}
	for _, name := range classrooms {
		slugs = append(slugs, strings.ToLower(name)+"-parents")
	}
	if len(slugs) == 0 {
		for _, g := range m.Table("GROUP").All() {
			if g["kind"] == "grade" && slices.Contains(grades, g["name"]) {
				slugs = append(slugs, g["slug"]+"-parents")
			}
		}
	}
	if schoolwide {
		slugs = []string{"everyone"}
	}
	if len(slugs) == 0 {
		return []string{}, nil
	}
	return m.groupsWhere(func(g map[string]string) bool { return g["kind"] == "group" && slices.Contains(slugs, g["slug"]) }, len(slugs), strings.Join(slugs, ", "))
}
