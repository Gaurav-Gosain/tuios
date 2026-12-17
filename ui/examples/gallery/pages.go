package main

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
