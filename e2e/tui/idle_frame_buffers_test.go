package tuie2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/pprof/profile"
)

// TestIdleClientFreesItsFrameBuffers: once the client has been idle for the
// cleanup interval, it frees the compositor's canvas. It is a cell buffer the
// size of the screen, 8 bytes a cell (91 KB at 207x55), and an idle client held it for as
// long as nothing moved. The next key builds it again and draws the pane as
// before.
//
// The client records every allocation in its heap profile
// (GODEBUG=memprofilerate=1), so a held buffer always shows. The test reads
// the profile in its binary form: the text form of that profile is about
// 60 MB and took over 10 s on a CI runner. The canvas is matched by its
// whole allocation stack down to GetCanvas: other cell buffers come from the
// same cell.(*Buffer).Resize, and the frame check's scratch canvas lives for
// the whole run.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md,
// TestIdleClientFreesItsFrameBuffers): with the releaseFrameBuffers call cut
// from View, the test fails at "the idle client still holds". With the old
// frame of a theme transition drawn from the frame text alone, it fails at
// "started from a blank frame".
func TestIdleClientFreesItsFrameBuffers(t *testing.T) {
	requireReal(t, "reads the heap of the real client")
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\ntheme = \"tokyonight\"\ntheme_transition = \"circle\"\ntheme_transition_duration = 2000\n")
	term := startIn(t, base, startOpts{
		cols: perfCols, rows: perfRows,
		animations: true,
		args:       []string{"new", "frames", "--pprof", addr},
		env:        append(perfEnvVars(), "TUIOS_CLEANUP_SECONDS=2", "GODEBUG=memprofilerate=1"),
	})
	waitBoot(t, term)
	for range 3 {
		newWindow(t, term)
	}
	enterTerminalMode(t, term)
	typeLine(t, term, "echo BEFORE$((1+1))IDLE")
	if err := term.WaitForText("BEFORE2IDLE", uiTimeout); err != nil {
		t.Fatalf("the first line never showed: %v\n%s", err, term.Snapshot())
	}

	heap, err := readHeapProfile(addr)
	if err != nil {
		t.Fatalf("read the client heap profile: %v", err)
	}
	canvas := uint64(perfCols * perfRows * 8)
	busy := heapBytesFrom(heap, frameBufferAllocs)
	if busy < canvas {
		t.Fatalf("the busy client holds %d KiB of canvas, want at least %d KiB: the profile does not see them", busy/1024, canvas/1024)
	}
	t.Logf("the busy client holds %d KiB of canvas", busy/1024)

	var held uint64
	waitUntil(t, "the idle client never freed its canvas", 30*time.Second, func() (bool, string) {
		heap, err := readHeapProfile(addr)
		if err != nil {
			return false, err.Error()
		}
		held = heapBytesFrom(heap, frameBufferAllocs)
		return held < canvas/2, fmt.Sprintf("the idle client still holds %d KiB of canvas", held/1024)
	})
	t.Logf("the idle client holds %d KiB of canvas", held/1024)

	shown := term.Snapshot()
	if out, err := tuiosCLI(t, base, "set-config", "--no-save", "-s", "frames", "appearance.theme", "catppuccin_mocha"); err != nil {
		t.Fatalf("set the theme: %v: %s", err, out)
	}
	var first string
	waitUntil(t, "the theme change drew no frame", uiTimeout, func() (bool, string) {
		first = term.Snapshot()
		return first != shown, first
	})
	if !strings.Contains(first, "BEFORE2IDLE") {
		t.Fatalf("ASSERTION: the theme transition after the release started from a blank frame:\n%s", first)
	}

	typeLine(t, term, "echo AFTER$((1+1))IDLE")
	if err := term.WaitForText("AFTER2IDLE", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the first key after the release drew nothing: %v\n%s", err, term.Snapshot())
	}
	if !strings.Contains(term.Snapshot(), "BEFORE2IDLE") {
		t.Fatalf("ASSERTION: the frame after the release lost the text drawn before it:\n%s", term.Snapshot())
	}
}

func readHeapProfile(addr string) (*profile.Profile, error) {
	body, err := httpGet(fmt.Sprintf("http://%s/debug/pprof/heap?gc=1", addr))
	if err != nil {
		return nil, err
	}
	return profile.Parse(strings.NewReader(body))
}

func heapBytesFrom(p *profile.Profile, chains [][]string) uint64 {
	inuse := -1
	for i, st := range p.SampleType {
		if st.Type == "inuse_space" {
			inuse = i
		}
	}
	if inuse < 0 {
		return 0
	}
	var total uint64
	for _, s := range p.Sample {
		for _, chain := range chains {
			if stackStartsWith(callers(s, len(chain)), chain) {
				total += uint64(s.Value[inuse])
				break
			}
		}
	}
	return total
}

func callers(s *profile.Sample, n int) []string {
	var names []string
	for _, loc := range s.Location {
		for _, line := range loc.Line {
			if line.Function == nil || strings.HasPrefix(line.Function.Name, "runtime.") {
				continue
			}
			names = append(names, line.Function.Name)
			if len(names) == n {
				return names
			}
		}
	}
	return names
}

func stackStartsWith(frames, chain []string) bool {
	if len(frames) < len(chain) {
		return false
	}
	for i, want := range chain {
		if !strings.Contains(frames[i], want) {
			return false
		}
	}
	return true
}

var frameBufferAllocs = [][]string{
	{"cell.(*Buffer).Resize", "cell.NewBuffer", "app.newFrameCanvas", "(*OS).GetCanvas"},
}
