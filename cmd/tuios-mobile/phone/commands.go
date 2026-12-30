package phone

import (
	"math"
	"slices"
	"strings"
	"unicode"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) openCommands(r Route) {
	v := a.viewIn(r)
	if v == nil || a.viewOnly(r.Machine) {
		return
	}
	a.shutTray()
	a.term.bar.target = v
	a.term.bar.commands.Set(true)
}

func validCommand(cmd string) bool {
	return strings.TrimSpace(cmd) != "" && !strings.ContainsFunc(cmd, unicode.IsControl)
}

func (a *App) changeCommand(old, cmd string) {
	a.setSettings(func(x *Settings) {
		list := slices.Clone(x.Commands)
		if old != "" {
			list = slices.DeleteFunc(list, func(c string) bool { return c == old })
		}
		if validCommand(cmd) && !slices.Contains(list, cmd) {
			list = slices.Insert(list, 0, cmd)
		}
		x.Commands = list
	})
}

func (a *App) commandList() {
	v := a.term.bar.target
	if v == nil {
		return
	}
	value, editing := ui.NewSignal(""), ui.NewSignal("")
	clear := func() { value.Set(""); editing.Set("") }
	save := func() {
		if cmd := value.Peek(); validCommand(cmd) {
			a.changeCommand(editing.Peek(), cmd)
			clear()
		}
	}
	txt(inWords(a.paneName(v.r), v.r.Session, v.r.Machine), font.Name, tone.Text2)
	column(s.Gap(10)).Children(func() {
		input := pill("Command", "Enter a command", value).ReturnKey(ui.ReturnDone).OnSubmit(save)
		input.Style(s.Font(MonoFont))
		ui.Show(func() bool { return value.Get() != "" && !validCommand(value.Get()) }, func() {
			txt("Enter one line without control characters.", font.Line, tone.Err)
		}, func() {
			txt("This device saves commands as plain text. Omit passwords and keys.", font.Line, tone.Text2)
		})
		row(s.Gap(8)).Children(func() {
			ui.Show(func() bool { return editing.Get() != "" }, func() {
				button("Cancel", lookPlain, clear)
			})
			button("Save", lookMain, save).Style(s.Grow(1)).Disabled(func() bool { return !validCommand(value.Get()) })
		})
		list := ui.NewMemoFunc(func() []string { a.on(); return a.Settings().Commands }, slices.Equal)
		ui.For(list, func(cmd string) string { return cmd }, func(cmd string) {
			column(s.Radius(16), s.Padding(12), s.Background(tone.Well), s.Gap(8)).Children(func() {
				mono(cmd, font.Command, tone.Text).Style(s.Padding(4))
				row(s.Gap(4), s.Wrap(true)).Children(func() {
					iconButton("pencil", "Edit "+cmd, func() { editing.Set(cmd); input.ReplaceText(0, math.MaxInt, cmd); input.Focus() }).Style(s.Size(s.Px(touch)))
					iconButton("trash-2", "Remove "+cmd, func() {
						a.dialog.Set(&dialog{title: "Remove this command?", note: cmd, ok: "Remove", risky: true, submit: func(string) {
							if editing.Peek() == cmd {
								clear()
							}
							a.changeCommand(cmd, "")
						}})
					}).Style(s.Size(s.Px(touch)))
					button("Insert", lookPlain, func() { a.sendCommand(v, cmd, false) }).Style(s.Padding(8, 14), s.MinHeight(touch), s.Grow(1))
					button("Run", lookPlain, func() { a.sendCommand(v, cmd, true) }).Style(s.Padding(8, 14), s.MinHeight(touch), s.Grow(1))
				})
			})
		})
	})
}

func (a *App) sendCommand(v *paneView, cmd string, run bool) {
	if !a.term.bar.commands.Peek() || a.term.bar.target != v {
		return
	}
	a.term.bar.commands.Set(false)
	if !validCommand(cmd) || !a.canSend(v) {
		a.say("Cannot send the command. Check the pane and try again.", nil)
		return
	}
	t := v.p.Term()
	t.ClearSelection()
	t.ScrollToBottom()
	data := t.Paste(cmd)
	if run {
		data = append(data, '\r')
	}
	v.send(data)
}

func (a *App) canSend(v *paneView) bool {
	if v == nil || a.viewIn(v.r) != v || !v.isChosen() || v.ps.look || a.viewOnly(v.r.Machine) {
		return false
	}
	h := v.p.health()
	return ui.Untrack(a.machineIn(v.r.Machine)).Up() && !h.closed && h.err == "" && h.refusal == ""
}
