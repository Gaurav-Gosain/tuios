package main

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type pluginDialogs struct {
	asks      []session.PluginApprovalAsk
	later     map[string]bool
	open      *session.PluginApprovalAsk
	shown     bool
	typed     string
	denyArmed bool
	openedAt  time.Time
	busy      bool
	err       string
	field     ui.Handle

	change      *daemonclient.AttentionItem
	changeTrust *session.PluginTrustAsk
	changeShown bool
	changeAt    time.Time
	changeSent  bool
	done        map[string]bool
}

const pluginDialogSettle = 500 * time.Millisecond

const pluginDialogMaxRuns = 4

func pluginAskKey(a session.PluginApprovalAsk) string { return a.ID + "\x00" + a.Trust }

func pluginAskAdmin(a *session.PluginApprovalAsk) bool {
	return a != nil && slices.Contains(a.Grants, "admin")
}

func pluginAskWord(a *session.PluginApprovalAsk) string {
	if pluginAskAdmin(a) {
		return "admin"
	}
	return "allow"
}

func dialogAsk(it daemonclient.AttentionItem) bool {
	return it.Upgrade != nil || len(it.Plugin) > 0 || it.Secret != nil || it.Access != nil
}

func (a *App) pluginDialogOpen() bool {
	return a.pdlg.open != nil || a.pdlg.change != nil
}

func (a *App) pluginUIEvent(raw json.RawMessage) {
	var ev session.PluginUIEvent
	if len(raw) == 0 || json.Unmarshal(raw, &ev) != nil {
		return
	}
	if ev.Notice != "" {
		a.toast(ev.Notice)
		return
	}
	a.pdlg.asks = ev.Asks
	a.syncPluginDialogs()
}

func (a *App) syncPluginDialogs() {
	d := &a.pdlg
	if d.open != nil && !slices.ContainsFunc(d.asks, func(x session.PluginApprovalAsk) bool { return pluginAskKey(x) == pluginAskKey(*d.open) }) {
		d.open, d.shown = nil, false
	}
	if d.change != nil {
		req := d.change.RequestID
		if !slices.ContainsFunc(a.ck.items, func(x daemonclient.AttentionItem) bool { return x.RequestID == req }) {
			d.change, d.changeTrust, d.changeShown = nil, nil, false
		}
	}
	if d.change == nil && !a.fromPane {
		for _, it := range a.ck.items {
			if it.Host != "" || it.RequestID == "" || d.done[it.RequestID] || (it.Upgrade == nil && len(it.Plugin) == 0) {
				continue
			}
			var trust *session.PluginTrustAsk
			if len(it.Plugin) > 0 {
				trust = &session.PluginTrustAsk{}
				if json.Unmarshal(it.Plugin, trust) != nil {
					continue
				}
			}
			it := it
			d.change, d.changeTrust, d.changeShown, d.changeAt, d.changeSent = &it, trust, true, time.Now(), false
			break
		}
	}
	if d.open == nil && !a.fromPane {
		for i := range d.asks {
			if x := d.asks[i]; !d.later[pluginAskKey(x)] {
				d.open, d.shown, d.typed, d.denyArmed, d.busy, d.err = &x, true, "", false, false, ""
				d.openedAt = time.Now()
				break
			}
		}
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) pluginApprovalLater() {
	d := &a.pdlg
	if d.open != nil {
		if d.later == nil {
			d.later = map[string]bool{}
		}
		d.later[pluginAskKey(*d.open)] = true
	}
	d.open, d.shown = nil, false
	a.syncPluginDialogs()
}

func (a *App) pluginApprovalAnswer(allow bool) {
	d := &a.pdlg
	if d.open == nil || d.busy {
		return
	}
	ask := *d.open
	d.busy, d.err = true, ""
	params := map[string]any{"plugin_id": ask.ID, "trust": ask.Trust, "allow": allow, "admin": allow && pluginAskAdmin(&ask)}
	go func() {
		err := pluginRequest("plugin.approve", params, nil)
		a.update(func() {
			if d.open != nil && pluginAskKey(*d.open) == pluginAskKey(ask) {
				d.busy = false
				if err != nil {
					d.err = err.Error()
					return
				}
				d.open, d.shown = nil, false
			}
			d.asks = slices.DeleteFunc(d.asks, func(x session.PluginApprovalAsk) bool { return pluginAskKey(x) == pluginAskKey(ask) })
			if err == nil {
				if allow {
					a.toast(locales.PluginAllowed(ask.ID))
				} else {
					a.toast(locales.PluginDenied(ask.ID))
				}
			}
			a.syncPluginDialogs()
		})
	}()
}

func (a *App) pluginChangeAnswer(yes bool) {
	d := &a.pdlg
	it := d.change
	if it == nil || d.changeSent {
		return
	}
	answer := ""
	for _, o := range it.Options {
		if strings.EqualFold(o, "yes") == yes && (strings.EqualFold(o, "yes") || strings.EqualFold(o, "no")) {
			answer = o
		}
	}
	cl := a.cockpitClient()
	if answer == "" || cl == nil {
		return
	}
	d.changeSent = true
	if d.done == nil {
		d.done = map[string]bool{}
	}
	req := it.RequestID
	d.done[req] = true
	go func() {
		_, err := cl.Verb("answer-ask", map[string]any{"request_id": req, "answer": answer, "upgrade_dialog": true}, true)
		a.update(func() {
			if err != nil {
				a.toast(locales.PluginAnswerFailed(err.Error()))
			}
			if d.change != nil && d.change.RequestID == req {
				d.change, d.changeTrust, d.changeShown = nil, nil, false
			}
			a.syncPluginDialogs()
		})
	}()
}

func pluginWho(it *daemonclient.AttentionItem) string {
	who := it.Name
	if who == "" {
		who = locales.PluginWhoPane()
	}
	if short := it.Window[:min(8, len(it.Window))]; short != "" && !strings.Contains(who, short) {
		who = locales.PluginWhoIn(who, short, it.Session)
	}
	return who
}

func (a *App) pluginDialogView(c *ui.Context, pal *palette) {
	d := &a.pdlg
	if d.change != nil {
		a.pluginChangeView(c, pal)
		return
	}
	if d.open != nil {
		a.pluginApprovalView(c, pal)
	}
}

func dialogLine(c *ui.Context, pal *palette, s string, col ui.Color) {
	ui.Text(c, s).FontSize(fsBody).TextColor(col).LineHeight(1.4)
}

func (a *App) pluginAskLines(c *ui.Context, pal *palette, ask *session.PluginApprovalAsk) {
	mono := func(s string, col ui.Color) {
		ui.Text(c, s).FontSize(fsSmall).Font(a.termFamily()).TextColor(col).SingleLine().Ellipsis("…").MinWidth(0)
	}
	mono(strings.TrimSpace(ask.ID+" "+herdrplugin.ShownName(ask.Version)), pal.textMuted)
	if folder, ok := strings.CutPrefix(ask.Source, "folder "); ok {
		mono(locales.PluginFromFolder(proto.ShortDir(folder)), pal.textMuted)
	} else {
		mono(locales.PluginFrom(proto.ShortDir(ask.Source)), pal.textMuted)
	}
	ui.Column(c).Gap(2).Margin(6, 0, 0, 0).Children(func() {
		dialogLine(c, pal, locales.PluginRunsHead(), pal.text)
		runs := ask.Runs
		if len(runs) == 0 {
			runs = []string{locales.PluginRunsNothing()}
		}
		for i, r := range runs {
			if i == pluginDialogMaxRuns {
				dialogLine(c, pal, locales.PluginRunsMore(itoa(len(runs)-pluginDialogMaxRuns), ask.ID), pal.textMuted)
				break
			}
			mono("  "+r, pal.textMuted)
		}
	})
	ui.Column(c).Gap(2).Margin(6, 0, 0, 0).Children(func() {
		if len(ask.Grants) == 0 {
			dialogLine(c, pal, locales.PluginGrantsNone(), pal.text)
		} else {
			dialogLine(c, pal, locales.PluginGrantsHead(), pal.text)
			for _, g := range ask.Grants {
				col := pal.textMuted
				if g == "admin" || g == "write" {
					col = pal.attention
				}
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, g).FontSize(fsSmall).Font(a.termFamily()).TextColor(col).Width(52).Shrink(0)
					ui.Text(c, herdrplugin.GrantMeaning(g)).FontSize(fsSmall).TextColor(col).LineHeight(1.4).Shrink(1).MinWidth(0)
				})
			}
		}
		dialogLine(c, pal, locales.PluginNoSandbox(), pal.textMuted)
	})
}

func (a *App) pluginApprovalView(c *ui.Context, pal *palette) {
	d := &a.pdlg
	ask := d.open
	settled := time.Since(d.openedAt) >= pluginDialogSettle
	if !settled {
		c.After(pluginDialogSettle - time.Since(d.openedAt))
	}
	word := pluginAskWord(ask)
	allow, deny, later, refocus := false, false, false, false
	ui.DialogBase(c.Key("plugin-approval"), &d.shown, func(backdrop, panel ui.Element) {
		dialogMotion(backdrop, panel, pal.overlay)
		ww, _ := c.Size()
		name := herdrplugin.ShownName(ask.Name)
		if name == "" {
			name = ask.ID
		}
		title := locales.PluginAllowTitle(name)
		floating(panel.Width(min(float32(520), ww-2*sp4)).Padding(sp5).Gap(sp2).Radius(rSheet).Background(pal.popover), pal).Label(title)
		ui.Text(c, title).FontSize(fsTitle).FontWeight(wSemibold).TextColor(pal.text).MaxLines(2)
		a.pluginAskLines(c, pal, ask)
		ui.Text(c, locales.PluginTypeWord(word)).FontSize(fsBody).TextColor(pal.text).Margin(8, 0, 0, 0)
		frame := ui.Row(c.Key("word"))
		var in ui.Element
		frame.Children(func() {
			in = ui.TextInputBase(c.Key("in"), &d.typed).Grow(1).FontSize(14).Font(a.termFamily()).Placeholder(word).AutoFocus()
			in.Bind(&d.field)
			if in.Submitted() && settled {
				if strings.TrimSpace(d.typed) == word {
					allow = true
				} else {
					d.err = locales.PluginTypeFirst(word)
				}
			}
		})
		field(c, frame, in.Focused(), pal)
		note, col := locales.PluginLaterNote(), pal.textFaint
		switch {
		case d.busy:
			note = locales.PluginSending()
		case d.err != "":
			note, col = d.err, pal.attention
		case len(d.asks) > 1:
			note = locales.PluginWaitCount(len(d.asks))
		}
		ui.Text(c, note).FontSize(fsSmall).TextColor(col).LineHeight(1.4).MaxLines(3)
		ui.Row(c).Gap(sp2).Justify(ui.End).Margin(sp3, 0, 0, 0).Wrap().Children(func() {
			if button(c, "later", locales.PluginNotNow(), "Esc", false, pal) {
				later = true
			}
			if textButton(c, "deny", locales.PluginDeny(), pal.dangerText, pal) && settled {
				deny = true
			}
			if kindButton(c, "allow", locales.PluginAllow(), "↵", btnPrimary, hControl, rControl, pal, false) && settled {
				if strings.TrimSpace(d.typed) == word {
					allow = true
				} else {
					d.err, refocus = locales.PluginTypeFirst(word), true
				}
			}
		})
	})
	switch {
	case later || !d.shown:
		a.pluginApprovalLater()
		a.defer_(a.focusTerminal)
	case allow:
		d.denyArmed = false
		a.pluginApprovalAnswer(true)
	case deny && d.denyArmed:
		a.pluginApprovalAnswer(false)
	case deny:
		d.denyArmed, d.err = true, locales.PluginDenyAgain()
		d.field.Focus()
	case refocus:
		d.field.Focus()
	}
}

func (a *App) pluginChangeView(c *ui.Context, pal *palette) {
	d := &a.pdlg
	it := d.change
	settled := time.Since(d.changeAt) >= pluginDialogSettle
	if !settled {
		c.After(pluginDialogSettle - time.Since(d.changeAt))
	}
	yes, no := false, false
	ui.DialogBase(c.Key("plugin-change"), &d.changeShown, func(backdrop, panel ui.Element) {
		dialogMotion(backdrop, panel, pal.overlay)
		ww, _ := c.Size()
		title := locales.UpgradeTitle()
		if t := d.changeTrust; t != nil {
			name := herdrplugin.ShownName(t.Name)
			if name == "" {
				name = t.ID
			}
			title = session.PluginChangeQuestion(t.Change, name)
		}
		floating(panel.Width(min(float32(520), ww-2*sp4)).Padding(sp5).Gap(sp2).Radius(rSheet).Background(pal.popover), pal).Label(title)
		ui.Text(c, title).FontSize(fsTitle).FontWeight(wSemibold).TextColor(pal.text).MaxLines(2)
		who := pluginWho(it)
		if t := d.changeTrust; t != nil {
			dialogLine(c, pal, locales.PluginChangeAsks(who, t.Change), pal.text)
			a.pluginAskLines(c, pal, &t.PluginApprovalAsk)
		} else if up := it.Upgrade; up != nil {
			dialogLine(c, pal, locales.UpgradeAsks(who, up.Version), pal.text)
			ui.Text(c, up.Binary).FontSize(fsSmall).Font(a.termFamily()).TextColor(pal.attention).LineHeight(1.4)
			if n := len(up.CloseExited); n > 0 {
				dialogLine(c, pal, locales.UpgradeCloses(n), pal.text)
				for _, label := range up.CloseExited {
					ui.Text(c, "  "+label).FontSize(fsSmall).TextColor(pal.attention).SingleLine().Ellipsis("…")
				}
			}
			dialogLine(c, pal, locales.UpgradeNote(), pal.textMuted)
		}
		ui.Text(c, locales.PluginChangeNote()).FontSize(fsSmall).TextColor(pal.textFaint).Margin(4, 0, 0, 0)
		ui.Row(c).Gap(sp2).Justify(ui.End).Margin(sp3, 0, 0, 0).Wrap().Children(func() {
			if kindButton(c, "no", locales.DialogNo(), "Esc", btnSecondary, hControl, rControl, pal, true) && settled {
				no = true
			}
			if kindButton(c, "yes", locales.DialogYes(), "", btnPrimary, hControl, rControl, pal, false) && settled {
				yes = true
			}
		})
	})
	switch {
	case yes:
		a.pluginChangeAnswer(true)
	case no || !d.changeShown:
		d.changeShown = true
		a.pluginChangeAnswer(false)
		a.defer_(a.focusTerminal)
	}
}

func textButton(c *ui.Context, key, label string, fg ui.Color, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(hControl).Padding(0, sp3).Radius(rControl).AlignItems(ui.Center).Shrink(0).Label(label)
	bg := pal.controlHover.Alpha(0)
	if b.Hovered() || b.Pressed() {
		bg = pal.controlHover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: dPress})).TextColor(fg).Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).SingleLine()
	})
	return b.Clicked()
}
