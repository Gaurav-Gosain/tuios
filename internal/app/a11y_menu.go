package app

import (
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

func (m *OS) a11yMenu() (a11y.Node, bool) {
	switch {
	case m.ContextMenu != nil:
		return m.a11yContextMenu(m.ContextMenu), true
	case m.pathPicker != nil && m.pathPicker.visible:
		return m.a11yPathPicker(m.pathPicker), true
	}
	return a11y.Node{}, false
}

func a11yMenuNode(id string, role a11y.Role, name string, focused bool) a11y.Node {
	n := a11y.Node{ID: id, Role: role, Name: name,
		States: a11y.States(0).With(a11y.Showing, a11y.Visible, a11y.Focusable, a11y.Enabled, a11y.Sensitive)}
	if focused {
		n.States = n.States.With(a11y.Focused)
	}
	return n
}

func (m *OS) a11yContextMenu(cm *ContextMenu) a11y.Node {
	name := a11yWords(cm.menuTitle())
	if i := cm.WindowIndex; cm.parent == nil && cm.Target == CtxTargetPane && i >= 0 && i < len(m.Windows) {
		name, _ = m.a11yPaneName(m.Windows[i])
	}
	if name == "" {
		name = "Actions"
	}
	menu := a11yMenuNode("menu:"+cm.Title, a11y.RoleMenu, name, !cm.selectable(cm.List.Cursor))
	if r, ok := m.menuRect(-1); ok && cm.drawn {
		menu.Rect = a11y.Rect{X: r.X0, Y: r.Y0, W: r.X1 - r.X0, H: r.Y1 - r.Y0}
	}
	for i, it := range cm.Items {
		if it.Sep {
			continue
		}
		on := i == cm.List.Cursor && !it.Dim
		row := a11yMenuNode(menu.ID+":"+strconv.Itoa(i), a11y.RoleMenuItem, it.Label, on)
		row.States = row.States.With(a11y.Selectable)
		if on {
			row.States = row.States.With(a11y.Selected)
		}
		if it.Dim {
			row.States &^= a11y.States(0).With(a11y.Enabled, a11y.Sensitive, a11y.Focusable)
		}
		if it.detail != "" {
			row.Desc = it.detail
		} else if it.Hint != "" {
			row.Desc = "shortcut " + it.Hint
		}
		if r, ok := m.ContextMenuRowRect(i); ok {
			row.Rect = a11y.Rect{X: r.X0, Y: r.Y0, W: r.X1 - r.X0, H: r.Y1 - r.Y0}
		} else if cm.drawn {
			row.States &^= a11y.States(0).With(a11y.Showing)
		}
		menu.Kids = append(menu.Kids, row)
	}
	return menu
}

func (m *OS) a11yPathPicker(p *pathPicker) a11y.Node {
	list := a11yMenuNode("panel:path-picker", a11y.RoleDialog, "Pick a path", p.cursor >= len(p.matches))
	list.Desc = p.dir
	list.Rect = a11y.Rect{X: p.boundsX, Y: p.boundsY, W: p.boundsW, H: p.boundsH}
	for y, i := range p.rowIdx {
		if i < 0 || i >= len(p.matches) {
			continue
		}
		e := p.entries[p.matches[i]]
		row := a11yMenuNode(list.ID+":"+p.dir+"/"+e.Name, a11y.RoleListItem, printableTitle(e.Name), i == p.cursor)
		row.States = row.States.With(a11y.Selectable)
		if i == p.cursor {
			row.States = row.States.With(a11y.Selected)
		}
		if e.Dir {
			row.Desc = "folder"
		}
		row.Rect = a11y.Rect{X: p.boundsX, Y: p.rowTop + y, W: p.boundsW, H: 1}
		list.Kids = append(list.Kids, row)
	}
	return list
}
