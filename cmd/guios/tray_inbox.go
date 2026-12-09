package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	popW       = 360
	popMaxRows = 9

	popTitleLH   = 1.35
	popTitleLine = 18
)

type popTokens struct {
	raised, text, text2, text3, line, fill, fill2, sel, primBg, primFg, need, err, well ui.Color
}

func popTokensFor(dark bool) popTokens {
	if dark {
		return popTokens{
			raised: ui.Hex("#1a1a1d"), text: ui.Hex("#ededef"), text2: ui.Hex("#a1a1a8"), text3: ui.Hex("#7c7c83"),
			line: ui.Hex("#ffffff").Alpha(0.07), fill: ui.Hex("#ffffff").Alpha(0.06), fill2: ui.Hex("#ffffff").Alpha(0.10),
			sel: ui.Hex("#ffffff").Alpha(0.075), primBg: ui.Hex("#f2f2f3"), primFg: ui.Hex("#0c0c0e"),
			need: ui.Hex("#f0a33a"), err: ui.Hex("#ff6b61"), well: ui.Hex("#ffffff").Alpha(0.045),
		}
	}
	return popTokens{
		raised: ui.Hex("#ffffff"), text: ui.Hex("#111113"), text2: ui.Hex("#5d5e66"), text3: ui.Hex("#75767d"),
		line: ui.Hex("#000000").Alpha(0.075), fill: ui.Hex("#000000").Alpha(0.05), fill2: ui.Hex("#000000").Alpha(0.08),
		sel: ui.Hex("#000000").Alpha(0.04), primBg: ui.Hex("#111113"), primFg: ui.Hex("#ffffff"),
		need: ui.Hex("#b45f06"), err: ui.Hex("#d33a2f"), well: ui.Hex("#000000").Alpha(0.035),
	}
}

type popState struct {
	win       *mygo.Window
	sel       string
	quitting  bool
	shownAt   time.Time
	lastTitle string
	lastNeed  int
}

type popEntry struct {
	key     string
	group   int
	item    *daemonclient.AttentionItem
	agent   client.Agent
	since   int64
	isAgent bool
}

const (
	popNeeds = iota
	popFailed
	popWorking
)

func (a *App) popEntries() []popEntry {
	var out []popEntry
	failed := map[string]bool{}
	for i := range a.ck.items {
		it := &a.ck.items[i]
		if it.Host != "" {
			continue
		}
		switch {
		case noteNeeds(it.Kind):
			out = append(out, popEntry{key: "i" + it.ID, group: popNeeds, item: it, agent: a.noteAgent(*it), since: it.Since})
		case it.Kind == daemonclient.AttentionErrored:
			failed[it.Session+"\x00"+it.Window] = true
			out = append(out, popEntry{key: "i" + it.ID, group: popFailed, item: it, agent: a.noteAgent(*it), since: it.Since})
		}
	}
	for _, ag := range a.ck.agents {
		if ag.Host != "" || ag.State != "working" || failed[ag.Session+"\x00"+ag.Window] {
			continue
		}
		out = append(out, popEntry{key: "a" + ag.Key(), group: popWorking, agent: ag, since: ag.StateAt, isAgent: true})
	}
	slices.SortStableFunc(out, func(x, y popEntry) int {
		if x.group != y.group {
			return x.group - y.group
		}
		switch {
		case x.since < y.since:
			return -1
		case x.since > y.since:
			return 1
		}
		return strings.Compare(x.key, y.key)
	})
	return out
}

func (a *App) trayCounts() (needs, working int) {
	for _, e := range a.popEntries() {
		switch e.group {
		case popNeeds:
			needs++
		case popWorking:
			working++
		}
	}
	return needs, working
}

func (a *App) trayChanged() {
	if a.tray == nil {
		return
	}
	needs, _ := a.trayCounts()
	title := ""
	if needs > 0 && a.set.TrayCounts {
		title = itoa(needs)
	}
	if title != a.pop.lastTitle {
		a.pop.lastTitle = title
		a.tray.SetTitle(title)
	}
	mark := min(needs, 1)
	if mark != a.pop.lastNeed {
		a.pop.lastNeed = mark
		a.setTrayIcon()
	}
	if runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu())
	}
	if a.pop.win != nil && a.pop.win.IsVisible() {
		a.pop.win.Update(func() { a.fitPopover() })
	}
}

func (a *App) setTrayIcon() {
	if a.tray == nil {
		return
	}
	if runtime.GOOS != "darwin" {
		if a.pop.lastNeed > 0 {
			_ = a.tray.SetIcon(withNeedDot(trayColor, nil), false)
		} else {
			_ = a.tray.SetIcon(trayColor, false)
		}
		return
	}
	if a.pop.lastNeed == 0 {
		_ = a.tray.SetIcon(trayTemplate, true)
		return
	}
	ink := color.NRGBA{A: 255}
	if a.tray.Dark() {
		ink = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	_ = a.tray.SetIcon(withNeedDot(trayTemplate, &ink), false)
}

func tinted(icon []byte, ink color.NRGBA) (*image.NRGBA, bool) {
	src, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	img := image.NewNRGBA(b)
	draw.Draw(img, b, src, b.Min, draw.Src)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			al := img.NRGBAAt(x, y).A
			img.SetNRGBA(x, y, color.NRGBA{ink.R, ink.G, ink.B, uint8(uint16(al) * uint16(ink.A) / 255)})
		}
	}
	return img, true
}

var popMark = map[bool]*ui.Bitmap{}

func popMarkFor(dark bool) *ui.Bitmap {
	if bm, ok := popMark[dark]; ok {
		return bm
	}
	ink := color.NRGBA{0x11, 0x11, 0x13, 0xff}
	if dark {
		ink = color.NRGBA{0xed, 0xed, 0xef, 0xff}
	}
	var bm *ui.Bitmap
	if img, ok := tinted(trayTemplate, ink); ok {
		var out bytes.Buffer
		if png.Encode(&out, img) == nil {
			bm, _ = ui.DecodeBitmap(out.Bytes())
		}
	}
	popMark[dark] = bm
	return bm
}

func withNeedDot(icon []byte, ink *color.NRGBA) []byte {
	src, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		return icon
	}
	b := src.Bounds()
	img := image.NewNRGBA(b)
	draw.Draw(img, b, src, b.Min, draw.Src)
	if ink != nil {
		if t, ok := tinted(icon, *ink); ok {
			img = t
		}
	}
	w := b.Dx()
	r := float64(w) * 0.17
	cx, cy := float64(b.Max.X)-r-1, float64(b.Min.Y)+r+1
	ring := r + float64(w)*0.06
	amber := color.NRGBA{0xf0, 0xa3, 0x3a, 0xff}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := dx*dx + dy*dy
			switch {
			case d <= r*r:
				img.SetNRGBA(x, y, amber)
			case d <= ring*ring:
				img.SetNRGBA(x, y, color.NRGBA{})
			}
		}
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return icon
	}
	return out.Bytes()
}

func (a *App) trayClicked() {
	if a.pop.win == nil {
		a.newPopover()
	}
	if a.pop.win.IsVisible() {
		a.pop.win.Hide()
		return
	}
	a.refreshCockpit()
	a.update(func() {})
	a.fitPopover()
	a.placePopover()
	a.pop.shownAt = time.Now()
	a.pop.win.Show()
	a.pop.win.Focus()
	mygo.App.Focus()
}

func (a *App) newPopover() {
	a.pop.win = mygo.NewWindow(qaPlace(mygo.WindowOptions{
		Title:             mygo.App.Name(),
		Width:             popW,
		Height:            200,
		Hidden:            true,
		Frameless:         true,
		Transparent:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		Content:           ui.View(a.popoverView),
	}))
	a.pop.win.OnBlur(func() {
		if time.Since(a.pop.shownAt) > 300*time.Millisecond {
			a.pop.win.Hide()
		}
	})
	a.pop.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.pop.quitting {
			e.PreventDefault()
			a.pop.win.Hide()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.pop.quitting = true })
}

func (a *App) popHeight() int {
	entries := a.popEntries()
	h := 49 + 1 + 45 + 8
	groups := map[int]bool{}
	sel := a.popSelected(entries)
	for i, e := range entries {
		if i == popMaxRows {
			break
		}
		if !groups[e.group] {
			groups[e.group] = true
			h += 36
		}
		h += 16 + 22
		switch {
		case e.group == popNeeds && e.key == sel && e.item != nil:
			title, target := popTitle(*e.item)
			lines := 0
			if target != "" {
				lines = min(3, 1+len([]rune(target))/44)
			}
			titleLines := min(3, 1+len([]rune(title))/38)
			h += 4 + 2 + titleLines*popTitleLine + 6 + lines*18 + 6 + 6 + 28
		case e.group == popNeeds:
			h += 4 + 17
		}
	}
	if len(entries) == 0 {
		h += 72
	}
	return h
}

func (a *App) fitPopover() {
	if a.pop.win == nil {
		return
	}
	a.pop.win.SetSize(popW, a.popHeight())
	if a.pop.win.IsVisible() {
		a.placePopover()
	}
}

func (a *App) placePopover() {
	anchor := a.tray.Bounds()
	if anchor.Width == 0 || anchor.Height == 0 {
		a.pop.win.Center()
		return
	}
	area := mygo.Screen.DisplayNearestPoint(mygo.Point{X: anchor.X + anchor.Width/2, Y: anchor.Y + anchor.Height/2}).WorkArea
	b := a.pop.win.Bounds()
	x := anchor.X + anchor.Width - b.Width + 8
	y := anchor.Y + anchor.Height + 6
	if y+b.Height > area.Y+area.Height {
		y = anchor.Y - b.Height - 6
	}
	x = max(area.X, min(x, area.X+max(0, area.Width-b.Width)))
	y = max(area.Y, min(y, area.Y+max(0, area.Height-b.Height)))
	a.pop.win.SetPosition(x, y)
}

func (a *App) popSelected(entries []popEntry) string {
	for _, e := range entries {
		if e.key == a.pop.sel {
			return e.key
		}
	}
	for _, e := range entries {
		if e.group == popNeeds {
			return e.key
		}
	}
	return ""
}

func (a *App) popMove(entries []popEntry, d int) {
	cur := a.popSelected(entries)
	i := slices.IndexFunc(entries, func(e popEntry) bool { return e.key == cur })
	i = max(0, min(len(entries)-1, i+d))
	if i >= 0 && i < len(entries) {
		a.pop.sel = entries[i].key
		a.fitPopover()
	}
}

func (a *App) popOpen(e *popEntry) {
	a.pop.win.Hide()
	a.showWindow()
	if e != nil {
		a.goToAgent(e.agent)
	}
}

func (a *App) popAnswer(e popEntry, decision string) {
	if e.item == nil {
		return
	}
	it := *e.item
	if decision != "deny" && len(it.Risk) > 0 || it.RequestID == "" {
		a.popOpen(&e)
		return
	}
	a.ckSend(it, e.agent, decision, "")
}

func (a *App) popoverView(c *ui.Context) {
	a.stillWindow(c)
	pal := paletteFor(c)
	t := popTokensFor(pal.dark)
	c.SetTheme(borderless(c, pal))
	entries := a.popEntries()
	sel := a.popSelected(entries)
	var selEntry *popEntry
	for i := range entries {
		if entries[i].key == sel {
			selEntry = &entries[i]
		}
	}
	switch {
	case c.Shortcut(0, ui.KeyEscape):
		a.pop.win.Hide()
	case c.Shortcut(0, ui.KeyDown):
		a.popMove(entries, 1)
	case c.Shortcut(0, ui.KeyUp):
		a.popMove(entries, -1)
	case c.Shortcut(ui.Cmd, ui.KeyO):
		a.popOpen(nil)
	case c.Shortcut(ui.Cmd, ui.KeyEnter) && selEntry != nil && selEntry.group == popNeeds:
		a.popAnswer(*selEntry, "once")
	case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyX) && selEntry != nil && selEntry.group == popNeeds:
		a.popAnswer(*selEntry, "deny")
	case c.Shortcut(0, ui.KeyEnter) && selEntry != nil:
		a.popOpen(selEntry)
	}
	needs := 0
	for _, e := range entries {
		if e.group == popNeeds {
			needs++
		}
	}
	ui.Column(c).Fill().Radius(14).Background(t.raised).Border(1, t.line).Clip().Children(func() {
		ui.Row(c).Height(48).Padding(0, 16).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
			if bm := popMarkFor(pal.dark); bm != nil {
				ui.Image(c, bm).Size(18, 18).Shrink(0)
			} else {
				ui.Icon(c, tillyBody).Size(18, 18).TextColor(t.text).Shrink(0)
			}
			ui.Text(c, "tuios").FontSize(fsBody).FontWeight(wMedium).TextColor(t.text).SingleLine()
			ui.Spacer(c)
			if needs > 0 {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Row(c).Width(6).Height(6).Radius(3).Background(t.need)
					ui.Text(c, locales.PopNeedYou(itoa(needs))).FontSize(fsSmall).TextColor(t.text2).FontFeatures("tnum").SingleLine()
				})
			}
			gear := ui.Row(c.Key("pop-gear")).Width(24).Height(24).Radius(12).AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
			if gear.Hovered() {
				gear.Background(t.fill)
			}
			if gear.Clicked() {
				a.pop.win.Hide()
				a.showWindow()
				a.openSettings("")
			}
			gear.Tooltip(actionTitle("settings.open"))
			gear.Children(func() {
				ui.Icon(c, gearIcon).Size(15, 15).TextColor(t.text3)
			})
		})
		ui.Row(c).Height(1).Background(t.line).Shrink(0)
		ui.Column(c).Grow(1).MinHeight(0).Padding(4, 6).Children(func() {
			if len(entries) == 0 {
				ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Gap(4).Children(func() {
					ui.Text(c, locales.PopNothing()).FontSize(fsBody).TextColor(t.text2).SingleLine()
					ui.Text(c, locales.PopNothingDetail()).FontSize(fsSmall).TextColor(t.text3).SingleLine()
				})
				return
			}
			group := -1
			for i, e := range entries {
				if i == popMaxRows {
					break
				}
				if e.group != group {
					group = e.group
					n := 0
					for _, x := range entries {
						if x.group == group {
							n++
						}
					}
					title := map[int]string{popNeeds: locales.PopNeedsYou(), popFailed: locales.PopFailed(), popWorking: locales.PopWorking()}[group]
					ui.Row(c).Height(36).Padding(10, 10, 4, 10).Gap(6).AlignItems(ui.End).Shrink(0).Children(func() {
						ui.Text(c, title).FontSize(fsBody).FontWeight(wMedium).TextColor(t.text2).SingleLine()
						ui.Text(c, itoa(n)).FontSize(fsBody).TextColor(t.text3).FontFeatures("tnum").SingleLine()
					})
				}
				a.popRow(c, t, e, e.key == sel)
			}
		})
		ui.Row(c).Height(1).Background(t.line).Shrink(0)
		ui.Row(c).Height(44).Padding(0, 16).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			open := ui.Row(c.Key("pop-open")).Gap(6).AlignItems(ui.Center).Shrink(0)
			if open.Clicked() {
				a.popOpen(nil)
			}
			open.Children(func() {
				col := t.text2
				if open.Hovered() {
					col = t.text
				}
				ui.Text(c, locales.TrayOpen(mygo.App.Name())).FontSize(fsSmall).TextColor(col).SingleLine()
				ui.Text(c, "⌘O").FontSize(11).FontWeight(wMedium).TextColor(t.text3).SingleLine()
			})
			ui.Spacer(c)
			ui.Text(c, locales.PopKeys()).FontSize(fsSmall).TextColor(t.text3).SingleLine()
		})
	})
}

func (a *App) popRow(c *ui.Context, t popTokens, e popEntry, selected bool) {
	name := e.agent.Name
	if e.item != nil && e.item.Name != "" {
		name = e.item.Name
	}
	if name == "" {
		name = e.agent.Session
	}
	expanded := selected && e.group == popNeeds && e.item != nil
	row := ui.Column(c.Key("pop-"+e.key)).Padding(8, 10).Gap(4).Radius(8).Shrink(0)
	switch {
	case selected:
		row.Background(t.sel)
	case row.Hovered():
		row.Background(t.fill.Alpha(0.5))
	}
	if row.Clicked() {
		if a.pop.sel == e.key || !(e.group == popNeeds) {
			a.popOpen(&e)
		} else {
			a.pop.sel = e.key
			a.fitPopover()
		}
	}
	age := ago(e.since/int64(time.Millisecond), c.Now())
	if e.group == popWorking && e.since > 0 {
		d := c.Now().Sub(time.Unix(0, e.since))
		age = clockOf(d)
		c.After(time.Second)
	}
	line := flat(e.agent.Message)
	if e.item != nil {
		line = popLine(*e.item)
	}
	row.Children(func() {
		ui.Row(c).Height(22).Gap(10).AlignItems(ui.Center).Children(func() {
			popTile(c, t, e.agent.Harness, e.group)
			ui.Text(c, name).FontSize(fsBody).FontWeight(wMedium).TextColor(t.text).SingleLine().Shrink(0)
			if e.group == popWorking || e.group == popFailed {
				oneLine(c, line, fsSmall+0.5, 0).TextColor(t.text2)
			} else {
				oneLine(c, e.agent.Session, fsSmall, 0).TextColor(t.text3)
			}
			ui.Spacer(c)
			ui.Text(c, age).FontSize(fsSmall).TextColor(t.text3).FontFeatures("tnum").SingleLine().Shrink(0)
		})
		if e.group != popNeeds {
			return
		}
		if !expanded {
			oneLine(c, line, fsSmall+0.5, 0).TextColor(t.text2).Margin(0, 0, 0, 30)
			return
		}
		it := *e.item
		title, target := popTitle(it)
		ui.Column(c).Gap(6).Margin(2, 0, 0, 30).Children(func() {
			ui.Text(c, title).FontSize(fsBody).FontWeight(wMedium).LineHeight(popTitleLH).TextColor(t.text).MaxLines(3)
			if target != "" {
				ui.Text(c, target).Font(a.termFamily()).FontSize(fsSmall).LineHeight(1.5).TextColor(t.text2).MaxLines(3)
			}
			ui.Row(c).Gap(8).Margin(6, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				held := it.RequestID != ""
				if held && len(it.Risk) == 0 && slices.Contains(it.Options, "once") {
					if popButton(c, t, "pop-allow-"+it.ID, locales.NoteAllow(), "⌘↵", true) {
						a.popAnswer(e, "once")
					}
				}
				if held && slices.Contains(it.Options, "deny") {
					if popButton(c, t, "pop-deny-"+it.ID, locales.NoteDeny(), "⇧⌘X", false) {
						a.popAnswer(e, "deny")
					}
				}
				open := ui.Row(c.Key("pop-open-"+it.ID)).Height(28).Padding(0, 10).AlignItems(ui.Center).Radius(14)
				if open.Hovered() {
					open.Background(t.fill)
				}
				if open.Clicked() {
					a.popOpen(&e)
				}
				open.Children(func() {
					ui.Text(c, locales.NoteOpen()).FontSize(fsBody).FontWeight(wMedium).TextColor(t.text2).SingleLine()
				})
			})
		})
	})
}

func popLine(it daemonclient.AttentionItem) string {
	s := flat(it.Summary)
	if tool, target, ok := ckAsk(s); ok && tool != "" && target != "" {
		return tool + ": " + target
	}
	return s
}

func popTitle(it daemonclient.AttentionItem) (title, target string) {
	if tool, rest, ok := ckAsk(it.Summary); ok && tool != "" {
		return locales.PopAllowTool(tool), flat(rest)
	}
	switch it.Kind {
	case daemonclient.AttentionPlan:
		return locales.PopApprovePlan(), flat(it.Summary)
	case daemonclient.AttentionApproval:
		return locales.PopAllowThis(), flat(it.Summary)
	}
	return flat(it.Summary), ""
}

func popButton(c *ui.Context, t popTokens, key, label, keys string, primary bool) bool {
	b := ui.Row(c.Key(key)).Height(28).Padding(0, 12).Gap(8).AlignItems(ui.Center).Radius(14).Shrink(0)
	bg, fg := t.fill2, t.text
	if primary {
		bg, fg = t.primBg, t.primFg
	}
	if b.Hovered() {
		bg = bg.Alpha(0.85)
	}
	b.Background(bg)
	b.Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).TextColor(fg).SingleLine()
		ui.Text(c, keys).FontSize(11).FontWeight(wMedium).TextColor(fg.Alpha(0.55)).SingleLine()
	})
	return b.Clicked()
}

func popTile(c *ui.Context, t popTokens, harness string, group int) {
	bg, fg := ui.Hex("#2a2a2e"), ui.Hex("#ffffff")
	switch harnessName(harness) {
	case "claude":
		bg = ui.Hex("#d97757")
	case "codex":
		bg, fg = ui.Hex("#ffffff"), ui.Hex("#0c0c0e")
	case "gemini":
		bg, fg = ui.Hex("#1d2433"), ui.Hex("#8ab4f8")
	}
	ui.Row(c).Width(20).Height(20).Radius(5.4).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Icon(c, harnessIcon(harness)).Size(13, 13).TextColor(fg)
	})
	_ = group
	_ = t
}

func clockOf(d time.Duration) string {
	s := int(d / time.Second)
	if s < 0 {
		s = 0
	}
	if s >= 3600 {
		return itoa(s/3600) + ":" + pad2(s/60%60) + ":" + pad2(s%60)
	}
	return itoa(s/60) + ":" + pad2(s%60)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}
