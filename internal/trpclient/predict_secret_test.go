package trpclient

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

type predictScreen struct {
	pr            *predictor
	client, truth vt.Terminal
	seq           uint64
}

func newPredictScreen(w, h int) *predictScreen {
	return &predictScreen{pr: &predictor{term: newPredictTerm(w, h)}, client: vt.NewWithScrollback(w, h, 1000), truth: vt.NewWithScrollback(w, h, 1000)}
}

func (s *predictScreen) key(k string) {
	s.seq++
	_, _ = s.client.Write(s.pr.predict([]byte(k), s.seq, true))
}

func (s *predictScreen) keys(text string) {
	for _, r := range text {
		s.key(string(r))
	}
}

func (s *predictScreen) output(text string, acked uint64, grace time.Duration) {
	out := append(s.pr.restore(nil), text...)
	_, _ = s.pr.term.Write([]byte(text))
	_ = s.pr.term.TakeResponses()
	_, _ = s.truth.Write([]byte(text))
	_, _ = s.client.Write(s.pr.settle(out, acked, grace, true))
}

func (s *predictScreen) echo(text string) {
	for _, r := range text {
		s.key(string(r))
		s.output(string(r), s.seq, time.Hour)
	}
}

func (s *predictScreen) hides(t *testing.T, secret, when string) {
	t.Helper()
	for y := range s.client.Height() {
		if row := cellsText(s.client, y, s.client.Width()); strings.Contains(row, secret) {
			t.Fatalf("%s, row %d shows %q", when, y, strings.TrimRight(row, " "))
		}
	}
}

func cellsText(term vt.Terminal, y, end int) string {
	var b strings.Builder
	for x := range end {
		if c := term.CellAt(x, y); c != nil && c.Content != "" {
			b.WriteString(c.Content)
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// TestPredictionHidesAPasswordTypedAhead types a command, Enter and a password
// before the first echo comes. The password starts with the letter of the
// command, so the echo of the command must not count as the echo of the
// password. The server can take all keys before its first output reaches the
// client, so the case runs with each key acknowledged and with all of them.
func TestPredictionHidesAPasswordTypedAhead(t *testing.T) {
	for _, all := range []bool{false, true} {
		s := newPredictScreen(40, 8)
		s.output("$ ", 0, 0)
		s.keys("sudo x\rsecret")
		for i, r := range "sudo x" {
			acked := uint64(i + 1)
			if all {
				acked = s.seq
			}
			s.output(string(r), acked, time.Hour)
			s.hides(t, "ret", "after the echo of "+string(r))
		}
		s.output("\r\n[sudo] password: ", s.seq, time.Hour)
		s.keys("more")
		s.hides(t, "ret", "at the password prompt")
		s.hides(t, "more", "at the password prompt")
	}
	s := newPredictScreen(40, 8)
	s.output("$ ", 0, 0)
	s.echo("ec")
	s.key("h")
	if row := cellsText(s.client, 0, 5); row != "$ ech" {
		t.Fatalf("A key with a server that echoes shows %q before its echo.", row)
	}
}
