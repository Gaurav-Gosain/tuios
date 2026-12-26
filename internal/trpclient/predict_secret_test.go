package trpclient

import (
	"math/rand/v2"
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

// TestPredictionHidesASecretAskedOnTheSameRow has a program that echoes one
// key and then asks for a secret without a new line. It also has a prompt that
// comes without any key, after a shell that echoed.
func TestPredictionHidesASecretAskedOnTheSameRow(t *testing.T) {
	for name, prompt := range map[string]string{"same row": " Password: ", "next row": "\r\nPassword: "} {
		t.Run(name, func(t *testing.T) {
			s := newPredictScreen(40, 8)
			s.output("Key? ", 0, 0)
			s.echo("p")
			if !s.pr.confirmed {
				t.Fatal("The echo of a key did not count.")
			}
			s.output(prompt, s.seq, time.Hour)
			s.keys("hunk")
			s.hides(t, "h", "after "+prompt)
			for s.pr.acked < s.seq {
				s.output("", s.pr.acked+1, 0)
				s.hides(t, "u", "after "+prompt)
			}
		})
	}
	s := newPredictScreen(40, 8)
	s.output("Key? ", 0, 0)
	s.echo("p")
	s.key("h")
	s.output(" Password: ", s.seq-1, time.Hour)
	s.keys("unk")
	s.hides(t, "h", "after a key that came before the prompt")
	s.hides(t, "unk", "after a key that came before the prompt")
}

// TestPredictionNeverChangesTheScreen types and prints at random, and compares
// the screen with one that has no prediction. Only the predicted cells on the
// row of the cursor may differ, and nothing once no prediction shows.
func TestPredictionNeverChangesTheScreen(t *testing.T) {
	text := []string{"a", "b", "ab", " ", "\r\n", "\r\n$ ", "\r$ ", "\b \b"}
	mixes := map[string][]string{
		"text": nil,
		"move": {"\x1b[3;4H", "\x1b[A", "\x1b[10;1H", "\x1b7\x1b[1;1Hst\x1b8", "\x1b7\x1b[1;1Hst", "\x1b8", "\x1b[K", "\x1b[2J\x1b[H", "\x1b[1;5r", "\x1b[r"},
		"look": {"\x1b[?1049h", "\x1b[?1049l", "\x1b[?1049h\x1b[2J\x1b[H", "\x1b[31m", "\x1b[0m", "\x1b[44m\x1b[K\x1b[0m"},
		"size": nil,
	}
	typed := []string{"a", "b", "ab", " ", "a", "b", "\x7f", "\r", "世", "\x1b[D"}
	for name, extra := range mixes {
		t.Run(name, func(t *testing.T) {
			outputs, shown := append(extra, text...), 0
			for seed := range uint64(400) {
				rng := rand.New(rand.NewPCG(seed, 9))
				s := newPredictScreen(20, 8)
				s.output("$ ", 0, 0)
				for step := range 40 {
					switch n := rng.IntN(10); {
					case n < 4:
						s.key(typed[rng.IntN(len(typed))])
					case n < 5 && name == "size":
						w, h := 10+rng.IntN(20), 4+rng.IntN(12)
						_, _ = s.client.Write(s.pr.resize(w, h))
						s.client.Resize(w, h)
						s.truth.Resize(w, h)
					case n < 7 && len(s.pr.steps) > 0:
						step := s.pr.steps[0]
						out := "\b \b"
						if step.key {
							out = step.line[len(step.line)-1:]
						}
						s.output(out, step.seq, time.Hour)
					default:
						s.output(outputs[rng.IntN(len(outputs))], min(s.seq, s.pr.acked+uint64(rng.IntN(2))), time.Duration(rng.IntN(2))*time.Hour)
					}
					if s.pr.shown {
						shown++
					}
					s.same(t, seed, step)
				}
			}
			if shown < 100 {
				t.Fatalf("A prediction showed in only %d steps.", shown)
			}
		})
	}
}

func (s *predictScreen) same(t *testing.T, seed uint64, step int) {
	t.Helper()
	got, want := s.client.CursorPosition(), s.truth.CursorPosition()
	if got.Y != want.Y || !s.pr.shown && got.X != want.X {
		t.Fatalf("Seed %d, step %d: the cursor is at %v, want %v.", seed, step, got, want)
	}
	for y := range s.truth.Height() {
		have, real := []rune(cellsText(s.client, y, s.client.Width())), []rune(cellsText(s.truth, y, s.truth.Width()))
		if s.pr.shown && y == want.Y {
			for _, p := range s.pr.preds {
				real[p.x] = []rune(p.ch)[0]
			}
		}
		if string(have) != string(real) {
			t.Fatalf("Seed %d, step %d: row %d is %q, want %q.", seed, step, y, string(have), string(real))
		}
	}
}
