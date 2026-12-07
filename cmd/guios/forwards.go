package main

import (
	"bufio"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type fwdPhase uint8

const (
	fwdStarting fwdPhase = iota
	fwdOpen
	fwdStopping
	fwdEnded
)

const fwdW = 600

type portForward struct {
	host  string
	port  int
	local int
	addr  string
	state fwdPhase
	err   string
	hold  io.Closer
}

type fwdState struct {
	open   bool
	query  string
	index  int
	list   ui.ListState
	reveal bool
	key    ui.Key
	all    []*portForward
}

type fwdTail struct {
	mu sync.Mutex
	b  []byte
}

func (t *fwdTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *fwdTail) reason() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	for line := range strings.Lines(string(t.b)) {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "Error:"))
		if line != "" && !strings.HasPrefix(line, "Forwarding ") {
			return line
		}
	}
	return ""
}

func fwdParse(q string) (host string, port, local int, ok bool) {
	f := strings.Fields(q)
	if len(f) == 0 || len(f) > 2 {
		return "", 0, 0, false
	}
	host, p, cut := strings.Cut(f[0], ":")
	port, err := strconv.Atoi(p)
	if !cut || host == "" || err != nil || port < 1 || port > 65535 {
		return "", 0, 0, false
	}
	local = -1
	if len(f) == 2 {
		if local, err = strconv.Atoi(f[1]); err != nil || local < 0 || local > 65535 {
			return "", 0, 0, false
		}
	}
	return host, port, local, true
}

func (a *App) fwdMachines() []string {
	var names []string
	for _, h := range a.hosts[1:] {
		names = append(names, h.name)
	}
	return names
}

func (a *App) openForwards() {
	if a.fw.open {
		return
	}
	a.fw.open, a.fw.query, a.fw.index, a.fw.reveal = true, "", max(len(a.fw.all)-1, 0), true
}

func (a *App) startForward(host string, port, local int) {
	args := []string{"forward", host + ":" + strconv.Itoa(port), "--until-stdin-closes"}
	if local >= 0 {
		args = append(args, "--local", strconv.Itoa(local))
	}
	f := &portForward{host: host, port: port, local: local}
	a.fw.all = append(a.fw.all, f)
	a.fw.index, a.fw.reveal = len(a.fw.all)-1, true
	errs := &fwdTail{}
	cmd := childproc.Command(cli.Tuios, args...)
	cmd.Stderr = errs
	hold, err := cmd.StdinPipe()
	var out io.ReadCloser
	if err == nil {
		out, err = cmd.StdoutPipe()
	}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		f.state, f.err = fwdEnded, err.Error()
		return
	}
	f.hold = hold
	go func() {
		sc := bufio.NewScanner(out)
		if sc.Scan() {
			addr := strings.TrimSpace(sc.Text())
			a.update(func() {
				if f.state == fwdStarting {
					f.addr, f.state = addr, fwdOpen
				}
			})
		}
		_, _ = io.Copy(io.Discard, out)
		werr := cmd.Wait()
		a.update(func() {
			stopped := f.state == fwdStopping
			f.state = fwdEnded
			f.signal()
			if stopped {
				a.dropForward(f)
				return
			}
			if f.err = errs.reason(); f.err == "" && werr != nil {
				f.err = werr.Error()
			}
		})
	}()
}

func (f *portForward) signal() {
	if f.hold != nil {
		_ = f.hold.Close()
		f.hold = nil
	}
}

func (a *App) stopForward(f *portForward) {
	switch f.state {
	case fwdEnded:
		a.dropForward(f)
	case fwdStarting, fwdOpen:
		f.state = fwdStopping
		f.signal()
	}
}

func (a *App) stopAllForwards() {
	for _, f := range a.fw.all {
		f.signal()
	}
}

func (a *App) dropForward(f *portForward) {
	for i, g := range a.fw.all {
		if g == f {
			a.fw.all = append(a.fw.all[:i], a.fw.all[i+1:]...)
			break
		}
	}
	a.fw.index = min(a.fw.index, max(len(a.fw.all)-1, 0))
}

func (a *App) fwdRowKey(k ui.Key) {
	if len(a.fw.all) == 0 {
		return
	}
	f := a.fw.all[min(a.fw.index, len(a.fw.all)-1)]
	switch k {
	case ui.KeyC:
		if f.addr != "" && f.state == fwdOpen {
			a.copyText, a.copyNote = f.addr, locales.FwdCopied(f.addr)
		}
	case ui.KeyD:
		a.stopForward(f)
	}
}

func (a *App) forwardsView(c *ui.Context, pal *palette) {
	if !a.fw.open {
		return
	}
	n := len(a.fw.all)
	a.fw.index = min(max(a.fw.index, 0), max(n-1, 0))
	machines := a.fwdMachines()
	host, port, local, parsed := fwdParse(a.fw.query)
	known := parsed && slices.Contains(machines, host)
	var open *portForward
	start := false
	ww, wh := c.Size()
	width := min(float32(fwdW), ww-2*sp4)
	label := locales.FwdLabel()
	ui.DialogBase(c.Key("forwards"), &a.fw.open, func(backdrop, panel ui.Element) {
		dialogMotion(backdrop, panel, pal.overlay)
		backdrop.Justify(ui.Start).Padding(max(wh*0.12, 40), 0, 0, 0)
		floating(panel.Width(width).MaxHeight(min(480, wh*0.7)).Radius(rSheet).Background(pal.popover), pal).Clip().Label(label)
		ui.Row(c).Height(44).Shrink(0).Padding(0, sp4).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, globeIcon).Size(16, 16).TextColor(pal.textMuted).Shrink(0)
			in := ui.TextInputBase(c.Key("q"), &a.fw.query).Grow(1).MinWidth(0).FontSize(fsProse).Placeholder(locales.FwdPlaceholder()).AutoFocus().Label(locales.FwdPlaceholder())
			switch {
			case c.Shortcut(0, ui.KeyDown) || c.Shortcut(ui.Ctrl, ui.KeyN):
				if n > 0 {
					a.fw.index, a.fw.reveal = (a.fw.index+1)%n, true
				}
			case c.Shortcut(0, ui.KeyUp) || c.Shortcut(ui.Ctrl, ui.KeyP):
				if n > 0 {
					a.fw.index, a.fw.reveal = (a.fw.index+n-1)%n, true
				}
			}
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != ui.Ctrl || k.Key != ui.KeyC && k.Key != ui.KeyD {
					return false
				}
				a.fw.key = k.Key
				a.win.Invalidate()
				return true
			})
			if k := a.fw.key; k != 0 {
				a.fw.key = 0
				a.defer_(func() { a.fwdRowKey(k) })
			}
			if in.Submitted() || c.Shortcut(0, ui.KeyEnter) {
				switch {
				case known:
					start = true
				case !parsed && n > 0 && a.fw.all[a.fw.index].state == fwdOpen:
					open = a.fw.all[a.fw.index]
				}
			}
		})
		ui.Box(c).Height(1).Shrink(0).Background(pal.divider)
		note, noteCol := "", pal.textMuted
		switch {
		case len(machines) == 0:
			note = locales.FwdNoMachine()
		case known && local >= 0:
			note = locales.FwdWillStartLocal(strconv.Itoa(port), host, strconv.Itoa(local))
		case known:
			note = locales.FwdWillStart(strconv.Itoa(port), host)
		case parsed:
			note, noteCol = locales.FwdUnknownHost(host), pal.dangerText
		case n == 0:
			note = locales.FwdHow()
		}
		if note != "" {
			ui.Text(c, note).FontSize(fsBody).TextColor(noteCol).Padding(14, 18).MaxLines(3)
		}
		if n > 0 {
			ls := &a.fw.list
			if a.fw.reveal {
				ls.ScrollIntoView(a.fw.index)
				a.fw.reveal = false
			}
			ui.List(c.Key("rows"), ls, n, func(i int) {
				if f := a.fwdListRow(c, pal, i); f != nil {
					open = f
				}
			}).Grow(1).MinHeight(0).Padding(6, 6, 6, 6)
		}
		ui.Box(c).Height(1).Shrink(0).Background(pal.divider)
		a.fwdFoot(c, pal, machines, known)
	})
	switch {
	case start:
		a.fw.query = ""
		a.startForward(host, port, local)
	case open != nil:
		a.openExternal("http://" + open.addr)
	case !a.fw.open:
		a.focusTerminal()
	}
}

func (a *App) fwdListRow(c *ui.Context, pal *palette, i int) *portForward {
	f := a.fw.all[i]
	target := f.host + ":" + strconv.Itoa(f.port)
	row := ui.Row(c.Key(i)).Height(hRow+4).Padding(0, 10).Gap(10).AlignItems(ui.Center).Radius(rRow).Label(locales.FwdLabel() + ": " + target)
	switch {
	case i == a.fw.index:
		row.Background(pal.rowSelected)
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	var open *portForward
	if row.Clicked() {
		if (i == a.fw.index || row.DoubleClicked()) && f.state == fwdOpen {
			open = f
		}
		a.fw.index = i
	}
	row.Children(func() {
		ui.Icon(c, globeIcon).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
		oneLine(c, target, fsBody, wMedium).TextColor(pal.text).Shrink(0)
		detail := f.addr
		switch {
		case f.state == fwdEnded:
			detail = f.err
		case detail == "" && f.local >= 0:
			detail = locales.FwdLocalPort(strconv.Itoa(f.local))
		}
		oneLine(c, detail, fsSmall, 0).TextColor(pal.textMuted).Shrink(1).MinWidth(0)
		ui.Spacer(c)
		word, col := locales.FwdStarting(), pal.textFaint
		switch f.state {
		case fwdOpen:
			word, col = locales.FwdOpen(), pal.textMuted
		case fwdStopping:
			word = locales.FwdStopping()
		case fwdEnded:
			word, col = locales.FwdFailed(), pal.dangerText
		}
		oneLine(c, word, fsSmall, wMedium).TextColor(col).Shrink(0)
	})
	return open
}

func (a *App) fwdFoot(c *ui.Context, pal *palette, machines []string, known bool) {
	ui.Row(c.Key("foot")).Height(34).Shrink(0).Padding(0, sp4).Gap(sp3).AlignItems(ui.Center).Children(func() {
		hint := func(keys, what string) {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				kbd(c, pal, keys)
				oneLine(c, what, fsSmall, 0).TextColor(pal.textFaint)
			})
		}
		var f *portForward
		if len(a.fw.all) > 0 {
			f = a.fw.all[a.fw.index]
		}
		switch {
		case known:
			hint("↵", locales.FwdHintStart())
		case f != nil && f.state == fwdOpen:
			hint("↵", locales.FwdHintOpen())
		}
		if f != nil && f.state == fwdOpen {
			hint(glyphs("Ctrl+C"), locales.FwdHintCopy())
		}
		switch {
		case f != nil && f.state == fwdEnded:
			hint(glyphs("Ctrl+D"), locales.FwdHintRemove())
		case f != nil && f.state != fwdStopping:
			hint(glyphs("Ctrl+D"), locales.FwdHintStop())
		}
		ui.Spacer(c)
		if len(machines) > 0 {
			oneLine(c, locales.FwdMachines(strings.Join(machines, ", ")), fsSmall, 0).TextColor(pal.textFaint).Shrink(1).MinWidth(0)
		}
	})
}
