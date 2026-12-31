package palette

import (
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const (
	// PreviewWidth is the width of the palette when the Relay split preview shows.
	PreviewWidth float32 = 820
	previewPaneW float32 = 324
	previewBoxW  float32 = 264
	previewBoxH  float32 = 136
)

const (
	previewNewPane    = "__preview_new__"
	previewNewBrowser = "__preview_browser__"
)

// PreviewKind names the icon drawn inside a preview cell.
type PreviewKind uint8

const (
	PreviewShell PreviewKind = iota
	PreviewAgent
	PreviewBrowser
	PreviewTest
	PreviewServer
)

// PreviewCell is one pane rectangle in the command palette's Relay split preview.
type PreviewCell struct {
	ID        string
	Rect      layout.Rect
	Highlight bool
	Added     bool
	Kind      PreviewKind
}

// PreviewState describes what the right side of the command palette draws.
type PreviewState struct {
	HasDiagram bool
	Cells      []PreviewCell
	Title      string
	Detail     string
}

func samePreviewState(a, b PreviewState) bool {
	if a.HasDiagram != b.HasDiagram || a.Title != b.Title || a.Detail != b.Detail || len(a.Cells) != len(b.Cells) {
		return false
	}
	for i := range a.Cells {
		if a.Cells[i] != b.Cells[i] {
			return false
		}
	}
	return true
}

// BuildPreview computes the Relay split preview for item it against the store's
// current session layout.
func BuildPreview(st *store.Store, it *Item, width, height float32) PreviewState {
	if it == nil {
		return PreviewState{Title: "Command palette", Detail: "Search commands, sessions and windows."}
	}
	if it.Kind == KindSession {
		sid := strings.TrimPrefix(it.Key, "s:")
		if sess := st.Session(sid); sess != nil {
			cells := previewSessionCells(st, sess, sess.Focus.Peek(), "", width, height)
			return PreviewState{
				HasDiagram: len(cells) > 0,
				Cells:      cells,
				Title:      it.Title,
				Detail:     sessionPreviewDetail(sess),
			}
		}
	}
	if it.Kind == KindPane {
		pid := strings.TrimPrefix(it.Key, "p:")
		if pn := st.Pane(pid); pn != nil {
			if sess := st.Session(pn.Session); sess != nil {
				cells := previewSessionCells(st, sess, pid, "", width, height)
				return PreviewState{
					HasDiagram: len(cells) > 0,
					Cells:      cells,
					Title:      it.Title,
					Detail:     "Go to this window in " + sess.Caption() + ".",
				}
			}
		}
	}
	if it.Kind == KindAgent {
		detail := "Open this agent in Agents."
		if it.Detail != "" {
			detail = it.Detail + ". " + detail
		}
		return PreviewState{
			HasDiagram: false,
			Title:      it.Title,
			Detail:     detail,
		}
	}
	if it.Kind == KindMachine {
		detail := "Show the agents that run on " + strings.TrimPrefix(it.Title, "Machine: ") + "."
		if it.Detail != "" {
			detail = it.Detail + ". " + detail
		}
		return PreviewState{
			HasDiagram: false,
			Title:      it.Title,
			Detail:     detail,
		}
	}
	sess := st.Session(st.Selected.Peek())
	if sess != nil {
		cells, ok := previewCommandCells(st, sess, it.Key, width, height)
		if !ok && it.Kind == KindCommand {
			cells = previewSessionCells(st, sess, sess.Focus.Peek(), "", width, height)
		}
		if len(cells) > 0 {
			return PreviewState{HasDiagram: true, Cells: cells, Title: it.Title, Detail: commandDescription(it)}
		}
	}
	return PreviewState{
		HasDiagram: false,
		Title:      it.Title,
		Detail:     commandDescription(it),
	}
}
func sessionPreviewDetail(sess *store.Session) string {
	n := len(sess.Panes.Peek())
	if n == 1 {
		return "Switch to this session. It has 1 window."
	}
	return "Switch to this session. It has " + itoa(n) + " windows."
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func previewCommandCells(st *store.Store, sess *store.Session, id string, width, height float32) ([]PreviewCell, bool) {
	panes := slices.Clone(sess.Panes.Peek())
	if len(panes) == 0 {
		return nil, false
	}
	focus := sess.Focus.Peek()
	if focus == "" || !slices.Contains(panes, focus) {
		focus = panes[0]
	}
	tree := ensureTree(sess.Layout.Peek(), panes)
	switch id {
	case "pane.split.right", "pane.new":
		next := tree.Split(focus, previewNewPane, "right", 0.5)
		return layoutPreviewCells(st, next, append(panes, previewNewPane), previewNewPane, previewNewPane, "", width, height), true
	case "pane.split.down":
		next := tree.Split(focus, previewNewPane, "down", 0.5)
		return layoutPreviewCells(st, next, append(panes, previewNewPane), previewNewPane, previewNewPane, "", width, height), true
	case "pane.browser":
		next := tree.Split(focus, previewNewBrowser, "right", 0.5)
		return layoutPreviewCells(st, next, append(panes, previewNewBrowser), previewNewBrowser, previewNewBrowser, "", width, height), true
	case "pane.zoom":
		if sess.Zoomed.Peek() == focus {
			return layoutPreviewCells(st, tree, panes, focus, "", "", width, height), true
		}
		return layoutPreviewCells(st, tree, panes, focus, "", focus, width, height), true
	case "layout.equalize":
		eq := equalizeTree(tree)
		return layoutPreviewCells(st, eq, panes, focus, "", "", width, height), true
	case "layout.rotate":
		rot := rotateTree(tree)
		return layoutPreviewCells(st, rot, panes, focus, "", "", width, height), true
	case "pane.close":
		next := tree.Remove(focus)
		rem := slices.DeleteFunc(slices.Clone(panes), func(x string) bool { return x == focus })
		if len(rem) == 0 {
			return nil, false
		}
		return layoutPreviewCells(st, next, rem, rem[0], "", "", width, height), true
	case "pane.left", "pane.right", "pane.up", "pane.down":
		dir := strings.TrimPrefix(id, "pane.")
		target := tree.Neighbor(focus, dir)
		if target == "" {
			target = focus
		}
		return layoutPreviewCells(st, tree, panes, target, "", "", width, height), true
	case "pane.next", "pane.previous":
		idx := slices.Index(panes, focus)
		if idx < 0 {
			idx = 0
		}
		if id == "pane.next" {
			idx = (idx + 1) % len(panes)
		} else {
			idx = (idx - 1 + len(panes)) % len(panes)
		}
		return layoutPreviewCells(st, tree, panes, panes[idx], "", "", width, height), true
	}
	return nil, false
}

func previewSessionCells(st *store.Store, sess *store.Session, highlight, zoomed string, width, height float32) []PreviewCell {
	panes := sess.Panes.Peek()
	if len(panes) == 0 {
		return nil
	}
	tree := ensureTree(sess.Layout.Peek(), panes)
	return layoutPreviewCells(st, tree, panes, highlight, "", zoomed, width, height)
}

func layoutPreviewCells(st *store.Store, tree *proto.Layout, panes []string, highlight, added, zoomed string, width, height float32) []PreviewCell {
	res := layout.Compute(layout.Input{
		Tree:   tree,
		Panes:  panes,
		Focus:  highlight,
		Zoomed: zoomed,
		W:      width,
		H:      height,
		Gap:    6,
		Outer:  0,
	})
	cells := make([]PreviewCell, 0, len(res.Order))
	for _, id := range res.Order {
		r, ok := res.Rects[id]
		if !ok {
			continue
		}
		cells = append(cells, PreviewCell{
			ID:        id,
			Rect:      r,
			Highlight: id == highlight,
			Added:     id == added,
			Kind:      previewKindOf(st, id),
		})
	}
	return cells
}

func previewKindOf(st *store.Store, id string) PreviewKind {
	if id == previewNewBrowser {
		return PreviewBrowser
	}
	if id == previewNewPane {
		return PreviewShell
	}
	p := st.Pane(id)
	if p == nil {
		return PreviewShell
	}
	if p.Agent.Peek() != "" {
		return PreviewAgent
	}
	if p.Data.Peek().URL != "" {
		return PreviewBrowser
	}
	low := strings.ToLower(p.Title.Peek() + " " + p.Process.Peek())
	switch {
	case strings.Contains(low, "test") || strings.Contains(low, "watch"):
		return PreviewTest
	case strings.Contains(low, "serve") || strings.Contains(low, "server") || strings.Contains(low, "4040"):
		return PreviewServer
	}
	return PreviewShell
}

func ensureTree(tree *proto.Layout, panes []string) *proto.Layout {
	if tree != nil {
		return tree.Clone()
	}
	if len(panes) == 0 {
		return nil
	}
	root := &proto.Layout{Pane: panes[0]}
	for _, id := range panes[1:] {
		root = root.Split(panes[0], id, "right", 0.5)
	}
	return root
}

func equalizeTree(l *proto.Layout) *proto.Layout {
	if l == nil {
		return nil
	}
	c := *l
	if !c.Leaf() {
		c.Ratio = 0.5
		c.A = equalizeTree(c.A)
		c.B = equalizeTree(c.B)
	}
	return &c
}

func rotateTree(l *proto.Layout) *proto.Layout {
	if l == nil {
		return nil
	}
	c := *l
	if !c.Leaf() {
		c.Row = !c.Row
		c.A = rotateTree(c.A)
		c.B = rotateTree(c.B)
	}
	return &c
}

func commandDescription(it *Item) string {
	switch it.Key {
	case "pane.split.right":
		return "Open a shell beside this one."
	case "pane.split.down":
		return "Open a shell below this one."
	case "pane.new":
		return "Open a new shell."
	case "pane.browser":
		return "Open a browser beside this window."
	case "pane.zoom":
		return "Show only this window. Do it again to show the others."
	case "pane.close":
		return "Close the focused window."
	case "layout.bsp":
		return "Arrange the windows in a split tree."
	case "layout.master":
		return "Keep one main window beside a stack."
	case "layout.scrolling":
		return "Put the windows in columns on a strip that scrolls."
	case "layout.floating":
		return "Move and size the windows freely."
	case "layout.equalize":
		return "Give every window the same space."
	case "layout.rotate":
		return "Turn the split around this window."
	case "pane.left", "pane.right", "pane.up", "pane.down":
		return "Focus the window on that side."
	case "pane.next", "pane.previous":
		return "Focus another window."
	case "session.new":
		return "Start a new session."
	case "session.rename":
		return "Change the name of this session."
	case "session.close":
		return "End this session and its windows."
	case "agents.toggle":
		return "Show the agents and what they need."
	case "agents.new":
		return "Start a coding agent in a new window."
	case "workspace.new":
		return "Open an empty workspace in this session."
	case "settings.open":
		return "Change the look, the keys and the machines."
	}
	if it.Detail != "" {
		return it.Detail
	}
	return ""
}

var (
	icPrevShell   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/></svg>`))
	icPrevAgent   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8M18.4 5.6 5.6 18.4"/></svg>`))
	icPrevBrowser = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14.5 14.5 0 0 0 0 18 14.5 14.5 0 0 0 0-18"/></svg>`))
	icPrevTest    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="m9 12 2 2 4-4"/></svg>`))
	icPrevServer  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12h4l2.5-6 4 12 2.5-6H22"/></svg>`))
	icCmdSplitR   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M12 3v18"/></svg>`))
	icCmdSplitD   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 12h18"/></svg>`))
	icCmdZoom     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/></svg>`))
	icCmdGrid     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/></svg>`))
)

func commandIcon(it *Item) *ui.SVG {
	if it == nil || it.Kind != KindCommand {
		return nil
	}
	switch it.Key {
	case "pane.split.right":
		return icCmdSplitR
	case "pane.split.down":
		return icCmdSplitD
	case "pane.zoom":
		return icCmdZoom
	case "pane.browser":
		return icPrevBrowser
	case "pane.new":
		return icPrevShell
	case "layout.equalize", "layout.bsp", "layout.rotate":
		return icCmdGrid
	case "agents.toggle", "agents.new":
		return icPrevAgent
	}
	return nil
}

func previewIconFor(k PreviewKind) *ui.SVG {
	switch k {
	case PreviewAgent:
		return icPrevAgent
	case PreviewBrowser:
		return icPrevBrowser
	case PreviewServer:
		return icPrevServer
	case PreviewTest:
		return icPrevTest
	default:
		return icPrevShell
	}
}

var (
	previewCol   = s.Of(s.Width(previewPaneW), s.NoShrink(true), s.AlignSelf(s.Stretch), s.Padding(24, 28), s.Gap(18), s.Justify(s.Center), s.BorderWidth(0, 0, 0, 1))
	previewStage = s.Of(s.Width(previewBoxW), s.Height(previewBoxH), s.NoShrink(true))
	previewCell  = s.Of(s.Position(s.Absolute), s.Radius(8), s.Align(s.Center), s.Justify(s.Center))
	previewTitle = s.Of(s.FontSize(15.5), s.FontWeight(s.Semibold), s.LineHeight(1.35))
	previewDesc  = s.Of(s.FontSize(13.5), s.LineHeight(1.45))
	previewBadge = s.Of(s.Width(54), s.Height(54), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1))
)

func (p *Palette) previewPanel(rows *ui.Memo[[]row]) {
	state := ui.NewMemoFunc(func() PreviewState {
		return BuildPreview(p.st, p.item(rows.Get(), p.Chosen.Get()), previewBoxW, previewBoxH)
	}, samePreviewState)
	ui.Column().Style(previewCol, s.BorderColor(theme.Line)).Children(func() {
		ui.Show(func() bool { return state.Get().HasDiagram }, func() {
			ui.Box().Style(previewStage).Children(func() {
				ui.Dynamic(func() {
					for _, cell := range state.Get().Cells {
						c := cell
						bg, border, ink, bw := theme.Fill, theme.Line2, theme.Text2, float32(1)
						if c.Highlight {
							bg, border, ink, bw = theme.AccentSoft, theme.Accent, theme.AccentText, 1.5
						}
						ui.Box().Style(previewCell,
							s.Left(c.Rect.X), s.Top(c.Rect.Y), s.Width(c.Rect.W), s.Height(c.Rect.H),
							s.Background(bg), s.BorderWidth(bw), s.BorderColor(border),
						).Children(func() {
							ui.Icon(previewIconFor(c.Kind)).Style(s.Width(20), s.Height(20), s.TextColor(ink))
						})
					}
				})
			})
		}, func() {
			ui.Box().Style(previewBadge, s.Background(theme.AccentSoft), s.BorderColor(theme.AccentLine)).Children(func() {
				ui.Icon(searchIcon).Style(s.Width(20), s.Height(20), s.TextColor(theme.AccentText))
			})
		})
		ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string { return state.Get().Title }).Style(previewTitle, s.TextColor(theme.Text))
			ui.Text(func() string { return state.Get().Detail }).Style(previewDesc, s.TextColor(theme.Text3)).Hidden(func() bool { return state.Get().Detail == "" })
		})
	})
}
