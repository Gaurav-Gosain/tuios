package main

import (
	"embed"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"
)

//go:embed icons/files/*.svg
var fileIconFiles embed.FS

type iconTheme struct {
	file, folder, folderOpen, symlink string
	names, extensions, folders        map[string]string
}

func (t *iconTheme) fileIconOf(name string) string {
	name = strings.ToLower(name)
	if icon, ok := t.names[name]; ok {
		return icon
	}
	for i := strings.IndexByte(name, '.'); i >= 0; {
		if icon, ok := t.extensions[name[i+1:]]; ok {
			return icon
		}
		j := strings.IndexByte(name[i+1:], '.')
		if j < 0 {
			break
		}
		i += 1 + j
	}
	return t.file
}

func (t *iconTheme) folderIconOf(name string, open bool) string {
	if icon, ok := t.folders[strings.ToLower(name)]; ok {
		return icon
	}
	if open {
		return t.folderOpen
	}
	return t.folder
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
	b, err := fileIconFiles.ReadFile("icons/files/" + key + ".svg")
	if err != nil {
		b, err = fileIconFiles.ReadFile("icons/files/" + fileIconTheme.file + ".svg")
		if err != nil {
			panic("kero: no file icon " + key)
		}
	}
	svg := ui.MustParseSVG(b)
	fileIcons[key] = svg
	return svg
}

func fileIconImage(c *ui.Context, pal *palette, name string, dir, open bool) ui.Element {
	icon := fileIconTheme.fileIconOf(name)
	if dir {
		icon = fileIconTheme.folderIconOf(name, open)
	}
	return ui.Image(c, fileIconSVG(icon, pal.dark)).Size(16, 16).Shrink(0).Grayscale()
}
