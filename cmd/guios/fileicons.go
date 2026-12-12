package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/fileicons"
)

func fileIconImage(c *ui.Context, pal *palette, name string, dir, open bool) ui.Element {
	return ui.Image(c, fileIconSVG(fileicons.Name(name, dir, open), pal.dark)).Size(16, 16).Shrink(0).Grayscale()
}

var fileIcons = map[string]*ui.SVG{}

func fileIconSVG(icon string, dark bool) *ui.SVG {
	key := icon
	if !dark {
		key += "_light"
	}
	if svg := fileIcons[key]; svg != nil {
		return svg
	}
	svg := ui.MustParseSVG(fileicons.SVG(icon, dark))
	fileIcons[key] = svg
	return svg
}
