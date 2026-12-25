package phone

import (
	"errors"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const noticeFor = 4 * time.Second

const undoWindow = 10 * time.Second

// notice is the short line at the bottom, with Undo when it has one.
type notice struct {
	n    int
	text string
	act  string
}

// Toast shows a short line at the bottom for a few seconds. It is safe on any
// goroutine.
func (a *App) Toast(text string) { a.later(func() { a.say(text, nil) }) }

// offer shows what the app did, with a button that runs undo. It is safe on any
// goroutine.
func (a *App) offer(text string, undo func() error) { a.later(func() { a.say(text, undo) }) }

// undone is what an undo returns when it worked and the person must know more
// than that.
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
	a.noteN++
	n := a.noteN
	a.noteUndo = undo
	a.note.Set(notice{n: n, text: text, act: act})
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

// runUndo runs the undo of the notice n. A notice that came after it keeps its
// own.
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
			a.Toast("Not undone: " + err.Error())
			return
		} else {
			a.Toast("Undone.")
		}
		a.B.Refresh()
	}()
}

// notices shows the notice at the bottom, over the tabs, or in a conversation
// under the title, because the newest message and the message box are below.
func (a *App) notices() {
	safe := ui.Current().SafeArea()
	talks := func() bool {
		top, ok := a.top()
		return ok && top.Kind == routeTalk
	}
	head := func() float32 {
		h := 72 * min(max(a.scale(), 1), 1.6)
		if a.isWide() {
			h += 2 * pageGap
		}
		return h
	}
	ui.Show(func() bool { return a.note.Get().text != "" }, func() {
		ui.Overlay(func() {
			row(rises(), s.Position(s.Absolute), s.Left(func() s.Length { return s.Px(safe.Get().Left + a.pageLeft()) }), s.Right(0), s.Justify(s.Center), s.PaddingX(margin), s.Top(func() s.Length {
				if talks() {
					return s.Px(safe.Get().Top + head())
				}
				return s.Auto
			}), s.Bottom(func() s.Length {
				if talks() {
					return s.Auto
				}
				room := safe.Get().Bottom + 20 + a.foot.Get()
				if a.showsTabs() {
					room += barRoom - 12
				}
				room += a.keysRoom()
				return s.Px(room)
			})).Children(func() {
				row(s.Gap(12), s.MaxWidth(520), s.MinHeight(52), s.Padding(4, 4, 4, 20), s.Radius(20), s.Background(tone.Text)).Role(ui.RoleStatus).Children(func() {
					txt(func() string { return a.note.Get().text }, font.Line, tone.Ground).Style(s.Shrink(1), s.PaddingRight(16))
					ui.DynamicOn(func() notice { now := a.note.Get(); return notice{n: now.n, act: now.act} }, func(now notice) {
						act := now.act
						if act == "" {
							return
						}
						tap(act, func() { a.runUndo(now.n) }).Style(s.PaddingX(18), s.Radius(16), s.Background(tone.Ground.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							txt(act, font.Header, tone.Ground)
						})
					})
				})
			})
		})
	})
}
