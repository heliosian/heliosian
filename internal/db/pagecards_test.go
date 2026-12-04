package db

import (
	"net/http"
	"slices"
	"testing"

	"heliosian/internal/blob"
	"heliosian/internal/sharecard"
	"heliosian/internal/testkit"
)

func TestPageText(t *testing.T) {
	got := pageText("## Galaxy sponsors\n- **Half Moon Bay Bakery** - [dessert](https://example.org)\n> [!button] [Donate](/host)\n\n| Time | Activity |\n|---|---|\n| 5:30 | Doors open |\n| | Drinks |\n\nBring a *jacket*.\nIt gets cold.")
	want := []sharecard.Passage{
		{Text: "Galaxy sponsors", Heading: true},
		{Text: "• Half Moon Bay Bakery - dessert"},
		{Text: "5:30  ·  Doors open"},
		{Text: "Drinks"},
		{Text: "Bring a jacket."},
		{Text: "It gets cold."},
	}
	if !slices.Equal(got, want) {
		t.Errorf("pageText = %+v, want %+v", got, want)
	}
	if got := pageBlurb(want); got != "Galaxy sponsors. Half Moon Bay Bakery - dessert. 5:30 · Doors open. Drinks. Bring a jacket. It gets cold." {
		t.Errorf("pageBlurb = %q", got)
	}
}

func TestPagesPreviewThemselves(t *testing.T) {
	s := sample(t)
	pictureFreeGala(t, s)
	apply(t, s, []Edit{{Set: gala, Cells: map[string]any{"visible_to": "grp00000000004"}}})
	pages := partyPagesOf(s, blob.NewMemoryBucket())
	mux := http.NewServeMux()
	pages.Register(mux)
	t.Chdir("../..")
	const childcare, sponsors = "ipg00000009101", "cpg00000000001"
	testkit.Previews(t, pages.PreviewHead,
		testkit.Preview{URL: "https://celebrate.heliosian.com/?page=" + childcare, Want: []string{
			`og:title" content="Onsite childcare"`, `og:url" content="https://celebrate.heliosian.com/?page=` + childcare + `"`,
			`og:description" content="Bring your junior space explorers`,
			`og:image" content="https://celebrate.heliosian.com/open/share/` + childcare + `.png"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/sponsors", Want: []string{
			`og:title" content="Our Sponsors"`, `og:image" content="https://celebrate.heliosian.com/open/share/` + sponsors + `.png"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/celebrations/" + celebration + "/sponsors", Want: []string{`og:title" content="Our Sponsors"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/parties", Want: []string{
			`og:title" content="Fun(d)raiser Parties"`, `og:description" content="Take tickets to Taco Night."`,
			`og:image" content="https://celebrate.heliosian.com/open/share/` + celebration + `-parties.png"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/host", Want: []string{
			`og:title" content="Donate a Party"`, `og:image" content="https://celebrate.heliosian.com/open/share/` + celebration + `-host.png"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/?page=ipg00000009001", Want: []string{`og:title" content="Greetings, Earthlings"`}},
	)
	testkit.Cards(t, mux, []string{"/open/share/" + childcare + ".png", "/open/share/" + sponsors + ".png", "/open/share/" + celebration + "-parties.png", "/open/share/" + celebration + "-host.png"},
		"/open/share/ipg00000009001.png", "/open/share/"+celebration+"-nothing.png", "/open/share/"+tacoNight+"-parties.png")
	apply(t, s, []Edit{{Set: sponsors, Cells: map[string]any{"audience": "private"}}, {Set: tacoNight, Cells: map[string]any{"visible_to": ""}}})
	testkit.Previews(t, pages.PreviewHead,
		testkit.Preview{URL: "https://celebrate.heliosian.com/sponsors", Want: []string{`og:title" content="Greetings, Earthlings"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/celebrations/" + celebration + "/sponsors", Want: []string{`og:title" content="Greetings, Earthlings"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/parties", Want: []string{`og:description" content="` + partiesAbout + `"`}})
	testkit.Cards(t, mux, nil, "/open/share/"+sponsors+".png")
	apply(t, s, []Edit{{Set: celebration, Cells: map[string]any{"visible_to": ""}}})
	testkit.Previews(t, pages.PreviewHead,
		testkit.Preview{URL: "https://celebrate.heliosian.com/?page=" + childcare, Want: []string{`og:title" content="Greetings, Earthlings"`}},
		testkit.Preview{URL: "https://celebrate.heliosian.com/celebrations/" + celebration + "/volunteer", Want: []string{`og:title" content="Greetings, Earthlings"`}})
	testkit.Cards(t, mux, nil, "/open/share/"+childcare+".png", "/open/share/cpg00000000002.png", "/open/share/"+celebration+"-host.png")
}
