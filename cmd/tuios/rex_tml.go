package main

import (
	"bytes"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/cli"
	"tuios.dev/ui/cli/term"
)

type rexTML struct {
	app     *cli.App
	input   term.Host
	wake    chan struct{}
	timer   *time.Timer
	message string
	paste   []byte
}

func (v *rexBlockView) isTML() bool { return v.doc != nil && v.doc.tml != nil }

func (p *rexPlugin) needsAgents() bool {
	for _, v := range p.views {
		if !v.isTML() && (v.doc == nil || v.doc.panel == nil || v.doc.panel.agents()) {
			return true
		}
	}
	return false
}

func (a *rexTML) reset() {
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if a.app != nil {
		a.app.Close()
		a.app = nil
	}
	a.message = ""
	a.paste = nil
}

func (a *rexTML) notify() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (v *rexBlockView) followTML(d *rexDocument) {
	a := d.tml
	for {
		select {
		case <-d.stop:
			return
		case <-a.wake:
			select {
			case <-d.stop:
				return
			case v.feed <- func() {
				if a.app != nil {
					a.app.Update(ui.Event{})
					v.draw()
				}
			}:
			}
		}
	}
}

func (v *rexBlockView) drawTML() {
	d, f := v.doc, v.frame
	a := d.tml
	a.input.Frame = f
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if d.problem == "" && d.source != nil && a.app == nil && a.message == "" {
		app, err := cli.OpenApp(d.File, d.source, f.Theme, a.notify)
		if err != nil {
			a.message = "Check the TML file. " + plainLine(err.Error())
		} else {
			a.app = app
		}
	}
	if a.app != nil {
		a.app.Draw(f)
		if at, _, ok := f.End(); ok {
			a.timer = time.AfterFunc(time.Until(at), a.notify)
		}
		return
	}
	msg := a.message
	if d.problem != "" {
		msg = d.problem
	}
	for i, s := range cellstr.Wrap(msg, max(1, f.Buf.W-4), cellstr.WrapOptions{}) {
		v.text(2, 2+i, f.Buf.W-4, s, v.bold)
	}
}

func (v *rexBlockView) tmlInput(data []byte) {
	a := v.doc.tml
	var decoder uv.EventDecoder
	for len(data) > 0 {
		var ev ui.Event
		if a.paste != nil {
			a.paste = append(a.paste, data...)
			text, ok := bytes.CutSuffix(a.paste, []byte("\x1b[201~"))
			if !ok {
				return
			}
			ev = ui.Event{Kind: ui.PasteEvent, Text: string(text)}
			a.paste = nil
			data = nil
		} else {
			n, raw := decoder.Decode(data)
			if n <= 0 {
				return
			}
			data = data[n:]
			if _, ok := raw.(uv.PasteStartEvent); ok {
				a.paste = []byte{}
				continue
			}
			var ok bool
			ev, ok = a.input.Input(raw)
			if !ok {
				continue
			}
		}
		if a.app == nil {
			if ev.Is("enter") || ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && ev.Mouse.Button == ui.Left {
				a.message = ""
				v.draw()
			}
			return
		}
		a.app.Update(ev)
		if done, value, has := a.app.Done(); done {
			a.reset()
			a.message = "App closed. Press Enter to open it again."
			if has {
				raw, _ := jsonx.Marshal(value)
				a.message = plainLine(string(raw)) + "  " + a.message
			}
			v.draw()
			return
		}
	}
	v.draw()
}
