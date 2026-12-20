package db

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/auth"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

type queueCount struct {
	Name    string       `json:"name"`
	About   string       `json:"about,omitempty"`
	Pending int          `json:"pending"`
	Total   int          `json:"total"`
	Query   string       `json:"query,omitempty"`
	Parts   []queueCount `json:"parts,omitempty"`
}

func (c queueCount) MarshalJSON() ([]byte, error) {
	done := 0
	if c.Total != 0 {
		done = c.Total - c.Pending
	}
	type count queueCount
	return json.Marshal(struct {
		count
		Done int `json:"done"`
	}{count: count(c), Done: done})
}

type modelQueues struct {
	extraction, fetching, signIn, classifying queueCount
	digest, search, photos, sweep             queueCount
}

type queueReport struct {
	Queues      []queueCount `json:"queues"`
	LastRefresh time.Time    `json:"lastRefresh"`
}

func RegisterQueues(mux *http.ServeMux, s *Store, tokens auth.Tokens) {
	mux.HandleFunc("GET /api/queues", func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		if !m.superAdmin(env.Viewer) {
			http.Error(w, "super admins only", http.StatusForbidden)
			return
		}
		report := m.queueReport(s.Status(), m.queueCounts())
		serve.Write(w, r, http.StatusOK, report)
	})
}

func quoted(values []string) string {
	out := []string{}
	for _, v := range values {
		out = append(out, strconv.Quote(v))
	}
	return strings.Join(out, " ")
}

type tally struct {
	parts map[string]*queueCount
}

func (t *tally) add(c *queueCount, part string, pending bool) {
	c.Total++
	if pending {
		c.Pending++
	}
	if t.parts == nil {
		t.parts = map[string]*queueCount{}
	}
	p := t.parts[part]
	if p == nil {
		p = &queueCount{Name: part}
		t.parts[part] = p
	}
	p.Total++
	if pending {
		p.Pending++
	}
}

func (t *tally) finish(c *queueCount, query func(part string) string) {
	for _, name := range slices.Sorted(maps.Keys(t.parts)) {
		p := t.parts[name]
		p.Query = query(name)
		c.Parts = append(c.Parts, *p)
	}
}

func (m *Model) queueReport(status store.Status, counts modelQueues) queueReport {
	return queueReport{
		LastRefresh: status.LastRefresh,
		Queues: []queueCount{
			counts.extraction, counts.fetching, counts.signIn, counts.classifying,
			counts.digest, counts.search, m.thumbnailQueue(), counts.photos, counts.sweep,
			m.searchProcessing(),
			{Name: "pending writes", About: "commits and refreshes waiting on the write queue, plus work held open", Pending: status.Pending + status.Held},
		},
	}
}

func (m *Model) queueCounts() modelQueues {
	contents := m.Table("CONTENT")
	mimesOf := map[string][]string{}
	for kind := range extractors {
		mimesOf[kind] = []string{kind}
	}
	for _, c := range contents.All() {
		kind := baseType(c["mime"])
		if extractable(kind) && !slices.Contains(mimesOf[kind], c["mime"]) {
			mimesOf[kind] = append(mimesOf[kind], c["mime"])
		}
	}
	allMimes := []string{}
	for _, kind := range slices.Sorted(maps.Keys(mimesOf)) {
		allMimes = append(allMimes, mimesOf[kind]...)
	}
	extractionQuery := func(mimes []string) string {
		return `(from DOCUMENT (where (blank extracted) (in content.mime ` + quoted(mimes) + `)))`
	}
	fetchingQuery := func(relations ...string) string {
		return `(from DOCUMENT (where (in relation ` + quoted(relations) + `) (blank content) (blank fetch)))`
	}
	extraction := queueCount{Name: "extraction", About: "documents whose content the extractor reads, not yet read", Query: extractionQuery(allMimes)}
	fetching := queueCount{Name: "fetching", About: "images and links an email shows, not yet fetched", Query: fetchingQuery("image", "linked")}
	signInQuery := func(relations ...string) string {
		return `(from DOCUMENT (where (in relation ` + quoted(relations) + `) (blank content) (= fetch "sign_in")))`
	}
	signIn := queueCount{Name: "fetching signed in", About: "images and links that need someone signed in to Google: go run ./tools/fetchsignin", Query: signInQuery("image", "linked")}
	signInBy := map[string]int{}
	classifying := queueCount{Name: "classifying", About: "mail the classifier has not filed for its current revision, waiting for Claude to say whom it was written to or for its list to be read", Query: `(from DOCUMENT (where (= kind "mail") (blank parent) (blank message) (or (blank classified) (< classified ` + strconv.Quote(ClassifyRevision) + `))))`}
	byType, byRelation := &tally{}, &tally{}
	for _, d := range m.Table("DOCUMENT").All() {
		if c, ok := contents.Get(d["content"]); ok && extractable(baseType(c["mime"])) {
			byType.add(&extraction, baseType(c["mime"]), d["extracted"] == "")
		}
		if d["relation"] == "image" || d["relation"] == "linked" {
			byRelation.add(&fetching, d["relation"], d["content"] == "" && d["fetch"] == "")
			if d["content"] == "" && d["fetch"] == "sign_in" {
				signIn.Pending++
				signInBy[d["relation"]]++
			}
		}
		if d["kind"] == "mail" && d["parent"] == "" && d["message"] == "" {
			classifying.Total++
			if classifiable(d) {
				classifying.Pending++
			}
		}
	}
	byType.finish(&extraction, func(kind string) string { return extractionQuery(mimesOf[kind]) })
	byRelation.finish(&fetching, func(relation string) string { return fetchingQuery(relation) })
	for _, relation := range []string{"image", "linked"} {
		signIn.Parts = append(signIn.Parts, queueCount{Name: relation, Pending: signInBy[relation], Query: signInQuery(relation)})
	}

	since := time.Now().In(School).Add(-MailWindow).Format(time.DateOnly)
	digest := queueCount{Name: "digest", About: "mail from the last two weeks whose summary, key points and to-dos Claude has not written for the current digest revision; mail still extracting or classifying waits here too", Query: `(from DOCUMENT (where (= kind "mail") (blank parent) (>= published ` + strconv.Quote(since) + `) (or (blank digest) (< digest ` + strconv.Quote(DigestRevision) + `))))`}
	for _, d := range m.Table("DOCUMENT").All() {
		if d["kind"] != "mail" || d["parent"] != "" || d["published"] < since {
			continue
		}
		digest.Total++
		if d["digest"] < DigestRevision {
			digest.Pending++
		}
	}

	search := queueCount{Name: "search indexing", About: "groups, people and extracts whose search entry Claude and Vertex have not made yet", Query: `(from SEARCH (where (not made)))`}
	byTable := &tally{}
	searchTable, _ := Lookup("SEARCH")
	for _, row := range m.generated(searchTable).rows {
		table, _ := TableOf(row["target"])
		byTable.add(&search, table, !strings.EqualFold(row["made"], "yes"))
	}
	byTable.finish(&search, func(table string) string {
		return `(from SEARCH @s (where (not made) (exists ` + table + ` (= id @s.target))))`
	})

	photos := queueCount{Name: "photos", About: "photos whose re-encode, crop and thumbnail are not made for the current original and box", Query: `(from PHOTO (where (not ready)))`}
	for _, row := range m.Table("PHOTO").All() {
		photos.Total++
		if !strings.EqualFold(row["ready"], "yes") {
			photos.Pending++
		}
	}

	sweep := queueCount{Name: "content sweep", About: "stored content no row refers to, which the sweeper deletes with its object"}
	byMime := map[string]int{}
	for _, c := range m.unreferencedContent() {
		sweep.Pending++
		byMime[c["mime"]]++
	}
	for _, mimeType := range slices.Sorted(maps.Keys(byMime)) {
		sweep.Parts = append(sweep.Parts, queueCount{Name: baseType(mimeType), Pending: byMime[mimeType]})
	}
	return modelQueues{extraction: extraction, fetching: fetching, signIn: signIn, classifying: classifying, digest: digest, search: search, photos: photos, sweep: sweep}
}

func (m *Model) thumbnailQueue() queueCount {
	thumbnails := queueCount{Name: "thumbnails", About: "documents still awaiting a server thumbnail attempt; exhausted failures wait for a restart"}
	for _, doc := range m.Table("DOCUMENT").All() {
		content, _ := m.Table("CONTENT").Get(doc["content"])
		if _, ok := drawers[baseType(content["mime"])]; !ok {
			continue
		}
		thumbnails.Total++
		if doc["thumbnailed"] == "" && !m.services.thumbnails.exhausted(thumbnailKey(doc)) {
			thumbnails.Pending++
		}
	}
	return thumbnails
}
