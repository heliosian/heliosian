package db

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"heliosian/internal/mail"
)

func TestListMessageViewAndAttachmentsFollowCurrentMembership(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	mux := http.NewServeMux()
	Register(mux, s, pics, testTokens)

	image := redPNG(t, 1, 1)
	raw := strings.Join([]string{
		"From: etienne.moreau@example.org",
		"Content-Type: multipart/mixed; boundary=outer",
		"",
		"--outer",
		"Content-Type: multipart/alternative; boundary=alt",
		"",
		"--alt",
		"Content-Type: text/plain",
		"",
		"Plain update.",
		"--alt",
		"Content-Type: text/html",
		"",
		`<p style="color:red">Trip <strong>update</strong>.</p><script>remove me</script>` +
			`<img src="https://example.org/pixel"><img src="cid:map@example.org" onerror="remove me" alt="Map">` +
			`<a href="javascript:remove-me">bad</a><a href="https://example.org/map">Map</a>`,
		"--alt--",
		"--outer",
		"Content-Type: image/png",
		"Content-Disposition: inline; filename=map.png",
		"Content-ID: <map@example.org>",
		"Content-Transfer-Encoding: base64",
		"",
		base64.StdEncoding.EncodeToString(image),
		"--outer",
		"Content-Type: text/plain; charset=iso-8859-1",
		"Content-Disposition: attachment; filename*=utf-8''caf%C3%A9.txt",
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"Caf=E9",
		"--outer--",
		"",
	}, "\r\n")
	const member = "rowan.ashdown@example.org"
	const manager = "siobhan.oneill@example.org"
	const outsider = "etienne.moreau@example.org"
	const sent = "2026-10-09 09:00"
	made := apply(t, s, []Edit{
		{Insert: "GROUP", As: "managers", Row: map[string]any{"kind": "group", "name": "Hummingbirds Parents Managers"}},
		{Insert: "MEMBER", Row: map[string]any{"group": "@managers", "person": "per00000020026", "member": "yes"}},
		{Set: parentsList, Cells: map[string]any{"managed_by": "@managers"}},
		{Insert: "CONTENT", As: "mail", Row: storedContent(t, pics.bucket, mailType, []byte(raw))},
		{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": parentsList, "from_person": "per00000020048", "content": "@mail", "created": sent, "state": postSent, "detail": "Delivery failure"}},
		{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": parentsList, "content": "@mail", "created": sent, "state": postDropped}},
		{Insert: "MESSAGE", Row: map[string]any{"direction": "in", "kind": "post", "group": "grp00000000031", "content": "@mail", "created": sent, "state": postSent}},
	})
	post, dropped, otherList := made[4], made[5], made[6]
	get := func(as, path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		serveAs(mux, rec, httptest.NewRequest(http.MethodGet, messagePath+path, nil), as)
		if rec.Code != want {
			t.Fatalf("as %q, GET %s = %d, want %d: %s", as, path, rec.Code, want, rec.Body)
		}
		return rec
	}
	if m := s.Model(); !m.effectivelyIn(parentsList, m.SignedIn(member)) || m.effectivelyIn(parentsList, m.SignedIn(manager)) ||
		m.effectivelyIn(parentsList, m.SignedIn(outsider)) || !m.runsGroup(parentsList, m.SignedIn(manager)) {
		t.Fatal("the fixture needs separate member, manager and outsider accounts")
	}
	for _, viewer := range []string{member, manager} {
		rec := get(viewer, "/"+post, http.StatusOK)
		var view mail.View
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"<strong>update</strong>", messagePath + "/" + post + "/part/3?inline", `href="https://example.org/map"`} {
			if !strings.Contains(view.HTML, text) {
				t.Errorf("missing %q in %q", text, view.HTML)
			}
		}
		for _, text := range []string{"remove me", "javascript:", "pixel", "style="} {
			if strings.Contains(view.HTML, text) {
				t.Errorf("found %q in %q", text, view.HTML)
			}
		}
		if view.Text != "" || len(view.Attachments) != 2 || view.Attachments[1].Name != "café.txt" || view.Attachments[1].Part != 4 {
			t.Fatalf("message view = %+v", view)
		}
		rec = get(viewer, "/"+post+"/part/4", http.StatusOK)
		kind, params, _ := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
		if kind != "attachment" || params["filename"] != "café.txt" || !bytes.Equal(rec.Body.Bytes(), []byte("Caf\xe9")) ||
			rec.Header().Get("Content-Type") != "application/octet-stream" {
			t.Fatalf("attachment response = %v, %q", rec.Header(), rec.Body)
		}
		rec = get(viewer, "/"+post+"/part/3?inline", http.StatusOK)
		if rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(image, rec.Body.Bytes()) {
			t.Fatalf("inline response = %v, %q", rec.Header(), rec.Body)
		}
	}
	get(outsider, "/"+post, http.StatusNotFound)
	get(outsider, "/"+post+"/part/4", http.StatusNotFound)
	get(outsider, "/"+post+"/part/3?inline", http.StatusNotFound)
	get("", "/"+post, http.StatusForbidden)
	get(member, "/"+post+"/part/2", http.StatusNotFound)
	get(member, "/"+post+"/part/4?inline", http.StatusNotFound)
	get(member, "/"+dropped, http.StatusNotFound)
	get(manager, "/"+dropped, http.StatusOK)
	get(member, "/"+otherList, http.StatusNotFound)

	history := "?group=" + parentsList
	get(outsider, history, http.StatusNotFound)
	rec := get(member, history, http.StatusOK)
	var result []messageSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result) != 1 || result[0].ID != post || result[0].Detail != "" {
		t.Fatalf("member history: %s", rec.Body)
	}
	if rec := get(manager, history, http.StatusOK); !strings.Contains(rec.Body.String(), "Delivery failure") {
		t.Fatalf("manager history: %s", rec.Body)
	}
	archives := "/archives"
	if got := get(member, archives, http.StatusOK).Body.String(); strings.Contains(got, parentsList) {
		t.Fatalf("a visible group should use the full page: %s", got)
	}
	apply(t, s, []Edit{{Set: parentsList, Cells: map[string]any{"visible_to": "", "description": "Managers only"}}})
	rec = get(member, archives, http.StatusOK)
	var private []messageArchive
	if err := json.Unmarshal(rec.Body.Bytes(), &private); err != nil || len(private) != 1 ||
		private[0] != (messageArchive{ID: parentsList, Name: "Hummingbirds Parents", Slug: "hummingbirds-parents"}) ||
		strings.Contains(rec.Body.String(), "Managers only") {
		t.Fatalf("hidden list archive: %s", rec.Body)
	}
	apply(t, s, s.Model().unsubscribeEdits(s.Model().openList(parentsList), parent, "Unsubscribed by the page"))
	if got := get(member, archives, http.StatusOK).Body.String(); !strings.Contains(got, `"unsubscribed":true`) {
		t.Fatalf("an unsubscribed member of a hidden list needs a way back: %s", got)
	}
	if got := as(t, s, parent, `(from GROUP (where (= id "`+parentsList+`")))`); len(got) != 0 {
		t.Fatalf("the full group must stay hidden: %v", got)
	}
	if got := get(outsider, archives, http.StatusOK).Body.String(); strings.Contains(got, parentsList) {
		t.Fatalf("an outsider received hidden archive metadata: %s", got)
	}
	get(member, history, http.StatusOK)
	get(member, "/"+post+"/part/4", http.StatusOK)
	apply(t, s, []Edit{{Insert: "MEMBER", Row: map[string]any{"group": parentsList, "person": parent, "member": "excluded"}}})
	get(member, "/"+post, http.StatusNotFound)
	get(member, "/"+post+"/part/4", http.StatusNotFound)
	get(member, history, http.StatusNotFound)
	if got := get(member, archives, http.StatusOK).Body.String(); strings.Contains(got, parentsList) {
		t.Fatalf("the removed member received hidden archive metadata: %s", got)
	}
	get(manager, "/"+post, http.StatusOK)
	apply(t, s, []Edit{{Set: parentsList, Cells: map[string]any{"status": "closed"}}})
	get(manager, "/"+post, http.StatusNotFound)
}
