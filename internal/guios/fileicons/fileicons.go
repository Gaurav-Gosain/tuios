// Package fileicons holds the file and folder icons of the Files and
// Changes trees: Pierre Icons, in the colours of the light and the dark
// appearance, with the names and extensions each one is for.
package fileicons

import (
	"embed"
	"strings"
)

//go:embed svg/*.svg
var files embed.FS

type iconTheme struct {
	file, folder, folderOpen, symlink string
	names, extensions, folders        map[string]string
}

// Name returns the name of the icon for a file, or for a folder when dir
// is true, open or closed.
func Name(name string, dir, open bool) string {
	name = strings.ToLower(name)
	if dir {
		if icon, ok := theme.folders[name]; ok {
			return icon
		}
		if open {
			return theme.folderOpen
		}
		return theme.folder
	}
	if icon, ok := theme.names[name]; ok {
		return icon
	}
	for i := strings.IndexByte(name, '.'); i >= 0; {
		if icon, ok := theme.extensions[name[i+1:]]; ok {
			return icon
		}
		j := strings.IndexByte(name[i+1:], '.')
		if j < 0 {
			break
		}
		i += 1 + j
	}
	return theme.file
}

// SVG returns the source of the icon Name named, in the colours of the
// dark appearance or the light one. An unknown name gives the plain file
// icon.
func SVG(icon string, dark bool) []byte {
	if !dark {
		icon += "_light"
	}
	if b, err := files.ReadFile("svg/" + icon + ".svg"); err == nil {
		return b
	}
	suffix := ""
	if !dark {
		suffix = "_light"
	}
	b, _ := files.ReadFile("svg/" + theme.file + suffix + ".svg")
	return b
}
