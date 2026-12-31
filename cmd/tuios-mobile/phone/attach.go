package phone

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type attached struct {
	target     recipient
	id         string
	pics       []picture
	files      []sentFile
	comments   []replyComment
	waits      []replyComment
	busy, note string
	asksVoice  bool
	check      *pictureSupport
}

type pictureSupport struct {
	link         int
	harness, why string
	ready        bool
}

func (x *attached) empty() bool { return len(x.pics) == 0 && len(x.files) == 0 && len(x.comments) == 0 }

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
	x.target = recipient{u.Window, u.to()}
	x.id, x.files, x.comments = u.ID, u.Files, u.Comments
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
			x.pics, x.busy, x.check = pics, "", nil
			a.addWaits(r, x)
		})
	}()
}

func (a *App) setAttached(r Route, pics []picture, list []sentFile, comments []replyComment) {
	a.attachTo(r, a.attachmentRecipient(r), pics, list, comments)
}

func (a *App) attachmentRecipient(r Route) recipient {
	if x := a.attachedAt(r); x.id != "" {
		return x.target
	}
	if to, ok := a.draftTo[a.draft(talkDraft+r.key())]; ok {
		return to
	}
	return a.shownRecipient(a.talkOf(r))
}

func (a *App) attachTo(r Route, to recipient, pics []picture, list []sentFile, comments []replyComment) {
	x := a.attachedAt(r)
	if x.busy != "" {
		return
	}
	u := Unsent{ID: x.id, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: to.agent.Harness, Talk: to.agent.AgentSessionID, Files: list, Comments: comments, State: sendDraft}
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
			gone := slices.DeleteFunc(takenOf(x.files), func(f files.Taken) bool {
				return slices.ContainsFunc(list, func(o sentFile) bool { return o.Path == f.Path })
			})
			if len(gone) > 0 && a.Hooks.Files != nil {
				go a.Hooks.Files.Drop(gone)
			}
			x.target = to
			x.id, x.pics, x.files, x.comments, x.check = u.ID, pics, list, comments, nil
		})
	}()
}

func (a *App) storeDraft(u *Unsent) error {
	switch {
	case len(u.Images) == 0 && len(u.Files) == 0 && len(u.Comments) == 0:
		if u.ID != "" {
			if err := a.out.drop(u.ID); err != nil {
				return err
			}
		}
		u.ID = ""
		return nil
	case u.ID == "":
		u.ID = "phone-" + rand.Text()
		return a.out.add(*u)
	}
	return a.out.change(u.ID, func(old *Unsent) { *old = *u })
}

func (a *App) addComment(r Route, c replyComment) {
	x := a.attachedAt(r)
	x.waits = append(x.waits, c)
	a.addWaits(r, x)
}

func (a *App) addWaits(r Route, x *attached) {
	if x.busy != "" || len(x.waits) == 0 {
		return
	}
	list := append(slices.Clone(x.comments), x.waits...)
	x.waits = nil
	a.setAttached(r, x.pics, x.files, list)
}

func (a *App) plusOf(r Route) plusBox {
	x := a.attachedAt(r)
	to := a.attachmentRecipient(r)
	return plusBox{
		pics:  func() []picture { return x.pics },
		files: func() []sentFile { return x.files },
		from: func() (string, string) {
			at := a.routeNow(r)
			return at.Machine, a.folderOf(at.Machine, at.Session, at.Window)
		},
		busy:  func() bool { return x.busy != "" },
		begin: func(words string) { a.change(func() { x.busy, x.note = words, "" }) },
		end: func(pics []picture, list []sentFile, note string) {
			a.change(func() { x.busy, x.note = "", note })
			if len(pics) != len(x.pics) || len(list) != len(x.files) {
				a.attachTo(a.routeNow(r), to, pics, list, x.comments)
			}
			a.addWaits(r, x)
		},
	}
}

func (a *App) speakTo(r Route) {
	x := a.attachedAt(r)
	if x.busy != "" {
		return
	}
	if !a.form.kept.Voice {
		a.change(func() { x.asksVoice = true })
		return
	}
	a.deviceTo(r)
}

func (a *App) deviceTo(r Route) {
	a.dictate(a.addVoice(r))
}

func (a *App) addVoice(r Route) func(string) {
	x := a.attachedAt(r)
	a.change(func() { x.asksVoice, x.busy, x.note = false, "Listening", "" })
	draft := a.draft(talkDraft + r.key())
	to := a.shownRecipient(a.talkOf(r))
	return func(words string) {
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
			if _, ok := a.draftTo[draft]; !ok {
				a.draftTo[draft] = to
			}
			draft.Set(text + words)
			a.keepDrafts()
		})
		a.addWaits(r, x)
	}
}

func (a *App) followPictures(r Route, x *attached) {
	type need struct {
		link    int
		ask     bool
		harness string
	}
	ui.Watch(func() need {
		a.on()
		var n need
		if ag := a.rowAt(r).Agent; ag != nil {
			n.harness = ag.Harness
		}
		n.link = a.linkNo(r.Machine)
		n.ask = len(x.pics) > 0 && a.isUp(r.Machine) && (x.check == nil || x.check.harness != n.harness || x.check.link != n.link)
		return n
	}, func(n, _ need) {
		if !n.ask {
			return
		}
		check := &pictureSupport{harness: n.harness, link: n.link}
		if n.harness == "" {
			check.ready, check.why = true, "This agent cannot take pictures. Remove them to send text."
		}
		a.change(func() { x.check = check })
		if check.ready {
			return
		}
		go func() {
			why, _ := a.checkPictures(r)
			a.later(func() { check.ready, check.why = true, why })
		}()
	})
}

const noteLeast = 190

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
		if len(x.pics) > 0 && x.check != nil {
			why = x.check.why
			if !x.check.ready && a.isUp(r.Machine) {
				why = "Checking picture support"
			}
		}
		return cmp.Or(x.busy, x.note, why)
	}
	ui.Show(func() bool { return note() != "" }, func() {
		row(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Padding(8, 8, 0, 8)).Children(func() {
			txt(note, font.Small, tone.Text2).Role(ui.RoleStatus).Style(s.Grow(1), s.Basis(0), s.MinWidth(noteLeast))
			ui.Show(func() bool {
				a.on()
				return x.busy == "" && x.note == "" && x.check != nil && x.check.why != "" && len(x.pics) > 0
			}, func() {
				button("Try again", lookQuiet, func() { a.change(func() { x.check = nil }) }).Style(s.MinHeight(touch), s.Padding(8, 14))
			})
		})
	})
}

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
			a.setAttached(r, x.pics, x.files, slices.Delete(slices.Clone(x.comments), i, i+1))
		}).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("x", 16, tone.Text2) })
	})
}
