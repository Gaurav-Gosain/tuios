package app

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/charmbracelet/x/ansi"
)

const reviewDiffTimeout = 15 * time.Second

const reviewVerbTimeout = 5 * time.Second

const reviewFanTimeout = 30 * time.Second

const reviewTickEvery = time.Second

const reviewRemoteRefusal = "A key from send-keys does not change a review: only keys from your keyboard write, send or keep as you"

type reviewQuery struct {
	Session     string
	Window      string
	Base        string
	Uncommitted bool
	Against     string
	Dir         string
}

type reviewDiffResult struct {
	Session        string             `json:"session"`
	Window         string             `json:"window"`
	RepoRoot       string             `json:"repo_root"`
	Worktree       string             `json:"worktree"`
	Base           string             `json:"base"`
	BaseSHA        string             `json:"base_sha"`
	Uncommitted    bool               `json:"uncommitted"`
	Files          []review.File      `json:"files"`
	Totals         review.Totals      `json:"totals"`
	Truncated      bool               `json:"truncated"`
	Notes          []review.Note      `json:"notes"`
	Against        string             `json:"against"`
	Authors        []reviewAuthorInfo `json:"authors"`
	AuthorsPending bool               `json:"authors_pending"`
}

type reviewLastCommand struct {
	Cmdline string `json:"cmdline"`
	Exit    *int   `json:"exit,omitempty"`
	At      int64  `json:"at"`
}

type reviewFanRow struct {
	Session      string             `json:"session"`
	Branch       string             `json:"branch"`
	Agent        string             `json:"agent"`
	Harness      string             `json:"harness"`
	State        string             `json:"state"`
	Files        *int               `json:"files,omitempty"`
	Added        *int               `json:"added,omitempty"`
	Removed      *int               `json:"removed,omitempty"`
	Dirty        *bool              `json:"dirty,omitempty"`
	PromptStatus string             `json:"prompt_status"`
	Verify       *session.FanVerify `json:"verify,omitempty"`
	LastCommand  *reviewLastCommand `json:"last_command,omitempty"`
	Gone         bool               `json:"gone,omitempty"`
	Note         string             `json:"note,omitempty"`
}

type reviewFanResult struct {
	Group string         `json:"group"`
	Repo  string         `json:"repo"`
	Base  string         `json:"base"`
	Rows  []reviewFanRow `json:"rows"`
}

type reviewFileEntry struct {
	file *review.File
	path string
}

type reviewEditorKind int

const (
	reviewEditNote reviewEditorKind = iota
	reviewEditBase
	reviewEditVerify
)

type reviewEditor struct {
	kind                    reviewEditorKind
	draft                   string
	saving                  bool
	saveErr                 string
	automated               bool
	noteID                  string
	path, side, quote, hunk string
	line                    int
	hunkIdx, lineIdx        int
	to                      string
	toChanged               bool
}

type reviewCompare struct {
	shown       bool
	loading     bool
	group       string
	repo        string
	base        string
	rows        []reviewFanRow
	cursor      int
	marks       []string
	from        reviewQuery
	fromWho     string
	confirmKeep string
	tickGen     uint64
}

type reviewState struct {
	gen           uint64
	pending       bool
	openPath      string
	live          reviewLiveState
	follow        reviewFollow
	filter        reviewFilter
	open          bool
	loading       bool
	loadingSince  time.Time
	who           string
	host          string
	query         reviewQuery
	diff          *reviewDiffResult
	notes         []review.Note
	notesVersion  uint64
	noteAttempt   uint64
	files         []reviewFileEntry
	file          int
	listFocus     bool
	cursor        int
	scroll        int
	listScroll    int
	editor        *reviewEditor
	fan           *reviewFanResult
	compare       *reviewCompare
	backToCompare bool
	rowsWidth     int
	pageRows      int
	frameRows     []reviewRow
	frameRowsSet  bool
	plainShape    []int
	plainRows     []reviewRow
	plainFile     *review.File
	plainSplit    bool
	loadErr       string
	openedAt      time.Time
	split         bool
	xOff          int
	xPath         string
	listBack      int
	look          *reviewLook
	hunks         map[*review.File][]*reviewHunkLook
	pages         map[reviewPageKey]uint8
	pageSeen      reviewPageSeen
	origins       map[*review.File]int
	hunkOrigins   map[hunkOriginKey]hunkOriginInfo
	originsOf     *reviewDiffResult
	index         *review.Index
	indexRead     uint64
	stageMarks    map[*review.File][]review.HunkStage
	staging       bool
	queued        []func() tea.Cmd
	queuedGen     uint64
	undo          []reviewUndoStep
	revertAsk     *reviewRevertAsk
	listWidth     int
	listShown     int
	folds         map[reviewFold]bool
	hintHits      []reviewHintSpan
	hintRow       int
	editorAt      int
	bar           reviewScrollBar
	drag          reviewDrag
	barGrab       int
	statusID      string
}

func (m *OS) reviewNotify(message, kind string, duration time.Duration) {
	m.ShowNotification(message, kind, duration)
	if k := len(m.Notifications); k > 0 && m.Notifications[k-1].Message == message {
		m.review.statusID = m.Notifications[k-1].ID
	}
}

func (r *reviewState) clearDiff(listFocus bool) {
	r.queued = nil
	r.diff, r.notes, r.files, r.editor, r.loadErr = nil, nil, nil, nil, ""
	r.hunks, r.xOff = nil, 0
	r.plainShape, r.plainRows, r.plainFile, r.plainSplit = nil, nil, nil, false
	r.origins, r.hunkOrigins, r.originsOf = nil, nil, nil
	r.index, r.stageMarks = nil, nil
	r.noteAttempt++
	r.resetPlace(listFocus)
}

func (r *reviewState) resetPlace(listFocus bool) {
	r.file, r.cursor, r.scroll, r.listScroll, r.listFocus = 0, 0, 0, 0, listFocus
	r.listBack = 0
}

func (m *OS) reviewOpensOnFiles() bool {
	return m.UserConfig != nil && m.UserConfig.Review.FocusInUse() == config.ReviewOpenOnFiles
}

func (m *OS) reviewOpensUncommitted() bool {
	return m.UserConfig != nil && m.UserConfig.Review.OpensUncommitted()
}

// ReviewDiffMsg is a review-diff answer.
type ReviewDiffMsg struct {
	// Live marks a read the live review made: it keeps the place, and says
	// nothing while it runs. See review_live.go.
	Live         bool
	notesVersion uint64
	Gen          uint64
	Query        reviewQuery
	Diff         *reviewDiffResult
	// Fan is the pane's fan, read when the review opened; nil when it is in
	// none or it was not asked.
	Fan      *reviewFanResult
	ProbeFan bool
	Err      error
}

// ReviewNotesMsg is a review-note answer.
type ReviewNotesMsg struct {
	Gen     uint64
	attempt uint64
	Action  string
	Notes   []review.Note
	Err     error
}

// ReviewSentMsg is a send-review answer.
type ReviewSentMsg struct {
	attempt        uint64
	Gen            uint64
	Who            string
	Notes          int
	IDs            []string
	Delivering     bool
	Position       int
	Withheld       []string
	WithheldReason string
	// Messages are the messages the notes went in, one per receiver.
	Messages []reviewSentMessage
	Err      error
}

type reviewSentMessage struct {
	Window     string `json:"window"`
	Notes      int    `json:"notes"`
	Delivering bool   `json:"delivering"`
}

// ReviewCompareMsg is a compare-fan answer for the compare view.
type ReviewCompareMsg struct {
	Gen     uint64
	TickGen uint64
	Changes bool
	Fan     *reviewFanResult
	Err     error
}

// ReviewVerifyMsg is a verify-fan answer.
type ReviewVerifyMsg struct {
	Gen      uint64
	Command  string
	Sessions []string
	Err      error
}

// ReviewKeptMsg is a keep-fan answer.
type ReviewKeptMsg struct {
	Gen     uint64
	Kept    string
	Removed []reviewKeepRow
	Err     error
}

type reviewKeepRow struct {
	Session string `json:"session"`
	Removed bool   `json:"removed"`
	Note    string `json:"note"`
	Code    string `json:"code"`
}

// ReviewTickMsg reads the attempts again while a check runs.
type ReviewTickMsg struct {
	Gen, TickGen uint64
}

// ReviewOpen reports whether the review overlay is on screen. It owns the
// keyboard while it is.
func (m *OS) ReviewOpen() bool { return m.review.open }

// ReviewEditing reports whether the review's one-line editor is open, where
// every printable key is text.
func (m *OS) ReviewEditing() bool { return m.review.open && m.review.editor != nil }

// ReviewCompareShown reports whether the compare view is showing.
func (m *OS) ReviewCompareShown() bool {
	return m.review.open && m.review.compare != nil && m.review.compare.shown
}

// ReviewConfirming reports whether the compare view is asking to keep an
// attempt, where the next key answers.
func (m *OS) ReviewConfirming() bool {
	return m.ReviewCompareShown() && m.review.compare.confirmKeep != ""
}

// ReviewFocusedPane opens the review of the focused pane (ctrl+b v). handled
// is false on a daemon without review-diff, so in terminal mode the key
// reaches the focused pane as it did before it was bound.
func (m *OS) ReviewFocusedPane() (tea.Cmd, bool) {
	w := m.GetFocusedWindow()
	if w == nil {
		m.reviewNotify("No pane to review", "info", m.Settings.NotificationDuration)
		return nil, true
	}
	who := printableTitle(m.railTitleShown(w))
	if who == "" {
		who = shortWindowLabel(w.ID)
	}
	if m.learnFiles() {
		return m.openLearnReview(w, who), true
	}
	return m.openReview(m.SessionName, w.ID, who), true
}

func (m *OS) openLearnReview(w *terminal.Window, who string) tea.Cmd {
	r := &m.review
	if r.pending {
		return nil
	}
	m.reviewLiveStop()
	*r = reviewState{gen: r.gen + 1, pending: true, who: who, openedAt: time.Now(), split: r.split, listWidth: r.listWidth}
	r.query = reviewQuery{Session: m.SessionName, Window: w.ID, Dir: m.paneDir(w), Uncommitted: m.reviewOpensUncommitted()}
	return m.reviewLoadCmd(r.query, true)
}

// InboxReview opens the review of the selected Inbox item's pane. handled is
// false with nothing selected, or on a daemon without review-diff, where v
// does what an unbound key does.
func (m *OS) InboxReview() (tea.Cmd, bool) {
	if cmd, ok := m.CockpitCardReview(); ok {
		return cmd, true
	}
	it, ok := m.inboxSelected()
	if !ok {
		e, ok := m.cockpitAgent()
		if !ok {
			return nil, false
		}
		it = session.AttentionItem{Session: e.SessionID, Window: e.WindowID, Host: e.Host, Name: e.Title}
	}
	if it.Window == "" {
		m.reviewNotify("That item has no pane to review", "info", m.Settings.NotificationDuration)
		return nil, true
	}
	return m.openReviewOn(it.Host, it.Session, it.Window, inboxWho(it)), true
}

// SidebarAgentReview opens the review of the pane of a rail agent row.
// handled is false on a daemon without review-diff, and the rail's own
// binding for the key then runs.
func (m *OS) SidebarAgentReview(sessionID, windowID string) (tea.Cmd, bool) {
	_, _, label, ok := m.railPane(sessionID, windowID)
	if !ok {
		label, ok = m.attachedHostPane(sessionID, windowID)
	}
	if !ok {
		m.reviewNotify("That pane is on another machine. Attach there to review it", "info", m.Settings.NotificationDuration)
		return nil, true
	}
	who := printableTitle(label)
	if who == "" {
		who = shortWindowLabel(windowID)
	}
	if sessionID == "" {
		sessionID = m.SessionName
	}
	return m.openReview(sessionID, windowID, who), true
}

func (m *OS) attachedHostPane(sessionID, windowID string) (label string, ok bool) {
	if m.AttachedHost == "" || m.DaemonClient == nil {
		return "", false
	}
	for _, w := range m.DaemonClient.SessionWindows(sessionID) {
		if w.ID == windowID {
			return railWindowLabel("", w.AgentHarness, w.ForegroundCmd, w.Title), true
		}
	}
	return "", false
}

func (m *OS) openReview(sessionName, windowID, who string) tea.Cmd {
	return m.openReviewOn("", sessionName, windowID, who)
}

func (m *OS) openReviewOn(host, sessionName, windowID, who string) tea.Cmd {
	if !m.IsDaemonSession {
		m.reviewNotify("Review needs the daemon. Start a daemon session with: tuios new", "info", m.Settings.NotificationDuration)
		return nil
	}
	r := &m.review
	if r.pending {
		return nil
	}
	m.reviewLiveStop()
	*r = reviewState{gen: r.gen + 1, pending: true, who: who, host: host, openedAt: time.Now(), split: r.split, listWidth: r.listWidth}
	r.query = reviewQuery{Session: sessionName, Window: windowID, Uncommitted: m.reviewOpensUncommitted()}
	return m.reviewLoadCmd(r.query, true)
}

func (m *OS) reviewCaller() inboxVerbCall {
	if m.review.host != "" {
		return m.callerOn(m.review.host)
	}
	if m.Inbox.call == nil && m.AttachedHost != "" && m.DaemonClient != nil {
		return m.reviewFar.caller(m.DaemonClient, m.verbDialer())
	}
	return m.machineCaller(m.attachedMachine())
}

// CloseReview closes the overlay and forgets what it read.
func (m *OS) CloseReview() {
	m.reviewFar.drop()
	m.reviewLiveStop()
	m.review = reviewState{gen: m.review.gen + 1, split: m.review.split, listWidth: m.review.listWidth}
}

func (m *OS) reviewLoadCmd(q reviewQuery, probeFan bool) tea.Cmd {
	call := m.reviewCaller()
	gen, notesVersion := m.review.gen, m.review.notesVersion
	params := reviewQueryParams(q)
	if q.Against == "" {
		params["origins"], params["paged"] = true, true
	}
	return func() tea.Msg {
		msg := ReviewDiffMsg{Gen: gen, Query: q, ProbeFan: probeFan, notesVersion: notesVersion}
		res, err := reviewDiffCall(call, params)
		if err != nil {
			msg.Err = err
			return msg
		}
		msg.Diff = res
		if probeFan && q.Against == "" {
			if raw, err := call("compare-fan", map[string]any{"session": res.Session, "changes": false}, reviewVerbTimeout); err == nil {
				var fan reviewFanResult
				if jsonx.Unmarshal(raw, &fan) == nil && fan.Group != "" {
					msg.Fan = &fan
				}
			}
		}
		return msg
	}
}

func reviewQueryParams(q reviewQuery) map[string]any {
	params := map[string]any{}
	if q.Session != "" {
		params["session"] = q.Session
	}
	if q.Window != "" {
		params["window"] = q.Window
	}
	if q.Dir != "" {
		params["dir"] = q.Dir
	}
	if q.Against != "" {
		params["against"] = q.Against
	} else {
		if q.Base != "" {
			params["base"] = q.Base
		}
		if q.Uncommitted {
			params["uncommitted"] = true
		}
	}
	return params
}

func reviewDiffCall(call inboxVerbCall, params map[string]any) (*reviewDiffResult, error) {
	raw, err := call("review-diff", params, reviewDiffTimeout)
	if err != nil {
		return nil, err
	}
	var res reviewDiffResult
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (m *OS) reviewReload() tea.Cmd {
	r := &m.review
	r.loading = true
	r.loadingSince = time.Now()
	return m.reviewLoadCmd(r.query, false)
}

func (m *OS) applyReviewDiff(msg ReviewDiffMsg) {
	r := &m.review
	if msg.Gen != r.gen || (!r.pending && !r.open) {
		return
	}
	first := r.pending
	if !first && msg.Query != r.query {
		return
	}
	r.loading = false
	if msg.Err != nil {
		r.pending = false
		text := reviewErrorText(msg.Err)
		if first {
			m.review = reviewState{gen: r.gen, split: r.split, listWidth: r.listWidth}
		} else if r.diff == nil {
			r.loadErr = text
		}
		m.reviewNotify(text, "error", m.Settings.NotificationDuration*2)
		return
	}
	samePlace := !first && r.diff != nil && r.query == msg.Query
	var anchor reviewLiveAnchor
	if samePlace && msg.Live {
		anchor = m.reviewLiveMark()
	}
	prevPath := ""
	if e := r.currentFile(); samePlace && e != nil {
		prevPath = e.path
	}
	r.pending, r.open, r.loadErr = false, true, ""
	prev := r.diff
	r.diff = msg.Diff
	r.reviewKeepPages(prev)
	r.hunks, r.stageMarks = nil, nil
	if msg.notesVersion == r.notesVersion {
		r.notes = msg.Diff.Notes
	}
	r.query = msg.Query
	if r.query.Window == "" {
		r.query.Window = msg.Diff.Window
	}
	if msg.ProbeFan {
		r.fan = msg.Fan
	}
	r.rebuildFiles()
	if samePlace {
		r.file = 0
		for idx, e := range r.files {
			if e.path == prevPath {
				r.file = idx
				break
			}
		}
		if e := r.currentFile(); e == nil || e.path != prevPath {
			r.cursor, r.scroll = 0, 0
		}
		m.reviewLiveKeep(anchor)
		m.reviewFollowRead()
	} else {
		defer m.reviewFollowOpen()
		r.resetPlace(m.reviewOpensOnFiles())
		i := -1
		for pos, e := range r.files {
			if e.path == r.openPath {
				i = pos
				break
			}
		}
		if r.openPath != "" && i >= 0 {
			r.file, r.listFocus = i, false
		}
		r.openPath = ""
	}
}

func reviewErrorText(err error) string {
	if callErr, ok := errors.AsType[*session.VerbCallError](err); ok {
		switch callErr.Code {
		case session.ErrVerbUnknownVerb:
			return "This daemon cannot review changes. " + restartHintPlain
		case session.ErrVerbNotRepo:
			if strings.Contains(callErr.Message, "no git repository") {
				return "No git repository under this pane"
			}
			return "Nothing to review here: " + callErr.Message
		case session.ErrVerbNoNotes:
			return "No unsent notes to send"
		case session.ErrVerbQueueFull:
			return "The agent already has as many messages queued as [agents.queue] max allows. Nothing was sent"
		}
		return callErr.Message
	}
	return err.Error()
}

func (r *reviewState) rebuildFiles() {
	r.files = r.files[:0]
	if r.diff == nil {
		return
	}
	for i := range r.diff.Files {
		f := &r.diff.Files[i]
		if !r.reviewFileShown(f) {
			continue
		}
		r.files = append(r.files, reviewFileEntry{file: f, path: f.Path})
	}
	if r.query.Against != "" {
		return
	}
	for _, n := range r.notes {
		found := false
		for _, e := range r.files {
			if e.path == n.Path {
				found = true
				break
			}
		}
		if !found && r.reviewFiltered() {
			found = slices.ContainsFunc(r.diff.Files, func(f review.File) bool { return f.Path == n.Path })
		}
		if !found {
			r.files = append(r.files, reviewFileEntry{path: n.Path})
		}
	}
	if r.file >= len(r.files) {
		r.file = max(len(r.files)-1, 0)
	}
}

func (r *reviewState) currentFile() *reviewFileEntry {
	if r.file < 0 || r.file >= len(r.files) {
		return nil
	}
	return &r.files[r.file]
}

func (r *reviewState) unsentNotes() int {
	n := 0
	for _, note := range r.notes {
		if note.SentAt == 0 && note.To != review.NoteToPerson {
			n++
		}
	}
	return n
}

func (r *reviewState) notesOn(path string) []int {
	var out []int
	if r.query.Against != "" {
		return nil
	}
	for i, n := range r.notes {
		if n.Path == path {
			out = append(out, i)
		}
	}
	return out
}

// ReviewClose closes the review, or steps back to the compare view the review
// was opened from.
func (m *OS) ReviewClose() tea.Cmd {
	r := &m.review
	if r.editor != nil {
		m.ReviewEditorCancel()
		return nil
	}
	if r.backToCompare && r.compare != nil {
		r.backToCompare = false
		r.compare.shown = true
		return m.reviewCompareResume()
	}
	m.CloseReview()
	return nil
}

// ReviewReload reads the diff again.
func (m *OS) ReviewReload() tea.Cmd {
	if m.review.loading {
		return nil
	}
	return m.reviewReload()
}

// ReviewToggleFocus moves the keys between the file list and the diff.
func (m *OS) ReviewToggleFocus() {
	m.review.listFocus = !m.review.listFocus
	m.review.listBack = 0
}

// ReviewMove moves the cursor by delta: through the files with the list
// focused, through the diff's rows otherwise.
func (m *OS) ReviewMove(delta int) {
	defer m.reviewMoved()
	r := &m.review
	if r.listFocus {
		if len(r.files) == 0 {
			return
		}
		next := min(max(r.file+delta, 0), len(r.files)-1)
		if next != r.file {
			r.file, r.cursor, r.scroll = next, 0, 0
		}
		return
	}
	rows := m.reviewRows(m.reviewRowsWidth())
	if len(rows) == 0 {
		return
	}
	r.cursor = reviewStep(rows, r.cursor, delta)
}

func reviewStep(rows []reviewRow, cur, delta int) int {
	cur = reviewNoteStart(rows, min(max(cur, 0), len(rows)-1))
	step := 1
	if delta < 0 {
		step, delta = -1, -delta
	}
	for ; delta > 0; delta-- {
		next := cur + step
		for next >= 0 && next < len(rows) && rows[next].kind == reviewRowNote && !rows[next].first {
			next += step
		}
		if next < 0 || next >= len(rows) {
			break
		}
		cur = next
	}
	return cur
}

func reviewNoteStart(rows []reviewRow, i int) int {
	for i > 0 && i < len(rows) && rows[i].kind == reviewRowNote && !rows[i].first {
		i--
	}
	return i
}

// ReviewPage moves the diff cursor by a page, down for dir > 0.
func (m *OS) ReviewPage(dir int) {
	page := max(m.review.pageRows-1, 1)
	m.ReviewMove(dir * page)
}

// ReviewEdge moves the cursor to the first row, or the last for end.
func (m *OS) ReviewEdge(end bool) {
	if end {
		m.ReviewMove(1 << 20)
	} else {
		m.ReviewMove(-1 << 20)
	}
}

// ReviewEnter jumps to the file under the list's cursor. In the diff it
// folds or unfolds the hunk whose header the cursor is on.
func (m *OS) ReviewEnter() {
	r := &m.review
	if r.listFocus {
		r.listFocus = false
		r.cursor, r.scroll = 0, 0
		return
	}
	m.ReviewFoldHunk()
}

// ReviewFile moves to the next file, or the previous for dir < 0.
func (m *OS) ReviewFile(dir int) {
	defer m.reviewMoved()
	r := &m.review
	if len(r.files) == 0 {
		return
	}
	next := r.file + dir
	if next < 0 || next >= len(r.files) {
		return
	}
	r.file, r.cursor, r.scroll = next, 0, 0
}

// ReviewHunk moves to the next hunk, or the previous for dir < 0, going on
// into the next or previous file at either end.
func (m *OS) ReviewHunk(dir int) {
	defer m.reviewMoved()
	r := &m.review
	r.listFocus = false
	if dir > 0 && m.ReviewNextNew() {
		return
	}
	rows := m.reviewRows(m.reviewRowsWidth())
	if dir > 0 {
		for i := r.cursor + 1; i < len(rows); i++ {
			if rows[i].kind == reviewRowHunk {
				r.cursor = i
				return
			}
		}
		if r.file+1 < len(r.files) {
			r.file, r.cursor, r.scroll = r.file+1, 0, 0
			for i, row := range m.reviewRows(m.reviewRowsWidth()) {
				if row.kind == reviewRowHunk {
					r.cursor = i
					break
				}
			}
		}
		return
	}
	for i := min(r.cursor, len(rows)) - 1; i >= 0; i-- {
		if rows[i].kind == reviewRowHunk {
			r.cursor = i
			return
		}
	}
	if r.file > 0 {
		r.file, r.scroll = r.file-1, 0
		prev := m.reviewRows(m.reviewRowsWidth())
		r.cursor = 0
		for i := len(prev) - 1; i >= 0; i-- {
			p := prev[i]
			if p.kind == reviewRowHunk {
				r.cursor = i
				break
			}
		}
	}
}

// ReviewWheel scrolls the diff by delta rows, moving the cursor with it.
func (m *OS) ReviewWheel(delta int) {
	if m.ReviewCompareShown() {
		m.ReviewCompareMove(delta)
		return
	}
	r := &m.review
	r.listFocus = false
	m.ReviewMove(delta)
}

func (m *OS) reviewRowUnderCursor() (reviewRow, bool) {
	r := &m.review
	if r.listFocus {
		return reviewRow{}, false
	}
	rows := r.frameRows
	if !r.frameRowsSet {
		rows = m.reviewRows(m.reviewRowsWidth())
	}
	if r.cursor < 0 || r.cursor >= len(rows) {
		return reviewRow{}, false
	}
	return rows[r.cursor], true
}

// ReviewNote opens the note editor on the line under the cursor, or with
// hunk on the whole hunk it is in.
func (m *OS) ReviewNote(hunk bool) {
	r := &m.review
	if r.query.Against != "" {
		m.reviewNotify("Notes go on a review against the base. esc goes back to it", "info", m.Settings.NotificationDuration)
		return
	}
	e := r.currentFile()
	row, ok := m.reviewRowUnderCursor()
	if e == nil || e.file == nil || !ok || row.hunk < 0 {
		m.reviewNotify("Move to a line of the diff to leave a note on it", "info", m.Settings.NotificationDuration)
		return
	}
	h := e.file.Hunks[row.hunk]
	ed := &reviewEditor{kind: reviewEditNote, path: e.path, hunkIdx: row.hunk, lineIdx: -1, automated: m.ProcessingRemoteKeys}
	if hunk || row.kind == reviewRowHunk {
		ed.hunk = h.Header
		ed.side = review.SideNew
		if h.NewLines == 0 && h.OldLines > 0 {
			ed.side = review.SideOld
		}
	} else {
		if row.kind != reviewRowLine {
			m.reviewNotify("Move to a line of the diff to leave a note on it", "info", m.Settings.NotificationDuration)
			return
		}
		ln := h.Lines[row.line]
		if ln.Op == "" {
			m.reviewNotify("This line is still loading. Try again in a moment.", "info", m.Settings.NotificationDuration)
			return
		}
		ed.lineIdx = row.line
		ed.quote = ln.Text
		if ln.Op == review.OpDelete {
			ed.side, ed.line = review.SideOld, ln.Old
		} else {
			ed.side, ed.line = review.SideNew, ln.New
		}
	}
	ed.to = m.reviewDefaultReceiver(h, ed.lineIdx)
	r.editor = ed
}

func (m *OS) reviewNoteUnderCursor() (review.Note, bool) {
	row, ok := m.reviewRowUnderCursor()
	if !ok || row.kind != reviewRowNote || row.note < 0 || row.note >= len(m.review.notes) {
		return review.Note{}, false
	}
	return m.review.notes[row.note], true
}

// ReviewEditNote opens the editor on the note under the cursor.
func (m *OS) ReviewEditNote() {
	n, ok := m.reviewNoteUnderCursor()
	if !ok {
		m.reviewNotify("Move to a note to edit it", "info", m.Settings.NotificationDuration)
		return
	}
	m.review.editor = &reviewEditor{kind: reviewEditNote, noteID: n.ID, draft: n.Text, path: n.Path, automated: m.ProcessingRemoteKeys, hunkIdx: -1, lineIdx: -1, to: n.To}
}

// ReviewResolveNote removes the note under the cursor.
func (m *OS) ReviewResolveNote() tea.Cmd {
	n, ok := m.reviewNoteUnderCursor()
	if !ok {
		m.reviewNotify("Move to a note to resolve it", "info", m.Settings.NotificationDuration)
		return nil
	}
	if m.ProcessingRemoteKeys {
		m.reviewNotify(reviewRemoteRefusal, "error", m.Settings.NotificationDuration)
		return nil
	}
	nonce, ok := m.reviewNonce()
	if !ok {
		return nil
	}
	return m.reviewNoteCmd("remove", map[string]any{"id": n.ID, "human_nonce": nonce})
}

func (m *OS) reviewNonce() (string, bool) {
	nonce := m.inboxNonce()
	if nonce == "" {
		m.reviewNotify(m.noNonceText(), "error", m.Settings.NotificationDuration*2)
		return "", false
	}
	return nonce, true
}

func (m *OS) reviewNoteCmd(action string, params map[string]any) tea.Cmd {
	r := &m.review
	call := m.reviewCaller()
	gen, attempt := r.gen, r.noteAttempt
	params["action"] = action
	params["session"] = r.diff.Session
	params["window"] = r.diff.Window
	return func() tea.Msg {
		msg := ReviewNotesMsg{Gen: gen, attempt: attempt, Action: action}
		raw, err := call("review-note", params, reviewVerbTimeout)
		if err != nil {
			msg.Err = err
			return msg
		}
		var res struct {
			Notes []review.Note `json:"notes"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			msg.Err = err
			return msg
		}
		if action != "remove" && len(res.Notes) == 0 {
			msg.Err = errors.New("the daemon returned no notes")
			return msg
		}
		msg.Notes = res.Notes
		return msg
	}
}

func (m *OS) applyReviewNotes(msg ReviewNotesMsg) {
	r := &m.review
	if msg.Gen != r.gen || msg.attempt != r.noteAttempt || !r.open {
		return
	}
	if msg.Action == "remove" {
		if msg.Err != nil {
			m.reviewNotify("Could not remove the note. "+reviewErrorText(msg.Err), "error", m.Settings.NotificationDuration*2)
			return
		}
	} else if ed := r.editor; ed != nil && ed.saving {
		ed.saving = false
		if msg.Err != nil {
			ed.saveErr = "Could not save the note. Press Enter to try again. " + reviewErrorText(msg.Err)
			return
		}
		r.editor = nil
	} else {
		return
	}
	r.notesVersion++
	r.notes = msg.Notes
	path := ""
	if e := r.currentFile(); e != nil {
		path = e.path
	}
	r.rebuildFiles()
	i := -1
	for idx, e := range r.files {
		if e.path == path {
			i = idx
			break
		}
	}
	if i >= 0 {
		r.file = i
	}
	if msg.Action == "remove" {
		m.reviewNotify("Note resolved", "info", m.Settings.NotificationDuration)
	}
}

// ReviewSend sends every unsent note to the pane's agent as one message,
// queued until it is at rest.
func (m *OS) ReviewSend() tea.Cmd {
	r := &m.review
	if r.query.Against != "" || r.diff == nil {
		return nil
	}
	if m.ProcessingRemoteKeys {
		m.reviewNotify(reviewRemoteRefusal, "error", m.Settings.NotificationDuration)
		return nil
	}
	if r.unsentNotes() == 0 {
		m.reviewNotify("No unsent notes to send. c leaves one on the line under the cursor", "info", m.Settings.NotificationDuration)
		return nil
	}
	nonce, ok := m.reviewNonce()
	if !ok {
		return nil
	}
	call := m.reviewCaller()
	gen, who, attempt := r.gen, r.who, r.noteAttempt
	params := map[string]any{"session": r.diff.Session, "window": r.diff.Window, "human_nonce": nonce}
	return func() tea.Msg {
		msg := ReviewSentMsg{Gen: gen, attempt: attempt, Who: who}
		raw, err := call("send-review", params, reviewVerbTimeout)
		if err != nil {
			msg.Err = err
			return msg
		}
		var res struct {
			Notes          int                 `json:"notes"`
			IDs            []string            `json:"ids"`
			Position       int                 `json:"position"`
			Delivering     bool                `json:"delivering"`
			Withheld       []string            `json:"withheld"`
			WithheldReason string              `json:"withheld_reason"`
			Messages       []reviewSentMessage `json:"messages"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			msg.Err = err
			return msg
		}
		msg.Notes, msg.IDs, msg.Position, msg.Delivering = res.Notes, res.IDs, res.Position, res.Delivering
		msg.Withheld, msg.WithheldReason = res.Withheld, res.WithheldReason
		msg.Messages = res.Messages
		return msg
	}
}

func (m *OS) applyReviewSent(msg ReviewSentMsg) {
	r := &m.review
	if msg.Err != nil {
		m.reviewNotify("The notes were not sent: "+reviewErrorText(msg.Err), "error", m.Settings.NotificationDuration*2)
		return
	}
	current := msg.Gen == r.gen && msg.attempt == r.noteAttempt
	if current {
		r.notesVersion++
		now := time.Now().UnixNano()
		for i := range r.notes {
			if slices.Contains(msg.IDs, r.notes[i].ID) {
				r.notes[i].SentAt = now
			}
		}
	}
	if len(msg.Messages) == 1 && current && r.diff != nil && msg.Messages[0].Window != r.diff.Window {
		msg.Who = m.reviewReceiverName(msg.Messages[0].Window)
	}
	notes := reviewCount(msg.Notes, "note")
	text := notes + " sent to " + msg.Who
	if m.learnFiles() {
		text = "On your machine, S sends " + notes + " to the agent in the pane " + msg.Who + ". Here, nothing leaves the tab."
	} else if len(msg.Messages) > 1 {
		parts := make([]string, len(msg.Messages))
		for i, s := range msg.Messages {
			to := s.Window
			if current && r.diff != nil && to == r.diff.Window {
				to = ""
			}
			name := m.reviewReceiverName(to)
			if s.Delivering {
				parts[i] = reviewCount(s.Notes, "note") + " sent to " + name
			} else {
				parts[i] = reviewCount(s.Notes, "note") + " queued for " + name
			}
		}
		text = strings.Join(parts, ". ")
	} else if !msg.Delivering {
		text = notes + " queued, sent when " + msg.Who + " is at rest"
	}
	if len(msg.Withheld) > 0 {
		text += ". " + reviewCount(len(msg.Withheld), "note") + " withheld: " + msg.WithheldReason
	}
	m.reviewNotify(text, "info", m.Settings.NotificationDuration)
}

func reviewCount(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// ReviewToggleUncommitted switches between the diff since the base and the
// uncommitted changes only.
func (m *OS) ReviewToggleUncommitted() tea.Cmd {
	r := &m.review
	if r.query.Against != "" {
		return nil
	}
	r.query.Uncommitted = !r.query.Uncommitted
	return m.reviewReload()
}

// ReviewBasePrompt opens the base line, filled with the base now shown.
func (m *OS) ReviewBasePrompt() {
	r := &m.review
	if r.query.Against != "" {
		return
	}
	base := r.query.Base
	if base == "" && r.diff != nil && !r.diff.Uncommitted {
		base = r.diff.Base
	}
	r.editor = &reviewEditor{kind: reviewEditBase, draft: base, automated: m.ProcessingRemoteKeys, hunkIdx: -1, lineIdx: -1}
}

// ReviewEditorType appends typed text to the open editor.
func (m *OS) ReviewEditorType(text string) {
	ed := m.review.editor
	if ed == nil || ed.saving || text == "" {
		return
	}
	if m.ProcessingRemoteKeys {
		ed.automated = true
	}
	limit := review.TextMax
	if ed.kind != reviewEditNote {
		limit = 4096
	}
	for _, ch := range text {
		if len(ed.draft)+len(string(ch)) > limit || !printableRune(ch, false) {
			continue
		}
		ed.draft += string(ch)
	}
}

// ReviewEditorBackspace removes the last rune of the editor's text.
func (m *OS) ReviewEditorBackspace() {
	ed := m.review.editor
	if ed == nil || ed.saving || ed.draft == "" {
		return
	}
	if m.ProcessingRemoteKeys {
		ed.automated = true
	}
	rs := []rune(ed.draft)
	ed.draft = string(rs[:len(rs)-1])
}

// ReviewEditorDeleteWord removes the last word of the editor's text, by the
// rule of DropLastWord.
func (m *OS) ReviewEditorDeleteWord() {
	ed := m.review.editor
	if ed == nil || ed.saving || ed.draft == "" {
		return
	}
	if m.ProcessingRemoteKeys {
		ed.automated = true
	}
	ed.draft = textedit.DropLastWord(ed.draft)
}

// ReviewEditorCancel drops what the editor holds.
func (m *OS) ReviewEditorCancel() {
	if ed := m.review.editor; ed != nil && !ed.saving {
		m.review.editor = nil
	}
}

// ReviewEditorSubmit saves what the editor holds: a note, a base to diff
// from, or a command to verify every attempt with.
func (m *OS) ReviewEditorSubmit() tea.Cmd {
	r := &m.review
	ed := r.editor
	if ed == nil || ed.saving {
		return nil
	}
	text := strings.TrimSpace(ed.draft)
	switch ed.kind {
	case reviewEditBase:
		r.editor = nil
		r.query.Base = text
		if text != "" {
			r.query.Uncommitted = false
		}
		return m.reviewReload()
	case reviewEditVerify:
		if text == "" {
			return nil
		}
		if ed.automated || m.ProcessingRemoteKeys {
			r.editor = nil
			m.reviewNotify(reviewRemoteRefusal, "error", m.Settings.NotificationDuration)
			return nil
		}
		r.editor = nil
		return m.reviewVerifyCmd(text)
	}
	if text == "" {
		return nil
	}
	if ed.automated || m.ProcessingRemoteKeys {
		ed.saveErr = "A remote key cannot save a note. Use your keyboard."
		if ed.automated {
			ed.saveErr = "A remote key changed the note. Press Esc and type the note again."
		}
		return nil
	}
	nonce, ok := m.reviewNonce()
	if !ok {
		return nil
	}
	ed.saving, ed.saveErr = true, ""
	if ed.noteID != "" {
		params := map[string]any{"id": ed.noteID, "text": text, "human_nonce": nonce}
		if ed.toChanged {
			params["to"] = cmp.Or(ed.to, r.diff.Window)
		}
		return m.reviewNoteCmd("edit", params)
	}
	params := map[string]any{"path": ed.path, "side": ed.side, "text": text, "human_nonce": nonce}
	if ed.to != "" {
		params["to"] = ed.to
	}
	if ed.hunk != "" {
		params["hunk"] = ed.hunk
	} else {
		params["line"] = ed.line
		params["quote"] = ed.quote
	}
	return m.reviewNoteCmd("add", params)
}

const reviewTooNarrow = "Too narrow for two columns. Widen the window, or press s for one column."

func (m *OS) reviewStatusIs(message string) bool {
	for _, n := range m.Notifications {
		if n.ID == m.review.statusID {
			return n.Message == message
		}
	}
	return false
}

// ReviewToggleSplit switches the diff between one column and the two sides
// next to each other. The cursor stays on the line it was on. On a column
// too narrow for two sides the choice is kept for when it is wide enough,
// and the dock says so.
func (m *OS) ReviewToggleSplit() {
	r := &m.review
	width := m.reviewRowsWidth()
	before, had := m.reviewRowUnderCursor()
	r.split = !r.split
	if e := r.currentFile(); r.split && e != nil && e.file != nil && len(e.file.Hunks) > 0 && !reviewSplitFits(e.file, width) {
		m.reviewNotify(reviewTooNarrow, "info", m.Settings.NotificationDuration)
	} else if !r.split && m.reviewStatusIs(reviewTooNarrow) {
		r.statusID = ""
	}
	if !had {
		return
	}
	rows := m.reviewRows(width)
	for i, row := range rows {
		if row.kind != before.kind || row.hunk != before.hunk {
			continue
		}
		switch row.kind {
		case reviewRowLine:
			if row.line != before.line && row.other != before.line && (before.other < 0 || row.line != before.other) {
				continue
			}
		case reviewRowNote:
			if row.note != before.note || row.first != before.first {
				continue
			}
		}
		r.cursor = i
		return
	}
	r.cursor = min(r.cursor, max(len(rows)-1, 0))
}

const reviewScrollStep = 8

// ReviewScrollX scrolls the focused panel sideways by dir steps, left for
// dir < 0: the code, no further than the longest line of the file needs, or
// with the file list focused, the list's paths.
func (m *OS) ReviewScrollX(dir int) {
	defer m.reviewMoved()
	r := &m.review
	if r.listFocus {
		_, _, listW, _, _ := m.reviewLayout()
		over := 0
		for _, e := range r.files {
			over = max(over, reviewPathOverflow(*r, e, listW))
		}
		r.listBack = min(max(r.listBack-dir*reviewScrollStep, 0), over)
		return
	}
	e := r.currentFile()
	if e == nil || e.file == nil {
		return
	}
	if e.path != r.xPath {
		r.xPath, r.xOff = e.path, 0
	}
	widest := 0
	for h := range e.file.Hunks {
		for _, text := range r.reviewHunk(e.file, h, -1).text {
			widest = max(widest, ansi.StringWidth(text))
		}
	}
	r.xOff = min(max(r.xOff+dir*reviewScrollStep, 0), max(widest-reviewScrollStep, 0))
}
