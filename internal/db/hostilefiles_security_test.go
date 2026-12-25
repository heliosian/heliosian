package db

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	"heliosian/internal/blob"
	"heliosian/internal/intercept"
	"heliosian/internal/parallel"
	"heliosian/internal/testkit"
)

func pdfOfTree(count, pages int, kid, tree string) []byte {
	refs, objects := []string{kid}, []string{}
	for i := range pages {
		refs = append(refs, fmt.Sprintf("%d 0 R", i+4))
		objects = append(objects, fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R >>\nendobj\n", i+4))
	}
	kids := "[" + strings.Join(refs, " ") + "]"
	return fmt.Appendf(nil, "%%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Count %d %s >>\nendobj\n3 0 obj\n%s\nendobj\n%strailer\n<< /Root 1 0 R /Size %d >>\nstartxref\n0\n%%%%EOF\n",
		count, strings.ReplaceAll(tree, "KIDS", kids), kids, strings.Join(objects, ""), pages+4)
}

func TestAHostilePDFIsReadOnceAndFailsAlone(t *testing.T) {
	intercept.Install(intercept.ClaudeHost, testkit.ClaudeReplying(func(string) string { return "# Supply list" }))
	const plain = "/Kids KIDS /MediaBox [0 0 9 9]"
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	x := &Extractor{s: s, bucket: bucket, asked: map[string]int{}}
	edits := []Edit{}
	pdfs := [][]byte{
		pdfOfTree(30, 30, "2 0 R", plain),
		pdfOfTree(500_000_000, 1, "", plain),
		pdfOfTree(30, pdfObjects+1, "", plain),
		pdfOfTree(30, 30, "", "/Kids KIDS"),
		pdfOfTree(30, 30, "2 0 R", "/Kids 3 0 R /MediaBox [0 0 9 9]"),
		pdfOfTree(30, 30, "", plain),
	}
	for i, pdf := range pdfs {
		name := fmt.Sprintf("a%d", i)
		if _, err := bucket.Put(t.Context(), "content/"+name, pdfType, pdf, 0); err != nil {
			t.Fatal(err)
		}
		edits = append(edits,
			Edit{Insert: "CONTENT", As: name, Row: map[string]any{"hash": name, "blob": "content/" + name, "mime": pdfType, "size": fmt.Sprint(len(pdf))}},
			Edit{Insert: "DOCUMENT", Row: map[string]any{"kind": "file", "content": "@" + name, "url": "https://example.org/" + name}})
	}
	ids := apply(t, s, edits)
	for i, want := range []string{"circular page tree", "claims 500000000 pages", "holds more than", "panic: runtime error"} {
		err := parallel.Caught(func() error {
			pages, err := readPDFPages(t.Context(), pdfs[i])
			if err != nil {
				return err
			}
			_, err = pages.ranges(t.Context())
			return err
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("pdf %d answers %v, want %q", i, err, want)
		}
		id := ids[2*i+1]
		if err := x.read(id); err != nil {
			t.Errorf("pdf %d is left to be read again: %v", i, err)
		}
		if doc, _ := s.Model().Table("DOCUMENT").Get(id); doc["extracted"] == "" || len(children(s, id)) != 0 {
			t.Errorf("pdf %d is not marked read with nothing under it: %v", i, doc)
		}
	}
	if err := x.read(ids[9]); err != nil {
		t.Errorf("a loop through an indirect list of pages answers %v", err)
	}
	NewExtractor(s, bucket, "test")
	good := ids[len(ids)-1]
	made(t, s, "DOCUMENT", good, "extracted")
	if runs := children(s, good); len(runs) != 2 {
		t.Errorf("the good pdf split into %d runs, want 2", len(runs))
	}
}

func flate(body []byte) string {
	var out bytes.Buffer
	w := zlib.NewWriter(&out)
	w.Write(body)
	w.Close()
	return out.String()
}

// packedPDF is a pdf of 21 pages that name, between them, the first object of each compressed stream of objects. Each
// stream lists its object the times given and holds an array of numbers, in that object or, unlisted, after it.
func packedPDF(streams, size, listed int, unlisted bool) []byte {
	const pages = 21
	var out, index bytes.Buffer
	entry := func(kind byte, at int) {
		index.WriteByte(kind)
		binary.Write(&index, binary.BigEndian, uint32(at))
		index.WriteByte(0)
	}
	object := func(n int, body string) {
		entry(1, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", n, body)
	}
	stream := func(dict string, body []byte) string {
		packed := flate(body)
		return fmt.Sprintf("<< %s /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", dict, len(packed), packed)
	}
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 3+i)
	}
	out.WriteString("%PDF-1.5\n")
	entry(0, 0)
	object(1, "<< /Type /Catalog /Pages 2 0 R >>")
	object(2, fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] /MediaBox [0 0 9 9] >>", pages, kids))
	for i := range pages {
		object(3+i, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Resources << /ExtGState << /A %d 0 R >> >> >>", 4+pages+2*(i%streams)))
	}
	array := "[" + strings.Repeat("0 ", size/2) + "]"
	for i := range streams {
		n := 3 + pages + 2*i
		first := strings.Repeat(fmt.Sprintf("%d 0 ", n+1), listed)
		body := array
		if unlisted {
			listed, first, body = 2, fmt.Sprintf("%d 0 199999 2 ", n+1), "1 "+array
		}
		object(n, stream(fmt.Sprintf("/Type /ObjStm /N %d /First %d", listed, len(first)), []byte(first+body)))
		entry(2, n)
	}
	n, at := 3+pages+2*streams, out.Len()
	entry(1, at)
	fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\nstartxref\n%d\n%%%%EOF\n", n, stream(fmt.Sprintf("/Type /XRef /Size %d /W [1 4 1] /Root 1 0 R", n+1), index.Bytes()), at)
	return out.Bytes()
}

func TestAPDFUnpacksOnlySoFar(t *testing.T) {
	for name, c := range map[string]struct {
		raw  []byte
		want string
	}{
		"an ordinary compressed pdf":     {packedPDF(3, 1000, 1, false), ""},
		"one large stream":               {packedPDF(1, 2*pdfPacked, 1, false), "unpack to more than"},
		"streams large together":         {packedPDF(5, pdfPacked/4, 1, false), "unpack to more than"},
		"filler no object lists":         {packedPDF(5, pdfPacked/4, 1, true), "unpack to more than"},
		"streams that list many objects": {packedPDF(11, 2, 200_000, false), "steps to read"},
		"filler, short of the limit":     {packedPDF(3, pdfPacked/4, 1, true), ""},
	} {
		pages, err := readPDFPages(t.Context(), c.raw)
		if c.want != "" {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %d bytes, answers %v, want %q", name, len(c.raw), err, c.want)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if runs, err := pages.ranges(t.Context()); err != nil || len(runs) != 2 {
			t.Errorf("%s splits into %d runs, want 2: %v", name, len(runs), err)
		}
	}
}
