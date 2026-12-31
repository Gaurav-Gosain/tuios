package hostinput

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

type pasteReader interface {
	EnablePasteTokens()
	ResolvePaste(string) string
}

type decoderBytes struct{ n atomic.Int64 }

func (d *decoderBytes) Write(b []byte) (int, error) {
	d.n.Add(int64(len(b)))
	return len(b), nil
}

func pasteStream(t testing.TB, data string, fast bool) ([]string, int) {
	t.Helper()
	src, send := io.Pipe()
	defer send.Close()
	in, err := NewPipe(src, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	receiver, ok := any(in).(pasteReader)
	if fast && ok {
		receiver.EnablePasteTokens()
	}
	go func() {
		_, _ = io.WriteString(send, data)
	}()
	var size decoderBytes
	wire := io.TeeReader(in.File(), &size)
	events := make(chan uv.Event, 32)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		_ = uv.NewTerminalReader(wire, "xterm-256color").StreamEvents(ctx, events)
	}()
	var result []string
	for {
		select {
		case <-ctx.Done():
			t.Fatal("the decoder did not deliver the final key")
		case ev, open := <-events:
			if !open {
				t.Fatal("the decoder stopped before the final key")
			}

			switch e := ev.(type) {
			case uv.KeyPressEvent:
				result = append(result, e.Text)
				if e.Text == "z" {
					return result, int(size.n.Load())
				}
			case uv.PasteEvent:
				text := e.Content
				if fast && ok {
					text = receiver.ResolvePaste(text)
				}
				result = append(result, text)
			}
		}
	}
}

func TestLargePasteBetweenKeys(t *testing.T) {
	body := strings.Repeat("界🙂\t", 20000)
	input := "a" + pasteStart + body + "\x03\x1b[97u" + pasteEnd + "b" + pasteStart + "tiny" + pasteEnd + pasteStart + body + pasteEnd + "z"
	got, n := pasteStream(t, input, true)
	if len(got) != 6 || got[0] != "a" || got[1] != body+"[97u" || got[2] != "b" || got[3] != "tiny" || got[4] != body || got[5] != "z" {
		t.Fatalf("wrong keys or paste content in %d events", len(got))
	}
	if n > 256 {
		t.Fatalf("sent %d bytes through the key decoder", n)
	}
}

func BenchmarkLargePaste(b *testing.B) {
	body := strings.Repeat("0123456789", 430000)
	input := "a" + pasteStart + body + pasteEnd + "z"
	for _, fast := range []bool{false, true} {
		name := "inline"
		if fast {
			name = "token"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				got, n := pasteStream(b, input, fast)
				if len(got) != 3 || got[0] != "a" || got[1] != body || got[2] != "z" {
					b.Fatal("incorrect stream")
				}
				b.ReportMetric(float64(n), "decoder-B/op")
			}
		})
	}
}
