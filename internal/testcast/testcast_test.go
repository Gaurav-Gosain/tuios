package testcast

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

type fakeTB struct {
	testing.TB
	failed bool
	logs   []string
}

func (f *fakeTB) Helper()                    {}
func (f *fakeTB) Name() string               { return "TestDemo/sub" }
func (f *fakeTB) Failed() bool               { return f.failed }
func (f *fakeTB) Log(args ...any)            { f.logs = append(f.logs, fmt.Sprint(args...)) }
func (f *fakeTB) Logf(s string, args ...any) { f.logs = append(f.logs, fmt.Sprintf(s, args...)) }

type castEvent struct {
	at   float64
	code string
	data string
}

func readCast(t *testing.T, path string) (map[string]any, []castEvent) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 64<<20)
	var header map[string]any
	var events []castEvent
	for sc.Scan() {
		if header == nil {
			if err := json.Unmarshal(sc.Bytes(), &header); err != nil {
				t.Fatalf("header: %v", err)
			}
			continue
		}
		var raw []any
		if err := json.Unmarshal(sc.Bytes(), &raw); err != nil || len(raw) != 3 {
			t.Fatalf("event %q: %v", sc.Text(), err)
		}
		at, _ := raw[0].(float64)
		if at < 0 {
			t.Fatalf("event %q goes back in time", sc.Text())
		}
		events = append(events, castEvent{at, raw[1].(string), raw[2].(string)})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return header, events
}

func castIn(t *testing.T, dir string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "*.cast"))
	if len(files) != 1 {
		t.Fatalf("want one cast in %s, found %v", dir, files)
	}
	return files[0]
}

func TestFailedTestWritesACastOpenAtTheFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(DirEnv, "")
	r := New(20, 4)
	r.Frame("\x1b[2J\x1b[Hhello")
	r.Sent(InputNote{Action: "key", Key: "ctrl+b"})
	w := r.WaitStart("the palette opens", time.Second)
	r.Frame("\x1b[2J\x1b[Hpalette")
	w.End("timeout")
	r.Fail("the palette never showed Theme")

	tb := &fakeTB{failed: true}
	Keep(tb, r, dir, "client1")
	path := castIn(t, dir)
	if !strings.Contains(filepath.Base(path), "TestDemo_sub-client1-") {
		t.Errorf("the file name %q does not name the test and the client", path)
	}
	header, events := readCast(t, path)
	if header["version"] != float64(3) {
		t.Errorf("header version = %v, want 3", header["version"])
	}
	failure := -1
	kinds := map[string]bool{}
	for i, ev := range events {
		if ev.code == "m" && ev.data == FailureMark && failure < 0 {
			failure = i
		}
		if ev.code == "R" {
			var a map[string]any
			if err := json.Unmarshal([]byte(ev.data), &a); err != nil {
				t.Fatalf("annotation %q: %v", ev.data, err)
			}
			kinds[a["kind"].(string)] = true
		}
	}
	for _, k := range []string{"steep.input", "steep.wait.start", "steep.wait.end", "steep.failure", "steep.result"} {
		if !kinds[k] {
			t.Errorf("no %s annotation in %v", k, kinds)
		}
	}
	if failure < 0 {
		t.Fatal("no failure marker")
	}
	if want := fmt.Sprintf("#e=%d", failure); len(tb.logs) != 1 || !strings.Contains(tb.logs[0], want) || !strings.Contains(tb.logs[0], path) {
		t.Errorf("the log %q does not name %s and %s", tb.logs, path, want)
	}
}

func TestPassedTestWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(DirEnv, "")
	r := New(20, 4)
	r.Frame("hello")
	Keep(&fakeTB{}, r, dir, "")
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("a passing test wrote %v", files)
	}
}

func replay(t *testing.T, path string) string {
	t.Helper()
	header, events := readCast(t, path)
	term := header["term"].(map[string]any)
	emu := vt.NewEmulator(int(term["cols"].(float64)), int(term["rows"].(float64)))
	for _, ev := range events {
		switch ev.code {
		case "o":
			_, _ = emu.WriteString(ev.data)
		case "r":
			c, r, _ := parseSize(ev.data)
			emu.Resize(c, r)
		}
	}
	return emu.String()
}

func TestDroppedOutputReplaysToTheSameScreen(t *testing.T) {
	t.Run("emulator", func(t *testing.T) { testDropped(t, false) })
	t.Run("keyframes", func(t *testing.T) { testDropped(t, true) })
}

func testDropped(t *testing.T, keyframes bool) {
	dir := t.TempDir()
	t.Setenv(DirEnv, "")
	const limit = 8 << 10
	live := vt.NewEmulator(40, 10)
	opts := []Option{Limit(limit)}
	if keyframes {
		opts = append(opts, Keyframes(func() string { return screenOf(live) }))
	}
	r := New(40, 10, opts...)
	out := func(s string) {
		_, _ = live.WriteString(s)
		r.Output([]byte(s))
	}
	out("\x1b[2J\x1b[H\x1b[1;31mtitle\x1b[0m")
	for i := range 2000 {
		out(fmt.Sprintf("\x1b[%d;1H\x1b[3%dmline %d é\x1b[0m\x1b[K", 2+i%9, i%8, i))
		if i == 1500 {
			r.Resize(30, 10)
			live.Resize(30, 10)
		}
	}
	if got := r.Bytes(); got > limit+200 {
		t.Errorf("the timeline holds %d bytes, over its %d byte limit", got, limit)
	}
	if keyframes && r.baseEmu != nil {
		t.Error("with keyframes the recorder still ran an emulator for dropped output")
	}
	r.Fail("demo")
	Keep(&fakeTB{failed: true}, r, dir, "")
	if got, want := replay(t, castIn(t, dir)), live.String(); got != want {
		t.Errorf("the cast replays to\n%s\nwant\n%s", got, want)
	}
}

func screenOf(e *vt.Emulator) string {
	r := New(e.Width(), e.Height())
	r.baseEmu = e
	return r.baseScreenLocked()
}

func BenchmarkOutput(b *testing.B) {
	chunk := []byte(strings.Repeat("\x1b[38;2;1;2;3mabcdefgh\x1b[0m", 128))
	r := New(120, 40)
	b.SetBytes(int64(len(chunk)))
	b.ReportAllocs()
	for b.Loop() {
		r.Output(chunk)
	}
}

func BenchmarkOutputKeyframes(b *testing.B) {
	chunk := []byte(strings.Repeat("\x1b[38;2;1;2;3mabcdefgh\x1b[0m", 128))
	frame := strings.Repeat("x", 120*40)
	r := New(120, 40, Keyframes(func() string { return frame }))
	b.SetBytes(int64(len(chunk)))
	b.ReportAllocs()
	for b.Loop() {
		r.Output(chunk)
	}
}

func BenchmarkFrame(b *testing.B) {
	frame := strings.Repeat("\x1b[38;2;1;2;3mabcdefgh\x1b[0m", 1600)
	r := New(120, 40)
	b.ReportAllocs()
	for b.Loop() {
		r.Frame(frame)
	}
}
