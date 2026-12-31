// Package start is what guios2 shows to help a user begin: the start
// screen of an empty window, the tour of the first keys, and the list of
// keys.
package start

import (
	"embed"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

//go:embed icons/*.svg
var iconFiles embed.FS

func icon(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

var (
	iconTilly  = icon("tilly")
	iconPlus   = icon("lucide-plus")
	iconServer = icon("lucide-server")
	iconSearch = icon("lucide-search")
	iconClose  = icon("lucide-x")
)

// Deps are what the start screen, the tour and the keys list need.
type Deps struct {
	// Reg runs the actions of the buttons.
	Reg *actions.Registry
	// Config returns the tuios config, for the keys. It may return nil.
	Config func() *config.UserConfig
	// OS selects the platform format for shortcut labels ("darwin", "linux").
	// Empty uses runtime.GOOS.
	OS string
}

// Start holds the state of the tour and of the keys list.
type Start struct {
	d Deps
	// Step is the step of the tour shown, -1 when the tour is closed.
	Step *ui.Signal[int]
	// Help tells whether the keys list shows.
	Help  *ui.Signal[bool]
	query *ui.Signal[string]
}

// New returns the start screen, the tour and the keys list over d. It
// watches the actions d.Reg runs, for the tour.
func New(d Deps) *Start {
	st := &Start{d: d, Step: ui.NewSignal(-1), Help: ui.NewSignal(false), query: ui.NewSignal("")}
	d.Reg.Ran = st.saw
	return st
}

var (
	entriesOnce sync.Once
	entries     map[string]actions.Entry
)

func entry(id string) actions.Entry {
	entriesOnce.Do(func() {
		entries = map[string]actions.Entry{}
		for _, e := range actions.Catalog() {
			entries[e.ID] = e
		}
	})
	if e, ok := entries[id]; ok {
		return e
	}
	return actions.Entry{ID: id, Title: actions.TitleOf(id)}
}

func (st *Start) run(id string) { st.d.Reg.Run(entry(id)) }

func (st *Start) keys(id string) string {
	cfg := st.d.Config()
	if cfg == nil {
		return ""
	}
	w, lead := actions.KeysFor(nil, cfg, entry(id), st.d.OS)
	if w != "" {
		return w
	}
	return lead
}

var (
	screenWrap = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, theme.PaneOuter, theme.PaneOuter, theme.PaneOuter))
	screen     = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(0),
		s.Radius(theme.PaneRadius), s.BorderWidth(1))
	mascot   = s.Of(s.Width(116), s.Height(116), s.MarginBottom(12))
	title    = s.Of(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
	sub      = s.Of(s.FontSize(13.5), s.TextColor(theme.Text2), s.MarginTop(8))
	buttons  = s.Of(s.Direction(s.Horizontal), s.Gap(10), s.MarginTop(22))
	hints    = s.Of(s.Direction(s.Horizontal), s.Gap(18), s.MarginTop(26), s.Align(s.Center))
	hintRow  = s.Of(s.Direction(s.Horizontal), s.Gap(7), s.Align(s.Center), s.Cursor(s.CursorPointer))
	keyCap   = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.Padding(2, 6), s.Radius(5), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.TextColor(theme.Text2), s.SingleLine(true))
	hintText = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3))
	btn      = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Padding(0, 16), s.Gap(8), s.Radius(8), s.Align(s.Center),
		s.FontSize(13.5), s.FontWeight(s.Semibold), s.NoShrink(true), s.Cursor(s.CursorPointer), s.BorderWidth(1))
	btnIcon = s.Of(s.Width(15), s.Height(15))
	btnKey  = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.Opacity(0.75), s.SingleLine(true))
)

// Screen shows the start screen: the mascot, what to do, a button for a
// new session and one to connect a machine, and the first keys.
func (st *Start) Screen() {
	ui.Column().Style(screenWrap).Children(func() {
		ui.Column().Style(screen, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
			win := ui.Current().Size()
			short := func() bool { return win.Get().Height < 440 }
			narrow := func() bool { return win.Get().Width < 700 }
			ui.Image(iconTilly).Style(mascot).Hidden(short)
			ui.Text("Start a session").Style(title)
			ui.Text("Choose New session to open a terminal on this computer.").Style(sub, s.TextAlign(s.Center)).Hidden(narrow)
			ui.Row().Style(buttons, s.Dynamic(func() s.Attr {
				if narrow() {
					return s.Of(s.Direction(s.Vertical), s.Align(s.Center), s.MarginTop(12))
				}
				return s.Attr{}
			})).Children(func() {
				st.button("New session", iconPlus, st.keys("session.new"), true, func() { st.run("session.new") })
				st.button("Connect to a machine", iconServer, "", false, func() { st.run("host.add") })
			})
			ui.Row().Style(hints).Hidden(func() bool { return narrow() || short() }).Children(func() {
				st.hint("palette.open", "Search")
				st.hint("project.open", "Open project")
				st.hint("settings.open", "Settings")
			})
		})
	})
}

func (st *Start) button(label string, ic *ui.SVG, keys string, primary bool, fn func()) {
	fill, ink := s.Of(s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text), theme.ButtonHover()), theme.Text
	if primary {
		fill, ink = s.Of(s.Background(theme.Accent), s.BorderColor(s.Transparent), s.TextColor(theme.AccentInk), theme.PrimaryHover()), theme.AccentInk
	}
	ui.ButtonBase().Style(btn, fill).Label(label).OnClick(fn).Children(func() {
		ui.Icon(ic).Style(btnIcon, s.TextColor(ink))
		ui.Text(label).Style(s.SingleLine(true))
		if keys != "" {
			ui.Text(keys).Style(btnKey)
		}
	})
}

func (st *Start) hint(id, label string) {
	ui.Row().Style(hintRow).Focusable().Role(ui.RoleButton).Label(label).OnClick(func() { st.run(id) }).Children(func() {
		if k := st.keys(id); k != "" {
			ui.Text(k).Style(keyCap)
		}
		ui.Text(label).Style(hintText)
	})
}
