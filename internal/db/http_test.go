package db

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/data"
	"heliosian/internal/testkit"
	"heliosian/internal/testkit/authtest"
	"heliosian/internal/trace"
)

var testTokens = testkit.Tokens(func(string) string { return "per1" }, func() time.Time { return testNow })

const (
	superAdmin = "maya.lindqvist@example.org"
	importing  = "import:" + superAdmin
)

var setupEnv = Env{System: "test", Whole: true, Now: testNow}

func serveAs(mux http.Handler, rec *httptest.ResponseRecorder, r *http.Request, as string) {
	if email, ok := strings.CutPrefix(as, "import:"); ok {
		r.Header.Set("Authorization", "Bearer "+testTokens.Issue(email, time.Now()))
		r.Header.Set(ModeHeader, "import")
		as = ""
	} else if token, ok := strings.CutPrefix(as, "bearer:"); ok {
		r.Header.Set("Authorization", "Bearer "+token)
		as = ""
	}
	authtest.Fixed(as, mux).ServeHTTP(rec, r)
}

func send(t *testing.T, s *Store, method, kind, as, body string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, s, newPictures(s), testTokens)
	r := httptest.NewRequest(method, "/api/q", strings.NewReader(body))
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	serveAs(mux, rec, r, as)
	return rec
}

func TestTokens(t *testing.T) {
	s := sample(t)
	hide := Batch{Batch: []Edit{{Set: "per00000000001", Cells: map[string]any{"hidden": "Yes"}}}}
	if _, err := Write(context.Background(), s, access.System(setupEnv.System), setupEnv, hide); err != nil {
		t.Fatal(err)
	}
	code, out, body := ask(t, s, "application/json", importing, `["from", "PERSON"]`)
	if code != http.StatusOK || len(out.Result) != 101 {
		t.Fatalf("a super admin in import mode sees every person, the hidden one too, but got %d %s", code, body)
	}
	if _, out, _ := ask(t, s, "application/json", "bearer:"+testTokens.Issue(superAdmin, time.Now()), `["from", "PERSON"]`); len(out.Result) != 96 {
		t.Fatalf("a super admin's token without import mode sees %d people, want the 96 the consent view holds", len(out.Result))
	}
	if _, out, _ := ask(t, s, "application/json", superAdmin, `["from", "MEMBER", ["where", ["=", {"n": "person"}, "per00000000001"]]]`); len(out.Result) != 0 {
		t.Fatalf("a super admin in the browser sees %d of a hidden person's memberships", len(out.Result))
	}
	rec := send(t, s, http.MethodPost, "application/json", importing, `{"batch": [{"set": "per00000000001", "cells": {"vc_name": "June Ashdown"}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("a super admin setting a vc_ column got %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, s, http.MethodPost, "application/json", "bearer:"+testTokens.Issue("rowan.ashdown@example.org", time.Now()), `{"batch": [{"set": "per00000000003", "cells": {"vc_name": "Maya Berg"}}]}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a parent's token setting a vc_ column got %d %s", rec.Code, rec.Body.String())
	}
	if code, _, body := ask(t, s, "application/json", "bearer:wrong", `["from", "PERSON"]`); code != http.StatusUnauthorized {
		t.Fatalf("a forged token got %d %s", code, body)
	}
	if code, _, _ := ask(t, s, "application/json", "bearer:", `["from", "PERSON"]`); code != http.StatusUnauthorized {
		t.Fatalf("an empty token got %d", code)
	}
}

func TestGuestsNeverSignIn(t *testing.T) {
	s := sample(t)
	rec := send(t, s, http.MethodPost, "application/json", superAdmin, `{"batch": [
		{"insert": "PERSON", "as": "g", "row": {"source": "guest", "name_long_override": "Pat Coach"}},
		{"insert": "PERSON_EMAIL", "row": {"person": "@g", "address": "coach@example.net", "primary": true, "source": "guest"}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("adding a guest got %d %s", rec.Code, rec.Body.String())
	}
	m := s.Model()
	if m.SignedIn(superAdmin) == "" {
		t.Fatal("a directory address signs in as nobody")
	}
	for _, address := range []string{"coach@example.net", " Coach@Example.net "} {
		if who := m.SignedIn(address); who != "" {
			t.Errorf("the guest address %q signs in as %s", address, who)
		}
		if _, _, ok := m.SignedInAs(address); ok {
			t.Errorf("the guest address %q signs in", address)
		}
	}
}

func TestSpoof(t *testing.T) {
	s := sample(t)
	query := `["from", "PERSON"]`
	rec := send(t, s, "QUERY", "application/json", importing, query, SpoofHeader, "rowan.ashdown@example.org")
	var spoofed answer
	if err := json.Unmarshal(rec.Body.Bytes(), &spoofed); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("a super admin spoofing got %d %s", rec.Code, rec.Body.String())
	}
	_, parent, _ := ask(t, s, "application/json", "bearer:"+testTokens.Issue("rowan.ashdown@example.org", time.Now()), query)
	if len(spoofed.Result) != len(parent.Result) {
		t.Fatalf("spoofing Rowan, import mode or not, sees %d people; Rowan sees %d", len(spoofed.Result), len(parent.Result))
	}
	if rec := send(t, s, "QUERY", "application/json", "bearer:"+testTokens.Issue("rowan.ashdown@example.org", time.Now()), query, SpoofHeader, superAdmin); rec.Code != http.StatusForbidden {
		t.Fatalf("a parent spoofing got %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, s, "QUERY", "application/json", importing, query, SpoofHeader, "nobody@example.org"); rec.Code != http.StatusForbidden {
		t.Fatalf("spoofing an address nobody has got %d %s", rec.Code, rec.Body.String())
	}
}

func TestImportModeIsASuperAdmins(t *testing.T) {
	s := sample(t)
	const parent = "rowan.ashdown@example.org"
	query := `["from", "PERSON"]`
	batch := `{"batch": [{"insert": "PERSON_SETTING", "row": {"person": "` + s.Model().PersonOf(parent) + `", "app": "when", "key": "quiet", "value": "yes"}}]}`
	for _, as := range []string{"import:" + parent, parent} {
		if rec := send(t, s, "QUERY", "application/json", as, query, ModeHeader, "import"); rec.Code != http.StatusForbidden {
			t.Errorf("a parent reading in import mode as %q got %d %s", as, rec.Code, rec.Body.String())
		}
		if rec := send(t, s, http.MethodPost, "application/json", as, batch, ModeHeader, "import"); rec.Code != http.StatusForbidden {
			t.Errorf("a parent writing in import mode as %q got %d %s", as, rec.Code, rec.Body.String())
		}
	}
	if rec := send(t, s, "QUERY", "application/json", superAdmin, query, ModeHeader, "import"); rec.Code != http.StatusOK {
		t.Errorf("a super admin's session in import mode got %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, s, http.MethodPost, "application/json", parent, batch); rec.Code != http.StatusOK {
		t.Errorf("a parent writing outside import mode got %d %s", rec.Code, rec.Body.String())
	}
}

func TestARefusedSpoofStillNamesTheTokensPerson(t *testing.T) {
	s := sample(t)
	mux := http.NewServeMux()
	Register(mux, s, newPictures(s), testTokens)
	for _, c := range []struct{ as, target string }{{"bearer:" + testTokens.Issue("rowan.ashdown@example.org", time.Now()), superAdmin}, {importing, "nobody@example.org"}} {
		real, as := "", ""
		seen := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mux.ServeHTTP(w, r)
			real, as = auth.RealEmail(r), auth.Spoofing(r)
		})
		r := httptest.NewRequest("QUERY", "/api/q", strings.NewReader(`["from", "PERSON"]`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(SpoofHeader, c.target)
		rec := httptest.NewRecorder()
		serveAs(seen, rec, r, c.as)
		if rec.Code != http.StatusForbidden || as != "" {
			t.Errorf("spoofing %s got %d as %q, want a refusal as nobody", c.target, rec.Code, as)
		}
		if real == "" {
			t.Errorf("spoofing %s: the refused request names no one", c.target)
		}
	}
}

func TestATokensWriteNamesWhoHeldIt(t *testing.T) {
	dir := &data.Dir{Root: "../../sampledata"}
	s, err := NewStore(dir, dir, NewSearchIndex(), testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	const parent = "rowan.ashdown@example.org"
	batch := func(key string) string {
		return `{"batch": [{"insert": "PERSON_SETTING", "row": {"person": "` + s.Model().PersonOf(parent) + `", "app": "when", "key": "` + key + `", "value": "yes"}}]}`
	}
	if rec := send(t, s, http.MethodPost, "application/json", importing, batch("spoofed"), SpoofHeader, parent); rec.Code != http.StatusOK {
		t.Fatalf("a super admin's token writing as a parent got %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, s, http.MethodPost, "application/json", importing, batch("own")); rec.Code != http.StatusOK {
		t.Fatalf("a super admin's token writing got %d %s", rec.Code, rec.Body.String())
	}
	actors := map[string][2]string{}
	for _, row := range testkit.Rows(t, dir, s, PeopleSheet, ChangesTab) {
		if row["table"] == "PERSON_SETTING" && row["action"] == "insert" {
			setting, _ := s.Model().Table("PERSON_SETTING").Get(row["row"])
			actors[setting["key"]] = [2]string{row["actor"], row["real_actor"]}
		}
	}
	if actors["spoofed"] != [2]string{parent, superAdmin} {
		t.Errorf("a spoofed token write was recorded as %v, want the parent as actor and the super admin as real_actor", actors["spoofed"])
	}
	if actors["own"] != [2]string{superAdmin, superAdmin} {
		t.Errorf("a token write was recorded as %v, want the super admin as both", actors["own"])
	}
}

func ask(t *testing.T, s *Store, kind, as, query string) (int, answer, string) {
	t.Helper()
	rec := send(t, s, "QUERY", kind, as, query)
	var out answer
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, out, rec.Body.String()
}

const picnicText = `(from MEMBER (where (= group "grp00000000040") (= member "yes")) (order person.name_sort asc) (include person))`

const picnicJSON = `["from", "MEMBER",
  ["where", ["=", {"n": "group"}, "grp00000000040"], ["=", {"n": "member"}, "yes"]],
  ["order", "person.name_sort", "asc"],
  ["include", "person"]]`

func TestServeQuery(t *testing.T) {
	s := sample(t)
	for kind, query := range map[string]string{"text/plain": picnicText, "application/json": picnicJSON} {
		code, out, body := ask(t, s, kind, "Rowan.Ashdown@example.org", query)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", kind, code, body)
		}
		if len(out.Result) != 3 || out.Now != "2026-09-30 12:00:00" || len(out.Resources["MEMBER"]) != 3 || len(out.Resources["PERSON"]) != 3 {
			t.Fatalf("%s: answer %+v", kind, out)
		}
		if out.Query != mustParse(t, picnicText).String() {
			t.Fatalf("%s: query %q", kind, out.Query)
		}
		last := out.Resources["MEMBER"][out.Result[2]]
		if out.Result[2] != "mem00000000015" || last["guest_of"] != "per00000000002" {
			t.Fatalf("%s: the guest's row %s reads %v", kind, out.Result[2], last)
		}
	}
}

func child(t *testing.T, s *trace.Span, name string) *trace.Span {
	t.Helper()
	for _, c := range s.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("%s has no %s among %d children", s.Name, name, len(s.Children))
	return nil
}

func TestServeQueryTrace(t *testing.T) {
	rec := send(t, sample(t), "QUERY", "text/plain", "Rowan.Ashdown@example.org", picnicText, TraceHeader, "yes")
	var root trace.Span
	if err := json.Unmarshal([]byte(rec.Header().Get("Trace")), &root); err != nil {
		t.Fatalf("Trace header %q: %v", rec.Header().Get("Trace"), err)
	}
	if root.Name != "request" || root.CPU == nil {
		t.Fatalf("root span %q", rec.Header().Get("Trace"))
	}
	child(t, &root, "parse")
	child(t, &root, "encode")
	run := child(t, &root, "run")
	if run.Attrs["rows"] != float64(3) {
		t.Fatalf("run attrs %v", run.Attrs)
	}
	if scan := child(t, run, "scan"); scan.Attrs["table"] != "MEMBER" {
		t.Fatalf("scan attrs %v", scan.Attrs)
	}
	child(t, run, "sort")
	if include := child(t, run, "include"); include.Count != 3 {
		t.Fatalf("include ran %d times, want once per row", include.Count)
	}
	policy := child(t, run, "policy")
	member := child(t, policy, "MEMBER")
	if member.Count == 0 || member.Counts["held"] != 3 || len(member.Children) == 0 {
		t.Fatalf("MEMBER policy tally %+v", member)
	}
	clauses := 0
	for _, c := range member.Children {
		clauses += c.Count
	}
	if clauses < member.Count {
		t.Fatalf("%d clause runs under %d MEMBER checks", clauses, member.Count)
	}
	if policy.Count < member.Count {
		t.Fatalf("policy counts %d checks, fewer than MEMBER's %d", policy.Count, member.Count)
	}
}

func TestATraceIsSentOnlyWhenAskedFor(t *testing.T) {
	s := sample(t)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"query":  send(t, s, "QUERY", "text/plain", "rowan.ashdown@example.org", picnicText),
		"batch":  send(t, s, "QUERY", "application/json", "rowan.ashdown@example.org", `{"queries": {"people": "(from PERSON (limit 1))"}}`),
		"writes": send(t, s, http.MethodPost, "application/json", "rowan.ashdown@example.org", `{"batch": [{"insert": "MEMBER", "row": {"group": "grp00000000043", "person": "per00000000002", "member": "yes"}}]}`),
	} {
		if rec.Code != http.StatusOK || rec.Header().Get("Trace") != "" {
			t.Errorf("%s: %d, Trace %q", name, rec.Code, rec.Header().Get("Trace"))
		}
	}
}

func TestTextAndJSONAreOneTree(t *testing.T) {
	for src, raw := range map[string]string{
		picnicText: picnicJSON,
		`(from PERSON (where (in id (select MEMBER.person (= group "grp00000000020"))) (not hidden) (blank consent) true) (limit 3))`: `["from", "PERSON", ["where", ["in", {"n": "id"}, ["select", "MEMBER.person", ["=", {"n": "group"}, "grp00000000020"]]], ["not", {"n": "hidden"}], ["blank", {"n": "consent"}], true], ["limit", 3]]`,
		`(from GROUP @g (where (= (sum amount PAYMENT (= group @g)) 19.75) (>= start now)))`:                                          `["from", "GROUP", {"n": "@g"}, ["where", ["=", ["sum", "amount", "PAYMENT", ["=", {"n": "group"}, {"n": "@g"}]], 19.75], [">=", {"n": "start"}, {"n": "now"}]]]`,
		`(from PERSON (where (< (length vc_name) 4)))`:                                                                                `["from", "PERSON", ["where", ["<", ["length", {"n": "vc_name"}], 4]]]`,
		`(from MEMBER (where (in group (select GROUP.id @g (= @g.kind "family")))) (include person) (columns person member))`:         `["from", "MEMBER", ["where", ["in", {"n": "group"}, ["select", "GROUP.id", {"n": "@g"}, ["=", {"n": "@g.kind"}, "family"]]]], ["include", "person"], ["columns", "person", "member"]]`,
		`(from GROUP (where (exists MEMBER @m (= @m.member "yes")) (in id (slug "students" "staff"))) (order start desc name asc))`:   `["from", "GROUP", ["where", ["exists", "MEMBER", {"n": "@m"}, ["=", {"n": "@m.member"}, "yes"]], ["in", {"n": "id"}, ["slug", "students", "staff"]]], ["order", "start", "desc", "name", "asc"]]`,
	} {
		q := mustParse(t, src)
		back, err := ParseJSON([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if !q.tree.equal(back.tree) {
			t.Fatalf("%s came back as %s, want %s", raw, back.String(), q.String())
		}
	}
}

func TestColumnsAnswerOnlyThose(t *testing.T) {
	s := sample(t)
	code, out, body := ask(t, s, "text/plain", "Rowan.Ashdown@example.org", `(from MEMBER (where (= group "grp00000000040") (= member "yes")) (include person) (columns person))`)
	if code != http.StatusOK || len(out.Result) != 3 {
		t.Fatalf("%d %s", code, body)
	}
	for id, row := range out.Resources["MEMBER"] {
		if len(row) != 2 || row["id"] != id || row["person"] == "" {
			t.Fatalf("a member answered with only person reads %v", row)
		}
	}
	for _, row := range out.Resources["PERSON"] {
		if row["source"] == "" {
			t.Fatalf("an included person lost its columns: %v", row)
		}
	}
	if code, _, body := ask(t, s, "text/plain", "Rowan.Ashdown@example.org", `(from MEMBER (columns nonsense))`); code != http.StatusBadRequest || !strings.Contains(body, "no column nonsense") {
		t.Fatalf("an unknown column got %d %s", code, body)
	}
}

func TestServeSeveralQueries(t *testing.T) {
	s := sample(t)
	body := `{"queries": {"picnic": ` + strings.ReplaceAll(picnicJSON, "\n", "") + `, "names": "(from PERSON (columns name_show))"}}`
	rec := send(t, s, "QUERY", "application/json", "Rowan.Ashdown@example.org", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var out answerAll
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Results["picnic"]) != 3 || len(out.Results["names"]) == 0 || out.Now != "2026-09-30 12:00:00" {
		t.Fatalf("answer %+v", out)
	}
	for _, id := range out.Results["names"] {
		row := out.Resources["PERSON"][id]
		if row["name_show"] == "" {
			t.Fatalf("%s lost its name: %v", id, row)
		}
	}
	for _, id := range out.Results["picnic"] {
		person := out.Resources["MEMBER"][id]["person"]
		if out.Resources["PERSON"][person]["source"] == "" {
			t.Fatalf("the picnic's %s, also answered by name alone, lost the rest of its row: %v", person, out.Resources["PERSON"][person])
		}
	}
	rec = send(t, s, "QUERY", "application/json", "Rowan.Ashdown@example.org", `{"queries": {"bad": "(from NOWHERE)"}}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "queries.bad") {
		t.Fatalf("a bad named query got %d %s", rec.Code, rec.Body.String())
	}
}

func TestServeQueryAsTheViewer(t *testing.T) {
	s := sample(t)
	q := `["from", "SAVED_SEARCH"]`
	if _, out, _ := ask(t, s, "application/json", "rowan@example.com", q); len(out.Result) != 1 {
		t.Fatalf("Rowan's second address sees %d saved searches", len(out.Result))
	}
	if _, out, _ := ask(t, s, "application/json", superAdmin, q); len(out.Result) != 1 {
		t.Fatalf("Maya, a super admin, sees %d of Rowan's saved searches", len(out.Result))
	}
	demote := Batch{Batch: []Edit{{Delete: "mem00000000007"}}}
	if _, err := Write(context.Background(), s, access.System(setupEnv.System), setupEnv, demote); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := ask(t, s, "application/json", superAdmin, q); len(out.Result) != 0 {
		t.Fatalf("Maya, no longer a super admin, sees %d of Rowan's saved searches", len(out.Result))
	}
}

func TestOnlyListedActivePeopleGetIn(t *testing.T) {
	s := sample(t)
	refused := func(as, why string) {
		t.Helper()
		if code, _, body := ask(t, s, "application/json", as, `["from", "PERSON"]`); code != http.StatusForbidden {
			t.Errorf("%s reading: %d %s", why, code, body)
		}
		rec := send(t, s, http.MethodPost, "application/json", as, `{"batch": [{"insert": "MEMBER", "row": {"group": "grp00000000043", "person": "per00000000002", "member": "yes"}}]}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s writing: %d %s", why, rec.Code, rec.Body.String())
		}
	}
	if code, _, body := ask(t, s, "application/json", "rowan@example.com", `["from", "PERSON"]`); code != http.StatusOK {
		t.Fatalf("a listed parent: %d %s", code, body)
	}
	refused("stranger@example.org", "an address the sheets don't hold")
	for column, value := range map[string]string{"hidden": "Yes", "deactivated": "2026-09-30 12:00", "consent": "withheld"} {
		apply(t, s, []Edit{{Set: parent, Cells: map[string]any{column: value}}})
		refused("rowan@example.com", "a parent with "+column+" "+value)
		apply(t, s, []Edit{{Set: parent, Cells: map[string]any{column: map[string]string{"consent": "listed"}[column]}}})
	}
}

func TestServeQueryRefuses(t *testing.T) {
	s := sample(t)
	for _, c := range []struct {
		kind, query, want string
		code              int
	}{
		{"text/plain", `(from PERSON (where (= grde "6")))`, "did you mean grade?", http.StatusBadRequest},
		{"application/json", `["from", "PERSON", ["where", ["=", {"n": "grde"}, "6"]]]`, "did you mean grade?", http.StatusBadRequest},
		{"application/json", `["from", "PERSON", ["where", ["=", {"path": "grade"}, "6"]]]`, `query[2][1][1] is an object other than {"n": name}`, http.StatusBadRequest},
		{"application/json", `["from", "PERSON", ["where", ["like"]]]`, "no condition like", http.StatusBadRequest},
		{"application/json", `["from", "PERSON", ["where", ["=", {"n": "@row.id"}, "x"]]]`, "no row named @row", http.StatusBadRequest},
		{"application/json", `{"from": "PERSON"}`, "query is an object", http.StatusBadRequest},
		{"application/json", `(from PERSON)`, "not JSON", http.StatusBadRequest},
		{"", `(from PERSON)`, "application/json", http.StatusUnsupportedMediaType},
		{"text/plain", "(from PERSON " + strings.Repeat(" ", queryLimit) + ")", "too large", http.StatusRequestEntityTooLarge},
	} {
		code, _, body := ask(t, s, c.kind, "rowan.ashdown@example.org", c.query)
		if code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s %.40s: %d %s", c.kind, c.query, code, body)
		}
	}
}

func TestServeWriteTrace(t *testing.T) {
	s := sample(t)
	rec := send(t, s, http.MethodPost, "application/json", "rowan.ashdown@example.org", `{"batch": [
		{"insert": "MEMBER", "row": {"group": "grp00000000043", "person": "per00000000002", "member": "yes"}},
		{"insert": "MEMBER", "row": {"group": "grp00000000042", "person": "per00000000004", "member": "yes"}}]}`, TraceHeader, "yes")
	if rec.Code != http.StatusOK {
		t.Fatalf("write: %d %s", rec.Code, rec.Body.String())
	}
	var root trace.Span
	if err := json.Unmarshal([]byte(rec.Header().Get("Trace")), &root); err != nil {
		t.Fatalf("Trace header %q: %v", rec.Header().Get("Trace"), err)
	}
	if root.Name != "request" || root.CPU == nil {
		t.Fatalf("root span %q", rec.Header().Get("Trace"))
	}
	child(t, &root, "lock")
	child(t, &root, "commit")
	for _, name := range []string{"authorize", "stage", "fire", "check"} {
		if tally := child(t, &root, name); tally.Count != 2 {
			t.Errorf("%s ran %d times, want once per write", name, tally.Count)
		}
	}
}

func TestServeWrites(t *testing.T) {
	s := sample(t)
	write := func(as, batch string) (int, string) {
		rec := send(t, s, http.MethodPost, "application/json", as, batch)
		return rec.Code, rec.Body.String()
	}
	answer := func(group, person string) bool {
		_, ok := s.Model().Table("MEMBER").Find(group, person)
		return ok
	}
	code, body := write("rowan.ashdown@example.org", `{"batch": [
		{"insert": "MEMBER", "row": {"group": "grp00000000043", "person": "per00000000002", "member": "yes"}},
		{"insert": "MEMBER", "row": {"group": "grp00000000042", "person": "per00000000004", "member": "yes"}}]}`)
	if code != http.StatusOK {
		t.Fatalf("answering for oneself and a guest: %d %s", code, body)
	}
	if answer("grp00000000042", parent) || !answer("grp00000000043", parent) || !answer("grp00000000042", guest) {
		t.Fatal("the answers are not where they were put, or the parent's yes outlived their no")
	}
	for _, c := range []struct {
		as, batch, want string
		code            int
	}{
		{"rowan.ashdown@example.org", `{"batch": [{"insert": "MEMBER", "row": {"group": "grp00000000042", "person": "per00000000002", "member": "yes"}}, {"set": "mem00000000014", "cells": {"note": "hi"}}]}`, "may not change MEMBER.note", http.StatusForbidden},
		{"rowan.ashdown@example.org", `{"batch": [{"insert": "MEMBER", "row": {"group": "grp00000000040", "person": "per00000000001", "member": "yes"}}]}`, "may not add to MEMBER", http.StatusForbidden},
		{"rowan.ashdown@example.org", `{"batch": [{"delete": "mem00000000014"}]}`, "may not remove from MEMBER", http.StatusForbidden},
		{"rowan.ashdown@example.org", `{"batch": [{"set": "mem99999999999", "cells": {"member":"cancelled"}}]}`, "no MEMBER", http.StatusNotFound},
		{"rowan.ashdown@example.org", `{"batch": [{"set": "mem00000000014", "cells": {"colour": "red"}}]}`, "no column colour", http.StatusBadRequest},
		{"rowan.ashdown@example.org", `{"batch": [{"set": "mem00000000014", "cells": {"member":"sure"}}]}`, "not one of", http.StatusBadRequest},
		{"rowan.ashdown@example.org", `{"batch": [{"set": "mem00000000014", "delete": "mem00000000014"}]}`, "one of insert", http.StatusBadRequest},
		{"rowan.ashdown@example.org", `{"batch": []}`, "empty", http.StatusBadRequest},
		{importing, `{"batch": [{"insert": "GROUP", "row": {"id": "grp00000000099", "kind": "family"}}]}`, "minted by the server", http.StatusBadRequest},
		{importing, `{"batch": [{"set": "per00000000001", "cells": {"vc_classroom": "@nowhere"}}]}`, "@nowhere names no earlier insert", http.StatusBadRequest},
		{importing, `{"batch": [{"delete": "@nowhere"}]}`, "@nowhere names no earlier insert", http.StatusBadRequest},
		{importing, `{"batch": [{"set": "per00000000001", "as": "x", "cells": {"vc_name": "x"}}]}`, "as names an insert", http.StatusBadRequest},
		{importing, `{"batch": [{"delete": "` + Derive(EffectiveMemberPrefix, "grp00000000020", "per00000000001") + `"}]}`, "EFFECTIVE_MEMBER is generated", http.StatusBadRequest},
		{"rowan.ashdown@example.org", `{"writes": []}`, "shape", http.StatusBadRequest},
	} {
		code, body := write(c.as, c.batch)
		if code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.batch, code, body)
		}
	}
	if row, _ := s.Model().Table("MEMBER").Get("mem00000000014"); row["note"] != "" || answer("grp00000000042", parent) || !answer("grp00000000043", parent) {
		t.Fatalf("a refused batch left %v", row)
	}
}

func TestEmailsAreLowerCase(t *testing.T) {
	s := sample(t)
	_, err := applyErr(s, []Edit{{Insert: "PERSON_EMAIL", Row: map[string]any{"address": "Maya@Example.org", "person": staff, "source": "manual"}}})
	if err == nil || !strings.Contains(err.Error(), "lower case") {
		t.Fatalf("a capitalised address: %v", err)
	}
	_, err = applyErr(s, []Edit{{Insert: "PERSON_EMAIL", Row: map[string]any{"address": "juni.ashdown.noemail@example.org", "person": student, "source": "manual"}}})
	if err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("a placeholder address: %v", err)
	}
}

func TestCancelledQueriesDoNotAnswerInvalidInput(t *testing.T) {
	s := sample(t)
	mux := http.NewServeMux()
	Register(mux, s, newPictures(s), testTokens)
	for _, body := range []string{`["from", "PERSON"]`, `{"queries":{"people":"(from PERSON)"}}`} {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		r := httptest.NewRequest("QUERY", "/api/q", strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		serveAs(mux, rec, r, superAdmin)
		if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
			t.Errorf("cancelled %s: %d %s", body, rec.Code, rec.Body)
		}
	}
}

func TestServeDeepQueries(t *testing.T) {
	s := sample(t)
	const depth = maxBrackets - 2
	queries := map[string]string{
		"text/plain":       `(from PERSON (where ` + strings.Repeat(`(not `, depth) + `true` + strings.Repeat(`)`, depth) + `) (limit 1) (columns id))`,
		"application/json": `["from","PERSON",["where",` + strings.Repeat(`["not",`, depth) + `true` + strings.Repeat(`]`, depth) + `],["limit",1],["columns","id"]]`,
	}
	for kind, query := range queries {
		t.Run(kind, func(t *testing.T) {
			code, out, body := ask(t, s, kind, "Rowan.Ashdown@example.org", query)
			if code != http.StatusOK || len(out.Result) != 1 {
				t.Fatalf("deep query got %d: %s", code, body)
			}
			if len(out.Query) > 2*len(query) {
				t.Fatalf("response query has %d bytes for %d bytes of input", len(out.Query), len(query))
			}
			mustParse(t, out.Query)
		})
	}
}

func TestServeDeepScanQueries(t *testing.T) {
	s := sample(t)
	const depth = maxBrackets - 2
	for kind, query := range map[string]string{
		"text/plain":       `(from PERSON (where ` + strings.Repeat(`(exists PERSON `, depth) + `true` + strings.Repeat(`)`, depth) + `) (limit 1) (columns id))`,
		"application/json": `["from","PERSON",["where",` + strings.Repeat(`["exists","PERSON",`, depth) + `true` + strings.Repeat(`]`, depth) + `],["limit",1],["columns","id"]]`,
	} {
		t.Run(kind, func(t *testing.T) {
			code, out, body := ask(t, s, kind, "Rowan.Ashdown@example.org", query)
			if code != http.StatusOK || len(out.Result) != 1 {
				t.Fatalf("deep scan got %d: %s", code, body)
			}
		})
	}
}
