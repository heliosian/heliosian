package db

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"maps"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

type droppedCase struct {
	name  string
	files map[string][]byte
}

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

func themeWith(path []string, value any) map[string]any {
	theme := map[string]any{"key": "mine", "name": "Mine"}
	at := theme
	for _, k := range path[:len(path)-1] {
		inner, ok := at[k].(map[string]any)
		if !ok {
			inner = map[string]any{}
			at[k] = inner
		}
		at = inner
	}
	at[path[len(path)-1]] = value
	return theme
}

func pngHeader(width, height uint32) []byte {
	ihdr := []byte("IHDR")
	ihdr = binary.BigEndian.AppendUint32(ihdr, width)
	ihdr = binary.BigEndian.AppendUint32(ihdr, height)
	ihdr = append(ihdr, 8, 2, 0, 0, 0)
	out := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d")
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}

func droppedCases(t *testing.T) []droppedCase {
	cases := []droppedCase{}
	theme := func(name string, value map[string]any, pictures map[string][]byte) {
		cases = append(cases, droppedCase{name, themeFiles(value, pictures)})
	}
	raw := func(name string, files map[string][]byte) {
		cases = append(cases, droppedCase{name, files})
	}
	values := []any{"", "zzz", "none", "ink", "#123456", "3deg", "{nope}", "{day} {names}", `url("https://x.test/a.png")`, `url("gone.png")`, `url(a/b.png)`, 5, true, nil, []any{}, []any{"a"}, []any{""}, []any{nil}, []any{1}, map[string]any{}, map[string]any{"zzz": "a"}}
	for _, path := range settingPaths(themeBase, nil) {
		at := strings.Join(path, ".")
		for _, value := range values {
			written, _ := json.Marshal(value)
			theme(at+" = "+string(written), themeWith(path, value), nil)
		}
		last := path[len(path)-1]
		for _, wrong := range []string{strings.ToUpper(last[:1]) + last[1:], last + "x", "constructor"} {
			theme(at+" spelled "+wrong, themeWith(append(slices.Clone(path[:len(path)-1]), wrong), "#123456"), nil)
		}
	}
	for _, field := range []string{"key", "name", "blurb"} {
		for i, value := range []any{"", "ok", "Not A Key", 5, nil, []any{}, strings.Repeat("a", 50001)} {
			theme(fmt.Sprintf("%s value %d", field, i), themeWith([]string{field}, value), nil)
		}
	}
	theme("no key", map[string]any{"name": "Mine"}, nil)
	theme("no name", map[string]any{"key": "mine"}, nil)
	theme("another format", map[string]any{"name": "Golf", "version": "1.0", "colors": map[string]any{"navy": "#1D4B73"}}, nil)

	good := []byte(`{"key":"mine","name":"Mine","card":{"art":"url(\"a.png\")"}}`)
	picture := pngOf(t, 8)
	raw("nothing", map[string][]byte{"notes.txt": []byte("hello")})
	raw("not json", map[string][]byte{"theme.json": []byte("{")})
	raw("a list", map[string][]byte{"theme.json": []byte("[]")})
	raw("null", map[string][]byte{"theme.json": []byte("null")})
	raw("a byte order mark", map[string][]byte{"theme.json": []byte("\ufeff" + `{"key":"mine","name":"Mine"}`)})
	raw("another name", map[string][]byte{"My theme.JSON": good, "a.png": picture})
	raw("two files", map[string][]byte{"a.json": good, "b.json": good, "a.png": picture})
	raw("theme.json beside another", map[string][]byte{"theme.json": good, "b.json": []byte("{"), "a.png": picture})
	raw("a picture", map[string][]byte{"theme.json": good, "a.png": picture})
	raw("a missing picture", map[string][]byte{"theme.json": good})
	raw("text for a picture", map[string][]byte{"theme.json": good, "a.png": []byte("hello")})
	raw("a broken picture", map[string][]byte{"theme.json": good, "a.png": picture[:12]})
	raw("a huge picture", map[string][]byte{"theme.json": good, "a.png": pngHeader(20000, 20000)})
	raw("a picture with no extension", map[string][]byte{"theme.json": []byte(`{"key":"mine","name":"Mine","card":{"art":"url(a)"}}`), "a": picture})
	raw("a zip", map[string][]byte{"mine.zip": zipOf(t, map[string][]byte{"mine/Golf theme.json": good, "mine/a.png": picture, "__MACOSX/mine/._Golf theme.json": []byte("x"), "mine/.hidden.json": []byte("x")})})
	raw("a zip with two pictures of one name", map[string][]byte{"mine.zip": zipOf(t, map[string][]byte{"theme.json": good, "one/a.png": picture, "two/a.png": pngOf(t, 9)})})
	raw("a zip with no theme", map[string][]byte{"mine.zip": zipOf(t, map[string][]byte{"a.png": picture})})

	art := func(name, address string) {
		theme(name, themeWith([]string{"card", "art"}, `url("`+address+`")`), nil)
	}
	art("an inline picture", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(picture))
	art("a long inline picture", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(append(slices.Clone(picture), make([]byte, 60000)...)))
	art("an inline huge picture", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngHeader(20000, 20000)))
	art("bad base64", "data:image/png;base64,abc")
	art("no comma", "data:image/png")
	art("a bare percent sign", "data:image/svg+xml,%3Csvg width='100%'/%3E")
	art("an inline drawing", "data:image/svg+xml,%3Csvg/%3E")
	art("a long drawing", "data:image/svg+xml,"+strings.Repeat("a", 50000))
	art("a drawing long once stored", "data:image/svg+xml,"+strings.Repeat("<>", 5000))
	art("a long drawing of wide characters", "data:image/svg+xml,"+strings.Repeat("✦", 30000))
	return cases
}

func uploadRefusal(t *testing.T, files map[string][]byte) error {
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
	_, err := readThemeUpload(r)
	return err
}

func TestTheKitsPreviewRefusesWhatTheUploadRefuses(t *testing.T) {
	t.Chdir("../..")
	page, err := themePreview()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "preview.html")
	if err := os.WriteFile(file, page, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := droppedCases(t)
	dropped := []map[string][]byte{}
	for _, c := range cases {
		dropped = append(dropped, c.files)
	}
	input, err := json.Marshal(dropped)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := chromedp.NewContext(context.Background())
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	script := `(async cases => {
		const out = [];
		for (const files of cases) {
			const dropped = Object.entries(files).map(([name, content]) => new File([Uint8Array.from(atob(content), c => c.charCodeAt(0))], name));
			out.push((await inspect(dropped)).problems);
		}
		return out;
	})(` + string(input) + `)`
	var previewed [][]string
	await := func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }
	if err := chromedp.Run(ctx, chromedp.Navigate("file://"+file), chromedp.Evaluate(script, &previewed, await)); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		refused := uploadRefusal(t, c.files)
		if (refused == nil) != (len(previewed[i]) == 0) {
			t.Errorf("%s: the upload says %v, the preview says %q", c.name, refused, previewed[i])
		}
	}
}

func TestTheKitsReadmeNamesEverySettingAndChoice(t *testing.T) {
	readme, err := os.ReadFile("../../web/gather/themekit/README.md")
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
		if !strings.Contains(string(readme), "`"+name+"`") {
			t.Errorf("the kit's README never names `%s`", name)
		}
	}
}
