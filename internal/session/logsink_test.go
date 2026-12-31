package session

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func withLogFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "daemon.log")
	openDaemonLogFile(path)
	t.Cleanup(closeDaemonLogFile)
	return path
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	flushDaemonLog()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// TestStdlibLogReachesRing is item 1's claim: a plain log.Printf, with no call
// site change at all, becomes an entry `tuios logs` can read.
func TestStdlibLogReachesRing(t *testing.T) {
	restoreStdlibLogger(t)
	ClearLogBuffer()

	log.SetFlags(0)
	log.SetOutput(&ringWriter{})
	log.Printf("harness manifest %s: %v", "demo.toml", os.ErrNotExist)

	entries := ringEntriesWith("harness manifest demo.toml")
	if len(entries) != 1 {
		t.Fatalf("stdlib log produced %d ring entries, want 1", len(entries))
	}
	if entries[0].Level != "warn" {
		t.Fatalf("stdlib line recorded at %q, want warn", entries[0].Level)
	}
	if got := entries[0].Message; got != "harness manifest demo.toml: file does not exist" {
		t.Fatalf("ring entry is %q", got)
	}
}

// TestStdlibLogKeepsPercentSigns guards the trap in routing an arbitrary writer
// into a logger that formats: a message carrying a per-cent sign must survive
// verbatim, not be read as a verb.
func TestStdlibLogKeepsPercentSigns(t *testing.T) {
	restoreStdlibLogger(t)
	ClearLogBuffer()

	log.SetFlags(0)
	log.SetOutput(&ringWriter{})
	log.Printf("disk is 90%% full")

	entries := ringEntriesWith("disk is 90")
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if got := entries[0].Message; got != "disk is 90% full" {
		t.Fatalf("ring entry is %q, want %q", got, "disk is 90% full")
	}
}

// TestFileSinkKeepsErrorsAtAnyLevel is item 2's reason for existing: the ring
// dies with the process, so the file has to hold an error even though nobody
// raised the level first.
func TestFileSinkKeepsErrorsAtAnyLevel(t *testing.T) {
	restoreLevel(t, DebugOff)
	path := withLogFile(t)

	LogError("pty spawn failed for %s", "win-1")

	if got := readLog(t, path); !strings.Contains(got, "pty spawn failed for win-1") {
		t.Fatalf("error missing from the log file at level off:\n%s", got)
	}
}

// TestFileSinkHonoursLevelAboveBasic is the other half: detail above the
// always-on tier is written only when the level asks for it, so an idle daemon
// does not fill the disk with protocol traffic.
func TestFileSinkHonoursLevelAboveBasic(t *testing.T) {
	restoreLevel(t, DebugOff)
	path := withLogFile(t)

	ProtocolLog(DebugMessages, "[recv] Input (gob) 12 bytes")
	if got := readLog(t, path); strings.Contains(got, "[recv] Input") {
		t.Fatalf("message-level line reached the file at level off:\n%s", got)
	}

	SetDebugLevel(DebugMessages)
	ProtocolLog(DebugMessages, "[recv] Resize (gob) 8 bytes")
	if got := readLog(t, path); !strings.Contains(got, "[recv] Resize") {
		t.Fatalf("message-level line missing from the file at level messages:\n%s", got)
	}
}

// TestFileSinkRotatesAtTheCap pins the bound: past the cap the daemon moves the
// file aside and starts a new one, and it keeps exactly one old generation.
func TestFileSinkRotatesAtTheCap(t *testing.T) {
	restoreLevel(t, DebugOff)
	path := withLogFile(t)

	const wantCap = 5 << 20
	if daemonLogMaxBytes != wantCap {
		t.Fatalf("the cap is %d bytes, want %d (5 MiB)", daemonLogMaxBytes, wantCap)
	}

	line := strings.Repeat("x", 4096)
	for written := 0; written < wantCap+8192; written += len(line) {
		LogError("%s", line)
	}

	flushDaemonLog()
	oldStat, err := os.Stat(path + ".old")
	if err != nil {
		t.Fatalf("no rotated file after passing the cap: %v", err)
	}
	if oldStat.Size() < wantCap {
		t.Fatalf("rotated at %d bytes, want at least the %d byte cap", oldStat.Size(), wantCap)
	}
	liveStat, err := os.Stat(path)
	if err != nil {
		t.Fatalf("no live file after rotation: %v", err)
	}
	if liveStat.Size() >= wantCap {
		t.Fatalf("live file is %d bytes after rotation, want a fresh one", liveStat.Size())
	}
	if _, err := os.Stat(path + ".old.old"); err == nil {
		t.Fatal("a second generation was kept; the sink holds one")
	}
}

// TestFileSinkSilentWithoutADaemon checks that a client process, which never
// installs the sink, writes no file at all.
func TestFileSinkSilentWithoutADaemon(t *testing.T) {
	restoreLevel(t, DebugOff)
	closeDaemonLogFile()

	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	LogError("this must not open a file")

	if _, err := os.Stat(filepath.Join(dir, "tuios", "daemon.log")); !os.IsNotExist(err) {
		t.Fatalf("a process that never installed the sink wrote a log file (err %v)", err)
	}
}

func ringEntriesWith(text string) []LogEntry {
	var out []LogEntry
	for _, e := range GetLogEntries(0) {
		if strings.Contains(e.Message, text) {
			out = append(out, e)
		}
	}
	return out
}

func restoreStdlibLogger(t *testing.T) {
	t.Helper()
	flags, prefix := log.Flags(), log.Prefix()
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(flags)
		log.SetPrefix(prefix)
	})
}

func restoreLevel(t *testing.T, level DebugLevel) {
	t.Helper()
	previous := GetDebugLevel()
	SetDebugLevel(level)
	t.Cleanup(func() { SetDebugLevel(previous) })
}

type blockedLogWriter struct {
	started chan struct{}
	resume  chan struct{}
}

func (w blockedLogWriter) Write(p []byte) (int, error) {
	select {
	case w.started <- struct{}{}:
	default:
	}
	<-w.resume
	return len(p), nil
}

func TestListSessionsDuringBlockedLogWrite(t *testing.T) {
	restoreLevel(t, DebugBasic)
	withLogFile(t)
	w := blockedLogWriter{make(chan struct{}, 1), make(chan struct{})}
	debugMu.RLock()
	prev := debugLogger
	debugMu.RUnlock()
	defer func() {
		debugMu.Lock()
		debugLogger = prev
		debugMu.Unlock()
	}()
	SetDebugOutput(w)
	d := &Daemon{manager: NewManager()}
	defer d.manager.Shutdown()
	defer close(w.resume)
	locked := make(chan struct{})
	go func() {
		d.manager.mu.Lock()
		defer d.manager.mu.Unlock()
		close(locked)
		LogBasic("locked")
	}()
	<-locked
	select {
	case <-w.started:
	case <-time.After(time.Second):
		t.Fatal("no log write")
	}
	done := make(chan struct{})
	go func() {
		_, _ = d.verbListSessions(nil, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(50 * time.Millisecond):
		t.Fatal("list-sessions waited for the log writer")
	}
}

// TestDaemonLogOverflowAndExit fills the queue while a writer hangs. An exit
// waits a second for that writer and then goes on. The sink is the test's own,
// so no other line of this process counts, and the file is read after the sink
// wrote all of it.
func TestDaemonLogOverflowAndExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	s := startLogSink(path)
	write := func(level, message string, echo *log.Logger) {
		s.enqueue(daemonLine{at: time.Now(), level: level, message: message, echo: echo})
	}
	w := blockedLogWriter{make(chan struct{}, 1), make(chan struct{})}
	write("warn", "blocked", log.New(w, "", 0))
	select {
	case <-w.started:
	case <-time.After(10 * time.Second):
		close(w.resume)
		t.Fatal("no log write")
	}
	write("errors", "keep first", nil)
	write("basic", "drop first", nil)
	write("warn", "keep second", nil)
	write("trace", "drop second", nil)
	for range daemonLogCapacity - 4 {
		write("basic", "filler", nil)
	}
	write("messages", "keep third", nil)
	write("errors", "last error", nil)
	start := time.Now()
	s.flush()
	elapsed := time.Since(start)
	close(w.resume)
	if elapsed < time.Second {
		t.Errorf("flush waited %s for a blocked writer, want a second", elapsed)
	}
	s.stop()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Count(got, "Dropped 2 log lines") != 1 || strings.Contains(got, "drop first") || strings.Contains(got, "drop second") {
		t.Fatal("incorrect drop count or priority")
	}
	for _, msg := range []string{"keep first", "keep second", "keep third", "last error"} {
		_, rest, ok := strings.Cut(got, msg)
		if !ok {
			t.Fatalf("missing or out of order: %s", msg)
		}
		got = rest
	}
}

func TestDaemonLogSinkIdleSizeBounded(t *testing.T) {
	if got := unsafe.Sizeof(daemonLogSink{}); got > 512 {
		t.Fatalf("sizeof(daemonLogSink) = %d, want <= 512", got)
	}
	var q logFIFO
	for i := range 200 {
		q.push(daemonLine{order: uint64(i + 1)})
	}
	for i := range 200 {
		if got := q.pop().order; got != uint64(i+1) {
			t.Fatalf("pop order = %d, want %d", got, i+1)
		}
	}
	if len(q.lines) != 0 {
		t.Fatalf("drained logFIFO retained %d slots, want 0", len(q.lines))
	}
}

func TestLogFIFOResizeAfterWrap(t *testing.T) {
	var q logFIFO
	for i := range 16 {
		q.push(daemonLine{order: uint64(i)})
	}
	for range 7 {
		q.pop()
	}
	for i := 16; i < 130; i++ {
		q.push(daemonLine{order: uint64(i)})
	}
	for i := 7; i < 130; i++ {
		if got := q.pop().order; got != uint64(i) {
			t.Fatalf("got %d, want %d", got, i)
		}
	}
}
