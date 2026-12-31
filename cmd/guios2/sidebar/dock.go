package sidebar

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/dockengine"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

var (
	dockStrip = s.Of(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(4), s.Padding(6, 4, 2, 4), s.Align(s.Center), s.NoShrink(true))
	dockCell  = s.Of(s.Direction(s.Horizontal), s.Height(24), s.Padding(0, 8), s.Radius(6), s.Align(s.Center), s.MinWidth(0))
	dockText  = s.Of(s.FontSize(11), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
)

func dockComponents(d config.DockConfig) []*dockengine.Component {
	var comps []*dockengine.Component
	seen := map[string]bool{}
	for _, side := range []string{"left", "center", "right"} {
		for _, name := range d.DockList(side) {
			name = strings.TrimSpace(name)
			key, ok := strings.CutPrefix(name, config.DockCustomPrefix)
			if !ok || seen[name] {
				continue
			}
			spec, defined := d.Custom[key]
			if !defined || strings.TrimSpace(spec.Command) == "" {
				continue
			}
			seen[name] = true
			refresh, err := config.ParseDockRefresh(spec.Refresh)
			if err != nil {
				refresh = config.DockRefresh{Kind: config.DockRefreshOnce}
			}
			width := spec.MaxWidth
			if width <= 0 || width > config.DockCustomMaxWidthLimit {
				width = config.DockCustomDefaultMaxWidth
			}
			comps = append(comps, &dockengine.Component{Name: name, Command: spec.Command, OnClick: spec.OnClick, MaxWidth: width, Refresh: refresh})
		}
	}
	return comps
}

func dockKey(comps []*dockengine.Component) string {
	var b strings.Builder
	for _, c := range comps {
		fmt.Fprintf(&b, "%q %q %q %d %v\n", c.Name, c.Command, c.OnClick, c.MaxWidth, c.Refresh)
	}
	return b.String()
}

func (sb *Sidebar) dockCells() {
	if sb.o.Dock == nil {
		return
	}
	key := ui.NewMemo(func() string { return dockKey(dockComponents(sb.o.Dock())) })
	ui.DynamicOn(key.Get, func(string) {
		comps := dockComponents(ui.Untrack(sb.o.Dock))
		if len(comps) == 0 {
			return
		}
		sb.runDock(comps)
	})
}

func (sb *Sidebar) runDock(comps []*dockengine.Component) {
	c := ui.Current()
	eng := dockengine.New(comps, nil)
	texts := make(map[string]*ui.Signal[string], len(comps))
	for _, comp := range comps {
		texts[comp.Name] = ui.NewSignal("")
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case u := <-eng.Updates():
				c.Post(func() {
					changed, failed := eng.ApplyUpdate(u)
					if failed {
						short := strings.TrimPrefix(u.Name, config.DockCustomPrefix)
						if u.Exit > 0 {
							sb.notify(locales.DockCellFailedExit(short, strconv.Itoa(u.Exit)))
						} else {
							sb.notify(locales.DockCellFailed(short, u.Err))
						}
					}
					if t := texts[u.Name]; t != nil && (changed || failed) {
						t.Set(ansi.Strip(eng.Text(u.Name)))
					}
				})
			}
		}
	}()
	name := ui.NewMemo(func() string {
		if sess := sb.st.Session(sb.st.Selected.Get()); sess != nil {
			return sess.Name.Get()
		}
		return ""
	})
	sock, _ := session.GetSocketPath()
	started := false
	ui.Effect(func() {
		eng.SetContext(name.Get(), sock, "")
		if !started {
			started = true
			eng.Start()
		}
	})
	ui.OnCleanup(func() {
		eng.Stop()
		close(stop)
	})
	empty := ui.NewMemo(func() bool {
		for _, t := range texts {
			if t.Get() != "" {
				return false
			}
		}
		return true
	})
	ui.Row().Style(dockStrip).Hidden(empty.Get).Children(func() {
		for _, comp := range comps {
			sb.dockCell(eng, *comp, texts[comp.Name])
		}
	})
}

func (sb *Sidebar) dockCell(eng *dockengine.Engine, comp dockengine.Component, text *ui.Signal[string]) {
	short := strings.TrimPrefix(comp.Name, config.DockCustomPrefix)
	clickable := strings.TrimSpace(comp.OnClick) != ""
	tip := short
	attrs := []s.Attr{dockCell, s.Background(theme.Fill)}
	if clickable {
		tip = locales.DockCellRun(short)
		attrs = append(attrs, hover, s.Cursor(s.CursorPointer))
	}
	ui.Show(func() bool { return text.Get() != "" }, func() {
		cell := ui.Row().Style(attrs...).Label(func() string { return short + ": " + text.Get() }).Tooltip(tip)
		if clickable {
			cell.Focusable().Role(ui.RoleButton).OnClick(func() { sb.runDockClick(eng, comp.Name, comp.OnClick) })
		}
		cell.Children(func() {
			ui.Text(text.Get).Style(dockText, s.TextColor(theme.Text3))
		})
	})
}

func (sb *Sidebar) runDockClick(eng *dockengine.Engine, name, command string) {
	c := ui.Current()
	env := eng.CommandEnv(name, "TUIOS_CLICK_BUTTON=1")
	short := strings.TrimPrefix(name, config.DockCustomPrefix)
	go func() {
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = env
		var out strings.Builder
		cmd.Stderr = &out
		err := cmd.Run()
		if err == nil {
			eng.Rerun(name)
			return
		}
		detail := err.Error()
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			detail = locales.DockCellExit(strconv.Itoa(exit.ExitCode()))
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
			detail += ": " + ansi.Strip(last)
		}
		c.Post(func() { sb.notify(locales.DockCellClickFailed(short, detail)) })
	}()
}
