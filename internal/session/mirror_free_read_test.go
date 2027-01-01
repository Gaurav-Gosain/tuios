package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/shot"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func corpusPaths(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "vt", "testdata", "corpus", "*.bin"))
	if err != nil {
		t.Fatalf("glob corpus: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no corpus streams found")
	}
	raw := filepath.Join("..", "..", "vt", "testdata", "claude_title_ghost.raw")
	if _, err := os.Stat(raw); err == nil {
		paths = append(paths, raw)
	}
	return paths
}

func fillColoredVT(cols, rows int, seed int) *vt.Emulator {
	e := vt.NewEmulator(cols, rows)
	var b strings.Builder
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;18;20;28mrow %03d seed %02d alpha beta gamma delta epsilon token-%03d\x1b[0m",
			(y*7+seed*13)%200+40, (y*11+seed*5)%200+40, (y*3+seed*17)%200+40, y, seed, y)
		for x := 62; x < cols-1; x++ {
			b.WriteByte(byte('a' + (x+y+seed)%26))
		}
		if y+1 < rows {
			b.WriteString("\r\n")
		}
	}
	_, _ = e.Write([]byte(b.String()))
	return e
}

func refGridOf(t vt.Terminal, palette *shot.Palette, scrollbackRows int, cursor bool) *shot.Grid {
	if palette == nil {
		palette = shot.XTermPalette()
	}
	cols, rows := t.Width(), t.Height()
	if cols <= 0 || rows <= 0 {
		return nil
	}
	held := t.ScrollbackLen()
	if scrollbackRows < 0 || scrollbackRows > held {
		scrollbackRows = held
	}
	g := shot.NewGrid(cols, rows+scrollbackRows, palette.FG, palette.BG)
	for i := range scrollbackRows {
		line := vt.ClipHistoryRow(t.ScrollbackLine(held-scrollbackRows+i), cols)
		row := g.Cells[i]
		for x := 0; x < cols && x < len(line); x++ {
			cell := line[x]
			row[x] = shot.MakeCell(vt.CellText(cell.Content), cell.Width, cell.Style, cell.Link, palette)
		}
	}
	for y := range rows {
		row := g.Cells[scrollbackRows+y]
		for x := range cols {
			cell := t.CellAt(x, y)
			if cell == nil {
				continue
			}
			row[x] = shot.MakeCell(vt.CellText(cell.Content), cell.Width, cell.Style, cell.Link, palette)
		}
	}
	if cursor {
		pos := t.CursorPosition()
		g.ReverseCursor(pos.X, scrollbackRows+pos.Y)
	}
	return g
}

func refScanScreen(term vt.Terminal) []string {
	width, height := term.Width(), term.Height()
	screen := make([]string, 0, height)
	var b strings.Builder
	for y := range height {
		b.Reset()
		for x := 0; x < width; x++ {
			cell := term.MainCellAt(x, y)
			if cell == nil || cell.Content == "" {
				b.WriteByte(' ')
				continue
			}
			b.WriteString(cell.Content)
			if cell.Width > 1 {
				x += cell.Width - 1
			}
		}
		screen = append(screen, strings.TrimRight(b.String(), " "))
	}
	return screen
}

func TestMirrorFreeParityOnRecordedStreams(t *testing.T) {
	palette := shot.XTermPalette()

	check := func(name string, stream []byte) {
		t.Helper()
		newEmu := vt.NewEmulator(120, 40)
		refEmu := vt.NewEmulator(120, 40)
		_, _ = newEmu.Write(stream)
		_, _ = refEmu.Write(stream)

		gotGrid := gridOf(newEmu, palette, 0, true)
		wantGrid := refGridOf(refEmu, palette, 0, true)
		if gotGrid.Cols != wantGrid.Cols || gotGrid.Rows != wantGrid.Rows {
			t.Fatalf("%s: grid size %dx%d != %dx%d", name, gotGrid.Cols, gotGrid.Rows, wantGrid.Cols, wantGrid.Rows)
		}
		for y := range wantGrid.Rows {
			for x := range wantGrid.Cols {
				if gotGrid.Cells[y][x] != wantGrid.Cells[y][x] {
					t.Fatalf("%s: cell (%d,%d) got %+v, want %+v", name, x, y, gotGrid.Cells[y][x], wantGrid.Cells[y][x])
				}
			}
		}
		gotPNG, err := shot.Render(shot.FormatPNG, gotGrid, nil)
		if err != nil {
			t.Fatalf("%s: render new: %v", name, err)
		}
		wantPNG, err := shot.Render(shot.FormatPNG, wantGrid, nil)
		if err != nil {
			t.Fatalf("%s: render ref: %v", name, err)
		}
		if !bytes.Equal(gotPNG, wantPNG) {
			t.Fatalf("%s: PNG bytes differ (%d vs %d)", name, len(gotPNG), len(wantPNG))
		}

		p := &PTY{terminal: newEmu}
		gotScreen, _, _ := p.scanScreenLocked()
		wantScreen := refScanScreen(refEmu)
		if len(gotScreen) != len(wantScreen) {
			t.Fatalf("%s: scanScreen rows %d != %d", name, len(gotScreen), len(wantScreen))
		}
		for i := range wantScreen {
			if gotScreen[i] != wantScreen[i] {
				t.Fatalf("%s: scanScreen row %d got %q, want %q", name, i, gotScreen[i], wantScreen[i])
			}
		}

		gotSnap := snapshot.Capture(newEmu, 120, 40, 50, 0)
		wantSnap := snapshot.Capture(refEmu, 120, 40, 50, 0)
		if len(gotSnap.Screen) != len(wantSnap.Screen) {
			t.Fatalf("%s: unpacked snapshot rows differ", name)
		}
		for y := range wantSnap.Screen {
			for x := range wantSnap.Screen[y] {
				if gotSnap.Screen[y][x] != wantSnap.Screen[y][x] {
					t.Fatalf("%s: snapshot cell (%d,%d) differs", name, x, y)
				}
			}
		}
		if gotSnap.IsAltScreen != wantSnap.IsAltScreen || len(gotSnap.MainScreen) != len(wantSnap.MainScreen) {
			t.Fatalf("%s: main screen snapshot differs", name)
		}
		for y := range wantSnap.MainScreen {
			for x := range wantSnap.MainScreen[y] {
				if gotSnap.MainScreen[y][x] != wantSnap.MainScreen[y][x] {
					t.Fatalf("%s: snapshot main cell (%d,%d) differs", name, x, y)
				}
			}
		}
	}

	for _, path := range corpusPaths(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		check(filepath.Base(path), data)
	}

	var syn strings.Builder
	for i := range 60 {
		fmt.Fprintf(&syn, "\x1b]133;A\x07$ \x1b]133;B\x07cmd-%02d\x1b]133;C\x07\r\n", i)
		fmt.Fprintf(&syn, "\x1b[1;38;2;220;120;40m日本語 漢字 e\u0301 👨‍👩‍👧‍👦 \x1b]8;;https://example.com/%d\x07link\x1b]8;;\x07\x1b[0m\x1b]133;D;0\x07\r\n", i)
	}
	check("synthetic-main", []byte(syn.String()))
	syn.WriteString("\x1b[?1049h\x1b[2J\x1b[H\x1b[38;5;208malt screen 日本語 line\x1b[0m")
	check("synthetic-altscreen", []byte(syn.String()))
}

func heapAllocKB() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc) / 1024
}

func newTestReadDaemon(cols, rows, panes int, altScreen bool) (*Daemon, []*PTY) {
	d := NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: true})
	sess := &Session{
		ID:   "memtest-1",
		ptys: make(map[string]*PTY, panes),
		state: &SessionState{
			Name:             "memtest",
			SessionID:        "memtest-1",
			Width:            cols,
			Height:           rows,
			CurrentWorkspace: 1,
		},
	}
	name := "memtest"
	sess.name.Store(&name)
	ptys := make([]*PTY, panes)
	for i := range panes {
		emu := vt.NewEmulator(cols, rows)
		_, _ = emu.Write([]byte("\x1b]133;A\x07$ \x1b]133;B\x07run\x1b]133;C\x07\r\n"))
		var b strings.Builder
		for y := range rows - 1 {
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;18;20;28mrow %03d seed %02d alpha beta gamma delta epsilon token-%03d\x1b[0m",
				(y*7+i*13)%200+40, (y*11+i*5)%200+40, (y*3+i*17)%200+40, y, i, y)
			for x := 62; x < cols-1; x++ {
				b.WriteByte(byte('a' + (x+y+i)%26))
			}
			b.WriteString("\r\n")
		}
		_, _ = emu.Write([]byte(b.String()))
		_, _ = emu.Write([]byte("\x1b]133;D;0\x07"))
		if altScreen {
			_, _ = emu.Write([]byte("\r\n\r\n\x1b[?1049h\x1b[38;2;120;200;250malt-screen content\x1b[0m"))
		}
		id := fmt.Sprintf("pty-%02d", i)
		winID := fmt.Sprintf("win-%02d", i)
		p := &PTY{ID: id, terminal: emu, width: cols, height: rows, marks: emu.SemanticMarkers()}
		ptys[i] = p
		sess.ptys[id] = p
		sess.state.Windows = append(sess.state.Windows, WindowState{
			ID:        winID,
			PTYID:     id,
			Workspace: 1,
			Width:     cols,
			Height:    rows,
		})
	}
	d.manager.mu.Lock()
	d.manager.sessions[name] = sess
	d.manager.mu.Unlock()
	return d, ptys
}

func TestDaemonReadVerbsLiveHeap(t *testing.T) {
	const panes = 20
	const cols, rows = 200, 55
	cs := &connState{}

	cases := []struct {
		name      string
		altScreen bool
		run       func(t *testing.T, d *Daemon, ptys []*PTY)
	}{
		{
			name: "capture-pane",
			run: func(t *testing.T, d *Daemon, _ []*PTY) {
				for i := range panes {
					pPlain, _ := json.Marshal(map[string]any{"session": "memtest", "window": fmt.Sprintf("win-%02d", i)})
					if _, verr := d.verbCapturePane(cs, pPlain); verr != nil {
						t.Fatalf("capture-pane plain %d: %v", i, verr)
					}
					pANSI, _ := json.Marshal(map[string]any{"session": "memtest", "window": fmt.Sprintf("win-%02d", i), "ansi": true})
					if _, verr := d.verbCapturePane(cs, pANSI); verr != nil {
						t.Fatalf("capture-pane ansi %d: %v", i, verr)
					}
				}
			},
		},
		{
			name: "last-command-output",
			run: func(t *testing.T, _ *Daemon, ptys []*PTY) {
				for i := range panes {
					out, _, ok := ptys[i].LastCommandOutput(false)
					if !ok || out == "" {
						t.Fatalf("LastCommandOutput %d: ok=%v len=%d", i, ok, len(out))
					}
				}
			},
		},
		{
			name: "search-panes",
			run: func(t *testing.T, d *Daemon, _ []*PTY) {
				findParams, _ := json.Marshal(map[string]any{"query": "token-042", "sessions": []string{"memtest"}})
				if _, verr := d.verbSearchPanes(cs, findParams); verr != nil {
					t.Fatalf("search-panes: %v", verr)
				}
			},
		},
		{
			name: "screenshot",
			run: func(t *testing.T, _ *Daemon, ptys []*PTY) {
				palette := shot.XTermPalette()
				for i := range panes {
					g := ptys[i].screenshotGrid(palette, 0, true)
					if g == nil || g.Cols != cols || g.Rows != rows {
						t.Fatalf("screenshotGrid %d unexpected", i)
					}
				}
			},
		},
		{
			name:      "snapshot-packed-altscreen",
			altScreen: true,
			run: func(t *testing.T, _ *Daemon, ptys []*PTY) {
				for i := range panes {
					s, finish := snapshot.CapturePacked(ptys[i].terminal, cols, rows, 100, 0)
					finish()
					if s.Width != cols || !s.IsAltScreen {
						t.Fatalf("snapshot %d unexpected", i)
					}
				}
			},
		},
		{
			name: "snapshot-unpacked",
			run: func(t *testing.T, _ *Daemon, ptys []*PTY) {
				for i := range panes {
					s := snapshot.Capture(ptys[i].terminal, cols, rows, -1, 0)
					if s.Width != cols {
						t.Fatalf("snapshot %d unexpected", i)
					}
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, ptys := newTestReadDaemon(cols, rows, panes, tc.altScreen)
			before := heapAllocKB()
			tc.run(t, d, ptys)
			after := heapAllocKB()
			t.Logf("%s (20x%dx%d) HeapAlloc KB: before=%d after=%d delta=%+d", tc.name, cols, rows, before, after, after-before)
			if after-before > 256 {
				t.Fatalf("%s retained %+d KB across %d panes (row mirrors leaked)", tc.name, after-before, panes)
			}
			runtime.KeepAlive(d)
			runtime.KeepAlive(ptys)
		})
	}
	_ = uv.EmptyCell
}

func BenchmarkScreenshotGrid(b *testing.B) {
	palette := shot.XTermPalette()
	b.Run("200x55-colored", func(b *testing.B) {
		e := fillColoredVT(200, 55, 1)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			g := gridOf(e, palette, 0, true)
			if g == nil {
				b.Fatal("nil grid")
			}
		}
	})
	b.Run("200x55-colored-first", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			b.StopTimer()
			e := fillColoredVT(200, 55, 1)
			b.StartTimer()
			g := gridOf(e, palette, 0, true)
			if g == nil {
				b.Fatal("nil grid")
			}
		}
	})
}

func BenchmarkVerbFindScreen(b *testing.B) {
	b.Run("20-panes-first", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			b.StopTimer()
			ptys := make([]*PTY, 20)
			for i := range ptys {
				ptys[i] = &PTY{terminal: fillColoredVT(200, 55, i)}
			}
			b.StartTimer()
			n := 0
			for _, p := range ptys {
				lines, _, _ := p.scanScreenLocked()
				n += len(lines)
			}
			if n != 20*55 {
				b.Fatalf("lines=%d", n)
			}
		}
	})
	b.Run("20-panes-steady", func(b *testing.B) {
		ptys := make([]*PTY, 20)
		for i := range ptys {
			ptys[i] = &PTY{terminal: fillColoredVT(200, 55, i)}
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			n := 0
			for _, p := range ptys {
				lines, _, _ := p.scanScreenLocked()
				n += len(lines)
			}
			if n != 20*55 {
				b.Fatalf("lines=%d", n)
			}
		}
	})
}
