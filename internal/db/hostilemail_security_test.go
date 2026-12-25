package db

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"heliosian/internal/blob"
)

func TestOneEmailMakesOnlySoManyDocuments(t *testing.T) {
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	x := &Extractor{s: s, bucket: bucket, asked: map[string]int{}}
	pictures := func(part, count int) string {
		var page strings.Builder
		page.WriteString("<p>Tide pools on Friday.</p>")
		for i := range count {
			fmt.Fprintf(&page, `<img src="https://example.org/%d/%d.png">`, part, i)
		}
		return page.String()
	}
	raw := "Subject: Hello\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n"
	for part, count := range []int{300, 300, 300} {
		raw += "--b\r\nContent-Type: text/html\r\n\r\n" + pictures(part, count) + "\r\n"
	}
	if _, err := bucket.Put(t.Context(), "content/m", mailType, []byte(raw+"--b--\r\n"), 0); err != nil {
		t.Fatal(err)
	}
	ids := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "m", Row: map[string]any{"hash": "m", "blob": "content/m", "mime": mailType, "size": fmt.Sprint(len(raw))}},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "mail", "content": "@m"}},
	})
	root := ids[1]
	if err := x.read(root); err != nil {
		t.Fatal(err)
	}
	parts := children(s, root)
	for _, part := range parts {
		if err := x.read(part["id"]); err != nil {
			t.Fatal(err)
		}
	}
	if made := len(s.Model().Table("DOCUMENT").Referencing("terminal", root)); len(parts) != 3 || made != documentsMost {
		t.Errorf("the email made %d documents from %d parts, want %d", made, len(parts), documentsMost)
	}
	first := children(s, parts[0]["id"])
	if len(first) != 301 || first[0]["relation"] != "extract" {
		t.Errorf("the first part kept %d documents, want its words and its 300 pictures", len(first))
	}
	for _, part := range parts {
		if row, _ := s.Model().Table("DOCUMENT").Get(part["id"]); row["extracted"] == "" {
			t.Errorf("part %s is still to be read, so the next start reads it again", part["id"])
		}
	}
}

func TestLinksInOneBlockAreReadOnlySoFar(t *testing.T) {
	var page strings.Builder
	page.WriteString("<div>")
	for i := range 100_000 {
		fmt.Fprintf(&page, `<a href="https://example.org/%d">a</a>`, i)
	}
	links, err := emailLinks([]byte(page.String()))
	if err != nil || len(links) != linkMost || links[linkMost-1].URL != fmt.Sprintf("https://example.org/%d", linkMost-1) {
		t.Errorf("read %d links, %v; want the first %d", len(links), err, linkMost)
	}
}

func TestAPageTooLargeToReadIsRefused(t *testing.T) {
	raw := []byte(strings.Repeat("<br>", 3<<20))
	for name, read := range map[string]func() error{
		"a linked page":        func() error { _, err := keptBody("linked", append([]byte("<html>"), raw...)); return err },
		"an email's words":     func() error { _, err := htmlMarkdown(raw); return err },
		"an email's pictures":  func() error { _, err := ImageSources(raw); return err },
		"an email's links":     func() error { _, err := emailLinks(raw); return err },
		"a page's own picture": func() error { _, err := pageImage(raw, "https://example.org/"); return err },
	} {
		if err := read(); err == nil || !strings.Contains(err.Error(), "of html, more than") {
			t.Errorf("%s of %d bytes answers %v", name, len(raw), err)
		}
	}
}

func TestOneEmailsTextMakesOnlySoMuchToSearch(t *testing.T) {
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	x := &Extractor{s: s, bucket: bucket, asked: map[string]int{}}
	long := strings.Repeat("😀", 25_000)
	raw := "Subject: Hello\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n"
	for _, name := range []string{long, "a.txt"} {
		raw += "--b\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=\"" + name + "\"\r\n\r\n" + strings.Repeat(strings.Repeat("é", 380)+"\n\n", 2000) + "\r\n"
	}
	if _, err := bucket.Put(t.Context(), "content/m", mailType, []byte(raw+"--b--\r\n"), 0); err != nil {
		t.Fatal(err)
	}
	ids := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "m", Row: map[string]any{"hash": "m", "blob": "content/m", "mime": mailType, "size": fmt.Sprint(len(raw))}},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "mail", "content": "@m", "name": long}},
	})
	root := ids[1]
	if err := x.read(root); err != nil {
		t.Fatal(err)
	}
	for _, part := range children(s, root) {
		if err := x.read(part["id"]); err != nil {
			t.Fatal(err)
		}
	}
	texts := map[string]string{}
	for _, row := range s.Model().Table("DOCUMENT").Referencing("terminal", root) {
		if row["relation"] == "extract" {
			texts[row["content"]] = bytesOf(t, s, bucket, row)
		}
	}
	rows, text, pieces, whole := 0, 0, 0, 0
	for _, row := range s.Model().SearchInputs(texts) {
		if row.Terminal != root {
			continue
		}
		rows++
		text += len(row.body())
		for _, piece := range searchChunks(row.Head, row.body()) {
			pieces++
			whole += len(piece)
		}
	}
	if rows != 2 || text > textMost || text < textMost-searchChunk {
		t.Errorf("the email's %d texts hold %d bytes, want both within %d", rows, text, textMost)
	}
	if pieces < 1000 || whole > textMost+pieces*20_000 {
		t.Errorf("the headings make %d pieces hold %d bytes", pieces, whole)
	}
}

type largeFiles struct {
	reading, most atomic.Int32
}

func (l *largeFiles) RoundTrip(r *http.Request) (*http.Response, error) {
	file := io.MultiReader(strings.NewReader("%PDF-1.4 "+r.URL.Host), strings.NewReader(strings.Repeat("x", fetchSmall+1<<20)))
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Request: r, Body: &largeFile{Reader: file, all: l}}, nil
}

type largeFile struct {
	io.Reader
	all  *largeFiles
	read int
	past bool
}

func (f *largeFile) Read(p []byte) (int, error) {
	n, err := f.Reader.Read(p)
	f.read += n
	if !f.past && f.read > fetchSmall+1 {
		f.past = true
		f.all.most.Store(max(f.all.most.Load(), f.all.reading.Add(1)))
		time.Sleep(5 * time.Millisecond)
	}
	return n, err
}

func (f *largeFile) Close() error {
	if f.past {
		f.all.reading.Add(-1)
	}
	return nil
}

func TestLargeFilesAreFetchedOneAtATime(t *testing.T) {
	files, previous := &largeFiles{}, fetchClient
	fetchClient = &http.Client{Transport: files}
	t.Cleanup(func() { fetchClient = previous })
	s := sample(t)
	edits := []Edit{{Insert: "DOCUMENT", As: "m", Row: map[string]any{"kind": "mail"}}}
	for i := range fetchHosts {
		edits = append(edits, Edit{Insert: "DOCUMENT", Row: map[string]any{"parent": "@m", "relation": "linked", "url": fmt.Sprintf("https://h%d.example.org/a.pdf", i)}})
	}
	ids := apply(t, s, edits)
	StartFetcher(s, blob.NewMemoryBucket())
	for _, id := range ids[1:] {
		made(t, s, "DOCUMENT", id, "content")
	}
	if most := files.most.Load(); most != 1 {
		t.Errorf("%d large files were read at once, want one", most)
	}
}

func TestAnAttachmentsNameLongerThanASheetTakesIsRefused(t *testing.T) {
	s := sample(t)
	bucket := blob.NewMemoryBucket()
	x := &Extractor{s: s, bucket: bucket, asked: map[string]int{}}
	raw := "Subject: Hello\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=\"" + strings.Repeat("😀", 25_001) + "\"\r\n\r\nHello\r\n--b--\r\n"
	if _, err := bucket.Put(t.Context(), "content/m", mailType, []byte(raw), 0); err != nil {
		t.Fatal(err)
	}
	root := apply(t, s, []Edit{
		{Insert: "CONTENT", As: "m", Row: map[string]any{"hash": "m", "blob": "content/m", "mime": mailType, "size": fmt.Sprint(len(raw))}},
		{Insert: "DOCUMENT", Row: map[string]any{"kind": "mail", "content": "@m", "name": "Hello"}},
	})[1]
	if err := x.read(root); err == nil || !strings.Contains(err.Error(), "50002 characters, more than the 50000 a spreadsheet cell takes") {
		t.Errorf("reading the email answers %.200v", err)
	}
	if got := children(s, root); len(got) != 0 {
		t.Errorf("the refused email made %d documents", len(got))
	}
}
