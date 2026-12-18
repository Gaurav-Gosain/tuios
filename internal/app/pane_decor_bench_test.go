package app

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

// BenchmarkDecoratedPaneKeystroke is the frame one line of output costs in a
// pane that shows links, and in a dimmed unfocused pane beside a focused
// one, drawn from cells and on the string path (fastPathDisabled).
func BenchmarkDecoratedPaneKeystroke(b *testing.B) {
	orig := config.Global
	config.Global.Motion = config.MotionNone
	b.Cleanup(func() { config.Global = orig })
	urls := strings.Repeat("build log line with https://example.com/path/to/thing and more text\r\n", 40)
	for _, scene := range []string{"links", "dim"} {
		for _, path := range []string{"string", "cells"} {
			b.Run(scene+"/"+path, func(b *testing.B) {
				var m *OS
				if scene == "links" {
					m = tiledKeystrokeOS(b, 1, realCols, realRows)
				} else {
					m = tiledKeystrokeOS(b, 2, realCols, realRows)
					m.Settings.DimUnfocused = 40
				}
				m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
				b.Cleanup(m.CloseScreen)
				w := m.Windows[len(m.Windows)-1]
				w.WriteOutput([]byte("\x1b[2J\x1b[H" + urls))
				for _, x := range m.Windows {
					x.MarkContentDirty()
				}
				fastPathDisabled = path == "string"
				b.Cleanup(func() { fastPathDisabled = false })
				frame := func() {
					m.renderSkipped = false
					_ = m.View()
					m.screen.Commit()
				}
				frame()
				i := 0
				b.ReportAllocs()
				for b.Loop() {
					w.WriteOutput(fmt.Appendf(nil, "\x1b[5;3H%c", 'a'+byte(i%26)))
					w.MarkContentDirty()
					frame()
					i++
				}
			})
		}
	}
}
