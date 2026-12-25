package db

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/cells"
	"heliosian/internal/serve"
	"heliosian/internal/store"
	"heliosian/internal/trace"
)

type Edit struct {
	Insert   string         `json:"insert,omitempty"`
	As       string         `json:"as,omitempty"`
	Row      map[string]any `json:"row,omitempty"`
	Set      string         `json:"set,omitempty"`
	Cells    map[string]any `json:"cells,omitempty"`
	Delete   string         `json:"delete,omitempty"`
	server   bool
	viewer   string
	shown    bool
	id       string
	uploaded string
	at       time.Time
	ownAdded bool
}

type Batch struct {
	Batch []Edit `json:"batch"`
}

func (m *Model) ReadBatch(env Env, raw []byte) (Batch, error) {
	if !m.superAdmin(env.Viewer) {
		if err := serve.Fits(raw); err != nil {
			return Batch{}, err
		}
	}
	return parseBatch(raw)
}

func parseBatch(raw []byte) (Batch, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	var b Batch
	if err := d.Decode(&b); err != nil {
		return Batch{}, fmt.Errorf("the batch is not JSON of the batch's shape: %v", err)
	}
	if len(b.Batch) == 0 {
		return Batch{}, fmt.Errorf("the batch is empty")
	}
	return b, nil
}

func cellText(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case json.Number:
		return x.String(), nil
	case bool:
		return cells.YesNoCell(x), nil
	case nil:
		return "", nil
	}
	return "", fmt.Errorf("%v is not text, a number or true or false", v)
}

func cellsOf(t *Table, values map[string]any, where string, names map[string]string) (store.Row, error) {
	out := store.Row{}
	for column, v := range values {
		c, ok := t.Column(column)
		if !ok {
			return nil, access.Invalid("%s: no column %s on %s", where, column, t.Name)
		}
		if c.Generated {
			return nil, access.Invalid("%s: %s.%s is generated and can't be written", where, t.Name, column)
		}
		if c.Kind == ID {
			return nil, access.Invalid("%s: %s.%s is minted by the server and can't be written", where, t.Name, column)
		}
		text, err := cellText(v)
		if err != nil {
			return nil, access.Invalid("%s: %s: %v", where, column, err)
		}
		// A load reads every cell trimmed, so one kept as it was typed would change at the next refresh.
		text = strings.TrimSpace(text)
		if c.Kind == Ref {
			if text, err = resolve(text, names); err != nil {
				return nil, access.Invalid("%s: %s: %v", where, column, err)
			}
		}
		out[column] = text
	}
	return out, nil
}

func resolve(text string, names map[string]string) (string, error) {
	name, ok := strings.CutPrefix(text, "@")
	if !ok {
		return text, nil
	}
	id, ok := names[name]
	if !ok {
		return "", fmt.Errorf("@%s names no earlier insert in the batch", name)
	}
	return id, nil
}

const batchEdits = 2000

func Write(ctx context.Context, s *Store, actor access.Actor, env Env, b Batch) ([]string, error) {
	done, err := commitEdits(ctx, s, actor, env, "batch", func(_ *Model, w *pendingWrites) error {
		w.edits = b.Batch
		return nil
	})
	return done.ids, err
}

type committed struct {
	ids   []string
	named map[string]string
}

func (c committed) id(ref string) string {
	if name, ok := strings.CutPrefix(ref, "@"); ok {
		return c.named[name]
	}
	return ref
}

func serverEnv(system string, now time.Time) Env {
	return Env{System: system, Whole: true, Now: now}
}

func serverWrite(ctx context.Context, s *Store, system string, edits []Edit) (committed, error) {
	return serverBuild(ctx, s, system, func(_ *Model, w *pendingWrites) error {
		w.edits = edits
		return nil
	})
}

func serverBuild(ctx context.Context, s *Store, system string, build func(*Model, *pendingWrites) error) (committed, error) {
	return serverBuildFor(ctx, s, access.System(system), system, build)
}

func serverBuildFor(ctx context.Context, s *Store, actor access.Actor, system string, build func(*Model, *pendingWrites) error) (committed, error) {
	return commitEdits(ctx, s, actor, serverEnv(system, time.Now()), system, build)
}

func commitEdits(ctx context.Context, s *Store, actor access.Actor, env Env, label string, build func(*Model, *pendingWrites) error) (committed, error) {
	span := trace.From(ctx)
	waiting := span.Start("lock")
	var done committed
	var committing *trace.Span
	_, err := s.Transact(ctx, actor, func(tx *store.Tx[Model]) error {
		waiting.End()
		defer func() { committing = span.Start("commit") }()
		w := &pendingWrites{}
		if err := build(s.In(tx), w); err != nil {
			return err
		}
		var err error
		done, err = stageEdits(s, tx, env, w.edits, label)
		return err
	})
	committing.End()
	if err != nil {
		return committed{}, err
	}
	return done, nil
}

type pendingWrites struct {
	edits    []Edit
	contents map[[2]string]string
}

func (w *pendingWrites) add(e Edit) string {
	if e.Insert != "" && e.As == "" {
		e.As = fmt.Sprintf("w%d", len(w.edits))
	}
	w.edits = append(w.edits, e)
	switch {
	case e.Insert != "":
		return "@" + e.As
	case e.Set != "":
		return e.Set
	}
	return e.Delete
}

func (w *pendingWrites) server(e Edit) string {
	e.server = true
	return w.add(e)
}

func (w *pendingWrites) content(m *Model, b madeBytes) (string, error) {
	if w.contents == nil {
		w.contents = map[[2]string]string{}
	}
	key := [2]string{b.hash, b.mime}
	if id, ok := w.contents[key]; ok {
		return id, nil
	}
	if row, ok := m.Table("CONTENT").Find(b.hash, b.mime); ok {
		w.contents[key] = row["id"]
		return row["id"], nil
	}
	if !b.written {
		return "", fmt.Errorf("the content row for %s was swept while its bytes were being stored again; try again", b.hash)
	}
	id := w.server(b.insert())
	w.contents[key] = id
	return id, nil
}

func stageEdits(s *Store, tx *store.Tx[Model], env Env, edits []Edit, label string) (committed, error) {
	if by := tx.Actor(); len(edits) > batchEdits && !by.Background && !s.In(tx).SuperAdmin(by.Email) {
		return committed{}, access.Invalid("a request makes at most %d edits, not %d; do it in parts", batchEdits, len(edits))
	}
	whole := s.In(tx).whole(env)
	span := trace.From(tx.Context())
	authorizing, staging, firing, checking := span.Tally("authorize"), span.Tally("stage"), span.Tally("fire"), span.Tally("check")
	var authorized time.Duration
	done := committed{ids: []string{}, named: map[string]string{}}
	createdPeople := map[string]bool{}
	for i, w := range edits {
		where := fmt.Sprintf("%s[%d]", label, i)
		if w.As != "" {
			if w.Insert == "" || strings.HasPrefix(w.As, "@") {
				return committed{}, access.Invalid("%s: as names an insert's row, without the @", where)
			}
			if _, dup := done.named[w.As]; dup {
				return committed{}, access.Invalid("%s: the batch names two rows %s", where, w.As)
			}
		}
		before, err := s.Built(tx)
		if err != nil {
			return committed{}, err
		}
		authEnv, reach := env, whole && !w.shown
		if w.viewer != "" {
			authEnv.System, authEnv.Viewer = "", w.viewer
			reach = before.whole(authEnv)
		}
		allowed := func(m *Model, c Change) error {
			start := time.Now()
			err := m.Authorize(authEnv, c)
			if err == nil && c.Table == "PERSON_EMAIL" && c.Old == nil && authEnv.System == "" && !m.superAdmin(authEnv.Viewer) && !createdPeople[c.New["person"]] {
				err = access.Forbidden("a guest's address must be assigned in the batch that creates the guest")
			}
			authorized += time.Since(start)
			authorizing.Add(time.Since(start))
			return err
		}
		if w.server {
			allowed = unchecked
		}
		if !w.server && env.System == "" && env.Mode != "import" {
			w.at, w.ownAdded = env.Now, before.superAdmin(env.Viewer)
		}
		authorized = 0
		start := time.Now()
		id, c, err := stageWrite(s, tx, w, where, done.named, reach, allowed)
		staging.Add(time.Since(start) - authorized)
		if err != nil {
			return committed{}, err
		}
		if w.As != "" {
			done.named[w.As] = id
		}
		if c.Table == "PERSON" && c.Old == nil {
			createdPeople[id] = true
		}
		start = time.Now()
		err = fire(s, tx, c, env, where)
		firing.Add(time.Since(start))
		if err != nil {
			return committed{}, err
		}
		start = time.Now()
		after, err := s.Built(tx)
		if err != nil {
			return committed{}, err
		}
		if authEnv.System == "" {
			if err := after.checkMemberships(before, c, authEnv.Viewer); err != nil {
				return committed{}, err
			}
		}
		if err := after.checkKeptOff(c, authEnv.Viewer); err != nil {
			return committed{}, err
		}
		err = checkModel(tx.Context(), before, after)
		if err == nil {
			err = after.checkSeatRSVPChange(c)
		}
		checking.Add(time.Since(start))
		if err != nil {
			return committed{}, access.Invalid("%s: %v", where, err)
		}
		done.ids = append(done.ids, id)
	}
	if err := keepWikiVersions(s, tx, env); err != nil {
		return committed{}, err
	}
	return done, nil
}

func stageWrite(s *Store, tx *store.Tx[Model], w Edit, where string, names map[string]string, whole bool, authorize func(*Model, Change) error) (string, Change, error) {
	m, err := s.Built(tx)
	if err != nil {
		return "", Change{}, err
	}
	uploaded, err := resolve(w.uploaded, names)
	if err != nil {
		return "", Change{}, err
	}
	switch {
	case w.Insert != "" && w.Set == "" && w.Delete == "" && w.Cells == nil:
		t, ok := Lookup(w.Insert)
		if !ok || t.Generated {
			return "", Change{}, access.Invalid("%s: no table %s to insert into", where, w.Insert)
		}
		row, err := cellsOf(t, w.Row, where, names)
		if err != nil {
			return "", Change{}, err
		}
		for _, c := range t.Columns {
			if c.Kind == ID && c.Required {
				row[c.Name] = w.id
				if row[c.Name] == "" {
					row[c.Name] = Mint(c.Prefix, m.Has)
				}
			}
			if c.Default != "" && strings.TrimSpace(row[c.Name]) == "" {
				row[c.Name] = c.Default
			}
		}
		stampAdded(t, row, w)
		var past store.Row
		if t.Name == "ALIAS" && row["hidden"] != "Yes" {
			if old, ok := m.Table("ALIAS").Find(row["alias"]); ok && old["hidden"] == "Yes" && old["target"] == row["target"] {
				past = old
				row["id"], row["hidden"] = old["id"], ""
			}
		}
		requested := row
		var membership store.Row
		if t.Name == "MEMBER" && row["member"] == "yes" {
			if old, ok := m.Table("MEMBER").Find(row["group"], row["person"]); ok {
				g, _ := m.Table("GROUP").Get(row["group"])
				if old["member"] == "" || (g["kind"] == "event" || g["kind"] == "party") && (old["member"] == "cancelled" || old["member"] == "excluded") {
					membership = old
					joined := maps.Clone(old)
					maps.Copy(joined, row)
					joined["id"], joined["opened"] = old["id"], old["opened"]
					row = joined
				}
			}
		}
		id := row["id"]
		if err := t.Check(row); err != nil {
			return "", Change{}, access.Invalid("%s: %v", where, err)
		}
		if err := m.referencesExist(t, row, where, whole); err != nil {
			return "", Change{}, err
		}
		c := Change{Table: t.Name, New: row, uploaded: uploaded}
		if t.Name == "MEMBER" && row["opened"] != "" && row["member"] == "" && row["invited"] == "" {
			if old, ok := m.Table("MEMBER").Find(row["group"], row["person"]); ok {
				if err := authorize(m, c); err != nil {
					return "", Change{}, err
				}
				updated := maps.Clone(old)
				if updated["opened"] == "" {
					updated["opened"] = row["opened"]
				}
				c.Old, c.New = old, updated
				return old["id"], c, s.Stage(tx, t.Sheet, store.Update(t.Name, old["id"], updated))
			}
		}
		request := c
		request.New = requested
		if err := authorize(m, request); err != nil {
			return "", Change{}, err
		}
		if membership != nil {
			if membership["member"] == "excluded" {
				restored := maps.Clone(membership)
				restored["member"] = "yes"
				if err := authorize(m, Change{Table: t.Name, Old: membership, New: restored}); err != nil {
					return "", Change{}, err
				}
			}
			c.Old = membership
			return id, c, s.Stage(tx, t.Sheet, store.Update(t.Name, id, row))
		}
		if past != nil {
			c.Old = past
			return id, c, s.Stage(tx, t.Sheet, store.Update(t.Name, id, row))
		}
		return id, c, s.Stage(tx, t.Sheet, store.Insert(t.Name, row))
	case w.Set != "" && w.Insert == "" && w.Delete == "" && w.Row == nil:
		target, err := resolve(w.Set, names)
		if err != nil {
			return "", Change{}, access.Invalid("%s: %v", where, err)
		}
		t, old, err := m.existing(target, where, whole)
		if err != nil {
			return "", Change{}, err
		}
		set, err := cellsOf(t, w.Cells, where, names)
		if err != nil {
			return "", Change{}, err
		}
		if err := m.referencesExist(t, set, where, whole); err != nil {
			return "", Change{}, err
		}
		updated := maps.Clone(old)
		maps.Copy(updated, set)
		if err := t.Check(updated); err != nil {
			return "", Change{}, access.Invalid("%s: %v", where, err)
		}
		c := Change{Table: t.Name, Old: old, New: updated, uploaded: uploaded, named: set}
		if err := authorize(m, c); err != nil {
			return "", Change{}, err
		}
		return target, c, s.Stage(tx, t.Sheet, store.Update(t.Name, target, set))
	case w.Delete != "" && w.Insert == "" && w.Set == "" && w.Row == nil && w.Cells == nil:
		target, err := resolve(w.Delete, names)
		if err != nil {
			return "", Change{}, access.Invalid("%s: %v", where, err)
		}
		if table, _ := TableOf(target); table == "SEARCH" {
			old, ok := m.searchRow(target)
			if !ok {
				return "", Change{}, access.Missing("%s: no SEARCH %s", where, target)
			}
			c := Change{Table: "SEARCH", Old: old}
			if err := authorize(m, c); err != nil {
				return "", Change{}, err
			}
			tx.After(func() { m.index.drop(old["object"]) })
			return target, c, nil
		}
		t, old, err := m.existing(target, where, whole)
		if err != nil {
			return "", Change{}, err
		}
		c := Change{Table: t.Name, Old: old}
		if err := authorize(m, c); err != nil {
			return "", Change{}, err
		}
		c.Before, err = beforeDelete(s, tx, c, where)
		if err != nil {
			return "", Change{}, err
		}
		return target, c, s.Stage(tx, t.Sheet, store.Delete(t.Name, target))
	}
	return "", Change{}, access.Invalid("%s: a write is one of insert with row, set with cells, or delete", where)
}

func stampAdded(t *Table, row store.Row, w Edit) {
	c, ok := t.Column("added")
	given := row["added"] != ""
	opening := t.Name == "MEMBER" && row["member"] == "" && row["invited"] == ""
	if !ok || w.at.IsZero() || given && w.ownAdded || !given && opening {
		return
	}
	row["added"] = stamp(w.at)
	if c.Kind == Date {
		row["added"] = w.at.In(School).Format(time.DateOnly)
	}
}

func (m *Model) existing(id, where string, whole bool) (*Table, store.Row, error) {
	table, ok := TableOf(strings.TrimSpace(id))
	if !ok {
		return nil, nil, access.Invalid("%s: %q is not an id", where, id)
	}
	if t, _ := Lookup(table); t.Generated {
		return nil, nil, access.Invalid("%s: %s is generated and can't be written", where, table)
	}
	if _, ok := m.view(table, whole).Get(id); !ok {
		return nil, nil, access.Missing("%s: no %s %s", where, table, id)
	}
	rows := m.Table(table)
	row, _ := rows.Get(id)
	return rows.table, row, nil
}

func (m *Model) referencesExist(t *Table, row store.Row, where string, whole bool) error {
	for _, c := range t.Columns {
		for _, id := range references(c, row[c.Name]) {
			if !m.holds(id, whole) {
				return access.Missing("%s: %s.%s names no row %s", where, t.Name, c.Name, id)
			}
		}
	}
	return nil
}

func (m *Model) holds(id string, whole bool) bool {
	table, ok := TableOf(id)
	if !ok {
		return false
	}
	if t, _ := Lookup(table); t.Generated {
		return false
	}
	_, ok = m.view(table, whole).Get(id)
	return ok
}
