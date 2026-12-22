package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type threadState struct {
	msgs   []dc.Message
	err    string
	loaded bool
	at     time.Time
}

func (a *App) threadScreen(c *ui.Context, s *Style, r Route, alone bool) {
	a.header(c, s, r.Title, "Messages · "+meta(r.Session, r.Machine), alone, nil)
	body := ui.Column(c.Key("thread-" + r.key())).Grow(1).Basis(0)
	ts := ui.Local(body, "thread", func() threadState { return threadState{} })
	if !ts.loaded || a.now().Sub(ts.at) > 5*time.Second {
		ts.loaded, ts.at = true, a.now()
		go func() {
			msgs, err := a.B.Thread(r.Machine, r.Session)
			a.pending <- func() {
				ts.msgs = filterThread(msgs, r.Window)
				ts.err = ""
				if err != nil {
					ts.err = err.Error()
				}
			}
			a.redraw()
		}()
	}
	body.Children(func() {
		ui.Scroll(c.Key("msgs")).Grow(1).Basis(0).Children(func() {
			ui.Column(c).Padding(8, appui.PhoneMargin, 16, appui.PhoneMargin).Gap(14).Children(func() {
				if ts.err != "" {
					s.Txt(c, ts.err, s.Type.Meta, s.Need).Wrap()
				}
				if len(ts.msgs) == 0 && ts.err == "" {
					s.Txt(c, "No messages yet.", s.Type.RowLine, s.Text2)
				}
				for _, m := range ts.msgs {
					a.message(c, s, m, r.Window)
				}
			})
		})
		ag, it := a.agentOf(r.Machine, r.Session, r.Window)
		qs := ui.Local(body, "queue", func() queueState { return queueState{} })
		a.unsentRows(c, s, r)
		if ag != nil && ag.Harness != "" {
			a.loadQueue(r, qs)
			a.queuedRows(c, s, r, qs, waitsForAnswer(it))
		}
		a.composer(c, s, r, ag, nil, func() { ts.loaded = false })
	})
}

type answerTo struct {
	r  Row
	v  *askView
	id string
}

func (a *App) answerable(r Row) *answerTo {
	m := a.machineOf(r.Machine)
	if !asksInPane(r.Item) || m == nil || !m.Up() {
		return nil
	}
	v := a.askOf(r)
	if v.prompt == nil || !v.prompt.Found || !v.prompt.Offers(answerText) || v.done != "" || v.stuck != "" {
		return nil
	}
	return &answerTo{r: r, v: v, id: v.prompt.PromptID}
}

func (a *App) composer(c *ui.Context, s *Style, r Route, ag *dc.Agent, ans *answerTo, sent func()) {
	key := "thread-" + r.key()
	d := a.draft(key)
	if strings.TrimSpace(*d) == "" {
		if ans != nil {
			a.draftAsk[key] = ans.id
		} else {
			delete(a.draftAsk, key)
		}
	}
	answers := ans != nil && a.draftAsk[key] == ans.id
	if ans != nil && !answers {
		ui.Row(c.Key("use")).Margin(8, 12, 0, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			s.Txt(c, "This text goes to the queue.", s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0).PaddingX(8)
			if s.Pill(c.Key("answer"), "Use as the answer", btnSecondary, 48).Clicked() {
				a.draftAsk[key] = ans.id
			}
		})
	}
	hint := "Message " + r.Title
	if answers {
		hint = "Answer " + r.Title
	}
	can := !answers || ans.v.flying == ""
	a.messageBox(c.Key("composer"), s, d, hint, can, func(text string) bool {
		text = strings.TrimSpace(text)
		if answers {
			if !a.press(ans.r, ans.v, answerText, dc.PromptAnswer{Action: answerText, Value: text, PromptID: ans.id}, "Answered "+r.Title, text, key) {
				return false
			}
		} else if !a.sendText(r, ag, text) {
			return false
		}
		sent()
		return true
	}).Margin(8, 12, 12, 12)
}

func (a *App) messageBox(c *ui.Context, s *Style, d *string, hint string, can bool, submit func(text string) bool) ui.Element {
	ready := can && strings.TrimSpace(*d) != ""
	return ui.Row(c).MinHeight(56).Radius(28).Background(s.Well).Padding(4, 4, 4, 20).AlignItems(ui.End).Gap(8).Shrink(0).Children(func() {
		ui.TextAreaBase(c.Key("msg"), d).Label(hint).Placeholder(hint).PlaceholderColor(s.Text3).Padding(13, 0).Font(UIFont).FontSize(16).FixedLineHeight(22).
			TextColor(s.Text).Lines(1, 6).Autocorrect(true).ReturnKey(ui.ReturnSend).Grow(1).Basis(0).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false
				}
				if text := k.Text(); can && strings.TrimSpace(text) != "" && submit(text) {
					k.SetText("")
				}
				return true
			})
		bg, fg := s.Fill2, s.Text3
		if ready {
			bg, fg = s.PrimBg, s.PrimFg
		}
		send := ui.ButtonBase(c.Key("send")).Size(48, 48).Radius(24).Background(bg).Center().Label("Send").Children(func() {
			Icon(c, "arrow-up", 20, fg)
		})
		if send.Clicked() && ready && submit(*d) {
			*d = ""
		}
	})
}

func filterThread(msgs []dc.Message, window string) []dc.Message {
	if window == "" {
		return msgs
	}
	var out []dc.Message
	for _, m := range msgs {
		if m.From == window || m.To == window || m.To == "" {
			out = append(out, m)
		}
	}
	return out
}

func (a *App) message(c *ui.Context, s *Style, m dc.Message, window string) {
	mine := m.From != window
	from := m.FromName
	if from == "" {
		from = m.From
	}
	if mine && (from == "" || strings.Contains(from, "unnamed")) {
		from = "You"
	}
	ui.Column(c).Gap(4).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			s.Txt(c, from, s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			s.Txt(c, Age(a.now(), m.SentAt, false), s.Type.Meta, s.Text3).FontFeatures("tnum")
		})
		text := m.Text
		if m.Subject != "" && !strings.HasPrefix(text, m.Subject) {
			text = m.Subject + "\n" + text
		}
		s.Txt(c, text, s.Type.RowLine, s.Text2).Wrap().Selectable()
		ui.Box(c).Height(6)
		s.Hairline(c, 0)
	})
}
