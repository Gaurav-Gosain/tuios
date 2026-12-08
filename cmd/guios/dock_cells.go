package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/dockengine"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

type dockCells struct {
	eng     *dockengine.Engine
	stop    chan struct{}
	key     string
	names   []string
	session string
}

func dockCellComponents(d config.DockConfig) []*dockengine.Component {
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

func dockCellsKey(comps []*dockengine.Component) string {
	var b strings.Builder
	for _, c := range comps {
		fmt.Fprintf(&b, "%q %q %q %d %v\n", c.Name, c.Command, c.OnClick, c.MaxWidth, c.Refresh)
	}
	return b.String()
}

func (a *App) syncDockCells() {
	dc := &a.dockCells
	var comps []*dockengine.Component
	if a.set.DockCells {
		comps = dockCellComponents(a.set.Dock)
	}
	key := dockCellsKey(comps)
	if dc.eng != nil && dc.key != key {
		dc.eng.Stop()
		close(dc.stop)
		*dc = dockCells{}
	}
	if len(comps) == 0 {
		return
	}
	if dc.eng == nil {
		eng := dockengine.New(comps, nil)
		stop := make(chan struct{})
		names := make([]string, len(comps))
		for i, c := range comps {
			names[i] = c.Name
		}
		*dc = dockCells{eng: eng, stop: stop, key: key, names: names, session: "\x00"}
		go func() {
			for {
				select {
				case <-stop:
					return
				case u := <-eng.Updates():
					a.update(func() {
						if a.dockCells.eng != eng {
							return
						}
						changed, failed := eng.ApplyUpdate(u)
						if failed {
							short := strings.TrimPrefix(u.Name, config.DockCustomPrefix)
							if u.Exit > 0 {
								a.toast(locales.DockCellFailedExit(short, strconv.Itoa(u.Exit)))
							} else {
								a.toast(locales.DockCellFailed(short, u.Err))
							}
						}
						if (changed || failed) && a.win != nil {
							a.win.Invalidate()
						}
					})
				}
			}
		}()
	}
	name := ""
	if s := a.session(a.selected); s != nil && !a.hostOf(s.ID).remote() {
		name = a.sessionName(s.ID)
	}
	if name != dc.session {
		first := dc.session == "\x00"
		dc.session = name
		sock, _ := session.GetSocketPath()
		dc.eng.SetContext(name, sock, "")
		if first {
			dc.eng.Start()
		}
	}
}

func (a *App) dockStrip(c *ui.Context, pal *palette) {
	a.syncDockCells()
	dc := &a.dockCells
	if dc.eng == nil {
		return
	}
	shown := 0
	for _, name := range dc.names {
		if dc.eng.Text(name) != "" {
			shown++
		}
	}
	if shown == 0 {
		return
	}
	ui.Row(c.Key("dock-cells")).Wrap().Shrink(0).Gap(4).Padding(6, 12, 2, 12).AlignItems(ui.Center).Children(func() {
		for _, name := range dc.names {
			a.dockCell(c, pal, name)
		}
	})
}

func (a *App) dockCell(c *ui.Context, pal *palette, name string) {
	text := ansi.Strip(a.dockCells.eng.Text(name))
	if text == "" {
		return
	}
	comp, _ := a.dockCells.eng.Component(name)
	short := strings.TrimPrefix(name, config.DockCustomPrefix)
	clickable := strings.TrimSpace(comp.OnClick) != ""
	tip := short
	if clickable {
		tip = locales.DockCellRun(short)
	}
	b := ui.ButtonBase(c.Key("dock-"+name)).Height(hControlSm).Padding(0, 8, 0, 8).Radius(rRow).AlignItems(ui.Center).
		Background(pal.control).Label(short + ": " + text).Tooltip(tip).MinWidth(0)
	if clickable && b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Text(c, text).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0)
	})
	if clickable && b.Clicked() {
		a.runDockCellClick(name, comp.OnClick, 1)
	}
}

func (a *App) runDockCellClick(name, command string, button int) {
	eng := a.dockCells.eng
	if eng == nil {
		return
	}
	env := eng.CommandEnv(name, "TUIOS_CLICK_BUTTON="+strconv.Itoa(button))
	short := strings.TrimPrefix(name, config.DockCustomPrefix)
	go func() {
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = env
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = nil, &out
		err := cmd.Run()
		if err == nil {
			eng.Rerun(name)
			return
		}
		detail := err.Error()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			detail = locales.DockCellExit(strconv.Itoa(exit.ExitCode()))
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
			detail += ": " + ansi.Strip(last)
		}
		a.update(func() { a.toast(locales.DockCellClickFailed(short, detail)) })
	}()
}

func (a *App) stopDockCells() {
	if dc := &a.dockCells; dc.eng != nil {
		dc.eng.Stop()
		close(dc.stop)
		*dc = dockCells{}
	}
}
