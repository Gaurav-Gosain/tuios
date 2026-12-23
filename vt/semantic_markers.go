package vt

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

// SemanticMarkerType represents an OSC 133 semantic zone marker type.
type SemanticMarkerType byte

const (
	// MarkerPromptStart is 'A': prompt start
	MarkerPromptStart SemanticMarkerType = 'A'
	// MarkerCommandStart is 'B': command input start (after prompt)
	MarkerCommandStart SemanticMarkerType = 'B'
	// MarkerCommandExecuted is 'C': command execution start (output begins)
	MarkerCommandExecuted SemanticMarkerType = 'C'
	// MarkerCommandFinished is 'D': command finished (exit code available)
	MarkerCommandFinished SemanticMarkerType = 'D'
	// MarkerAgentPrompt is a time mark, not an OSC 133 one: an agent's turn
	// started (the person sent a prompt). The daemon adds it from agent hooks
	// at the cursor's line. Markers and Len leave time marks out, so code that
	// reads shell commands never sees them. All includes them.
	MarkerAgentPrompt SemanticMarkerType = 'P'
	// MarkerAgentDone is a time mark: an agent's turn finished.
	MarkerAgentDone SemanticMarkerType = 'S'
)

// IsShell reports whether t is one of the four OSC 133 marks.
func (t SemanticMarkerType) IsShell() bool {
	return t >= MarkerPromptStart && t <= MarkerCommandFinished
}

// SemanticMarker represents a single OSC 133 marker captured from the terminal.
type SemanticMarker struct {
	Type         SemanticMarkerType // which OSC 133 marker this is
	AbsLine      int                // scrollbackLen + cursorY at time of emission
	Col          int                // cursor X (column) at time of emission
	ExitCode     int                // only meaningful for 'D', -1 = unknown
	CapturedText string             // command text captured at C-marker time (before output)
	// At is when the mark was recorded, in unix milliseconds. Add stamps it
	// when it is zero. It is what the time marks view shows.
	At int64
	// Key is the tuios= option of the mark, or empty. The shell integration
	// of tuios puts a random key of the shell there, so a reader can tell a
	// mark of the shell from one that a command printed.
	Key string
}

// SemanticMarkerList is a thread-safe, bounded list of semantic markers.
//
// A marker's line is kept relative to an origin that only moves forward:
// the list stores AbsLine plus trimmed, the number of lines the scrollback
// had dropped when the marker was added, and every reader subtracts the
// current trimmed again. A scrollback trim then only moves the origin. It
// used to rewrite every marker's line under the lock, once per line a full
// ring dropped, which on a flooding pane was 8% of the daemon's time and grew
// with the number of markers.
//
// A marker whose line has fallen below the origin is gone. The trim drops
// those at the front, and readers skip any left behind later in the list (a
// marker can follow one on a lower line when the cursor moved up between
// them).
type SemanticMarkerList struct {
	mu       sync.Mutex
	markers  []SemanticMarker
	trimmed  atomic.Int64
	maxItems int
	nonEmpty atomic.Bool
	sorted   bool
}

// NewSemanticMarkerList creates a new marker list with the given capacity.
func NewSemanticMarkerList(maxItems int) *SemanticMarkerList {
	if maxItems <= 0 {
		maxItems = 10000
	}
	return &SemanticMarkerList{
		maxItems: maxItems,
		sorted:   true,
	}
}

func (l *SemanticMarkerList) setMarkersLocked(markers []SemanticMarker) {
	l.markers = markers
	l.nonEmpty.Store(len(markers) > 0)
}

// Add appends a marker to the list, discarding the oldest if at capacity. Two
// marks of one type at one place, one with a Key and one without, are one
// mark: fish sends its own marks beside those of tuios. The one with the Key
// stays.
func (l *SemanticMarkerList) Add(m SemanticMarker) {
	l.mu.Lock()
	defer l.mu.Unlock()
	markers := l.markers
	if len(markers) >= l.maxItems {
		trim := max(l.maxItems/10, 1)
		markers = markers[trim:]
	}
	m.AbsLine += int(l.trimmed.Load())
	if m.At == 0 {
		m.At = time.Now().UnixMilli()
	}
	if n := len(markers); n > 0 && sameMark(markers[n-1], m) {
		if m.Key != "" {
			if m.CapturedText == "" {
				m.CapturedText = markers[n-1].CapturedText
			}
			markers[n-1] = m
		}
		return
	}
	if len(markers) == 0 {
		l.sorted = true
	} else if l.sorted && m.AbsLine < markers[len(markers)-1].AbsLine {
		l.sorted = false
	}
	l.setMarkersLocked(append(markers, m))
}

func sameMark(a, b SemanticMarker) bool {
	return a.Type == b.Type && a.AbsLine == b.AbsLine && a.Col == b.Col && (a.Key == "") != (b.Key == "")
}

// Markers returns a copy of the OSC 133 markers, without the agent time marks.
func (l *SemanticMarkerList) Markers() []SemanticMarker {
	return l.copyMarkers(false)
}

// All returns a copy of every marker, the agent time marks included. A
// reflow reads and replaces this list, so the time marks move with the text.
func (l *SemanticMarkerList) All() []SemanticMarker {
	return l.copyMarkers(true)
}

func (l *SemanticMarkerList) copyMarkers(all bool) []SemanticMarker {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]SemanticMarker, 0, len(l.markers))
	for _, m := range l.markers {
		if !all && !m.Type.IsShell() {
			continue
		}
		if m.AbsLine -= int(l.trimmed.Load()); m.AbsLine >= 0 {
			out = append(out, m)
		}
	}
	return out
}

// Trimmed is the list's origin: how many scrollback lines it has seen dropped
// since it was made. A row read now plus Trimmed is a row that stays the same
// line however much more the scrollback drops. A row stored that way is
// turned back into today's row by subtracting Trimmed again.
func (l *SemanticMarkerList) Trimmed() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return int(l.trimmed.Load())
}

// Len returns the number of OSC 133 markers.
func (l *SemanticMarkerList) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for i := range l.markers {
		if l.markers[i].AbsLine >= int(l.trimmed.Load()) && l.markers[i].Type.IsShell() {
			n++
		}
	}
	return n
}

func (l *SemanticMarkerList) activePromptStart(maxLine int) int {
	if !l.nonEmpty.Load() {
		return -1
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	trimmed := int(l.trimmed.Load())
	seenB := false
	for i := len(l.markers) - 1; i >= 0; i-- {
		m := &l.markers[i]
		line := m.AbsLine - trimmed
		if line < 0 {
			continue
		}
		switch m.Type {
		case MarkerCommandExecuted, MarkerCommandFinished:
			return -1
		case MarkerCommandStart:
			seenB = true
		case MarkerPromptStart:
			if !seenB || line > maxLine {
				return -1
			}
			return line
		}
	}
	return -1
}

func (l *SemanticMarkerList) remapFrom(from, taken, width int, locate func(r, col int) (int, int)) {
	if l == nil || !l.nonEmpty.Load() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	trimmed := int(l.trimmed.Load())
	start := 0
	if l.sorted {
		target := from + trimmed
		lo, hi := 0, len(l.markers)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if l.markers[mid].AbsLine < target {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		start = lo
	}
	for i := start; i < len(l.markers); i++ {
		abs := l.markers[i].AbsLine - trimmed
		if r := abs - from; abs >= from && r < taken {
			nr, nc := locate(r, l.markers[i].Col)
			l.markers[i].AbsLine = from + nr + trimmed
			l.markers[i].Col = min(nc, width)
		}
		if l.sorted && i > 0 && l.markers[i].AbsLine < l.markers[i-1].AbsLine {
			l.sorted = false
		}
	}
}

// Clear removes all markers.
func (l *SemanticMarkerList) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sorted = true
	l.setMarkersLocked(l.markers[:0])
}

// Last returns a copy of the most recent marker of the given type, or nil if
// none.
func (l *SemanticMarkerList) Last(t SemanticMarkerType) *SemanticMarker {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range slices.Backward(l.markers) {
		if m.Type == t && m.AbsLine >= int(l.trimmed.Load()) {
			m.AbsLine -= int(l.trimmed.Load())
			return &m
		}
	}
	return nil
}

func (l *SemanticMarkerList) commandStartForCapture() (b, prevC *SemanticMarker) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range slices.Backward(l.markers) {
		if m.AbsLine < int(l.trimmed.Load()) {
			continue
		}
		switch m.Type {
		case MarkerCommandExecuted:
			m.AbsLine -= int(l.trimmed.Load())
			return nil, &m
		case MarkerCommandStart:
			m.AbsLine -= int(l.trimmed.Load())
			return &m, nil
		}
	}
	return nil, nil
}

// RemoveOnScreen removes markers whose AbsLine >= scrollbackLen, i.e. markers
// that reference visible screen content. Used when the screen is cleared (CSI 2J)
// so that stale on-screen markers don't cause output extraction to read
// overwritten content after new commands run. The C mark of a command still
// running stays, moved to the top of the cleared screen, so its output is what
// it prints after the clear and not read from an older command's C mark.
// scrollbackLen is the history length after the clear: libghostty-vt moves a
// screen that ends in a prompt into the history. A clear of the alternate
// screen does not erase the rows the marks are on, so it does not call this.
func (l *SemanticMarkerList) RemoveOnScreen(scrollbackLen int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	trimmed := int(l.trimmed.Load())
	running := -1
	for i := len(l.markers) - 1; i >= 0; i-- {
		if t := l.markers[i].Type; t.IsShell() {
			if t == MarkerCommandExecuted {
				running = i
			}
			break
		}
	}
	n := 0
	sorted := true
	for i := range l.markers {
		line := l.markers[i].AbsLine - trimmed
		switch {
		case line >= 0 && line < scrollbackLen:
		case i == running && line >= scrollbackLen:
			l.markers[i].AbsLine = scrollbackLen + trimmed
			l.markers[i].Col = 0
		default:
			continue
		}
		if n > 0 && l.markers[i].AbsLine < l.markers[n-1].AbsLine {
			sorted = false
		}
		l.markers[n] = l.markers[i]
		n++
	}
	l.sorted = sorted
	l.setMarkersLocked(l.markers[:n])
}

func (l *SemanticMarkerList) moveRows(base, y, n int, area uv.Rectangle) {
	if n == 0 || !l.nonEmpty.Load() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.markers[:0]
	sorted := true
	for _, m := range l.markers {
		row := m.AbsLine - int(l.trimmed.Load()) - base
		if row >= y && row < area.Max.Y && m.Col >= area.Min.X && m.Col < area.Max.X {
			if row+n >= area.Max.Y || row < y-n {
				continue
			}
			m.AbsLine += n
		}
		if len(kept) > 0 && m.AbsLine < kept[len(kept)-1].AbsLine {
			sorted = false
		}
		kept = append(kept, m)
	}
	l.sorted = sorted
	l.setMarkersLocked(kept)
}

// AdjustForScrollbackTrim moves the list's origin when scrollback lines are
// trimmed from the ring buffer, which lowers every marker's AbsLine by
// linesRemoved. Markers that fall before the new origin are removed. With
// an empty list it only adds to the count, and otherwise it also drops what
// fell off the front.
func (l *SemanticMarkerList) AdjustForScrollbackTrim(linesRemoved int) {
	if linesRemoved <= 0 {
		return
	}
	if !l.nonEmpty.Load() {
		l.trimmed.Add(int64(linesRemoved))
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.trimmed.Add(int64(linesRemoved))
	drop := 0
	for drop < len(l.markers) && l.markers[drop].AbsLine < int(l.trimmed.Load()) {
		drop++
	}
	if drop > 0 {
		l.setMarkersLocked(l.markers[drop:])
	}
}
