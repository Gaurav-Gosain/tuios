// Package menu is the one menu of guios2: every context menu and menu
// button of the window draws in the window in the v3 look, never as the
// system's menu. Apply turns that on for the window. Of gives a build
// function the v3 panel, rows and separators, and Colors adds a colour
// submenu with real swatches.
//
// MyGo's drawn menus bring the behaviour: submenus, separators, disabled
// rows, check marks, the keys (arrows, Home, End, Enter, Space, Escape,
// Left and Right for submenus, letters to jump to a label), opening at the
// pointer and flipping to stay in the window, and closing on a press
// outside.
package menu

import (
	"fmt"
	"sync"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Sizes of the v3 menu, in DIPs.
const (
	Radius   = 10
	RowH     = 28
	MaxWidth = 300
)

var row = s.Of(s.MinHeight(RowH), s.Padding(0, 10), s.Radius(6), s.FontSize(13))

// Apply draws every menu of the current window in the window. Call it
// once in the window's view.
func Apply() { ui.Current().SetMenuPresentation(ui.PopoverMenus) }

// Look gives m and its submenus the v3 panel, rows and separators. Call
// it first in a build function, or use Of.
//
// A drawn menu takes constant styles, so Look reads the theme's colours
// as the menu opens. The build function runs again as the theme changes.
func Look(m *ui.Menu) {
	m.Style(s.Radius(Radius), s.Padding(5), s.MinWidth(200), s.Background(theme.Raised()), s.BorderWidth(1), s.BorderColor(theme.Line2()),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 6, Color: s.LightDark(s.RGBA(0, 0, 0, 0.14), s.Transparent)}), s.TextColor(theme.Text()), s.FontSize(13))
	m.ItemStyle(row)
	m.SeparatorStyle(s.Margin(4, 8), s.Background(theme.Line()))
	m.MaxWidth(MaxWidth)
}

// Of returns build with the v3 look, for Element.ContextMenu and
// Element.Menu: row.ContextMenu(menu.Of(func(m *ui.Menu) { ... })).
func Of(build func(m *ui.Menu)) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		Look(m)
		build(m)
	}
}

var (
	swatchMu sync.Mutex
	swatches = map[s.Color]*mygo.MenuIcon{}
)

// Swatch returns a round swatch of c for a menu item's icon. It keeps its
// colour while the item is highlighted.
func Swatch(c s.Color) ui.MenuIcon {
	swatchMu.Lock()
	defer swatchMu.Unlock()
	if ic := swatches[c]; ic != nil {
		return ic
	}
	svg := ui.MustParseSVG([]byte(fmt.Sprintf(
		"<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"16\" height=\"16\" viewBox=\"0 0 16 16\">"+
			"<circle cx=\"8\" cy=\"8\" r=\"5.5\" fill=\"#%02x%02x%02x\"/></svg>", c.R, c.G, c.B)))
	ic, err := mygo.NewMenuIconSVG(svg, false)
	if err != nil {
		return nil
	}
	swatches[c] = ic
	return ic
}

// Choice is a colour of a colour submenu.
type Choice struct {
	// Name is the value set, Label what the row says.
	Name, Label string
	// Color is the swatch. Has tells whether there is one.
	Color s.Color
	Has   bool
}

// Colors adds a submenu label of colours to m: none first, then each
// choice with its swatch, the current one checked. set runs with the name
// chosen, "" for none.
func Colors(m *ui.Menu, label, none, current string, choices []Choice, set func(name string)) *ui.MenuItem {
	return m.Submenu(label, func(m *ui.Menu) {
		m.Item(none).Checked(current == "").OnClick(func() { set("") })
		m.Separator()
		for _, c := range choices {
			it := m.Item(c.Label).Checked(current != "" && current == c.Name).OnClick(func() { set(c.Name) })
			if c.Has {
				if ic := Swatch(c.Color); ic != nil {
					it.Icon(ic)
				}
			}
		}
	})
}
