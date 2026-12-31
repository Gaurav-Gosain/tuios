package app

import (
	"errors"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

type reviewUndoStep struct {
	session, window string
	undo            review.StageUndo
	revert          *reviewRevertStep
}

// ReviewIndexMsg is the two index diffs, read for the hunk marks.
type ReviewIndexMsg struct {
	Gen   uint64
	Index *review.Index
	read  uint64
}

// ReviewStagedMsg is the answer to a stage, an unstage or an undo.
type ReviewStagedMsg struct {
	Gen uint64
	// Done is what the dock says on success, "Hunk staged" and the like.
	Done string
	Step *reviewUndoStep
	Err  error
}

func (r *reviewState) reviewIndexable() bool {
	return r.diff != nil && r.query.Against == "" && r.query.Dir == ""
}

func (m *OS) reviewIndexCmd() tea.Cmd {
	r := &m.review
	if !r.reviewIndexable() {
		return nil
	}
	call := m.reviewCaller()
	r.indexRead++
	gen, read, sess, win := r.gen, r.indexRead, r.diff.Session, r.diff.Window
	return func() tea.Msg {
		x, err := review.ReadIndex(reviewDiffFiles(call), sess, win)
		if err != nil {
			return ReviewIndexMsg{Gen: gen, read: read}
		}
		return ReviewIndexMsg{Gen: gen, Index: x, read: read}
	}
}

func reviewDiffFiles(call inboxVerbCall) review.DiffCall {
	return func(params map[string]any) ([]review.File, error) {
		res, err := reviewDiffCall(call, params)
		if err != nil {
			return nil, err
		}
		return res.Files, nil
	}
}

func (m *OS) applyReviewIndex(msg ReviewIndexMsg) {
	r := &m.review
	if msg.Gen == r.gen && msg.read == r.indexRead && r.open && r.reviewIndexable() {
		r.index, r.stageMarks = msg.Index, nil
	}
}

func (r *reviewState) reviewHunkMark(f *review.File, h int) review.HunkStage {
	if r.index == nil || f == nil || h < 0 || h >= len(f.Hunks) {
		return 0
	}
	marks, ok := r.stageMarks[f]
	if !ok {
		marks = r.index.Marks(f)
		if r.stageMarks == nil {
			r.stageMarks = map[*review.File][]review.HunkStage{}
		}
		r.stageMarks[f] = marks
	}
	return marks[h]
}

// ReviewStage stages (or with unstage, unstages) the hunk under the cursor,
// or with whole the file shown.
func (m *OS) ReviewStage(unstage, whole bool) tea.Cmd {
	r := &m.review
	if !m.reviewStageAllowed() {
		return nil
	}
	e := r.currentFile()
	if e == nil || e.file == nil {
		m.reviewNotify("Move to a changed file to stage it", "info", m.Settings.NotificationDuration)
		return nil
	}
	hunk, done := -1, "File "
	if !whole {
		row, ok := m.reviewRowUnderCursor()
		if !ok || row.hunk < 0 || row.hunk >= len(e.file.Hunks) {
			m.reviewNotify("Move to a hunk to stage it", "info", m.Settings.NotificationDuration)
			return nil
		}
		hunk, done = row.hunk, "Hunk "
	}
	action := "stage"
	if unstage {
		action = "unstage"
	}
	return m.reviewStageCmd(map[string]any{"action": action, "path": e.file.Path}, reviewFileCopy(e.file), hunk, done+action+"d")
}

// ReviewUndoStage takes back the last stage or unstage made in this review.
func (m *OS) ReviewUndoStage() tea.Cmd {
	r := &m.review
	if r.diff != nil && r.staging {
		m.queueReviewStage(m.ReviewUndoStage)
		return nil
	}
	if !m.reviewStageAllowed() {
		return nil
	}
	if len(r.undo) == 0 {
		m.reviewNotify("Nothing to undo", "info", m.Settings.NotificationDuration)
		return nil
	}
	step := r.undo[len(r.undo)-1]
	if step.revert != nil {
		return m.reviewRevertUndoCmd(step)
	}
	return m.reviewStageCmd(map[string]any{"action": "undo", "session": step.session, "window": step.window, "undo": step.undo}, nil, -1, "Undone")
}

func reviewFileCopy(f *review.File) *review.File {
	c := *f
	c.Hunks = slices.Clone(f.Hunks)
	for i := range c.Hunks {
		if c.Hunks[i].Rows > 0 {
			c.Hunks[i].Lines = slices.Clone(c.Hunks[i].Lines)
		}
	}
	return &c
}

func (m *OS) reviewStageCmd(params map[string]any, f *review.File, hunk int, done string) tea.Cmd {
	r := &m.review
	nonce, ok := m.reviewNonce()
	if !ok {
		return nil
	}
	params["human_nonce"] = nonce
	if r.staging {
		m.queueReviewStage(func() tea.Cmd { return m.reviewStageCmd(params, f, hunk, done) })
		return nil
	}
	if params["session"] == nil {
		params["session"], params["window"] = r.diff.Session, r.diff.Window
	}
	call := m.reviewCaller()
	gen, query := r.gen, reviewQueryParams(r.query)
	r.staging = true
	return func() tea.Msg {
		msg := ReviewStagedMsg{Gen: gen, Done: done}
		sess, _ := params["session"].(string)
		win, _ := params["window"].(string)
		stage := func(params map[string]any) (review.StageUndo, error) {
			raw, err := call("review-stage", params, reviewVerbTimeout)
			var res struct {
				Undo review.StageUndo `json:"undo"`
			}
			if err == nil {
				err = jsonx.Unmarshal(raw, &res)
			}
			return res.Undo, err
		}
		var undo review.StageUndo
		var err error
		if hunk >= 0 {
			undo, err = review.StageHunk(reviewDiffFiles(call), stage, query, f, hunk, params)
		} else {
			undo, err = stage(params)
		}
		msg.Err = err
		if err == nil {
			msg.Step = &reviewUndoStep{session: sess, window: win, undo: undo}
		}
		return msg
	}
}

func (m *OS) reviewStageAllowed() bool {
	r := &m.review
	switch {
	case r.diff == nil:
		return false
	case !r.reviewIndexable():
		m.reviewNotify("You cannot stage changes here. Staging works on one pane's own changes", "info", m.Settings.NotificationDuration)
		return false
	case m.ProcessingRemoteKeys:
		m.reviewNotify(reviewRemoteRefusal, "error", m.Settings.NotificationDuration)
		return false
	}
	return true
}

func (m *OS) applyReviewStaged(msg ReviewStagedMsg) tea.Cmd {
	r := &m.review
	if msg.Gen != r.gen || !r.open {
		return nil
	}
	r.staging = false
	undo := msg.Done == "Undone"
	switch {
	case undo:
		r.undo = r.undo[:len(r.undo)-1]
	case msg.Step != nil:
		r.undo = append(r.undo, *msg.Step)
	}
	text := msg.Done
	switch {
	case errors.Is(msg.Err, review.ErrNothingToStage):
		text = "Nothing in this hunk is on that side of the index"
	case msg.Err != nil:
		text = "Nothing changed: " + reviewErrorText(msg.Err)
	case !undo:
		if key := m.reviewKey(config.ActionReviewUndoStage); key != "" {
			text += ". " + key + " undoes it"
		}
	}
	kind := "info"
	if msg.Err != nil {
		kind = "error"
	}
	m.reviewNotify(text, kind, m.Settings.NotificationDuration)
	return batchCmds(m.reviewIndexCmd(), m.nextQueuedReviewStage())
}

func (m *OS) queueReviewStage(run func() tea.Cmd) {
	r := &m.review
	if len(r.queued) == 0 {
		r.queuedGen = r.gen
	}
	r.queued = append(r.queued, run)
}

func (m *OS) nextQueuedReviewStage() tea.Cmd {
	r := &m.review
	for len(r.queued) > 0 && !r.staging {
		run := r.queued[0]
		r.queued = r.queued[1:]
		if r.queuedGen != r.gen || !r.open {
			r.queued = nil
			return nil
		}
		if cmd := run(); cmd != nil {
			return cmd
		}
	}
	return nil
}

func (m *OS) reviewStageHints(add func(key, label string)) {
	r := &m.review
	if !r.reviewIndexable() {
		return
	}
	hint := func(action, label string) {
		if key := m.reviewKey(action); key != "" {
			add(key, label)
		}
	}
	if row, ok := m.reviewRowUnderCursor(); ok && row.hunk >= 0 {
		var mark review.HunkStage
		if e := r.currentFile(); e != nil {
			mark = r.reviewHunkMark(e.file, row.hunk)
		}
		if mark != review.InIndex {
			hint(config.ActionReviewStageHunk, "stage")
		}
		if mark&review.InIndex != 0 {
			hint(config.ActionReviewUnstageHunk, "unstage")
		}
	}
	if n := len(r.undo); n > 0 {
		if r.undo[n-1].revert != nil {
			hint(config.ActionReviewUndoStage, "undo revert")
		} else {
			hint(config.ActionReviewUndoStage, "undo")
		}
	}
}
