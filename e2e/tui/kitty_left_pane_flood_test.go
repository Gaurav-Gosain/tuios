package tuie2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type kittyHost struct {
	mu          sync.Mutex
	buf         bytes.Buffer
	probe       chan struct{}
	headersOnly bool
	apc         apcState
	seen        int64
}

func newKittyHost() *kittyHost {
	return &kittyHost{probe: make(chan struct{}, 1)}
}

func (h *kittyHost) Write(p []byte) (int, error) {
	h.mu.Lock()
	h.seen += int64(len(p))
	if h.headersOnly {
		h.apc = kittyHeaders(&h.buf, p, h.apc)
	} else {
		h.buf.Write(p)
	}
	h.mu.Unlock()
	if bytes.Contains(p, []byte(da1Query)) {
		select {
		case h.probe <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

type apcState uint8

const (
	apcText apcState = iota
	apcEsc
	apcOpen
	apcKeys
	apcPayload
)

func kittyHeaders(w *bytes.Buffer, p []byte, s apcState) apcState {
	start := 0
	for i, b := range p {
		switch s {
		case apcPayload:
			if b != '\x1b' {
				continue
			}
			start, s = i, apcEsc
			continue
		case apcEsc:
			s = apcText
			if b == '_' {
				s = apcOpen
			}
		case apcOpen:
			s = apcText
			if b == 'G' {
				s = apcKeys
			}
		case apcKeys:
			if b == ';' {
				w.Write(p[start : i+1])
				s = apcPayload
				continue
			}
		}
		if b == '\x1b' {
			s = apcEsc
		}
	}
	if s != apcPayload {
		w.Write(p[start:])
	}
	return s
}

func (h *kittyHost) mark(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.buf.WriteString(phaseMark)
	h.buf.WriteString(name)
	h.buf.WriteString("\x00\x00")
}

func (h *kittyHost) bytes() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]byte(nil), h.buf.Bytes()...)
}

func (h *kittyHost) after(t *testing.T, term *tuitest.Terminal) []byte {
	t.Helper()
	waitUntil(t, "the host to hold every byte the client wrote", uiTimeout, func() (bool, string) {
		read, _ := term.Progress()
		h.mu.Lock()
		seen := h.seen
		h.mu.Unlock()
		return seen >= read, fmt.Sprintf("the host has %d of %d bytes", seen, read)
	})
	return h.bytes()
}

const (
	cellW = 10
	cellH = 20
)

func (h *kittyHost) answerProbe(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	answerKittyProbe(t, term, h.probe, 120, 40)
}

func answerKittyProbe(t *testing.T, term *tuitest.Terminal, probe <-chan struct{}, cols, rows int) {
	t.Helper()
	go func() {
		for {
			select {
			case <-probe:
				reply := fmt.Sprintf("\x1b[4;%d;%dt\x1b[6;%d;%dt", rows*cellH, cols*cellW, cellH, cellW) +
					"\x1b_Gi=1;OK\x1b\\" +
					"\x1b_Gi=2;OK\x1b\\" +
					"\x1b_Gi=3;OK\x1b\\" +
					da1Reply
				_ = term.Type(reply)
			case <-time.After(bootTimeout):
				return
			}
		}
	}()
}

func buildFrameloop(t *testing.T) string {
	t.Helper()
	frameloopOnce.Do(func() {
		dir, err := runScratchDir("frameloop")
		if err != nil {
			frameloopErr = err
			return
		}
		bin := filepath.Join(dir, "frameloop")
		build := exec.Command("go", "build", "-o", bin, "./frameloop")
		if out, err := build.CombinedOutput(); err != nil {
			frameloopErr = fmt.Errorf("build frameloop: %v\n%s", err, out)
			return
		}
		frameloopBin = bin
	})
	if frameloopErr != nil {
		t.Fatalf("%v", frameloopErr)
	}
	return frameloopBin
}

var (
	frameloopOnce sync.Once
	frameloopBin  string
	frameloopErr  error
)

func startFrameloop(t *testing.T, term *tuitest.Terminal, repaintMS int) (geom string, cols, rows, xpx, ypx int) {
	t.Helper()
	return startFrameloopOpts(t, term, repaintMS, 20, "shm")
}

func startFrameloopOpts(t *testing.T, term *tuitest.Terminal, repaintMS, fps int, transport string) (geom string, cols, rows, xpx, ypx int) {
	t.Helper()
	if transport == "shm" {
		requireDevShm(t)
	}
	bin := buildFrameloop(t)
	geom = filepath.Join(t.TempDir(), "geom")
	line := fmt.Sprintf("%s %s %d %d %s", bin, geom, fps, repaintMS, transport)
	if transport == "shm" {
		line = shmPrefixEnv + "=" + standInShmPrefix(t) + " " + line
	}
	typeLine(t, term, line)
	deadline := time.Now().Add(shellTimeout)
	for time.Now().Before(deadline) {
		if sizes := announcedSizes(geom); len(sizes) > 0 {
			s := sizes[0]
			return geom, s[0], s[1], s[2], s[3]
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the graphics app never reported its geometry\n%s", term.Snapshot())
	return "", 0, 0, 0, 0
}

func requireDevShm(t *testing.T) {
	t.Helper()
	if info, err := os.Stat("/dev/shm"); err != nil || !info.IsDir() {
		t.Skip("no /dev/shm on this host, so the shared memory guest cannot run")
	}
}

func announcedSizes(geom string) [][4]int {
	b, err := os.ReadFile(geom)
	if err != nil {
		return nil
	}
	var out [][4]int
	for line := range strings.SplitSeq(string(b), "\n") {
		var s [4]int
		if n, _ := fmt.Sscan(line, &s[0], &s[1], &s[2], &s[3]); n == 4 && s[2] > 0 {
			out = append(out, s)
		}
	}
	return out
}

var graphicsRE = regexp.MustCompile(`\x1b_G([^;\x1b]*)(?:;([^\x1b]*))?\x1b\\`)

type wireCmd struct {
	phase  string
	action string
	image  int
	cols   int
	rows   int
	srcW   int
	srcH   int
	srcX   int
	srcY   int
	pixW   int
	pixH   int
	params string
}

func wireCmds(stream []byte) []wireCmd {
	var out []wireCmd
	prevEnd, prevName := 0, "boot"
	scan := func(phase string, chunk []byte) {
		for _, m := range graphicsRE.FindAllSubmatch(chunk, -1) {
			params := string(m[1])
			c := wireCmd{phase: phase, params: params}
			for kv := range strings.SplitSeq(params, ",") {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					continue
				}
				n, _ := strconv.Atoi(v)
				switch k {
				case "a":
					c.action = v
				case "i":
					c.image = n
				case "c":
					c.cols = n
				case "r":
					c.rows = n
				case "w":
					c.srcW = n
				case "h":
					c.srcH = n
				case "x":
					c.srcX = n
				case "y":
					c.srcY = n
				case "s":
					c.pixW = n
				case "v":
					c.pixH = n
				}
			}
			out = append(out, c)
		}
	}
	for _, m := range markRE.FindAllSubmatchIndex(stream, -1) {
		scan(prevName, stream[prevEnd:m[0]])
		prevEnd, prevName = m[1], string(stream[m[2]:m[3]])
	}
	scan(prevName, stream[prevEnd:])
	return out
}

// TestKittyLeftPaneImageSurvivesRightPaneFlood is the report: image left, shell
// right, shared borders, and `ls` on a loop in the right pane. The left pane is
// not resized, nothing is dragged, and its own guest keeps drawing the same
// frame at the same size throughout. Every placement the host is given for that
// image must therefore describe the same rectangle, in every phase.
func TestKittyLeftPaneImageSurvivesRightPaneFlood(t *testing.T) {
	host := newKittyHost()
	term, _ := start(t, startOpts{
		cols: 120, rows: 40,
		args: []string{"--shared-borders"},
		env:  []string{"TUIOS_SIXEL_GRAPHICS=0"},
		out:  host,
	})
	host.answerProbe(t, term)
	waitBoot(t, term)
	newWindow(t, term)
	newWindow(t, term)
	enableTiling(t, term)
	waitWindowCount(t, term, 2, "two tiled panes")

	clickToType(t, term, 20, 12)
	runInShell(t, term, "echo IMAG\"\"EPANE", "IMAGEPANE", shellTimeout)
	_, cols, rows, xpx, ypx := startFrameloop(t, term, 0)
	t.Logf("left pane: %dx%d cells, %dx%d px (%d x %d px per cell)",
		cols, rows, xpx, ypx, xpx/cols, ypx/rows)
	leaveTerminalMode(t, term)

	host.mark("image-only")
	time.Sleep(3 * time.Second)

	clickToType(t, term, 95, 12)
	typeLine(t, term, "while :; do ls; done")
	leaveTerminalMode(t, term)

	host.mark("neighbour-flood")
	time.Sleep(6 * time.Second)

	if dump := os.Getenv("TUIOS_KITTY_CAPTURE"); dump != "" {
		if err := os.WriteFile(dump, host.bytes(), 0o644); err != nil {
			t.Fatalf("write capture: %v", err)
		}
	}

	assertWholeImage(t, term, host.bytes(), cols, rows, xpx, ypx)
}

func assertWholeImage(t *testing.T, term *tuitest.Terminal, stream []byte, cols, rows, xpx, ypx int) {
	t.Helper()
	cmds := wireCmds(stream)
	var drawing []wireCmd
	for _, c := range cmds {
		if c.action == "p" || c.action == "T" || (c.action == "t" && c.cols > 0) {
			drawing = append(drawing, c)
		}
	}
	if len(drawing) == 0 {
		t.Fatalf("no placement ever reached the host; commands seen:\n%s\n%s",
			summarise(cmds), term.Snapshot())
	}

	shapes := map[string]int{}
	for _, c := range drawing {
		shapes[fmt.Sprintf("%s a=%s c=%d r=%d src=%d,%d %dx%d",
			c.phase, c.action, c.cols, c.rows, c.srcX, c.srcY, c.srcW, c.srcH)]++
	}
	t.Logf("what the host was told to draw, by phase:\n%s", tally(shapes))

	var bad []string
	for _, c := range drawing {
		switch {
		case c.cols != cols || c.rows != rows:
			bad = append(bad, fmt.Sprintf("phase=%s cells=%dx%d want %dx%d: %q",
				c.phase, c.cols, c.rows, cols, rows, c.params))
		case c.srcX != 0 || c.srcY != 0 ||
			(c.srcW != 0 && c.srcW != xpx) || (c.srcH != 0 && c.srcH != ypx):
			bad = append(bad, fmt.Sprintf("phase=%s source=%d,%d %dx%d of a %dx%d image: %q",
				c.phase, c.srcX, c.srcY, c.srcW, c.srcH, xpx, ypx, c.params))
		}
	}
	if len(bad) > 0 {
		t.Fatalf("%d of %d draw commands did not describe the whole %dx%d image in the "+
			"pane's whole %dx%d cells:\n%s",
			len(bad), len(drawing), xpx, ypx, cols, rows, strings.Join(uniq(bad), "\n"))
	}
}

func summarise(cmds []wireCmd) string {
	seen := map[string]int{}
	for _, c := range cmds {
		seen["a="+c.action]++
	}
	return tally(seen)
}

func tally(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "  %6d  %s\n", m[k], k)
	}
	return b.String()
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > 20 {
		return append(out[:20], fmt.Sprintf("... and %d more distinct", len(out)-20))
	}
	return out
}
