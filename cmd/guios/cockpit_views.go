package main

import (
	"sort"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) ckSetView(v int) {
	ck := &a.ck
	ck.view = v
	switch v {
	case viewBoard:
		a.fetchBoard()
		ck.focusView = true
	case viewMail:
		a.fetchMail()
		ck.focusView = true
	default:
		ck.fleetFocus.Focus()
	}
}

func (a *App) openMailView() {
	if !a.ck.open {
		a.toggleCockpit()
	}
	a.ckSetView(viewMail)
}

func (ck *cockpit) mailNeeds() int {
	if !ck.loaded {
		return 0
	}
	n := 0
	for _, x := range ck.needs() {
		if x.Item != nil && x.Tier == appui.TierMail {
			n++
		}
	}
	return n
}

func (a *App) ckViewButton(c *ui.Context, pal *palette, v int, label string, n int, tip string) {
	ck := &a.ck
	on := ck.view == v
	b := ui.ButtonBase(c.Key("view-"+label)).Height(hControlSm).Padding(0, 10).Gap(6).Radius(rRow).AlignItems(ui.Center).Shrink(0).Label(label)
	switch {
	case on:
		chosen(b.Background(pal.rowSelected), pal)
	case b.Pressed():
		b.Background(pressedQuiet(pal))
	case b.Hovered():
		b.Background(pal.rowHover)
	}
	pointerTooltip(c, b, "view-tip-"+label, tip)
	b.Children(func() {
		col := pal.textFaint
		if on {
			col = pal.text
		}
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).TextColor(col).SingleLine()
		if n > 0 {
			countBadge(c, n, pal.attnSoft, pal.attnText)
		}
	})
	if b.Clicked() {
		c.Invalidate()
		if on {
			a.ckSetView(viewAgents)
		} else {
			a.ckSetView(v)
		}
	}
}

func (a *App) humanMailView(c *ui.Context, pal *palette) {
	ck := &a.ck
	m := ck.tabs.mail
	if m == nil {
		a.fetchMail()
		m = ck.tabs.mail
	}
	var mine []ckMsg
	for _, msg := range m.msgs {
		if msg.To == "human" {
			mine = append(mine, msg)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool {
		if mine[i].Unread != mine[j].Unread {
			return mine[i].Unread
		}
		return mine[i].SentAt > mine[j].SentAt
	})
	col := ui.Column(c.Key("human-mail")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).
		Focusable().FocusRing(false).Bind(&m.focus).Label(locales.CockpitMailForYou())
	if ck.focusView {
		ck.focusView = false
		m.focus.Focus()
	}
	if m.focus.FocusWithin(c) && m.replyTo == 0 {
		a.mailKeys(c, col, m, mine)
	} else if m.focus.FocusWithin(c) && col.Shortcut(0, ui.KeyEscape) {
		a.ckSetView(viewAgents)
		c.Invalidate()
	}
	col.Children(func() {
		if len(mine) == 0 {
			emptyBlock(c, pal, nil, locales.CockpitNoMailForYou(), locales.CockpitNoMailForYouDetail(), false, nil)
			return
		}
		list := ui.Scroll(c.Key("hm")).Padding(14, a.ckSide(24), 10, a.ckSide(24))
		if m.replyTo != 0 && ck.reply.full {
			list.Shrink(0).Height(ckMailListMinH)
		} else {
			list.Grow(1).MinHeight(0)
		}
		ck.fleetRect = list.Bounds()
		list.Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, locales.CockpitMailForYou()).FontSize(fsTitle).FontWeight(wSemibold).TextColor(pal.text)
				for _, msg := range mine {
					a.mailCard(c, pal, m, msg, true)
				}
			})
		})
		if m.replyTo != 0 {
			for _, msg := range mine {
				if msg.ID != m.replyTo || msg.Session != m.replySess {
					continue
				}
				if ag, ok := ck.agentByWindow(msg.Session, msg.From); ok {
					a.replyBox(c, pal, ag)
				} else {
					a.mailCompose(c, pal, m, msg.Session, msg.From, msg.FromName)
				}
			}
		}
	})
}

func (ck *cockpit) agentByWindow(sess, window string) (client.Agent, bool) {
	for _, ag := range ck.agents {
		if ag.Host == "" && ag.Session == sess && ag.Window == window {
			return ag, true
		}
	}
	return client.Agent{}, false
}

func (a *App) mailKeys(c *ui.Context, col ui.Element, m *ckMail, mine []ckMsg) {
	ck := &a.ck
	at := -1
	for i, msg := range mine {
		if mailKey(msg) == m.cur {
			at = i
		}
	}
	if at < 0 && len(mine) > 0 {
		at, m.cur = 0, mailKey(mine[0])
	}
	move := func(d int) {
		if at >= 0 {
			m.cur = mailKey(mine[min(max(at+d, 0), len(mine)-1)])
		}
	}
	reply := func() {
		if at >= 0 {
			a.mailReplyTo(m, mine[at])
		}
	}
	if text, ok := typedText(col); ok {
		if at >= 0 {
			msg := mine[at]
			a.mailReplyTo(m, msg)
			if ag, ok := ck.agentByWindow(msg.Session, msg.From); ok {
				a.toReply(ag.Key(), text)
			} else {
				m.draft += text
			}
		} else {
			a.toast(locales.CockpitKeysToMail())
		}
		c.Invalidate()
		return
	}
	if d, to, ok := listMove(col); ok {
		switch {
		case to < 0:
			move(-len(mine))
		case to > 0:
			move(len(mine))
		default:
			move(d)
		}
		c.Invalidate()
		return
	}
	key := func(k ui.Key) bool { return col.Shortcut(0, k) }
	switch {
	case key(ui.KeyEnter):
		reply()
	case key(ui.KeyEscape):
		a.ckSetView(viewAgents)
	default:
		return
	}
	c.Invalidate()
}
