package kit

import (
	"image"
	"image/color"
	"sync"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// TestReviewCodeClippedWideCharShiftsNextToken checks that when a wide
// character in a Code token is clipped at the right edge of f.ClipRect(), the
// following token does not shift left and draw into the clipped column.
func TestReviewCodeClippedWideCharShiftsNextToken(t *testing.T) {
	th := token.MustDerive(token.Seeds{
		Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
	}).Fit(token.TrueColor)
	f := ui.NewFrame(30, 5, th)
	f.Begin(time.Now())

	c := &Code{
		Source:   "a := \"中\"+1\n",
		Lang:     "go",
		NoHeader: true,
	}
	prev := f.Clip(cell.Rect{X: 0, Y: 0, W: 8, H: 5})
	c.Draw(f, cell.Rect{X: 0, Y: 0, W: 30, H: 5})
	f.Restore(prev)

	if got := f.Buf.At(6, 0).Rune; got != '"' {
		t.Fatalf("setup cell(6,0) = %q, want '\"'", rune(got))
	}
	if got := f.Buf.At(7, 0).Rune; got != ' ' {
		t.Fatalf("clipped cell(7,0) = %q, want ' ' (following '+' shifted into clipped wide char)", rune(got))
	}
}

// TestReviewImageLargeTruecolorStyleOverflow checks that encoding a large
// truecolor image with more than 65,535 unique cell styles does not wrap a
// uint16 style index and alias bottom cells onto top-left pixel colors.
func TestReviewImageLargeTruecolorStyleOverflow(t *testing.T) {
	const cols, rows = 260, 260
	pw, ph := cols*samplesX, rows*samplesY
	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for cy := range rows {
		bot := color.RGBA{0, uint8(cy & 0xff), uint8(10 + (cy >> 8)), 255}
		for cx := range cols {
			top := color.RGBA{uint8(cx & 0xff), 0, uint8(cx >> 8), 255}
			for dy := range samplesY {
				c := top
				if dy >= samplesY/2 {
					c = bot
				}
				y := cy*samplesY + dy
				off := img.PixOffset(cx*samplesX, y)
				for dx := range samplesX {
					p := off + dx*4
					img.Pix[p] = c.R
					img.Pix[p+1] = c.G
					img.Pix[p+2] = c.B
					img.Pix[p+3] = 255
				}
			}
		}
	}

	th := token.MustDerive(token.Seeds{
		Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
	}).Fit(token.TrueColor)
	f := ui.NewFrame(cols, rows, th)
	f.Begin(time.Now())

	im := &Image{Picture: img, Fit: FitCover, Blocks: BlocksHalf}
	im.Draw(f, cell.Rect{X: 0, Y: 0, W: cols, H: rows})

	st0 := f.Buf.Tab.StyleOf(f.Buf.At(0, 0).Style)
	stWrap := f.Buf.Tab.StyleOf(f.Buf.At(65536%cols, 65536/cols).Style)
	if st0.Fg == cell.Default && st0.Bg == cell.Default {
		t.Fatalf("setup cell(0,0) unexpectedly default style: %+v", st0)
	}
	if stWrap == st0 {
		t.Fatalf("cell(%d,%d) aliased cell(0,0) style %+v due to uint16 style index wrap", 65536%cols, 65536/cols, stWrap)
	}

	f.Buf.Tab.Reset()
	im.Draw(f, cell.Rect{X: 0, Y: 0, W: cols, H: rows})
	st0After := f.Buf.Tab.StyleOf(f.Buf.At(0, 0).Style)
	stWrapAfter := f.Buf.Tab.StyleOf(f.Buf.At(65536%cols, 65536/cols).Style)
	if st0After != st0 {
		t.Fatalf("after reset cell(0,0) = %+v, want %+v", st0After, st0)
	}
	if stWrapAfter == st0After {
		t.Fatalf("after reset cell(%d,%d) aliased cell(0,0)", 65536%cols, 65536/cols)
	}
}

// TestReviewImageViewerConcurrentReadout checks that concurrent calls to the
// read-only getter ImageViewer.Readout() after Draw do not data-race.
func TestReviewImageViewerConcurrentReadout(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	th := token.MustDerive(token.Seeds{
		Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
	}).Fit(token.TrueColor)
	f := ui.NewFrame(40, 20, th)
	f.Begin(time.Now())

	v := &ImageViewer{Picture: img, NoReadout: true}
	v.Draw(f, cell.Rect{X: 0, Y: 0, W: 40, H: 20})

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				_ = v.Readout()
			}
		}()
	}
	wg.Wait()
}

// TestReviewImageCoverSpillReported checks that Image.Draw still reports a
// clip spill when FitCover sets dst == body and body extends past f.ClipRect().
func TestReviewImageCoverSpillReported(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, 100, 50, 255
	}

	th := token.MustDerive(token.Seeds{
		Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
	}).Fit(token.TrueColor)
	f := ui.NewFrame(20, 10, th)
	f.Begin(time.Now())
	prev := f.Clip(cell.Rect{X: 0, Y: 0, W: 8, H: 6})
	im := &Image{Picture: img, Fit: FitCover}
	im.Draw(f, cell.Rect{X: 0, Y: 0, W: 12, H: 6})
	f.Restore(prev)

	if _, n := f.Spills(); n == 0 {
		t.Fatal("Spills() = 0, want > 0 when FitCover image extends past clip rect")
	}
}
