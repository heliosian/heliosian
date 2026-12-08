package sharecard

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"heliosian/internal/logging"
)

// Twemoji graphics, CC-BY 4.0: https://github.com/jdecked/twemoji
//
//go:embed twemoji.zip
var twemojiZip []byte

const (
	variation   = '️'
	joiner      = '‍'
	longestRune = 12
)

var emojiFiles = sync.OnceValue(func() map[string]*zip.File {
	r, err := zip.NewReader(bytes.NewReader(twemojiZip), int64(len(twemojiZip)))
	if err != nil {
		logging.Fatal("reading the emoji pictures", "error", err)
	}
	out := map[string]*zip.File{}
	for _, f := range r.File {
		name := []string{}
		for _, part := range strings.Split(strings.TrimSuffix(f.Name, ".png"), "-") {
			if part != "fe0f" {
				name = append(name, part)
			}
		}
		out[strings.Join(name, "-")] = f
	}
	return out
})

func emojiAt(text string) (*zip.File, int) {
	var found *zip.File
	end, at := 0, 0
	name := []string{}
	for n := 0; n < longestRune && at < len(text); n++ {
		r, size := utf8.DecodeRuneInString(text[at:])
		at += size
		if r != variation {
			name = append(name, strconv.FormatInt(int64(r), 16))
		}
		f, ok := emojiFiles()[strings.Join(name, "-")]
		first, _ := utf8.DecodeRuneInString(text)
		// A lone ©, ® or ™ stays text unless it asks to be drawn as emoji.
		if ok && (first >= 0x2300 || at > utf8.RuneLen(first)) {
			found, end = f, at
		}
	}
	return found, end
}

type run struct {
	text  string
	emoji *zip.File
}

func runs(text string) []run {
	out := []run{}
	plain := strings.Builder{}
	flush := func() {
		if plain.Len() > 0 {
			out = append(out, run{text: plain.String()})
			plain.Reset()
		}
	}
	for at := 0; at < len(text); {
		if f, size := emojiAt(text[at:]); f != nil {
			flush()
			out = append(out, run{emoji: f})
			at += size
			continue
		}
		r, size := utf8.DecodeRuneInString(text[at:])
		if r != variation && r != joiner {
			plain.WriteString(text[at : at+size])
		}
		at += size
	}
	flush()
	return out
}

func emojiSize(f font.Face) int {
	m := f.Metrics()
	return (m.Ascent + m.Descent).Round() * 9 / 10
}

func measure(d *font.Drawer, text string) fixed.Int26_6 {
	var w fixed.Int26_6
	for _, r := range runs(text) {
		if r.emoji != nil {
			w += fixed.I(emojiSize(d.Face))
			continue
		}
		w += d.MeasureString(r.text)
	}
	return w
}

func write(d *font.Drawer, text string) {
	for _, r := range runs(text) {
		if r.emoji == nil {
			d.DrawString(r.text)
			continue
		}
		size := emojiSize(d.Face)
		picture := emojiPicture(r.emoji)
		x, y := d.Dot.X.Round(), d.Dot.Y.Round()-size*4/5
		draw.CatmullRom.Scale(d.Dst, image.Rect(x, y, x+size, y+size), picture, picture.Bounds(), draw.Over, nil)
		d.Dot.X += fixed.I(size)
	}
}

func emojiPicture(f *zip.File) image.Image {
	r, err := f.Open()
	if err != nil {
		logging.Fatal("opening an emoji picture", "name", f.Name, "error", err)
	}
	defer r.Close()
	picture, err := png.Decode(r)
	if err != nil {
		logging.Fatal("decoding an emoji picture", "name", f.Name, "error", err)
	}
	return picture
}
