//go:build ghostty

package vt

import "testing"

func TestGhosttyAltScreenCrossModeExit(t *testing.T) {
	cases := []struct {
		name string
		seq  string
	}{
		{"1049h then 1047l", "main\x1b[?1049halt\x1b[?1047l"},
		{"1049h then 47l", "main\x1b[?1049halt\x1b[?47l"},
		{"1047h then 1049l", "main\x1b[?1047halt\x1b[?1049l"},
		{"47h then 1049l", "main\x1b[?47halt\x1b[?1049l"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newDiffPair(t, 20, 5)
			p.write(t, []byte(tc.seq))
			if a, g := p.pure.IsAltScreen(), p.gh.IsAltScreen(); a != g || g {
				t.Fatalf("after %q: IsAltScreen pure=%v ghostty=%v, want both false", tc.seq, a, g)
			}
			p.gh.mu.Lock()
			live := p.gh.activeAltLiveLocked()
			p.gh.mu.Unlock()
			if live {
				t.Fatalf("after %q: activeAltLiveLocked = true, want false", tc.seq)
			}
		})
	}
}

func TestGhosttyMouseCacheTransitions(t *testing.T) {
	p := newDiffPair(t, 20, 5)
	check := func(step string) {
		t.Helper()
		if a, g := p.pure.HasMouseMode(), p.gh.HasMouseMode(); a != g {
			t.Errorf("%s: HasMouseMode pure=%v ghostty=%v", step, a, g)
		}
		if a, g := p.pure.HasAllMotionMode(), p.gh.HasAllMotionMode(); a != g {
			t.Errorf("%s: HasAllMotionMode pure=%v ghostty=%v", step, a, g)
		}
		if a, g := p.pure.HasCellMotionMode(), p.gh.HasCellMotionMode(); a != g {
			t.Errorf("%s: HasCellMotionMode pure=%v ghostty=%v", step, a, g)
		}
		if a, g := p.pure.HasPixelMouseMode(), p.gh.HasPixelMouseMode(); a != g {
			t.Errorf("%s: HasPixelMouseMode pure=%v ghostty=%v", step, a, g)
		}
		ev := MouseClick{X: 3, Y: 2, Button: MouseLeft}
		if a, g := p.pure.EncodeMouseEvent(ev), p.gh.EncodeMouseEvent(ev); a != g {
			t.Errorf("%s: click pure=%q ghostty=%q", step, a, g)
		}
		rel := MouseRelease{X: 3, Y: 2, Button: MouseLeft}
		if a, g := p.pure.EncodeMouseEvent(rel), p.gh.EncodeMouseEvent(rel); a != g {
			t.Errorf("%s: release pure=%q ghostty=%q", step, a, g)
		}
	}
	steps := []struct {
		name string
		seq  string
	}{
		{"x10 on", "\x1b[?9h"},
		{"x10 and normal", "\x1b[?1000h"},
		{"normal off leaves x10", "\x1b[?1000l"},
		{"x10 off", "\x1b[?9l"},
		{"button and sgr", "\x1b[?1002h\x1b[?1006h"},
		{"all motion and pixel", "\x1b[?1003h\x1b[?1016h"},
		{"all off", "\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1016l"},
	}
	for _, s := range steps {
		p.write(t, []byte(s.seq))
		check(s.name)
	}
}

func BenchmarkGhosttyModeRefreshMouseOff(b *testing.B) {
	term := NewGhosttyTerminal(120, 40)
	defer func() { _ = term.Close() }()
	frame := []byte("\x1b[?2026h\x1b[Hhello world\x1b[?2026l")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _ = term.Write(frame)
	}
}

func BenchmarkGhosttyModeRefreshMouseOn(b *testing.B) {
	term := NewGhosttyTerminal(120, 40)
	defer func() { _ = term.Close() }()
	_, _ = term.Write([]byte("\x1b[?1000h\x1b[?1006h"))
	frame := []byte("\x1b[?2026h\x1b[Hhello world\x1b[?2026l")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _ = term.Write(frame)
	}
}
