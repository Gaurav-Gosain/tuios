package vt_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func osc133PromptsPayload(n int) []byte {
	var sb strings.Builder
	for i := range n {
		fmt.Fprintf(&sb, "\x1b]133;A\x07\x1b[32muser@host\x1b[0m:\x1b[34m~/dev\x1b[0m$ \x1b]133;B\x07git status --short %d\x1b]133;C\x07\r\n M internal/app/file_%d.go\r\n\x1b]133;D;0\x07", i, i)
	}
	return []byte(sb.String())
}

func osc8LinksPayload(n int) []byte {
	var sb strings.Builder
	for i := range n {
		fmt.Fprintf(&sb, "[%04d] \x1b]8;id=l%d;https://github.com/Gaurav-Gosain/tuios/pull/%d\x1b\\PR #%d\x1b]8;;\x1b\\ status ok\r\n", i, i, 1000+i, 1000+i)
	}
	return []byte(sb.String())
}

// BenchmarkOSC133ColoredPrompts measures writing 400 colored shell prompts
// with OSC 133 A/B/C/D markers into a 200x55 emulator.
func BenchmarkOSC133ColoredPrompts(b *testing.B) {
	data := osc133PromptsPayload(400)
	emu := vt.NewEmulator(200, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
}

// BenchmarkOSC133PaneMemory measures fresh emulator creation plus 60 colored
// shell prompts with OSC 133 markers, capturing per-pane heap cost.
func BenchmarkOSC133PaneMemory(b *testing.B) {
	data := osc133PromptsPayload(60)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		emu := vt.NewEmulator(200, 55)
		_, _ = emu.Write(data)
		_ = emu.Close()
	}
}

// BenchmarkTailTextColoredScreen measures TailText on a 200x55 screen full of
// colored output, including mirror allocation on a fresh screen and repeated reads.
func BenchmarkTailTextColoredScreen(b *testing.B) {
	var sb strings.Builder
	for y := range 55 {
		fmt.Fprintf(&sb, "\x1b[%d;1H\x1b[38;5;%dm[%02d]\x1b[0m \x1b[1magent\x1b[0m status running task_%d output line", y+1, 20+y*3, y, y)
	}
	screenData := []byte(sb.String())

	b.Run("fresh-pane", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			emu := vt.NewEmulator(200, 55)
			_, _ = emu.Write(screenData)
			got := emu.TailText(40)
			if len(got) != 40 {
				b.Fatalf("got %d rows, want 40", len(got))
			}
			_ = emu.Close()
		}
	})

	b.Run("steady-read", func(b *testing.B) {
		emu := vt.NewEmulator(200, 55)
		defer func() { _ = emu.Close() }()
		_, _ = emu.Write(screenData)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			got := emu.TailText(40)
			if len(got) != 40 {
				b.Fatalf("got %d rows, want 40", len(got))
			}
		}
	})
}

// BenchmarkOSC8LinksWrite measures writing 400 lines carrying OSC 8 hyperlinks
// into a 200x55 emulator.
func BenchmarkOSC8LinksWrite(b *testing.B) {
	data := osc8LinksPayload(400)
	emu := vt.NewEmulator(200, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
}

func liveVTHeapKB() int64 {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int64(ms.HeapAlloc) / 1024
}

// TestPaneLiveHeapAfterPromptsAndTailText reports live heap per 200x55 pane
// after running colored OSC 133 shell prompts and TailText reads.
func TestPaneLiveHeapAfterPromptsAndTailText(t *testing.T) {
	const n = 20
	data := osc133PromptsPayload(60)
	b0 := liveVTHeapKB()
	emus := make([]*vt.Emulator, n)
	for i := range n {
		emus[i] = vt.NewEmulator(200, 55)
		_, _ = emus[i].Write(data)
		_ = emus[i].TailText(40)
	}
	b1 := liveVTHeapKB()
	t.Logf("20 panes after 60 colored OSC 133 prompts + TailText(40): total=%d KB, per-pane=%d KB", b1-b0, (b1-b0)/n)
	for _, e := range emus {
		_ = e.Close()
	}
}

// TestOSC133CaptureAndTailTextParity checks OSC 133 command capture and
// TailText across colored prompts, wide runes, combining marks, tabs,
// soft-wrapped and scrollback-wrapped commands, and OSC 8 link edge cases.
func TestOSC133CaptureAndTailTextParity(t *testing.T) {
	emu := vt.NewEmulator(40, 10)
	defer func() { _ = emu.Close() }()
	var got []vt.SemanticMarker
	emu.SetCallbacks(vt.Callbacks{
		SemanticMark: func(m vt.SemanticMarker) {
			got = append(got, m)
		},
	})

	prompt := "\x1b]133;A;tuios=k1\x07\x1b[32m$\x1b[0m \x1b]133;B;tuios=k1\x07"
	run := "\r\n\x1b]133;C;tuios=k1\x07"
	done0 := "\x1b]133;D;0;tuios=k1\x07"
	doneErr := "\x1b]133;D;err=42;tuios=k1\x07"

	longCmd := "echo " + strings.Repeat("abcdefghij", 6)
	_, _ = emu.Write([]byte(
		prompt + "echo 日本語 cafe\u0301" + run + "out1\r\n" + done0 +
			prompt + longCmd + run + "out2\r\n" + doneErr +
			prompt + "for x in 1 2\r\n> echo $x\r\n> done" + run +
			strings.Repeat("scroll line\r\n", 15) + done0,
	))

	var cmds []string
	var exits []int
	for _, m := range got {
		if m.Key != "k1" {
			t.Fatalf("marker %c lost key: %q", m.Type, m.Key)
		}
		if m.Type == vt.MarkerCommandExecuted {
			cmds = append(cmds, m.CapturedText)
		}
		if m.Type == vt.MarkerCommandFinished {
			exits = append(exits, m.ExitCode)
		}
	}
	wantCmds := []string{"echo 日 本 語  cafe\u0301", longCmd, "for x in 1 2\n> echo $x\n> done"}
	if len(cmds) != len(wantCmds) {
		t.Fatalf("got %d captured commands %q, want %d", len(cmds), cmds, len(wantCmds))
	}
	for i := range wantCmds {
		if cmds[i] != wantCmds[i] {
			t.Errorf("cmd[%d] = %q, want %q", i, cmds[i], wantCmds[i])
		}
	}
	wantExits := []int{0, 42, 0}
	for i := range wantExits {
		if exits[i] != wantExits[i] {
			t.Errorf("exit[%d] = %d, want %d", i, exits[i], wantExits[i])
		}
	}

	linkEmu := vt.NewEmulator(60, 4)
	defer func() { _ = linkEmu.Close() }()
	_, _ = linkEmu.Write([]byte(
		"\x1b]8;id=a;https://example.com/a b\x1b\\X\x1b]8;;\x1b\\" +
			"\x1b]8;id=b;https://example.com/ok\x1b\\Y\x1b]8;;\x1b\\",
	))
	if c := linkEmu.CellAt(0, 0); c == nil || c.Link.URL != "https://example.com/a%20b" || c.Link.Params != "id=a" {
		t.Fatalf("space link cell = %+v", c)
	}
	if c := linkEmu.CellAt(1, 0); c == nil || c.Link.URL != "https://example.com/ok" || c.Link.Params != "id=b" {
		t.Fatalf("clean link cell = %+v", c)
	}
	if c := linkEmu.CellAt(2, 0); c != nil && c.Link.URL != "" {
		t.Fatalf("closed link leaked: %+v", c)
	}

	tailEmu := vt.NewEmulator(80, 10)
	defer func() { _ = tailEmu.Close() }()
	_, _ = tailEmu.Write([]byte("\x1b[1;1H\x1b[38;2;200;100;50mcolored\x1b[0m 日本語   \r\n\r\n\x1b[31mred\x1b[0m\t "))
	tail := tailEmu.TailText(10)
	if len(tail) != 2 || tail[0] != "colored 日本語" || tail[1] != "red" {
		t.Fatalf("TailText = %q, want [\"colored 日本語\" \"red\"]", tail)
	}
}
