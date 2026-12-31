package kit

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"rsc.io/qr"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func pngBytes(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func halves(t testing.TB) []byte {
	img := solid(40, 40, color.RGBA{255, 0, 0, 255})
	for y := range 40 {
		for x := 20; x < 40; x++ {
			img.Set(x, y, color.RGBA{0, 0, 255, 255})
		}
	}
	return pngBytes(t, img)
}

func next(f *ui.Frame, at time.Time) { f.Begin(at) }

func TestImageReadsNothingUntilItIsShown(t *testing.T) {
	im := &Image{Path: "/no/such/picture.png"}
	if im.Err() != nil {
		t.Fatal("the picture was read before it was drawn")
	}
	f := frame(t, 30, 6, token.TrueColor)
	im.Draw(f, cell.Rect{W: 30, H: 6})
	if im.Err() == nil {
		t.Fatal("a missing file gave no error once drawn")
	}
	if !strings.Contains(f.Buf.String(), "/no/such/picture.png") {
		t.Fatalf("no alt text for a picture that cannot be read:\n%s", f.Buf.String())
	}
}

func TestImageDrawsCellsAndFreesThemOffScreen(t *testing.T) {
	f := frame(t, 20, 10, token.TrueColor)
	f.CellW, f.CellH = 10, 20
	im := &Image{Data: halves(t)}
	im.Draw(f, cell.Rect{W: 20, H: 10})
	_, _, ok := f.End()
	if ok {
		t.Fatal("a still picture asked for a wakeup")
	}
	if im.cells.frames == nil || im.clip != nil {
		t.Fatal("the glyphs were not kept, or the pixels were not freed after")
	}
	tab := f.Buf.Tab
	left := tab.StyleOf(f.Buf.At(5, 4).Style)
	right := tab.StyleOf(f.Buf.At(14, 4).Style)
	if left.Bg != cell.RGB(255, 0, 0) && left.Fg != cell.RGB(255, 0, 0) {
		t.Fatalf("left half is %+v, want red", left)
	}
	if right.Bg != cell.RGB(0, 0, 255) && right.Fg != cell.RGB(0, 0, 255) {
		t.Fatalf("right half is %+v, want blue", right)
	}
	next(f, f.Now.Add(time.Second))
	im.Draw(f, cell.Rect{W: 20, H: 10})
	f.End()
	if im.cells.frames == nil {
		t.Fatal("a picture still on screen was freed")
	}
	next(f, f.Now.Add(time.Second))
	f.End()
	if im.clip != nil || im.cells.frames != nil {
		t.Fatal("a picture off screen kept its glyphs")
	}
}

func TestImageClippedAwayDecodesNothing(t *testing.T) {
	f := frame(t, 20, 10, token.TrueColor)
	prev := f.Clip(cell.Rect{W: 20, H: 4})
	im := &Image{Data: halves(t)}
	im.Draw(f, cell.Rect{Y: 6, W: 20, H: 4})
	f.Restore(prev)
	if im.clip != nil || im.cfgDone {
		t.Fatal("a picture outside the clip was read")
	}
}

func TestImagePlacesAPictureOnAPixelsHost(t *testing.T) {
	f := frame(t, 40, 20, token.TrueColor)
	f.Graphics, f.CellW, f.CellH = ui.GraphicsPixels, 10, 20
	im := &Image{Data: halves(t)}
	prev := f.Clip(cell.Rect{W: 40, H: 6})
	im.Draw(f, cell.Rect{W: 40, H: 20})
	f.Restore(prev)
	ps := f.Pictures()
	if len(ps) != 1 {
		t.Fatalf("placed %d pictures, want 1", len(ps))
	}
	p := ps[0]
	if p.Key == "" || p.Image == nil {
		t.Fatalf("picture %+v has no key or image", p)
	}
	if p.Rect.W != p.Rect.H*2 {
		t.Fatalf("a square picture got box %+v, want twice as wide as tall in cells", p.Rect)
	}
	if p.Clip.Y+p.Clip.H > 6 {
		t.Fatalf("clip %+v runs past the frame's clip", p.Clip)
	}
	f.Begin(f.Now)
	if len(f.Pictures()) != 0 {
		t.Fatal("pictures outlived the draw")
	}
}

func TestImageFits(t *testing.T) {
	f := frame(t, 40, 20, token.TrueColor)
	f.CellW, f.CellH = 10, 20
	im := &Image{Picture: solid(400, 100, color.White)}
	im.config()
	body := cell.Rect{X: 2, Y: 1, W: 20, H: 10}
	dst, src := im.place(f, body)
	if dst.W != 20 || dst.H != 3 || dst.Y != 1+(10-3)/2 || src != image.Rect(0, 0, 400, 100) {
		t.Fatalf("contain: %+v %v", dst, src)
	}
	im.Fit = FitCover
	dst, src = im.place(f, body)
	if dst != body || src.Dx() != 100 || src.Dy() != 100 || src.Min.X != 150 {
		t.Fatalf("cover: %+v %v, want the middle 100 by 100", dst, src)
	}
	im.Fit = FitActual
	dst, src = im.place(f, body)
	if dst.W != 20 || dst.H != 5 || src != image.Rect(0, 0, 200, 100) {
		t.Fatalf("actual: %+v %v", dst, src)
	}
	if w, h := im.Size(f, 100, 100); w != 40 || h != 5 {
		t.Fatalf("Size %d by %d, want the natural 40 by 5", w, h)
	}
}

func gifBytes(t testing.TB, frames int, delay int) []byte {
	t.Helper()
	pal := color.Palette{color.RGBA{0, 0, 0, 0}, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}}
	g := &gif.GIF{}
	for i := range frames {
		img := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
		for p := range img.Pix {
			img.Pix[p] = uint8(1 + i%3)
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, delay)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAnimationWakesOnlyAtFrameTimes(t *testing.T) {
	f := frame(t, 20, 10, token.TrueColor)
	t0 := f.Now
	im := &Image{Data: gifBytes(t, 3, 10)}
	im.Draw(f, cell.Rect{W: 20, H: 10})
	at, _, ok := f.End()
	if !im.Animated() || !ok || !at.Equal(t0.Add(100*time.Millisecond)) {
		t.Fatalf("first frame: wake %v %v, want %v", at, ok, t0.Add(100*time.Millisecond))
	}
	next(f, t0.Add(150*time.Millisecond))
	im.Draw(f, cell.Rect{W: 20, H: 10})
	at, _, _ = f.End()
	if !at.Equal(t0.Add(200 * time.Millisecond)) {
		t.Fatalf("second frame wakes at %v, want %v", at, t0.Add(200*time.Millisecond))
	}
	if got := f.Buf.Tab.StyleOf(f.Buf.At(10, 5).Style); got.Bg != cell.RGB(0, 255, 0) && got.Fg != cell.RGB(0, 255, 0) {
		t.Fatalf("at 150 ms the cells are %+v, want the green frame", got)
	}
	f.Motion = motion.Off
	next(f, t0.Add(250*time.Millisecond))
	im.Draw(f, cell.Rect{W: 20, H: 10})
	if _, _, ok := f.End(); ok {
		t.Fatal("an animation woke with motion off")
	}
	f.Motion = motion.Full
	next(f, t0.Add(300*time.Millisecond))
	if _, _, ok := f.End(); ok {
		t.Fatal("an animation off screen woke")
	}
	im.Paused = true
	next(f, t0.Add(400*time.Millisecond))
	im.Draw(f, cell.Rect{W: 20, H: 10})
	if _, _, ok := f.End(); ok {
		t.Fatal("a paused animation woke")
	}
}

func apng(t testing.TB, colors ...color.RGBA) []byte {
	t.Helper()
	var frames [][]byte
	for _, c := range colors {
		chunks, _ := pngChunks(pngBytes(t, solid(4, 4, c)))
		var idat []byte
		for _, ch := range chunks {
			if ch.typ == "IDAT" {
				idat = append(idat, ch.data...)
			}
		}
		frames = append(frames, idat)
	}
	first, _ := pngChunks(pngBytes(t, solid(4, 4, colors[0])))
	out := append([]byte(nil), pngMagic...)
	out = appendChunk(out, "IHDR", first[0].data)
	actl := binary.BigEndian.AppendUint32(nil, uint32(len(colors)))
	actl = binary.BigEndian.AppendUint32(actl, 0)
	out = appendChunk(out, "acTL", actl)
	seq := uint32(0)
	fctl := func() []byte {
		b := binary.BigEndian.AppendUint32(nil, seq)
		seq++
		b = binary.BigEndian.AppendUint32(b, 4)
		b = binary.BigEndian.AppendUint32(b, 4)
		b = binary.BigEndian.AppendUint32(b, 0)
		b = binary.BigEndian.AppendUint32(b, 0)
		b = binary.BigEndian.AppendUint16(b, 1)
		b = binary.BigEndian.AppendUint16(b, 4)
		return append(b, 0, 0)
	}
	for i, d := range frames {
		out = appendChunk(out, "fcTL", fctl())
		if i == 0 {
			out = appendChunk(out, "IDAT", d)
			continue
		}
		out = appendChunk(out, "fdAT", append(binary.BigEndian.AppendUint32(nil, seq), d...))
		seq++
	}
	return appendChunk(out, "IEND", nil)
}

func TestAnimatedPNGDecodesEveryFrame(t *testing.T) {
	red, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}
	c, err := decodeClip(apng(t, red, green))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.frames) != 2 || c.total != 500*time.Millisecond {
		t.Fatalf("got %d frames over %v, want 2 over 500ms", len(c.frames), c.total)
	}
	if got := color.RGBAModel.Convert(c.frames[1].At(1, 1)); got != green {
		t.Fatalf("second frame is %v, want green", got)
	}
}

// TestClipTimingMatchesTheDecode reads the frame times from the file alone.
// They must be the times a full decode gives, or the picture on screen and
// the clock drift apart.
func TestClipTimingMatchesTheDecode(t *testing.T) {
	red, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}
	gif := gifBytes(t, 5, 7)
	for name, data := range map[string][]byte{
		"gif": gif, "gif with no delay": gifBytes(t, 3, 0), "gif of one frame": gifBytes(t, 1, 5),
		"apng": apng(t, red, green, red), "png": pngBytes(t, solid(4, 4, red)), "webp": webp2x2,
	} {
		want, err := decodeClip(data)
		if err != nil {
			t.Fatal(name, err)
		}
		im := &Image{Data: data}
		if !im.config() {
			t.Fatal(name, im.err)
		}
		if got := im.timing; got.animated() != want.animated() || want.animated() &&
			(!slices.Equal(got.delays, want.delays) || got.loops != want.loops || got.total != want.total) {
			t.Errorf("ASSERTION: %s: read %v, %d loops, want %v, %d loops", name, got.delays, got.loops, want.delays, want.loops)
		}
	}
	for n := range gif {
		gifDelays(gif[:n])
	}
}

// TestPixelsHostDecodesNothingInDraw draws pictures and a viewer on a host
// that shows pixels. Draw gives out the picture without a decode, and two
// images of the same bytes share one key.
func TestPixelsHostDecodesNothingInDraw(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	data := gifBytes(t, 3, 10)
	a, b := &Image{Data: data}, &Image{Data: slices.Clone(data)}
	v := &ImageViewer{Data: pngBytes(t, grid(400, 300))}
	a.Draw(f, cell.Rect{W: 10, H: 5})
	b.Draw(f, cell.Rect{X: 12, W: 10, H: 5})
	v.Draw(f, cell.Rect{X: 24, W: 30, H: 12})
	if a.src.clip != nil || b.src.clip != nil || v.im.src.clip != nil || a.clip != nil || v.im.clip != nil {
		t.Fatal("ASSERTION: Draw decoded a picture")
	}
	p := f.Pictures()
	if len(p) < 3 || p[0].Key != p[1].Key {
		t.Fatalf("ASSERTION: the same bytes got the keys %q and %q", p[0].Key, p[1].Key)
	}
	got, ok := p[0].Image.(interface{ RGBA() *image.RGBA })
	if !ok || got.RGBA() == nil || a.src.clip == nil {
		t.Fatal("ASSERTION: the host cannot load the picture")
	}
}

// TestBrokenPictureShowsItsText draws a picture whose header is good and
// whose pixels are cut. The host finds that out, and the next frame shows
// the alternative text.
func TestBrokenPictureShowsItsText(t *testing.T) {
	f := viewerFrame(t, motion.Full)
	data := pngBytes(t, grid(200, 100))
	im := &Image{Data: data[:len(data)/2], Alt: "A grid"}
	im.Draw(f, cell.Rect{W: 40, H: 10})
	if got := f.Pictures()[0].Image.(interface{ RGBA() *image.RGBA }).RGBA(); got != nil {
		t.Fatal("a cut picture decoded")
	}
	next(f, f.Now.Add(time.Second))
	im.Draw(f, cell.Rect{W: 40, H: 10})
	if len(f.Pictures()) != 0 || !strings.Contains(f.Buf.String(), "A grid") {
		t.Fatalf("ASSERTION: %d pictures and the text:\n%s", len(f.Pictures()), f.Buf.String())
	}
}

var webp2x2 = []byte{
	0x52, 0x49, 0x46, 0x46, 0x1c, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50,
	0x56, 0x50, 0x38, 0x4c, 0x0f, 0x00, 0x00, 0x00, 0x2f, 0x01, 0x40, 0x00,
	0x00, 0x07, 0x10, 0xfd, 0x8f, 0xfe, 0x07, 0x22, 0xa2, 0xff, 0x01, 0x00,
}

func TestWebPDecodes(t *testing.T) {
	c, err := decodeClip(webp2x2)
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := c.frames[0].At(0, 0).RGBA()
	if c.frames[0].Bounds().Dx() != 2 || r>>8 != 255 {
		t.Fatalf("decoded %v, want a red 2 by 2", c.frames[0].Bounds())
	}
}

func TestImageReports(t *testing.T) {
	f := frame(t, 20, 6, token.TrueColor)
	rec := &recorder{}
	f.Reporter = rec
	im := &Image{ID: hit.Key("pic"), Data: halves(t), Alt: "Two halves", Caption: "red and blue"}
	im.Draw(f, cell.Rect{W: 20, H: 6})
	if len(rec.nodes) != 1 || rec.nodes[0].Kind != "image" || rec.nodes[0].Label != "Two halves" || rec.nodes[0].Value != "red and blue" {
		t.Fatalf("reported %+v", rec.nodes)
	}
}

type recorder struct{ nodes []ui.Node }

func (r *recorder) Report(_ *ui.Frame, n *ui.Node) { r.nodes = append(r.nodes, *n) }

func TestCodeHighlightsNumbersAndCopies(t *testing.T) {
	f := frame(t, 40, 6, token.TrueColor)
	c := &Code{ID: hit.Key("code"), Source: "func main() {\n\treturn\n}\n", Lang: "go", LineNumbers: true, Focused: true}
	c.Draw(f, cell.Rect{W: 40, H: 6})
	lines := strings.Split(f.Buf.String(), "\n")
	if !strings.Contains(lines[0], "copy") || !strings.Contains(lines[1], "1  func main()") || !strings.Contains(lines[2], "2      return") {
		t.Fatalf("frame:\n%s", f.Buf.String())
	}
	x := strings.Index(lines[1], "func")
	if got := f.Buf.At(x, 1).Style; got != f.Style(slotCodeKeyword, 0) {
		t.Fatalf("func is drawn in style %d, want the keyword style %d", got, f.Style(slotCodeKeyword, 0))
	}
	if a := c.Update(ui.Key("c")); a.Kind != ui.Copy || a.Text != c.Source {
		t.Fatalf("c gave %+v", a)
	}
	if a := c.Update(ui.Click(c.copyAt.X, c.copyAt.Y)); a.Kind != ui.Copy {
		t.Fatalf("a click on copy gave %+v", a)
	}
}

func TestCodeWraps(t *testing.T) {
	c := &Code{Source: strings.Repeat("x", 30), NoHeader: true}
	if h := c.Height(12); h != 1 {
		t.Fatalf("unwrapped height %d, want 1", h)
	}
	c.Focused = true
	c.Update(ui.Key("w"))
	if h := c.Height(12); h != 3 {
		t.Fatalf("wrapped height %d, want 3 rows of 10", h)
	}
}

const mdSample = "# Title\n\nSee [the docs](https://tuios.dev) and [more](https://example.com).\n\n- one\n- [x] two\n\n| a | b |\n| - | -: |\n| 1 | 2 |\n\n```go\nfunc x() {}\n```\n\n![a mark](mark.png)\n"

func TestMarkdownDrawsBlocksAndOpensLinks(t *testing.T) {
	f := frame(t, 60, 30, token.TrueColor)
	pic := &Image{Picture: solid(20, 20, color.White)}
	m := &Markdown{ID: hit.Key("md"), Source: mdSample, Focused: true,
		Image: func(url, alt string) Embed {
			if url == "mark.png" {
				return Picture(pic, 0)
			}
			return nil
		}}
	m.Draw(f, cell.Rect{W: 60, H: 30})
	got := f.Buf.String()
	for _, want := range []string{"Title", "See the docs and more.", "• one", "two", "func x() {}", "a", "b"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in:\n%s", want, got)
		}
	}
	if pic.cells.frames == nil {
		t.Fatal("the picture was not drawn")
	}
	if len(m.Links()) != 2 {
		t.Fatalf("links %+v", m.Links())
	}
	m.Update(ui.Key("tab"))
	m.Update(ui.Key("tab"))
	if a := m.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Text != "https://example.com" {
		t.Fatalf("enter gave %+v", a)
	}
	r := m.linkAt[0][0]
	if a := m.Update(ui.Click(r.X, r.Y)); a.Kind != ui.Activate || a.Text != "https://tuios.dev" {
		t.Fatalf("a click gave %+v", a)
	}
}

type stubEmbed struct{ draws int }

func (s *stubEmbed) Height(*ui.Frame, int) int { return 2 }

func (s *stubEmbed) Draw(f *ui.Frame, r cell.Rect) {
	s.draws++
	f.Text(r.X, r.Y, "LIVE", 0, r.W)
}

func TestMarkdownEmbedDrawsAFenceLive(t *testing.T) {
	f := frame(t, 40, 12, token.TrueColor)
	part := &stubEmbed{}
	calls := 0
	m := &Markdown{Source: "Before\n\n```demo\nsource\n```\n\n```go\nfunc x() {}\n```\n\nAfter",
		Embed: func(lang, src string) Embed {
			calls++
			if lang != "demo" {
				return nil
			}
			if src != "source" {
				t.Fatalf("the hook got %q", src)
			}
			return part
		}}
	m.Draw(f, cell.Rect{W: 40, H: 12})
	m.Draw(f, cell.Rect{W: 30, H: 12})
	got := f.Buf.String()
	for _, want := range []string{"Before", "LIVE", "func x() {}", "After"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "source") {
		t.Fatalf("the fence text shows:\n%s", got)
	}
	if calls != 2 || part.draws != 2 {
		t.Fatalf("the hook ran %d times and the part drew %d times, want 2 and 2", calls, part.draws)
	}
}

func TestMarkdownWrapsAtSpaces(t *testing.T) {
	f := frame(t, 12, 6, token.TrueColor)
	m := &Markdown{Source: "alpha beta gamma delta"}
	m.Draw(f, cell.Rect{W: 12, H: 6})
	lines := strings.Split(f.Buf.String(), "\n")
	if strings.TrimSpace(lines[0]) != "alpha beta" || strings.TrimSpace(lines[1]) != "gamma delta" {
		t.Fatalf("frame:\n%s", f.Buf.String())
	}
}

func TestQRCodeReadsBack(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color16} {
		f := frame(t, 60, 30, d)
		q := &QR{Text: "https://tuios.dev"}
		q.Draw(f, cell.Rect{W: 60, H: 30})
		code, err := qr.Encode(q.Text, qr.L)
		if err != nil {
			t.Fatal(err)
		}
		r := q.shown
		k := r.W / (code.Size + 2*qrQuiet)
		if k < 1 || r.W != (code.Size+2*qrQuiet)*k {
			t.Fatalf("%v: box %+v is not a whole scale of %d modules with the quiet zone", d, r, code.Size)
		}
		dark, _ := qrColors(d)
		for my := range code.Size + 2*qrQuiet {
			for mx := range code.Size + 2*qrQuiet {
				px, py := mx*k, my*k
				c := f.Buf.At(r.X+px, r.Y+py/2)
				st := f.Buf.Tab.StyleOf(c.Style)
				col := st.Fg
				if py%2 == 1 {
					col = st.Bg
				}
				x, y := mx-qrQuiet, my-qrQuiet
				want := x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y)
				if (col == dark) != want {
					t.Fatalf("%v: module %d,%d dark=%v, want %v", d, mx, my, col == dark, want)
				}
			}
		}
	}
}

func TestQRSaysWhenItDoesNotFit(t *testing.T) {
	f := frame(t, 10, 3, token.TrueColor)
	q := &QR{Text: "https://tuios.dev"}
	q.Draw(f, cell.Rect{W: 10, H: 3})
	if !strings.Contains(f.Buf.String(), "The QR") {
		t.Fatalf("frame:\n%s", f.Buf.String())
	}
}

var _ = []interface {
	Size(f *ui.Frame, w, h int) (int, int)
	Draw(f *ui.Frame, r cell.Rect)
}{(*Image)(nil), (*Code)(nil), (*Markdown)(nil), (*QR)(nil)}

func BenchmarkImageDecode(b *testing.B) {
	data := pngBytes(b, solid(320, 180, color.RGBA{10, 20, 30, 255}))
	for b.Loop() {
		if _, err := decodeClip(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkImageCellsWarm(b *testing.B) {
	f := frame(b, 40, 12, token.TrueColor)
	im := &Image{Data: halves(b)}
	im.Draw(f, cell.Rect{W: 40, H: 12})
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		im.Draw(f, cell.Rect{W: 40, H: 12})
		f.End()
	}
}

// TestTableWithoutCursorSelectsNoRow checks the table a document draws: it
// keeps no selected row through a draw and a sort, until a key moves it.
func TestTableWithoutCursorSelectsNoRow(t *testing.T) {
	f := testFrame(30, 5, token.TrueColor)
	tb := newTable()
	tb.Cursor = -1
	tb.Draw(f, cell.Rect{W: 30, H: 5})
	if tb.Cursor != -1 || tb.Current() != -1 {
		t.Fatalf("a draw selected row %d", tb.Cursor)
	}
	tb.Sort = 2
	f.Begin(f.Now)
	tb.Draw(f, cell.Rect{W: 30, H: 5})
	if tb.Cursor != -1 {
		t.Fatalf("a sort selected row %d", tb.Cursor)
	}
	tb.Update(ui.Key("down"))
	if tb.Cursor != 0 {
		t.Fatalf("down moved the cursor to %d, want the first row", tb.Cursor)
	}
}

func TestQRRetryAtLowerLevel(t *testing.T) {
	q := &QR{Text: strings.Repeat("a", 2000), Level: qr.H}
	if q.Modules() != 0 {
		t.Fatal("The test text must exceed the capacity of level H.")
	}
	q.Level = qr.L
	fresh := &QR{Text: q.Text, Level: q.Level}
	if got, want := q.Modules(), fresh.Modules(); want == 0 || got != want {
		t.Fatalf("After the change, got %d modules. A new code has %d.", got, want)
	}
	f := frame(t, 200, 100, token.TrueColor)
	q.Draw(f, cell.Rect{W: 200, H: 100})
	if q.shown.Empty() {
		t.Fatal("The QR code did not appear.")
	}
}
