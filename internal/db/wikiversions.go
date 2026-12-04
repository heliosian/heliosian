package db

import (
	"maps"
	"slices"

	"heliosian/internal/cells"
	"heliosian/internal/store"
)

type wikiTouchedKey struct{}

type wikiVersion struct {
	name, content, url string
	sides              [][2]string
}

func liveWiki(row store.Row) bool {
	return row["kind"] == "wiki" && row["superseded_by"] == ""
}

func wikiTouched(tx *store.Tx[Model], c Change) {
	if c.Table != "DOCUMENT" {
		return
	}
	touched := tx.Value(wikiTouchedKey{}, func() any { return map[string]bool{} }).(map[string]bool)
	for _, row := range []store.Row{c.Old, c.New} {
		switch {
		case row == nil:
		case liveWiki(row):
			touched[row["id"]] = true
		case row["relation"] == "side":
			touched[row["parent"]] = true
		}
	}
}

func (m *Model) wikiVersionOf(row store.Row) wikiVersion {
	v := wikiVersion{name: row["name"], content: row["content"], url: row["url"]}
	if liveWiki(row) {
		v.url = row["href"]
	}
	for _, side := range m.wikiSides(row["id"]) {
		v.sides = append(v.sides, [2]string{side["name"], side["content"]})
	}
	return v
}

func (m *Model) wikiSides(id string) []store.Row {
	out := []store.Row{}
	for _, row := range m.Table("DOCUMENT").Referencing("parent", id) {
		if row["relation"] == "side" {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, func(a, b store.Row) int { return store.CompareKeys(a["order"], b["order"]) })
	return out
}

func (m *Model) wikiVersions(id string) []store.Row {
	out := []store.Row{}
	for _, row := range m.Table("DOCUMENT").Referencing("superseded_by", id) {
		if row["kind"] == "wiki" {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, func(a, b store.Row) int { return store.CompareKeys(a["order"], b["order"]) })
	return out
}

func sameWikiVersion(a, b wikiVersion) bool {
	return a.name == b.name && a.content == b.content && a.url == b.url && slices.Equal(a.sides, b.sides)
}

func keepWikiVersions(s *Store, tx *store.Tx[Model], env Env) error {
	touched, _ := tx.Value(wikiTouchedKey{}, func() any { return map[string]bool{} }).(map[string]bool)
	if len(touched) == 0 {
		return nil
	}
	m, err := s.Built(tx)
	if err != nil {
		return err
	}
	var under func(id string)
	under = func(id string) {
		for _, child := range m.wikiChildren(id) {
			touched[child["id"]] = true
			under(child["id"])
		}
	}
	for _, id := range slices.Collect(maps.Keys(touched)) {
		under(id)
	}
	ids := slices.Sorted(maps.Keys(touched))
	clear(touched)
	w := &pendingWrites{}
	for _, id := range ids {
		row, ok := m.Table("DOCUMENT").Get(id)
		if !ok || !liveWiki(row) {
			continue
		}
		now := m.wikiVersionOf(row)
		versions := m.wikiVersions(id)
		keys := []string{}
		var latest *wikiVersion
		if len(versions) > 0 {
			last := versions[len(versions)-1]
			v := m.wikiVersionOf(last)
			latest = &v
			keys = append(keys, last["order"])
		}
		keep := func(v wikiVersion, author, published string) {
			key := store.Order(append(keys, ""))[len(keys)]
			keys = []string{key}
			copied := w.server(Edit{Insert: "DOCUMENT", Row: map[string]any{"kind": "wiki", "superseded_by": id, "name": v.name, "content": v.content, "url": v.url, "author": author, "published": published, "order": key}})
			orders := store.Order(make([]string, len(v.sides)))
			for i, side := range v.sides {
				w.server(Edit{Insert: "DOCUMENT", Row: map[string]any{"parent": copied, "relation": "side", "name": side[0], "content": side[1], "order": orders[i]}})
			}
			latest = &v
		}
		if before, ok := s.Model().Table("DOCUMENT").Get(id); ok && liveWiki(before) {
			was := s.Model().wikiVersionOf(before)
			if latest == nil || !sameWikiVersion(*latest, was) {
				keep(was, "", "")
			}
		}
		if latest == nil || !sameWikiVersion(*latest, now) {
			keep(now, env.Viewer, env.Now.In(School).Format(cells.StampFormat))
		}
	}
	if len(w.edits) == 0 {
		return nil
	}
	_, err = stageEdits(s, tx, env, w.edits, "wiki history", true)
	return err
}

func wikiPageGone(m *Model, c Change) ([]Edit, error) {
	if c.Old["kind"] != "wiki" {
		return nil, nil
	}
	writes := []Edit{}
	for _, side := range m.wikiSides(c.Old["id"]) {
		writes = append(writes, Edit{Delete: side["id"]})
	}
	if c.Old["superseded_by"] == "" {
		for _, version := range m.wikiVersions(c.Old["id"]) {
			writes = append(writes, Edit{Delete: version["id"]})
		}
	}
	return writes, nil
}
