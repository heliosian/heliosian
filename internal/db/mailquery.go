package db

import (
	"strconv"
	"strings"
)

func mailSet(s *sexp) (func(*frame) *valueSet, typ, bool, error) {
	if len(s.list) != 2 || s.list[1].kind != atomString {
		return nil, typ{}, false, s.errorf("%s takes a quoted start date", s.head())
	}
	date, err := coerce(s.list[1], typ{kind: Date})
	if err != nil {
		return nil, typ{}, false, err
	}
	since := date.eval(nil).s
	if s.head() == "addressed_mail" {
		return func(f *frame) *valueSet {
			return f.run.addressedMail(since)
		}, typ{kind: ID, table: "DOCUMENT"}, true, nil
	}
	return func(f *frame) *valueSet {
		return f.run.mailToDos(since)
	}, typ{kind: ID, table: "TODO"}, true, nil
}

func (r *run) addressedMail(since string) *valueSet {
	key := "addressed_mail\x00" + since
	if held, ok := r.memo[key]; ok {
		return held.(*valueSet)
	}
	out := newValueSet(true)
	defer func() { r.remember(key, out) }()
	if r.viewer == nil {
		return out
	}
	docs := r.table("DOCUMENT")
	mail := docs.Referencing("kind", "mail")
	if !r.spend(len(mail)) {
		return out
	}
	memberOf := map[string]bool{}
	for _, doc := range mail {
		if doc["parent"] != "" || doc["published"] < since {
			continue
		}
		addressed := false
		for _, group := range r.m.sentTo(doc["id"]) {
			member, checked := memberOf[group]
			if !checked {
				member = r.m.effectivelyIn(group, r.viewer["id"])
				memberOf[group] = member
			}
			if member {
				addressed = true
				break
			}
		}
		if addressed && r.readable(docs.Table(), doc) {
			out.add(value{kind: ID, s: doc["id"]})
		}
	}
	return out
}

func (r *run) mailToDos(since string) *valueSet {
	key := "mail_todos\x00" + since
	if held, ok := r.memo[key]; ok {
		return held.(*valueSet)
	}
	out := newValueSet(false)
	defer func() { r.remember(key, out) }()
	docs, todos := r.table("DOCUMENT"), r.table("TODO")
	for id := range r.addressedMail(since).keys {
		for _, todo := range todos.Referencing("document", id) {
			out.add(value{kind: ID, s: todo["id"]})
		}
		doc, _ := docs.Get(id)
		for line := range strings.SplitSeq(doc["repeats"], "\n") {
			point, id, ok := strings.Cut(line, ":")
			n, err := strconv.Atoi(strings.TrimSpace(point))
			if !ok || err != nil || n < 1 {
				continue
			}
			todo, ok := todos.Get(strings.TrimSpace(id))
			if !ok {
				continue
			}
			source, ok := docs.Get(todo["document"])
			if ok && r.readable(docs.Table(), source) {
				out.add(value{kind: ID, s: todo["id"]})
			}
		}
	}
	return out
}
