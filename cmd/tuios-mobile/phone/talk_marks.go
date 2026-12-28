package phone

import (
	"runtime"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	marksWidth  = 44
	markSpacing = 10
	marksLeast  = 3
)

// messageMarks are the marks at the side of a conversation, one for each
// message of the person: a finger on them goes from message to message.
type messageMarks struct {
	// keys are the messages of the person, and rows their places in the list.
	keys []string
	rows []int
	// current is the message that the person went to last, previous the one
	// whose neighbor above is still to load.
	current, previous string
	older             bool
}

// markDrag is a finger on the marks.
type markDrag struct {
	on   bool
	pick string
	y    float32
}

func (t *talk) indexMarks(list []turn) {
	clear(t.marks.keys)
	t.marks.keys, t.marks.rows = t.marks.keys[:0], t.marks.rows[:0]
	for i, x := range list {
		if x.kind != rowPrompt && x.kind != rowPicture || i > 0 && t.sameMessage(list[i-1], x) {
			continue
		}
		t.marks.keys = append(t.marks.keys, x.key)
		t.marks.rows = append(t.marks.rows, i)
	}
}

// sameMessage reports whether the rows are parts of one message, such as a
// picture and the words that went with it.
func (t *talk) sameMessage(x, y turn) bool {
	if x.kind != rowPicture && (x.kind != rowPrompt || y.kind != rowPicture) {
		return false
	}
	p, q := t.at[x.key], t.at[y.key]
	return p != nil && q != nil && p.entry.At > 0 && p.entry.At == q.entry.At
}

// messageAt is the message of the person that the list shows.
func (t *talk) messageAt() int {
	m := &t.marks
	if i := slices.Index(m.keys, m.current); i >= 0 {
		return i
	}
	if t.list.AtEnd() {
		return len(m.rows) - 1
	}
	first, _ := t.list.Visible()
	i, _ := slices.BinarySearch(m.rows, first+1)
	return i - 1
}

// messageFrom is the next message of the person, or the one before. A message
// that is above the page is the one before.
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

func (a *App) messageMarks(t *talk, turns *ui.Memo[[]turn]) {
	c := ui.Current()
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
		box := column(s.Position(s.Absolute), s.Right(backInset()), s.Top(0), s.Bottom(0), s.Width(marksWidth), s.Justify(s.Center)).PassThrough(true)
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
				ui.Show(func() bool { return count.Get() >= marksLeast }, func() { a.markTrack(t, drag, count, height) })
			})
		})
		a.markPreview(t, drag, count, size)
	})
}

// markTrack draws the marks and follows the finger on them.
func (a *App) markTrack(t *talk, drag *ui.Signal[markDrag], count *ui.Memo[int], height func() float32) {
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
		return t.messageAt()
	}
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(marksWidth), s.Height(s.Percent(100))).AccessHidden(true).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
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
			n, at := count.Get(), active()
			shown := min(n, int(box.H/markSpacing))
			for j := range shown {
				w, thick, fg := float32(7), float32(2), tone.Text3
				if at >= 0 && at*shown/n == j {
					w, thick, fg = 13, 4, tone.Accent
				}
				y := box.Y + (float32(j)+.5)*box.H/float32(shown)
				p.Fill(ui.Rect{X: box.X + box.W - 4 - w, Y: y - thick/2, W: w, H: thick}, fg, thick/2)
			}
		})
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
		column(s.Position(s.Absolute), s.Right(backInset()+marksWidth), s.Width(280), s.Top(func() s.Length {
			h := size.Get().Height
			track := min(h-12, max(88, float32(count.Get())*20))
			return s.Px(max(6, min(h-112, (h-track)/2+drag.Get().y-50)))
		}), s.Padding(12, 16), s.Gap(4), s.Radius(18), raisedStyle).IgnoreInput(true).Children(func() {
			line(label, font.Small, tone.Accent).Style(s.FontFeatures("cv11, ss01, tnum"))
			txt(func() string {
				a.on()
				return t.messageWords(drag.Get().pick)
			}, font.Line, tone.Text).Style(s.MaxLines(3))
		})
	})
}
