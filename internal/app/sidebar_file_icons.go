package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type fileIcon struct {
	Glyph string
	Hex   string
}

const fileIconParentGlyph = ""

var (
	defaultFileIconsOnce sync.Once
	fileIconDir          fileIcon
	fileIconAny          fileIcon
	fileIconParent       fileIcon
)

func initDefaultFileIcons() {
	defaultFileIconsOnce.Do(func() {
		fileIconDir = fileIconFor("", true)
		fileIconAny = fileIconFor("", false)
		fileIconParent = fileIcon{Glyph: fileIconParentGlyph, Hex: fileIconDir.Hex}
	})
}

func defaultFileIconDir() fileIcon {
	initDefaultFileIcons()
	return fileIconDir
}

//go:generate go run make_file_icons.go

var iconTablesOnce sync.Once
var iconsByName, iconsByExtension map[string]fileIcon
var defaultDirIcon, defaultAnyIcon fileIcon

func readFileIcons(table string) map[string]fileIcon {
	icons := make(map[string]fileIcon, strings.Count(table, "\n")+1)
	for row := range strings.SplitSeq(table, "\n") {
		key, rest, _ := strings.Cut(row, "\t")
		glyph, hex, _ := strings.Cut(rest, "\t")
		icons[key] = fileIconFit(fileIcon{Glyph: glyph, Hex: hex})
	}
	return icons
}

func loadFileIconTables() {
	iconTablesOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(fileIconsArchive))
		if err != nil {
			panic("app: file icons archive: " + err.Error())
		}
		defer zr.Close()
		raw, err := io.ReadAll(zr)
		if err != nil {
			panic("app: file icons archive: " + err.Error())
		}
		names, exts, _ := strings.Cut(string(raw), "\x00")
		iconsByName = readFileIcons(names)
		iconsByExtension = readFileIcons(exts)
		defaultDirIcon = fileIconFit(fileIcon{Glyph: "", Hex: "#61AFEF"})
		defaultAnyIcon = fileIconFit(fileIcon{Glyph: "", Hex: "#ABB2BF"})
	})
}

func fileIconFor(name string, dir bool) fileIcon {
	loadFileIconTables()
	if icon, ok := iconsByName[name]; ok {
		return icon
	}
	ext := name
	if strings.Contains(name, ".") {
		ext = strings.TrimPrefix(filepath.Ext(name), ".")
	}
	if icon, ok := iconsByExtension[strings.ToLower(ext)]; ok {
		return icon
	}
	if dir {
		return defaultDirIcon
	}
	return defaultAnyIcon
}

func fileIconFit(icon fileIcon) fileIcon {
	if lipgloss.Width(icon.Glyph) != 1 {
		return fileIcon{}
	}
	return icon
}

func fileIconsOn(s *config.Settings) bool {
	return s.SidebarFileIcons && !chromekit.UseASCII() && !s.NoNerdFont
}

func fileIconColorsOn(s *config.Settings) bool {
	return fileIconsOn(s) && s.SidebarFileIconColors
}

func fileRowMark(icon fileIcon, dir, parent bool, s *config.Settings) fileIcon {
	if !s.SidebarShowGlyphs {
		return fileIcon{Glyph: " "}
	}
	if !fileIconsOn(s) {
		switch {
		case parent:
			return fileIcon{Glyph: s.GetRailParentGlyph()}
		case dir:
			return fileIcon{Glyph: s.GetRailFolderGlyph()}
		default:
			return fileIcon{Glyph: s.GetRailFileGlyph()}
		}
	}
	switch {
	case parent:
		initDefaultFileIcons()
		icon = fileIconParent
	case icon.Glyph == "":
		initDefaultFileIcons()
		if dir {
			icon = fileIconDir
		} else {
			icon = fileIconAny
		}
	}
	if !fileIconColorsOn(s) {
		icon.Hex = ""
	}
	return icon
}
