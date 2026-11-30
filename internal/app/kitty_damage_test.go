package app

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

// withAnimatingHost installs a host that advertises frame edits, which is what
// the damage path needs before it will emit a patch at all.
func withAnimatingHost(t *testing.T) {
	t.Helper()
	withClientCaps(t, &HostCapabilities{
		TerminalName:   "kitty",
		KittyGraphics:  true,
		KittyAnimation: true,
		TrueColor:      true,
		CellWidth:      10,
		CellHeight:     20,
	})
}

func newDamagePassthrough(t *testing.T) *KittyPassthrough {
	t.Helper()
	kp := newTestKitty(t, KittyPassthroughOptions{Output: io.Discard})
	if !kp.IsEnabled() {
		t.Fatal("passthrough not enabled for a kitty host")
	}
	return kp
}

// emitAndCapture runs one frame through the damage path and returns both the
// decision and exactly the bytes that frame appended to the host stream.
func emitAndCapture(
	kp *KittyPassthrough,
	windowID string,
	hostID uint32,
	format vt.KittyGraphicsFormat,
	compression vt.KittyGraphicsCompression,
	width, height int,
	raw []byte,
) (bitmapUpdate, []byte) {
	before := len(kp.pendingOutput)
	update := kp.emitBitmap(windowID, hostID, format, compression, width, height, raw, true)
	return update, append([]byte(nil), kp.pendingOutput[before:]...)
}

// makeBitmap builds a deterministic bitmap that is not uniform, so a copied
// rectangle landing at the wrong offset shows up as a mismatch.
func makeBitmap(width, height, bpp int, seed int) []byte {
	b := make([]byte, width*height*bpp)
	for i := range b {
		b[i] = byte(i*31 + seed*97 + i/7)
	}
	return b
}

// paintRect overwrites a rectangle with a recognisable ramp.
func paintRect(b []byte, width, bpp, x, y, w, h, seed int) {
	stride := width * bpp
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			off := row*stride + col*bpp
			for k := range bpp {
				b[off+k] = byte(seed*13 + row*7 + col*3 + k)
			}
		}
	}
}

// splitAPC pulls the individual APC sequences out of a host byte stream.
func splitAPC(t *testing.T, out []byte) [][]byte {
	t.Helper()
	var seqs [][]byte
	rest := out
	for {
		start := bytes.Index(rest, []byte("\x1b_G"))
		if start < 0 {
			break
		}
		rest = rest[start+3:]
		end := bytes.Index(rest, []byte("\x1b\\"))
		if end < 0 {
			t.Fatalf("unterminated APC sequence in host output: %q", rest)
		}
		seqs = append(seqs, rest[:end])
		rest = rest[end+2:]
	}
	return seqs
}

// replayHost is an independent reference kitty host holding one image, so
// patches can be applied to it exactly as a kitty terminal would apply them.
// It implements only the protocol slice the damage path emits: a=f edits of
// a frame (r=N), a=f that adds a frame over a copy of another (c=N), chunked
// with m=1, applied with X=1 overwrite or X=0 alpha blend, a=c copies of a
// whole frame onto another, and a=a switches of the frame on screen. It is written from the kitty spec rather than sharing code
// with the patch builder, so the round trip is checked against a second
// reading of the protocol, not against the code under test.
type replayHost struct {
	id  uint32
	img *replayImage
	// pending accumulates a chunked a=f: the first chunk carries the frame
	// parameters, continuation chunks carry only payload.
	pendingCmd  *vt.KittyCommand
	pendingData []byte
}

// replayImage is what the host holds under an id.
type replayImage struct {
	Width  int
	Height int
	Format vt.KittyGraphicsFormat
	Data   []byte
	// Extra are the frames after the root frame, and Shown the number of
	// the frame on screen, 1 for the root frame.
	Extra [][]byte
	Shown int
}

// frame returns the pixels of frame n, 1 for the root frame, or nil.
func (img *replayImage) frame(n int) []byte {
	switch {
	case n == 1:
		return img.Data
	case n >= 2 && n-2 < len(img.Extra):
		return img.Extra[n-2]
	}
	return nil
}

func newReplayHost(id uint32, format vt.KittyGraphicsFormat, width, height int, data []byte) *replayHost {
	return &replayHost{id: id, img: &replayImage{
		Width:  width,
		Height: height,
		Format: format,
		Data:   append([]byte(nil), data...),
	}}
}

// image returns what the host now shows under this id: the frame on screen.
func (h *replayHost) image(t *testing.T) *replayImage {
	t.Helper()
	if h.img == nil {
		t.Fatalf("host no longer holds image %d at all", h.id)
	}
	shown := *h.img
	if data := h.img.frame(max(h.img.Shown, 1)); data != nil {
		shown.Data = data
	}
	return &shown
}

func (h *replayHost) handle(cmd *vt.KittyCommand) error {
	if h.pendingCmd != nil {
		h.pendingData = append(h.pendingData, cmd.Data...)
		if cmd.More {
			return nil
		}
		full := *h.pendingCmd
		full.Data = h.pendingData
		h.pendingCmd, h.pendingData = nil, nil
		return h.applyFrameEdit(&full)
	}
	switch cmd.Action {
	case vt.KittyActionFrame:
	case vt.KittyActionCompose:
		// r is the source frame and c the destination, the whole image.
		if h.img == nil || cmd.ImageID != h.id {
			return fmt.Errorf("ENOENT: image %d not found", cmd.ImageID)
		}
		src, dst := h.img.frame(cmd.Rows), h.img.frame(cmd.Columns)
		if src == nil || dst == nil {
			return fmt.Errorf("ENOENT: no frame %d or %d", cmd.Rows, cmd.Columns)
		}
		copy(dst, src)
		return nil
	case vt.KittyActionAnimation:
		if h.img == nil || cmd.ImageID != h.id {
			return fmt.Errorf("ENOENT: image %d not found", cmd.ImageID)
		}
		if h.img.frame(cmd.Columns) == nil {
			return fmt.Errorf("no frame %d to show", cmd.Columns)
		}
		h.img.Shown = cmd.Columns
		return nil
	default:
		return fmt.Errorf("unsupported action %c", cmd.Action)
	}
	if cmd.More {
		first := *cmd
		first.Data = nil
		h.pendingCmd = &first
		h.pendingData = append([]byte(nil), cmd.Data...)
		return nil
	}
	return h.applyFrameEdit(cmd)
}

// applyFrameEdit applies one complete a=f. In a=f, r names the target frame,
// or with no r, c names the frame a new frame starts as a copy of; x/y the
// destination offset, s/v the source rectangle, and X=1 means overwrite
// rather than blend.
func (h *replayHost) applyFrameEdit(cmd *vt.KittyCommand) error {
	if h.img == nil || cmd.ImageID != h.id {
		return fmt.Errorf("ENOENT: image %d not found", cmd.ImageID)
	}
	target := h.img.frame(cmd.Rows)
	if cmd.Rows == 0 {
		base := h.img.frame(cmd.Columns)
		if base == nil {
			return fmt.Errorf("a new frame needs a base frame here (c=%d)", cmd.Columns)
		}
		target = append([]byte(nil), base...)
		h.img.Extra = append(h.img.Extra, target)
	}
	if target == nil {
		return fmt.Errorf("ENOENT: no frame %d", cmd.Rows)
	}
	if cmd.Compression != vt.KittyCompressionNone {
		return fmt.Errorf("compressed patches are not supported")
	}
	img := h.img
	data := target
	bpp := rawBytesPerPixel(img.Format)
	if bpp == 0 {
		return fmt.Errorf("image format %d is not raw pixels", img.Format)
	}
	srcW, srcH := cmd.Width, cmd.Height
	if srcW <= 0 {
		srcW = img.Width
	}
	if srcH <= 0 {
		srcH = img.Height
	}
	dstX, dstY := cmd.SourceX, cmd.SourceY
	if dstX < 0 || dstY < 0 || dstX+srcW > img.Width || dstY+srcH > img.Height {
		return fmt.Errorf("frame rectangle out of bounds")
	}
	srcBPP := rawBytesPerPixel(cmd.Format)
	if srcBPP == 0 {
		srcBPP = bpp
	}
	if len(cmd.Data) < srcW*srcH*srcBPP {
		return fmt.Errorf("frame data too short: %d bytes for %dx%d", len(cmd.Data), srcW, srcH)
	}
	overwrite := cmd.XOffset == 1
	dstStride := img.Width * bpp
	srcStride := srcW * srcBPP
	for row := range srcH {
		so := row * srcStride
		do := (dstY+row)*dstStride + dstX*bpp
		if overwrite && srcBPP == bpp {
			copy(data[do:do+srcStride], cmd.Data[so:so+srcStride])
			continue
		}
		for col := range srcW {
			replayBlendPixel(data[do+col*bpp:], bpp, cmd.Data[so+col*srcBPP:], srcBPP, overwrite)
		}
	}
	return nil
}

// replayBlendPixel writes one source pixel over one destination pixel. A
// source without an alpha channel is opaque.
func replayBlendPixel(dst []byte, dstBPP int, src []byte, srcBPP int, overwrite bool) {
	alpha := 255
	if srcBPP == 4 {
		alpha = int(src[3])
	}
	if overwrite || alpha == 255 {
		copy(dst[:min(dstBPP, srcBPP)], src[:min(dstBPP, srcBPP)])
		if dstBPP == 4 && srcBPP == 3 {
			dst[3] = 255
		}
		return
	}
	if alpha == 0 {
		return
	}
	inv := 255 - alpha
	for i := range 3 {
		dst[i] = byte((int(src[i])*alpha + int(dst[i])*inv) / 255)
	}
	if dstBPP == 4 {
		dst[3] = byte(alpha + int(dst[3])*inv/255)
	}
}

func (h *replayHost) replay(t *testing.T, out []byte) {
	t.Helper()
	seqs := splitAPC(t, out)
	if len(seqs) == 0 {
		t.Fatal("no APC sequences to replay")
	}
	for _, seq := range seqs {
		cmd, err := vt.ParseKittyCommand(seq)
		if err != nil {
			t.Fatalf("host could not parse %q: %v", seq, err)
		}
		if err := h.handle(cmd); err != nil {
			t.Fatalf("host rejected sequence %q: %v", seq, err)
		}
	}
}

func rectContaining(rects []damageRect, x, y int) string {
	for _, r := range rects {
		if x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h {
			return fmt.Sprintf("inside rect %+v", r)
		}
	}
	return "outside every damage rect"
}

// assertHostShowsFrame is the round trip itself: after the patches, the pixels
// the host holds must be the pixels the guest drew.
func assertHostShowsFrame(t *testing.T, host *replayHost, want []byte, width, height, bpp int, rects []damageRect) {
	t.Helper()
	img := host.image(t)
	if img.Width != width || img.Height != height {
		t.Fatalf("host image is now %dx%d, want %dx%d", img.Width, img.Height, width, height)
	}
	got := img.Data
	if len(want) != len(got) {
		t.Fatalf("host holds %d bytes, frame is %d bytes", len(got), len(want))
	}
	stride := width * bpp
	for i := range want {
		if want[i] == got[i] {
			continue
		}
		x, y := (i%stride)/bpp, i/stride
		t.Fatalf("round trip lost pixel (%d,%d) channel %d: want %d, got %d (%s)",
			x, y, i%bpp, want[i], got[i], rectContaining(rects, x, y))
	}
}

// TestBitmapPatchRoundTripReproducesFrame is the property the whole damage path
// exists to keep: whatever tuios sends as frame edits, a correct kitty host
// applying them ends up holding exactly the bitmap the guest drew.
func TestBitmapPatchRoundTripReproducesFrame(t *testing.T) {
	cases := []struct {
		name   string
		width  int
		height int
		format vt.KittyGraphicsFormat
		mutate func(b []byte, width, height, bpp int)
	}{
		{
			name: "one small change", width: 96, height: 64, format: vt.KittyFormatRGBA,
			mutate: func(b []byte, w, _, bpp int) { paintRect(b, w, bpp, 10, 10, 3, 3, 1) },
		},
		{
			name: "scattered changes", width: 96, height: 64, format: vt.KittyFormatRGBA,
			mutate: func(b []byte, w, _, bpp int) {
				paintRect(b, w, bpp, 0, 0, 4, 4, 2)
				paintRect(b, w, bpp, 40, 20, 9, 5, 3)
				paintRect(b, w, bpp, 70, 33, 12, 7, 4)
				paintRect(b, w, bpp, 33, 55, 6, 6, 5)
			},
		},
		{
			// The grid is 32 px wide and 8 rows tall, so the final tile and the
			// final band are both partial whenever the bitmap does not divide
			// evenly. A rectangle clipped wrong here writes past the row.
			name: "last row and last column", width: 96, height: 64, format: vt.KittyFormatRGBA,
			mutate: func(b []byte, w, h, bpp int) {
				paintRect(b, w, bpp, w-1, h-1, 1, 1, 6)
				paintRect(b, w, bpp, 0, h-1, w, 1, 7)
				paintRect(b, w, bpp, w-1, 0, 1, h, 8)
			},
		},
		{
			name: "geometry off the grid", width: 69, height: 29, format: vt.KittyFormatRGBA,
			mutate: func(b []byte, w, h, bpp int) {
				paintRect(b, w, bpp, 33, 9, 4, 4, 9)
				paintRect(b, w, bpp, 1, 0, 2, 2, 10)
				paintRect(b, w, bpp, w-1, h-1, 1, 1, 11)
			},
		},
		{
			name: "three byte pixels off the grid", width: 45, height: 21, format: vt.KittyFormatRGB,
			mutate: func(b []byte, w, h, bpp int) {
				paintRect(b, w, bpp, 40, 16, 5, 5, 12)
				paintRect(b, w, bpp, 0, 8, 3, 1, 13)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withAnimatingHost(t)
			kp := newDamagePassthrough(t)

			bpp := rawBytesPerPixel(tc.format)
			const hostID = uint32(7)
			old := makeBitmap(tc.width, tc.height, bpp, 1)

			if update, out := emitAndCapture(kp, "win", hostID, tc.format,
				vt.KittyCompressionNone, tc.width, tc.height, old); update != bitmapFull || len(out) != 0 {
				t.Fatalf("seed frame: update=%v, %d bytes appended; want bitmapFull and nothing appended",
					update, len(out))
			}

			host := newReplayHost(hostID, tc.format, tc.width, tc.height, old)

			next := append([]byte(nil), old...)
			tc.mutate(next, tc.width, tc.height, bpp)

			update, out := emitAndCapture(kp, "win", hostID, tc.format,
				vt.KittyCompressionNone, tc.width, tc.height, next)
			if update != bitmapPatched {
				t.Fatalf("changed frame: update=%v, want bitmapPatched", update)
			}

			host.replay(t, out)
			assertHostShowsFrame(t, host, next, tc.width, tc.height, bpp,
				damageRects(old, next, tc.width, tc.height, bpp))
		})
	}
}

// TestBitmapWidePatchIsNeverChunked pins the shape of a patch, not just its
// pixels.
//
// A rectangle wider than one escape can carry used to be split across m=
// continuation escapes, and this test used to require that split. It passed,
// because the replay host below reassembles continuations the way the protocol
// reads. A real kitty does not. A continuation carries no a= key, so kitty
// routes it to the transmit handler, which finishes the load as a whole image
// and leaves the image the size of the patch: measured on kitty 0.48.2, a
// 100x40 patch of a 160x60 image turned the whole image the patch's colour.
//
// So the assertion is now the opposite one. Every patch is a single escape
// with an a= key and no m= key, whatever the shape of the damage, and the
// round trip still has to reproduce the frame afterwards.
func TestBitmapWidePatchIsNeverChunked(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	const (
		width  = 256
		height = 16
		bpp    = 4
		hostID = uint32(7)
	)
	old := makeBitmap(width, height, bpp, 1)
	if update, _ := emitAndCapture(kp, "win", hostID, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, width, height, old); update != bitmapFull {
		t.Fatalf("seed frame: update=%v, want bitmapFull", update)
	}
	host := newReplayHost(hostID, vt.KittyFormatRGBA, width, height, old)

	// A full-width band: 256 x 8 x 4 bytes is 8192, which is more than twice
	// what one escape can carry, so the unsplit patch would have been chunked.
	next := append([]byte(nil), old...)
	paintRect(next, width, bpp, 0, 0, width, damageBandHeight, 3)

	update, out := emitAndCapture(kp, "win", hostID, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, width, height, next)
	if update != bitmapPatched {
		t.Fatalf("changed frame: update=%v, want bitmapPatched", update)
	}

	seqs := splitAPC(t, out)
	if len(seqs) < 2 {
		t.Fatalf("expected the band to be split into several patches, got %d", len(seqs))
	}
	for i, seq := range seqs {
		params, payload, ok := strings.Cut(strings.TrimSuffix(
			strings.TrimPrefix(string(seq), "\x1b_G"), "\x1b\\"), ";")
		if !ok {
			// The frame copy and the frame switch around the edits carry no
			// pixels.
			if strings.HasPrefix(params, "a=c,") || strings.HasPrefix(params, "a=a,") {
				continue
			}
			t.Fatalf("patch %d has no payload separator: %q", i, seq)
		}
		keys := strings.Split(params, ",")
		if !slices.Contains(keys, "a=f") {
			t.Errorf("patch %d does not carry a=f: %q", i, params)
		}
		for _, k := range keys {
			if strings.HasPrefix(k, "m=") {
				t.Errorf("patch %d is chunked (%s): a continuation escape is "+
					"not a frame edit, and kitty resizes the image instead of "+
					"patching it", i, k)
			}
		}
		if len(payload) > 4096 {
			t.Errorf("patch %d carries %d base64 bytes, more than one escape holds",
				i, len(payload))
		}
	}

	host.replay(t, out)
	assertHostShowsFrame(t, host, next, width, height, bpp,
		splitPatchRects(damageRects(old, next, width, height, bpp), bpp))
}

// TestSplitPatchRectsFitOneEscape checks the splitter over shapes that are
// awkward in both directions: too wide for one escape, too tall, and both.
func TestSplitPatchRectsFitOneEscape(t *testing.T) {
	for _, bpp := range []int{3, 4} {
		for _, r := range []damageRect{
			{x: 0, y: 0, w: 1, h: 1},
			{x: 5, y: 7, w: 32, h: 8},
			{x: 0, y: 0, w: 4096, h: 1},
			{x: 0, y: 0, w: 1, h: 4096},
			{x: 11, y: 13, w: 1920, h: 1080},
		} {
			got := splitPatchRects([]damageRect{r}, bpp)
			covered := map[[2]int]bool{}
			for _, p := range got {
				if p.w*p.h*bpp > maxPatchPayload {
					t.Errorf("bpp=%d rect=%+v: piece %+v needs %d bytes, more than one escape holds",
						bpp, r, p, p.w*p.h*bpp)
				}
				if p.x < r.x || p.y < r.y || p.x+p.w > r.x+r.w || p.y+p.h > r.y+r.h {
					t.Errorf("bpp=%d rect=%+v: piece %+v falls outside it", bpp, r, p)
				}
				for y := p.y; y < p.y+p.h; y++ {
					for x := p.x; x < p.x+p.w; x++ {
						if covered[[2]int{x, y}] {
							t.Fatalf("bpp=%d rect=%+v: pixel (%d,%d) is in two pieces",
								bpp, r, x, y)
						}
						covered[[2]int{x, y}] = true
					}
				}
			}
			if len(covered) != r.w*r.h {
				t.Errorf("bpp=%d rect=%+v: pieces cover %d pixels, want %d",
					bpp, r, len(covered), r.w*r.h)
			}
		}
	}
}

// TestBitmapPatchRoundTripAcrossFrames walks several frames through the same
// host image, because every patch after the first is measured against a bitmap
// the host built from patches rather than from a transmission.
func TestBitmapPatchRoundTripAcrossFrames(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	const (
		width  = 96
		height = 64
		bpp    = 4
		hostID = uint32(3)
	)
	frame := makeBitmap(width, height, bpp, 1)
	if update, _ := emitAndCapture(kp, "win", hostID, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, width, height, frame); update != bitmapFull {
		t.Fatalf("seed frame: update=%v, want bitmapFull", update)
	}
	host := newReplayHost(hostID, vt.KittyFormatRGBA, width, height, frame)

	for step := range 6 {
		prev := append([]byte(nil), frame...)
		frame = append([]byte(nil), frame...)
		paintRect(frame, width, bpp, (step*13)%80, (step*9)%56, 7, 5, step+20)

		update, out := emitAndCapture(kp, "win", hostID, vt.KittyFormatRGBA,
			vt.KittyCompressionNone, width, height, frame)
		if update != bitmapPatched {
			t.Fatalf("frame %d: update=%v, want bitmapPatched", step, update)
		}
		host.replay(t, out)
		assertHostShowsFrame(t, host, frame, width, height, bpp,
			damageRects(prev, frame, width, height, bpp))
	}
}

// TestBitmapUnchangedFrameSendsNothing covers the idle guest: a page that stops
// animating re-sends the same pixels and must cost nothing on the wire.
func TestBitmapUnchangedFrameSendsNothing(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	bitmap := makeBitmap(96, 64, 4, 2)
	if update, _ := emitAndCapture(kp, "win", 1, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, bitmap); update != bitmapFull {
		t.Fatalf("seed frame: update=%v, want bitmapFull", update)
	}

	update, out := emitAndCapture(kp, "win", 1, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, append([]byte(nil), bitmap...))
	if update != bitmapUnchanged {
		t.Fatalf("identical frame: update=%v, want bitmapUnchanged", update)
	}
	if len(out) != 0 {
		t.Fatalf("identical frame appended %d bytes: %q", len(out), out)
	}
}

// TestBitmapNonDiffablePayloadsGoWhole guards the regression that started this:
// a 3-byte payload declaring a large image was treated as a bitmap, so a later
// frame was compared against pixels that were never there.
func TestBitmapNonDiffablePayloadsGoWhole(t *testing.T) {
	cases := []struct {
		name        string
		format      vt.KittyGraphicsFormat
		compression vt.KittyGraphicsCompression
		payload     []byte
	}{
		{"short payload", vt.KittyFormatRGBA, vt.KittyCompressionNone, []byte{1, 2, 3}},
		{"zlib compressed", vt.KittyFormatRGBA, vt.KittyCompressionZlib, zlibCompress(makeBitmap(96, 64, 4, 4))},
		{"png format", vt.KittyFormatPNG, vt.KittyCompressionNone, []byte("\x89PNG\r\n\x1a\n and some more bytes")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withAnimatingHost(t)
			kp := newDamagePassthrough(t)

			seed := makeBitmap(96, 64, 4, 5)
			if update, _ := emitAndCapture(kp, "win", 9, vt.KittyFormatRGBA,
				vt.KittyCompressionNone, 96, 64, seed); update != bitmapFull {
				t.Fatal("seed frame did not go whole")
			}
			if kp.bitmapCacheFor("win", 9) == nil {
				t.Fatal("seed frame left no cache entry")
			}

			update, out := emitAndCapture(kp, "win", 9, tc.format, tc.compression, 96, 64, tc.payload)
			if update != bitmapFull {
				t.Fatalf("update=%v, want bitmapFull", update)
			}
			if len(out) != 0 {
				t.Fatalf("appended %d bytes for a frame the caller sends whole", len(out))
			}
			if entry := kp.bitmapCacheFor("win", 9); entry != nil {
				t.Fatalf("cache entry survived an undiffable frame (%d bytes, %dx%d): "+
					"a later frame would patch against pixels the host never got",
					len(entry.data), entry.width, entry.height)
			}

			// The host now holds whatever that payload drew, which we cannot
			// reason about, so the next raw frame must go whole as well.
			if update, _ := emitAndCapture(kp, "win", 9, vt.KittyFormatRGBA,
				vt.KittyCompressionNone, 96, 64, seed); update != bitmapFull {
				t.Fatalf("frame after an undiffable one: update=%v, want bitmapFull", update)
			}
		})
	}
}

// TestBitmapWithoutHostAnimationGoesWhole: with no frame-edit support on the
// host, a patch would be an error response and a frozen image.
func TestBitmapWithoutHostAnimationGoesWhole(t *testing.T) {
	withClientCaps(t, &HostCapabilities{
		TerminalName:   "xterm-kitty",
		KittyGraphics:  true,
		KittyAnimation: false,
		CellWidth:      10,
		CellHeight:     20,
	})
	kp := newDamagePassthrough(t)

	first := makeBitmap(96, 64, 4, 6)
	if update, _ := emitAndCapture(kp, "win", 2, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, first); update != bitmapFull {
		t.Fatal("seed frame did not go whole")
	}

	second := append([]byte(nil), first...)
	paintRect(second, 96, 4, 5, 5, 4, 4, 7)

	update, out := emitAndCapture(kp, "win", 2, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, second)
	if update != bitmapFull {
		t.Fatalf("changed frame on a non-animating host: update=%v, want bitmapFull", update)
	}
	if len(out) != 0 {
		t.Fatalf("appended %d bytes to a host that cannot apply them: %q", len(out), out)
	}
	if kp.canPatchBitmap("win", 2) {
		t.Fatal("canPatchBitmap must refuse a host without animation")
	}
}

// TestBitmapGeometryChangeReseeds: a resized image shares its id with the old
// one, and patching new dimensions into the old canvas would land the pixels at
// the wrong offsets.
func TestBitmapGeometryChangeReseeds(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	wide := makeBitmap(96, 64, 4, 8)
	if update, _ := emitAndCapture(kp, "win", 4, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, wide); update != bitmapFull {
		t.Fatal("seed frame did not go whole")
	}

	tall := makeBitmap(64, 96, 4, 9)
	update, out := emitAndCapture(kp, "win", 4, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 64, 96, tall)
	if update != bitmapFull {
		t.Fatalf("resized frame: update=%v, want bitmapFull", update)
	}
	if len(out) != 0 {
		t.Fatalf("resized frame appended %d bytes", len(out))
	}

	// Reseeded means the new geometry is now the baseline.
	if update, _ := emitAndCapture(kp, "win", 4, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 64, 96, append([]byte(nil), tall...)); update != bitmapUnchanged {
		t.Fatalf("frame after resize: update=%v, want bitmapUnchanged", update)
	}
}

// TestDamageRectsCoverEveryChangedPixel: a pixel outside every rectangle is a
// pixel the host never repaints, which is a stale patch of screen that stays
// wrong until something else forces a whole frame.
func TestDamageRectsCoverEveryChangedPixel(t *testing.T) {
	const (
		width  = 256
		height = 128
		bpp    = 4
		// Few enough scattered pixels that the tiles they damage stay well
		// under maxDamageShare, so rectangles are what comes back.
		changes = 16
	)
	prev := makeBitmap(width, height, bpp, 10)
	cur := append([]byte(nil), prev...)

	rng := rand.New(rand.NewPCG(0x9e3779b9, 0x243f6a88))
	for range changes {
		x := rng.IntN(width)
		y := rng.IntN(height)
		off := (y*width + x) * bpp
		for k := range bpp {
			cur[off+k] ^= 0xA5
		}
	}

	rects := damageRects(prev, cur, width, height, bpp)
	if len(rects) == 0 {
		t.Fatal("scattered damage produced no rectangles")
	}
	stride := width * bpp
	for i := range prev {
		if prev[i] == cur[i] {
			continue
		}
		x, y := (i%stride)/bpp, i/stride
		if rectContaining(rects, x, y) == "outside every damage rect" {
			t.Fatalf("changed pixel (%d,%d) is covered by no rectangle", x, y)
		}
	}
}

// TestDamageRectsNilWhenWholeBitmapChanges: past maxDamageShare a patch costs
// what the bitmap costs, so the caller is told to send the bitmap.
func TestDamageRectsNilWhenWholeBitmapChanges(t *testing.T) {
	const (
		width  = 100
		height = 50
		bpp    = 4
	)
	prev := makeBitmap(width, height, bpp, 11)
	cur := make([]byte, len(prev))
	for i := range cur {
		cur[i] = prev[i] ^ 0xFF
	}

	if rects := damageRects(prev, cur, width, height, bpp); rects != nil {
		t.Fatalf("a bitmap that changed everywhere produced %d rectangles, want nil", len(rects))
	}
}

// TestRewriteKittyImageIDReplacesOnlyImageID: the payload can be megabytes and
// is never re-encoded, so the rewrite has to be a byte-level edit of one
// parameter and nothing else.
func TestRewriteKittyImageIDReplacesOnlyImageID(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			"frame edit with payload",
			"\x1b_Ga=f,i=7,r=1,X=1,f=32,s=4,v=4,x=0,y=0,q=2;AAECAwQFBgc=\x1b\\",
			"\x1b_Ga=f,i=99,r=1,X=1,f=32,s=4,v=4,x=0,y=0,q=2;AAECAwQFBgc=\x1b\\",
		},
		{
			"no payload at all",
			"\x1b_Ga=a,i=7,s=3,q=2\x1b\\",
			"\x1b_Ga=a,i=99,s=3,q=2\x1b\\",
		},
		{
			// I= is the image NUMBER and addresses a different thing entirely;
			// rewriting it would retarget the command.
			"image number left alone",
			"\x1b_Ga=f,I=7,i=7,q=2;QUJD\x1b\\",
			"\x1b_Ga=f,I=7,i=99,q=2;QUJD\x1b\\",
		},
		{
			"payload that looks like a parameter",
			"\x1b_Ga=f,i=7,q=2;i=7,i=7\x1b\\",
			"\x1b_Ga=f,i=99,q=2;i=7,i=7\x1b\\",
		},
		{
			"i comes last",
			"\x1b_Ga=f,q=2,i=7\x1b\\",
			"\x1b_Ga=f,q=2,i=99\x1b\\",
		},
		{
			"not an APC graphics sequence",
			"\x1b[31mhello",
			"\x1b[31mhello",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rewriteKittyImageID([]byte(tc.in), 99)
			if string(got) != tc.want {
				t.Fatalf("rewrite gave %q, want %q", got, tc.want)
			}
		})
	}
}

// TestForgetBitmapsAfterDeleteForcesFullFrame: a delete means the host may no
// longer hold the image, and a patch against an image that is gone paints
// nothing at all.
func TestForgetBitmapsAfterDeleteForcesFullFrame(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	const guestID = uint32(11)
	kp.imageIDMap["win"] = map[uint32]uint32{guestID: 5}

	bitmap := makeBitmap(96, 64, 4, 12)
	if update, _ := emitAndCapture(kp, "win", 5, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, bitmap); update != bitmapFull {
		t.Fatal("seed frame did not go whole")
	}

	kp.forwardDelete(&vt.KittyCommand{
		Action:  vt.KittyActionDelete,
		Delete:  vt.KittyDeleteByID,
		ImageID: guestID,
	}, "win")

	if entry := kp.bitmapCacheFor("win", 5); entry != nil {
		t.Fatal("cached bitmap survived a delete")
	}

	changed := append([]byte(nil), bitmap...)
	paintRect(changed, 96, 4, 2, 2, 4, 4, 13)
	update, out := emitAndCapture(kp, "win", 5, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, 96, 64, changed)
	if update != bitmapFull {
		t.Fatalf("frame after a delete: update=%v, want bitmapFull", update)
	}
	if len(out) != 0 {
		t.Fatalf("patched against a deleted image (%d bytes)", len(out))
	}
}

// TestBitmapPacingDropsOnlyReusedFrames: pacing against a slow host may only
// drop a frame that has something behind it. Dropping a first frame leaves the
// pane blank with nothing to redraw it.
func TestBitmapPacingDropsOnlyReusedFrames(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	const (
		width  = 32
		height = 16
	)
	path := filepath.Join(t.TempDir(), "frame.rgba")
	writeFrame := func(seed int) {
		if err := os.WriteFile(path, makeBitmap(width, height, 4, seed), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	send := func(guestID uint32) {
		kp.forwardFileTransmitInline(&vt.KittyCommand{
			Action:  vt.KittyActionTransmit,
			ImageID: guestID,
			Format:  vt.KittyFormatRGBA,
			Medium:  vt.KittyMediumFile,
			Width:   width,
			Height:  height,
			Quiet:   2,
		}, path, "win", false, 0, 0, 40, 20, 1, 1, 0, 0, 0, true)
	}

	// A slow host is simulated by setting the pacing deadline directly rather
	// than by trying to make a real write take too long. The window is set
	// afresh before each send so no amount of scheduling delay between the
	// assertions can let it lapse mid-test.
	holdHost := func() {
		kp.pacedUntilNanos.Store(time.Now().Add(time.Minute).UnixNano())
		if !kp.hostBacklogged() {
			t.Fatal("host should count as backlogged while its pacing hold stands")
		}
	}

	holdHost()
	writeFrame(1)
	send(21)
	if len(kp.pendingOutput) == 0 {
		t.Fatal("first frame of a stream was dropped: the pane has nothing to show")
	}

	afterFirst := len(kp.pendingOutput)
	holdHost()
	writeFrame(2)
	send(21)
	if len(kp.pendingOutput) != afterFirst {
		t.Fatalf("reused frame was sent while the host is backlogged (%d bytes)",
			len(kp.pendingOutput)-afterFirst)
	}

	holdHost()
	writeFrame(3)
	send(22)
	if len(kp.pendingOutput) == afterFirst {
		t.Fatal("first frame of a second stream was dropped")
	}

	// With the host draining again the stream resumes.
	kp.pacedUntilNanos.Store(0)
	afterSecond := len(kp.pendingOutput)
	writeFrame(4)
	send(21)
	if len(kp.pendingOutput) == afterSecond {
		t.Fatal("no frame sent once the host caught up")
	}
}

// The bitmap cache is keyed by host id, and an image transmitted under kitty's
// auto-assign sentinel (i=0) is given a fresh host id every time so that two of
// them coexist in the scrollback. Nothing can ever be compared against a frame
// stored under an id that will not come round again, so storing it is pure
// cost, paid for the life of the process.
//
// chafa animating a gif is the case that found it: a frame per transmit, all
// under i=0, and two minutes of it retained 2.8GB of bitmaps nothing would ever
// read.
func TestAnUnpatchableImageRemembersNoBitmap(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	const w, h = 40, 30
	for i := range 20 {
		raw := makeBitmap(w, h, 4, i)
		// A fresh host id each time, which is what i=0 gets.
		update := kp.emitBitmap("win", uint32(i+1), vt.KittyFormatRGBA,
			vt.KittyCompressionNone, w, h, raw, false)
		if update != bitmapFull {
			t.Fatalf("frame %d answered %v, want the whole bitmap: an image with no "+
				"previous frame under its id cannot be patched", i, update)
		}
	}

	held := 0
	for _, byHost := range kp.lastBitmap {
		for _, entry := range byHost {
			held += cap(entry.data)
		}
	}
	if held != 0 {
		t.Errorf("20 unpatchable frames left %d bytes of bitmap cached; every one of "+
			"them is keyed by an id no later frame will use, so none can ever be read", held)
	}
}

// The counterpart: an image the guest named keeps its cache, because the next
// frame arrives under the same host id and is compared against this one.
func TestANamedImageStillRemembersItsBitmap(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	const w, h = 40, 30
	raw := makeBitmap(w, h, 4, 1)
	if update := kp.emitBitmap("win", 7, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, w, h, raw, true); update != bitmapFull {
		t.Fatalf("the first frame answered %v, want the whole bitmap", update)
	}
	if kp.bitmapCacheFor("win", 7) == nil {
		t.Fatal("a named image kept no bitmap, so its next frame cannot be a patch")
	}
	if update := kp.emitBitmap("win", 7, vt.KittyFormatRGBA,
		vt.KittyCompressionNone, w, h, raw, true); update != bitmapUnchanged {
		t.Errorf("an identical second frame answered %v, want it recognised as unchanged", update)
	}
}

// A guest can hand over frames faster than the render loop drains them, and
// before this the queue simply grew: chafa on a gif reached 7GB of bitmaps
// waiting for a host that was minutes behind.
func TestTheGraphicsQueueStopsGrowing(t *testing.T) {
	withAnimatingHost(t)
	kp := newDamagePassthrough(t)

	kp.pendingOutput = make([]byte, maxPendingGraphicsBytes+1)
	if !kp.pendingGraphicsFull() {
		t.Fatal("a queue over the budget does not report itself full")
	}

	// An empty queue takes an image of any size: the test is made before the
	// append, never against it, so a single large image is never refused.
	kp.pendingOutput = nil
	if kp.pendingGraphicsFull() {
		t.Error("an empty queue reports itself full, which would refuse every image")
	}
}

// A transmit-only upload passes through as the guest wrote it, and that path
// had no budget: two panes on another machine streaming images this way took
// a client past 7GB. While the queue is full a new upload is dropped whole,
// its chunks with it, and an upload already passing through is not cut.
func TestATransmitOnlyUploadWaitsOutAFullQueue(t *testing.T) {
	h := newSyncHoldHarness(t)
	a := h.pane("a", 0)
	full := func() int {
		h.kp.pendingOutput = make([]byte, maxPendingGraphicsBytes+1)
		return len(h.kp.pendingOutput)
	}

	// A PNG has no size in its keys, so it passes through as written. A raw
	// frame is compared with the last one first (absorbDirectFrame).
	const pngFirst = "\x1b_Ga=t,f=100,i=78,m=1,q=2;AAAAAAAA\x1b\\"
	const pngLast = "\x1b_Gm=0,q=2;AAAAAAAA\x1b\\"
	for _, upload := range []struct{ name, first, last string }{
		{"a PNG", pngFirst, pngLast},
		{"a raw frame", arenaFirst, arenaLast},
	} {
		queued := full()
		a.write(upload.first + upload.last)
		if grown := len(h.kp.pendingOutput) - queued; grown != 0 {
			t.Fatalf("%s behind a full queue added %d bytes to it: %q", upload.name, grown, h.kp.pendingOutput[queued:])
		}

		// The dropped upload's last chunk ended the drop, so the same upload,
		// with room for it, reaches the host whole. For the raw frame that
		// also says the dropped frame was not kept as the one the host holds:
		// kept, the second would count as unchanged and send nothing.
		h.kp.pendingOutput = nil
		a.write(upload.first + upload.last)
		if got := hostActions(h.tick()); got != "t" {
			t.Fatalf("%s sent again after the drop reached the host as %q, want its transmit", upload.name, got)
		}
	}

	// The queue fills between two chunks of one upload: the rest of it still
	// goes, or the host would finish a different image with the next chunk.
	a.write(pngFirst)
	queued := len(h.kp.pendingOutput)
	if queued == 0 {
		t.Fatal("the first chunk of an upload queued nothing")
	}
	h.kp.pendingOutput = append(h.kp.pendingOutput, make([]byte, maxPendingGraphicsBytes+1)...)
	queued = len(h.kp.pendingOutput)
	a.write(pngLast)
	if len(h.kp.pendingOutput) == queued {
		t.Fatal("the last chunk of an upload already passing through was dropped")
	}
}

// A reuse buffer that is never given back pins its own peak for the life of the
// process. One burst of graphics left 107MB of scratch resident with nothing on
// screen.
func TestAnOversizedScratchBufferIsGivenBack(t *testing.T) {
	small := make([]byte, 0, scratchRetentionBytes/2)
	small = append(small, 1, 2, 3)
	if got := releaseScratch(small); cap(got) != cap(small) || len(got) != 0 {
		t.Errorf("an ordinary buffer was not kept for reuse: cap %d, len %d", cap(got), len(got))
	}

	big := make([]byte, 0, scratchRetentionBytes*2)
	if got := releaseScratch(big); got != nil {
		t.Errorf("an outsized buffer kept %d bytes rather than giving them back", cap(got))
	}
}
