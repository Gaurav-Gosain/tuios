package trpclient

import (
	"testing"
	"time"
)

func TestPredictionDoesNotCrossSplitOutput(t *testing.T) {
	for _, tc := range []struct{ name, start, end string }{
		{"CSI", "\x1b[", "0m"},
		{"OSC", "\x1b]2;new title", "\x07"},
		{"escape", "\x1b", "[K"},
		{"character set", "\x1b(", "B"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newPredictScreen(40, 8)
			s.echo("a")
			s.key("b")
			if !s.pr.shown {
				t.Fatal("The first prediction did not show.")
			}
			s.output(tc.start, 1, time.Hour)
			s.key("q")
			s.output(tc.end, 1, time.Hour)
			s.hides(t, "q", "after a key arrived inside a control sequence")
			s.output("b", s.seq, time.Hour)
			s.same(t, 0, 0)
			s.echo("z")
			s.key("x")
			if !s.pr.shown {
				t.Fatal("Prediction did not resume after a fresh echo.")
			}
		})
	}
}

func TestPredictionDoesNotCrossSplitInput(t *testing.T) {
	for _, code := range []string{"\x1b[D", "\x1b[1;5C", "\x1bOP", "\x1bNq", "\x1bP1qabc\x1b\\", "\x1b]2;title\x1b\\"} {
		for cut := 1; cut < len(code); cut++ {
			s := newPredictScreen(40, 8)
			s.echo("a")
			s.key(code[:cut])
			s.output("", s.seq, time.Hour)
			s.key(code[cut:])
			if len(s.pr.steps) != 0 || s.pr.control != s.seq {
				t.Errorf("The predictor used the end of %q after byte %d as text.", code, cut)
			}
			s.output("", s.seq, time.Hour)
			s.echo("b")
			s.key("v")
			if !s.pr.shown {
				t.Fatalf("The predictor did not resume after %q.", code)
			}
		}
	}
}
