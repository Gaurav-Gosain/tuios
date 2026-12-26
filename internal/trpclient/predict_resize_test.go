package trpclient

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

func TestPredictionStaysOnPromptAfterGrow(t *testing.T) {
	pr := &predictor{term: newPredictTerm(60, 20)}
	client := vt.NewWithScrollback(60, 20, 1000)
	for _, term := range []vt.Terminal{client, pr.term} {
		_, _ = term.Write([]byte(strings.Repeat("old line\r\n", 80) + "shell> "))
		term.Resize(110, 36)
	}
	pos := client.CursorPosition()
	if pos.Y == 19 {
		t.Fatal("The client did not pull history.")
	}
	for i, key := range []string{"x", "k"} {
		seq := uint64(i + 1)
		data := []byte(key)
		_, _ = client.Write(pr.predict(data, seq, true))
		out := append(pr.restore(nil), data...)
		_, _ = pr.term.Write(data)
		_, _ = client.Write(pr.settle(out, seq, 0, true))
		c := client.CellAt(pos.X+i, pos.Y)
		if c == nil || c.Content != key {
			t.Fatalf("Expected %s on prompt row %d, cursor now at %v", key, pos.Y, client.CursorPosition())
		}
	}
}

func TestPredictionBackspaceRestoresRealCursor(t *testing.T) {
	pr := &predictor{term: newPredictTerm(30, 10), confirmed: true}
	client := vt.NewWithScrollback(30, 10, 100)
	for _, term := range []vt.Terminal{client, pr.term} {
		_, _ = term.Write([]byte("abc> "))
	}
	pr.mark()
	pos := client.CursorPosition()
	_, _ = client.Write(pr.predict([]byte("x"), 1, true))
	if c := client.CellAt(pos.X, pos.Y); c == nil || c.Content != "x" {
		t.Fatal("The key did not show before the echo.")
	}
	_, _ = client.Write(pr.predict([]byte{127}, 2, true))
	if got := client.CursorPosition(); got != pos {
		t.Fatalf("After erasing the prediction, cursor = %v, want %v", got, pos)
	}
}

func TestPredictionDoesNotFollowServerToAnotherLine(t *testing.T) {
	pr := &predictor{term: newPredictTerm(30, 10), confirmed: true}
	client := vt.NewWithScrollback(30, 10, 100)
	_, _ = client.Write(pr.predict([]byte("x"), 1, true))
	data := []byte("\r\nprogress")
	out := append(pr.restore(nil), data...)
	_, _ = pr.term.Write(data)
	_, _ = client.Write(pr.settle(out, 0, time.Second, true))
	if got, want := client.CursorPosition(), pr.term.CursorPosition(); got != want {
		t.Fatalf("After server output, cursor = %v, want %v", got, want)
	}
}
