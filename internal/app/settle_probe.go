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

const settleProbeTag = "tuios-settle;"

var (
	settleMarksOnce sync.Once
	settleMarksVal  string
)

func settleMarks() string {
	settleMarksOnce.Do(func() {
		settleMarksVal = testknob.String("settle_marks")
	})
	return settleMarksVal
}

type countedWriter struct{ w io.Writer }

func (c countedWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	testknob.Wrote(n)
	return n, err
}

func countWrites(w io.Writer) io.Writer {
	if settleMarks() == "" {
		return w
	}
	return countedWriter{w}
}

func announceSettleProbes() {
	if p := settleMarks(); p != "" {
		if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_ = f.Close()
		}
	}
}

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

func (m *OS) settleBusy() bool {
	for i := range effects {
		if !effects[i].held && effects[i].live(m) {
			return true
		}
	}
	return false
}

func (m *OS) answerSettleProbes() {
	if len(m.settleOwed) == 0 {
		return
	}
	busy := m.settleBusy()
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
