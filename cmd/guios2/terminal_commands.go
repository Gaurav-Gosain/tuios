package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/locate"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/fileops"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/timemarks"
)

const (
	scrollbackFile = "scrollback.txt"
	runThenRemove  = `d=$1; shift; trap 'rm -rf -- "$d"' EXIT; trap 'exit 1' HUP INT TERM; "$@"`
)

func (a *app) wireTerminalCommands() {
	a.opens = newOpener()
	reg := a.ch.reg
	a.ch.locate = locate.New(locate.Deps{
		Dir: a.locateDir,
		Edit: func(path string, line int) {
			go a.sayErr(func() error { return a.openFileAt("", path, line) })
		},
		Notify: a.notify,
		Post:   a.postUI,
	})
	reg.Handle(a.ch.locate.Ask, "open_locate")
	reg.Handle(a.editScrollback, "edit_scrollback")
	reg.Handle(a.toggleTimeMarks, config.ActionToggleTimeMarks)
	reg.Handle(func() { a.useProfile(config.ProfileSimple) }, "use_simple_controls")
	reg.Handle(func() { a.useProfile(config.ProfileKeyboard) }, "use_keyboard_controls")
	a.panes.Hooks.OpenHere = a.openPathHere
	a.panes.Hooks.Shown = a.hintPanes
	a.panes.Hooks.Times = func(id string, done func([]timemarks.Mark, int)) {
		p := a.st.Pane(id)
		if p == nil {
			return
		}
		a.st.VerbRaw(p.Session, "time-marks", map[string]any{"window": id}, func(raw json.RawMessage, err error) {
			var got struct {
				Marks      []timemarks.Mark `json:"marks"`
				Scrollback int              `json:"scrollback"`
			}
			if err == nil && json.Unmarshal(raw, &got) == nil {
				a.postUI(func() { done(got.Marks, got.Scrollback) })
			}
		})
	}
}

func (a *app) sayErr(fn func() error) {
	if err := fn(); err != nil {
		a.postUI(func() { a.notify(actions.PlainErr(err)) })
	}
}

func (a *app) locateDir() (dir, why string) {
	sess, id := a.focused()
	if sess == nil {
		dir, _ = os.UserHomeDir()
		return dir, ""
	}
	if a.hostOf(id) != "" {
		return "", "The window runs on another machine. Find locations works on this machine."
	}
	if p := a.st.Pane(id); p != nil {
		dir = p.Data.Peek().Dir
	}
	if dir == "" {
		data := sess.Data.Peek()
		dir = data.WorkDir()
	}
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	return dir, ""
}

func (a *app) hostOf(id string) string {
	p := a.st.Pane(id)
	if p == nil {
		return ""
	}
	if h := p.Data.Peek().Host; h != "" {
		return h
	}
	return p.Host
}

func (a *app) hintPanes(id string, all bool) []term.Shown {
	shown, region := a.sh.Shown()
	at := slices.IndexFunc(shown, func(p shell.ShownPane) bool { return p.ID == id })
	if at < 0 {
		return nil
	}
	middle := func(r ui.Rect) (x, y float32) { return r.X + r.W/2, r.Y + r.H/2 }
	fx, fy := middle(shown[at].Box)
	far := func(p shell.ShownPane) float32 {
		x, y := middle(p.Box)
		return max(x-fx, fx-x) + max(y-fy, fy-y)
	}
	order := []shell.ShownPane{shown[at]}
	if all {
		order = slices.Clone(shown)
		slices.SortStableFunc(order, func(p, q shell.ShownPane) int {
			switch {
			case p.ID == id:
				return -1
			case q.ID == id:
				return 1
			}
			return int(far(p) - far(q))
		})
	}
	inside := func(r ui.Rect, p ui.Point) bool { return p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H }
	var out []term.Shown
	for _, p := range order {
		out = append(out, term.Shown{ID: p.ID, Covered: func(at ui.Point) bool {
			return !inside(region, at) || slices.ContainsFunc(shown, func(q shell.ShownPane) bool { return q.Layer > p.Layer && inside(q.Box, at) })
		}})
	}
	return out
}

func (a *app) place() [3]string {
	id := a.st.Selected.Get()
	sess := a.st.Session(id)
	if sess == nil {
		return [3]string{id}
	}
	focus := sess.Focus.Get()
	if box := a.st.Session(sess.Box.Get()); box != nil {
		focus = box.Focus.Get()
	}
	return [3]string{id, strconv.Itoa(sess.Workspace.Get()), focus}
}

func (a *app) toggleTimeMarks() {
	on := !a.panes.TimeMarks()
	a.panes.ShowTimeMarks(on)
	if on {
		a.notify("Time marks are on. Point at a time to see the date.")
		return
	}
	a.notify("Time marks are off.")
}

func (a *app) editScrollback() {
	sess, id := a.focused()
	p := a.st.Pane(id)
	if sess == nil || p == nil {
		a.notify("No window is open. Open a window to edit its scrollback.")
		return
	}
	if a.hostOf(id) != "" {
		a.notify("The window runs on another machine. Edit the scrollback works for windows of this machine.")
		return
	}
	if runtime.GOOS == "windows" {
		a.notify("guios can not edit the scrollback on Windows. Use Scrollback to read and copy it.")
		return
	}
	argv, err := fileops.EditorArgv(a.cfg.Appearance.Sidebar.Editor)
	if err != nil {
		a.notify("tuios can not read the File editor command. Change it in the settings.")
		return
	}
	up := 0
	if t := a.panes.Pane(id).Terminal(); t != nil {
		view := t.Viewport()
		up = view.Total - view.Rows - view.Top
	}
	a.st.VerbRaw(p.Session, "capture-pane", map[string]any{"window": id, "source": "recent"}, func(raw json.RawMessage, err error) {
		a.sayErr(func() error {
			if err != nil {
				return err
			}
			dir, line, err := writeScrollback(raw, up)
			if err != nil {
				return err
			}
			command := append([]string{"sh", "-c", runThenRemove, "sh", dir}, fileops.EditorCommand(argv, filepath.Join(dir, scrollbackFile), line)...)
			if err := a.runInWindow("", scrollbackFile, command); err != nil {
				_ = os.RemoveAll(dir)
				return err
			}
			return nil
		})
	})
}

func writeScrollback(raw json.RawMessage, up int) (dir string, line int, err error) {
	var got struct {
		Content     string `json:"content"`
		HistoryRows int    `json:"history_rows"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return "", 0, errors.New("tuios can not read the scrollback")
	}
	if dir, err = os.MkdirTemp("", "tuios-scrollback-"); err != nil {
		return "", 0, fmt.Errorf("tuios can not make a file for the editor: %w", err)
	}
	text := vt.StripKittyPlaceholders(got.Content)
	if err := os.WriteFile(filepath.Join(dir, scrollbackFile), []byte(text), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", 0, fmt.Errorf("tuios can not write the scrollback to a file: %w", err)
	}
	return dir, min(max(got.HistoryRows-up+1, 1), max(textRows(text), 1)), nil
}

func textRows(text string) int {
	n := 0
	for _, r := range text {
		if r == '\n' {
			n++
		}
	}
	if text != "" && text[len(text)-1] != '\n' {
		n++
	}
	return n
}

func (a *app) useProfile(name string) {
	if name != config.ProfileSimple {
		a.saveProfile(name, nil, "")
		return
	}
	go func() {
		var set []config.ProfileOverride
		if at, err := config.GetConfigPath(); err == nil {
			set, _ = config.SimpleOverrides(at)
		}
		a.postUI(func() {
			if len(set) == 0 {
				a.saveProfile(name, nil, "")
				return
			}
			n := len(set)
			var rows []string
			for _, o := range set {
				rows = append(rows, o.Label+" ("+o.Key()+")")
			}
			a.ch.asker.Ask(dialog.Ask{
				Title:  "Use the Simple values?",
				Detail: "Your config file sets these. They stay in use instead of the Simple values:",
				List:   rows, After: "Choose \"Use the Simple values\" to remove these settings from your file.",
				Cancel: "Cancel", Action: "Keep my settings",
				Run: func() {
					a.saveProfile(name, nil, fmt.Sprintf("Simple controls are on. %d of your settings stay in use.", n))
				},
				Other: "Use the Simple values",
				RunOther: func() {
					a.saveProfile(name, set, fmt.Sprintf("Simple controls are on. tuios removed %d %s from the config file.", n, plural.Word(n, "setting", "settings")))
				},
			})
		})
	}()
}

func (a *app) saveProfile(name string, remove []config.ProfileOverride, note string) {
	if note == "" {
		note = "Keyboard controls are on."
		if name == config.ProfileSimple {
			note = "Simple controls are on."
		}
	}
	go func() {
		saved, err := writeProfile(name, remove)
		if saved != "" {
			note += " " + saved
		}
		a.postUI(func() {
			if err != nil {
				a.notify("The choice was not saved: " + actions.PlainErr(err))
				return
			}
			a.ch.reload()
			a.notify(note)
		})
	}()
}

func writeProfile(name string, remove []config.ProfileOverride) (note string, err error) {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return "", err
	}
	cfg.Profile = ""
	if name == config.ProfileSimple {
		cfg.Profile = config.ProfileSimple
	}
	write, err := config.RenderProfileChoice(cfg, func() []error { return nil })
	if err != nil {
		return "", err
	}
	if _, err := write(); err != nil || len(remove) == 0 {
		return "", err
	}
	at, err := config.GetConfigPath()
	if err != nil {
		return "", err
	}
	wrote, err := config.RemoveConfigKeys(at, remove)
	return wrote.Message(), err
}
