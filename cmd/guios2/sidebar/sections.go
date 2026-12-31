package sidebar

import (
	"os"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/dockengine"
)

// Section names, in the order appearance.sidebar.sections stacks them.
const (
	SectionAgents   = "agents"
	SectionFiles    = "files"
	SectionSessions = "sessions"
	SectionCustom   = config.SidebarSectionCustom
)

var defaultOrder = []string{SectionAgents, SectionFiles, SectionSessions}

// Order returns the sections appearance.sidebar.sections stacks, in order,
// each once. The default and an empty value give agents, files, sessions.
func Order(src string) []string {
	if strings.TrimSpace(src) == "" || src == config.SidebarDefaultSections {
		return defaultOrder
	}
	var out []string
	for _, e := range config.ParseSidebarSections(src) {
		name := e.Name
		switch name {
		case "terminals":
			name = SectionSessions
		case "git", config.SidebarSectionSpacer, config.SidebarSectionPane:
			continue
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return defaultOrder
	}
	return out
}

var (
	customLines = s.Of(s.Width(s.Fill), s.Padding(0, 10), s.Margin(0, 0, 6, 0), s.Gap(2), s.NoShrink(true))
	customLine  = s.Of(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
)

func (sb *Sidebar) sections() {
	order := ui.NewMemoFunc(func() []string {
		if sb.o.Sections == nil {
			return defaultOrder
		}
		return Order(sb.o.Sections.Get())
	}, slices.Equal)
	ui.DynamicOn(func() string { return strings.Join(order.Get(), ",") }, func(string) {
		for _, name := range order.Peek() {
			switch name {
			case SectionAgents:
				sb.inboxRow()
				sb.agentsRow()
			case SectionFiles:
				sb.filesRow()
				sb.reviewRow()
				sb.previewRow()
			case SectionSessions:
				sb.sessionsHeader()
				sb.sessionList()
				sb.endedSection()
				if sb.o.ShowWorkspaceMaps {
					workspaces.SidebarSection(sb.st, workspaces.Options{})
				}
				if sb.o.Hosts != nil {
					hosts.Section(sb.o.Hosts, hosts.Options{Settings: func() { sb.settings("hosts") }, OpenURL: func(url string) { ui.Current().OpenURL(url) }, OnCopyFile: sb.o.OnCopyFile, OnSelectHost: sb.o.OnSelectHost})
				}
			case SectionCustom:
				sb.customSection()
			}
		}
		if !slices.Contains(order.Peek(), SectionSessions) {
			ui.Box().Style(s.Grow(1))
		}
	})
}

func (sb *Sidebar) endedSection() {
	if sb.o.Ended == nil {
		return
	}
	ui.Dynamic(func() {
		all := sb.o.Ended.Get()
		if len(all) == 0 {
			return
		}
		showArch := sb.showArchived.Get()
		var active, archived []int
		for i, cv := range all {
			if cv.Archived {
				archived = append(archived, i)
			} else {
				active = append(active, i)
			}
		}
		ui.Row().Style(section).Children(func() {
			ui.Text("Ended").Style(secText, s.TextColor(theme.Text3))
			if len(archived) > 0 {
				lbl := "Archived"
				if showArch {
					lbl = "Hide archived"
				}
				ui.ButtonBase().Style(s.Padding(2, 6), s.Radius(4), s.FontSize(11), s.TextColor(theme.Text3), s.Cursor(s.CursorPointer)).
					Label("Toggle archived sessions").
					OnClick(func() { sb.showArchived.Set(!showArch) }).
					Children(func() { ui.Text(lbl) })
			}
		})
		draw := func(indices []int) {
			for _, idx := range indices {
				cv := all[idx]
				title := cv.Title
				if title == "" {
					title = cv.Name
				}
				if title == "" {
					title = cv.ID
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Padding(4, 10), s.Gap(6), s.Align(s.Center), s.Radius(6),
					s.Width(s.Fill), hover, s.Cursor(s.CursorPointer)).
					Focusable().Role(ui.RoleButton).Label("Resume ended " + title).
					OnClick(func() {
						if sb.o.OnResumeEnded != nil {
							sb.o.OnResumeEnded(cv)
						}
					}).Children(func() {
					ui.Text(title).Style(s.FontSize(12), s.TextColor(theme.Text2), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					if sb.o.OnArchiveEnded != nil {
						act := "Archive"
						if cv.Archived {
							act = "Restore"
						}
						ui.ButtonBase().Style(s.Padding(1, 5), s.Radius(4), s.FontSize(10.5), s.TextColor(theme.Text4), s.Cursor(s.CursorPointer)).
							Label(act + " " + title).
							OnClick(func() { sb.o.OnArchiveEnded(cv, !cv.Archived) }).
							Children(func() { ui.Text(act) })
					}
				})
			}
		}
		draw(active)
		if showArch {
			draw(archived)
		}
	})
}

func (sb *Sidebar) customSection() {
	if sb.o.Custom == nil {
		return
	}
	ui.DynamicOn(sb.o.Custom.Get, func(cfg config.SidebarCustomConfig) {
		if !cfg.HasCommand() {
			return
		}
		refresh, err := config.ParseSidebarCustomRefresh(cfg.Refresh)
		if err != nil {
			return
		}
		ui.Row().Style(section).Children(func() {
			ui.Text(cfg.ResolvedTitle()).Style(secText, s.TextColor(theme.Text3))
		})
		lines := sb.runCustom(cfg.Command, refresh)
		ui.Column().Style(customLines).Children(func() {
			ui.For(lines, func(l line) int { return l.n }, func(l line) {
				ui.Text(l.text).Style(customLine, s.TextColor(theme.Text2))
			})
		})
	})
}

type line struct {
	n    int
	text string
}

func (sb *Sidebar) runCustom(command string, refresh config.DockRefresh) *ui.Signal[[]line] {
	out := ui.NewSignalFunc[[]line](nil, slices.Equal)
	c := ui.Current()
	eng := dockengine.New([]*dockengine.Component{{
		Name: dockengine.RailComponent, Command: command, Refresh: refresh, MultiLine: true, Coalesce: true,
	}}, railFolder)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case u := <-eng.Updates():
				c.Post(func() {
					if changed, _ := eng.ApplyUpdate(u); changed {
						out.Set(splitLines(eng.Text(dockengine.RailComponent)))
					}
				})
			}
		}
	}()
	rail := ui.NewMemoFunc(sb.railContext, func(a, b dockengine.RailContext) bool { return a == b })
	last := ""
	ui.Effect(func() {
		ctx := rail.Get()
		eng.SetRailContext(ctx)
		if last != "" && ctx.PaneID != last {
			eng.Rerun(dockengine.RailComponent)
		}
		last = ctx.PaneID
	})
	eng.Start()
	ui.OnCleanup(func() {
		eng.Stop()
		close(stop)
	})
	return out
}

func splitLines(text string) []line {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	out := make([]line, len(parts))
	for i, p := range parts {
		out[i] = line{n: i, text: ansi.Strip(p)}
	}
	return out
}

func railFolder(ctx dockengine.RailContext) string {
	if ctx.Remote || ctx.PaneDir == "" {
		return ""
	}
	if st, err := os.Stat(ctx.PaneDir); err == nil && st.IsDir() {
		return ctx.PaneDir
	}
	return ""
}

func (sb *Sidebar) railContext() dockengine.RailContext {
	ctx := dockengine.RailContext{Width: (theme.SidebarWidth - 40) / 8, Height: 8}
	sess := sb.st.Session(sb.st.Selected.Get())
	if sess == nil {
		return ctx
	}
	ctx.PaneID = sess.Focus.Get()
	if p := sb.st.Pane(ctx.PaneID); p != nil {
		d := p.Data.Get()
		ctx.PaneDir = d.WorkDir()
	}
	return ctx
}
