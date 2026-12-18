package tuie2e

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/vt"
)

const (
	ghostTarget = "ABCDE FGHIJ KLMNO PQRST ZZZZZ QQQQQ WWWW"
	ghostStale  = "ABCDE#FGHIJ#KLMNO#PQRST#ZZZZZ#QQQQQ#WWWW"

	ghostRunTarget = " FGHIJ KLMNO PQRST ZZZZZ QQQQQ "
	ghostRunStale  = "#FGHIJ#KLMNO#PQRST#ZZZZZ#QQQQQ#"
)

func ghostCmd() string {
	return fmt.Sprintf(`timeout 300 awk 'BEGIN{`+
		`printf "\033[?1049h\033[2J\033[H\033[8;1HGHOSTREADY";fflush();`+
		`a="%s";b="%s";`+
		`for(n=0;;n++){`+
		`s=(n%%2==0)?a:b;o="\033[?2026h";`+
		`for(i=1;i<=length(s);i++){o=o sprintf("\033[5;%%dH%%s",i,substr(s,i,1))}`+
		`printf "%%s\033[?2026l",o;fflush()`+
		`}`+
		`}'; exec sleep 300`, ghostStale, ghostTarget)
}

const ghostFloodCmd = `timeout 300 awk 'BEGIN{for(n=0;;n++){printf "flood %d line of noise\n",n;fflush()}}'; exec sleep 300`

const (
	ghostFrames  = 200
	ghostOpenMax = 256 << 10
)

var (
	syncBegin = []byte("\x1b[?2026h")
	syncEnd   = []byte("\x1b[?2026l")
)

type ghostGate struct {
	mu    sync.Mutex
	b     bytes.Buffer
	start int
}

func (g *ghostGate) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.b.Write(p)
	return len(p), nil
}

func (g *ghostGate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	seen := g.b.Bytes()
	g.start = len(seen)
	if b := bytes.LastIndex(seen, syncBegin); b > bytes.LastIndex(seen, syncEnd) {
		g.start = b
	}
}

func (g *ghostGate) before() []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]byte(nil), g.b.Bytes()[:g.start]...)
}

func (g *ghostGate) since(n int) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]byte(nil), g.b.Bytes()[g.start+n:]...)
}

type ghostReplay struct {
	emu        *vt.Emulator
	cols, rows int
	judged     []byte
	frames     int
	presented  int
	redrawn    int
	torn       int
	last       string
	example    string
}

func (r *ghostReplay) feed(t *testing.T, p []byte) (rest []byte) {
	t.Helper()
	rest = p
	for {
		i := bytes.Index(rest, syncEnd)
		if i < 0 {
			return rest
		}
		seg := rest[:i+len(syncEnd)]
		rest = rest[i+len(syncEnd):]
		r.judged = append(r.judged, seg...)
		if _, err := r.emu.Write(seg); err != nil {
			t.Fatalf("replay: %v", err)
		}
		r.frames++
		row := ghostRowOf(r.emu, r.cols, r.rows)
		if row == "" {
			continue
		}
		r.presented++
		if r.last != "" && row != r.last {
			r.redrawn++
		}
		r.last = row
		if row != ghostRunTarget && row != ghostRunStale {
			r.torn++
			if r.example == "" {
				r.example = row
			}
		}
	}
}

// TestGhostTextFramesArePresentedWhole is the regression test for ghost text: a
// line a full-screen guest was rewriting in place appeared on screen with stale
// characters woven through the new ones, while the lines around it were fine.
//
// The cause was not what tuios computed but how it handed the frame over. The
// renderer writes only the cells that changed, so a frame is a cursor move and a
// run of characters; a host presenting partway through one shows the leading
// cells carrying the new text and the rest still carrying the old. On the
// reported line the changed cells were the spaces, so the tear read as junk
// sitting exactly where the spaces belonged. Every point inside an unbracketed
// frame is a tear waiting to be presented, and a busy neighbour pane keeps
// frames coming.
//
// bubbletea brackets frames in DEC 2026 itself, but only once the host answers a
// DECRQM query for the mode, and it never even asks over SSH or on Apple
// Terminal. tuios now brackets its own frames, which does not depend on an
// answer.
//
// The assertion is on the bytes, not on a sampled screen. Sampling a host
// emulator asynchronously reports tears that were never presented, because a
// snapshot can land between two PTY reads of one frame; a byte stream in which
// every frame is bracketed cannot be presented torn at all.
//
// Negative control: against a build without the bracketing, every frame is
// wrapped in hide-cursor/show-cursor and carries no DEC 2026 at all, so the
// first assertion fails with 0 bracketed frames. Verified against the parent
// commit's binary. Verified again after the replay change with the wrapping
// turned off in PostRenderWriter: 10 of 10 runs fail, each on the bytes
// written without closing a synchronized update.
//
// The renderer writes only the cells that change, so after the first draw the
// fixture row arrives as its six changing cells and never as text. The replay
// therefore starts from the host's screen at the moment the capture opens,
// built from every byte tuios wrote before it. It used to start blank, and
// passed only when the host saw GHOSTREADY a frame before the fixture row; on
// a loaded host both land in one frame and the row was "never presented".
// The capture opens at the start of a frame and ends at the end of one, and
// it lasts until the fixture row has been redrawn ghostFrames times while the
// neighbour still floods. Both guests run until the test ends, and timeout
// stops a guest that outlives its session.
func TestGhostTextFramesArePresentedWhole(t *testing.T) {
	var g ghostGate
	cols, rows := 120, 40
	term, _ := start(t, startOpts{cols: cols, rows: rows, out: &g})
	waitBoot(t, term)

	newWindow(t, term)
	enterTerminalMode(t, term)
	if err := term.SendKeys(ghostFloodCmd, tuitest.Enter); err != nil {
		t.Fatalf("start the flooding neighbour: %v", err)
	}
	leaveTerminalMode(t, term)

	newWindow(t, term)
	enterTerminalMode(t, term)
	if err := term.SendKeys(ghostCmd(), tuitest.Enter); err != nil {
		t.Fatalf("start the ghost fixture: %v", err)
	}
	if err := term.WaitForText("GHOSTREADY", shellTimeout); err != nil {
		t.Fatalf("the ghost fixture never started: %v\n%s", err, term.Snapshot())
	}

	g.open()
	r := &ghostReplay{emu: vt.NewEmulator(cols, rows), cols: cols, rows: rows}
	if _, err := r.emu.Write(g.before()); err != nil {
		t.Fatalf("replay the screen before the capture: %v", err)
	}
	var open []byte
	waitUntil(t, "the host receives frames that redraw the fixture row", 60*time.Second, func() (bool, string) {
		open = r.feed(t, g.since(len(r.judged)))
		return r.redrawn >= ghostFrames || len(open) > ghostOpenMax, fmt.Sprintf("%d of %d redraws of the fixture row in %d frames\n%s",
			r.redrawn, ghostFrames, r.frames, term.Snapshot())
	})
	if len(open) > ghostOpenMax {
		t.Fatalf("tuios wrote %d bytes to the host without closing a synchronized "+
			"update: every frame can be presented half-written", len(open))
	}
	stream := r.judged

	brackets := bytes.Count(stream, syncBegin)
	if brackets == 0 {
		t.Fatalf("not one of the %d bytes tuios wrote to the host was inside a "+
			"synchronized update: every frame can be presented half-written",
			len(stream))
	}
	if closes := bytes.Count(stream, syncEnd); closes != brackets {
		t.Errorf("synchronized updates are unbalanced: %d opened, %d closed", brackets, closes)
	}
	if outside := bytesOutsideSync(stream); outside > 0 {
		t.Errorf("%d bytes were written to the host outside any synchronized update", outside)
	}
	t.Logf("frames=%d presented=%d redrawn=%d composed-torn=%d", r.frames, r.presented, r.redrawn, r.torn)
	if r.torn > 0 {
		t.Logf("example of a frame composed mid-guest-update: %q", r.example)
	}
}

func bytesOutsideSync(stream []byte) int {
	outside, rest := 0, stream
	for len(rest) > 0 {
		i := bytes.Index(rest, syncBegin)
		if i < 0 {
			return outside + len(rest)
		}
		outside += i
		rest = rest[i+len(syncBegin):]
		j := bytes.Index(rest, syncEnd)
		if j < 0 {
			return outside
		}
		rest = rest[j+len(syncEnd):]
	}
	return outside
}

func ghostRowOf(emu *vt.Emulator, cols, rows int) string {
	for y := range rows {
		var sb strings.Builder
		for x := range cols {
			if c := emu.CellAt(x, y); c != nil && c.Content != "" {
				sb.WriteString(c.Content)
			} else {
				sb.WriteString(" ")
			}
		}
		line := sb.String()
		i := strings.Index(line, "FGHIJ")
		if i < 1 {
			continue
		}
		end := min(i-1+len(ghostRunTarget), len(line))
		return line[i-1 : end]
	}
	return ""
}
