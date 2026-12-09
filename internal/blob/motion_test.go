package blob

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"testing"
)

func animatedGIF(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for i := range frames {
		f := image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9)
		f.Set(i, i, color.White)
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAnAnimatedGIFIsScaledAndKeepsMoving(t *testing.T) {
	src := animatedGIF(t, 2560, 1280, 3)
	if !Animated(src) || Animated(animatedGIF(t, 40, 40, 1)) {
		t.Fatal("animated GIFs aren't told from still ones")
	}
	out, err := ScaledGIF(src)
	if err != nil {
		t.Fatalf("scaling a GIF: %v", err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Image) != 3 || g.Config.Width != motionSide || g.Config.Height != motionSide/2 {
		t.Errorf("came back as %d frames of %dx%d", len(g.Image), g.Config.Width, g.Config.Height)
	}
}

func TestGIFScreenMatchesTheDecoder(t *testing.T) {
	src := animatedGIF(t, 8, 8, 4)
	if err := screenMatchesDecoder(src); err != nil {
		t.Fatal(err)
	}
	pal := color.Palette{color.Black, color.White}
	shared := &gif.GIF{Config: image.Config{ColorModel: pal, Width: 4, Height: 4}}
	for range 2 {
		f := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
		f.Set(1, 1, color.White)
		shared.Image = append(shared.Image, f)
		shared.Delay = append(shared.Delay, 5)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, shared); err != nil {
		t.Fatal(err)
	}
	if err := screenMatchesDecoder(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	for _, block := range [][]byte{
		{0x21, 0xFE, 0x03, 'a', 'b', 'c', 0x00},
		append(append([]byte{0x21, 0x01}, bytes.Repeat([]byte{0}, 13)...), 0x00),
		append(append([]byte{0x21, 0xFF, 0x0B}, []byte("ANIMEXTS1.0")...), 0x00),
	} {
		with := append(append([]byte{}, src[:len(src)-1]...), block...)
		with = append(with, 0x3B)
		if err := screenMatchesDecoder(with); err != nil {
			t.Fatal(err)
		}
	}
}

func screenMatchesDecoder(src []byte) error {
	g, err := gif.DecodeAll(bytes.NewReader(src))
	if err != nil {
		return err
	}
	w, h, frames, err := gifScreen(src)
	if err != nil {
		return err
	}
	if w != g.Config.Width || h != g.Config.Height || frames != len(g.Image) {
		return fmt.Errorf("screen %dx%d over %d frames, decoder %dx%d over %d", w, h, frames, g.Config.Width, g.Config.Height, len(g.Image))
	}
	return nil
}

func TestAnOverBudgetGIFIsRefusedBeforeDecode(t *testing.T) {
	const frames = 5
	w, h := 6000, 6000
	var b []byte
	b = append(b, 'G', 'I', 'F', '8', '9', 'a')
	b = append(b, byte(w), byte(w>>8), byte(h), byte(h>>8), 0x80, 0x00, 0x00)
	b = append(b, 0, 0, 0, 255, 255, 255)
	for range frames {
		b = append(b, 0x21, 0xF9, 0x04, 0x00, 0x0A, 0x00, 0x00, 0x00)
		b = append(b, 0x2C, 0, 0, 0, 0, byte(w), byte(w>>8), byte(h), byte(h>>8), 0x00)
		b = append(b, 0x02, 0x01, 0x00, 0x00)
	}
	b = append(b, 0x3B)
	if err := Check(b); err != nil {
		t.Fatal(err)
	}
	_, err := ScaledGIF(b)
	want := "the animation is 6000x6000 pixels over 5 frames, too much to show"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v", err)
	}
}

func TestManyTinyFramesStillScale(t *testing.T) {
	const frames = 1000
	src := animatedGIF(t, 1, 1, frames)
	out, err := ScaledGIF(src)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Image) != frames || g.Config.Width != 1 || g.Config.Height != 1 {
		t.Fatalf("came back as %d frames of %dx%d", len(g.Image), g.Config.Width, g.Config.Height)
	}
}

func TestTooManyTinyFramesAreRefusedBeforeDecode(t *testing.T) {
	frames := int(int64(4*MaxPixels)/(1+frameHeader)) + 1
	if frames > 4*MaxPixels {
		t.Fatalf("%d frames still fits the pixel-only budget", frames)
	}
	frame := []byte{
		0x21, 0xF9, 0x04, 0x00, 0x0A, 0x00, 0x00, 0x00,
		0x2C, 0, 0, 0, 0, 1, 0, 1, 0, 0x00,
		0x02, 0x01, 0x00, 0x00,
	}
	b := make([]byte, 0, 13+len(frame)*frames+1)
	b = append(b, 'G', 'I', 'F', '8', '9', 'a', 1, 0, 1, 0, 0x80, 0x00, 0x00, 0, 0, 0, 255, 255, 255)
	for range frames {
		b = append(b, frame...)
	}
	b = append(b, 0x3B)
	if err := Check(b); err != nil {
		t.Fatal(err)
	}
	_, err := ScaledGIF(b)
	want := fmt.Sprintf("the animation is 1x1 pixels over %d frames, too much to show", frames)
	if err == nil || err.Error() != want {
		t.Fatalf("got %v", err)
	}
}

func TestATransparentGIFStillScales(t *testing.T) {
	pal := make(color.Palette, 256)
	for i := range pal {
		pal[i] = color.RGBA{R: uint8(i), A: 255}
	}
	pal[0] = color.RGBA{}
	const frames = 4
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: 8, Height: 8}}
	for range frames {
		f := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
		f.Set(1, 1, pal[1])
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 5)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	src := buf.Bytes()
	if !bytes.Contains(src, []byte{0x21, 0xF9, 0x04, 0x01}) {
		t.Fatal("encoder did not mark a transparent frame")
	}
	out, err := ScaledGIF(src)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Image) != frames || decoded.Config.Width != 8 || decoded.Config.Height != 8 {
		t.Fatalf("came back as %d frames of %dx%d", len(decoded.Image), decoded.Config.Width, decoded.Config.Height)
	}
}

func TestTooManyTransparentFramesAreRefusedBeforeDecode(t *testing.T) {
	const oldHeader = 256
	frames := int(int64(4*MaxPixels) / (1 + oldHeader))
	if int64(frames) <= int64(4*MaxPixels)/(1+frameHeader) {
		t.Fatalf("%d transparent frames still fit the budget", frames)
	}
	frame := []byte{
		0x21, 0xF9, 0x04, 0x01, 0x0A, 0x00, 0x00, 0x00,
		0x2C, 0, 0, 0, 0, 1, 0, 1, 0, 0x00,
		0x02, 0x01, 0x00, 0x00,
	}
	b := make([]byte, 0, 13+256*3+len(frame)*frames+1)
	b = append(b, 'G', 'I', 'F', '8', '9', 'a', 1, 0, 1, 0, 0xF7, 0x00, 0x00)
	for i := range 256 {
		b = append(b, byte(i), 0, 0)
	}
	for range frames {
		b = append(b, frame...)
	}
	b = append(b, 0x3B)
	if err := Check(b); err != nil {
		t.Fatal(err)
	}
	_, err := ScaledGIF(b)
	want := fmt.Sprintf("the animation is 1x1 pixels over %d frames, too much to show", frames)
	if err == nil || err.Error() != want {
		t.Fatalf("got %v", err)
	}
}

func TestAFittingGIFKeepsItsFrameDeltas(t *testing.T) {
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: 40, Height: 20}}
	full := image.NewPaletted(image.Rect(0, 0, 40, 20), pal)
	full.Set(1, 1, color.White)
	tiny := image.NewPaletted(image.Rect(4, 4, 8, 8), pal)
	tiny.Set(5, 5, color.White)
	g.Image = []*image.Paletted{full, tiny}
	g.Delay = []int{5, 5}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	src := buf.Bytes()
	before, err := gif.DecodeAll(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if before.Image[1].Bounds() != image.Rect(4, 4, 8, 8) {
		t.Fatalf("the source's second frame is %v", before.Image[1].Bounds())
	}
	out, err := ScaledGIF(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > len(src) {
		t.Fatalf("came back as %d bytes from %d", len(out), len(src))
	}
	decoded, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Image) != 2 || decoded.Config.Width != 40 || decoded.Config.Height != 20 {
		t.Fatalf("came back as %d frames of %dx%d", len(decoded.Image), decoded.Config.Width, decoded.Config.Height)
	}
	if decoded.Image[1].Bounds() != image.Rect(4, 4, 8, 8) {
		t.Fatalf("the second frame was redrawn over %v", decoded.Image[1].Bounds())
	}
}

func TestScaledGIFDropsTagsOtherThanTheLoop(t *testing.T) {
	src := animatedGIF(t, 8, 8, 2)
	same, err := ScaledGIF(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(same, src) {
		t.Fatalf("a tag-free GIF came back as %d bytes from %d", len(same), len(src))
	}
	comment := []byte{0x21, 0xFE, 0x03, 'a', 'b', 'c', 0x00}
	xmp := append(append([]byte{0x21, 0xFF, 0x0B}, []byte("XMP DataXMP")...), 0x03, 'x', 'm', 'p', 0x00)
	plain := append(append([]byte{0x21, 0x01}, bytes.Repeat([]byte{0}, 13)...), 0x00)
	anim := append(append([]byte{0x21, 0xFF, 0x0B}, []byte("ANIMEXTS1.0")...), 0x00)
	tagged := append(append([]byte{}, src[:len(src)-1]...), comment...)
	tagged = append(tagged, xmp...)
	tagged = append(tagged, plain...)
	tagged = append(tagged, anim...)
	tagged = append(tagged, 0x3B)
	out, err := ScaledGIF(tagged)
	if err != nil {
		t.Fatal(err)
	}
	want := append(append([]byte{}, src[:len(src)-1]...), anim...)
	want = append(want, 0x3B)
	if !bytes.Equal(out, want) {
		t.Fatalf("came back as %d bytes, want %d", len(out), len(want))
	}
	if !bytes.Contains(src, []byte("NETSCAPE2.0")) || !bytes.Contains(out, []byte("NETSCAPE2.0")) {
		t.Fatal("the loop block was dropped")
	}
}

func TestAPartialFirstFrameSitsOnTheLogicalScreen(t *testing.T) {
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: 40, Height: 20}}
	corner := image.NewPaletted(image.Rect(4, 4, 8, 8), pal)
	corner.Set(5, 5, color.White)
	g.Image = []*image.Paletted{corner}
	g.Delay = []int{5}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	img, err := FirstFrame(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 40, 20) {
		t.Fatalf("the first frame covers %v", img.Bounds())
	}
	if r, g, b, a := img.At(5, 5).RGBA(); r == 0 && g == 0 && b == 0 || a == 0 {
		t.Fatalf("the corner pixel is %#v", img.At(5, 5))
	}
	if r, g, b, a := img.At(0, 0).RGBA(); a == 0 || r != 0 || g != 0 || b != 0 {
		t.Fatalf("the empty screen is %#v", img.At(0, 0))
	}
	clear := color.Palette{color.RGBA{}, color.White}
	g.Config.ColorModel = clear
	hole := image.NewPaletted(image.Rect(4, 4, 8, 8), clear)
	hole.Set(5, 5, color.White)
	g.Image = []*image.Paletted{hole}
	buf.Reset()
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	img, err = FirstFrame(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 40, 20) {
		t.Fatalf("the transparent frame covers %v", img.Bounds())
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("the transparent screen is %#v", img.At(0, 0))
	}
	if _, _, _, a := img.At(5, 5).RGBA(); a == 0 {
		t.Fatal("the corner of the transparent frame was cleared")
	}
	full := animatedGIF(t, 8, 8, 2)
	shown, err := FirstFrame(full)
	if err != nil || shown.Bounds() != image.Rect(0, 0, 8, 8) {
		t.Fatalf("a full frame came back as %v, %v", shown, err)
	}
}

func TestScaledGIFEndsAtTheTrailer(t *testing.T) {
	src := animatedGIF(t, 8, 8, 2)
	trailed := append(append([]byte{}, src...), 1, 2, 3)
	out, err := ScaledGIF(trailed)
	if err != nil || !bytes.Equal(out, src) {
		t.Fatalf("trailing bytes stayed: %d %v", len(out), err)
	}
	marker := []byte("NETSCAPE2.0")
	at := bytes.Index(src, marker)
	if at < 0 {
		t.Fatal("no loop block")
	}
	end := at + len(marker)
	if src[end] != 3 || src[end+1] != 1 || src[end+4] != 0 {
		t.Fatalf("the loop block is %v", src[end:end+5])
	}
	extra := append([]byte{}, src[:end+4]...)
	extra = append(extra, 2, 'x', 'y')
	extra = append(extra, src[end+4:]...)
	out, err = ScaledGIF(extra)
	if err != nil || !bytes.Equal(out, src) {
		t.Fatalf("extra loop data stayed: %d vs %d (%v)", len(out), len(src), err)
	}
}
