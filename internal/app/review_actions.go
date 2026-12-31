package app

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type reviewRevertStep struct {
	id, path    string
	line, lines int
	who         string
}

type reviewRevertAsk struct {
	path string
	hunk review.Hunk
	step reviewRevertStep
}

// ReviewRevertedMsg is the answer to a revert, or to its undo.
type ReviewRevertedMsg struct {
	Gen  uint64
	Undo bool
	Step *reviewUndoStep
	// Agent is the agent that made the hunk, empty for the person.
	Agent string
	Err   error
}

func reviewWriterRefusal(who string) string {
	return who + " writes this hunk now, so X is refused until it stops. c sends it a note instead."
}

func reviewHunkSize(h review.Hunk) int {
	add, del := 0, 0
	for _, ln := range h.Lines {
		switch ln.Op {
		case review.OpAdd:
			add++
		case review.OpDelete:
			del++
		}
	}
	return max(add, del)
}

func (m *OS) reviewHunkWriter(h review.Hunk) string {
	r := &m.review
	for _, ln := range h.Lines {
		a, ok := r.reviewAuthorOf(ln.Origin)
		if ln.Op == review.OpContext || !ok || a.Kind != "agent" {
			continue
		}
		if w := m.windowByID(a.Pane); w != nil {
			if w.AgentState == "working" {
				return reviewText(a.Agent)
			}
			continue
		}
		for _, b := range r.diff.Authors {
			if b.Kind == "agent" && b.Pane == a.Pane && b.Working {
				return reviewText(a.Agent)
			}
		}
	}
	return ""
}

func (m *OS) reviewActAllowed(what string) bool {
	r := &m.review
	switch {
	case r.diff == nil || r.staging:
		return false
	case !r.reviewIndexable():
		m.reviewNotify("You cannot "+what+" here. This works on one pane's own changes", "info", m.Settings.NotificationDuration)
		return false
	case m.ProcessingRemoteKeys:
		m.reviewNotify(reviewRemoteRefusal, "error", m.Settings.NotificationDuration)
		return false
	}
	return true
}

func (r *reviewState) reviewOnlyAgentChanges(h review.Hunk) bool {
	for _, ln := range h.Lines {
		if ln.Op == review.OpContext {
			continue
		}
		if a, ok := r.reviewAuthorOf(ln.Origin); !ok || a.Kind != "agent" || ln.Unsure {
			return false
		}
	}
	return true
}

// ReviewRevert reverts the hunk under the cursor in the working file, or asks
// first when the lines are the person's.
func (m *OS) ReviewRevert() tea.Cmd {
	r := &m.review
	if !m.reviewActAllowed("revert a hunk") {
		return nil
	}
	e := r.currentFile()
	row, ok := m.reviewRowUnderCursor()
	if e == nil || e.file == nil || !ok || row.hunk < 0 || row.hunk >= len(e.file.Hunks) {
		m.reviewNotify("Move to a hunk to revert it", "info", m.Settings.NotificationDuration)
		return nil
	}
	h := e.file.Hunks[row.hunk]
	if who := m.reviewHunkWriter(h); who != "" {
		m.reviewNotify(reviewWriterRefusal(who), "warning", m.Settings.NotificationDuration*2)
		return nil
	}
	step := reviewRevertStep{path: e.file.Path, line: reviewOpenLine(h, reviewRow{kind: reviewRowHunk}), lines: reviewHunkSize(h)}
	main, _ := reviewMainOrigin(h.Lines)
	if a, ok := r.reviewAuthorOf(main); ok && a.Kind == "agent" && r.reviewOnlyAgentChanges(h) {
		step.who = reviewText(a.Agent)
		if a.Turn > 0 {
			step.who += ", turn " + strconv.FormatUint(a.Turn, 10)
		}
		return m.reviewRevertCmd(e.file.Path, h, step, reviewText(a.Agent))
	}
	r.revertAsk = &reviewRevertAsk{path: e.file.Path, hunk: h, step: step}
	return nil
}

// ReviewRevertAsking reports whether a revert of the person's lines waits
// for y.
func (m *OS) ReviewRevertAsking() bool { return m.review.open && m.review.revertAsk != nil }

// ReviewRevertAnswer reverts the hunk asked about, with yes, or keeps it.
func (m *OS) ReviewRevertAnswer(yes bool) tea.Cmd {
	r := &m.review
	ask := r.revertAsk
	r.revertAsk = nil
	if ask == nil || !yes {
		return nil
	}
	if !m.reviewActAllowed("revert a hunk") {
		return nil
	}
	return m.reviewRevertCmd(ask.path, ask.hunk, ask.step, "")
}

func (m *OS) reviewRevertCmd(path string, h review.Hunk, step reviewRevertStep, agent string) tea.Cmd {
	r := &m.review
	nonce, ok := m.reviewNonce()
	if !ok {
		return nil
	}
	params := map[string]any{
		"action": "revert", "session": r.diff.Session, "window": r.diff.Window,
		"path": path, "hunk": h.Header, "sum": h.Sum(), "human_nonce": nonce,
	}
	if r.query.Base != "" {
		params["base"] = r.query.Base
	}
	if r.query.Uncommitted {
		params["uncommitted"] = true
	}
	call := m.reviewCaller()
	gen, sess, win := r.gen, r.diff.Session, r.diff.Window
	r.staging = true
	return func() tea.Msg {
		msg := ReviewRevertedMsg{Gen: gen, Agent: agent}
		raw, err := call("review-revert", params, reviewVerbTimeout)
		var res struct {
			ID string `json:"id"`
		}
		if err == nil {
			err = jsonx.Unmarshal(raw, &res)
		}
		if msg.Err = err; err == nil {
			step.id = res.ID
			msg.Step = &reviewUndoStep{session: sess, window: win, revert: &step}
		}
		return msg
	}
}

func (m *OS) reviewRevertUndoCmd(s reviewUndoStep) tea.Cmd {
	r := &m.review
	nonce, ok := m.reviewNonce()
	if !ok {
		return nil
	}
	params := map[string]any{"action": "undo", "session": s.session, "window": s.window, "id": s.revert.id, "human_nonce": nonce}
	call := m.reviewCaller()
	gen := r.gen
	r.staging = true
	return func() tea.Msg {
		_, err := call("review-revert", params, reviewVerbTimeout)
		return ReviewRevertedMsg{Gen: gen, Undo: true, Err: err}
	}
}

func (m *OS) applyReviewReverted(msg ReviewRevertedMsg) tea.Cmd {
	r := &m.review
	if msg.Gen != r.gen || !r.open {
		return nil
	}
	r.staging = false
	var text string
	kind := "info"
	switch {
	case msg.Undo:
		if len(r.undo) > 0 {
			r.undo = r.undo[:len(r.undo)-1]
		}
		text = "The hunk is back in the file"
		if msg.Err != nil {
			text, kind = "The hunk was not put back: "+reviewErrorText(msg.Err), "error"
		}
	case msg.Err != nil:
		text, kind = "Nothing reverted: "+reviewErrorText(msg.Err), "error"
		if callErr, ok := errors.AsType[*session.VerbCallError](msg.Err); ok && callErr.Code == session.ErrVerbAgentWriting {
			who, _, _ := strings.Cut(callErr.Message, " writes this hunk now")
			text, kind = reviewWriterRefusal(who), "warning"
		}
	default:
		r.undo = append(r.undo, *msg.Step)
		key := m.reviewKey(config.ActionReviewUndoStage)
		switch {
		case msg.Agent != "":
			text, kind = "Reverted in the file only. "+msg.Agent+" is not told. c leaves it a note.", "warning"
		case key != "":
			text = "Reverted. " + key + " puts it back"
		default:
			text = "Reverted"
		}
	}
	m.reviewNotify(text, kind, m.Settings.NotificationDuration*2)
	return batchCmds(m.ReviewReload(), m.nextQueuedReviewStage())
}

func (r *reviewState) reviewLastRevert(path string) *reviewRevertStep {
	if len(r.undo) == 0 {
		return nil
	}
	last := &r.undo[len(r.undo)-1]
	if !r.reviewIndexable() || last.session != r.diff.Session || last.window != r.diff.Window {
		return nil
	}
	s := last.revert
	if s == nil || s.path != path {
		return nil
	}
	return s
}

func (m *OS) reviewRevertedWords(s *reviewRevertStep) string {
	words := "Reverted " + reviewCount(s.lines, "line") + " at line " + strconv.Itoa(s.line)
	if s.who != "" {
		words += " (" + s.who + ")"
	}
	words += "."
	if key := m.reviewKey(config.ActionReviewUndoStage); key != "" {
		words += "  " + key + " undoes"
	}
	return words
}

// ReviewOpenEditor opens the file under the cursor in an editor pane, at the line
// under the cursor or the hunk's first changed line, and closes the review.
func (m *OS) ReviewOpenEditor() tea.Cmd {
	r := &m.review
	e := r.currentFile()
	switch {
	case r.diff == nil || !r.reviewIndexable():
		m.reviewNotify("You cannot open files here. This works on one pane's own changes", "info", m.Settings.NotificationDuration)
		return nil
	case e == nil || e.file == nil:
		m.reviewNotify("Move to a changed file to open it", "info", m.Settings.NotificationDuration)
		return nil
	case e.file.Status == review.StatusDeleted:
		m.reviewNotify("The file is deleted, so there is nothing to open", "info", m.Settings.NotificationDuration)
		return nil
	case m.ProcessingRemoteKeys:
		m.reviewNotify(reviewRemoteRefusal, "error", m.Settings.NotificationDuration)
		return nil
	case r.host != "":
		m.reviewNotify("This file is on "+printableTitle(r.host)+". Attach there to open it", "info", m.Settings.NotificationDuration)
		return nil
	}
	line := 0
	if row, ok := m.reviewRowUnderCursor(); ok && row.hunk >= 0 && row.hunk < len(e.file.Hunks) {
		h := e.file.Hunks[row.hunk]
		if row.kind == reviewRowLine && row.line >= 0 && row.line < len(h.Lines) && h.Lines[row.line].Op == "" {
			m.reviewNotify("This line is still loading. Try again in a moment.", "info", m.Settings.NotificationDuration)
			return nil
		}
		line = reviewOpenLine(h, row)
	}
	full := filepath.Join(r.diff.Worktree, filepath.FromSlash(e.file.Path))
	editor := m.Settings.SidebarEditor
	m.CloseReview()
	if m.AttachedHost != "" {
		msg := remoteEditTarget(full, editor, false, false)
		msg.Line = line
		return m.handleFileEdit(msg)
	}
	return func() tea.Msg {
		msg := inspectEditTarget(full, editor)
		msg.Line = line
		return msg
	}
}

func reviewOpenLine(h review.Hunk, row reviewRow) int {
	at := 0
	if row.kind == reviewRowLine && row.line >= 0 && row.line < len(h.Lines) {
		at = row.line
	} else if c := h.Changes(); len(c) > 0 {
		at = c[0]
	}
	for _, ln := range h.Lines[at:] {
		if ln.New > 0 {
			return ln.New
		}
	}
	return max(h.NewStart, 1)
}
