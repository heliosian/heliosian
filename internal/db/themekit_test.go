package db

import (
	"bytes"
	"maps"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func settingPaths(section map[string]any, at []string) [][]string {
	out := [][]string{}
	for _, k := range slices.Sorted(maps.Keys(section)) {
		here := append(slices.Clone(at), k)
		out = append(out, here)
		if inner, ok := section[k].(map[string]any); ok {
			out = append(out, settingPaths(inner, here)...)
		}
	}
	return out
}

func readUpload(t *testing.T, files map[string][]byte) (themeUpload, error) {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	for name, content := range files {
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		part.Write(content)
	}
	form.Close()
	r := httptest.NewRequest("POST", "/api/do/theme", body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	if err := r.ParseMultipartForm(formMemory); err != nil {
		t.Fatal(err)
	}
	return readThemeUpload(r)
}

var kitJSON = regexp.MustCompile("(?s)```json\n(.*?)\n```")

func TestEveryThemeTheKitShowsUploads(t *testing.T) {
	t.Chdir("../..")
	text, err := themeKitText()
	if err != nil {
		t.Fatal(err)
	}
	_, examples, ok := strings.Cut(string(text), "\n## Examples\n")
	if !ok {
		t.Fatal("the kit has no Examples section")
	}
	found := kitJSON.FindAllStringSubmatch(examples, -1)
	if len(found) != 3 {
		t.Fatalf("the kit shows %d example themes, not 3", len(found))
	}
	for _, m := range found {
		d, err := storedDesign(m[1])
		if err != nil {
			t.Fatal(err)
		}
		names, err := pictureNames(d)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{"theme.json": []byte(m[1])}
		for _, name := range names {
			files[name] = pngOf(t, 8)
		}
		if _, err := readUpload(t, files); err != nil {
			t.Errorf("%s: %v", d["key"], err)
		}
	}
	if !strings.Contains(string(text), `"emailFor": "This invitation is for {names}.`) || strings.Contains(string(text), "{{") {
		t.Error("the kit's standard or examples are not filled in")
	}
}

func TestTheKitsBackdropSnippetUploads(t *testing.T) {
	kit, err := os.ReadFile("../../web/gather/themekit/kit.md")
	if err != nil {
		t.Fatal(err)
	}
	page := regexp.MustCompile(`\n\s*("page": \{"backdrop": .*backdrop\.png.*\})\n`).FindStringSubmatch(string(kit))
	if page == nil {
		t.Fatal("the kit shows no backdrop")
	}
	theme := `{"key": "mine", "name": "Mine", ` + page[1] + `}`
	if _, err := readUpload(t, map[string][]byte{"theme.json": []byte(theme), "backdrop.png": pngOf(t, 8)}); err != nil {
		t.Errorf("the backdrop example: %v", err)
	}
}

func TestTheKitNamesEverySettingAndChoice(t *testing.T) {
	kit, err := os.ReadFile("../../web/gather/themekit/kit.md")
	if err != nil {
		t.Fatal(err)
	}
	named := slices.Concat(themeOwnFields, sealShapes, cardAligns, cardDetails, themeMailPaths)
	for _, path := range settingPaths(themeBase, nil) {
		named = append(named, path[len(path)-1])
	}
	for _, part := range dateParts {
		named = append(named, "{"+part+"}")
	}
	for _, name := range named {
		if !strings.Contains(string(kit), "`"+name+"`") {
			t.Errorf("the kit never names `%s`", name)
		}
	}
}

func TestAThemeTakesALonePictureForTheOneItNames(t *testing.T) {
	theme := []byte(`{"key":"mine","name":"Mine","page":{"backdrop":"url(\"backdrop.png\") center / cover, #102030"}}`)
	got, err := readUpload(t, map[string][]byte{"theme.json": theme, "ChatGPT Image Dec 13, 2026.png": pngOf(t, 8)})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.pictures["backdrop.png"]; !ok || len(got.pictures) != 1 {
		t.Errorf("pictures %v", slices.Collect(maps.Keys(got.pictures)))
	}
	two := []byte(`{"key":"mine","name":"Mine","page":{"backdrop":"url(\"backdrop.png\") center / cover, #102030"},"card":{"art":"url(\"corner.png\")"}}`)
	if _, err := readUpload(t, map[string][]byte{"theme.json": two, "image.png": pngOf(t, 8)}); err == nil {
		t.Error("one picture filled two missing names")
	}
	if _, err := readUpload(t, map[string][]byte{"theme.json": theme, "a.png": pngOf(t, 8), "b.png": pngOf(t, 9)}); err == nil {
		t.Error("one of two unnamed pictures filled the missing name")
	}
}

func TestAThemeRefusesWebAddressesInCapitals(t *testing.T) {
	for _, art := range []string{`URL("https://x.test/a.png")`, `Url(https://x.test/a.png)`, `URL("a/b.png")`} {
		theme := []byte(`{"key":"mine","name":"Mine","card":{"art":` + strconv.Quote(art) + `}}`)
		if _, err := readUpload(t, map[string][]byte{"theme.json": theme}); err == nil {
			t.Errorf("%s uploaded", art)
		}
	}
}
