package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestImagesAreMadeLazyOnlyByLazyImage(t *testing.T) {
	lazy := regexp.MustCompile(`\.loading\s*=|setAttribute\('loading'`)
	helper := filepath.FromSlash("../../web/public/common/elements.js")
	err := filepath.WalkDir("../../web", func(name string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(name) != ".js" || name == helper || d.Name() == "mermaid.min.js" {
			return err
		}
		src, err := os.ReadFile(name)
		if err == nil && lazy.Match(src) {
			t.Errorf("%s sets loading on an image itself: use lazyImage from /elements.js, or Safari downloads the image at once", name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
