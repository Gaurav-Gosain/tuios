package hosts

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// Options connect the machines section to the rest of the app. Each may
// be nil.
type Options struct {
	// Settings opens the machines page of the settings.
	Settings func()
	// OpenURL opens a sign-in page.
	OpenURL func(url string)
	// OnCopyFile runs when a file is dragged onto a machine row.
	OnCopyFile func(fromHost, srcPath, toHost string)
	// OnSelectHost runs when a connected machine row is clicked.
	OnSelectHost func(host string)
}

var (
	header   = s.Of(s.Direction(s.Horizontal), s.Height(24), s.Padding(0, 4, 0, 10), s.Margin(14, 0, 2, 0), s.Gap(6), s.Align(s.Center), s.NoShrink(true))
	headText = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	count    = s.Of(s.FontSize(12), s.SingleLine(true), s.FontFeatures("tnum"), s.Grow(1))
	addBtn   = s.Of(s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)))
	addIcon  = s.Of(s.Width(13), s.Height(13))
	rowBox   = s.Of(s.Width(s.Fill), s.Padding(0, 0, 4, 0))
	row      = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Padding(0, 8, 0, 10), s.Gap(8), s.Align(s.Center), s.Radius(7), s.Cursor(s.CursorDefault))
	dot      = s.Of(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true))
	name     = s.Of(s.FontSize(13.5), s.FontWeight(s.Medium), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0), s.Grow(1))
	side     = s.Of(s.FontSize(12), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
	detail   = s.Of(s.Width(s.Fill), s.Padding(0, 8, 0, 25), s.Gap(6))
	note     = s.Of(s.FontSize(11.5), s.LineHeight(1.35), s.Width(s.Fill), s.MaxLines(3), s.Ellipsis("…"))
	fixes    = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Wrap(true))
	fixBtn   = s.Of(s.Height(24), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.Cursor(s.CursorPointer))
	plusIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M5 12h14M12 5v14"/></svg>`))
)

type pending struct {
	kind, host string
}

// Section shows the linked machines, a row each, under a header with a
// button that adds a machine. It shows nothing while no machine is linked.
func Section(m *Model, o Options) {
	names := ui.NewMemoFunc(func() []string {
		reps := m.Reports.Get()
		out := make([]string, len(reps))
		for i, r := range reps {
			out[i] = r.Host
		}
		return out
	}, func(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") })
	adding := ui.NewSignal(false)
	ask := ui.NewSignal(pending{})
	ui.Show(func() bool { return len(names.Get()) > 0 }, func() {
		ui.Row().Style(header).Children(func() {
			ui.Text(locales.MachinesTitle()).Style(headText, s.TextColor(theme.Text3))
			ui.Text(func() string { return strconv.Itoa(len(names.Get())) }).Style(count, s.TextColor(theme.Text4))
			ui.Box().Style(addBtn, s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label(locales.MachineAdd()).Tooltip(locales.MachineAdd()).
				OnClick(func() { adding.Set(true) }).
				Children(func() { ui.Icon(plusIcon).Style(addIcon) })
		})
		ui.For(names, func(n string) string { return n }, func(n string) {
			machineRow(m, o, n, ask)
		})
	})
	AddDialog(m, adding)
	confirmDialog(m, ask)
}

func machineRow(m *Model, o Options, host string, ask *ui.Signal[pending]) {
	rep := ui.NewMemoFunc(func() client.HostReport {
		for _, r := range m.Reports.Get() {
			if r.Host == host {
				return r
			}
		}
		return client.HostReport{Host: host}
	}, func(a, b client.HostReport) bool {
		return shown([]client.HostReport{a}) == shown([]client.HostReport{b})
	})
	busy := ui.NewMemo(func() string { return m.Busy.Get()[host] })
	hovered := ui.NewSignal(false)
	dragOver := ui.NewSignal(false)
	ui.Column().Style(rowBox).Children(func() {
		rowEl := ui.Row().Style(row, s.Background(func() s.Color {
			if dragOver.Get() {
				return theme.AccentSoft()
			}
			if hovered.Get() {
				return theme.Fill()
			}
			return s.Transparent
		}), s.Cursor(func() s.CursorShape {
			if o.OnSelectHost != nil && rep.Get().Status == client.HostUp {
				return s.CursorPointer
			}
			return s.CursorDefault
		})).OnHover(hovered.Set).
			OnDragOver(func(d files.FileDrag, in bool) { dragOver.Set(in && d.Host != host) }).
			OnDrop(func(d files.FileDrag, _ ui.Point) {
				dragOver.Set(false)
				if d.Host != host && o.OnCopyFile != nil {
					o.OnCopyFile(d.Host, d.Path, host)
				}
			}).
			Tooltip(func() string { return tip(rep.Get()) }).
			ContextMenu(menu.Of(func(cm *ui.Menu) { hostMenu(cm, m, o, rep.Peek(), busy.Peek(), ask) }))
		if o.OnSelectHost != nil {
			rowEl.Focusable().Role(ui.RoleButton).Label("Show agents on " + host).OnClick(func() {
				if rep.Peek().Status == client.HostUp {
					o.OnSelectHost(host)
				}
			})
		}
		rowEl.Children(func() {
				ui.Box().Style(dot, theme.MotionColorStyle(), s.Background(func() s.Color { return dotColor(rep.Get(), busy.Get()) })).
					Label(func() string { return statusWord(rep.Get(), busy.Get()) })
				ui.Text(host).Style(name, s.TextColor(theme.Text))
				ui.Text(func() string {
					r := rep.Get()
					if busy.Get() == "" && r.Status == client.HostUp {
						return "Connected"
					}
					return statusWord(r, busy.Get())
				}).Style(side, theme.MotionColorStyle(), s.TextColor(func() s.Color {
					r := rep.Get()
					if busy.Get() == "" && r.Status == client.HostUp {
						return theme.Text3()
					}
					return dotColor(r, busy.Get())
				}))
			})
		ui.Column().Style(detail).Children(func() {
			ui.Text(func() string { return summary(rep.Get()) }).Style(note, s.MaxLines(1), s.TextColor(theme.Text4)).
				Hidden(func() bool { return problem(rep.Get(), busy.Get()) != "" || summary(rep.Get()) == "" })
			ui.Show(func() bool { return problem(rep.Get(), busy.Get()) != "" }, func() {
				ui.Text(func() string {
					r := rep.Get()
					t := problem(r, busy.Get())
					if rawReason(t) {
						return plainReason(t, statusWord(r, busy.Get()))
					}
					return t
				}).Style(note, theme.MotionRevealStyle(), s.TextColor(theme.Text3))
			})
			ui.DynamicOn(func() string { return fixKey(rep.Get(), busy.Get()) }, func(key string) {
				if key == "" {
					return
				}
				ui.Row().Style(fixes, theme.MotionRevealStyle()).Children(func() {
					for f := range strings.SplitSeq(key, ",") {
						fixButton(m, o, host, f, ask)
					}
				})
			})
		})
	})
}

func fixKey(r client.HostReport, busy string) string {
	if busy != "" {
		return ""
	}
	var out []string
	switch r.Status {
	case client.HostNoDaemon:
		out = append(out, "start")
	case client.HostNoTuios:
		out = append(out, "install")
	case client.HostIncompatible:
		out = append(out, "update")
	case client.HostSignIn:
		if r.ApprovalURL != "" {
			out = append(out, "signin")
		}
	}
	switch r.Status {
	case client.HostUp, client.HostConnecting, client.HostReconnecting, "":
	default:
		out = append(out, "retry")
	}
	return strings.Join(out, ",")
}

func fixButton(m *Model, o Options, host, kind string, ask *ui.Signal[pending]) {
	var label string
	var run func()
	switch kind {
	case "start":
		label, run = locales.HostStartDaemon(), func() { m.StartDaemon(host) }
	case "install":
		label, run = locales.HostInstallTuios(), func() { ask.Set(pending{"install", host}) }
	case "update":
		label, run = locales.CommonUpdate(), func() { ask.Set(pending{"update", host}) }
	case "signin":
		label, run = locales.HostSignIn(), func() {
			if r, ok := m.Report(host); ok && o.OpenURL != nil {
				o.OpenURL(r.ApprovalURL)
			}
		}
	case "retry":
		label, run = locales.CommonTryAgain(), func() { m.Reconnect(host) }
	}
	ui.Row().Style(fixBtn, s.Background(theme.Fill), s.TextColor(theme.Text), s.Hover(s.Background(s.Palette.SurfacePressed))).
		Focusable().Role(ui.RoleButton).Label(label).OnClick(run).
		Children(func() { ui.Text(label) })
}

func hostMenu(menu *ui.Menu, m *Model, o Options, r client.HostReport, busy string, ask *ui.Signal[pending]) {
	host := r.Host
	menu.Item(locales.HostReconnect()).OnClick(func() { m.Reconnect(host) })
	if r.Status == client.HostNoDaemon {
		menu.Item(locales.HostStartDaemon()).Disabled(busy != "").OnClick(func() { m.StartDaemon(host) })
	}
	if r.Status == client.HostNoTuios {
		menu.Item(locales.HostInstallTuios()).Disabled(busy != "").OnClick(func() { ask.Set(pending{"install", host}) })
	}
	menu.Item(locales.HostUpdateAction(host)).Disabled(busy != "" || r.Status != client.HostIncompatible && r.Status != client.HostUp).
		OnClick(func() { ask.Set(pending{"update", host}) })
	menu.Separator()
	menu.Item(locales.HostCopyAddress()).Disabled(r.Addr == "").OnClick(func() { ui.Current().WriteClipboard(r.Addr) })
	if o.Settings != nil {
		menu.Item(locales.HostSettings()).OnClick(o.Settings)
	}
	menu.Item(locales.HostRemove()).OnClick(func() { ask.Set(pending{"remove", host}) })
}

func confirmDialog(m *Model, ask *ui.Signal[pending]) {
	ui.DynamicOn(func() string { return ask.Get().kind }, func(kind string) {
		if kind == "" {
			return
		}
		host := ask.Peek().host
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(on, _ bool) {
			if !on {
				ask.Set(pending{})
			}
		})
		var title, message, label string
		var run func(string)
		switch kind {
		case "remove":
			title, message, label, run = locales.HostRemoveTitle(host), locales.HostRemoveDetail(host), locales.CommonRemove(), m.Remove
		case "install":
			title, message, label, run = locales.HostInstallTitle(host), locales.HostInstallDetail(host), locales.CommonInstall(), m.Install
		case "update":
			title, message, label, run = locales.HostUpdateTitle(host, client.Version), locales.HostUpdateDetail(host), locales.CommonUpdate(), m.Update
		default:
			return
		}
		ui.AlertDialog(open, title, message,
			ui.AlertButton{Label: label, Destructive: kind != "install", OnClick: func() { run(host) }},
			ui.AlertButton{Label: locales.CommonCancel()},
		)
	})
}

func dotColor(r client.HostReport, busy string) s.Color {
	switch {
	case busy != "":
		return theme.Work()
	case r.Status == client.HostUp:
		return theme.Ok()
	case r.Status == client.HostSignIn, r.Status == client.HostNoDaemon, r.Status == client.HostNoTuios,
		r.Status == client.HostReconnecting, r.Status == client.HostIncompatible:
		return theme.AccentText()
	case r.Status == client.HostUnreachable:
		return theme.Err()
	}
	return theme.Text4()
}

func loadColor(r client.HostReport) s.Color {
	frac := min(r.Load1/float64(r.Cores), 1)
	switch {
	case frac >= 0.9:
		return theme.Err()
	case frac >= 0.7:
		return theme.Text2()
	}
	return theme.Text4()
}

func statusWord(r client.HostReport, busy string) string {
	switch busy {
	case "start":
		return locales.HostStarting()
	case "install":
		return locales.HostInstallingShort()
	case "update":
		return locales.HostUpdating(r.Host)
	}
	switch r.Status {
	case client.HostUp:
		return locales.HostStatusUp()
	case client.HostConnecting, "":
		return locales.StatusConnecting()
	case client.HostReconnecting:
		return locales.HostStatusReconnecting()
	case client.HostNoDaemon:
		return locales.HostStatusNoDaemon()
	case client.HostNoTuios:
		return locales.HostStatusNoTuios()
	case client.HostIncompatible:
		return locales.HostStatusOtherVersion()
	case client.HostSignIn:
		return locales.HostStatusSignIn()
	}
	return locales.HostStatusUnreachable()
}

func summary(r client.HostReport) string {
	if r.Status != client.HostUp {
		return ""
	}
	var parts []string
	if v := r.DaemonVersion; v != "" {
		parts = append(parts, "tuios "+v)
	}
	if r.RTTMillis > 0 {
		parts = append(parts, fmt.Sprintf("%d ms", r.RTTMillis))
	}
	if r.Sessions > 0 {
		parts = append(parts, locales.HostSessions(r.Sessions))
	}
	return strings.Join(parts, " · ")
}

func problem(r client.HostReport, busy string) string {
	switch busy {
	case "start":
		return locales.HostStartingOn(r.Host)
	case "install":
		return locales.HostInstalling(r.Host)
	case "update":
		return locales.HostUpdating(r.Host)
	}
	switch r.Status {
	case client.HostUp, client.HostConnecting, "":
		return ""
	}
	t := r.Reason
	if r.Status == client.HostUnreachable && r.Detail != "" {
		t = r.Detail
	}
	if t == "" {
		t = statusWord(r, "")
	}
	return t
}

func tip(r client.HostReport) string {
	lines := []string{r.Host}
	if r.Addr != "" {
		lines[0] += " · " + r.Addr
	}
	if r.DaemonVersion != "" {
		lines = append(lines, locales.HostRunsTuios(r.DaemonVersion))
	}
	if r.LoadKnown() {
		lines = append(lines, locales.HostLoad(fmt.Sprintf("%.2f", r.Load1), r.Cores))
	}
	if r.Status != client.HostUp && r.Reason != "" {
		lines = append(lines, r.Reason)
	}
	if r.Detail != "" {
		lines = append(lines, r.Detail)
	}
	if r.Drops > 0 && r.DropReason != "" {
		lines = append(lines, locales.HostLastDrop(r.DropReason))
	}
	if r.Queued > 0 {
		lines = append(lines, locales.HostQueued(r.Queued))
	}
	return strings.Join(lines, "\n")
}

func rawReason(t string) bool {
	return strings.Contains(t, ": ") || strings.Contains(t, "\n") || strings.Contains(t, "exit status")
}

func plainReason(raw, word string) string {
	l := strings.ToLower(raw)
	switch {
	case strings.Contains(l, "command not found") || strings.Contains(l, "not found") && strings.Contains(l, "tuios"):
		return locales.HostReasonNoTuios()
	case strings.Contains(l, "connection refused"):
		return locales.HostReasonRefused()
	case strings.Contains(l, "timed out") || strings.Contains(l, "no route to host"):
		return locales.HostReasonTimeout()
	case strings.Contains(l, "permission denied") || strings.Contains(l, "host key"):
		return locales.HostReasonAuth()
	}
	return word
}
