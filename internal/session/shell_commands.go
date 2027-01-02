package session

import (
	"bytes"
	"slices"
	"strings"
	"sync"
	"time"

	"tuios.dev/cellstr"
	"tuios.dev/vt"
)

const shellCmdlineMax = 512

const shellHistoryMax = 200

type shellCommandRecord struct {
	Seq          uint64
	Cmdline      string
	Exit         *int
	ExitZero     bool
	Started      time.Time
	Duration     time.Duration
	Cwd          string
	PromptOrigin int
}

type markContext struct {
	origin int
	cwd    string
}

type shellPhase uint8

const (
	shellUnknown shellPhase = iota
	shellPrompt
	shellRunning
	shellFinished
)

type shellTrack struct {
	mu sync.Mutex
	shellRecord
	dropped  *vt.SemanticMarker
	implicit bool
}

type shellRecord struct {
	Seen         bool
	Phase        shellPhase
	PromptReady  bool
	ShownAt      time.Time
	Cmdline      string
	Started      time.Time
	StartedLine  int
	Seq          uint64
	LastCmdline  string
	LastExit     *int
	LastExitZero bool
	LastDuration time.Duration
	LastAt       time.Time

	Commands      bool
	PromptLine    int
	Expecting     bool
	ExpectingLine int
	PromptOnly    bool

	Key           string
	Keyed         bool
	PromptTop     int
	StartedPrompt int
	StartedCwd    string
	History       []shellCommandRecord

	Alt      bool
	AltSince time.Time
	AltRun   time.Duration
}

// ShellFacts is what a pane's shell has said about its commands. Seen is false
// for a pane whose shell never sent an OSC 133 mark, and every other field is
// then zero.
type ShellFacts struct {
	Seen bool
	// AtPrompt is true when the shell is reading a command line: after a
	// prompt mark, or after a command finished and before the next prompt.
	AtPrompt bool
	// PromptReady follows a fresh A or B mark; C and D clear it. Unlike
	// AtPrompt, a finished command alone does not make it true.
	PromptReady bool
	// Running is the command line running now, empty at a prompt.
	Running string
	// Executing is true between command marks, even for an empty command line.
	Executing bool
	implicit  bool
	// CommandSeq is how many commands the pane has finished.
	CommandSeq uint64
	// LastCmdline, LastExit and LastDuration describe the most recent
	// finished command. LastExit is nil when the shell sent no status.
	LastCmdline  string
	LastExit     *int
	LastDuration time.Duration
	// LastAt is when that command finished, zero when none has.
	LastAt time.Time
	// MarksCommands is true once the shell has sent a C mark, so the daemon
	// has seen it mark a command start.
	MarksCommands bool
	// PromptOnly is true when a command ran in the pane and the shell did
	// not mark it: its integration sends prompt marks only. AtPrompt is then
	// false, since the daemon cannot tell a prompt from a running command,
	// and run refuses the pane.
	PromptOnly bool
}

func (t *shellTrack) facts() ShellFacts {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := ShellFacts{
		Seen:          t.Seen,
		AtPrompt:      !t.PromptOnly && (t.Phase == shellPrompt || t.Phase == shellFinished),
		PromptReady:   !t.PromptOnly && t.Phase == shellPrompt && t.PromptReady,
		CommandSeq:    t.Seq,
		implicit:      t.implicit,
		LastCmdline:   t.LastCmdline,
		LastDuration:  t.LastDuration,
		LastAt:        t.LastAt,
		MarksCommands: t.Commands,
		PromptOnly:    t.PromptOnly,
	}
	if t.Phase == shellRunning {
		f.Executing = true
		f.Running = t.Cmdline
	}
	if t.LastExit != nil {
		code := *t.LastExit
		f.LastExit = &code
	}
	return f
}

func (t *shellTrack) promptTimes() (ready bool, ran, shown time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.PromptOnly && t.Phase == shellPrompt && t.PromptReady, t.Started, t.ShownAt
}

func (t *shellTrack) note(m vt.SemanticMarker, now time.Time, mc markContext) []SessionEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Seen = true
	var out []SessionEvent
	switch m.Type {
	case vt.MarkerPromptStart, vt.MarkerCommandStart:
		t.PromptReady = true
		if t.Phase == shellRunning {
			out = append(out, t.finishLocked(nil, now, true))
		}
		newPrompt := t.Phase != shellPrompt
		if m.Type == vt.MarkerPromptStart || t.Phase != shellPrompt {
			t.PromptTop = m.AbsLine + mc.origin
		}
		if t.Expecting {
			switch {
			case t.Phase != shellPrompt, m.Type == vt.MarkerCommandStart:
				t.ExpectingLine = max(t.ExpectingLine, m.AbsLine)
			case m.AbsLine > t.ExpectingLine:
				t.Expecting = false
				t.PromptOnly = true
				newPrompt = true
			}
		}
		if newPrompt {
			t.ShownAt = now
			out = append(out, SessionEvent{Type: EventPrompt})
		}
		t.Phase = shellPrompt
		t.PromptLine = m.AbsLine
	case vt.MarkerCommandExecuted:
		t.PromptReady = false
		if t.Phase == shellRunning {
			if m.AbsLine == t.StartedLine {
				return out
			}
			out = append(out, t.finishLocked(nil, now, true))
		}
		t.StartedPrompt = m.AbsLine + mc.origin
		if t.Phase == shellPrompt {
			t.StartedPrompt = t.PromptTop
		}
		t.Commands, t.PromptOnly, t.Expecting = true, false, false
		t.Phase = shellRunning
		t.Cmdline = shellCmdline(m.CapturedText)
		t.Started = now
		t.AltRun, t.AltSince = 0, now
		t.StartedLine = m.AbsLine
		t.StartedCwd = mc.cwd
		out = append(out, SessionEvent{Type: EventCommandStarted, Cmdline: t.Cmdline})
	case vt.MarkerCommandFinished:
		t.PromptReady = false
		if t.Phase != shellRunning {
			return out
		}
		var code *int
		if m.ExitCode >= 0 {
			c := m.ExitCode
			code = &c
		}
		out = append(out, t.finishLocked(code, now, false))
		t.Phase = shellFinished
	}
	return out
}

func (t *shellTrack) genuine(m vt.SemanticMarker, claimed bool) (genuine, drop bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Key == "" && t.Phase != shellRunning {
		t.Key = m.Key
	}
	genuine = m.Key != "" && m.Key == t.Key
	switch {
	case genuine:
		t.dropped = nil
		if m.Type == vt.MarkerCommandExecuted {
			if claimed && t.Phase == shellRunning && !t.Keyed && m.AbsLine != t.StartedLine {
				t.Phase = shellPrompt
			}
			t.Keyed = true
		}
	case claimed && t.Keyed && t.Phase == shellRunning:
		if m.Type == vt.MarkerPromptStart || m.Type == vt.MarkerCommandStart {
			t.dropped = &m
		}
		return false, true
	case m.Type == vt.MarkerCommandExecuted && t.Phase != shellRunning:
		t.Keyed = false
	}
	return genuine, false
}

func (t *shellTrack) takeDropped() *vt.SemanticMarker {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.dropped
	t.dropped = nil
	return m
}

func (p *PTY) endRun() {
	p.runClaim.Store(false)
	if m := p.shell.takeDropped(); m != nil && shellAtPrompt(p) {
		p.noteShellMark(*m)
	}
}

func (t *shellTrack) running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Phase == shellRunning && !t.PromptOnly
}

func (t *shellTrack) expect() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Expecting = !t.Commands
	t.ExpectingLine = t.PromptLine
}

func (t *shellTrack) stopExpecting() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Expecting = false
}

func (t *shellTrack) finishLocked(code *int, now time.Time, implicit bool) SessionEvent {
	t.implicit = implicit
	t.Seq++
	t.LastCmdline = t.Cmdline
	t.LastExit = code
	t.LastDuration = max(now.Sub(t.Started), 0)
	t.LastAt = now
	alt := t.AltRun
	if t.Alt {
		alt += now.Sub(t.AltSince)
	}
	fullScreen := alt*2 > t.LastDuration
	if t.Cmdline != "" {
		rec := shellCommandRecord{
			Seq:          t.Seq,
			Cmdline:      t.Cmdline,
			Started:      t.Started,
			Duration:     t.LastDuration,
			Cwd:          t.StartedCwd,
			PromptOrigin: t.StartedPrompt,
		}
		if code != nil {
			c := *code
			rec.Exit = &c
		}
		if len(t.History) >= shellHistoryMax {
			t.History = append(t.History[:0], t.History[len(t.History)-shellHistoryMax+1:]...)
		}
		t.History = append(t.History, rec)
	}
	t.Cmdline = ""
	t.Phase = shellUnknown
	ev := SessionEvent{
		Type:       EventCommandFinished,
		Cmdline:    t.LastCmdline,
		DurationMS: t.LastDuration.Milliseconds(),
		CommandSeq: t.Seq,
		commandAt:  now.UnixNano(),
		fullScreen: fullScreen,
	}
	if code != nil {
		c := *code
		ev.ExitCode = &c
	}
	return ev
}

func (t *shellTrack) noteAlt(on bool, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if on == t.Alt {
		return
	}
	t.Alt = on
	if on {
		t.AltSince = now
		return
	}
	if t.Phase == shellRunning {
		t.AltRun += now.Sub(t.AltSince)
	}
}

func (t *shellTrack) commandHistory() []shellCommandRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.History)
}

func shellCmdline(s string) string {
	return attentionText(strings.TrimSpace(s), shellCmdlineMax)
}

// ShellFacts returns what the pane's shell has said about its commands.
func (p *PTY) ShellFacts() ShellFacts {
	return p.shell.facts()
}

func (p *PTY) noteShellMark(m vt.SemanticMarker) {
	claimed := p.runClaim.Load()
	genuine, drop := p.shell.genuine(m, claimed)
	if drop || !genuine && m.Type == vt.MarkerCommandFinished && foregroundIsGroup && claimed && !shellAtPrompt(p) {
		return
	}
	mc := markContext{cwd: p.place.announcedCwd()}
	if p.marks != nil {
		mc.origin = p.marks.Trimmed()
	}
	for _, ev := range p.shell.note(m, time.Now(), mc) {
		if p.emit != nil {
			p.emit(ev)
		}
	}
	p.line.changed()
}

const shellCommandOutputMax = 256 * 1024

// LastCommandOutput returns what the most recent finished command printed,
// read from the emulator between its C and D marks, and whether there was such
// a command. truncated is true when the output was cut to its last
// shellCommandOutputMax bytes, or when its start has already left the
// scrollback. unwrap joins the rows the terminal soft-wrapped.
func (p *PTY) LastCommandOutput(unwrap bool) (output string, truncated, ok bool) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return LastCommandText(p.terminal, unwrap)
}

const lastCommandChunkRows = 2048

var sixelMarkerLeadBytes = []byte(vt.SixelMarkerLead)

type scrollbackTextRowsTerminal interface {
	ScrollbackTextRows(from, end int, fn func(index, width int, text []byte) bool)
}

// LastCommandText is LastCommandOutput for an emulator the caller holds,
// such as a standalone client's pane. The caller keeps term from changing
// while it reads.
func LastCommandText(term vt.Terminal, unwrap bool) (output string, truncated, ok bool) {
	if term == nil {
		return "", false, false
	}
	marks := term.SemanticMarkers()
	if marks == nil {
		return "", false, false
	}
	c, d, found := lastFinishedCommand(marks.Markers())
	if !found {
		return "", false, false
	}
	from, to := c.AbsLine, d.AbsLine
	if d.Col == 0 {
		to--
	}
	cut := false
	if from < 0 {
		from, cut = 0, true
	}
	sbLen := term.ScrollbackLen()
	width, height := term.Width(), term.Height()
	if last := sbLen + height - 1; to > last {
		to = last
	}
	if to < from {
		return "", cut, true
	}
	alt := unwrap && term.ActiveScreenIsAlt()
	textRows, _ := term.(scrollbackTextRowsTerminal)
	appender, _ := term.(mainRowTextAppender)
	mci, _ := term.(mainCellIntoTerminal)
	rowBuf := make([]byte, 0, max(width, 64))

	appendRange := func(dst []byte, start, end int) []byte {
		emit := func(abs, cols int, line []byte) {
			if abs == d.AbsLine && d.Col > 0 {
				s := cellstr.Runes(string(line), d.Col)
				line = append(rowBuf[:0], s...)
			}
			for len(line) > 0 && line[len(line)-1] == ' ' {
				line = line[:len(line)-1]
			}
			dst = append(dst, line...)
			if abs >= to {
				return
			}
			if unwrap {
				var wraps, padded bool
				if abs < sbLen {
					w, known := term.ScrollbackSoftWrapped(abs)
					wraps, padded = known && w, term.ScrollbackPadded(abs)
				} else if !alt {
					w, known := term.RowSoftWrapped(abs - sbLen)
					wraps, padded = known && w, term.RowPadded(abs-sbLen)
				}
				if wraps {
					fill := cols - plainBytesWidth(line)
					if padded {
						fill--
					}
					for range fill {
						dst = append(dst, ' ')
					}
					return
				}
			}
			dst = append(dst, '\n')
		}
		if start < sbLen {
			sbEnd := min(end, sbLen)
			if textRows != nil {
				textRows.ScrollbackTextRows(start, sbEnd, func(abs, rowWidth int, line []byte) bool {
					if bytes.Contains(line, sixelMarkerLeadBytes) {
						s := vt.StripSixelMarkers(string(line))
						line = append(rowBuf[:0], s...)
					}
					emit(abs, rowWidth, line)
					return true
				})
			} else {
				term.ScrollbackText(start, sbEnd, func(abs, rowWidth int, cells []vt.TextCell) bool {
					rowBuf = rowBuf[:0]
					for _, cell := range cells {
						rowBuf = append(rowBuf, cell.Content...)
					}
					if bytes.Contains(rowBuf, sixelMarkerLeadBytes) {
						s := vt.StripSixelMarkers(string(rowBuf))
						rowBuf = append(rowBuf[:0], s...)
					}
					emit(abs, rowWidth, rowBuf)
					return true
				})
			}
		}
		for abs := max(start, sbLen); abs < end; abs++ {
			rowBuf = appendMainScreenRow(term, appender, mci, rowBuf, abs-sbLen)
			emit(abs, width, rowBuf)
		}
		return dst
	}

	slab := make([]byte, 0, min((to-from+1)*40, shellCommandOutputMax+64*1024))
	var spans [16][2]int
	chunkSpans := spans[:0]
	for chunkEnd := to + 1; chunkEnd > from; {
		chunkStart := max(from, chunkEnd-lastCommandChunkRows)
		lo := len(slab)
		slab = appendRange(slab, chunkStart, chunkEnd)
		chunkSpans = append(chunkSpans, [2]int{lo, len(slab)})
		chunkEnd = chunkStart
		if len(slab) > shellCommandOutputMax {
			break
		}
	}

	var out []byte
	if len(chunkSpans) == 1 {
		out = slab
	} else {
		skip := max(len(slab)-shellCommandOutputMax, 0)
		out = make([]byte, 0, min(len(slab), shellCommandOutputMax))
		for i := len(chunkSpans) - 1; i >= 0; i-- {
			c := slab[chunkSpans[i][0]:chunkSpans[i][1]]
			if skip > 0 {
				if skip >= len(c) {
					skip -= len(c)
					continue
				}
				c = c[skip:]
				skip = 0
			}
			out = append(out, c...)
		}
	}
	if len(slab) > shellCommandOutputMax {
		if len(out) > shellCommandOutputMax {
			out = out[len(out)-shellCommandOutputMax:]
		}
		if i := bytes.IndexByte(out, '\n'); i >= 0 {
			out = out[i+1:]
		}
		cut = true
	}
	return string(out), cut, true
}

func lastFinishedCommand(marks []vt.SemanticMarker) (c, d vt.SemanticMarker, ok bool) {
	var pendingD *vt.SemanticMarker
	for i := len(marks) - 1; i >= 0; i-- {
		keyed := pendingD != nil && pendingD.Key != ""
		switch marks[i].Type {
		case vt.MarkerCommandFinished:
			if !keyed {
				pendingD = &marks[i]
			}
		case vt.MarkerCommandExecuted:
			switch {
			case pendingD == nil:
			case marks[i].Key == pendingD.Key:
				return marks[i], *pendingD, true
			case !keyed:
				pendingD = nil
			}
		}
	}
	return vt.SemanticMarker{}, vt.SemanticMarker{}, false
}

func readTerminalLines(term vt.Terminal, c, d vt.SemanticMarker) ([]string, bool) {
	from, to := c.AbsLine, d.AbsLine
	if d.Col == 0 {
		to--
	}
	cut := false
	if from < 0 {
		from, cut = 0, true
	}
	sbLen := term.ScrollbackLen()
	width, height := term.Width(), term.Height()
	if last := sbLen + height - 1; to > last {
		to = last
	}
	var lines []string
	add := func(abs int, line string) {
		if abs == d.AbsLine && d.Col > 0 {
			line = cellstr.Runes(line, d.Col)
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	if from < sbLen {
		term.ScrollbackText(from, min(to+1, sbLen), func(abs, _ int, cells []vt.TextCell) bool {
			var line strings.Builder
			line.Grow(len(cells))
			for _, cell := range cells {
				line.Write(cell.Content)
			}
			add(abs, vt.StripSixelMarkers(line.String()))
			return true
		})
	}
	appender, _ := term.(mainRowTextAppender)
	mci, _ := term.(mainCellIntoTerminal)
	buf := make([]byte, 0, width)
	for abs := max(from, sbLen); abs <= to; abs++ {
		buf = appendMainScreenRow(term, appender, mci, buf, abs-sbLen)
		add(abs, string(buf))
	}
	return lines, cut
}
