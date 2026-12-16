// Package testcast records what a test's terminal shows as a timeline, and
// writes it as an asciicast v3 file when the test fails.
//
// A Recorder keeps the timeline in memory under a byte limit. Past the limit
// the oldest events go. The file still replays to the frames the test saw:
// it starts at a full redraw (a Frame, or a keyframe a harness supplies), or
// failing that at the screen the dropped output drew, which an emulator
// keeps. A test that passes writes nothing, and its timeline is garbage once
// the test ends.
//
// Annotations use the kinds of steep's annotation schema (steep.input,
// steep.wait.start, steep.failure, ...), as asciicast events with code "R".
// The steep inspector draws them as lanes, and other players skip them. Each
// annotation that matters to a person stepping the file also gets a plain
// marker ("m"), which asciinema and reel can jump to.
package testcast

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// DefaultLimit is the byte limit of a timeline when New is given none. A
// failing run keeps its last few megabytes, which hold the failing frame.
const DefaultLimit = 4 << 20

// LimitEnv names the environment variable that sets the byte limit of every
// timeline New starts, over DefaultLimit and the Limit option.
const LimitEnv = "TUIOS_TEST_CAST_LIMIT"

// FailureMark is the marker label at the moment a test failed. Play a cast
// from there with: reel play --between=failure, FILE.
const FailureMark = "failure"

const textLimit = 4 << 10

const eventCost = 32

type event struct {
	at   time.Duration
	code string
	data string
	full bool
}

// Recorder is one terminal's timeline. Its methods are safe to call from
// several goroutines. Output and input may arrive in chunks that split a
// rune: the tail of a chunk waits for the rest of its rune.
type Recorder struct {
	mu    sync.Mutex
	term  string
	start time.Time
	pace  time.Duration
	clock time.Duration
	last  time.Duration

	limit  int
	size   int
	events []event
	head   int

	dropped          int
	cols, rows       int
	curCols, curRows int
	baseFull         string
	baseEmu          *vt.Emulator

	carry map[string][]byte

	waits    int
	failures int

	full     int
	keyframe func() string
	keyEvery int
	sinceKey int
}

// Option sets up a Recorder.
type Option func(*Recorder)

// Limit sets the byte limit of the timeline.
func Limit(n int) Option { return func(r *Recorder) { r.limit = n } }

// Paced makes time a count of frames: each output takes d, and nothing else
// moves the clock. Use it where frames are drawn on demand, not in real time,
// so the cast plays at a speed a person can follow.
func Paced(d time.Duration) Option { return func(r *Recorder) { r.pace = d } }

// Keyframes takes the screen from fn after every limit/4 bytes of output, as
// output that redraws it. With keyframes, dropping old output drops to a
// keyframe and runs no emulator. fn is called with the output before it
// already on the screen, and must not call the Recorder.
func Keyframes(fn func() string) Option { return func(r *Recorder) { r.keyframe = fn } }

// Term is the TERM the header names. The default is xterm-256color.
func Term(name string) Option { return func(r *Recorder) { r.term = name } }

// New starts a timeline for a terminal of cols by rows.
func New(cols, rows int, opts ...Option) *Recorder {
	r := &Recorder{
		term:    "xterm-256color",
		start:   time.Now(),
		limit:   DefaultLimit,
		cols:    cols,
		rows:    rows,
		curCols: cols,
		curRows: rows,
		carry:   map[string][]byte{},
	}
	for _, o := range opts {
		o(r)
	}
	if n, err := strconv.Atoi(os.Getenv(LimitEnv)); err == nil && n > 0 {
		r.limit = n
	}
	r.keyEvery = max(r.limit/4, 1)
	return r
}

func (r *Recorder) now() time.Duration {
	if r.pace > 0 {
		return r.clock
	}
	return time.Since(r.start)
}

func (r *Recorder) addLocked(code, data string, full bool) {
	at := max(r.now(), r.last)
	r.last = at
	r.events = append(r.events, event{at: at, code: code, data: data, full: full})
	r.size += len(data) + eventCost
	if full {
		r.full++
	}
	if r.size <= r.limit {
		return
	}
	for r.size > r.limit && r.head < len(r.events)-1 {
		r.evictLocked()
	}
	for r.full > 0 && !r.events[r.head].full {
		r.evictLocked()
	}
}

func (r *Recorder) evictLocked() {
	ev := r.events[r.head]
	r.events[r.head] = event{}
	r.head++
	r.size -= len(ev.data) + eventCost
	r.dropped++
	switch ev.code {
	case "o":
		if ev.full {
			r.full--
			r.baseFull, r.baseEmu = ev.data, nil
			break
		}
		if r.full > 0 {
			r.baseFull, r.baseEmu = "", nil
			break
		}
		if r.baseEmu == nil {
			r.baseEmu = vt.NewEmulator(r.cols, r.rows)
			_, _ = r.baseEmu.WriteString(r.baseFull)
		}
		_, _ = r.baseEmu.WriteString(ev.data)
	case "r":
		if c, rw, ok := parseSize(ev.data); ok {
			r.cols, r.rows = c, rw
			if r.baseEmu != nil {
				r.baseEmu.Resize(c, rw)
			}
		}
	}
	if r.head >= 1024 && r.head*2 >= len(r.events) {
		r.events = append(r.events[:0:0], r.events[r.head:]...)
		r.head = 0
	}
}

func parseSize(s string) (int, int, bool) {
	c, rw, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, false
	}
	ci, err1 := strconv.Atoi(c)
	ri, err2 := strconv.Atoi(rw)
	return ci, ri, err1 == nil && err2 == nil
}

func (r *Recorder) streamLocked(code string, p []byte) {
	b := p
	if len(r.carry[code]) > 0 {
		b = append(r.carry[code], p...)
	}
	cut := len(b)
	for i := len(b) - 1; i >= 0 && i >= len(b)-3; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				cut = i
			}
			break
		}
	}
	r.carry[code] = append(r.carry[code][:0], b[cut:]...)
	if cut > 0 {
		r.addLocked(code, string(b[:cut]), false)
	}
	if code == "o" && r.keyframe != nil {
		r.sinceKey += len(p)
		if r.sinceKey >= r.keyEvery {
			r.sinceKey = 0
			if kf := r.keyframe(); kf != "" {
				r.addLocked("o", kf, true)
			}
		}
	}
}

// Output records bytes the program wrote.
func (r *Recorder) Output(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clock += r.pace
	r.streamLocked("o", p)
}

// Frame records output that redraws the whole screen. Older output can be
// dropped once a frame follows it, with no emulator to keep its screen.
func (r *Recorder) Frame(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clock += r.pace
	r.sinceKey = 0
	r.addLocked("o", s, true)
}

// Input records bytes sent to the program.
func (r *Recorder) Input(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.streamLocked("i", p)
}

// Resize records a new terminal size.
func (r *Recorder) Resize(cols, rows int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.curCols, r.curRows = cols, rows
	r.addLocked("r", fmt.Sprintf("%dx%d", cols, rows), false)
}

// Size is the terminal size as last recorded.
func (r *Recorder) Size() (cols, rows int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.curCols, r.curRows
}

// Mark records a marker, a point a player can jump to.
func (r *Recorder) Mark(label string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addLocked("m", label, false)
}

// Annotate records a steep annotation: kind, and the fields of note, which
// must marshal to a JSON object.
func (r *Recorder) Annotate(kind string, note any) {
	b, err := jsonx.Marshal(note)
	if err != nil || len(b) < 2 || b[0] != '{' {
		b = []byte("{}")
	}
	head := fmt.Sprintf("{\"kind\":%q", kind)
	if len(b) > 2 {
		head += ","
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addLocked("R", head+string(b[1:]), false)
}

// Exit records the program's exit status.
func (r *Recorder) Exit(code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addLocked("x", strconv.Itoa(code), false)
}

// Bytes is the size the timeline counts against its limit.
func (r *Recorder) Bytes() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.size
}

func clip(s string, truncated *bool) string {
	if len(s) <= textLimit {
		return s
	}
	*truncated = true
	cut := textLimit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// Cell is a 0-based screen position.
type Cell struct {
	Row int `json:"row"`
	Col int `json:"col"`
}

// InputNote is a steep.input annotation: a key, typed text, a paste or a mouse
// action the test sent.
type InputNote struct {
	Action    string `json:"action"`
	Key       string `json:"key,omitempty"`
	Text      string `json:"text,omitempty"`
	Mouse     string `json:"mouse,omitempty"`
	Button    string `json:"button,omitempty"`
	At        *Cell  `json:"at,omitempty"`
	To        *Cell  `json:"to,omitempty"`
	Count     int    `json:"count,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Sent records an input annotation and a marker that names it.
func (r *Recorder) Sent(n InputNote) {
	n.Text = clip(n.Text, &n.Truncated)
	label := n.Action
	switch {
	case n.Key != "":
		label += " " + n.Key
	case n.Text != "":
		label += " " + strconv.Quote(clipLabel(n.Text))
	case n.At != nil:
		label += fmt.Sprintf(" %d,%d", n.At.Col, n.At.Row)
	}
	r.Annotate("steep.input", n)
	r.Mark(label)
}

func clipLabel(s string) string {
	if utf8.RuneCountInString(s) <= 40 {
		return s
	}
	return string([]rune(s)[:40]) + "..."
}

// Wait is a wait in progress, from WaitStart.
type Wait struct {
	r     *Recorder
	id    int
	what  string
	start time.Time
}

// WaitStart records the start of a wait for a condition the test describes.
func (r *Recorder) WaitStart(what string, timeout time.Duration) *Wait {
	r.mu.Lock()
	r.waits++
	id := r.waits
	r.mu.Unlock()
	var truncated bool
	what = clip(what, &truncated)
	r.Annotate("steep.wait.start", struct {
		ID        int    `json:"id"`
		Wait      string `json:"wait"`
		Condition string `json:"condition"`
		TimeoutMS int64  `json:"timeout_ms,omitempty"`
		Truncated bool   `json:"truncated,omitempty"`
	}{id, "condition", what, timeout.Milliseconds(), truncated})
	return &Wait{r: r, id: id, what: what, start: time.Now()}
}

// End records how the wait ended: "satisfied", "timeout" or "failed". A
// wait that did not end satisfied gets a marker too.
func (w *Wait) End(outcome string) {
	if w == nil {
		return
	}
	w.r.Annotate("steep.wait.end", struct {
		ID        int    `json:"id"`
		Wait      string `json:"wait"`
		Outcome   string `json:"outcome"`
		ElapsedMS int64  `json:"elapsed_ms"`
	}{w.id, "condition", outcome, time.Since(w.start).Milliseconds()})
	if outcome != "satisfied" {
		w.r.Mark("wait " + outcome + ": " + clipLabel(w.what))
	}
}

// Assert records a check the test made on the screen, and whether it held.
func (r *Recorder) Assert(condition string, pass bool) {
	var truncated bool
	condition = clip(condition, &truncated)
	r.Annotate("steep.assert", struct {
		Assert    string `json:"assert"`
		Required  bool   `json:"required"`
		Pass      bool   `json:"pass"`
		Condition string `json:"condition"`
		Truncated bool   `json:"truncated,omitempty"`
	}{"condition", true, pass, condition, truncated})
}

// Fail records a failure with its message, and the failure marker.
func (r *Recorder) Fail(message string) {
	r.mu.Lock()
	r.failures++
	r.mu.Unlock()
	var truncated bool
	message = clip(message, &truncated)
	r.Annotate("steep.failure", struct {
		Message   string `json:"message"`
		Truncated bool   `json:"truncated,omitempty"`
	}{message, truncated})
	r.Mark(FailureMark)
}

// Failures is how many failures were recorded.
func (r *Recorder) Failures() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failures
}

func (r *Recorder) result(test string, failed bool) {
	r.mu.Lock()
	failures, elapsed := r.failures, time.Since(r.start)
	r.mu.Unlock()
	r.Annotate("steep.result", struct {
		Test       string `json:"test"`
		Failed     bool   `json:"failed"`
		Failures   int    `json:"failures"`
		DurationMS int64  `json:"duration_ms"`
	}{test, failed, failures, elapsed.Milliseconds()})
}

// WriteTo writes the timeline as an asciicast v3 file with the given title.
// It returns the index of the first failure marker among the events written,
// or -1, for a player's deep link to the failing frame.
func (r *Recorder) WriteTo(w io.Writer, title string) (failure int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	header := map[string]any{
		"version":   3,
		"term":      map[string]any{"cols": r.cols, "rows": r.rows, "type": r.term},
		"timestamp": r.start.Unix(),
	}
	if title != "" {
		header["title"] = title
	}
	h, err := jsonx.Marshal(header)
	if err != nil {
		return -1, err
	}
	var b bytes.Buffer
	b.Write(h)
	b.WriteByte('\n')
	prev, n := time.Duration(0), 0
	line := func(at time.Duration, code, data string) {
		d, _ := jsonx.Marshal(data)
		fmt.Fprintf(&b, "[%s, %q, %s]\n", strconv.FormatFloat((at-prev).Seconds(), 'f', 6, 64), code, d)
		prev = at
		n++
	}
	kept := r.events[r.head:]
	if r.dropped > 0 {
		at := time.Duration(0)
		if len(kept) > 0 {
			at = kept[0].at
		}
		prev = at
		line(at, "m", fmt.Sprintf("%d earlier events were dropped at the %d byte limit", r.dropped, r.limit))
		if base := r.baseScreenLocked(); base != "" {
			line(at, "o", base)
		}
	}
	failure = -1
	for _, ev := range kept {
		if failure < 0 && ev.code == "m" && ev.data == FailureMark {
			failure = n
		}
		line(ev.at, ev.code, ev.data)
	}
	_, err = w.Write(b.Bytes())
	return failure, err
}

func (r *Recorder) baseScreenLocked() string {
	if r.baseEmu == nil {
		return r.baseFull
	}
	var b strings.Builder
	b.WriteString("\x1b[0m\x1b[H\x1b[2J")
	for y, row := range strings.Split(r.baseEmu.Render(), "\n") {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[0m%s", y+1, row)
	}
	pos := r.baseEmu.CursorPosition()
	fmt.Fprintf(&b, "\x1b[0m\x1b[%d;%dH", pos.Y+1, pos.X+1)
	return b.String()
}
