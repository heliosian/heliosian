package db

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"heliosian/internal/access"
)

func TestPublicListingsLeaveOutWhatIsHidden(t *testing.T) {
	s := sample(t)
	made := apply(t, s, []Edit{{Set: celebration, Cells: map[string]any{"invitation": ""}}, {Insert: "GROUP", Row: map[string]any{
		"kind": "party", "name": "Surprise Send-off", "parent": celebration, "status": "open", "join": "direct", "visible_to": s.Model().slugGroup("everyone"), "start": "2099-01-01 18:00",
	}}})
	pics := newPictures(s)
	saved := func(page wikiPage) string {
		t.Helper()
		id, _, err := saveWiki(context.Background(), s, pics, access.Actor{Email: "test"}, Env{Viewer: parent, Now: testNow}, page)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	section := saved(wikiPage{Name: "Field Trips", Body: "Trips."})
	saved(wikiPage{Parent: section, Name: "Museums", Body: "Downtown."})
	draft := saved(wikiPage{Parent: section, Name: "Unannounced Trip", Body: "Soon."})
	t.Chdir("../..")
	wiki := NewWikiShare(s, pics, func() string { return "Helios Wiki" })
	names := func() (party, page bool) {
		front := partyPagesOf(s, pics.bucket).PreviewHead(httptest.NewRequest("GET", "https://celebrate.heliosian.com/", nil))
		return strings.Contains(front, "Surprise Send-off"), strings.Contains(wiki.PreviewHead(httptest.NewRequest("GET", "https://wiki.heliosian.com/p/"+section, nil)), "Unannounced Trip")
	}
	if party, page := names(); !party || !page {
		t.Fatalf("before anything is hidden, the previews name the party: %v, the page: %v", party, page)
	}
	apply(t, s, []Edit{{Set: made[1], Cells: map[string]any{"visible_to": ""}}, {Set: draft, Cells: map[string]any{"hidden": true}}})
	if party, page := names(); party || page {
		t.Errorf("once hidden, the public previews still name the party: %v, the page: %v", party, page)
	}
}
