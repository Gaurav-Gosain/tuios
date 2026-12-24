package phone

import (
	"embed"
	"errors"
	"fmt"
	"strings"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"golang.org/x/image/font/sfnt"
)

//go:embed assets/fonts/*.ttf assets/fonts/SymbolsNerdFontMono-LICENSE.txt assets/fonts/Noto-OFL.txt assets/icons/*.svg assets/brands/*.svg
var assets embed.FS

const (
	symbolsFont = "tuios Symbols"
	moreFont    = "tuios More"
)

var moreRunes = map[rune]bool{}

func noteMore(data []byte) error {
	f, err := sfnt.Parse(data)
	if err != nil {
		return err
	}
	var buf sfnt.Buffer
	for _, span := range [][2]rune{{0x2010, 0x2bff}, {0x1f780, 0x1f8ff}, {0x1fb00, 0x1fbff}} {
		for r := span[0]; r <= span[1]; r++ {
			if i, err := f.GlyphIndex(&buf, r); err == nil && i != 0 {
				moreRunes[r] = true
			}
		}
	}
	return nil
}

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
			{"SymbolsNerdFontMono-Regular.ttf", symbolsFont}, {"TuiosMore-Regular.ttf", moreFont},
		} {
			data, err := assets.ReadFile("assets/fonts/" + f.file)
			if err == nil {
				err = ui.RegisterFont(data, f.family)
			}
			if err == nil && f.family == moreFont {
				err = noteMore(data)
			}
			if err != nil {
				fontErr = errors.Join(fontErr, fmt.Errorf("%s: %w", f.file, err))
			}
		}
	})
	return fontErr
}

var symbols = sync.OnceValue(func() *sfnt.Font {
	data, err := assets.ReadFile("assets/fonts/SymbolsNerdFontMono-Regular.ttf")
	if err != nil {
		return nil
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		return nil
	}
	return f
})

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
	if svg, ok := icons[path]; ok {
		return svg
	}
	data, err := assets.ReadFile(path)
	var svg *ui.SVG
	if err == nil {
		data = []byte(strings.Replace(string(data), "<title>", "<desc>", 1))
		data = []byte(strings.Replace(string(data), "</title>", "</desc>", 1))
		svg, _ = ui.ParseSVG(data)
	}
	icons[path] = svg
	return svg
}

// Icon draws a Lucide icon of size in clr.
func Icon(name string, size float32, clr s.Color) ui.Element {
	svg := icon(name)
	if svg == nil {
		return ui.Box().Style(s.Size(s.Px(size)))
	}
	scale := textScale()
	return ui.Icon(svg).Style(s.Size(func() s.Length { return s.Px(size * min(max(scale(), 1), 1.5)) }), s.TextColor(clr), s.NoShrink(true))
}
