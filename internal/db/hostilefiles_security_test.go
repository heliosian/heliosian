package db

import (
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

func TestAHostilePDFFailsAloneOnTheExtractor(t *testing.T) {
	intercept.Install(intercept.ClaudeHost, testkit.ClaudeReplying(func(string) string { return "# Supply list" }))
	const plain = "/Kids KIDS /MediaBox [0 0 9 9]"
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	x := &Extractor{s: s, bucket: bucket, asked: map[string]int{}}
	edits := []Edit{}
	for i, pdf := range [][]byte{
		pdfOfTree(30, 30, "2 0 R", plain),
		pdfOfTree(500_000_000, 1, "", plain),
		pdfOfTree(30, pdfObjects+1, "", plain),
		pdfOfTree(30, 30, "", "/Kids KIDS"),
		pdfOfTree(30, 30, "2 0 R", "/Kids 3 0 R /MediaBox [0 0 9 9]"),
		pdfOfTree(30, 30, "", plain),
	} {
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
		if err := parallel.Caught(func() error { return x.read(ids[2*i+1]) }); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("pdf %d answers %v, want %q", i, err, want)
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
	for i := 1; i < 8; i += 2 {
		if doc, _ := s.Model().Table("DOCUMENT").Get(ids[i]); doc["extracted"] != "" {
			t.Errorf("a pdf that can't be read is marked read: %v", doc)
		}
	}
}
