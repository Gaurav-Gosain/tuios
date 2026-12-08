package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/fonts"
)

const bundledFont = "JetBrainsMono Nerd Font Mono"

var fontsLoaded, uiFontLoaded bool

func loadFonts() {
	uiFontLoaded = fonts.Register() == nil
	var dirs []string
	if res, err := mygo.App.Path(mygo.PathResources); err == nil {
		dirs = append(dirs, filepath.Join(res, "fonts"))
	}
	dirs = append(dirs, filepath.Join("resources", "fonts"))
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*NerdFontMono-*.ttf"))
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			if ui.RegisterFont(data, bundledFont) == nil {
				fontsLoaded = true
			}
		}
		if fontsLoaded {
			return
		}
	}
}

func (a *App) termFamily() string {
	if f := usableFamily(a.set.FontFamily); f != "" {
		return f
	}
	if fontsLoaded {
		return bundledFont
	}
	return "monospace"
}

func usableFamily(list string) string {
	for f := range strings.SplitSeq(list, ",") {
		f = strings.TrimSpace(f)
		switch {
		case f == "":
		case f == "monospace":
			return f
		case strings.EqualFold(f, bundledFont):
			if fontsLoaded {
				return bundledFont
			}
		case monoFamilies()[strings.ToLower(f)]:
			return f
		}
	}
	return ""
}

var monoFamilies = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, f := range ui.FontFamilies() {
		if f.Monospaced {
			m[strings.ToLower(f.Name)] = true
		}
	}
	return m
})
