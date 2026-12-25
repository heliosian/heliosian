package db

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAThemeIsAnsweredOnceHoweverOftenItIsAsked(t *testing.T) {
	s := sample(t)
	first, second := s.Model().Table("THEME").All()[0]["id"], s.Model().Table("THEME").All()[1]["id"]
	open := http.NewServeMux()
	NewInvitationArt(newPictures(s)).RegisterThemes(open)
	rec := httptest.NewRecorder()
	open.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/open/themes?ids="+second+strings.Repeat(","+first+","+second, 100), nil))
	var out struct {
		Themes []shownTheme `json:"themes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("the themes answer %d: %v", rec.Code, err)
	}
	got := []any{}
	for _, theme := range out.Themes {
		got = append(got, theme.Design["id"])
	}
	if len(got) != 2 || got[0] != second || got[1] != first {
		t.Errorf("two themes asked for a hundred times answer %d designs: %v", len(got), got)
	}
}

func TestAnOutsideGuestsNotesToTheHostsAreLimited(t *testing.T) {
	h := newInviteHarness(t)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone from outside: %d %s", rec.Code, rec.Body)
	}
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"auto_invite": true}}})
	h.mailTo("coach@example.net", "You're invited")
	path := "/open/ext/" + h.copyOf(h.s.Model().personAt("coach@example.net"))["token"]
	note := func(text string) int {
		return h.do("", http.MethodPost, path+"/comment", map[string]string{"text": text}).Code
	}
	if got := note(""); got != http.StatusBadRequest {
		t.Errorf("a blank note answers %d", got)
	}
	for range visitorPerAddress {
		if got := note("Can I bring the banner?"); got != http.StatusNoContent {
			t.Fatalf("a note within the limit answers %d", got)
		}
	}
	if got := note("And again"); got != http.StatusTooManyRequests {
		t.Errorf("a note past the limit answers %d", got)
	}
	if got := len(h.s.Model().Table("COMMENT").Referencing("group", h.event)); got != visitorPerAddress {
		t.Errorf("the event holds %d notes, want %d", got, visitorPerAddress)
	}
	if rec := h.do("", http.MethodPost, path, map[string]string{"answer": "yes"}); rec.Code != http.StatusNoContent {
		t.Errorf("the guest's own answer after too many notes: %d %s", rec.Code, rec.Body)
	}
}

func TestAnOutsideGuestsLinkMakesOnlySoManyPeople(t *testing.T) {
	h := newInviteHarness(t)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone from outside: %d %s", rec.Code, rec.Body)
	}
	linkOf := func(address string) string {
		return "/open/ext/" + h.copyOf(h.s.Model().personAt(address))["token"] + "/guest"
	}
	coach := linkOf("coach@example.net")
	said := ""
	bring := func(link, name, email string) int {
		rec := h.do("", http.MethodPost, link, map[string]string{"name": name, "email": email})
		said = rec.Body.String()
		return rec.Code
	}
	people := h.s.Model().Table("PERSON").Len()
	if got := bring(coach, "Kim", "kim@example.net"); got != http.StatusNoContent {
		t.Fatalf("the first guest answers %d", got)
	}
	if got := bring(linkOf("kim@example.net"), "Lee", "lee@example.net"); got != http.StatusNoContent {
		t.Fatalf("a brought guest's own guest answers %d", got)
	}
	links := []string{coach, linkOf("kim@example.net"), linkOf("lee@example.net")}
	for i := 2; i < visitorPeople; i++ {
		if got := bring(links[i%2], fmt.Sprintf("Friend %d", i), ""); got != http.StatusNoContent {
			t.Fatalf("guest %d within the limit answers %d", i, got)
		}
	}
	for i, link := range links {
		if got := bring(link, "One more", ""); got != http.StatusForbidden || !strings.Contains(said, "you and the guests you came with have already added 20 people") {
			t.Errorf("a guest past the limit through link %d, the last of which brought nobody, answers %d %s", i, got, said)
		}
	}
	lee := h.s.Model().personAt("lee@example.net")
	if rec := h.do("", http.MethodDelete, links[1], map[string]string{"key": lee}); rec.Code != http.StatusNoContent {
		t.Fatalf("taking a guest back: %d %s", rec.Code, rec.Body)
	}
	if got := bring(links[1], "One more", ""); got != http.StatusForbidden {
		t.Errorf("a guest past the limit, after taking one back, answers %d", got)
	}
	if got := bring(links[1], "Lee", "lee@example.net"); got != http.StatusNoContent || !h.s.Model().onList(h.group(), lee) {
		t.Errorf("bringing back a guest already made answers %d", got)
	}
	if got := h.s.Model().Table("PERSON").Len() - people; got != visitorPeople {
		t.Errorf("the links made %d people, want %d", got, visitorPeople)
	}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Sam", "email": "sam@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone else: %d %s", rec.Code, rec.Body)
	}
	if got := bring(linkOf("sam@example.net"), "Sam's friend", ""); got != http.StatusNoContent {
		t.Errorf("another guest of the hosts' brings someone: %d", got)
	}
}

func TestAnOutsideGuestsAnswersAreLimited(t *testing.T) {
	h := newInviteHarness(t)
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.org"}, {"name": "Sam", "email": "sam@example.org"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds two people from outside: %d %s", rec.Code, rec.Body)
	}
	linkOf := func(address string) string {
		return "/open/ext/" + h.copyOf(h.s.Model().personAt(address))["token"]
	}
	coach := linkOf("coach@example.org")
	if rec := h.do("", http.MethodPost, coach+"/guest", map[string]string{"name": "Kim", "email": "kim@example.org"}); rec.Code != http.StatusNoContent {
		t.Fatalf("the coach brings a guest: %d %s", rec.Code, rec.Body)
	}
	links := []string{coach, linkOf("kim@example.org")}
	answer := func(link, word string) int {
		return h.do("", http.MethodPost, link, map[string]string{"answer": word}).Code
	}
	for i := range visitorAnswers {
		if got := answer(links[i%2], []string{"yes", "no"}[i/2%2]); got != http.StatusNoContent {
			t.Fatalf("answer %d within the limit answers %d", i, got)
		}
	}
	for i, link := range links {
		if got := answer(link, "yes"); got != http.StatusTooManyRequests {
			t.Errorf("an answer past the limit through link %d answers %d", i, got)
		}
	}
	if got := answer(linkOf("sam@example.org"), "yes"); got != http.StatusNoContent {
		t.Errorf("another guest of the hosts' answers %d", got)
	}
	replied := func(address, standing string) string {
		person := h.s.Model().personAt(address)
		to := "when+" + hex.EncodeToString([]byte(h.copyOf(person)["token"])) + "@reply.heliosian.com"
		if got := h.reply(to, address, h.event+whenUID, standing); got != http.StatusOK {
			t.Fatalf("a calendar reply from %s answers %d", address, got)
		}
		return h.s.Model().answerOf(h.group(), person)
	}
	if got := replied("kim@example.org", "ACCEPTED"); got != "no" {
		t.Errorf("a calendar reply past the limit records %q", got)
	}
	if got := replied("sam@example.org", "DECLINED"); got != "no" {
		t.Errorf("a calendar reply within the limit records %q", got)
	}
	for range visitorAnswers {
		replied("sam@example.org", "ACCEPTED")
	}
	if got := replied("sam@example.org", "DECLINED"); got != "yes" {
		t.Errorf("one more of many calendar replies records %q", got)
	}
}

func TestASignedOutRSVPAnswersAQuestionOnce(t *testing.T) {
	h := newVisitorHarness(t)
	diet := h.question("Any dietary needs?")
	rsvp := func(replies ...map[string]string) int {
		return h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes", "guests": []map[string]any{{"name": "Lee"}}, "replies": replies}).Code
	}
	mine, lees := map[string]string{"question": diet, "value": "None"}, map[string]string{"question": diet, "person": "guest0", "value": "Nuts"}
	for range 2 {
		if got := rsvp(mine, lees); got != http.StatusOK {
			t.Fatalf("an answer for each person answers %d", got)
		}
	}
	if got := rsvp(mine, lees, mine); got != http.StatusBadRequest {
		t.Errorf("the same question twice for one person answers %d", got)
	}
}

func TestASignedOutRSVPHoldsOnlySoManyEdits(t *testing.T) {
	h := newVisitorHarness(t)
	asked := []Edit{}
	for i := range batchEdits / 20 {
		asked = append(asked, Edit{Insert: "QUESTION", Row: map[string]any{"group": gala, "order": "c", "text": fmt.Sprint("Question ", i), "kind": "text", "asked": "everyone"}})
	}
	guests, replies := []map[string]any{}, []map[string]string{}
	questions := apply(t, h.s, asked)
	for i := range 20 - 1 {
		guests = append(guests, map[string]any{"name": fmt.Sprint("Guest ", i)})
		for _, q := range questions {
			replies = append(replies, map[string]string{"question": q, "person": fmt.Sprint("guest", i), "value": "a"})
		}
	}
	people := h.s.Model().Table("PERSON").Len()
	for _, q := range questions {
		replies = append(replies, map[string]string{"question": q, "value": "a"})
	}
	rec := h.post(map[string]any{"name": "Sam Rivera", "email": "sam@example.com", "answer": "yes", "guests": guests, "replies": replies})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at most 2000 edits") {
		t.Errorf("an RSVP of %d answers answers %d %s", len(replies), rec.Code, rec.Body)
	}
	if got := h.s.Model().Table("PERSON").Len(); got != people {
		t.Errorf("the refused RSVP left %d people", got-people)
	}
}

func TestAMembersRequestHoldsOnlySoManyEdits(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Insert: "MEMBER", Row: map[string]any{"group": h.group()["managed_by"], "person": parent, "member": "yes"}}})
	people, members := h.s.Model().Table("PERSON").Len(), h.s.Model().Table("MEMBER").Len()
	add := func(guests []map[string]string) *httptest.ResponseRecorder {
		return h.do(h.s.Model().addressOf(parent), http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "answer": "yes", "people": guests})
	}
	named := []map[string]string{}
	for i := range batchEdits / 3 {
		named = append(named, map[string]string{"name": fmt.Sprint("Guest ", i)})
	}
	if rec := add(append(named, map[string]string{"name": "One more"})); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at most 2000 edits") {
		t.Errorf("a host adding too many at once answers %d %s", rec.Code, rec.Body)
	}
	if got := h.s.Model().Table("PERSON").Len(); got != people {
		t.Errorf("the refused request left %d people", got-people)
	}
	again := []map[string]string{}
	for range 5000 {
		again = append(again, map[string]string{"person": student})
	}
	if rec := add(again); rec.Code != http.StatusOK {
		t.Errorf("naming one person many times answers %d %s", rec.Code, rec.Body)
	}
	if got := h.s.Model().Table("MEMBER").Len() - members; got != 2 {
		t.Errorf("one person named many times makes %d memberships, not a place and an answer", got)
	}
}

func TestAnOutsideGuestsNameIsShortHoweverItArrives(t *testing.T) {
	const refusal = "a guest's name is at most 200 characters"
	long := strings.Repeat("😀", guestNameMax+1)
	v := newVisitorHarness(t)
	people := v.s.Model().Table("PERSON").Len()
	for what, order := range map[string]map[string]any{
		"their own name": {"name": long, "email": "a@example.org", "answer": "yes"},
		"a guest's name": {"name": "Ada", "email": "b@example.org", "answer": "yes", "guests": []map[string]any{{"name": long}}},
	} {
		if rec := v.post(order); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), refusal) {
			t.Errorf("%s typed signed out answers %d %.100s", what, rec.Code, rec.Body)
		}
	}
	if got := v.s.Model().Table("PERSON").Len(); got != people {
		t.Errorf("the refused names made %d people", got-people)
	}
	if rec := v.post(map[string]any{"name": strings.Repeat("é", guestNameMax), "email": "c@example.org", "answer": "yes"}); rec.Code != http.StatusOK {
		t.Errorf("a name at the limit answers %d %s", rec.Code, rec.Body)
	}

	h := newInviteHarness(t)
	h.setup([]Edit{{Set: h.event, Cells: map[string]any{"join": "others"}}})
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone from outside: %d %s", rec.Code, rec.Body)
	}
	path := "/open/ext/" + h.copyOf(h.s.Model().personAt("coach@example.net"))["token"] + "/guest"
	for name, want := range map[string]int{long: http.StatusBadRequest, "Lee": http.StatusNoContent} {
		if rec := h.do("", http.MethodPost, path, map[string]string{"name": name}); rec.Code != want {
			t.Errorf("a guest's link adding %.20s answers %d %.100s, want %d", name, rec.Code, rec.Body, want)
		}
	}
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "people": []map[string]string{{"name": long}}}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), refusal) {
		t.Errorf("a host adding a long name answers %d %.100s", rec.Code, rec.Body)
	}
}

func TestAGuestsAnswerIsMeasuredAsASheetMeasuresIt(t *testing.T) {
	h := newInviteHarness(t)
	h.setup([]Edit{{Insert: "QUESTION", Row: map[string]any{"group": h.event, "order": "a", "text": "Any dietary needs?", "kind": "text", "asked": "everyone"}}})
	if rec := h.do(maya, http.MethodPost, "/api/do/add-guests", map[string]any{"group": h.event, "send": true, "people": []map[string]string{{"name": "Coach Pat", "email": "coach@example.net"}}}); rec.Code != http.StatusOK {
		t.Fatalf("the host adds someone from outside: %d %s", rec.Code, rec.Body)
	}
	coach := h.s.Model().personAt("coach@example.net")
	path := "/open/ext/" + h.copyOf(coach)["token"] + "/reply"
	reply := map[string]string{"question": h.s.Model().Table("QUESTION").Referencing("group", h.event)[0]["id"], "person": coach}
	for size, want := range map[int]int{25_000: http.StatusNoContent, 25_001: http.StatusBadRequest} {
		reply["value"] = strings.Repeat("😀", size)
		if rec := h.do("", http.MethodPost, path, reply); rec.Code != want {
			t.Errorf("an answer of %d emoji answers %d %.100s, want %d", size, rec.Code, rec.Body, want)
		}
	}
}
