package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
)

const maxItems = 500

func (l *List[T]) report(f *ui.Frame, r cell.Rect, first, count int) {
	n := l.n()
	nd := ui.Node{ID: l.ID, Name: l.Name, Kind: "list", Label: l.Name, Rect: r, Acts: ui.CanSelect,
		Total: n, Cursor: -1, Prev: "up", Next: "down"}
	if l.Focused {
		nd.Flags |= ui.NodeFocused
	}
	if n > 0 {
		nd.Cursor = min(l.Cursor, n-1)
	}
	if l.List.Label != nil {
		items := make([]ui.Item, min(n, maxItems))
		for i := range items {
			it := ui.Item{Label: l.List.Label(i), Disabled: l.skip(i)}
			if title, ok := l.section(i); ok {
				it.Label = title
			}
			if i >= first && i < first+count {
				it.Rect = cell.Rect{X: r.X, Y: r.Y + i - first, W: r.W, H: 1}
			}
			items[i] = it
		}
		nd.Items = items
		if nd.Cursor >= 0 && nd.Cursor < len(items) {
			nd.Value = items[nd.Cursor].Label
		}
	}
	f.Report(&nd)
}

func (t *Tabs) report(f *ui.Frame, r cell.Rect) {
	nd := ui.Node{ID: t.ID, Name: t.Name, Kind: "tabs", Label: t.Name, Rect: r, Acts: ui.CanSelect,
		Total: len(t.Items), Cursor: t.Active, Prev: "left", Next: "right"}
	if t.Focused {
		nd.Flags |= ui.NodeFocused
	}
	items := make([]ui.Item, min(len(t.Items), maxItems))
	for i := range items {
		items[i] = ui.Item{Label: t.Items[i].Label}
		if i < len(t.xs) && t.xs[i] >= 0 {
			items[i].Rect = cell.Rect{X: t.xs[i], Y: r.Y, W: t.ws[i], H: 1}
		}
	}
	nd.Items = items
	if t.Active >= 0 && t.Active < len(items) {
		nd.Value = items[t.Active].Label
	}
	f.Report(&nd)
}

func (s *Select) report(f *ui.Frame, r cell.Rect) {
	nd := ui.Node{ID: s.ID, Name: s.Name, Kind: "select", Label: s.Placeholder, Rect: r, Acts: ui.CanSelect,
		Total: len(s.Options), Cursor: s.Value, Prev: "up", Next: "down", Commit: "enter"}
	if s.Name != "" && s.Placeholder == "" {
		nd.Label = s.Name
	}
	if s.Focused {
		nd.Flags |= ui.NodeFocused
	}
	if s.Disabled {
		nd.Flags |= ui.NodeDisabled
		nd.Acts = 0
	}
	if s.IsOpen() {
		nd.Flags |= ui.NodeOpen
		nd.Cursor = s.menu.Cursor
	}
	items := make([]ui.Item, min(len(s.Options), maxItems))
	for i := range items {
		items[i] = ui.Item{Label: s.Options[i]}
	}
	nd.Items = items
	if s.Value >= 0 && s.Value < len(s.Options) {
		nd.Value = s.Options[s.Value]
	}
	f.Report(&nd)
}

func (in *Input) report(f *ui.Frame, r cell.Rect, focused bool) {
	nd := ui.Node{ID: in.ID, Name: in.Name, Kind: "input", Label: in.Placeholder, Value: in.Value(), Rect: r,
		Acts: ui.CanType, Cursor: -1}
	if in.Name != "" && in.Placeholder == "" {
		nd.Label = in.Name
	}
	if focused {
		nd.Flags |= ui.NodeFocused
	}
	if in.Disabled {
		nd.Flags |= ui.NodeDisabled
		nd.Acts = 0
	}
	if in.Mask != 0 {
		nd.Privacy = ui.Secret
	}
	f.Report(&nd)
}
