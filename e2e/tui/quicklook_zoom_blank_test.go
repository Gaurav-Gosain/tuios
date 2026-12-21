package tuie2e

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestQuickLookZoomKeepsThePicture opens a picture larger than the first read
// and zooms it in steps with the wheel, pans it, fits it and zooms with the
// keys. A deep zoom asks for a sharper read, which replaces the picture under
// the view. Every frame the host draws must still show a picture: the old one
// stays placed until the sharper one is on the host.
//
// The test replays the host bytes and counts the placed pictures at the end
// of each synchronized update after the first wheel step.
//
// NEGATIVE CONTROL: with quickLookKeepShown returning the new key unchanged,
// the frames between the sharper read and its upload show no picture, and
// the test fails at "a frame after the zoom showed no picture".
func TestQuickLookZoomKeepsThePicture(t *testing.T) {
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, nil, out)
	if err := os.WriteFile(filepath.Join(dir, "zbig.png"), gradientPNG(t, 2400, 1600), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list zbig.png", []string{"zbig.png"}, nil)
	quickLookFocusRail(t, term, "zbig.png")
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show zbig.png", []string{"zbig.png ", "2400 x 1600"}, nil)
	fit := quickLookOnHost(t, term, out, 0, "", "zbig.png", func(p shot.Image) bool { return p.Cols > 16 })
	waitBufferQuiet(t, out, 300*time.Millisecond)
	saveCockpitFrames(t, term, "quick-look-zoom-blank-fit", fit)

	cx, cy := fit.Col+fit.Cols/2, fit.Row+fit.Rows/2
	mark := len(out.String())
	wheelAt(t, term, cx, cy, tuitest.MouseWheelUp, 1)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookZoomLabel.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the wheel over zbig.png did not zoom it: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitFor(func(tuitest.Screen) bool {
		s := out.String()
		w, _ := pictureSize([]byte(s), lastQuickLookCrop(s[mark:]).id)
		return w > 1400
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the zoom never placed the sharper read of zbig.png: %v", err)
	}
	waitBufferQuiet(t, out, 300*time.Millisecond)
	for _, n := range []int{1, 1, 2, 3} {
		wheelAt(t, term, cx, cy, tuitest.MouseWheelUp, n)
		waitBufferQuiet(t, out, 300*time.Millisecond)
	}
	mouseDrag(t, term, cx, cy, cx-6, cy-3, tuitest.MouseLeft, 0)
	waitBufferQuiet(t, out, 300*time.Millisecond)
	sendKeys(t, term, "0")
	waitBufferQuiet(t, out, 300*time.Millisecond)
	sendKeys(t, term, "+")
	waitBufferQuiet(t, out, 300*time.Millisecond)
	sendKeys(t, term, "-")
	waitBufferQuiet(t, out, 300*time.Millisecond)
	s := []byte(out.String())
	frames := placedEachFrame(s, mark)
	if len(frames) == 0 {
		t.Fatal("ASSERTION: the zoom drew no frame on the host")
	}
	for i, f := range frames {
		if f.placed == 0 {
			saveCockpitFrames(t, term, "quick-look-zoom-blank-gap", hostPictures(t, s[:f.end])...)
			t.Fatalf("ASSERTION: a frame after the zoom showed no picture: frame %d of %d, at byte %d", i+1, len(frames), f.end)
		}
	}
	saveCockpitFrames(t, term, "quick-look-zoom-blank-zoomed", hostPictures(t, s)...)
}

type hostFrame struct{ end, placed int }

func placedEachFrame(stream []byte, from int) []hostFrame {
	const syncEnd = "\x1b[?2026l"
	live := map[gfxKey]bool{}
	held := map[uint32]bool{}
	arriving := map[uint32]bool{}
	var sending uint32
	count := func() int {
		n := 0
		for k := range live {
			if held[k.img] && !arriving[k.img] {
				n++
			}
		}
		return n
	}
	var out []hostFrame
	matches := placedAPC.FindAllSubmatchIndex(stream, -1)
	next := 0
	for pos := 0; ; {
		i := bytes.Index(stream[pos:], []byte(syncEnd))
		if i < 0 {
			break
		}
		end := pos + i + len(syncEnd)
		for ; next < len(matches) && matches[next][1] <= end; next++ {
			m := matches[next]
			whole := stream[m[0]:m[1]]
			if bytes.Equal(whole, []byte("\x1b[2J")) {
				clear(live)
				clear(held)
				continue
			}
			p := kittyParams(string(stream[m[6]:m[7]]))
			id := atoiU32(p["i"])
			switch p["a"] {
			case "t", "T":
				sending = id
				held[id] = true
				arriving[id] = p["m"] == "1"
				if p["a"] == "T" {
					live[gfxKey{id, atoiU32(p["p"])}] = true
				}
			case "":
				arriving[sending] = p["m"] == "1"
			case "p":
				if held[id] {
					live[gfxKey{id, atoiU32(p["p"])}] = true
				}
			case "d":
				del(live, p, id)
				if p["d"] == "I" {
					delete(held, id)
				}
			}
		}
		if end > from {
			out = append(out, hostFrame{end: end, placed: count()})
		}
		pos = end
	}
	return out
}
