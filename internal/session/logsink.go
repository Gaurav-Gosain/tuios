package session

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/adrg/xdg"
)

const (
	daemonLogName = "tuios/daemon.log"

	daemonLogMaxBytes = 5 << 20
)

const daemonLogCapacity = 2048

var daemonLog atomic.Pointer[daemonLogSink]

type daemonLine struct {
	at             time.Time
	level, message string
	echo           *log.Logger
	order          uint64
}

type daemonLogSink struct {
	mu               sync.Mutex
	wake             chan struct{}
	done             chan struct{}
	drained          chan struct{}
	stopping         bool
	important, debug logFIFO
	next, dropped    uint64

	path string
	fh   *os.File
	size int64
}

func (s *daemonLogSink) enqueue(line daemonLine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return
	}
	debug := line.level != "errors" && line.level != "warn"
	if s.important.count+s.debug.count >= daemonLogCapacity {
		s.dropped++
		switch {
		case s.debug.count > 0:
			s.debug.pop()
		case debug:
			return
		default:
			s.important.pop()
		}
	}
	s.next++
	line.order = s.next
	if debug {
		s.debug.push(line)
	} else {
		s.important.push(line)
	}
	if s.important.count+s.debug.count == 1 {
		s.signal()
	}
}

type logFIFO struct {
	lines       []daemonLine
	head, count int
}

func (q *logFIFO) push(line daemonLine) {
	if q.count == len(q.lines) {
		nextCap := min(max(len(q.lines)*2, 16), daemonLogCapacity)
		next := make([]daemonLine, nextCap)
		first := copy(next, q.lines[q.head:])
		copy(next[first:], q.lines[:q.head])
		q.lines = next
		q.head = 0
	}
	q.lines[(q.head+q.count)%len(q.lines)] = line
	q.count++
}

func (q *logFIFO) first() daemonLine {
	return q.lines[q.head]
}

func (q *logFIFO) pop() daemonLine {
	line := q.first()
	q.lines[q.head] = daemonLine{}
	q.head = (q.head + 1) % len(q.lines)
	q.count--
	if q.count == 0 {
		q.head = 0
		if len(q.lines) > 64 {
			q.lines = nil
		}
	}
	return line
}

func (s *daemonLogSink) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *daemonLogSink) run() {
	defer close(s.done)
	s.open()
	for {
		s.mu.Lock()
		if s.debug.count+s.important.count == 0 {
			if s.drained != nil {
				close(s.drained)
				s.drained = nil
			}
			stop := s.stopping
			s.mu.Unlock()
			if stop {
				if s.fh != nil {
					_ = s.fh.Close()
				}
				return
			}
			<-s.wake
			continue
		}
		queue := &s.important
		if s.important.count == 0 || s.debug.count > 0 && s.debug.first().order < s.important.first().order {
			queue = &s.debug
		}
		line := queue.pop()
		dropped := s.dropped
		s.dropped = 0
		s.mu.Unlock()

		if dropped != 0 {
			s.write(daemonLine{at: line.at, level: "warn", message: fmt.Sprintf("Dropped %d log lines because the queue was full.", dropped), echo: line.echo})
		}
		s.write(line)
	}
}

func flushDaemonLog() {
	if s := daemonLog.Load(); s != nil {
		s.flush()
	}
}

func (s *daemonLogSink) flush() {
	s.mu.Lock()
	if s.drained == nil {
		s.drained = make(chan struct{})
		s.signal()
	}
	done := s.drained
	s.mu.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

func writeDaemonLogFile(level, message string, echo *log.Logger) {
	if s := daemonLog.Load(); s != nil {
		s.enqueue(daemonLine{at: timeNow(), level: level, message: message, echo: echo})
	} else if echo != nil {
		echo.Print(message)
	}
}

// DefaultDaemonLogPath reports the file the daemon appends to when no path is
// configured. It follows the same state-directory convention as the session
// resurrection files and the render trace.
func DefaultDaemonLogPath() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" && serverscope.Name() == "" {
		return filepath.Join(dir, daemonLogName)
	}
	return filepath.Join(xdg.StateHome, daemonLogName)
}

type ringWriter struct {
	echo *log.Logger
}

func (w *ringWriter) Write(p []byte) (int, error) {
	msg := strings.TrimRight(string(p), "\r\n")
	if msg == "" {
		return len(p), nil
	}

	if logBuffer != nil {
		logBuffer.Add("warn", msg)
	}
	writeDaemonLogFile("warn", msg, w.echo)
	return len(p), nil
}

var daemonLoggingInstalled atomic.Bool

// InstallDaemonLogging points the standard library logger at the log ring and
// opens the daemon log file. Call it from the daemon process only. The first
// call wins and later ones do nothing.
//
// Install it before building the daemon. The constructor already logs (a
// harness manifest that does not parse is reported from there), and a line
// written before the sink exists is exactly the line this is for.
//
// path selects the file. An empty path means DefaultDaemonLogPath.
func InstallDaemonLogging(foreground bool, path string) {
	if !daemonLoggingInstalled.CompareAndSwap(false, true) {
		return
	}

	var echo *log.Logger
	if foreground {
		echo = log.New(os.Stderr, "[TUIOS] ", log.LstdFlags|log.Lmicroseconds)
	}

	openDaemonLogFile(path)
	log.SetFlags(0)
	log.SetPrefix("")
	log.SetOutput(&ringWriter{echo: echo})

	if foreground {
		SetDebugOutput(os.Stderr)
	} else {
		SetDebugOutput(io.Discard)
	}
}

func openDaemonLogFile(path string) {
	if path == "" {
		path = DefaultDaemonLogPath()
	}

	daemonLog.Store(startLogSink(path))
}

func startLogSink(path string) *daemonLogSink {
	s := &daemonLogSink{path: path, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go s.run()
	return s
}

func (s *daemonLogSink) open() {
	path := s.path

	if dir := filepath.Dir(path); dir != "" {
		_ = os.MkdirAll(dir, 0o700)
	}
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	size := int64(0)
	if st, serr := fh.Stat(); serr == nil {
		size = st.Size()
	}

	s.fh = fh
	s.size = size
	s.writeHeader()
}

func (s *daemonLogSink) writeHeader() {
	if s.fh == nil {
		return
	}
	header := fmt.Sprintf(""+
		"\n=== tuios daemon log started %s pid=%d level=%s ===\n"+
		"# Levels off, errors, basic and messages record identifiers, sizes, counts, states and error text.\n"+
		"# Levels verbose and trace also record pane content, window titles and paths.\n",
		timeNow().Format(time.RFC3339), os.Getpid(), GetDebugLevel())
	n, err := s.fh.WriteString(header)
	if err == nil {
		s.size += int64(n)
	}
}

func (s *daemonLogSink) write(line daemonLine) {
	if s.fh != nil {
		n, err := fmt.Fprintf(s.fh, "%s [%s] %s\n", line.at.Format("2006-01-02T15:04:05.000"), line.level, line.message)
		if err == nil {
			s.size += int64(n)
			if s.size >= daemonLogMaxBytes {
				s.rotate()
			}
		}
	}
	if line.echo != nil {
		line.echo.Print(line.message)
	}
}

func alwaysFile(level DebugLevel) bool {
	return level <= DebugBasic
}

func (s *daemonLogSink) rotate() {
	if s.fh == nil {
		return
	}
	_ = s.fh.Close()
	s.fh = nil

	if err := os.Rename(s.path, s.path+".old"); err != nil {
		fh, oerr := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if oerr != nil {
			return
		}
		s.fh = fh
		return
	}

	fh, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	s.fh = fh
	s.size = 0
	s.writeHeader()
}

func flushOnPanic() {
	if r := recover(); r != nil {
		flushDaemonLog()
		panic(r)
	}
}
