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

//go:embed assets/fonts/SymbolsNerdFontMono-LICENSE.txt assets/fonts/Noto-OFL.txt assets/icons/*.svg assets/brands/*.svg
var assets embed.FS

var (
	//go:embed assets/fonts/Inter-400.ttf
	interRegular []byte
	//go:embed assets/fonts/Inter-500.ttf
	interMedium []byte
	//go:embed assets/fonts/Inter-600.ttf
	interSemibold []byte
	//go:embed assets/fonts/JetBrainsMono-400.ttf
	monoRegular []byte
	//go:embed assets/fonts/JetBrainsMono-700.ttf
	monoBold []byte
	//go:embed assets/fonts/SymbolsNerdFontMono-Regular.ttf
	symbolData []byte
	//go:embed assets/fonts/TuiosMore-Regular.ttf
	moreData []byte
)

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

var phoneFonts = []struct {
	file, family string
	data         []byte
}{
	{"Inter-400.ttf", UIFont, interRegular},
	{"Inter-500.ttf", UIFont, interMedium},
	{"Inter-600.ttf", UIFont, interSemibold},
	{"JetBrainsMono-400.ttf", MonoFont, monoRegular},
	{"JetBrainsMono-700.ttf", MonoFont, monoBold},
	{"SymbolsNerdFontMono-Regular.ttf", symbolsFont, symbolData},
	{"TuiosMore-Regular.ttf", moreFont, moreData},
}

var (
	textFonts     = sync.OnceValue(func() error { return registerFonts(false) })
	terminalFonts = sync.OnceValue(func() error { return registerFonts(true) })
)

func registerFonts(terminal bool) error {
	var failures error
	for _, f := range phoneFonts {
		if (f.family == symbolsFont || f.family == moreFont) != terminal {
			continue
		}
		err := ui.RegisterFont(f.data, f.family)
		if err == nil && f.family == moreFont {
			err = noteMore(f.data)
		}
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("%s: %w", f.file, err))
		}
	}
	return failures
}

// RegisterTextFonts loads the text faces used on Home.
func RegisterTextFonts() error { return textFonts() }

// RegisterFonts registers all faces, including the terminal symbols.
func RegisterFonts() error { return errors.Join(textFonts(), terminalFonts()) }

var symbols = sync.OnceValue(parseSymbols)

func parseSymbols() *sfnt.Font {
	f, _ := sfnt.Parse(symbolData)
	return f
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
