package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"tuios.dev/ui/kit"
)

// TestQuickLookKeepsThePictureThroughASharpRead zooms a picture, lets the
// sharper read replace it, and draws before the new picture's pixels are
// ready. The placement must keep the old key, which is on the host, so the
// view never shows nothing.
//
// NEGATIVE CONTROL: with quickLookKeepShown returning the new key unchanged,
// the test fails at "the view placed a key with no pixels".
func TestQuickLookKeepsThePictureThroughASharpRead(t *testing.T) {
	m := &OS{}
	ql := &m.quickLook
	target := quickLookTarget{path: "/tmp/big.png", name: "big.png"}
	small := &composer.Image{Width: 1120, Height: 746, Sum: [32]byte{1}}
	ql.open, ql.target = true, target
	ql.res = &quickLookResult{target: target, kind: "image", img: small, width: 2400, height: 1600}
	p := m.replyPreviewer()
	old := pixelsKey(small, 76, 27)
	p.hostID[old] = replyPreviewIDBase

	got := m.quickLookKeepShown(ql.res, quickLookPic{ok: true, key: old, cols: 76, rows: 27})
	if got.key != old {
		t.Fatalf("a ready key was replaced: got %+v", got.key)
	}

	ql.zoom.Scale = 2
	g := quickLookZoomGeom{kit.ZoomBox{Cols: 100, Rows: 30, CellW: 8, CellH: 16, PicW: 2400, PicH: 1600, Fit: 0.25}}
	if m.quickLookSharpRead(g) == nil {
		t.Fatal("a zoom past the picture's pixels asked for no sharper read")
	}
	sharp := &composer.Image{Width: 2400, Height: 1600, Sum: [32]byte{2}}
	m.applyQuickLookSharp(quickLookSharpMsg{target: target, seq: ql.zoom.sharpSeq, img: sharp})
	if ql.res.img != sharp {
		t.Fatal("the sharper read did not replace the picture")
	}

	fresh := pixelsKey(sharp, 76, 27)
	got = m.quickLookKeepShown(ql.res, quickLookPic{ok: true, key: fresh, cols: 76, rows: 27})
	if !p.ready(got.key) {
		t.Fatalf("ASSERTION: the view placed a key with no pixels: %+v, so the host shows nothing", got.key)
	}

	p.pics[fresh] = &previewPicture{png: []byte{1}}
	got = m.quickLookKeepShown(ql.res, quickLookPic{ok: true, key: fresh, cols: 76, rows: 27})
	if got.key != fresh {
		t.Fatalf("ASSERTION: the old key stayed after the new one was ready: %+v", got.key)
	}

	other := quickLookTarget{path: "/tmp/next.png", name: "next.png"}
	next := &quickLookResult{target: other, kind: "image", img: &composer.Image{Width: 10, Height: 10, Sum: [32]byte{3}}}
	k := pixelsKey(next.img, 4, 4)
	if got := m.quickLookKeepShown(next, quickLookPic{ok: true, key: k}); got.key != k {
		t.Fatalf("ASSERTION: another file showed the last picture: %+v", got.key)
	}
}
