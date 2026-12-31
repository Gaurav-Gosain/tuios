package app

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

var a11yStateWords = map[string]string{
	"working":     "working",
	"needs_input": "needs input",
	"done":        "done",
	"errored":     "error",
	"idle":        "idle",
}

var a11yPanelNames = map[string]string{
	"palette":      "Commands",
	"help":         "Help",
	"settings":     "Settings",
	"inbox":        "Inbox",
	"launcher":     "Launcher",
	"navigator":    "Panes",
	"themepicker":  "Themes",
	"quit":         "Quit",
	"sessionclose": "Close session",
	"keybinds":     "Keys",
	"layout":       "Layouts",
	"goto":         "Go to",
}

func (m *OS) a11yTree() a11y.Tree {
	t := m.a11yChrome()
	t.Say = m.a11yNewMessages()
	m.a11yPaneText(&t)
	t.Away = !m.HostLooking()
	t.Own = !t.Away && m.a11yOwnsFocus(&t)
	return t
}

func (m *OS) a11yOwnsFocus(t *a11y.Tree) bool {
	n, _, ok := t.Find(t.Focus)
	if !ok {
		return false
	}
	if n.Role == a11y.RoleFrame {
		return !m.OverlayOwnsKeyboard()
	}
	if n.Role != a11y.RoleTerminal {
		return n.States.Has(a11y.Selected)
	}
	if m.pathPicker != nil && !m.pathPicker.visible {
		return true
	}
	w := m.GetFocusedWindow()
	return w != nil && w.Terminal != nil && !m.DrawsTML(w) && !m.OverlayOwnsKeyboard() && !m.quickLook.inside
}

func (m *OS) a11yChrome() a11y.Tree {
	t := a11y.Tree{Root: a11y.Node{ID: "app", Role: a11y.RoleApplication, Name: "tuios",
		Rect: a11y.Rect{W: m.GetRenderWidth(), H: m.GetRenderHeight()}}}
	shown := a11y.States(0).With(a11y.Enabled, a11y.Sensitive, a11y.Showing, a11y.Visible)
	frame := a11y.Node{ID: "frame", Role: a11y.RoleFrame, Name: m.a11yFrameName(), States: shown.With(a11y.Active), Rect: t.Root.Rect}
	focused := m.GetFocusedWindow()
	top, panel := m.topOverlayHit()
	menu, menuOpen := m.a11yMenu()
	guide := m.tourReads()
	if panel || menuOpen || guide {
		focused = nil
	}
	var panes []*terminal.Window
	for _, w := range m.Windows {
		if w != nil && w.Workspace == m.CurrentWorkspace && !w.Minimized {
			panes = append(panes, w)
		}
	}
	for i, w := range panes {
		name, path := m.a11yPaneName(w)
		r, visible := m.paneOnScreen(w)
		n := a11y.Node{ID: "pane:" + w.ID, Role: a11y.RoleTerminal, Name: name, Desc: path, States: shown.With(a11y.Focusable),
			Rect: a11y.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}}
		if !visible {
			n.States &^= a11y.States(0).With(a11y.Showing)
		}
		if len(panes) > 1 {
			n.Pos = "Pane " + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(panes))
		}
		if w == focused {
			n.States = n.States.With(a11y.Focused)
			t.Focus = n.ID
		}
		frame.Kids = append(frame.Kids, n)
	}
	if panel {
		raw := m.a11yRawReader()
		read := func(y, x0, x1 int) string { return a11yWords(raw(y, x0, x1)) }
		d := a11y.Node{ID: "panel:" + top.Kind, Role: a11y.RoleDialog, States: shown.With(a11y.Modal, a11y.Active, a11y.Focusable),
			Rect: a11y.Rect{X: top.OriginX, Y: top.OriginY, W: top.Geo.Width, H: top.Geo.Height}}
		d.Name = read(top.OriginY+top.Geo.TitleBar.Y0, top.OriginX+top.Geo.TitleBar.X0, top.OriginX+top.Geo.TitleBar.X1)
		if d.Name == "" {
			d.Name = a11yPanelNames[top.Kind]
		}
		if d.Name == "" {
			d.Name = top.Kind
		}
		t.Focus = d.ID
		for _, r := range top.Rows {
			x0 := r.Rect.X0
			if x0 == 0 {
				x0 = top.Geo.BodyX
			}
			x1 := r.Rect.X1
			if x1 <= x0 {
				x1 = top.Geo.BodyX + top.Geo.InnerWidth
			}
			item := a11y.Node{ID: d.ID + ":" + strconv.Itoa(r.Idx), Role: a11y.RoleListItem, States: shown.With(a11y.Selectable, a11y.Focusable),
				Rect: a11y.Rect{X: top.OriginX + x0, Y: top.OriginY + r.Rect.Y0, W: x1 - x0, H: max(r.Rect.Y1-r.Rect.Y0, 1)}}
			var key string
			item.Name, key = a11yRowParts(raw(top.OriginY+r.Rect.Y0, top.OriginX+x0, top.OriginX+x1))
			if key != "" {
				item.Desc = "shortcut " + key
			}
			if item.Name == "" {
				continue
			}
			if r.Focus {
				item.States = item.States.With(a11y.Selected)
				if !menuOpen {
					item.States = item.States.With(a11y.Focused)
				}
				t.Focus = item.ID
			}
			d.Kids = append(d.Kids, item)
		}
		if t.Focus == d.ID && !menuOpen {
			d.States = d.States.With(a11y.Focused)
		}
		frame.Kids = append(frame.Kids, d)
	}
	if menuOpen {
		t.Focus = menu.ID
		for _, row := range menu.Kids {
			if row.States.Has(a11y.Focused) {
				t.Focus = row.ID
			}
		}
		frame.Kids = append(frame.Kids, menu)
	}
	if guide {
		v := &m.tour.view
		s, r := &v.Steps[v.At], v.Rect()
		text := s.Text
		if s.Note != "" {
			text += " " + s.Note
		}
		card := a11y.Node{ID: "tour:" + strconv.Itoa(v.At), Role: a11y.RoleDialog, Name: s.Title,
			Desc:   strings.ReplaceAll(text, "`", "") + " Press Enter for the next step or Escape to skip.",
			Pos:    "Step " + strconv.Itoa(v.At+1) + " of " + strconv.Itoa(len(v.Steps)),
			States: shown.With(a11y.Modal, a11y.Active, a11y.Focusable, a11y.Focused), Rect: a11y.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}}
		t.Focus = card.ID
		frame.Kids = append(frame.Kids, card)
	}
	if t.Focus == "" {
		frame.Desc = "No pane is open"
		frame.States = frame.States.With(a11y.Focusable, a11y.Focused)
		t.Focus = frame.ID
	}
	t.Root.Kids = []a11y.Node{frame}
	return t
}

func (m *OS) a11yFrameName() string {
	if name := m.sessionTitle(m.SessionName); name != "" {
		return "tuios, " + name
	}
	return "tuios"
}

func (m *OS) a11yPaneName(w *terminal.Window) (name, path string) {
	if m.paneIsLocal(w) && !w.ProcessElsewhere() {
		path = w.CWD()
	}
	if path == "" {
		path = w.Cwd
	}
	if path == "" {
		path = a11yTitlePath(w.Title())
	}
	if w.CustomName != "" || m.DrawsTML(w) {
		name = paneName(w, &m.Settings)
	} else {
		prog := ""
		if w.ForegroundCmd != "" {
			prog = strings.ToLower(filepath.Base(w.ForegroundCmd))
		} else if w.Host == "" {
			if m.a11yShell == "" {
				m.a11yShell = m.navClientShell()
			}
			prog = m.a11yShell
		}
		dir := ""
		if path != "" {
			dir = filepath.Base(path)
		}
		switch {
		case prog != "" && dir != "":
			name = prog + " in " + dir
		case prog != "":
			name = prog
		case dir != "":
			name = dir
		default:
			name = paneName(w, &m.Settings)
		}
	}
	if name == "" {
		name = "Pane " + strconv.Itoa(m.workspacePosition(w))
	}
	state, _ := m.railAgentState(w.ID, w.AgentState, w.AgentCompletionSeq)
	if word := a11yStateWords[state]; word != "" {
		name += ", " + word
	}
	return name, path
}

func a11yTitlePath(title string) string {
	if i := strings.LastIndexByte(title, ':'); i >= 0 {
		title = title[i+1:]
	}
	title = strings.TrimSpace(title)
	if strings.HasPrefix(title, "/") || strings.HasPrefix(title, "~") {
		return title
	}
	return ""
}

func (m *OS) a11yNewMessages() []string {
	live := make(map[string]bool, len(m.Notifications))
	var out []string
	for _, n := range m.Notifications {
		live[n.ID] = true
		if !m.a11yHeard[n.ID] {
			out = append(out, n.Message)
		}
	}
	m.a11yHeard = live
	return out
}

func (m *OS) a11yRawReader() func(y, x0, x1 int) string {
	if c := m.renderCanvas; m.screen != nil && c != nil {
		return func(y, x0, x1 int) string {
			if y < 0 || y >= c.H {
				return ""
			}
			var b strings.Builder
			for x := max(x0, 0); x < min(x1, c.W); x++ {
				cl := c.At(x, y)
				switch {
				case cl.Width == 0:
				case cl.Flags&kcell.FlagCluster != 0:
					b.WriteString(c.Tab.ClusterOf(cl.Rune))
				case cl.Rune == 0:
					b.WriteByte(' ')
				default:
					b.WriteRune(rune(cl.Rune))
				}
			}
			return b.String()
		}
	}
	lines := strings.Split(string(m.cachedViewContent), "\n")
	return func(y, x0, x1 int) string {
		if y < 0 || y >= len(lines) || x1 <= x0 {
			return ""
		}
		return ansi.Strip(ansi.Cut(lines[y], x0, x1))
	}
}

func a11yWords(s string) string {
	f := strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r >= 0x2500 && r <= 0x259f || r == '‹' || r == '›' || unicode.Is(unicode.Co, r)
	})
	for len(f) > 0 && strings.IndexFunc(f[0], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		f = f[1:]
	}
	return strings.Join(f, " ")
}

var a11yGap = lazyre.New(`\s{2,}`)

func a11yRowParts(raw string) (name, key string) {
	var parts []string
	for _, p := range a11yGap().Split(strings.TrimSpace(raw), -1) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if n := len(parts); n >= 2 && a11yIsKey(parts[n-1]) {
		return a11yWords(strings.Join(parts[:n-1], " ")), parts[n-1]
	}
	return a11yWords(raw), ""
}

func a11yIsKey(s string) bool {
	r := []rune(s)
	switch {
	case len(r) == 1:
		return a11yWords(s) == s && !unicode.IsDigit(r[0])
	case len(r) > 24 || strings.ContainsFunc(s, unicode.IsSpace):
		return false
	case strings.Contains(s, "+"):
		return true
	}
	return len(r) <= 3 && r[0] == 'F' && strings.Trim(string(r[1:]), "0123456789") == ""
}
