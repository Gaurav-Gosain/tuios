package tuie2e

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testcast"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/vt"
)

type castWriter struct {
	out  chan io.Writer
	done chan struct{}
}

func (p castWriter) Run(_ io.Reader, out io.Writer, _, _ int) int {
	p.out <- out
	<-p.done
	return 0
}

func (castWriter) Resize(int, int) {}
func (p castWriter) Stop()         { close(p.done) }

func TestCastKeyframeAfterOutput(t *testing.T) {
	for _, tc := range []struct{ name, prefix, tail, want string }{
		{"last", "", "", "FINAL"},
		{"next", "", "!", "FINAL!"},
		{"synchronized", "\x1b[?2026h", "\x1b[?2026l!", "FINAL!"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(testcast.LimitEnv, "1024")
			tee := newCastTee(20, 4, nil, nil)
			p := castWriter{make(chan io.Writer, 1), make(chan struct{})}
			term := tuitest.StartProgramT(t, p, append(tee.options(), tuitest.WithSize(20, 4))...)
			tee.term.Store(term)
			out := <-p.out
			if _, err := io.WriteString(out, tc.prefix+strings.Repeat("\r", 251-len(tc.prefix))+"FINAL"); err != nil {
				t.Fatal(err)
			}
			if tc.tail != "" {
				if _, err := io.WriteString(out, tc.tail); err != nil {
					t.Fatal(err)
				}
			}
			tee.flush(true)
			var cast bytes.Buffer
			if _, err := tee.rec.WriteTo(&cast, ""); err != nil {
				t.Fatal(err)
			}
			replay := vt.NewEmulator(20, 4)
			frames := 0
			for _, b := range bytes.Split(bytes.TrimSpace(cast.Bytes()), []byte("\n"))[1:] {
				var ev []any
				if err := json.Unmarshal(b, &ev); err != nil {
					t.Fatal(err)
				}
				if ev[1] != "o" {
					continue
				}
				data := ev[2].(string)
				if strings.HasPrefix(data, "\x1b[0m\x1b[H\x1b[2J") {
					frames++
				}
				_, _ = replay.WriteString(data)
			}
			if got, want := strings.TrimSpace(replay.String()), tc.want; got != want || strings.TrimSpace(term.Snapshot()) != want || frames != 1 {
				t.Fatalf("live %q, replay %q, keyframes %d, want %q and one keyframe", term.Snapshot(), got, frames, want)
			}
		})
	}
}
