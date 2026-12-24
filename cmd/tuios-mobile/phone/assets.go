package phone

import (
	"embed"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/mygo/ui"
)

//go:embed assets/fonts/*.ttf assets/fonts/SymbolsNerdFontMono-LICENSE.txt assets/icons/*.svg assets/brands/*.svg
var assets embed.FS

const symbolsFont = "tuios Symbols"

var (
	fontsOnce sync.Once
	fontErr   error
)

// RegisterFonts registers the app's fonts, once, and reports the ones
// that failed.
func RegisterFonts() error {
	fontsOnce.Do(func() {
		for _, f := range []struct{ file, family string }{
			{"Inter-400.ttf", UIFont}, {"Inter-500.ttf", UIFont}, {"Inter-600.ttf", UIFont},
			{"JetBrainsMono-400.ttf", MonoFont}, {"JetBrainsMono-700.ttf", MonoFont},
			{"SymbolsNerdFontMono-Regular.ttf", symbolsFont},
		} {
			data, err := assets.ReadFile("assets/fonts/" + f.file)
			if err == nil {
				err = ui.RegisterFont(data, f.family)
			}
			if err != nil {
				fontErr = errors.Join(fontErr, fmt.Errorf("%s: %w", f.file, err))
			}
		}
	})
	return fontErr
}

var (
	iconMu sync.Mutex
	icons  = map[string]*ui.SVG{}
)

func icon(name string) *ui.SVG {
	return loadSVG("assets/icons/" + name + ".svg")
}

func brand(name string) *ui.SVG {
	return loadSVG("assets/brands/" + name + ".svg")
}

func loadSVG(path string) *ui.SVG {
	iconMu.Lock()
	defer iconMu.Unlock()
	if s, ok := icons[path]; ok {
		return s
	}
	data, err := assets.ReadFile(path)
	var s *ui.SVG
	if err == nil {
		data = []byte(strings.Replace(string(data), "<title>", "<desc>", 1))
		data = []byte(strings.Replace(string(data), "</title>", "</desc>", 1))
		s, _ = ui.ParseSVG(data)
	}
	icons[path] = s
	return s
}

// Icon draws a Lucide icon of size in clr.
func Icon(c *ui.Context, name string, size float32, clr ui.Color) ui.Element {
	s := icon(name)
	if s == nil {
		return ui.Box(c).Size(size, size)
	}
	return ui.Icon(c, s).Size(size, size).TextColor(clr)
}
