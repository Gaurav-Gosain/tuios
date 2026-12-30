package phone

import (
	"cmp"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"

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

func (a *App) readItemMail(r Row) {
	m := a.machineOf(r.Machine)
	if r.Item == nil || r.Item.Kind != dc.AttentionMail || m == nil || !m.Up() {
		return
	}
	v := a.askOf(r)
	if v.mail.busy || v.mail.loaded {
		return
	}
	v.mail.busy = true
	it := *r.Item
	fetch(a, r.Machine, func() ([]dc.Message, error) {
		var out struct {
			Messages []dc.Message `json:"messages"`
		}
		err := a.B.Call(r.Machine, "read-agent-messages", map[string]any{"session": it.Session, "thread": it.Thread, "peek": true}, &out)
		return out.Messages, err
	}, func(msgs []dc.Message, err error) {
		if err != nil {
			v.mail = itemMail{err: "The message did not load. " + refusedWords(r.Machine, "mail", err)}
			return
		}
		v.mail = itemMail{loaded: true, msgs: appui.MailToShow(msgs)}
	})
}

func (a *App) itemBody(r Row, mail itemMail) {
	t := itemText(r)
	if t.Body != "" {
		txt(t.Body, font.Body, tone.Text2)
	}
	if t.Quote != "" {
		if r.Item != nil && r.Item.Access != nil {
			well(func() { txt(t.Quote, font.Body, tone.Text).Selectable() })
		} else {
			code(t.Quote)
		}
	}
	details := func() {
		for _, p := range t.Points {
			txt(p, font.Body, tone.Text2)
		}
		for _, w := range t.Warnings {
			txt(w, font.Body, tone.Err)
		}
	}
	if r.Item != nil && r.Item.Access != nil && len(t.Points)+len(t.Warnings) > 0 {
		column(s.Gap(8)).Children(func() {
			txt("Access for "+r.Name()+" on "+r.Machine, font.Header, tone.Text)
			details()
		})
	} else {
		details()
	}
	failed := r.State == dc.AgentErrored || r.Item != nil && r.Item.Kind == dc.AttentionErrored
	if r.Agent != nil && failed {
		if prompt, _ := r.Agent.Meta["prompt"].(string); strings.TrimSpace(prompt) != "" {
			txt("It worked on: "+strings.Join(strings.Fields(prompt), " "), font.Body, tone.Text2).Style(s.MaxLines(4))
		}
	}
	if r.Item != nil && r.Item.Kind == dc.AttentionMail {
		a.mailBody(r, mail)
	}
}

func (a *App) mailBody(r Row, mail itemMail) {
	switch {
	case mail.err != "":
		if r.Item.Summary != "" {
			txt(r.Item.Summary, font.Body, tone.Text2)
		}
		txt(mail.err, font.Small, tone.Need)
		button("Try again", lookPlain, func() {
			a.change(func() { a.askOf(r).mail.err = "" })
			a.readItemMail(r)
		}).Style(s.AlignSelf(s.Start))
	case !mail.loaded:
		txt(cmp.Or(r.Item.Summary, "Reading the message"), font.Body, tone.Text2)
	case len(mail.msgs) == 0:
		txt(cmp.Or(r.Item.Summary, "The message is not on "+r.Machine+" now."), font.Body, tone.Text2)
	}
	for i, m := range mail.msgs {
		if i > 0 {
			hairline(0)
		}
		a.itemMessage(r, m)
	}
	if r.Item.HeldID != 0 {
		txt("This mail is from another machine. No agent has seen it. Pass it on in the Inbox of tuios on "+r.Machine+".", font.Small, tone.Text2)
	}
}

func (a *App) itemMessage(r Row, m dc.Message) {
	who := cmp.Or(m.FromName, m.From)
	switch m.From {
	case r.Window():
		who = r.Name()
	case "", "human":
		who = "You"
	}
	column(s.Gap(4)).Children(func() {
		row(s.Gap(8)).Children(func() {
			line(who, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0))
			a.age(func() int64 { return m.SentAt })
		})
		text := strings.TrimSpace(m.Text)
		if sub := strings.TrimSpace(m.Subject); sub != "" && !strings.HasPrefix(text, sub) {
			text = sub + "\n" + text
		}
		txt(text, font.Body, tone.Text).Selectable()
	})
}

func (a *App) itemFoot(r Row, leave func()) {
	if next := itemText(r).Next; next != "" {
		txt(next, font.Body, tone.Text)
	}
	if r.Window() == "" || r.Item != nil && r.Item.Host != "" {
		return
	}
	resume := r.Item != nil && r.Item.Kind == dc.AttentionResume && r.Item.WaitsFor == ""
	half := a.half("Conversation")
	row(s.Gap(10), s.Wrap(true)).Children(func() {
		if r.Harness() != "" && !resume {
			button("Conversation", lookPlain, func() { a.Open(pageOf(routeTalk, r), a.isWide()) }).Label("Open the conversation").Style(half)
		}
		button("Terminal", lookPlain, func() { a.Open(pageOf(routePane, r), a.isWide()) }).Label("Open the terminal").Style(half)
		if resume {
			label := "Start again"
			if r.Harness() != "" {
				label = "Resume"
			}
			button(label, lookMain, func() {
				if a.may(r.Machine, "write") {
					a.resume(r)
					leave()
				}
			}).Style(half)
		}
	})
}

func pageOf(kind routeKind, r Row) Route {
	return Route{Kind: kind, Machine: r.Machine, Session: r.Session(), Window: r.Window(), Title: r.Name(), Harness: r.Harness()}
}

func (a *App) resume(r Row) {
	go func() {
		out, err := a.B.Do(r.Machine, "resume-agent", map[string]any{"session": r.Session(), "window": r.Window()})
		if err != nil {
			a.fail(r.Machine, r.Name()+" did not start", err)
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
		a.B.Refresh()
		a.later(func() {
			kind := routeTalk
			if r.Harness() == "" {
				kind = routePane
			}
			a.Open(pageOf(kind, r), a.isWide())
		})
	}()
}
