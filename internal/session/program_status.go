package session

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/watchtask"
	"tuios.dev/progstatus"
	"tuios.dev/vt"
)

// ProgramStatusRecord is one OSC 7501 record as clients see it.
type ProgramStatusRecord struct {
	// ID is the record's id, empty for the root record.
	ID string `json:"id,omitempty"`
	// State is idle, working, done, blocked or error.
	State string `json:"state"`
	// Kind is what a blocked record waits for: permission, question or auth.
	Kind string `json:"kind,omitempty"`
	// Progress is 0 to 100, or -1 when the record carries none. It is always
	// sent, because 0 is a real value.
	Progress int `json:"progress"`
	// App is the record's app, or the nearest ancestor's when it has none.
	App string `json:"app,omitempty"`
	// Title and Msg are the decoded texts, with invisible formatting removed.
	Title string `json:"title,omitempty"`
	Msg   string `json:"msg,omitempty" wire:"lines"`
	// At is when the record was last replaced, in Unix nanoseconds.
	At int64 `json:"at,omitempty"`
}

func (p *PTY) noteProgramStatus(ev progstatus.Event) {
	p.noteProgramStatusFrom(ev, true)
}

func (p *PTY) noteProgramStatusFrom(ev progstatus.Event, fromPane bool) {
	group := 0
	switch ev.Report.State {
	case progstatus.Working, progstatus.Blocked, progstatus.Idle:
		group = p.reportGroup(ev.Report.ID)
	}
	p.progStatusOriginMu.Lock()
	changed := p.progStatus.HandleFrom(ev, time.Now().UnixNano(), group)
	if changed {
		p.progStatusOutside = !fromPane
	}
	p.progStatusOriginMu.Unlock()
	if changed {
		p.progStatusDirty.Store(true)
	}
}

func (p *PTY) reportGroup(id string) int {
	if c := p.chunkGroup.Load(); c > 0 {
		if g := int(c - 1); g != 0 {
			return g
		}
		return p.progStatus.GroupOf(id)
	}
	if g := p.progStatus.GroupOf(id); g != 0 {
		return g
	}
	return p.foregroundReportGroup()
}

func (p *PTY) foregroundReportGroup() int {
	if shell := p.ShellPID(); shell > 0 {
		if !foregroundIsGroup {
			return 0
		}
		if pgid, ok := readForegroundPGID(shell); ok && pgid > 0 && pgid != shell {
			return pgid
		}
		return 0
	}
	if info, running, remote := p.remoteForeground(); remote && running && info.pid > 0 && info.pid != info.shellPID {
		return info.pid
	}
	return 0
}

var programStatusMarker = []byte("]7501;")

func (p *PTY) readerReportGroup(data []byte) int64 {
	if !bytes.Contains(data, programStatusMarker) {
		return 0
	}
	return int64(p.foregroundReportGroup()) + 1
}

func (p *PTY) noteProgramStatusMark(m vt.SemanticMarker) {
	if m.Type != vt.MarkerPromptStart {
		return
	}
	p.progStatusOriginMu.Lock()
	changed := p.progStatus.DropTransient()
	if changed {
		p.progStatusOutside = false
	}
	p.progStatusOriginMu.Unlock()
	if changed {
		p.progStatusDirty.Store(true)
	}
}

func (p *PTY) dropProgramStatusTransient() {
	p.progStatusOriginMu.Lock()
	changed := p.progStatus.DropTransient()
	if changed {
		p.progStatusOutside = false
	}
	p.progStatusOriginMu.Unlock()
	if changed {
		p.progStatusDirty.Store(true)
		p.flushProgramStatus()
	}
}

func (p *PTY) noteProgramStatusInput(data []byte) {
	if len(data) == 0 || isFocusReport(data) || !p.progStatus.HasFinished() {
		return
	}
	p.progStatusOriginMu.Lock()
	changed := p.progStatus.DropFinished()
	if changed {
		p.progStatusOutside = false
	}
	p.progStatusOriginMu.Unlock()
	if changed {
		p.progStatusDirty.Store(true)
		p.flushProgramStatus()
	}
}

func isFocusReport(data []byte) bool {
	for len(data) > 0 {
		if len(data) < 3 || data[0] != 0x1b || data[1] != '[' || (data[2] != 'I' && data[2] != 'O') {
			return false
		}
		data = data[3:]
	}
	return true
}

func (p *PTY) flushProgramStatus() {
	if !p.progStatusDirty.Load() || !p.progStatusDirty.Swap(false) {
		return
	}
	if p.emit != nil {
		p.emit(SessionEvent{Type: eventProgramStatus})
	}
}

// ProgramStatusSeen reports whether the pane sent an OSC 7501 report since
// its last full reset. Once it has, OSC 9;4 no longer sets the pane's agent
// state: a mapped progress report would wipe out the kind and the message of
// the program's own report.
func (p *PTY) ProgramStatusSeen() bool {
	return p.progStatus.Seen()
}

// ProgramStatusRecords returns the pane's records.
func (p *PTY) ProgramStatusRecords() []progstatus.Record {
	return p.progStatus.Records()
}

func (p *PTY) programStatusSnapshot() ([]progstatus.Record, bool) {
	p.progStatusOriginMu.Lock()
	recs := p.progStatus.Records()
	fromPane := !p.progStatusOutside
	p.progStatusOriginMu.Unlock()
	return recs, fromPane
}

func programStatusText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == utf8.RuneError || progstatus.IsControl(r) || invisible.Rune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func programStatusWire(recs []progstatus.Record) []ProgramStatusRecord {
	if len(recs) == 0 {
		return nil
	}
	out := make([]ProgramStatusRecord, len(recs))
	for i, r := range recs {
		out[i] = ProgramStatusRecord{
			ID:       r.ID,
			State:    string(r.State),
			Kind:     string(r.Kind),
			Progress: r.Progress,
			App:      r.EffectiveApp,
			Title:    programStatusText(r.Title),
			Msg:      programStatusText(r.Msg),
			At:       r.At,
		}
	}
	return out
}

// ProgramStatusSummary picks the record a pane shows from its wire records:
// the most urgent state wins, the root among equals, then the newest. See
// progstatus.Summary.
func ProgramStatusSummary(recs []ProgramStatusRecord) (ProgramStatusRecord, bool) {
	if len(recs) == 0 {
		return ProgramStatusRecord{}, false
	}
	conv := make([]progstatus.Record, len(recs))
	for i, r := range recs {
		conv[i] = progstatus.Record{ID: r.ID, State: progstatus.State(r.State), Seq: uint64(r.At)}
	}
	best, ok := progstatus.Summary(conv)
	if !ok {
		return ProgramStatusRecord{}, false
	}
	for _, r := range recs {
		if r.ID == best.ID {
			return r, true
		}
	}
	return ProgramStatusRecord{}, false
}

// ProgramStatusMessage is the one line a record says: its title and its msg,
// joined with ": " when it has both.
func ProgramStatusMessage(r ProgramStatusRecord) string {
	switch {
	case r.Title != "" && r.Msg != "":
		return r.Title + ": " + r.Msg
	case r.Msg != "":
		return r.Msg
	}
	return r.Title
}

func programStatusAgentState(state string) (AgentState, bool) {
	switch progstatus.State(state) {
	case progstatus.Working:
		return AgentStateWorking, true
	case progstatus.Blocked:
		return AgentStateNeedsInput, true
	case progstatus.Done:
		return AgentStateDone, true
	case progstatus.Error:
		return AgentStateErrored, true
	case progstatus.Idle:
		return AgentStateIdle, true
	}
	return AgentStateNone, false
}

func programStatusBlockedBy(kind string) string {
	switch progstatus.Kind(kind) {
	case progstatus.Permission:
		return harness.PromptKindApproval
	case progstatus.Question:
		return harness.PromptKindQuestion
	case progstatus.Auth:
		return harness.PromptKindAuth
	}
	return ""
}

func programStatusList(recs []ProgramStatusRecord) []ProgramStatusRecord {
	if recs == nil {
		return []ProgramStatusRecord{}
	}
	return recs
}

const antigravitySignInGrace = 20 * time.Second

var errProgramStatusSame = errors.New("program status unchanged")

func (s *Session) applyProgramStatus(windowID, ptyID string, agents bool, isHarness func(app string) bool) (released bool) {
	pty := s.GetPTY(ptyID)
	if pty == nil {
		return false
	}
	pty.progStatusApplyMu.Lock()
	defer pty.progStatusApplyMu.Unlock()
	recs, fromPane := pty.programStatusSnapshot()
	wire := programStatusWire(recs)
	var harnessID string
	var signInShown bool
	firstStatus := !pty.statusSeen
	pty.statusSeen = true
	_ = s.mutateState(func(st *SessionState) error {
		idx, err := findWindowStateIndex(st.Windows, windowID)
		if err != nil {
			return err
		}
		w := &st.Windows[idx]
		harnessID = w.AgentHarness
		signInShown = w.AgentState == AgentStateNeedsInput && w.AgentKind == harness.PromptKindAuth
		firstStatus = firstStatus && len(w.ProgramStatus) == 0 && w.AgentState != AgentStateIdle && w.AgentState != AgentStateDone
		if slices.Equal(w.ProgramStatus, wire) {
			return errProgramStatusSame
		}
		w.ProgramStatus = wire
		return nil
	})
	if !agents {
		return false
	}
	sum, ok := ProgramStatusSummary(wire)
	app := firstNonEmpty(sum.App, harnessID)
	auth := (app == "antigravity" || app == "agy") && sum.State == "blocked" && sum.Kind == "auth"
	automatic := auth && !signInShown && ProgramStatusMessage(sum) == ""
	if !automatic && pty.signInTimer != nil {
		pty.signInTimer.Stop()
		pty.signInTimer = nil
	}
	if !ok || sum.App == watchtask.App || (progstatus.State(sum.State) == progstatus.Idle && !s.paneRunsAgent(windowID) &&
		(isHarness == nil || !isHarness(sum.App))) {
		return s.releaseProgramStatusClaim(windowID, fromPane)
	}
	state, _ := programStatusAgentState(sum.State)
	if state == AgentStateWorking && s.restsOverJob(windowID) {
		return false
	}
	r := AgentReport{
		State:    state,
		Message:  ProgramStatusMessage(sum),
		Source:   AgentSourceProgram,
		fromPane: fromPane,
	}
	if state == AgentStateNeedsInput {
		r.Kind = programStatusBlockedBy(sum.Kind)
	}
	if automatic && firstStatus {
		var timer *time.Timer
		timer = time.AfterFunc(antigravitySignInGrace, func() {
			pty.progStatusApplyMu.Lock()
			current := pty.signInTimer == timer
			if current {
				pty.signInTimer = nil
			}
			pty.progStatusApplyMu.Unlock()
			if current {
				s.replayProgramStatus(ptyID)
			}
		})
		pty.signInTimer = timer
	}
	if auth {
		r.Harness = "antigravity"
		if pty.signInTimer != nil {
			r.State, r.Kind = AgentStateUnknown, ""
			r.Message = "Antigravity checks your sign-in."
		} else if r.Message == "" {
			r.Message = "Sign in to Antigravity in the pane."
		}
	}
	s.yieldNoneClaim(windowID)
	_, _, _ = s.ApplyAgentReport(windowID, r)
	return false
}

func (s *Session) paneRunsAgent(windowID string) bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	if claim, held := s.agentClaims[windowID]; held {
		if claim.harness != "" || claim.auto || claim.sawProcess {
			return true
		}
		if claim.source != AgentSourceProgram && claim.source != "" {
			return true
		}
	}
	if idx, err := findWindowStateIndex(s.state.Windows, windowID); err == nil {
		return s.state.Windows[idx].AgentHarness != ""
	}
	return false
}

func (s *Session) replayProgramStatus(ptyID string) {
	pty := s.GetPTY(ptyID)
	if pty == nil || len(pty.ProgramStatusRecords()) == 0 {
		return
	}
	pty.progStatusDirty.Store(true)
	pty.flushProgramStatus()
}

func (s *Session) yieldNoneClaim(windowID string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	claim, held := s.agentClaims[windowID]
	if !held || claim.source.Rank() <= AgentSourceProgram.Rank() {
		return
	}
	if idx, err := findWindowStateIndex(s.state.Windows, windowID); err == nil &&
		s.state.Windows[idx].AgentState == AgentStateNone {
		if claim.auto || claim.sawProcess {
			s.setAgentClaim(windowID, agentClaim{
				source: AgentSourceDetect, auto: claim.auto, sawProcess: claim.sawProcess,
			})
		} else {
			delete(s.agentClaims, windowID)
		}
	}
}

func (p *PTY) endProgramStatusOfEndedGroups(info foregroundInfo, running bool) {
	if len(p.progStatus.Groups()) == 0 {
		return
	}
	_, _, remote := p.remoteForeground()
	ended := func(group int) bool {
		if remote {
			return running && info.pid > 0 && info.pid == info.shellPID && info.pid != group
		}
		return !ProcessGroupAlive(group)
	}
	p.progStatusOriginMu.Lock()
	changed := p.progStatus.DropEnded(ended)
	if changed {
		p.progStatusOutside = false
	}
	p.progStatusOriginMu.Unlock()
	if changed {
		p.progStatusDirty.Store(true)
		p.flushProgramStatus()
	}
}

func (s *Session) releaseProgramStatusClaim(windowID string, fromPane bool) bool {
	s.stateMu.RLock()
	claim, held := s.agentClaims[windowID]
	s.stateMu.RUnlock()
	if !held || claim.source != AgentSourceProgram {
		return false
	}
	_, _, _ = s.ApplyAgentReport(windowID, AgentReport{State: AgentStateNone, Source: AgentSourceProgram, fromPane: fromPane})
	s.yieldAgentClaim(windowID, AgentSourceProgram)
	return true
}
