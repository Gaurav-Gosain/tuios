package app

import (
	"io"
	"os"
	"strconv"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// The settle probe is how a test waits for the client to catch up, rather
// than for a guess of how long that takes. The test writes an APC to the
// client's input,
//
//	ESC _ tuios-settle;ID ESC \
//
// which the client reads in order with the keys sent before it. With the
// settle_marks knob set to a file, the client draws the output its panes
// have read so far, outside the frame pacing, and answers the probe once that
// frame is written to the terminal, not only queued: it appends one line,
//
//	ID SENT BUSY SCREEN
//
// SENT is the number of bytes the client had written to its terminal by
// then, so the test can wait until it has read as many. BUSY is true while
// the frame still moves toward an end (see settleBusy), and the test probes
// again. Pane output that arrives
// after the probe does not make the client busy: a pane that prints without
// end would keep it busy for good. SCREEN is false for a client without its own screen, whose frames
// Bubble Tea's renderer writes later, on its own goroutine.
//
// Without the knob the probe is an unknown APC like any other, and the
// client does nothing for it. Nothing here runs at idle.

// settleProbeTag starts the payload of a settle probe.
const settleProbeTag = "tuios-settle;"

// settleMarks is the file the answers go to, "" when the knob is not set.
var settleMarks = sync.OnceValue(func() string { return testknob.String("settle_marks") })

// countedWriter counts what it writes to the terminal, for a writer that
// does not go through the PostRenderWriter. Only a client with the knob set
// wraps one.
type countedWriter struct{ w io.Writer }

func (c countedWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	testknob.Wrote(n)
	return n, err
}

// countWrites returns w counted when the settle_marks knob is set, and w
// itself otherwise.
func countWrites(w io.Writer) io.Writer {
	if settleMarks() == "" {
		return w
	}
	return countedWriter{w}
}

// announceSettleProbes creates the marks file, which tells a test that this
// client answers probes. An older client never creates it, and the test
// pauses for it as it always did. BindProgram calls it.
func announceSettleProbes() {
	if p := settleMarks(); p != "" {
		if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_ = f.Close()
		}
	}
}

// takeSettleProbe reports whether msg is a settle probe, and keeps its ID to
// answer after the next flush.
func (m *OS) takeSettleProbe(msg tea.Msg) bool {
	e, ok := msg.(uv.UnknownApcEvent)
	if !ok || settleMarks() == "" {
		return false
	}
	_, id, found := strings.Cut(string(e), settleProbeTag)
	if !found {
		return false
	}
	id = strings.TrimSuffix(id, "\x1b\\")
	m.settleOwed = append(m.settleOwed, id)
	return true
}

// settleBusy reports whether the frame is still changing on its own toward
// an end: a live effect that is not held (see effect.held). A held effect,
// such as the screen saver, lasts as long as its cause, so a client that shows
// one would never settle.
func (m *OS) settleBusy() bool {
	for i := range effects {
		if !effects[i].held && effects[i].live(m) {
			return true
		}
	}
	return false
}

// answerSettleProbes writes the answer to each probe taken since the last
// flush. handleFlush calls it after the frame is written.
func (m *OS) answerSettleProbes() {
	if len(m.settleOwed) == 0 {
		return
	}
	busy := m.settleBusy()
	// Commit only queues the frame for the writer goroutine. Write it here,
	// so the count below includes it. Without this, a loaded machine answered
	// before the frame for the keys was written, and the test read the old
	// screen.
	if m.screen != nil {
		m.screen.Sync()
	}
	sent := testknob.Written()
	var b []byte
	for _, id := range m.settleOwed {
		b = append(b, id...)
		b = append(b, ' ')
		b = strconv.AppendInt(b, sent, 10)
		b = append(b, ' ')
		b = strconv.AppendBool(b, busy)
		b = append(b, ' ')
		b = strconv.AppendBool(b, m.screen != nil)
		b = append(b, '\n')
	}
	m.settleOwed = m.settleOwed[:0]
	f, err := os.OpenFile(settleMarks(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(b)
	_ = f.Close()
}
