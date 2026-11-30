package db

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"heliosian/internal/access"
)

func saveThemeDesign(t *testing.T, s *Store, pics *Pictures, as string, fields map[string]string, files map[string][]byte) *httptest.ResponseRecorder {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	for k, v := range fields {
		form.WriteField(k, v)
	}
	for name, content := range files {
		part, _ := form.CreateFormFile("file", name)
		part.Write(content)
	}
	form.Close()
	mux := http.NewServeMux()
	Register(mux, s, pics, testTokens)
	r := httptest.NewRequest(http.MethodPost, "/api/do/theme-design", body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	serveAs(mux, rec, r, as)
	return rec
}

func savedTheme(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out stored
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Result) != 1 {
		t.Fatalf("the save answered %d %s", rec.Code, rec.Body)
	}
	return out.Result[0]
}

func withWords(t *testing.T, raw string, words map[string]any) string {
	t.Helper()
	d, err := storedDesign(raw)
	if err != nil {
		t.Fatal(err)
	}
	d = mergedDesign(d, map[string]any{"words": words})
	out, _ := json.Marshal(d)
	return string(out)
}

func TestAHostsEditIsAlwaysACopyOfTheirOwn(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	host := s.Model().addressOf(parent)
	area, _ := s.Model().Table("THEME").Get(areaTheme)
	design := withWords(t, area["design"], map[string]any{"yes": "Beam me up", "maybe": "Maybe, if the mothership allows"})
	fields := map[string]string{"theme": areaTheme, "name": area["name"], "blurb": area["blurb"], "design": design}
	if rec := saveThemeDesign(t, s, pics, host, fields, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a host saving over a site theme: %d %s", rec.Code, rec.Body)
	}
	fields["copy"], fields["name"] = "yes", "Area 51 (my version)"
	copied := savedTheme(t, saveThemeDesign(t, s, pics, host, fields, nil))
	row, _ := s.Model().Table("THEME").Get(copied)
	if row["added_by"] != parent || row["key"] != area["key"] || row["name"] != "Area 51 (my version)" || row["design"] != design {
		t.Errorf("the host's copy is %v", row)
	}
	if again, _ := s.Model().Table("THEME").Get(areaTheme); again["design"] != area["design"] {
		t.Error("copying changed the site theme")
	}
	want := len(s.Model().Table("THEME_PICTURE").Referencing("theme", areaTheme))
	if got := len(s.Model().Table("THEME_PICTURE").Referencing("theme", copied)); want == 0 || got != want {
		t.Errorf("the copy has %d pictures, want the site theme's %d", got, want)
	}
	second := savedTheme(t, saveThemeDesign(t, s, pics, host, fields, nil))
	if row, _ := s.Model().Table("THEME").Get(second); row["key"] != area["key"]+"-copy" {
		t.Errorf("a second copy is keyed %q", row["key"])
	}
	fields["theme"], fields["design"] = copied, withWords(t, design, map[string]any{"no": "Can’t beam down"})
	third := savedTheme(t, saveThemeDesign(t, s, pics, host, fields, nil))
	if row, _ := s.Model().Table("THEME").Get(third); third == copied || row["added_by"] != parent || !strings.Contains(row["design"], "Can’t beam down") {
		t.Errorf("a copy of the host's own theme is %v", row)
	}
	delete(fields, "copy")
	if rec := saveThemeDesign(t, s, pics, host, fields, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a host saving over their own theme: %d %s", rec.Code, rec.Body)
	}
	if row, _ := s.Model().Table("THEME").Get(copied); row["design"] != design {
		t.Errorf("the host's own theme changed to %v", row)
	}
}

func TestAnAdminsEditChangesTheThemeForEveryone(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	area, _ := s.Model().Table("THEME").Get(areaTheme)
	if len(s.Model().Table("THEME_PICTURE").Referencing("theme", areaTheme)) < 2 {
		t.Fatal("the Area 51 theme has too few pictures to drop one")
	}
	design := `{"card": {"art": "url(\"rink.png\") center / cover", "border": "4px double #ff2d8a"}, "words": {"sealHint": "Lace up and tap"}}`
	fields := map[string]string{"theme": areaTheme, "name": area["name"], "blurb": area["blurb"], "design": design}
	if rec := saveThemeDesign(t, s, pics, maya, fields, nil); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "rink.png") {
		t.Errorf("a design naming a picture nobody sent: %d %s", rec.Code, rec.Body)
	}
	if got := savedTheme(t, saveThemeDesign(t, s, pics, maya, fields, map[string][]byte{"rink.png": pngOf(t, 8)})); got != areaTheme {
		t.Fatalf("the admin's save made %s, want the theme itself", got)
	}
	row, _ := s.Model().Table("THEME").Get(areaTheme)
	if row["design"] != `{"card":{"art":"url(\"rink.png\") center / cover","border":"4px double #ff2d8a"},"words":{"sealHint":"Lace up and tap"}}` || row["added_by"] != "" {
		t.Errorf("after the admin's save the theme is %v", row)
	}
	if got := s.Model().Table("THEME_PICTURE").Referencing("theme", areaTheme); len(got) != 1 || got[0]["name"] != "rink.png" {
		t.Errorf("the theme's pictures are %v, want only the one its design names", got)
	}
	shown, err := themeDesign(s.Model(), areaTheme)
	if err != nil || designValue(shown, "words.sealHint") != "Lace up and tap" || designValue(shown, "words.yes") != "Yes" {
		t.Errorf("the saved theme reads %v, %v", shown["words"], err)
	}
}

func TestAnAdminEditsAHostsPrivateTheme(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ids, err := Write(context.Background(), s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{
		{Insert: "THEME", Row: map[string]any{"key": "mine", "name": "Mine", "design": `{}`, "added_by": parent}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"theme": ids[0], "name": "Mine", "design": `{"card": {"phonePadding": "40px 20px"}}`}
	if rec := saveThemeDesign(t, s, pics, s.Model().addressOf(guest), fields, nil); rec.Code == http.StatusOK {
		t.Error("someone else saved over a host's private theme")
	}
	savedTheme(t, saveThemeDesign(t, s, pics, maya, fields, nil))
	if row, _ := s.Model().Table("THEME").Get(ids[0]); row["design"] != `{"card":{"phonePadding":"40px 20px"}}` || row["added_by"] != parent {
		t.Errorf("after an admin's save the host's theme is %v", row)
	}
}

func TestTheEmailsWordsMayNameOnlyTheGuests(t *testing.T) {
	if err := standardDesign(map[string]any{"words": map[string]any{"emailFor": "Just for {names}."}}); err != nil {
		t.Errorf("words naming the guests: %v", err)
	}
	if err := standardDesign(map[string]any{"words": map[string]any{"emailRsvpFor": "RSVP for {guests}"}}); err == nil {
		t.Error("words naming something other than the guests were taken")
	}
}

func TestTheStandardIsServedInItsOwnOrder(t *testing.T) {
	s := sample(t)
	mux := http.NewServeMux()
	NewInvitationArt(newPictures(s)).RegisterThemes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/open/theme-standard", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), themeBaseJSON) {
		t.Errorf("the standard: %d %.80s", rec.Code, rec.Body)
	}
}

func TestThemedInvitationMailSpeaksInItsThemesWords(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	larp, _ := iv.s.Model().Table("THEME").Get(larpTheme)
	design := withWords(t, larp["design"], map[string]any{"hostedBy": "Summoned by", "emailOpen": "Enter the realm", "emailCalendar": "Mark the quest", "emailMap": "The road there", "emailRsvpFor": "Answer for {names}", "emailFor": "Sealed for {names} alone."})
	apply(t, iv.s, []Edit{
		{Set: larpTheme, Cells: map[string]any{"design": design}},
		{Set: group, Cells: map[string]any{"theme": larpTheme, "hosted_by": "The Movie Crew", "invite_picture": "envelope", "place": "The Old Mill"}},
	})
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	msg, err := iv.invitation(m, g, "invitation", parent, "tok", "https://gather.test"+g["path"], true)
	if err != nil {
		t.Fatal(err)
	}
	body := html.UnescapeString(msg.HTML)
	for _, want := range []string{"Summoned by The Movie Crew", "Enter the realm", "Mark the quest", "The road there", "Answer for ", "Sealed for "} {
		if !strings.Contains(body, want) {
			t.Errorf("themed mail lacks %q: %s", want, body)
		}
	}
	for _, gone := range []string{"Open your invitation", "Add to Google Calendar", "Please don’t forward it"} {
		if strings.Contains(body, gone) {
			t.Errorf("themed mail still says %q", gone)
		}
	}
	if !strings.Contains(msg.Text, "Summoned by The Movie Crew") || !strings.Contains(msg.Text, "Enter the realm: ") {
		t.Errorf("the text lacks the theme's words: %s", msg.Text)
	}
}

func TestACopyFromAnInvitationIsItsThemeInTheSameSave(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	const theo = "grp00000009001"
	g, _ := s.Model().Table("GROUP").Get(theo)
	was, _ := s.Model().Table("THEME").Get(g["theme"])
	fields := map[string]string{"theme": was["id"], "name": was["name"], "design": was["design"], "event": theo}
	if rec := saveThemeDesign(t, s, pics, maya, fields, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("an event with a save in place: %d %s", rec.Code, rec.Body)
	}
	fields["copy"] = "yes"
	if rec := saveThemeDesign(t, s, pics, s.Model().addressOf(guest), fields, nil); rec.Code == http.StatusOK {
		t.Error("someone who doesn't host the invitation moved it to their copy")
	}
	copied := savedTheme(t, saveThemeDesign(t, s, pics, maya, fields, nil))
	if g, _ := s.Model().Table("GROUP").Get(theo); g["theme"] != copied {
		t.Errorf("the invitation's theme is %s, want the copy %s", g["theme"], copied)
	}
	if again, _ := s.Model().Table("THEME").Get(was["id"]); again["design"] != was["design"] {
		t.Error("the copy changed the theme it was copied from")
	}
	area, _ := s.Model().Table("THEME").Get(areaTheme)
	picked := savedTheme(t, saveThemeDesign(t, s, pics, maya, map[string]string{"theme": areaTheme, "name": area["name"], "design": area["design"], "event": theo, "copy": "yes"}, nil))
	if g, _ := s.Model().Table("GROUP").Get(theo); g["theme"] != picked {
		t.Errorf("a copy of a theme picked in the editor but not yet saved left the invitation on %s, want %s", g["theme"], picked)
	}
}

func TestAnInlinePictureKeepsClearOfTheThemesOwnNames(t *testing.T) {
	s := sample(t)
	pics := newPictures(s)
	ids, err := Write(context.Background(), s, access.System(setupEnv.System), setupEnv, Batch{Batch: []Edit{
		{Insert: "THEME", As: "t", Row: map[string]any{"key": "mine", "name": "Mine", "design": `{"page": {"backdrop": "url(\"inline-1.png\") center / cover, #112233"}}`, "added_by": parent}},
		{Insert: "THEME_PICTURE", Row: map[string]any{"theme": "@t", "name": "inline-1.png", "original": "cnt00000009203", "picture": "cnt00000009203"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	inline := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 6))
	design := `{"page": {"backdrop": "url(\"inline-1.png\") center / cover, #112233"}, "card": {"art": "url(\"` + inline + `\") center / cover"}}`
	for _, copy := range []string{"yes", ""} {
		fields := map[string]string{"theme": ids[0], "name": "Mine", "design": design, "copy": copy}
		as := s.Model().addressOf(parent)
		if copy == "" {
			as = maya
		}
		saved := savedTheme(t, saveThemeDesign(t, s, pics, as, fields, nil))
		row, _ := s.Model().Table("THEME").Get(saved)
		d, _ := storedDesign(row["design"])
		if art := designValue(d, "card.art"); !strings.Contains(art, `url("inline-2.png")`) {
			t.Errorf("copy %q: the new inline picture is named in %s", copy, art)
		}
		byName := map[string]string{}
		for _, p := range s.Model().Table("THEME_PICTURE").Referencing("theme", saved) {
			byName[p["name"]] = p["original"]
		}
		if byName["inline-1.png"] != "cnt00000009203" || byName["inline-2.png"] == "" || byName["inline-2.png"] == "cnt00000009203" {
			t.Errorf("copy %q: the theme's pictures are %v", copy, byName)
		}
	}
}

func TestTheAnswersMailSpeaksInTheThemesWords(t *testing.T) {
	iv, _, _, group := queuedInvitations(t, parent)
	larp, _ := iv.s.Model().Table("THEME").Get(larpTheme)
	apply(t, iv.s, []Edit{
		{Set: larpTheme, Cells: map[string]any{"design": withWords(t, larp["design"], map[string]any{"none": "Awaiting the raven"})}},
		{Set: group, Cells: map[string]any{"theme": larpTheme}},
	})
	m := iv.s.Model()
	g, _ := m.Table("GROUP").Get(group)
	msg, err := iv.note(m, g, map[string]string{"subject": "Bring a cloak"}, staff, parent, "It will be cold.", "https://gather.test"+g["path"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.UnescapeString(msg.HTML), "Awaiting the raven") || strings.Contains(msg.HTML, "No response yet") {
		t.Errorf("the answers mail doesn't speak in the theme's words: %s", msg.Text)
	}
}
