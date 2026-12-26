package input

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func feelBenchOS(tb testing.TB) (*app.OS, *terminal.Window) {
	tb.Helper()
	em := vt.NewEmulator(120, 40)
	tb.Cleanup(func() { _ = em.Close() })
	em.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	var b strings.Builder
	for i := range vt.DefaultScrollbackSize + 200 {
		switch i % 4 {
		case 0:
			fmt.Fprintf(&b, "\x1b[32m[%05d/99999]\x1b[0m CC src/module_%03d/file_%05d.c -o build/obj/%x.o -O2 -Wall\r\n",
				i, i%97, i*7919%100003, i*2654435761)
		case 1:
			fmt.Fprintf(&b, "\x1b[38;5;208mWARN\x1b[0m  [%05d] long wrapped line: %s\r\n", i, strings.Repeat("checking graph edge ", 7))
		case 2:
			fmt.Fprintf(&b, "\x1b[38;2;97;175;239mINFO\x1b[0m  [%05d] 日本語テスト deploy 🚀 \x1b]8;id=l;https://example.com/%d\x1b\\doc-%d\x1b]8;;\x1b\\\r\n", i, i%10, i)
		default:
			fmt.Fprintf(&b, "      [%05d] plain log line value=%d status=ok\r\n", i, i*13)
		}
	}
	data := []byte(b.String())
	for off := 0; off < len(data); off += 32 * 1024 {
		_, _ = em.Write(data[off:min(off+32*1024, len(data))])
	}
	w := &terminal.Window{
		ID:        "feel-win-1",
		Terminal:  em,
		Width:     122,
		Height:    42,
		Workspace: 1,
	}
	cfg := config.DefaultConfig()
	o := app.NewOS(app.OSOptions{
		UserConfig:      cfg,
		KeybindRegistry: config.NewKeybindRegistry(cfg),
	})
	o.Width, o.Height = 122, 42
	o.EffectiveWidth, o.EffectiveHeight = 122, 42
	o.Windows = []*terminal.Window{w}
	o.CurrentWorkspace = 1
	o.FocusedWindow = 0
	return o, w
}

func BenchmarkFeelSearchKeyToHit10k(b *testing.B) {
	o, w := feelBenchOS(b)
	w.EnterCopyMode()
	cm := w.CopyMode
	cm.State = terminal.CopyModeSearch
	cm.SearchOrigin = terminal.SearchOrigin{Line: w.ScrollbackLen(), Row: 0, CursorX: 0}
	key := tea.KeyPressMsg{Code: '_', Text: "_"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		cm.SearchCache = terminal.SearchCache{}
		cm.Search.Set("module_042/file")
		_, _ = HandleCopyModeKey(key, o, w)
		if len(cm.SearchMatches) == 0 {
			b.Fatal("expected matches")
		}
	}
}

func BenchmarkFeelCopy5kKeyToClipboard(b *testing.B) {
	o, w := feelBenchOS(b)
	yKey := tea.KeyPressMsg{Code: 'y', Text: "y"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w.EnterCopyMode()
		cm := w.CopyMode
		cm.State = terminal.CopyModeVisualLine
		cm.VisualStart = terminal.Position{X: 0, Y: 2500}
		cm.VisualEnd = terminal.Position{X: 119, Y: 7499}
		_, cmd := HandleCopyModeKey(yKey, o, w)
		if cmd == nil {
			b.Fatal("expected clipboard cmd")
		}
		if msg := cmd(); msg == nil {
			b.Fatal("empty clipboard msg")
		}
	}
}
