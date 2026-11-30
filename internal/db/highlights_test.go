package db

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/googlephotos"
	"heliosian/internal/intercept"
	"heliosian/internal/store"
)

const (
	nightOnIce     = "grp00000009111"
	nightOnIceHost = "maya.lindqvist@example.org"
)

func highlightsMux(t *testing.T, s *Store) *http.ServeMux {
	t.Helper()
	accounts, picker := intercept.Photos()
	intercept.Install(googlephotos.AccountsHost, accounts)
	intercept.Install(googlephotos.Host, picker)
	mux := http.NewServeMux()
	NewHighlights(s, newPictures(s), HighlightsConfig{Photos: &googlephotos.Client{ClientID: "test-client"}, Origin: testOrigin}).Register(mux, testTokens)
	return mux
}

func highlightsOf(s *Store, event string) []store.Row {
	rows := slices.Clone(s.Model().Table("PHOTO").Referencing("highlight", event))
	slices.SortFunc(rows, func(a, b store.Row) int { return store.CompareKeys(a["order"], b["order"]) })
	return rows
}

func pickHighlights(t *testing.T, mux http.Handler, numbers ...string) highlightPick {
	t.Helper()
	rec := doCall(t, mux, nightOnIceHost, "/api/do/highlights-pick", `{"group": "`+nightOnIce+`", "token": "sample-test"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("starting a pick answered %d %s", rec.Code, rec.Body)
	}
	var started struct {
		Picker string `json:"picker"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	res, err := http.PostForm(started.Picker+"/autoclose", url.Values{"photo": numbers})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("picking in the sample picker answered %s", res.Status)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		rec := doCall(t, mux, nightOnIceHost, "/api/do/highlights-status", `{"group": "`+nightOnIce+`"}`)
		var status highlightPick
		if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if status.State != "picking" && status.State != "copying" {
			return status
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the pick never finished")
	return highlightPick{}
}

func TestHighlightsAreCopiedFromGooglePhotosAfterTheSampleHighlights(t *testing.T) {
	s := sample(t)
	mux := highlightsMux(t, s)
	before := highlightsOf(s, nightOnIce)

	rec := doCall(t, mux, nightOnIceHost, "/api/do/highlights-sign-in", `{"group": "`+nightOnIce+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("the host's sign-in answered %d %s", rec.Code, rec.Body)
	}
	var signIn struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &signIn); err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(signIn.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := address.Query()
	if q.Get("redirect_uri") != testOrigin("gather")+HighlightsConnectedPath || q.Get("state") != nightOnIce || q.Get("scope") != googlephotos.Scope || q.Get("client_id") != "test-client" || q.Get("response_type") != "token" {
		t.Fatalf("the sign-in address asks %v", q)
	}

	status := pickHighlights(t, mux, "2", "5")
	if status.State != "done" || status.Picked != 2 || status.Copied != 2 {
		t.Fatalf("the pick ended %+v", status)
	}
	after := highlightsOf(s, nightOnIce)
	if len(after) != len(before)+2 {
		t.Fatalf("the event has %d highlights, not %d", len(after), len(before)+2)
	}
	for i, row := range before {
		if after[i]["id"] != row["id"] {
			t.Fatalf("the copies did not land after the highlights already there: %v", after)
		}
	}
	for _, row := range after[len(before):] {
		if row["original"] == "" || row["group"] != "" || row["person"] != "" {
			t.Fatalf("a copied highlight is %v", row)
		}
	}

	again := pickHighlights(t, mux, "2")
	if again.State != "done" || len(highlightsOf(s, nightOnIce)) != len(after) {
		t.Fatalf("picking a highlight already copied ended %+v with %d highlights", again, len(highlightsOf(s, nightOnIce)))
	}
}

func TestOnlyAnEventsHostsPickItsHighlights(t *testing.T) {
	s := sample(t)
	mux := highlightsMux(t, s)
	for _, path := range []string{"/api/do/highlights-sign-in", "/api/do/highlights-pick"} {
		rec := doCall(t, mux, "avery.ashdown@example.org", path, `{"group": "`+nightOnIce+`", "token": "sample-test"}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("a guest's %s answered %d %s", path, rec.Code, rec.Body)
		}
	}
	rec := doCall(t, mux, nightOnIceHost, "/api/do/highlights-sign-in", `{"group": "grp00000000520"}`)
	if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "event") {
		t.Errorf("a sign-in for a celebration's highlights answered %d %s", rec.Code, rec.Body)
	}
}

func TestEveryoneWhoSeesAnEventSeesItsHighlights(t *testing.T) {
	s := sample(t)
	code, out, body := ask(t, s, "text/plain", "avery.ashdown@example.org", `(from PHOTO (where (= highlight "`+nightOnIce+`")) (columns highlight order image))`)
	if code != http.StatusOK || len(out.Result) != len(highlightsOf(s, nightOnIce)) {
		t.Fatalf("a parent's query of an open event's highlights answered %d %s", code, body)
	}
	m := s.Model()
	avery := Env{Viewer: "per00000020018", Now: time.Now()}
	if err := m.Authorize(avery, Change{Table: "PHOTO", Old: highlightsOf(s, nightOnIce)[0]}); err == nil {
		t.Error("a parent who does not host the event removed its highlight")
	}
	event, _ := m.Table("GROUP").Get(nightOnIce)
	linked := maps.Clone(event)
	linked["album"] = "https://photos.app.goo.gl/x"
	if err := m.Authorize(avery, Change{Table: "GROUP", Old: event, New: linked}); err == nil {
		t.Error("a parent who does not host the event linked its album")
	}
	if err := m.Authorize(Env{Viewer: "per00000000003", Now: time.Now()}, Change{Table: "GROUP", Old: event, New: linked}); err != nil {
		t.Errorf("the event's host could not link its album: %v", err)
	}
	host := access.Actor{Email: nightOnIceHost}
	if _, err := Write(t.Context(), s, host, Env{Viewer: "per00000000003", Now: testNow}, Batch{Batch: []Edit{{Set: nightOnIce, Cells: map[string]any{"album": "javascript:alert(1)"}}}}); err == nil {
		t.Error("an album link that is not a web address was taken")
	}
}

func TestAHostUploadsAHighlightAfterTheOthers(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	before := highlightsOf(s, nightOnIce)
	rec := postFile(t, s, pics, nightOnIceHost, "photo", map[string]string{"highlight": nightOnIce}, "photo", pngOf(t, 8))
	if rec.Code != http.StatusOK {
		t.Fatalf("the host's upload answered %d %s", rec.Code, rec.Body)
	}
	after := highlightsOf(s, nightOnIce)
	if len(after) != len(before)+1 || after[len(after)-1]["original"] == "" || after[len(after)-1]["group"] != "" {
		t.Fatalf("the uploaded highlight did not land last: %v", after)
	}
	if rec := postFile(t, s, pics, "avery.ashdown@example.org", "photo", map[string]string{"highlight": nightOnIce}, "photo", pngOf(t, 9)); rec.Code != http.StatusForbidden {
		t.Fatalf("a guest's upload answered %d %s", rec.Code, rec.Body)
	}
	if rec := postFile(t, s, pics, nightOnIceHost, "photo", map[string]string{"highlight": nightOnIce, "group": nightOnIce}, "photo", pngOf(t, 7)); rec.Code != http.StatusBadRequest {
		t.Fatalf("a photo that is both the event's and a highlight answered %d %s", rec.Code, rec.Body)
	}
}
