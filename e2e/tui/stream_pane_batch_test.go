package tuie2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// A pane stream sends a burst of output in a few large frames, and a key's
// echo after a quiet spell at once.
//
// A program that writes to a terminal line by line (awk, a build, a log tail)
// gives the daemon one short chunk per line. Each chunk went out as its own
// frame, about 260 bytes each at full speed, and every frame cost the client a
// wake, a read and a terminal write. The test streams a pane while awk writes
// 20,000 lines with a flush after each, and holds the frames to at least
// 2 KiB on average. Then it types keys one at a time, 150 ms apart, and holds
// the median time from the key to its echo under 15 ms, so the batching
// never delays what a person types. Last it runs ten short bursts and types a
// key 10 ms after each ends, and holds the median echo under 4 ms, the batch
// time: the first output after a burst goes out at once.
//
// The artifact, stream-batch.txt, has the frame count, the bytes, the average
// and each echo time.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "stream-pane output
// batching"):
//   - with the batch wait taken out of paneStream.stream, every chunk is a
//     frame and the test fails at "frames of the burst averaged".
//   - with the batch wait made unconditional and 30 ms long, a key's echo
//     waits for the batch and the test fails at "the median echo".
//   - with the batch wait made unconditional at 4 ms, the echo of a key
//     typed after a burst waits for the batch and the test fails at "typed
//     10 ms after a burst".
func TestStreamPaneBatchesABurst(t *testing.T) {
	requireReal(t, "times a real pane stream")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	const sess = "e2e-batch"
	win := newCommandWindow(t, base, sess, "burst", false, "sh")
	client, err := session.DialVerbClientAt(frameSocket(base), "e2e")
	if err != nil {
		t.Fatalf("dial the daemon: %v", err)
	}
	defer func() { _ = client.Close() }()
	stream, _, err := client.OpenPaneStream(map[string]any{"session": sess, "window": win})
	if err != nil {
		t.Fatalf("stream-pane: %v", err)
	}
	defer stream.Close()

	type frame struct {
		at   time.Time
		data []byte
	}
	frames := make(chan frame, 1<<16)
	go func() {
		defer close(frames)
		for {
			kind, payload, err := stream.ReadFrame()
			if err != nil {
				return
			}
			if kind == session.PaneFrameOutput && len(payload) > 8 {
				frames <- frame{at: time.Now(), data: payload[8:]}
			}
		}
	}()
	until := func(marker string, wait time.Duration) (n, size int, at time.Time) {
		t.Helper()
		deadline := time.After(scaled(wait))
		var tail []byte
		for {
			select {
			case f, ok := <-frames:
				if !ok {
					t.Fatalf("the stream ended before %q", marker)
				}
				n++
				size += len(f.data)
				tail = append(tail, f.data...)
				if bytes.Contains(tail, []byte(marker)) {
					return n, size, f.at
				}
				if len(tail) > 4096 {
					tail = tail[len(tail)-256:]
				}
			case <-deadline:
				t.Fatalf("no output frame held %q in %s", marker, wait)
			}
		}
	}
	quiet := func() {
		for {
			select {
			case <-frames:
			case <-time.After(300 * time.Millisecond):
				return
			}
		}
	}
	if err := stream.Input([]byte("bind 'set enable-bracketed-paste off' 2>/dev/null; PS1='ready> '\n")); err != nil {
		t.Fatalf("type: %v", err)
	}
	until("ready> ", 10*time.Second)
	quiet()

	const lines = 20000
	burst := fmt.Sprintf("awk 'BEGIN { for (i = 1; i <= %d; i++) { printf \"line %%06d the quick brown fox jumps over the lazy dog\\n\", i; fflush() } }'; echo BURST-$((40+2))\n", lines)
	if err := stream.Input([]byte(burst)); err != nil {
		t.Fatalf("type the burst: %v", err)
	}
	until("line 000001", 10*time.Second)
	n, size, _ := until("BURST-42", 60*time.Second)
	avg := size / max(n, 1)
	var report strings.Builder
	fmt.Fprintf(&report, "burst: %d lines, %d output frames, %d bytes, %d bytes a frame on average\n", lines, n, size, avg)
	quiet()

	var echoes []time.Duration
	for i := range 20 {
		key := string(rune('a' + i%26))
		start := time.Now()
		if err := stream.Input([]byte(key)); err != nil {
			t.Fatalf("type %q: %v", key, err)
		}
		_, _, at := until(key, 5*time.Second)
		echoes = append(echoes, at.Sub(start))
		pause(t, "type the keys apart, as a person types", 150*time.Millisecond)
	}
	_ = stream.Input([]byte{0x15})
	median := medianOf(echoes)
	fmt.Fprintf(&report, "echo after a quiet spell: median %v, all %v\n", median, echoes)
	quiet()

	var afterBurst []time.Duration
	for i := range 10 {
		marker := fmt.Sprintf("AFTER-%d", 100+i)
		cmd := fmt.Sprintf("awk 'BEGIN { for (i = 1; i <= 2000; i++) { printf \"b %%d\\n\", i; fflush() } }'; echo AFTER-$((%d+%d))\n", 100, i)
		if err := stream.Input([]byte(cmd)); err != nil {
			t.Fatalf("type a burst: %v", err)
		}
		until(marker+"\r\nready> ", 30*time.Second)
		pause(t, "end the burst, then type a key a moment after it", 10*time.Millisecond)
		start := time.Now()
		if err := stream.Input([]byte("Z")); err != nil {
			t.Fatalf("type Z: %v", err)
		}
		_, _, at := until("Z", 5*time.Second)
		afterBurst = append(afterBurst, at.Sub(start))
		_ = stream.Input([]byte{0x15})
		quiet()
	}
	afterMedian := medianOf(afterBurst)
	fmt.Fprintf(&report, "echo 10 ms after a burst: median %v, all %v\n", afterMedian, afterBurst)
	writeTextArtifact(t, "stream-batch.txt", report.String())

	if avg < 2048 {
		t.Errorf("ASSERTION: the %d frames of the burst averaged %d bytes; want at least 2048, so a burst goes out in large frames", n, avg)
	}
	if median > 15*time.Millisecond {
		t.Errorf("ASSERTION: the median echo of a key typed after a quiet spell took %v; want under 15 ms", median)
	}
	if afterMedian > outputBatchE2E {
		t.Errorf("ASSERTION: the median echo of a key typed 10 ms after a burst took %v; want under %v, so the first output after a burst is not held", afterMedian, outputBatchE2E)
	}
}

const outputBatchE2E = 4 * time.Millisecond

func medianOf(d []time.Duration) time.Duration {
	sorted := slices.Clone(d)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func writeTextArtifact(t *testing.T, name, body string) {
	t.Helper()
	path := filepath.Join(artifactDir(t), name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Errorf("write the artifact: %v", err)
	}
	t.Logf("artifact: %s\n%s", path, body)
}
