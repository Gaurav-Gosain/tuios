package phone

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// attached is what goes with the next message to an agent: pictures, and
// comments on what the agent did. The device keeps it as a draft, so that it is
// there when the app starts again.
type attached struct {
	id       string
	pics     []picture
	comments []replyComment
	// waits are the comments that came while the box was busy.
	waits      []replyComment
	busy, note string
	asksVoice  bool
	// harness is the agent that why is about: why it takes no pictures.
	harness, why string
	checked      bool
}

func (x *attached) empty() bool { return len(x.pics) == 0 && len(x.comments) == 0 }

// attachedAt is what goes with the next message to the agent at r.
func (a *App) attachedAt(r Route) *attached {
	k := r.key()
	if x := a.attach[k]; x != nil {
		return x
	}
	x := &attached{}
	a.attach[k] = x
	for _, u := range a.out.records() {
		if u.State == sendDraft && u.key() == k {
			a.loadAttached(r, x, u)
			break
		}
	}
	return x
}

func (a *App) loadAttached(r Route, x *attached, u Unsent) {
	x.id, x.comments = u.ID, u.Comments
	if len(u.Images) == 0 {
		return
	}
	x.busy = "Loading pictures"
	go func() {
		pics := make([]picture, len(u.Images))
		for i, data := range u.Images {
			thumb, _ := ui.DecodeBitmapScaled(data, thumbSide*3)
			pics[i] = picture{i, data, thumb}
		}
		a.later(func() {
			x.pics, x.busy, x.checked = pics, "", false
			a.addWaits(r, x)
		})
	}()
}

// setAttached keeps other pictures and comments for the next message to the
// agent at r.
func (a *App) setAttached(r Route, pics []picture, comments []replyComment) {
	x := a.attachedAt(r)
	if x.busy != "" {
		return
	}
	u := Unsent{ID: x.id, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness, Comments: comments, State: sendDraft}
	for _, p := range pics {
		u.Images = append(u.Images, p.data)
	}
	a.change(func() { x.busy, x.note = "Saving", "" })
	go func() {
		err := a.storeDraft(&u)
		a.later(func() {
			x.busy = ""
			defer a.addWaits(r, x)
			if err != nil {
				x.note = "The device cannot save this change. Free some space and try again."
				return
			}
			x.id, x.pics, x.comments, x.checked = u.ID, pics, comments, false
		})
	}()
}

func (a *App) storeDraft(u *Unsent) error {
	switch {
	case len(u.Images) == 0 && len(u.Comments) == 0:
		a.out.sent(u.ID)
		u.ID = ""
		return nil
	case u.ID == "":
		u.ID = "phone-" + rand.Text()
		return a.out.add(*u)
	}
	return a.out.change(u.ID, func(old *Unsent) { *old = *u })
}

// addComment puts a comment in the next message to the agent at r.
func (a *App) addComment(r Route, c replyComment) {
	x := a.attachedAt(r)
	x.waits = append(x.waits, c)
	a.addWaits(r, x)
}

// addWaits adds the comments that came while x was busy.
func (a *App) addWaits(r Route, x *attached) {
	if x.busy != "" || len(x.waits) == 0 {
		return
	}
	list := append(slices.Clone(x.comments), x.waits...)
	x.waits = nil
	a.setAttached(r, x.pics, list)
}

func (a *App) addPicturesTo(r Route) {
	x := a.attachedAt(r)
	if x.busy != "" {
		return
	}
	a.change(func() { x.busy, x.note = "Adding pictures", "" })
	a.pickPictures(x.pics, func(list []picture, why string) {
		a.change(func() { x.busy, x.note = "", why })
		if len(list) != len(x.pics) {
			a.setAttached(r, list, x.comments)
		}
		a.addWaits(r, x)
	})
}

// speakTo writes what the person says in the message box. It asks once before
// the voice goes to the speech service of the device.
func (a *App) speakTo(r Route) {
	x := a.attachedAt(r)
	if x.busy != "" {
		return
	}
	if !a.form.kept.Voice {
		a.change(func() { x.asksVoice = true })
		return
	}
	a.change(func() { x.asksVoice, x.busy, x.note = false, "Listening", "" })
	draft := a.draft(talkDraft + r.key())
	a.dictate(func(words string) {
		a.change(func() {
			x.busy = ""
			if words = strings.TrimSpace(words); words == "" {
				x.note = "No speech recorded. Type instead."
				return
			}
			text := draft.Peek()
			if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
				text += " "
			}
			draft.Set(text + words)
			a.keepDrafts()
		})
		a.addWaits(r, x)
	})
}

// followPictures asks the machine whether the agent at r takes pictures, when
// the next message has some.
func (a *App) followPictures(r Route, x *attached) {
	type need struct {
		ask     bool
		harness string
	}
	ui.Watch(func() need {
		a.on()
		n := need{ask: len(x.pics) > 0 && !x.checked && a.isUp(r.Machine)}
		if ag := a.rowAt(r).Agent; ag != nil {
			n.harness = ag.Harness
		}
		return n
	}, func(n, _ need) {
		if !n.ask {
			return
		}
		if n.harness == "" {
			a.change(func() { x.checked, x.why = true, "This agent cannot take pictures. Remove them to send text." })
			return
		}
		a.change(func() { x.checked, x.harness, x.why = true, n.harness, "" })
		go func() {
			why := a.checkPictures(r)
			a.later(func() { x.why = why })
		}()
	})
}

// attachedRows are the comments, the questions and the notes over the text of
// the message box.
func (a *App) attachedRows(t *talk, x *attached) {
	r := t.r
	comments := ui.NewMemoFunc(func() []replyComment {
		a.on()
		return x.comments
	}, slices.Equal)
	count := func() string { return plural(len(comments.Get()), "comment", "comments") + " on the next message" }
	ui.Show(func() bool { return len(comments.Get()) == 1 }, func() {
		column(s.NoShrink(true), s.PaddingTop(8)).Children(func() { a.commentRow(r, x, 0, comments) })
	})
	ui.Show(func() bool { return len(comments.Get()) > 1 }, func() {
		opensLine(count, t.comments, func() {
			Icon("quote", 18, tone.Text2)
			txt(count, font.Line, tone.Text).Style(s.SingleLine(true), s.MinWidth(0))
		})
	})
	ui.Show(func() bool { a.on(); return x.asksVoice }, func() {
		column(s.Gap(8), s.Padding(8, 8, 0, 8)).Children(func() {
			txt("The speech service of this device can send your voice to its maker.", font.Small, tone.Text2)
			row(s.Gap(8), s.Justify(s.End)).Children(func() {
				button("Cancel", lookQuiet, func() { a.change(func() { x.asksVoice = false }) })
				button("Speak", lookPlain, func() {
					a.form.kept.Voice = true
					a.keepForm()
					a.speakTo(r)
				})
			})
		})
	})
	note := func() string {
		a.on()
		if x.asksVoice {
			return ""
		}
		why := ""
		if len(x.pics) > 0 {
			why = x.why
		}
		return cmp.Or(x.busy, x.note, why)
	}
	ui.Show(func() bool { return note() != "" }, func() {
		row(s.Gap(8), s.Padding(8, 8, 0, 8)).Children(func() {
			txt(note, font.Small, tone.Text2).Role(ui.RoleStatus).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Show(func() bool { a.on(); return x.busy == "" && x.note == "" && x.why != "" && len(x.pics) > 0 }, func() {
				button("Try again", lookQuiet, func() { a.change(func() { x.checked, x.why = false, "" }) }).Style(s.MinHeight(touch), s.Padding(8, 14))
			})
		})
	})
}

// commentsSheet shows the comments that go with the next message.
func (a *App) commentsSheet(t *talk) {
	x := a.attachedAt(t.r)
	comments := ui.NewMemoFunc(func() []replyComment { a.on(); return x.comments }, slices.Equal)
	ui.Watch(func() bool { return len(comments.Get()) == 0 }, func(none, _ bool) {
		if none {
			t.comments.Set(false)
		}
	})
	a.sheet(t.comments, "Comments", 0.86, func() {
		column(s.Gap(2)).Children(func() {
			ui.DynamicOn(func() int { return len(comments.Get()) }, func(n int) {
				for i := range n {
					a.commentRow(t.r, x, i, comments)
				}
			})
		})
	})
}

func (a *App) commentRow(r Route, x *attached, i int, list *ui.Memo[[]replyComment]) {
	at := func() replyComment {
		if l := list.Get(); i < len(l) {
			return l[i]
		}
		return replyComment{}
	}
	row(s.NoShrink(true), s.Gap(10), s.PaddingLeft(14), s.MarginBottom(6), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well)).Children(func() {
		Icon("quote", 18, tone.Text2)
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingY(8)).Children(func() {
			ui.Show(func() bool { return at().Text != "" }, func() { line(func() string { return oneLine(at().Text, 120) }, font.Line, tone.Text) })
			line(func() string { return oneLine(at().Quote, 120) }, font.Small, tone.Text2)
		})
		tap("Remove comment "+itoa(i+1), func() {
			a.setAttached(r, x.pics, slices.Delete(slices.Clone(x.comments), i, i+1))
		}).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("x", 16, tone.Text2) })
	})
}
