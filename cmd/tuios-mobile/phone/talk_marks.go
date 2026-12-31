package phone

import (
	"runtime"
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	marksWidth  = 44
	markSpacing = 12
	marksLeast  = 3
)

type messageMarks struct {
	keys              []string
	rows              []int
	current, previous string
	older             bool
}

type markDrag struct {
	on   bool
	pick string
	y    float32
}

func (t *talk) indexMarks(list []turn) {
	clear(t.marks.keys)
	t.marks.keys, t.marks.rows = t.marks.keys[:0], t.marks.rows[:0]
	for i, x := range list {
		if x.kind != rowPrompt && x.kind != rowPicture {
			continue
		}
		at := t.at[x.key]
		if at == nil || at.entry.Role != transcriptview.RoleUser || i > 0 && t.sameMessage(list[i-1], x) {
			continue
		}
		t.marks.keys = append(t.marks.keys, x.key)
		t.marks.rows = append(t.marks.rows, i)
	}
}

func (t *talk) sameMessage(x, y turn) bool {
	if x.kind != rowPicture && (x.kind != rowPrompt || y.kind != rowPicture) {
		return false
	}
	p, q := t.at[x.key], t.at[y.key]
	return p != nil && q != nil && p.entry.Role == q.entry.Role && p.entry.At > 0 && p.entry.At == q.entry.At
}

func (t *talk) messageAt() int {
	m := &t.marks
	if m.current != "" {
		if i := slices.Index(m.keys, m.current); i >= 0 {
			return i
		}
	}
	if t.list.AtEnd() {
		return len(m.rows) - 1
	}
	first, _ := t.list.Visible()
	i, _ := slices.BinarySearch(m.rows, first+1)
	return i - 1
}

func (t *talk) messageFrom(by int) int {
	at := t.messageAt()
	if first, _ := t.list.Visible(); by < 0 && at >= 0 && t.marks.rows[at] < first {
		return at
	}
	return at + by
}

func (t *talk) goMessage(i int) {
	if i < 0 || i >= len(t.marks.rows) {
		return
	}
	t.marks.current = t.marks.keys[i]
	t.list.ScrollTo(t.marks.rows[i], s.Start)
}

func (t *talk) messageWords(key string) string {
	at := t.at[key]
	if at == nil {
		return ""
	}
	if at.entry.Image != nil {
		return "Picture"
	}
	return oneLine(transcriptview.PersonText(at.entry.Text), 160)
}

func backInset() float32 {
	if runtime.GOOS == "android" {
		return 24
	}
	return 0
}

// The native thumb brightens the same two points while a finger scrolls.
// Keep its position visible when the system fades the indicator.
func (t *talk) scrollThumb(sc *ui.ScrollState) {
	bar := ui.ScrollbarStyle{ThumbWidth: 2, TrackWidth: 6}
	t.list.ScrollbarStyle(bar)
	indicator := ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Width(bar.TrackWidth), s.Top(talkTopGap), s.Bottom(talkBottomGap), s.ZIndex(1)).IgnoreInput(true)
	bar.Thumb = tone.Text3.Alpha(.48)
	indicator.Draw(func(p *ui.Painter, box ui.Rect) {
		p.ScrollbarThumb(ui.Scrollbar{Box: box, View: box.H, Content: box.H + sc.MaxY(), Offset: sc.Y(), Style: bar}, ui.ScrollbarState{})
	})
	ui.Watch(func() [2]float32 { return [2]float32{sc.Y(), sc.MaxY()} }, func(_, _ [2]float32) { indicator.Repaint() })
}

func (a *App) messageMarks(t *talk, turns *ui.Memo[[]turn], sc *ui.ScrollState) {
	c := ui.Current()
	t.scrollThumb(sc)
	count := ui.NewMemo(func() int {
		turns.Get()
		return len(t.marks.rows)
	})
	drag := ui.NewSignal(markDrag{})
	jump := func(i int) {
		t.goMessage(i)
		if i >= 0 && i < len(t.marks.keys) {
			c.Announce(t.messageWords(t.marks.keys[i]))
		}
	}
	step := func(by int) {
		m := &t.marks
		to := ui.Untrack(func() int { return t.messageFrom(by) })
		if to < 0 && t.conv.Older() != "" && len(m.keys) > 0 {
			a.change(func() { m.previous, m.older = m.keys[0], true })
			return
		}
		m.previous = ""
		if to >= 0 && to < len(m.keys) {
			jump(to)
		}
	}
	ui.Watch(func() int {
		a.on()
		return t.round
	}, func(_, _ int) {
		m := &t.marks
		if m.previous == "" || m.older {
			return
		}
		at := slices.Index(m.keys, m.previous)
		m.previous = ""
		if at > 0 {
			jump(at - 1)
		}
	})
	ui.Show(func() bool { return count.Get() > 0 }, func() {
		box := column(s.Position(s.Absolute), s.Right(backInset()), s.Top(0), s.Bottom(0), s.Width(marksWidth), s.Justify(s.Center), s.ZIndex(1)).PassThrough(true)
		size := box.Size()
		height := func() float32 { return max(0, min(size.Get().Height-12, max(88, float32(count.Get())*20))) }
		box.Children(func() {
			ui.Box().Style(s.Width(marksWidth), s.Height(func() s.Length { return s.Px(height()) }), s.NoShrink(true)).PassThrough(func() bool { return count.Get() < marksLeast }).Children(func() {
				for _, side := range []int{-1, 1} {
					label, top := "Previous message of mine", float32(0)
					if side > 0 {
						label, top = "Next message of mine", 0.5
					}
					ui.ButtonBase().Label(label).OnClick(func() { step(side) }).IgnoreInput(true).
						Style(s.Position(s.Absolute), s.Left(0), s.Width(marksWidth), s.Height(s.Percent(50)), s.Top(s.Percent(top*100)))
				}
				ui.Show(func() bool { return count.Get() >= marksLeast }, func() { a.markTrack(t, drag, count, height, sc) })
			})
		})
		a.markPreview(t, drag, count, size)
	})
}

func markVisibility(sc *ui.ScrollState, drag *ui.Signal[markDrag]) (near, all *ui.Animated) {
	c := ui.Current()
	near, all = ui.NewAnimated(0, quick), ui.NewAnimated(0, quick)
	var hide func()
	stop := func() {
		if hide != nil {
			hide()
			hide = nil
		}
	}
	ui.OnCleanup(stop)
	type position struct {
		y, end float32
		held   bool
	}
	ui.Watch(func() position {
		return position{sc.Y(), sc.MaxY(), drag.Get().on}
	}, func(now, prev position) {
		if now.held {
			stop()
			near.Jump(1)
			all.Jump(1)
			return
		}
		if !prev.held && (prev.end == 0 || now.y == prev.y || now.end-now.y == prev.end-prev.y) {
			return
		}
		stop()
		if prev.held {
			all.Set(0)
		}
		near.Set(1)
		hide = c.After(time.Second, func() { near.Set(0) })
	})
	return near, all
}

func (a *App) markTrack(t *talk, drag *ui.Signal[markDrag], count *ui.Memo[int], height func() float32, sc *ui.ScrollState) {
	near, all := markVisibility(sc, drag)
	var fineY float32
	fineAt := -1
	pick := func(x, y float32) {
		n, h := len(t.marks.keys), ui.Untrack(height)
		if n == 0 || h <= 0 {
			return
		}
		i := max(0, min(n-1, int(y/h*float32(n))))
		if x < 0 && n > int(h/markSpacing) {
			if fineAt < 0 {
				fineY, fineAt = y, max(0, slices.Index(t.marks.keys, drag.Peek().pick))
			}
			i = max(0, min(n-1, fineAt+int((y-fineY)/8)))
		} else {
			fineAt = -1
		}
		drag.Set(markDrag{on: true, pick: t.marks.keys[i], y: y})
		if i == 0 && t.conv.Older() != "" && !t.marks.older {
			a.change(func() { t.marks.older = true })
		}
	}
	active := func() int {
		a.on()
		if d := drag.Get(); d.on {
			return slices.Index(t.marks.keys, d.pick)
		}
		if end := sc.MaxY(); end > 0 {
			n := count.Get()
			return max(0, min(n-1, int(sc.Y()/end*float32(n))))
		}
		return t.messageAt()
	}
	track := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(marksWidth), s.Height(s.Percent(100))).AccessHidden(true).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				fineAt = -1
				t.marks.previous = ""
				pick(ev.X, ev.Y)
			case ui.PointerMove:
				if drag.Peek().on {
					pick(ev.X, ev.Y)
				}
			case ui.PointerRelease:
				if d := drag.Peek(); d.on {
					drag.Set(markDrag{})
					t.goMessage(slices.Index(t.marks.keys, d.pick))
				}
			case ui.PointerCancel:
				drag.Set(markDrag{})
			}
		}).
		Draw(func(p *ui.Painter, box ui.Rect) {
			opacity := near.Get()
			if opacity == 0 {
				return
			}
			n, at := count.Get(), active()
			shown := min(n, int(box.H/markSpacing))
			dragging := drag.Get().on
			if shown == 0 {
				return
			}
			center := max(0, at*shown/n)
			from, to := max(0, center-2), min(shown, center+3)
			if all.Get() > 0 {
				from, to = 0, shown
			}
			for j := from; j < to; j++ {
				alpha := opacity
				if j < center-2 || j > center+2 {
					alpha = all.Get()
				}
				w, thick, fg := float32(6), float32(2), tone.Text3
				if dragging {
					w = 10
				}
				if at >= 0 && center == j {
					w, thick, fg = 12, 4, tone.Accent
					if dragging {
						w = 24
					}
				}
				y := box.Y + (float32(j)+.5)*box.H/float32(shown)
				p.Fill(ui.Rect{X: box.X + box.W - 8 - w, Y: y - thick/2, W: w, H: thick}, fg.Alpha(alpha), thick/2)
			}
		})
	type markState struct {
		count, index int
		near, all    float32
		dragging     bool
	}
	ui.Watch(func() markState {
		return markState{count.Get(), active(), near.Get(), all.Get(), drag.Get().on}
	}, func(_, _ markState) { track.Repaint() })
}

func (a *App) markPreview(t *talk, drag *ui.Signal[markDrag], count *ui.Memo[int], size ui.Reader[ui.Size]) {
	ui.Show(func() bool { return drag.Get().on }, func() {
		label := func() string {
			a.on()
			words := "Message " + itoa(slices.Index(t.marks.keys, drag.Get().pick)+1) + " of " + itoa(count.Get())
			if t.conv.Older() != "" {
				words += " loaded"
			}
			return words
		}
		preview := column(s.Position(s.Absolute), s.Right(backInset()+marksWidth), s.Width(func() s.Length {
			return s.Px(max(0, min(320, t.page().Width-backInset()-marksWidth-12)))
		}), s.Padding(12, 16), s.Gap(4), s.Radius(20), raisedStyle).IgnoreInput(true)
		bounds := preview.Size()
		preview.Style(s.Top(func() s.Length {
			h := size.Get().Height
			track := min(h-12, max(88, float32(count.Get())*20))
			card := bounds.Get().Height
			return s.Px(max(4, min(h-card-4, (h-track)/2+drag.Get().y-card/2)))
		})).Children(func() {
			line(label, font.Section, tone.Accent).Style(tabular)
			txt(func() string {
				a.on()
				return t.messageWords(drag.Get().pick)
			}, font.Line, tone.Text).Style(s.MaxLines(3))
		})
	})
}
