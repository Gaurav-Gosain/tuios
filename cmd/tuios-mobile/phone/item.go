//go:build mygo0

package phone

import (
	"cmp"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type itemMail struct {
	busy, loaded bool
	msgs         []dc.Message
	err          string
}

func itemText(r Row) appui.ItemText {
	if r.Item == nil {
		t := appui.ItemText{Title: r.Name() + " needs you"}
		if r.State == dc.AgentErrored {
			t = appui.ItemText{Title: r.Name() + " stopped with an error", Quote: r.Line()}
		}
		return t
	}
	return appui.TextOf(r.Machine, r.Name(), r.Item)
}

func (a *App) openRow(r Row) {
	if a.lay.Regions > 1 && appui.Answerable(r.Item) && r.Item.SnoozedUntil == 0 && r.Window() != "" {
		a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
		return
	}
	switch appui.TouchOf(r.Agent, r.Item) {
	case appui.TouchTalk:
		a.openTalk(talkRoute(r))
	case appui.TouchPane:
		a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
	default:
		a.OpenItem(r)
	}
}

func (a *App) readItemMail(r Row, v *askView) {
	m := a.machineOf(r.Machine)
	if v.mail.busy || v.mail.loaded || m == nil || !m.Up() {
		return
	}
	v.mail.busy = true
	it := *r.Item
	go func() {
		var out struct {
			Messages []dc.Message `json:"messages"`
		}
		err := a.B.Call(r.Machine, "read-agent-messages", map[string]any{"session": it.Session, "thread": it.Thread, "peek": true}, &out)
		a.pending <- func() {
			v.mail = itemMail{loaded: true, msgs: appui.MailToShow(out.Messages)}
			if err != nil {
				v.mail.err = "The message did not load. " + refusedWords(r.Machine, "mail", err)
			}
		}
		a.redraw()
	}()
}

func (a *App) itemBody(c *ui.Context, s *Style, r Row, v *askView) {
	t := itemText(r)
	if t.Body != "" {
		s.Txt(c, t.Body, s.Type.RowLine, s.Text2).Wrap()
	}
	if t.Quote != "" {
		ui.Box(c.Key("quote")).Padding(14, 16).Radius(16).Background(s.Well).Children(func() {
			if r.Item != nil && r.Item.Access != nil {
				s.Txt(c, t.Quote, s.Type.RowLine, s.Text).Wrap().Selectable()
				return
			}
			s.Mono(c, t.Quote, s.Type.Command, s.Text).Wrap().Selectable()
		})
	}
	for _, p := range t.Points {
		s.Txt(c, p, s.Type.RowLine, s.Text2).Wrap()
	}
	for _, w := range t.Warnings {
		s.Txt(c, w, s.Type.RowLine, s.Err).Wrap()
	}
	failed := r.State == dc.AgentErrored || r.Item != nil && r.Item.Kind == dc.AttentionErrored
	if r.Agent != nil && failed {
		if prompt, _ := r.Agent.Meta["prompt"].(string); strings.TrimSpace(prompt) != "" {
			s.Txt(c, "It worked on: "+strings.Join(strings.Fields(prompt), " "), s.Type.RowLine, s.Text2).Wrap().MaxLines(4)
		}
	}
	if r.Item == nil || r.Item.Kind != dc.AttentionMail {
		return
	}
	a.readItemMail(r, v)
	switch {
	case !v.mail.loaded:
		s.Txt(c, cmp.Or(r.Item.Summary, "Reading the message"), s.Type.RowLine, s.Text2).Wrap()
	case v.mail.err != "" || len(v.mail.msgs) == 0:
		s.Txt(c, cmp.Or(r.Item.Summary, "The message is not on "+r.Machine+" now."), s.Type.RowLine, s.Text2).Wrap()
		if v.mail.err != "" {
			s.Txt(c, v.mail.err, s.Type.Meta, s.Need).Wrap()
		}
	}
	for i, m := range v.mail.msgs {
		a.itemMessage(c.Key("mail-"+itoa(i)), s, r, m, i > 0)
	}
	if r.Item.HeldID != 0 {
		s.Txt(c, "This mail is from another machine. No agent has seen it. Pass it on in the Inbox of tuios on "+r.Machine+".", s.Type.Meta, s.Text2).Wrap()
	}
}

func (a *App) itemMessage(c *ui.Context, s *Style, r Row, m dc.Message, line bool) {
	who := cmp.Or(m.FromName, m.From)
	switch m.From {
	case r.Window():
		who = r.Name()
	case "", "human":
		who = "You"
	}
	ui.Column(c).Gap(4).Children(func() {
		if line {
			s.Hairline(c, 0).MarginBottom(10)
		}
		ui.Row(c).Gap(8).Children(func() {
			s.Txt(c, who, s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			s.Txt(c, Age(a.now(), m.SentAt, false), s.Type.Meta, s.Text3).FontFeatures("tnum")
		})
		text := strings.TrimSpace(m.Text)
		if sub := strings.TrimSpace(m.Subject); sub != "" && !strings.HasPrefix(text, sub) {
			text = sub + "\n" + text
		}
		s.Txt(c, text, s.Type.RowLine, s.Text).Wrap().Selectable()
	})
}

func (a *App) itemFoot(c *ui.Context, s *Style, r Row) {
	if next := itemText(r).Next; next != "" {
		s.Txt(c, next, s.Type.RowLine, s.Text).Wrap()
	}
	if r.Window() == "" || r.Item != nil && r.Item.Host != "" {
		return
	}
	resume := r.Item != nil && r.Item.Kind == dc.AttentionResume && r.Item.WaitsFor == ""
	kind := btnSecondary
	ui.Row(c.Key("go")).Gap(10).Wrap().Children(func() {
		if r.Harness() != "" && !resume {
			if s.Pill(c.Key("talk"), "Conversation", kind, 48).Label("Open the conversation").Grow(1).Basis(0).Clicked() {
				a.sheet = nil
				a.openTalk(talkRoute(r))
			}
		}
		if s.Pill(c.Key("open"), "Pane", kind, 48).Label("Open the pane").Grow(1).Basis(0).Clicked() {
			a.sheet = nil
			a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
		}
		if resume {
			label := "Start again"
			if r.Harness() != "" {
				label = "Resume"
			}
			if s.Pill(c.Key("resume"), label, btnPrimary, 48).Grow(1).Basis(0).Clicked() {
				a.resume(r)
			}
		}
	})
}

func (a *App) resume(r Row) {
	if !a.may(r.Machine, "write") {
		return
	}
	a.sheet = nil
	go func() {
		out, ok := a.do(r.Machine, "resume-agent", map[string]any{"session": r.Session(), "window": r.Window()}, r.Name()+" did not start")
		if !ok {
			return
		}
		switch out["waits_for"] {
		case "memory":
			a.Toast(r.Name() + " starts when " + r.Machine + " has enough free memory.")
			return
		case "turn":
			a.Toast(r.Name() + " starts after the agents before it.")
			return
		}
		a.pending <- func() {
			if r.Harness() == "" {
				a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), "")
				return
			}
			a.openTalk(talkRoute(r))
		}
		a.redraw()
	}()
}
