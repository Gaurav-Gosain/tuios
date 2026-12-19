package app

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
)

type Demo interface {
	Draw(f *ui.Frame, r cell.Rect)
	Update(ev ui.Event) ui.Action
}

type Page struct {
	Name  string
	Order int
	New   func() Demo
	// App marks a page that is a small app built from the parts, rather
	// than a page that shows one part.
	App bool
	// Icon is a Nerd Font glyph for the page in the palette and on the
	// overview.
	Icon rune
	// Label names the page in the palette. Empty uses Name.
	Label string
}

// Title is the name of the page in the palette.
func (p Page) Title() string {
	if p.Label != "" {
		return p.Label
	}
	return p.Name
}

var pages []Page

func register(p Page) {
	i := len(pages)
	for i > 0 && pages[i-1].Order > p.Order {
		i--
	}
	pages = append(pages, Page{})
	copy(pages[i+1:], pages[i:])
	pages[i] = p
}
