package phone

import (
	"errors"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const noticeFor = 4 * time.Second

const undoWindow = 10 * time.Second

type notice struct {
	n      int
	text   string
	act    string
	answer bool
	start  string
}

// Toast shows a short line at the bottom for a few seconds. It is safe on any
// goroutine.
func (a *App) Toast(text string) { a.later(func() { a.say(text, nil) }) }

func (a *App) offer(text string, undo func() error) { a.later(func() { a.say(text, undo) }) }

type undone string

func (u undone) Error() string { return string(u) }

func (a *App) say(text string, undo func() error) {
	act := ""
	if undo != nil {
		act = "Undo"
	}
	a.sayWith(text, act, undo)
}

func (a *App) sayWith(text, act string, undo func() error) {
	a.showNotice(notice{text: text, act: act}, undo)
}

func (a *App) showNotice(note notice, undo func() error) {
	a.noteN++
	n := a.noteN
	a.noteUndo = undo
	note.n = n
	a.note.Set(note)
	wait := noticeFor
	if undo != nil {
		wait = undoWindow
	}
	if a.noteOff != nil {
		a.noteOff()
	}
	a.noteOff = a.after(wait, func() {
		if a.noteN == n {
			a.note.Set(notice{})
		}
	})
}

func (a *App) runUndo(n int) {
	if a.noteN != n {
		return
	}
	run := a.noteUndo
	a.noteUndo = nil
	a.note.Set(notice{})
	if run == nil {
		return
	}
	go func() {
		err := run()
		if words, ok := errors.AsType[undone](err); ok {
			a.Toast(string(words))
		} else if _, old := errors.AsType[oldDaemon](err); old {
			a.later(func() { a.tellOld(err) })
			return
		} else if err != nil {
			a.Toast("The app could not undo the change. Check the result and try again.")
			return
		} else {
			a.Toast("Undone.")
		}
		a.B.Refresh()
	}()
}

var noticeStyle = s.Of(s.MinHeight(52), s.Radius(16), s.Background(tone.Text))

func (a *App) notices() {
	c := ui.Current()
	safe := c.SafeArea()
	talks := func() bool {
		top, ok := a.top()
		return ok && top.Kind == routeTalk && !c.PopoverMenuOpen() && !a.talkMenu.Get()
	}
	size := c.Size()
	stage := func() bool {
		top, ok := a.top()
		return ok && (top.Kind == routePane || top.Kind == routeSession) || !ok && a.tab.Get() == TabTerminal
	}
	inBar := func() bool {
		return stage() && (a.wide() || a.note.Get().act == "Open again" || a.note.Get().act == "" && !a.keyboardUp())
	}
	phoneBar := func() bool { return inBar() && !a.wide() }
	height := func() float32 { return size.Get().Height - safe.Get().Top - safe.Get().Bottom }
	pageWidth := func() float32 { return size.Get().Width - safe.Get().Left - safe.Get().Right - a.pageLeft() }
	split := func() bool {
		return a.tab.Get() == TabHome && a.homeSplit() && fewLetters(pageWidth(), a.scale())
	}
	beside := func() bool { return a.tab.Get() == TabHome && a.keyboardUp() && talks() && a.homeSplit() }
	overList := func() bool { return beside() || split() && a.note.Get().act == "" }
	width := func() float32 {
		if overList() {
			return a.listWidth()
		}
		return pageWidth()
	}
	overTitle := func() bool {
		top, ok := a.top()
		return ok && top.Kind == routeActions && a.keyboardUp() && height() < 220 && width() >= 400
	}
	homeNotice := func() bool {
		if a.tab.Get() != TabHome || a.hasList() || a.note.Get().act != "" {
			return false
		}
		_, over := a.top()
		return !over && fewLetters(width(), a.scale()) && height() < 440*a.scale()
	}
	high := func() bool {
		return homeNotice() || talks() && !beside() || stage() || overTitle() || split() && !overList()
	}
	noticeHeight := ui.NewSignal(float32(52))
	head := func() float32 {
		if homeNotice() {
			return 4
		}
		if overTitle() {
			return 0
		}
		if stage() {
			if phoneBar() {
				return 0
			}
			if inBar() {
				return 8
			}
			if size.Get().Height-safe.Get().Bottom < 420 {
				return 4
			}
			if a.keyboardUp() {
				return min(64, max(4, height()-a.keysRoom()-64))
			}
			return 118
		}
		if !talks() {
			return pageGap + 8
		}
		a.on()
		top, _ := a.top()
		if t := a.talks[top.key()]; t != nil && t.bars != nil && t.page != nil {
			room := t.bars.room()
			end := t.page().Height - room.Bottom
			need := noticeHeight.Get() + 20
			if t.list != nil && t.list.Valid() && end-room.Top-t.list.ContentHeight() >= need {
				return height() - room.Bottom - need
			}
		}
		h := 72 * min(max(a.scale(), 1), 1.6)
		if a.isWide() {
			h += 2 * pageGap
		}
		return h
	}
	ui.Show(func() bool { return a.note.Get().text != "" && !a.startInTalk() }, func() {
		ui.Overlay(func() {
			inset := func() float32 {
				if phoneBar() {
					return 52
				}
				if overTitle() {
					return 56 - margin
				}
				return 0
			}
			bar := row(rises(), s.Position(s.Absolute), s.Left(func() s.Length {
				if overList() {
					return s.Px(safe.Get().Left + railWidth)
				}
				return s.Px(safe.Get().Left + a.pageLeft() + inset())
			}), s.Right(func() s.Length {
				if overList() {
					return s.Px(size.Get().Width - safe.Get().Left - railWidth - a.listWidth())
				}
				if phoneBar() {
					return s.Px(safe.Get().Right + inset())
				}
				return s.Px(safe.Get().Right)
			}), s.Justify(s.Center), s.PaddingX(margin), s.When(phoneBar, s.PaddingX(0), s.Background(tone.Ground), s.MinHeight(56), s.Align(s.Center)), s.Top(func() s.Length {
				if high() {
					return s.Px(safe.Get().Top + head())
				}
				return s.Auto
			}), s.Bottom(func() s.Length {
				if high() {
					return s.Auto
				}
				gap := float32(20)
				if a.keyboardUp() {
					gap = 8
				}
				room := safe.Get().Bottom + gap + a.foot.Get()
				if a.showsTabs() {
					room += barRoom - 12
				}
				room += a.keysRoom()
				return s.Px(room)
			})).Children(func() {
				ui.DynamicOn(a.note.Get, func(now notice) {
					if now.answer {
						c.Announce(now.text)
					}
					a.noticeCard(now, func() float32 {
						if phoneBar() {
							return width() - 2*inset()
						}
						return min(520, width()-inset()-2*margin)
					}, overTitle, inBar)
				})
			})
			tallOf(bar, noticeHeight)
		})
	})
}

func (a *App) noticeCard(now notice, width func() float32, overTitle, inBar func() bool) {
	c := ui.Current()
	stack := func() bool { return now.act != "" && !inBar() && !overTitle() && fewLetters(width(), a.scale()) }
	lines := func() int {
		if overTitle() || inBar() {
			return 1
		}
		in := c.SafeArea().Get()
		room := c.Size().Get().Height - in.Top - in.Bottom
		return max(1, min(4, int(room/(3*font.Line.Line*a.scale()))))
	}
	row(noticeStyle, s.MaxWidth(func() s.Length { return s.Px(width()) }), s.Shrink(1), s.Dynamic(func() s.Attr {
		if inBar() {
			return s.Of(s.MinHeight(40), s.Padding(0, 4, 0, 16), s.Radius(12))
		}
		if overTitle() {
			return s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(4, 4, 4, 12))
		}
		if stack() {
			return s.Of(columnStyle, s.Width(s.Fill), s.Padding(4), s.Gap(4))
		}
		return s.Of(s.Gap(12), s.Padding(4, 4, 4, 16))
	})).Role(ui.RoleStatus).Children(func() {
		label := txt(now.text, font.Line, tone.Ground).Style(s.Shrink(1), s.MinWidth(0), s.Padding(8, 12, 8, 0))
		label.Style(s.When(inBar, s.PaddingY(4)), s.When(overTitle, s.MaxLines(1), s.Padding(0), s.Basis(0), s.Grow(1)))
		if now.act == "" {
			return
		}
		label.Style(s.When(stack, s.Padding(8, 12, 4, 12)), s.When(func() bool { return stack() && a.keyboardUp() }, s.Padding(4, 12, 0, 12)), s.MaxLines(lines))
		tap(now.act, func() { a.runUndo(now.n) }).Style(s.Padding(4, 16), s.When(overTitle, s.PaddingY(0)), s.Radius(12), s.Background(tone.Ground.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			txt(now.act, font.Header, tone.Ground)
		})
	})
}
