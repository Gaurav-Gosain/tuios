package phone

import (
	"runtime"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	headerPad   = 8
	readingPad  = 2
	railWidth   = 44
	markSpacing = 10
)

type readingState struct {
	compact, focus   bool
	distance, height float32
}

func (r *readingState) tap(ev ui.InputEvent) {
	if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled {
		r.compact, r.distance = false, 0
	}
}

func (t *talk) scroll(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll && ev.DY != 0 {
		t.rail.current, t.rail.previous = "", ""
		r := &t.reading
		if r.distance*ev.DY < 0 {
			r.distance = 0
		}
		r.distance += ev.DY
	}
	return false // Leave the pan and its momentum to the list.
}

// Leave room for the viewport to grow without clamping the list to
// its end, even when the expanded composer holds multiple lines.
func (r *readingState) update(end bool) {
	switch {
	case r.compact && (end || r.distance >= 16):
		r.compact, r.distance = false, 0
	case !r.compact && !end && -r.distance >= max(32, r.height-48):
		r.compact, r.distance = true, 0
	}
}

func (a *App) readingBar(c *ui.Context, s *Style, t *talk) {
	r := t.r
	ui.Row(c.Key("reading")).Margin(6, 12, 6, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		hint := "Message " + r.Title
		text, fg := hint, s.Text3
		if draft := strings.TrimSpace(*a.draft("thread-" + r.key())); draft != "" {
			text, fg = draft, s.Text
		}
		b := ui.ButtonBase(c.Key("expand")).Row().Grow(1).Basis(0).Height(48).Radius(24).Background(s.Well).PaddingX(16).Gap(8).AlignItems(ui.Center).Label(hint).Children(func() {
			if n := len(a.mediaFor(r).images); n > 0 {
				Icon(c, "image", 18, s.Text2)
				s.Txt(c, itoa(n), fontNav, s.Text2)
			}
			s.Txt(c, text, fontNav, fg).SingleLine().Ellipsis("…").Grow(1).Basis(0)
		})
		a.latestButton(c, s, t, t.conv.Blocks())
		if b.Clicked() {
			t.reading = readingState{focus: true}
		}
	})
}

// The rows index only loaded messages. Keys survive a prepend, including
// one that finishes between a pointer move and its release.
type messageRail struct {
	rows                       []int
	byKey                      map[string]int
	current, preview, previous string
	drag, fine, older          bool
	x, y, fineY, height        float32
	fineAt                     string
}

func (r *messageRail) index(blocks []appui.Block) {
	if r.rows != nil {
		return
	}
	r.rows = []int{}
	r.byKey = make(map[string]int)
	for i := range blocks {
		if blocks[i].Kind == appui.BlockPrompt || blocks[i].Kind == appui.BlockImage {
			r.byKey[blocks[i].Key] = len(r.rows)
			r.rows = append(r.rows, i)
		}
	}
}

func (r *messageRail) find(key string) int {
	if i, ok := r.byKey[key]; ok {
		return i
	}
	return -1
}

func (t *talk) messageIndex() int {
	r := &t.rail
	if i := r.find(r.current); i >= 0 {
		return i
	}
	if t.list.AtEnd() {
		return len(r.rows) - 1
	}
	first, _ := t.list.Visible()
	i, _ := slices.BinarySearch(r.rows, first+1)
	return i - 1
}

func (t *talk) goMessage(blocks []appui.Block, i int) {
	if i < 0 || i >= len(t.rail.rows) {
		return
	}
	row := t.rail.rows[i]
	t.rail.current = blocks[row].Key
	t.list.ScrollTo(row, ui.Start)
}

func messageStart(b *appui.Block) string {
	if b.Kind == appui.BlockImage {
		return "Image"
	}
	text := strings.TrimSpace(b.Entry.Text)
	for i := range text {
		if i >= 160 {
			text = text[:i] + "…"
			break
		}
	}
	return strings.Join(strings.Fields(text), " ")
}

// Keep the full touch target clear of the Android back gesture.
func backInset() float32 {
	if runtime.GOOS == "android" {
		return 24
	}
	return 0
}

// If Previous needs another page, wait for its target before moving.
func (t *talk) messageActions(c *ui.Context, blocks []appui.Block, top, h float32) {
	r := &t.rail
	n := len(r.rows)
	jump := func(i int) {
		t.goMessage(blocks, i)
		c.Announce(messageStart(&blocks[r.rows[i]]))
	}
	if r.previous != "" && !r.older {
		if i := r.find(r.previous); i > 0 {
			r.previous = ""
			jump(i - 1)
		} else if t.conv.Older() != "" {
			r.older = true
			c.Invalidate()
		} else {
			r.previous = ""
		}
	}
	// IgnoreInput leaves the actions available to assistive technology.
	// The pointer goes through both buttons to the strip beneath them.
	for i, label := range []string{"Previous message of mine", "Next message of mine"} {
		b := ui.ButtonBase(c.Key(label)).Absolute().Right(backInset()).Top(top+float32(i)*h/2).Size(railWidth, h/2).Label(label).IgnoreInput(true)
		if !b.Clicked() {
			continue
		}
		target := t.messageIndex() + 2*i - 1
		switch {
		case target < 0 && t.conv.Older() != "":
			r.previous, r.older = blocks[r.rows[0]].Key, true
			c.Invalidate()
		case target >= 0 && target < n:
			r.previous = ""
			jump(target)
		}
	}
}

func (t *talk) messageMarks(c *ui.Context, s *Style, blocks []appui.Block, stage ui.Rect) {
	r := &t.rail
	n := len(r.rows)
	if n == 0 || stage.H < 56 {
		return
	}
	right := backInset()
	// A page can arrive while the finger is still down. Keep the same
	// coordinate system for the entire press.
	if !r.drag {
		r.height = max(88, float32(n)*20)
	}
	h := min(stage.H-12, r.height)
	top := (stage.H - h) / 2
	t.messageActions(c, blocks, top, h)
	if n < 3 {
		return
	}
	track := ui.Box(c.Key("marks")).Absolute().Right(right).Top(top).Size(railWidth, h).AccessHidden(true)
	t.dragMessage(c, track, blocks, h)
	active := t.messageIndex()
	if i := r.find(r.preview); r.drag && i >= 0 {
		active = i
		label := "Message " + itoa(i+1) + " of " + itoa(n)
		if t.conv.Older() != "" {
			label += " loaded"
			if t.busy && i == 0 {
				label += " · Loading more"
			}
		}
		w := max(1, min(280, stage.W-right-railWidth-12))
		y := max(6, min(stage.H-112, top+r.y-50))
		ui.Column(c.Key("preview")).Absolute().Top(y).Right(right+railWidth).Width(w).Padding(12, 16).Gap(4).
			Background(s.Raised).Radius(18).Border(1, s.Line2).Shadow(0, 8, 24, -8, ui.RGBA(0, 0, 0, shadowAlpha(s))).IgnoreInput(true).Children(func() {
			s.Txt(c, label, fontSmall, s.Accent).SingleLine().Ellipsis("…").FontFeatures("tnum")
			s.Txt(c, messageStart(&blocks[r.rows[i]]), fontNav, s.Text).Wrap().MaxLines(3).Ellipsis("…")
		})
	}
	track.Draw(func(p *ui.Painter, box ui.Rect) {
		count := min(n, int(h/markSpacing))
		for j := range count {
			w, thick, fg := float32(7), float32(2), s.Text3
			if active >= 0 && active*count/n == j {
				w, thick, fg = 13, 4, s.Accent
			}
			y := box.Y + (float32(j)+.5)*box.H/float32(count)
			p.Fill(ui.Rect{X: box.X + box.W - 4 - w, Y: y - thick/2, W: w, H: thick}, fg, thick/2)
		}
	})
}

func (t *talk) dragMessage(c *ui.Context, track ui.Element, blocks []appui.Block, h float32) {
	r := &t.rail
	n := len(r.rows)
	x, y, _ := track.PointerPosition()
	_, _, released := track.DragEnded()
	if released || track.Clicked() {
		t.goMessage(blocks, r.find(r.preview))
	}
	if button, pressed := track.PressedButton(); released || !pressed || button != 0 {
		r.drag, r.preview = false, ""
	} else if !r.drag || x != r.x || y != r.y {
		if !r.drag {
			r.fine = false
			r.previous = ""
		}
		r.drag, r.x, r.y = true, x, y
		pick := max(0, min(n-1, int(r.y/h*float32(n))))
		// Pull left for fine selection when there are more messages than
		// the finger can resolve along the track.
		if x < 0 && n > int(h/markSpacing) {
			if !r.fine {
				r.fine, r.fineY, r.fineAt = true, r.y, r.preview
			}
			pick = max(0, min(n-1, r.find(r.fineAt)+int((r.y-r.fineY)/8)))
		} else {
			r.fine = false
		}
		r.preview = blocks[r.rows[pick]].Key
		if pick == 0 && t.conv.Older() != "" && !r.older {
			r.older = true
			c.Invalidate()
		}
	}
}
