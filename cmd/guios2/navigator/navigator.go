// Package navigator is the pane navigator of guios2: a dialog that finds a
// pane in every session, or in one, by its name, folder or program, and
// jumps to it. It lists the panes as a tree under their sessions, as one
// flat list, or as cards.
package navigator

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Options connect the navigator to the rest of the app. Each may be nil.
type Options struct {
	// Layout is the layout the navigator opens in, a config.NavigatorLayout
	// value. Nil or empty opens the tree.
	Layout func() string
	// Preview makes a still view of a pane in the box it is called in, for
	// the preview and the cards.
	Preview func(session, pane string)
	// Done runs after a jump, to give the focus back to the pane.
	Done func()
}

// CardsMax is how many cards the cards layout shows.
const CardsMax = 24

// Navigator is the state of the dialog.
type Navigator struct {
	st     *store.Store
	o      Options
	open   *ui.Signal[bool]
	scope  string
	layout *ui.Signal[string]
	query  *ui.Signal[string]
	chosen *ui.Signal[string]
}

// Row is one line of the navigator: a session heading in the tree, or a
// pane.
type Row struct {
	Head     bool
	Session  string
	Pane     string
	Space    int
	Min      bool
	Title    string
	Detail   string
	Status   proto.Status
	Agent    string
	Key      string
	Indented bool
}

// New makes a navigator for st. Call View inside the window's view.
func New(st *store.Store, o Options) *Navigator {
	return &Navigator{st: st, o: o, open: ui.NewSignal(false), layout: ui.NewSignal(""), query: ui.NewSignal(""), chosen: ui.NewSignal("")}
}

// Open shows the navigator over the panes of the session scope, or of
// every session when scope is "". The focused pane starts chosen.
func (n *Navigator) Open(scope string) {
	n.scope = scope
	if n.layout.Peek() == "" {
		l := ""
		if n.o.Layout != nil {
			l = n.o.Layout()
		}
		if !slices.Contains(config.NavigatorLayouts, l) {
			l = config.NavigatorLayoutTree
		}
		n.layout.Set(l)
	}
	n.query.Set("")
	n.chosen.Set("")
	if sess := n.st.Session(n.st.Selected.Peek()); sess != nil {
		n.chosen.Set(paneKey(sess.ID, sess.Focus.Peek()))
	}
	n.open.Set(true)
}

func paneKey(session, pane string) string { return session + "/" + pane }

// Rows lists the rows the navigator shows for the query and the layout.
func (n *Navigator) Rows() []Row {
	q := strings.ToLower(strings.TrimSpace(n.query.Get()))
	heads := n.layout.Get() == config.NavigatorLayoutTree && q == ""
	var rows []Row
	for _, id := range n.st.Sessions.Get() {
		if n.scope != "" && id != n.scope {
			continue
		}
		sess := n.st.Session(id)
		if sess == nil {
			continue
		}
		data := sess.Data.Get()
		name := data.Name
		multi := len(data.Workspaces) > 1 || len(data.Others) > 0
		var panes []Row
		add := func(p proto.Pane, ws int, minimized bool) {
			if p.Surface != "" {
				return
			}
			var detail []string
			if !heads && n.scope == "" {
				detail = append(detail, name)
			}
			if multi {
				detail = append(detail, locales.PaletteWorkspace(strconv.Itoa(ws)))
			}
			if minimized {
				detail = append(detail, locales.NavMinimized())
			}
			if dir := shortDir(p.WorkDir()); dir != "" && dir != p.PaneName() && dir != name {
				detail = append(detail, dir)
			}
			r := Row{Session: id, Pane: p.ID, Space: ws, Min: minimized, Title: p.PaneName(), Detail: strings.Join(detail, " · "),
				Status: p.Status, Agent: p.Agent, Key: paneKey(id, p.ID), Indented: heads}
			if q != "" && !strings.Contains(strings.ToLower(r.Title+" "+r.Detail+" "+name+" "+p.Process+" "+p.Agent), q) {
				return
			}
			panes = append(panes, r)
		}
		for _, pid := range sess.Panes.Get() {
			if p := n.st.Pane(pid); p != nil {
				add(p.Data.Get(), data.Workspace, false)
			}
		}
		for _, p := range data.Others {
			add(p, p.Workspace, false)
		}
		for _, p := range data.Minimized {
			add(p, data.Workspace, true)
		}
		slices.SortStableFunc(panes, func(x, y Row) int { return x.Space - y.Space })
		if len(panes) == 0 {
			continue
		}
		if heads {
			rows = append(rows, Row{Head: true, Session: id, Title: name, Detail: locales.NavPaneCount(len(panes)), Key: "h:" + id})
		}
		rows = append(rows, panes...)
	}
	return rows
}

func shortDir(dir string) string {
	if dir == "" || dir == "/" {
		return ""
	}
	return path.Base(dir)
}

func step(rows []Row, chosen string, d int) string {
	if len(rows) == 0 {
		return ""
	}
	i := slices.IndexFunc(rows, func(r Row) bool { return r.Key == chosen })
	if i < 0 {
		i = -1
		if d < 0 {
			i = len(rows)
		}
		d = sign(d)
	}
	for range len(rows) {
		i = ((i+d)%len(rows) + len(rows)) % len(rows)
		if !rows[i].Head {
			return rows[i].Key
		}
	}
	return chosen
}

func sign(d int) int {
	if d < 0 {
		return -1
	}
	return 1
}

func firstPane(rows []Row) string {
	for _, r := range rows {
		if !r.Head {
			return r.Key
		}
	}
	return ""
}

func (n *Navigator) jump(r Row) {
	if r.Head {
		return
	}
	n.open.Set(false)
	if sess := n.st.Session(r.Session); sess != nil && sess.Workspace.Peek() != r.Space && !r.Min {
		n.st.ShowWorkspace(r.Session, r.Space)
	}
	if r.Min {
		n.st.RestorePane(r.Session, r.Pane)
	}
	n.st.Select(r.Session)
	n.st.FocusPane(r.Session, r.Pane)
	if n.o.Done != nil {
		n.o.Done()
	}
}

func layoutName(l string) string {
	switch l {
	case config.NavigatorLayoutFlat:
		return locales.NavLayoutFlat()
	case config.NavigatorLayoutCards:
		return locales.NavLayoutCards()
	}
	return locales.NavLayoutTree()
}
