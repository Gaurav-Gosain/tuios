package hostinput

import (
	"context"
	"io"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func decoded(t *testing.T, in io.Reader, parts []string, gap time.Duration, w io.Writer) []uv.Event {
	t.Helper()
	dec := uv.NewTerminalReader(in, "xterm-256color")
	events := make(chan uv.Event, 64)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = dec.StreamEvents(ctx, events) }()
	for i, p := range parts {
		if i > 0 {
			time.Sleep(gap)
		}
		_, _ = w.Write([]byte(p))
	}
	var got []uv.Event
	for {
		select {
		case e := <-events:
			got = append(got, e)
		case <-time.After(150 * time.Millisecond):
			return got
		}
	}
}

func viaReader(t *testing.T, parts []string, gap time.Duration) []uv.Event {
	pr, pw := io.Pipe()
	defer pw.Close()
	r, err := NewPipe(pr, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	return decoded(t, r.File(), parts, gap, pw)
}

// TestBubbleTeaDecodesOneWholePaste splits a paste at the points that broke
// it, 60 ms apart, longer than Bubble Tea's escape wait. Bubble Tea must see
// one paste with the whole text and no key.
func TestBubbleTeaDecodesOneWholePaste(t *testing.T) {
	stream := pasteStart + "a" + four + "\tb\x1b[99;5uc" + pasteEnd
	want := "a" + four + "\tb[99;5uc"
	at := len(pasteStart) + 2
	for _, k := range []int{2, 3, 4, 5, at, at + 2, len(stream) - 3} {
		events := viaReader(t, split(stream, k), 60*time.Millisecond)
		var pastes []string
		for _, e := range events {
			switch e := e.(type) {
			case uv.PasteEvent:
				pastes = append(pastes, e.Content)
			case uv.KeyPressEvent:
				t.Errorf("split at %d: a key reached Bubble Tea: %v", k, e)
			}
		}
		if len(pastes) != 1 || pastes[0] != want {
			t.Errorf("split at %d: pastes %q, want one %q", k, pastes, want)
		}
	}
}

// TestKeysAfterAHighByteInAPaste sends a paste with a C1 byte, then a key.
func TestKeysAfterAHighByteInAPaste(t *testing.T) {
	events := viaReader(t, []string{pasteStart + "a\x98b" + pasteEnd, "K"}, 10*time.Millisecond)
	var key bool
	for _, e := range events {
		if k, ok := e.(uv.KeyPressEvent); ok && k.Text == "K" {
			key = true
		}
	}
	if !key {
		t.Fatalf("the key after the paste was lost: %v", events)
	}
}
