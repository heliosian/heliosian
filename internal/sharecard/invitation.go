package sharecard

import (
	"errors"
	"image"
	"image/color"
	"net/http"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"heliosian/internal/blob"
	"heliosian/internal/parallel"
	"heliosian/internal/serve"
)

const (
	InvitationWidth  = 1200
	InvitationHeight = 630
	pageLines        = 7
)

type Invitation struct {
	Backdrop, Paper, Accent                          color.RGBA
	Ink, KickerInk, TitleInk, DayInk, PlaceInk       color.RGBA
	HostsInk                                         color.RGBA
	BackdropPicture, CardPicture                     Picture
	Wordless, KickerUpper, SideBySide                bool
	Kicker, Title, Day, Hours, Place, Address, Hosts string
	DisplayFont, BodyFont, KickerFont, PlaceFont     Font
	Lines                                            []Passage
	Footer                                           string
}

type Passage struct {
	Text    string
	Heading bool
}

type Font struct {
	Name string
	Load func() (*opentype.Font, error) `json:"-"`
}

var (
	SiteBold = Font{Name: "site bold", Load: func() (*opentype.Font, error) {
		bold, _, err := loadFaces()
		return bold, err
	}}
	SiteMedium = Font{Name: "site medium", Load: func() (*opentype.Font, error) {
		_, medium, err := loadFaces()
		return medium, err
	}}
)

func ServeInvitation(w http.ResponseWriter, r *http.Request, v Invitation) {
	etag := tagOf("invitation", v)
	if answered(w, r, etag) {
		return
	}
	card, err := v.draw()
	serveDrawn(w, r, etag, card, err)
}

func ServePicture(w http.ResponseWriter, r *http.Request, p Picture) {
	etag := tagOf("picture", p)
	if answered(w, r, etag) {
		return
	}
	picture, err := p.firstFrame()
	if err != nil {
		serve.Error(w, r, err)
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	cover(img, img.Bounds(), picture)
	card, err := encodeCard(img)
	serveDrawn(w, r, etag, card, err)
}

func (p Picture) firstFrame() (image.Image, error) {
	data, err := p.read()
	if err != nil || p.Name == "" {
		return nil, err
	}
	return blob.FirstFrame(data)
}

type loadedInvitation struct {
	Invitation
	backdrop, art                image.Image
	display, body, kicker, place *opentype.Font
}

func (v Invitation) load() (loadedInvitation, error) {
	out := loadedInvitation{Invitation: v}
	var wg sync.WaitGroup
	failed := make([]error, 6)
	wg.Go(func() { out.backdrop, failed[0] = parallel.Read(v.BackdropPicture.firstFrame) })
	wg.Go(func() { out.art, failed[1] = parallel.Read(v.CardPicture.firstFrame) })
	wg.Go(func() { out.display, failed[2] = parallel.Read(v.DisplayFont.Load) })
	wg.Go(func() { out.body, failed[3] = parallel.Read(v.BodyFont.Load) })
	wg.Go(func() { out.kicker, failed[4] = parallel.Read(v.KickerFont.Load) })
	wg.Go(func() { out.place, failed[5] = parallel.Read(v.PlaceFont.Load) })
	wg.Wait()
	return out, errors.Join(failed...)
}

func cover(dst draw.Image, at image.Rectangle, src image.Image) {
	b := src.Bounds()
	want := float64(at.Dx()) / float64(at.Dy())
	crop := b
	if float64(b.Dx())/float64(b.Dy()) > want {
		w := int(float64(b.Dy()) * want)
		crop = image.Rect(b.Min.X+(b.Dx()-w)/2, b.Min.Y, b.Min.X+(b.Dx()-w)/2+w, b.Max.Y)
	} else {
		h := int(float64(b.Dx()) / want)
		crop = image.Rect(b.Min.X, b.Min.Y+(b.Dy()-h)/2, b.Max.X, b.Min.Y+(b.Dy()-h)/2+h)
	}
	draw.CatmullRom.Scale(dst, at, src, crop, draw.Over, nil)
}

type textLine struct {
	face   font.Face
	ink    color.RGBA
	text   string
	height int
	gap    int
	dx     int
	beside bool
}

type lineSpec struct {
	f    *opentype.Font
	size float64
	ink  color.RGBA
	text string
	gap  int
}

type lineBuilder func(s lineSpec, within int) ([]textLine, error)

func built(build lineBuilder, within int, specs ...lineSpec) ([]textLine, error) {
	out := []textLine{}
	for _, s := range specs {
		more, err := build(s, within)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

func (v loadedInvitation) details(build lineBuilder, width int) ([]textLine, error) {
	day := lineSpec{v.body, 26, v.DayInk, v.Day, 40}
	hours := lineSpec{v.body, 22, v.DayInk, v.Hours, 0}
	place := lineSpec{v.place, 22, v.PlaceInk, v.Place, 14}
	street, town, _ := strings.Cut(v.Address, ", ")
	address := lineSpec{v.place, 20, v.PlaceInk, street, 0}
	city := lineSpec{v.place, 20, v.PlaceInk, town, 0}
	if !v.SideBySide || strings.TrimSpace(v.Place+v.Address) == "" {
		return built(build, width, day, hours, place, address, city)
	}
	day.size, hours.size, place.size, address.size, city.size = 21, 18, 19, 17, 17
	place.gap, address.gap = day.gap, 0
	if strings.TrimSpace(v.Place) == "" {
		address.gap = day.gap
	}
	half := (width + 40 - 24) / 2
	left, err := built(build, half, day, hours)
	if err != nil {
		return nil, err
	}
	right, err := built(build, half, place, address, city)
	if err != nil {
		return nil, err
	}
	rows := []textLine{}
	for i := range max(len(left), len(right)) {
		row := []textLine{}
		if i < len(left) {
			row = append(row, left[i])
			row[len(row)-1].dx = -(half + 24) / 2
		}
		if i < len(right) {
			row = append(row, right[i])
			row[len(row)-1].dx = (half + 24) / 2
		}
		height := 0
		for _, l := range row {
			height = max(height, l.height)
		}
		for j := range row {
			row[j].gap += height - row[j].height
			row[j].height, row[j].beside = height, j > 0
		}
		rows = append(rows, row...)
	}
	return rows, nil
}

func (inv Invitation) draw() ([]byte, error) {
	v, err := inv.load()
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, InvitationWidth, InvitationHeight))
	draw.Draw(img, img.Bounds(), image.NewUniform(v.Backdrop), image.Point{}, draw.Src)
	if v.backdrop != nil {
		cover(img, img.Bounds(), v.backdrop)
	}
	card := image.Rect(370, 30, 830, 600)
	if len(v.Lines) > 0 {
		card = image.Rect(290, 30, 910, 600)
	}
	shadow := color.RGBA{0, 0, 0, 0x44}
	fill(img, shadow, func(p iconPath) {
		p.roundRect(float32(card.Min.X+6), float32(card.Min.Y+12), float32(card.Dx()), float32(card.Dy()), 6, true)
	})
	fill(img, v.Paper, func(p iconPath) {
		p.roundRect(float32(card.Min.X), float32(card.Min.Y), float32(card.Dx()), float32(card.Dy()), 6, true)
	})
	if v.art != nil {
		cover(img, card, v.art)
	}
	if !v.Wordless {
		if err := v.words(img, card); err != nil {
			return nil, err
		}
	}
	return encodeCard(img)
}

func (v loadedInvitation) words(img *image.RGBA, card image.Rectangle) error {
	width := card.Dx() - 72
	d := &font.Drawer{Dst: img}
	build := func(s lineSpec, within int) ([]textLine, error) {
		if strings.TrimSpace(s.text) == "" {
			return nil, nil
		}
		fc, err := face(s.f, s.size)
		if err != nil {
			return nil, err
		}
		d.Face = fc
		out := []textLine{}
		for i, part := range Wrap(d, s.text, fixed.I(within)) {
			line := textLine{face: fc, ink: s.ink, text: part, height: int(s.size * 1.25)}
			if i == 0 {
				line.height, line.gap = line.height+s.gap, s.gap
			}
			out = append(out, line)
		}
		return out, nil
	}
	kicker := v.Kicker
	if v.KickerUpper {
		kicker = strings.ToUpper(kicker)
	}
	titleSize, titleLines := 56.0, 3
	if len(v.Lines) > 0 {
		titleSize, titleLines = 50, 2
	}
	for ; titleSize > 30; titleSize -= 2 {
		fc, err := face(v.display, titleSize)
		if err != nil {
			return err
		}
		d.Face = fc
		if len(Wrap(d, v.Title, fixed.I(width))) <= titleLines {
			break
		}
	}
	lines, err := built(build, width, lineSpec{v.kicker, 20, v.KickerInk, kicker, 0}, lineSpec{v.display, titleSize, v.TitleInk, v.Title, 12})
	if err != nil {
		return err
	}
	rule := len(lines)
	details, err := v.details(build, width)
	if len(v.Lines) > 0 {
		details, err = v.page(build, d, width)
	}
	if err != nil {
		return err
	}
	hosts, err := build(lineSpec{v.body, 18, v.HostsInk, v.Hosts, 22}, width)
	if err != nil {
		return err
	}
	lines = append(append(lines, details...), hosts...)
	total := 0
	for _, l := range lines {
		if !l.beside {
			total += l.height
		}
	}
	cx := (card.Min.X + card.Max.X) / 2
	y := card.Min.Y + (card.Dy()-total)/2
	for i, l := range lines {
		if !l.beside {
			y += l.height
		}
		if i == rule {
			ry := float32(y - l.height + 8)
			fill(img, v.Accent, func(p iconPath) { p.roundRect(float32(cx-40), ry, 80, 3, 1.5, true) })
		}
		d.Face, d.Src = l.face, image.NewUniform(l.ink)
		centered(d, l.text, cx+l.dx, y-int(float64(l.height-l.gap)*0.25))
	}
	return nil
}

func (v loadedInvitation) page(build lineBuilder, d *font.Drawer, width int) ([]textLine, error) {
	out := []textLine{}
	for i, p := range v.Lines {
		spec := lineSpec{v.body, 22, v.Ink, p.Text, 10}
		if p.Heading {
			spec = lineSpec{v.kicker, 20, v.KickerInk, p.Text, 18}
		}
		if i == 0 {
			spec.gap = 34
		}
		more, err := build(spec, width)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	if len(out) > pageLines {
		out = out[:pageLines]
		last := &out[pageLines-1]
		d.Face = last.face
		for measure(d, last.text+" …") > fixed.I(width) && strings.Contains(last.text, " ") {
			last.text = last.text[:strings.LastIndex(last.text, " ")]
		}
		last.text = strings.TrimRight(last.text, " ,;:.-–—") + " …"
	}
	footer, err := build(lineSpec{v.kicker, 18, v.KickerInk, v.Footer, 34}, width)
	if err != nil {
		return nil, err
	}
	return append(out, footer...), nil
}
