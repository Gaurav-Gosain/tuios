//go:build mygo0

package phone

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"golang.org/x/image/font/sfnt"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

var agentLines = []string{
	"⏵⏵ accept edits on (shift+tab to cycle) · ← for agents",
	"⏵⏵ auto mode on (shift+tab to cycle)",
	"⏸ plan mode on (shift+tab to cycle) · ? for shortcuts",
	"⏵⏵ bypass permissions on (shift+tab to cycle)",
	"⏺ Read(main.go)",
	"  ⎿  Read 120 lines (ctrl+o to expand)",
	"✻ Thinking… (12s · ↓ 1.2k tokens · esc to interrupt)",
	"· ✢ ✳ ✶ ✻ ✽ ✦ ✧ ◐ ◓ ◑ ◒",
	"☐ To do  ☑ Done  ☒ Stopped  ✓ ✔ ✗ ✘",
	"• Ran go test ./...",
	"  └ ok  ›  ▌ gpt-5 high · 98% left · ~/src",
	"⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏ Working",
	"╭─ ❯ main ⇡2 ⇣1 ✱ ≡ ⚡ ⚠ ★ ☆ ⚒ ⚙",
	"⌘ ⌥ ⇧ ⌃ ⏎ ↵ ⌫ ⇥ ⎋ ␣ ⌕ ⧉ ⟳ ↻ ↳ ↯",
	"⬢ ⬡ ◆ ◇ ◈ ■ □ ▪ ▫ ▸ ▾ ▶ ◀ ● ○ ◉",
	"⏴⏵⏶⏷ ⏸ ⏹ ⏺ ⎯⎯⎯ ⣾⣽⣻⢿⡿⣟⣯⣷",
	"▁▂▃▄▅▆▇█ ▏▎▍▌▋▊▉ ░▒▓ 🬀🬁🬂🬃 🭬🭮",
	"┌─┬─┐ ┏━┳━┓ ╔═╦═╗ ╌┄┈ ┆┊ ╴╵╶╷",
	string([]rune{0xe0b0, ' ', 0xe0b2, ' ', 0xe0a0, ' ', 0xf07b, ' ', 0xf121, ' ', 0xe706, ' ', 0xf408}),
	"∙ … ≤ ≥ ≠ ≈ ∞ → ← ↑ ↓ ↔ ⇒ ⇐ ⇄ ⇅",
}

func fontHas(t *testing.T, file string) func(rune) bool {
	t.Helper()
	data, err := assets.ReadFile("assets/fonts/" + file)
	if err != nil {
		t.Fatal(err)
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	var buf sfnt.Buffer
	return func(r rune) bool {
		i, err := f.GlyphIndex(&buf, r)
		return err == nil && i != 0
	}
}

// TestEveryTerminalSymbolHasAGlyph holds the characters of the screens of
// Claude Code, Codex, Antigravity, tuios and common prompts, and the whole
// blocks they come from, to the fonts in the app. Android has no glyph for
// many of them, so one that only a font of the system has does not count,
// except an emoji, which is two cells wide. No free font has U+2B96.
func TestEveryTerminalSymbolHasAGlyph(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	mono, bold, nerd := fontHas(t, "JetBrainsMono-400.ttf"), fontHas(t, "JetBrainsMono-700.ttf"), fontHas(t, "SymbolsNerdFontMono-Regular.ttf")
	shows := func(r rune) bool {
		return drawn(r) || moreRunes[r] || mono(r) && bold(r) || unicode.Is(unicode.Co, r) && nerd(r)
	}
	missing := map[rune]bool{}
	for _, line := range agentLines {
		for _, r := range line {
			if !shows(r) {
				missing[r] = true
			}
		}
	}
	except := []rune{0x23eb, 0x23ec, 0x23f0, 0x2705, 0x270a, 0x2728, 0x274c, 0x274e, 0x2754, 0x2755, 0x2795, 0x2796, 0x2797, 0x27b0, 0x27bf, 0x2b96}
	for _, span := range [][2]rune{{0x2190, 0x23ff}, {0x2500, 0x28ff}, {0x2900, 0x297f}, {0x2b00, 0x2bff}, {0x1fb00, 0x1fbca}} {
		for r := span[0]; r <= span[1]; r++ {
			if unicode.IsGraphic(r) && !slices.Contains(except, r) && !shows(r) {
				missing[r] = true
			}
		}
	}
	for r := range missing {
		t.Errorf("U+%04X %c has no glyph in the app's fonts", r, r)
	}
}

// TestSymbolsKeepToTheirCell draws each symbol with an empty cell on both
// sides. It shows, in the color of the text, and does not touch the cells
// beside it.
func TestSymbolsKeepToTheirCell(t *testing.T) {
	const cols, rows = 40, 24
	var all []rune
	for _, line := range agentLines {
		for _, r := range line {
			if r > 0x2010 && r != 0x26a1 && !unicode.Is(unicode.Co, r) && !slices.Contains(all, r) {
				all = append(all, r)
			}
		}
	}
	term := termview.New(cols, rows, termview.Palette{}, nil)
	at := func(i int) (x, y int) { return i % 13 * 3, i / 13 }
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J\x1b[?25l\x1b[38;2;0;255;0m")
	for i, r := range all {
		x, y := at(i)
		b.WriteString("\x1b[" + itoa(y+1) + ";" + itoa(x+2) + "H" + string(r))
	}
	_, _ = term.Write([]byte(b.String()))
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.SystemDark = true
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
	tt := ui.NewTesterWith(a.View, 420, 852, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	for range 4 {
		tt.Frame()
	}
	img := tt.Image()
	if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
		keep(t, img, filepath.Join(dir, "symbols.png"))
	}
	if len(all) > 13*rows {
		t.Fatalf("%d symbols do not fit", len(all))
	}
	probe := termview.New(cols, rows, termview.Palette{}, nil)
	_, _ = probe.Write([]byte("\x1b[H\x1b[2J\x1b[?25l\x1b[48;2;0;255;0m \x1b[" + itoa(rows) + ";" + itoa(cols) + "H "))
	a.panes = map[string]Pane{}
	a.B = &artBackend{t: probe}
	for range 4 {
		tt.Frame()
	}
	area := bounds(tt.Image(), rgb{0, 255, 0})
	cellW, cellH := float64(area.Dx())/cols, float64(area.Dy())/rows
	for i, r := range all {
		x, y := at(i)
		box := func(col int) image.Rectangle {
			return image.Rect(area.Min.X+int(float64(col)*cellW), area.Min.Y+int(float64(y)*cellH), area.Min.X+int(float64(col+1)*cellW), area.Min.Y+int(float64(y+1)*cellH))
		}
		if n, bad := ink(img, box(x+1)); n < 4 || bad > 0 {
			t.Errorf("U+%04X %c: %d pixels of the text color, %d of others", r, r, n, bad)
		}
		for _, side := range []int{x, x + 2} {
			if n, _ := ink(img, box(side).Inset(1)); n > 0 && (drawn(r) || moreRunes[r]) {
				t.Errorf("U+%04X %c: %d pixels in the cell beside it", r, r, n)
			}
		}
	}
}

func ink(img *image.RGBA, r image.Rectangle) (text, other int) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if max(c.R, c.B) > 60 {
				other++
			}
			if c.G > 45 {
				text++
			}
		}
	}
	return text, other
}

// TestModeLines draws the lines of the agents, for a look at them.
func TestModeLines(t *testing.T) {
	dir := os.Getenv("TUIOS_QA_FRAMES")
	if dir == "" {
		t.Skip("TUIOS_QA_FRAMES is not set")
	}
	term := termview.New(58, 24, TermPalette(NewStyle(true)), nil)
	_, _ = term.Write([]byte("\x1b[H\x1b[2J" + strings.Join(agentLines, "\r\n") + "\r\n\x1b[1;35m⏵⏵ auto mode\x1b[0m \x1b[1;36m⏸ plan mode\x1b[0m"))
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.SystemDark = true
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "claude"}, false)
	tt := ui.NewTesterWith(a.View, 560, 720, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	for range 4 {
		tt.Frame()
	}
	keep(t, tt.Image(), filepath.Join(dir, "modes.png"))
}

// TestEveryChatSymbolHasAGlyph holds the same characters to each font of a
// conversation. Android looks in one family for a text, so another font of the
// app does not count here.
func TestEveryChatSymbolHasAGlyph(t *testing.T) {
	for _, name := range []string{"Inter-400", "Inter-500", "Inter-600", "JetBrainsMono-400", "JetBrainsMono-700"} {
		has := fontHas(t, name+".ttf")
		var missing []rune
		for _, line := range agentLines {
			for _, r := range line {
				legacy := r >= 0x1fb00 && r <= 0x1fbff
				if r != 0x26a1 && !legacy && !unicode.Is(unicode.Co, r) && !has(r) && !slices.Contains(missing, r) {
					missing = append(missing, r)
				}
			}
		}
		if len(missing) > 0 {
			t.Errorf("%s has no glyph for %d characters: %s", name, len(missing), string(missing))
		}
	}
}

// TestChatSymbols draws a conversation with the lines of the agents, for a
// look at them.
func TestChatSymbols(t *testing.T) {
	dir := os.Getenv("TUIOS_QA_FRAMES")
	if dir == "" {
		t.Skip("TUIOS_QA_FRAMES is not set")
	}
	lines := slices.DeleteFunc(slices.Clone(agentLines), func(l string) bool {
		return strings.ContainsFunc(l, func(r rune) bool { return unicode.Is(unicode.Co, r) })
	})
	b, a, tt := talkApp(t, 0, 560, 1500)
	b.entries = append(b.entries,
		appui.Entry{ID: "1", Role: "user", Kind: "text", Text: "Show ⏺ and ☐ and ⏵⏵"},
		appui.Entry{ID: "2", Role: "assistant", Kind: "text", Text: strings.Join(lines, "\n\n") + "\n\n**⏺ bold ☐ ⎿** and `⏺ code ☐ ⎿`\n\n```\n" + strings.Join(lines[4:9], "\n") + "\n```"})
	a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, false)
	tt.SetScale(2)
	for range 30 {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	keep(t, tt.Image(), filepath.Join(dir, "chat.png"))
}
