package tuie2e

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const webpLossyDot = "VlA4ICwAAACwAQCdASoQABAAAoBCJaACdLoABGaAAP7qZf/2LOWwLx//PTP62/j/xkAAAA=="

type webpTestFrame struct {
	x, y, w, h    int
	fill          color.NRGBA
	lossy         bool
	clear, noOver bool
}

func webpChunk(name string, body []byte) []byte {
	out := binary.LittleEndian.AppendUint32([]byte(name), uint32(len(body)))
	out = append(out, body...)
	if len(body)%2 != 0 {
		out = append(out, 0)
	}
	return out
}

func webpSolid(w, h int, c color.NRGBA) []byte {
	var bits uint64
	var n uint
	out := []byte{0x2f}
	put := func(v uint64, width uint) {
		bits |= v << n
		for n += width; n >= 8; n -= 8 {
			out = append(out, byte(bits))
			bits >>= 8
		}
	}
	put(uint64(w-1), 14)
	put(uint64(h-1), 14)
	put(1, 1)
	put(0, 3)
	put(0, 3)
	for _, v := range []uint8{c.G, c.R, c.B, c.A, 0} {
		put(0b101, 3)
		put(uint64(v), 8)
	}
	put(0, 7)
	return webpChunk("VP8L", out)
}

func animatedWebP(t *testing.T, w, h, delay int, frames ...webpTestFrame) []byte {
	t.Helper()
	u24 := func(v int) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16)} }
	body := []byte("WEBP")
	body = append(body, webpChunk("VP8X", bytes.Join([][]byte{{0x12, 0, 0, 0}, u24(w - 1), u24(h - 1)}, nil))...)
	body = append(body, webpChunk("ANIM", make([]byte, 6))...)
	for _, f := range frames {
		pixels := webpSolid(f.w, f.h, f.fill)
		if f.lossy {
			var err error
			if pixels, err = base64.StdEncoding.DecodeString(webpLossyDot); err != nil {
				t.Fatal(err)
			}
		}
		var flags byte
		if f.clear {
			flags |= 1
		}
		if f.noOver {
			flags |= 2
		}
		head := bytes.Join([][]byte{u24(f.x / 2), u24(f.y / 2), u24(f.w - 1), u24(f.h - 1), u24(delay), {flags}}, nil)
		body = append(body, webpChunk("ANMF", append(head, pixels...))...)
	}
	return webpChunk("RIFF", body)
}

// TestFilePreviewStepsAnAnimatedWebP asks a daemon for the frames of an
// animated WebP and reads the colors back: a patch over a whole picture, a
// patch that leaves when its frame ends, a see-through patch that blends, one
// that replaces what it covers, and a lossy patch with its real color. The
// frames are asked for in order, then the third alone, then from the second
// on, so an answer cannot hang on what the daemon kept from the call before.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with webpColors not called, the lossy patch reads about 190,66,41.
//   - with the clear of a frame's rectangle cut from webpClip.walk, frame 3
//     still shows the patch of frame 2.
func TestFilePreviewStepsAnAnimatedWebP(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "home", "--detach"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	path := filepath.Join(base, "move.webp")
	data := animatedWebP(t, 64, 48, 50,
		webpTestFrame{w: 64, h: 48, fill: red},
		webpTestFrame{x: 8, y: 8, w: 16, h: 16, fill: blue, clear: true},
		webpTestFrame{x: 32, y: 8, w: 16, h: 16, fill: color.NRGBA{0, 0, 255, 128}},
		webpTestFrame{x: 32, y: 8, w: 16, h: 16, fill: color.NRGBA{0, 0, 255, 128}, noOver: true},
		webpTestFrame{x: 8, y: 28, w: 16, h: 16, lossy: true},
	)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	points := []image.Point{{2, 2}, {16, 16}, {40, 16}, {16, 36}}
	none := color.NRGBA{}
	mix, half := color.NRGBA{127, 0, 128, 255}, color.NRGBA{0, 0, 255, 128}
	want := [][]color.NRGBA{
		{red, red, red, red},
		{red, blue, red, red},
		{red, none, mix, red},
		{red, none, half, red},
		{red, none, half, {201, 60, 30, 255}},
	}
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 3 }
	check := func(why, b64 string, frame int) {
		t.Helper()
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ASSERTION: %s: frame %d is no picture: %v", why, frame, err)
		}
		if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 {
			t.Fatalf("ASSERTION: %s: frame %d is %v, want 64 x 48", why, frame, img.Bounds())
		}
		for i, p := range points {
			got, w := color.NRGBAModel.Convert(img.At(p.X, p.Y)).(color.NRGBA), want[frame-1][i]
			if !near(got.R, w.R) || !near(got.G, w.G) || !near(got.B, w.B) || !near(got.A, w.A) {
				t.Errorf("ASSERTION: %s: frame %d at %v is %v, want %v", why, frame, p, got, w)
			}
		}
	}
	c := dialFileVerbs(t, base)
	page := func(why string, n int) {
		t.Helper()
		var p struct {
			Kind, Image string
			Pages, Page int
		}
		c.must("file-preview", map[string]any{"path": path, "page": n}, &p)
		if p.Kind != "image" || p.Pages != 5 || p.Page != n {
			t.Fatalf("ASSERTION: %s: got %s frame %d of %d, want image frame %d of 5", why, p.Kind, p.Page, p.Pages, n)
		}
		check(why, p.Image, n)
	}
	for n := range want {
		page("in order", n+1)
	}
	page("the third alone", 3)
	var run struct {
		Frames []string
		Delays []int
		Pages  int
	}
	c.must("file-preview", map[string]any{"path": path, "frames": 12, "frame_from": 1}, &run)
	if len(run.Frames) != 4 || run.Pages != 5 || !slices.Equal(run.Delays, []int{50, 50, 50, 50}) {
		t.Fatalf("ASSERTION: from the second frame: %d frames of %d with delays %v, want 4 of 5 with 50 ms each", len(run.Frames), run.Pages, run.Delays)
	}
	for i, f := range run.Frames {
		check("from the second frame", f, i+2)
	}
	var cut struct{ Kind, Note string }
	if err := os.WriteFile(path, data[:len(data)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	c.must("file-preview", map[string]any{"path": path, "page": 5}, &cut)
	if cut.Kind == "" {
		t.Error("ASSERTION: half a WebP got no answer")
	}
}

var quickLookLongClip = regexp.MustCompile(`Frame (\d+) of 90`)

// TestQuickLookPlaysAWebP opens an animated WebP of 90 frames, which is more
// than the client holds at once, and plays it past its end and round again.
// The artifact is the frame quick-look-webp-play.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md): with .webp cut from
// quickLookClipExt, the test fails at "tab did not go
// inside", with no "space play" to press.
func TestQuickLookPlaysAWebP(t *testing.T) {
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, nil, out)
	var frames []webpTestFrame
	for i := range 90 {
		frames = append(frames, webpTestFrame{w: 200, h: 100, fill: color.NRGBA{uint8(i * 2), 0, 255, 255}})
	}
	if err := os.WriteFile(filepath.Join(dir, "zspin.webp"), animatedWebP(t, 200, 100, 20, frames...), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list zspin.webp", []string{"zspin.webp"}, nil)
	quickLookFocusRail(t, term, "zspin.webp")
	sendKeys(t, term, " ")
	railLists(t, term, "the WebP did not show", []string{"Frame 1 of 90"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "space play"}, nil)
	sendKeys(t, term, " ")
	last, high, rounds := 0, 0, 0
	waitUntil(t, "the WebP did not play round again", 3*uiTimeout, func() (bool, string) {
		if m := quickLookLongClip.FindStringSubmatch(term.Screen().Text()); m != nil {
			n, _ := strconv.Atoi(m[1])
			if n < last {
				rounds++
			}
			last, high = n, max(high, n)
		}
		return rounds >= 1 && high > 80 && last > 5, fmt.Sprintf("frame %d, highest %d, rounds %d\n%s", last, high, rounds, term.Snapshot())
	})
	saveCockpitFrames(t, term, "quick-look-webp-play", hostPictures(t, []byte(out.String()))...)
	sendKeys(t, term, " ")
	railLists(t, term, "space did not pause", []string{"space play"}, nil)
	alive(t, term, "after the WebP")
}

func TestQuickLookStillWebPColors(t *testing.T) {
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, []string{"TUIOS_KITTY_GRAPHICS=1", "TERM=xterm-kitty"}, out)
	data, err := os.ReadFile("../../ui/examples/gallery/app/media/mark.webp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zmark.webp"), data, 0600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list the picture", []string{"zmark.webp"}, nil)
	quickLookFocusRail(t, term, "zmark.webp")
	sendKeys(t, term, " ")
	waitUntil(t, "Quick Look draws the still picture", uiTimeout, func() (bool, string) {
		return len(hostPictures(t, []byte(out.String()))) > 0, term.Snapshot()
	})
	pics := hostPictures(t, []byte(out.String()))
	saveCockpitFrames(t, term, "still-webp", pics...)
	img := pics[len(pics)-1].Pixels
	b := img.Bounds()
	got := color.NRGBAModel.Convert(img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2)).(color.NRGBA)
	t.Logf("center pixel %v in %v", got, b)
	if got != (color.NRGBA{R: 38, G: 37, B: 58, A: 255}) {
		t.Errorf("got %v, want 38 37 58 255", got)
	}
}
