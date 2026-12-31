package changes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// DefaultContextLines is the number of unchanged lines shown around each change.
const DefaultContextLines = 3

// LoadRequest identifies a local or remote diff to load into Review.
type LoadRequest struct {
	Host    string
	Session string
	Window  string
	Dir     string
	Base    string
	Context int
}

// ReviewOptions configures the Iris Review screen.
type ReviewOptions struct {
	MonoFont            string
	LoadDiff            func(ctx context.Context, req LoadRequest) (*review.Diff, error)
	OnReadIndex         func(ctx context.Context, host, session, window string) (*review.Index, error)
	OnSendNotes         func(agentTarget, message string, notes []review.Note) error
	OnStageFile         func(host, session, window, filePath string, unstage bool) error
	OnStageHunk         func(host, session, window, filePath, hunkHeader string, contextLines int, unstage bool) error
	OnListCheckpoints   func(host, session, window string) (CheckpointList, error)
	OnCheckpointDiff    func(host, session, window string, n, contextLines int) (*review.Diff, error)
	OnRestoreCheckpoint func(host, session, window string, n int) error
	OnShipCommitPreview func(host, session, window string) (*review.CommitPreview, error)
	OnShipCommit        func(host, session, window, message string, previous *review.CommitPreview) (ShipResult, error)
	OnShipPushPreview   func(host, session, window string) (ShipPreview, error)
	OnShipPush          func(host, session, window, confirmToken string) (ShipResult, *ShipPreview, error)
	OnShipPRPreview     func(host, session, window, title string, draft bool) (ShipPreview, error)
	OnShipPR            func(host, session, window, title string, draft bool, confirmToken string) (ShipResult, *ShipPreview, error)
	OnCompare           func()
	OnBack              func()
	Post                func(func())
	Notify              func(text string)
}

func (rs *ReviewScreen) post(fn func()) {
	if rs.opts.Post != nil {
		rs.opts.Post(fn)
		return
	}
	if rs.ctx != nil {
		rs.ctx.Post(fn)
		return
	}
	fn()
}

type diffRowKind int

const (
	diffRowHunk diffRowKind = iota
	diffRowLine
	diffRowSplit
	diffRowNote
	diffRowCompose
)

type diffRow struct {
	key        string
	kind       diffRowKind
	hunkIdx    int
	hunkHeader string
	line       review.Line
	spans      []diffview.Span
	leftLine   *review.Line
	leftSpans  []diffview.Span
	rightLine  *review.Line
	rightSpans []diffview.Span
	note       review.Note
	lineNum    int
	side       string
}

type composeTarget struct {
	path  string
	side  string
	line  int
	quote string
}

// ReviewScreen is the Iris two-column Review view: changed files and line
// notes on the left, syntax-highlighted unified/split diff with inline notes
// and one combined Send note action on the right.
type ReviewScreen struct {
	Open         *ui.Signal[bool]
	Host         *ui.Signal[string]
	Session      *ui.Signal[string]
	Window       *ui.Signal[string]
	Dir          *ui.Signal[string]
	Branch       *ui.Signal[string]
	BaseName     *ui.Signal[string]
	ContextLines *ui.Signal[int]
	AgentName    *ui.Signal[string]
	AgentStatus  *ui.Signal[string]
	AgentTarget  *ui.Signal[string]
	Diff         *ui.Signal[*review.Diff]
	Loading      *ui.Signal[bool]
	ErrText      *ui.Signal[string]
	SelectedFile *ui.Signal[string]
	SelectedRow  *ui.Signal[string]
	SplitMode    *ui.Signal[bool]
	Notes        *ui.Signal[[]review.Note]
	StagedFiles  *ui.Signal[map[string]bool]
	StagedHunks  *ui.Signal[map[string]bool]
	Index        *ui.Signal[*review.Index]
	lastStage    struct {
		file    string
		hunk    string
		unstage bool
	}
	StatusText *ui.Signal[string]
	StatusErr  *ui.Signal[bool]
	FilterText *ui.Signal[string]
	ShowFilter *ui.Signal[bool]

	ViewMode      *ui.Signal[string]
	Checkpoints   *ui.Signal[[]worktree.Checkpoint]
	CpSelected    *ui.Signal[int]
	CpDiff        *ui.Signal[*review.Diff]
	CpLoading     *ui.Signal[bool]
	CpDiffLoading *ui.Signal[bool]
	CpErr         *ui.Signal[string]
	CpConfirm     *ui.Signal[int]

	ShipOpen      *ui.Signal[bool]
	ShipTab       *ui.Signal[string]
	ShipCommitMsg *ui.Signal[string]
	ShipPRTitle   *ui.Signal[string]
	ShipPRDraft   *ui.Signal[bool]
	ShipPreview   *ui.Signal[ShipPreview]
	commitPreview *ui.Signal[*review.CommitPreview]
	previewSeq    int
	ShipBusy      *ui.Signal[bool]
	ShipErr       *ui.Signal[string]

	composing     *ui.Signal[*composeTarget]
	draftText     *ui.Signal[string]
	opts          ReviewOptions
	ctx           *ui.Context
	noteSeq       int
	loadSeq       int
	indexRevision int
	stages        *ui.Signal[[]stageEdit]
	stageErr      error
	afterStages   func(error)

	hlMu    sync.Mutex
	hlDiff  *review.Diff
	hlCache map[string][][][]diffview.Span
}

// NewReviewScreen creates an Iris Review screen with empty initial metadata so
// nothing is fabricated when a session, branch, or agent is unknown.
func NewReviewScreen(opts ReviewOptions) *ReviewScreen {
	if opts.MonoFont == "" {
		opts.MonoFont = "JetBrainsMono Nerd Font Mono"
	}
	if opts.LoadDiff == nil {
		opts.LoadDiff = defaultLoadDiff
	}
	return &ReviewScreen{
		Open:          ui.NewSignal(false),
		stages:        ui.NewSignalFunc([]stageEdit(nil), func(a, b []stageEdit) bool { return false }),
		Host:          ui.NewSignal(""),
		Session:       ui.NewSignal(""),
		Window:        ui.NewSignal(""),
		Dir:           ui.NewSignal(""),
		Branch:        ui.NewSignal(""),
		BaseName:      ui.NewSignal(""),
		ContextLines:  ui.NewSignal(DefaultContextLines),
		AgentName:     ui.NewSignal(""),
		AgentStatus:   ui.NewSignal(""),
		AgentTarget:   ui.NewSignal(""),
		Diff:          ui.NewSignalFunc[*review.Diff](nil, func(a, b *review.Diff) bool { return a == b }),
		Loading:       ui.NewSignal(false),
		ErrText:       ui.NewSignal(""),
		SelectedFile:  ui.NewSignal(""),
		SelectedRow:   ui.NewSignal(""),
		SplitMode:     ui.NewSignal(false),
		Notes:         ui.NewSignalFunc[[]review.Note](nil, func(a, b []review.Note) bool { return false }),
		StagedFiles:   ui.NewSignalFunc(map[string]bool{}, func(a, b map[string]bool) bool { return false }),
		StagedHunks:   ui.NewSignalFunc(map[string]bool{}, func(a, b map[string]bool) bool { return false }),
		Index:         ui.NewSignalFunc[*review.Index](nil, func(a, b *review.Index) bool { return false }),
		StatusText:    ui.NewSignal(""),
		StatusErr:     ui.NewSignal(false),
		FilterText:    ui.NewSignal(""),
		ShowFilter:    ui.NewSignal(false),
		ViewMode:      ui.NewSignal("diff"),
		Checkpoints:   ui.NewSignalFunc[[]worktree.Checkpoint](nil, func(a, b []worktree.Checkpoint) bool { return false }),
		CpSelected:    ui.NewSignal(0),
		CpDiff:        ui.NewSignalFunc[*review.Diff](nil, func(a, b *review.Diff) bool { return a == b }),
		CpLoading:     ui.NewSignal(false),
		CpDiffLoading: ui.NewSignal(false),
		CpErr:         ui.NewSignal(""),
		CpConfirm:     ui.NewSignal(0),
		ShipOpen:      ui.NewSignal(false),
		ShipTab:       ui.NewSignal("commit"),
		ShipCommitMsg: ui.NewSignal(""),
		ShipPRTitle:   ui.NewSignal(""),
		ShipPRDraft:   ui.NewSignal(false),
		ShipPreview:   ui.NewSignalFunc(ShipPreview{}, func(a, b ShipPreview) bool { return false }),
		ShipBusy:      ui.NewSignal(false),
		commitPreview: ui.NewSignal[*review.CommitPreview](nil),
		ShipErr:       ui.NewSignal(""),
		composing:     ui.NewSignal[*composeTarget](nil),
		draftText:     ui.NewSignal(""),
		opts:          opts,
		hlCache:       map[string][][][]diffview.Span{},
	}
}

func defaultLoadDiff(ctx context.Context, req LoadRequest) (*review.Diff, error) {
	if req.Dir == "" {
		return nil, errors.New("no repository directory is set")
	}
	ctxLines := req.Context
	if ctxLines <= 0 {
		ctxLines = DefaultContextLines
	}
	resolved, err := review.ResolveBase(ctx, req.Dir, req.Base, "", req.Base == "" || req.Base == "HEAD")
	if err != nil {
		return nil, err
	}
	return review.Build(ctx, review.Options{
		Dir:     req.Dir,
		Base:    resolved,
		Context: ctxLines,
		Limits:  review.DefaultLimits,
	})
}

// ChangedCount returns the number of changed files for the sidebar Review badge.
func (rs *ReviewScreen) ChangedCount() int {
	d := rs.Diff.Get()
	if d == nil {
		return 0
	}
	return len(d.Files)
}

// Load reads the local repository diff for dir against base using the current
// context line count.
func (rs *ReviewScreen) Load(dir, base string) {
	rs.LoadTarget(LoadRequest{
		Dir:     dir,
		Base:    base,
		Context: rs.ContextLines.Peek(),
	})
}

// LoadTarget loads a local or remote repository diff asynchronously without
// blocking the UI thread.
func (rs *ReviewScreen) LoadTarget(req LoadRequest) {
	if req.Context <= 0 {
		req.Context = rs.ContextLines.Peek()
	}
	if req.Context <= 0 {
		req.Context = DefaultContextLines
	}
	if rs.ShipOpen.Peek() {
		rs.CloseShip()
	}
	rs.loadSeq++
	rs.StagedFiles.Set(map[string]bool{})
	rs.StagedHunks.Set(map[string]bool{})
	rs.lastStage.file = ""
	rs.Host.Set(req.Host)
	rs.Session.Set(req.Session)
	rs.Window.Set(req.Window)
	rs.Dir.Set(req.Dir)
	if req.Base != "" {
		rs.BaseName.Set(req.Base)
	}
	if req.Dir == "" && req.Session == "" {
		rs.Diff.Set(nil)
		rs.ErrText.Set("")
		rs.Loading.Set(false)
		return
	}
	seq := rs.loadSeq
	rs.Loading.Set(true)
	rs.ErrText.Set("")
	loader := rs.opts.LoadDiff
	idxReader := rs.opts.OnReadIndex
	go func() {
		d, err := loader(context.Background(), req)
		var idx *review.Index
		if err == nil && idxReader != nil && req.Session != "" {
			idx, _ = idxReader(context.Background(), req.Host, req.Session, req.Window)
		}
		apply := func() {
			if rs.loadSeq != seq {
				return
			}
			rs.Loading.Set(false)
			if err != nil {
				rs.ErrText.Set(err.Error())
				rs.Diff.Set(nil)
				return
			}
			rs.ErrText.Set("")
			if d != nil && d.Base != "" && rs.BaseName.Peek() == "" {
				rs.BaseName.Set(d.Base)
			}
			rs.Index.Set(idx)
			rs.SetDiff(d)
		}
		rs.post(apply)
	}()
}

// CycleContext increases the visible context lines around each change (3 -> 10
// -> 20 -> 3) and reloads the active diff when a target is loaded.
func (rs *ReviewScreen) CycleContext() {
	next := 10
	switch rs.ContextLines.Peek() {
	case 3:
		next = 10
	case 10:
		next = 20
	default:
		next = DefaultContextLines
	}
	rs.ContextLines.Set(next)
	if rs.Dir.Peek() != "" || rs.Session.Peek() != "" {
		rs.LoadTarget(LoadRequest{
			Host:    rs.Host.Peek(),
			Session: rs.Session.Peek(),
			Window:  rs.Window.Peek(),
			Dir:     rs.Dir.Peek(),
			Base:    rs.BaseName.Peek(),
			Context: next,
		})
	}
}

// SetDiff replaces the displayed diff and keeps or initializes file selection.
func (rs *ReviewScreen) SetDiff(d *review.Diff) {
	rs.hlMu.Lock()
	rs.hlDiff = d
	rs.hlCache = map[string][][][]diffview.Span{}
	rs.hlMu.Unlock()
	rs.Diff.Set(d)
	if d == nil || len(d.Files) == 0 {
		rs.SelectedFile.Set("")
		return
	}
	cur := rs.SelectedFile.Peek()
	if cur == "" || d.FileByPath(cur) == nil {
		rs.SelectedFile.Set(d.Files[0].Path)
	}
}

func (rs *ReviewScreen) fileSpans(f *review.File) [][][]diffview.Span {
	if f == nil {
		return nil
	}
	rs.hlMu.Lock()
	if cached, ok := rs.hlCache[f.Path]; ok {
		rs.hlMu.Unlock()
		return cached
	}
	rs.hlMu.Unlock()

	perHunk := make([][][]diffview.Span, len(f.Hunks))
	for hi, h := range f.Hunks {
		lines := make([]string, len(h.Lines))
		for li, ln := range h.Lines {
			lines[li] = ln.Text
		}
		perHunk[hi] = diffview.Highlight(f.Path, lines)
	}

	rs.hlMu.Lock()
	rs.hlCache[f.Path] = perHunk
	rs.hlMu.Unlock()
	return perHunk
}

// AddNote appends a draft review note on path/line.
func (rs *ReviewScreen) AddNote(filePath, side string, line int, quote, text string) {
	text = strings.TrimSpace(text)
	if text == "" || filePath == "" || line <= 0 {
		return
	}
	if side == "" {
		side = review.SideNew
	}
	rs.noteSeq++
	n := review.Note{
		ID:    "n" + strconv.Itoa(rs.noteSeq),
		Path:  filePath,
		Side:  side,
		Line:  line,
		Quote: strings.TrimSpace(quote),
		Text:  text,
		By:    review.ByHuman,
		At:    time.Now().UnixNano(),
	}
	next := append(slices.Clone(rs.Notes.Peek()), n)
	rs.Notes.Set(next)
}

// StartNote opens the inline composer on a specific diff line.
func (rs *ReviewScreen) StartNote(filePath, side string, line int, quote string) {
	rs.draftText.Set("")
	rs.composing.Set(&composeTarget{path: filePath, side: side, line: line, quote: quote})
}

// CommitDraft saves the current inline note composer into Notes.
func (rs *ReviewScreen) CommitDraft() {
	t := rs.composing.Peek()
	if t == nil {
		return
	}
	txt := strings.TrimSpace(rs.draftText.Peek())
	if txt != "" {
		rs.AddNote(t.path, t.side, t.line, t.quote, txt)
	}
	rs.composing.Set(nil)
	rs.draftText.Set("")
}

// ComposeMessage builds the single combined message for all drafted notes
// using internal/review.Compose.
func (rs *ReviewScreen) ComposeMessage() string {
	notes := rs.Notes.Peek()
	if len(notes) == 0 {
		return ""
	}
	return review.Compose(review.Message{
		From:     "the person",
		Base:     rs.BaseName.Peek(),
		Notes:    notes,
		SenderBy: review.ByHuman,
	})
}

// SendNotes delivers all drafted notes to the agent as one combined message.
// Notes are kept if no agent is configured or if delivery fails.
func (rs *ReviewScreen) SendNotes() {
	rs.CommitDraft()
	notes := slices.Clone(rs.Notes.Peek())
	if len(notes) == 0 {
		rs.StatusErr.Set(true)
		rs.StatusText.Set("Add a line note before sending.")
		return
	}
	if rs.opts.OnSendNotes == nil {
		rs.StatusErr.Set(true)
		rs.StatusText.Set("No agent is connected to receive notes.")
		return
	}
	msg := rs.ComposeMessage()
	target := rs.AgentTarget.Peek()
	send := rs.opts.OnSendNotes
	c := rs.ctx
	finish := func(err error) {
		if err != nil {
			rs.StatusErr.Set(true)
			rs.StatusText.Set(err.Error())
			if rs.opts.Notify != nil {
				rs.opts.Notify(err.Error())
			}
			return
		}
		rs.Notes.Set(nil)
		rs.StatusErr.Set(false)
		noun := "note"
		if len(notes) > 1 {
			noun = "notes"
		}
		agent := rs.AgentName.Peek()
		if agent == "" {
			agent = "agent"
		}
		status := fmt.Sprintf("Sent %d %s to %s.", len(notes), noun, agent)
		rs.StatusText.Set(status)
		if rs.opts.Notify != nil {
			rs.opts.Notify(status)
		}
	}
	if c == nil {
		finish(send(target, msg, notes))
		return
	}
	go func() {
		err := send(target, msg, notes)
		c.Post(func() { finish(err) })
	}()
}

func (rs *ReviewScreen) filteredFiles(d *review.Diff) []review.File {
	if d == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(rs.FilterText.Get()))
	if q == "" {
		return d.Files
	}
	var out []review.File
	for _, f := range d.Files {
		if strings.Contains(strings.ToLower(f.Path), q) {
			out = append(out, f)
		}
	}
	return out
}

func (rs *ReviewScreen) activeFile() *review.File {
	d := rs.Diff.Get()
	if d == nil || len(d.Files) == 0 {
		return nil
	}
	if f := d.FileByPath(rs.SelectedFile.Get()); f != nil {
		return f
	}
	return &d.Files[0]
}

func (rs *ReviewScreen) stepFile(delta int) {
	d := rs.Diff.Peek()
	if d == nil || len(d.Files) == 0 {
		return
	}
	cur := rs.SelectedFile.Peek()
	idx := 0
	for i, f := range d.Files {
		if f.Path == cur {
			idx = i
			break
		}
	}
	next := (idx + delta + len(d.Files)) % len(d.Files)
	rs.SelectedFile.Set(d.Files[next].Path)
	rs.SelectedRow.Set("")
}

func (rs *ReviewScreen) buildRows(f *review.File) []diffRow {
	if f == nil {
		return nil
	}
	if rs.SplitMode.Get() {
		return rs.buildSplitRows(f)
	}
	notes := rs.Notes.Get()
	comp := rs.composing.Get()
	hl := rs.fileSpans(f)
	var out []diffRow
	for hi, h := range f.Hunks {
		out = append(out, diffRow{
			key:        fmt.Sprintf("h:%d:%s", hi, h.Header),
			kind:       diffRowHunk,
			hunkIdx:    hi,
			hunkHeader: h.Header,
		})
		for li, ln := range h.Lines {
			side := review.SideNew
			num := ln.New
			if num == 0 {
				side = review.SideOld
				num = ln.Old
			}
			var sp []diffview.Span
			if hi < len(hl) && li < len(hl[hi]) {
				sp = hl[hi][li]
			}
			rkey := fmt.Sprintf("l:%d:%d", hi, li)
			out = append(out, diffRow{
				key:     rkey,
				kind:    diffRowLine,
				hunkIdx: hi,
				line:    ln,
				spans:   sp,
				lineNum: num,
				side:    side,
			})
			out = appendNotesAndCompose(out, f.Path, side, num, notes, comp)
		}
	}
	return out
}

func (rs *ReviewScreen) buildSplitRows(f *review.File) []diffRow {
	notes := rs.Notes.Get()
	comp := rs.composing.Get()
	hl := rs.fileSpans(f)
	var out []diffRow
	for hi, h := range f.Hunks {
		out = append(out, diffRow{
			key:        fmt.Sprintf("h:%d:%s", hi, h.Header),
			kind:       diffRowHunk,
			hunkIdx:    hi,
			hunkHeader: h.Header,
		})
		for li := 0; li < len(h.Lines); {
			ln := h.Lines[li]
			if ln.Op == review.OpContext {
				var sp []diffview.Span
				if hi < len(hl) && li < len(hl[hi]) {
					sp = hl[hi][li]
				}
				cp := ln
				out = append(out, diffRow{
					key:        fmt.Sprintf("s:%d:%d", hi, li),
					kind:       diffRowSplit,
					hunkIdx:    hi,
					leftLine:   &cp,
					leftSpans:  sp,
					rightLine:  &cp,
					rightSpans: sp,
					lineNum:    ln.New,
					side:       review.SideNew,
				})
				out = appendNotesAndCompose(out, f.Path, review.SideNew, ln.New, notes, comp)
				li++
				continue
			}
			var dels, adds []int
			for li < len(h.Lines) && h.Lines[li].Op == review.OpDelete {
				dels = append(dels, li)
				li++
			}
			for li < len(h.Lines) && h.Lines[li].Op == review.OpAdd {
				adds = append(adds, li)
				li++
			}
			pairCount := max(len(dels), len(adds))
			for pi := range pairCount {
				row := diffRow{
					key:     fmt.Sprintf("s:%d:%d:%d", hi, li, pi),
					kind:    diffRowSplit,
					hunkIdx: hi,
				}
				if pi < len(dels) {
					di := dels[pi]
					cp := h.Lines[di]
					row.leftLine = &cp
					if hi < len(hl) && di < len(hl[hi]) {
						row.leftSpans = hl[hi][di]
					}
					row.lineNum = cp.Old
					row.side = review.SideOld
				}
				if pi < len(adds) {
					ai := adds[pi]
					cp := h.Lines[ai]
					row.rightLine = &cp
					if hi < len(hl) && ai < len(hl[hi]) {
						row.rightSpans = hl[hi][ai]
					}
					row.lineNum = cp.New
					row.side = review.SideNew
				}
				out = append(out, row)
				if row.leftLine != nil {
					out = appendNotesAndCompose(out, f.Path, review.SideOld, row.leftLine.Old, notes, comp)
				}
				if row.rightLine != nil {
					out = appendNotesAndCompose(out, f.Path, review.SideNew, row.rightLine.New, notes, comp)
				}
			}
		}
	}
	return out
}

func appendNotesAndCompose(out []diffRow, filePath, side string, num int, notes []review.Note, comp *composeTarget) []diffRow {
	for _, n := range notes {
		if n.Path == filePath && n.Side == side && n.Line == num {
			out = append(out, diffRow{
				key:     "n:" + n.ID,
				kind:    diffRowNote,
				note:    n,
				lineNum: num,
				side:    side,
			})
		}
	}
	if comp != nil && comp.path == filePath && comp.side == side && comp.line == num {
		out = append(out, diffRow{
			key:     fmt.Sprintf("c:%s:%s:%d", comp.path, comp.side, comp.line),
			kind:    diffRowCompose,
			lineNum: num,
			side:    side,
		})
	}
	return out
}

func (rs *ReviewScreen) stepLine(delta int) {
	f := rs.activeFile()
	if f == nil {
		return
	}
	rows := rs.buildRows(f)
	var lineRows []diffRow
	for _, r := range rows {
		if r.kind == diffRowLine || r.kind == diffRowSplit {
			lineRows = append(lineRows, r)
		}
	}
	if len(lineRows) == 0 {
		return
	}
	cur := rs.SelectedRow.Peek()
	idx := -1
	for i, r := range lineRows {
		if r.key == cur {
			idx = i
			break
		}
	}
	if idx < 0 {
		if delta >= 0 {
			idx = 0
		} else {
			idx = len(lineRows) - 1
		}
	} else {
		idx = min(max(idx+delta, 0), len(lineRows)-1)
	}
	rs.SelectedRow.Set(lineRows[idx].key)
}

func (rs *ReviewScreen) startNoteOnSelected() {
	f := rs.activeFile()
	if f == nil {
		return
	}
	rows := rs.buildRows(f)
	cur := rs.SelectedRow.Peek()
	var pick *diffRow
	for i := range rows {
		if rows[i].kind != diffRowLine && rows[i].kind != diffRowSplit {
			continue
		}
		if pick == nil {
			pick = &rows[i]
		}
		if rows[i].key == cur {
			pick = &rows[i]
			break
		}
	}
	if pick != nil {
		quote := pick.line.Text
		if pick.kind == diffRowSplit {
			if pick.rightLine != nil {
				quote = pick.rightLine.Text
			} else if pick.leftLine != nil {
				quote = pick.leftLine.Text
			}
		}
		rs.StartNote(f.Path, pick.side, pick.lineNum, quote)
	}
}

var (
	rvIcChevLeft  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m15 18-6-6 6-6"/></svg>`))
	rvIcChevRight = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>`))
	rvIcChevDown  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>`))
	rvIcBranch    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><line x1="6" x2="6" y1="3" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/></svg>`))
	rvIcTerm      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/></svg>`))
	rvIcFilter    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><line x1="4" x2="14" y1="7" y2="7"/><line x1="18" x2="20" y1="7" y2="7"/><circle cx="16" cy="7" r="2"/><line x1="4" x2="8" y1="17" y2="17"/><line x1="12" x2="20" y1="17" y2="17"/><circle cx="10" cy="17" r="2"/></svg>`))
	rvIcCode      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/></svg>`))
	rvIcNote      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>`))
	rvIcSparkle   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8M18.4 5.6 5.6 18.4"/></svg>`))
	rvIcCheck     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="m9 12 2 2 4-4"/></svg>`))
	rvIcQuestion  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"/><line x1="12" x2="12.01" y1="17" y2="17"/></svg>`))
	rvIcAlert     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><line x1="12" x2="12" y1="8" y2="12"/><line x1="12" x2="12.01" y1="16" y2="16"/></svg>`))
	rvIcWorking   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-6.219-8.56"/></svg>`))
	rvIcLayout    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M12 3v18"/></svg>`))
	rvIcExpand    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/></svg>`))
	rvIcHistory   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l4 2"/></svg>`))
	rvIcShip      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M12 19V5"/><path d="m5 12 7-7 7 7"/></svg>`))
	rvIcCompare   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="7" height="18" x="3" y="3" rx="1"/><rect width="7" height="18" x="14" y="3" rx="1"/></svg>`))
)

var (
	rvTopBar     = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	rvCrumb      = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfacePressed)))
	rvWrap       = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 12, 12), s.Gap(12), s.MinHeight(0))
	rvLeftPane   = s.Of(s.Height(s.Fill), s.NoShrink(true), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	rvRightPane  = s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	rvLeftHead   = s.Of(s.Direction(s.Horizontal), s.Padding(16, 16, 10, 16), s.Align(s.Center), s.NoShrink(true))
	rvTitle      = s.Of(s.FontSize(17.5), s.FontWeight(s.Semibold), s.Grow(1))
	rvBasePill   = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Margin(0, 14, 14, 14), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Radius(9), s.BorderWidth(1), s.Cursor(s.CursorPointer), s.NoShrink(true))
	rvSecRow     = s.Of(s.Direction(s.Horizontal), s.Padding(8, 16, 8, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	rvSecTxt     = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.Grow(1))
	rvFileRow    = s.Of(s.Direction(s.Horizontal), s.Margin(2, 10), s.Padding(10, 12), s.Gap(10), s.Radius(10), s.Align(s.Center), s.Cursor(s.CursorPointer))
	rvFileName   = s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…"))
	rvFileDir    = s.Of(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"))
	rvStatTxt    = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.FontFeatures("tnum"), s.NoShrink(true))
	rvNoteItem   = s.Of(s.Margin(3, 12), s.Padding(12, 14), s.Gap(4), s.Radius(10), s.BorderWidth(1), s.Cursor(s.CursorPointer))
	rvDetailHead = s.Of(s.Direction(s.Horizontal), s.Height(54), s.Padding(0, 20), s.Gap(10), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.NoShrink(true))
	rvActBtn     = s.Of(s.Direction(s.Horizontal), s.Height(32), s.Padding(0, 12), s.Gap(7), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true))
	rvHunkRow    = s.Of(s.Direction(s.Horizontal), s.Height(38), s.Padding(0, 18), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.Width(s.Fill))
	rvCodeRow    = s.Of(s.Direction(s.Horizontal), s.MinHeight(26), s.Padding(3, 22, 3, 16), s.Gap(10), s.Align(s.Start), s.Width(s.Fill), s.Cursor(s.CursorPointer))
	rvSplitRow   = s.Of(s.Direction(s.Horizontal), s.MinHeight(26), s.Width(s.Fill))
	rvSplitHalf  = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(26), s.Padding(3, 10), s.Gap(8), s.Align(s.Start), s.Cursor(s.CursorPointer))
	rvLineNum    = s.Of(s.Width(34), s.TextAlign(s.End), s.FontSize(12.5), s.FontFeatures("tnum"), s.NoShrink(true))
	rvOpSign     = s.Of(s.Width(14), s.TextAlign(s.Center), s.FontSize(13), s.FontWeight(s.Semibold), s.NoShrink(true))
	rvCodeTxt    = s.Of(s.FontSize(13), s.LineHeight(1.45), s.FontFeatures("calt=0,liga=0,dlig=0,clig=0"), s.Grow(1), s.MinWidth(0))
	rvInlineCard = s.Of(s.Margin(6, 20, 8, 86), s.Padding(14, 16), s.Gap(8), s.Radius(11), s.BorderWidth(1))
	rvDetailFoot = s.Of(s.Direction(s.Horizontal), s.Height(56), s.Padding(0, 20), s.Gap(12), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.NoShrink(true))
	rvSendBtn    = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.Radius(9), s.FontSize(13), s.FontWeight(s.Semibold), s.Cursor(s.CursorPointer), s.NoShrink(true))
)

// TopBar renders the Iris Review breadcrumb bar.
func (rs *ReviewScreen) TopBar(st *store.Store) {
	sessName := func() string {
		if ss := st.Session(st.Selected.Get()); ss != nil {
			return ss.Name.Get()
		}
		return "Sessions"
	}
	back := func() {
		rs.Open.Set(false)
		if rs.opts.OnBack != nil {
			rs.opts.OnBack()
		}
	}
	bar := ui.Current().TitleBar()
	win := ui.Current().Size()
	compact := func() bool { return win.Get().Width <= 980 }

	ui.Row().Style(rvTopBar, s.PaddingEnd(func() float32 { return bar.Get().Right + 16 })).DragWindow().Children(func() {
		ui.Row().Style(rvCrumb).Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Icon(rvIcChevLeft).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3))
			ui.Text(sessName).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		})
		ui.Icon(rvIcChevRight).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
		ui.Text("Review").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return rs.Host.Get() != "" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center), s.MarginEnd(10), s.Padding(2, 8), s.Radius(6), s.Background(theme.Fill), s.NoShrink(true)).Children(func() {
				ui.Text(rs.Host).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.SingleLine(true), s.NoShrink(true))
			})
		})
		ui.Show(func() bool { return rs.Branch.Get() != "" && !compact() }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center), s.MarginEnd(10)).Children(func() {
				ui.Icon(rvIcBranch).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
				ui.Text(rs.Branch).Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
			})
		})
		if rs.opts.OnListCheckpoints != nil {
			ui.Row().Style(rvCrumb, s.NoShrink(true), s.Background(func() s.Color {
				if rs.ViewMode.Get() == "checkpoints" {
					return theme.NavActive()
				}
				return theme.Fill()
			}), s.BorderWidth(1), s.BorderColor(theme.Line)).
				Focusable().Role(ui.RoleButton).Label("Checkpoints").OnClick(func() {
				if rs.ViewMode.Peek() == "checkpoints" {
					rs.CloseCheckpoints()
				} else {
					rs.OpenCheckpoints()
				}
			}).Children(func() {
				ui.Icon(rvIcHistory).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
				ui.Text("Checkpoints").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true)).Hidden(compact)
			})
		}
		if rs.opts.OnShipCommit != nil || rs.opts.OnShipPushPreview != nil || rs.opts.OnShipPRPreview != nil {
			ui.Row().Style(rvCrumb, s.NoShrink(true), s.Background(func() s.Color {
				if rs.ShipOpen.Get() {
					return theme.NavActive()
				}
				return theme.Fill()
			}), s.BorderWidth(1), s.BorderColor(theme.Line)).
				Focusable().Role(ui.RoleButton).Label("Ship").OnClick(func() {
				if rs.ShipOpen.Peek() {
					rs.CloseShip()
				} else {
					rs.CloseCheckpoints()
					rs.OpenShip()
				}
			}).Children(func() {
				ui.Icon(rvIcShip).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
				ui.Text("Ship").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true)).Hidden(compact)
			})
		}
		if rs.opts.OnCompare != nil {
			ui.Row().Style(rvCrumb, s.NoShrink(true), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line)).
				Focusable().Role(ui.RoleButton).Label("Compare").OnClick(rs.opts.OnCompare).Children(func() {
				ui.Icon(rvIcCompare).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
				ui.Text("Compare").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true)).Hidden(compact)
			})
		}
		ui.Row().Style(rvCrumb, s.NoShrink(true), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line)).
			Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Icon(rvIcTerm).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
			ui.Text("Show panes").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true)).Hidden(compact)
		})
	})
}

// View renders the two-column Iris Review screen.
func (rs *ReviewScreen) View() {
	rs.ctx = ui.Current()
	wrap := ui.Row().Style(rvWrap).Focusable().AutoFocus().Label("Review screen").OnKey(func(ev ui.KeyEvent) bool {
		if rs.composing.Peek() != nil {
			if ev.Key == ui.KeyEscape {
				rs.composing.Set(nil)
				return true
			}
			return false
		}
		if ev.Mods == ui.Cmd && ev.Key == ui.KeyEnter {
			rs.SendNotes()
			return true
		}
		if (ev.Mods == 0 || ev.Mods == ui.Shift) && (ev.Key == ui.KeyBracketLeft || ev.Key == ui.KeyBracketRight) {
			step := 1
			if ev.Key == ui.KeyBracketLeft {
				step = -1
			}
			if ev.Mods == ui.Shift {
				rs.stepFile(step)
			} else {
				rs.StepHunk(step)
			}
			return true
		}
		if ev.Mods != 0 {
			return false
		}
		switch ev.Key {
		case ui.KeyEscape:
			rs.Open.Set(false)
			if rs.opts.OnBack != nil {
				rs.opts.OnBack()
			}
			return true
		case ui.KeyJ, ui.KeyDown:
			rs.stepLine(1)
			return true
		case ui.KeyK, ui.KeyUp:
			rs.stepLine(-1)
			return true
		case ui.KeyZ:
			rs.UndoLastStage()
			return true
		case ui.KeyN:
			rs.startNoteOnSelected()
			return true
		case ui.KeyU:
			rs.SplitMode.Set(!rs.SplitMode.Peek())
			return true
		case ui.KeyC:
			rs.CycleContext()
			return true
		}
		return false
	})
	wrap.Children(func() {
		ui.Dynamic(func() {
			if rs.ViewMode.Get() == "checkpoints" {
				rs.checkpointsView()
				return
			}
			rs.leftColumn()
			rs.rightColumn()
		})
	})
}

func (rs *ReviewScreen) leftColumn() {
	win := ui.Current().Size()
	ui.Column().Style(rvLeftPane, s.Width(func() float32 {
		w := theme.ListPaneWidthFor(win.Get().Width)
		if w == 316 {
			return 302
		}
		return w
	}), s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(rvLeftHead).Children(func() {
			ui.Text("Review").Style(rvTitle, s.TextColor(theme.Text))
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfacePressed))).
				Focusable().Role(ui.RoleButton).Label("Filter changed files").
				OnClick(func() { rs.ShowFilter.Set(!rs.ShowFilter.Peek()) }).
				Children(func() { ui.Icon(rvIcFilter).Style(s.Width(15), s.Height(15), s.TextColor(theme.Text3)) })
		})
		ui.Show(rs.ShowFilter.Get, func() {
			ui.Row().Style(s.Height(32), s.Margin(0, 14, 10, 14), s.Padding(0, 10), s.Align(s.Center), s.Radius(8), s.BorderWidth(1),
				s.Background(theme.Well), s.BorderColor(theme.Line), s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
				in := ui.TextInputBase(rs.FilterText).Placeholder("Filter files")
				in.Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).
					Label("Filter files").FocusRing(false)
			})
		})
		ui.Row().Style(rvBasePill, s.Background(theme.Well), s.BorderColor(theme.Line)).Focusable().Role(ui.RoleButton).Label("Switch diff base").
			OnClick(func() {
				next := "HEAD"
				if rs.BaseName.Peek() == "HEAD" {
					next = "main"
				}
				rs.BaseName.Set(next)
				if rs.Dir.Peek() != "" || rs.Session.Peek() != "" {
					rs.LoadTarget(LoadRequest{
						Host:    rs.Host.Peek(),
						Session: rs.Session.Peek(),
						Window:  rs.Window.Peek(),
						Dir:     rs.Dir.Peek(),
						Base:    next,
						Context: rs.ContextLines.Peek(),
					})
				}
			}).Children(func() {
			ui.Icon(rvIcBranch).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3), s.NoShrink(true))
			ui.Text(func() string {
				br, base := rs.Branch.Get(), rs.BaseName.Get()
				if br != "" && base != "" {
					return br + " → " + base
				}
				if base != "" {
					return "Against " + base
				}
				if br != "" {
					return br
				}
				return "Working tree"
			}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.Grow(1), s.SingleLine(true))
			ui.Icon(rvIcChevDown).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3), s.NoShrink(true))
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				d := rs.Diff.Get()
				files := rs.filteredFiles(d)
				var addTot, remTot int
				for _, f := range files {
					addTot += f.Added
					remTot += f.Removed
				}
				ui.Row().Style(rvSecRow).Children(func() {
					label := fmt.Sprintf("%d changed files", len(files))
					if len(files) == 1 {
						label = "1 changed file"
					}
					ui.Text(label).Style(rvSecTxt, s.TextColor(theme.Text3))
					if addTot > 0 {
						ui.Text("+"+strconv.Itoa(addTot)).Style(rvStatTxt, s.TextColor(theme.Ok))
					}
					if remTot > 0 {
						ui.Text("-"+strconv.Itoa(remTot)).Style(rvStatTxt, s.TextColor(theme.Err))
					}
				})
				for _, f := range files {
					rs.fileRow(f)
				}
			})
			ui.Dynamic(func() {
				notes := rs.Notes.Get()
				if len(notes) > 0 {
					ui.Row().Style(rvSecRow, s.MarginTop(12)).Children(func() {
						nl := fmt.Sprintf("%d line notes", len(notes))
						if len(notes) == 1 {
							nl = "1 line note"
						}
						ui.Text(nl).Style(rvSecTxt, s.TextColor(theme.Text3))
						ui.Icon(rvIcNote).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3))
					})
					for _, n := range notes {
						note := n
						ui.Column().Style(rvNoteItem, s.Background(theme.Well), s.BorderColor(theme.Line)).
							Focusable().Role(ui.RoleButton).Label(fmt.Sprintf("%s line %d", path.Base(note.Path), note.Line)).
							OnClick(func() { rs.SelectedFile.Set(note.Path) }).
							Children(func() {
								ui.Text(fmt.Sprintf("%s · %d", path.Base(note.Path), note.Line)).
									Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(theme.AccentText), s.FontFeatures("tnum"))
								ui.Text(note.Text).Style(s.FontSize(12.5), s.TextColor(theme.Text2), s.MaxLines(2), s.Ellipsis("…"))
							})
					}
				}
			})
		})
	})
}

func (rs *ReviewScreen) fileRow(f review.File) {
	p := f.Path
	active := ui.NewMemo(func() bool { return rs.SelectedFile.Get() == p })
	base := path.Base(p)
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	ui.Row().Style(rvFileRow,
		s.Background(func() s.Color {
			if active.Get() {
				return theme.NavActive()
			}
			return s.Transparent
		}),
	).Focusable().Role(ui.RoleButton).Label(p).OnClick(func() { rs.SelectedFile.Set(p) }).Children(func() {
		ui.Icon(rvIcCode).Style(s.Width(15), s.Height(15), s.TextColor(func() s.Color {
			if active.Get() {
				return theme.AccentText()
			}
			return theme.Text3()
		}), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(base).Style(rvFileName, s.TextColor(theme.Text))
			if dir != "" {
				ui.Text(dir).Style(rvFileDir, s.TextColor(theme.Text3))
			}
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.NoShrink(true)).Children(func() {
			if f.Added > 0 {
				ui.Text("+"+strconv.Itoa(f.Added)).Style(rvStatTxt, s.TextColor(theme.Ok))
			}
			if f.Removed > 0 {
				ui.Text("-"+strconv.Itoa(f.Removed)).Style(rvStatTxt, s.TextColor(theme.Err))
			}
		})
	})
}

func (rs *ReviewScreen) rightColumn() {
	ui.Column().Style(rvRightPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		rs.shipSheet()
		ui.Dynamic(func() {
			switch {
			case rs.Loading.Get():
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Spinner()
					ui.Text("Loading changes…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
				return
			case rs.ErrText.Get() != "":
				message("Could not load changes", rs.ErrText.Get())
				return
			}
			f := rs.activeFile()
			if f == nil {
				message("No changes", "Every change in this session is committed.")
				return
			}
			rs.detailHeader(*f)
			rs.diffBody(*f)
			rs.detailFooter()
		})
	})
}

func (rs *ReviewScreen) fileMark(filePath string) review.HunkStage {
	if mark := rs.previewMark(filePath, ""); mark != 0 {
		return mark
	}
	if idx := rs.Index.Get(); idx != nil {
		if d := rs.Diff.Get(); d != nil {
			if f := d.FileByPath(filePath); f != nil {
				marks := idx.Marks(f)
				if len(marks) > 0 {
					var all review.HunkStage
					for _, m := range marks {
						all |= m
					}
					return all
				}
			}
		}
		return 0
	}
	if rs.StagedFiles.Get()[filePath] {
		return review.InIndex
	}
	return review.InWork
}

func (rs *ReviewScreen) hunkMark(filePath, header string) review.HunkStage {
	if mark := rs.previewMark(filePath, header); mark != 0 {
		return mark
	}
	if idx := rs.Index.Get(); idx != nil {
		if d := rs.Diff.Get(); d != nil {
			if f := d.FileByPath(filePath); f != nil {
				marks := idx.Marks(f)
				for i, h := range f.Hunks {
					if h.Header == header && i < len(marks) {
						return marks[i]
					}
				}
			}
		}
		return 0
	}
	if rs.StagedHunks.Get()[filePath+"\x00"+header] {
		return review.InIndex
	}
	return review.InWork
}

func (rs *ReviewScreen) detailHeader(f review.File) {
	staged := ui.NewMemo(func() bool { return rs.fileMark(f.Path) == review.InIndex })
	win := ui.Current().Size()
	compact := func() bool { return win.Get().Width > 0 && win.Get().Width < 1040 }
	btnFit := s.Dynamic(func() s.Attr {
		if compact() {
			return s.Of(s.Height(26), s.Padding(0, 7), s.Gap(4), s.FontSize(11.5))
		}
		return s.Attr{}
	})
	ui.Row().Style(rvDetailHead, s.Background(theme.PaneHdr), s.BorderColor(theme.Line), s.Dynamic(func() s.Attr {
		if compact() {
			return s.Of(s.Padding(0, 12), s.Gap(6))
		}
		return s.Attr{}
	})).Children(func() {
		ui.Icon(rvIcCode).Style(s.Width(16), s.Height(16), s.TextColor(theme.Text3), s.NoShrink(true))
		ui.Text(func() string {
			if win.Get().Width > 0 && win.Get().Width < 1200 {
				return path.Base(f.Path)
			}
			return f.Path
		}).Tooltip(f.Path).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…"))
		if f.Added > 0 {
			ui.Text("+"+strconv.Itoa(f.Added)).Style(rvStatTxt, s.TextColor(theme.Ok))
		}
		if f.Removed > 0 {
			ui.Text("-"+strconv.Itoa(f.Removed)).Style(rvStatTxt, s.TextColor(theme.Err))
		}
		ui.Box().Style(s.Grow(1))
		ui.ButtonBase().Style(rvActBtn, btnFit, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
			Label("Expand context").OnClick(rs.CycleContext).
			Children(func() {
				ui.Icon(rvIcExpand).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
				ui.Text(func() string {
					if compact() {
						return strconv.Itoa(rs.ContextLines.Get())
					}
					return fmt.Sprintf("Context %d", rs.ContextLines.Get())
				})
			})
		ui.ButtonBase().Style(rvActBtn, btnFit, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
			Label("Toggle diff layout").OnClick(func() { rs.SplitMode.Set(!rs.SplitMode.Peek()) }).
			Children(func() {
				ui.Icon(rvIcLayout).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
				ui.Text(func() string {
					if rs.SplitMode.Get() {
						return "Split"
					}
					return "Unified"
				})
			})
		if rs.opts.OnStageFile != nil {
			ui.ButtonBase().Style(rvActBtn, btnFit,
				s.Background(func() s.Color {
					if staged.Get() {
						return theme.OkSoft()
					}
					return theme.Fill()
				}),
				s.BorderColor(func() s.Color {
					if staged.Get() {
						return theme.Ok()
					}
					return theme.Line()
				}),
				s.TextColor(func() s.Color {
					if staged.Get() {
						return theme.Ok()
					}
					return theme.Text()
				}),
			).Label("Stage file").OnClick(func() { rs.toggleStageFile(f.Path) }).Children(func() {
				ui.Text(func() string {
					if staged.Get() {
						return "Unstage file"
					}
					return "Stage file"
				})
			})
		}
	})
}

type stageEdit struct {
	file, header string
	unstage      bool
	seq          int
	run          func() error
}

func (rs *ReviewScreen) previewMark(file, header string) review.HunkStage {
	edits := rs.stages.Get()
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		if e.seq == rs.loadSeq && e.file == file && (e.header == "" || e.header == header) {
			if e.unstage {
				return review.InWork
			}
			return review.InIndex
		}
	}
	if rs.Index.Get() != nil {
		if header != "" {
			if mark, ok := rs.StagedHunks.Get()[file+"\x00"+header]; ok {
				return stageMark(mark)
			}
		}
		if mark, ok := rs.StagedFiles.Get()[file]; ok {
			return stageMark(mark)
		}
	}
	return 0
}

func stageMark(staged bool) review.HunkStage {
	if staged {
		return review.InIndex
	}
	return review.InWork
}

func (rs *ReviewScreen) refreshStageIndex() {
	read := rs.opts.OnReadIndex
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	if read == nil || sess == "" {
		return
	}
	rs.indexRevision++
	revision, seq := rs.indexRevision, rs.loadSeq
	go func() {
		idx, err := read(context.Background(), host, sess, win)
		if err != nil || idx == nil {
			return
		}
		rs.post(func() {
			if rs.loadSeq != seq || revision != rs.indexRevision {
				return
			}
			rs.Index.Set(idx)
			rs.StagedFiles.Set(map[string]bool{})
			rs.StagedHunks.Set(map[string]bool{})
		})
	}()
}

func (rs *ReviewScreen) toggleStageFile(file string) {
	rs.enqueueStage(file, "", rs.fileMark(file) == review.InIndex)
}

func (rs *ReviewScreen) toggleStageHunk(file, header string, unstage bool) {
	rs.enqueueStage(file, header, unstage)
}

func (rs *ReviewScreen) enqueueStage(file, header string, unstage bool) {
	o := rs.opts
	if header == "" && o.OnStageFile == nil || header != "" && o.OnStageHunk == nil {
		return
	}
	host, sess, win, lines := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek(), rs.ContextLines.Peek()
	edit := stageEdit{file: file, header: header, unstage: unstage, seq: rs.loadSeq}
	edit.run = func() error {
		if header == "" {
			return o.OnStageFile(host, sess, win, file, unstage)
		}
		return o.OnStageHunk(host, sess, win, file, header, lines, unstage)
	}
	if len(rs.stages.Peek()) == 0 {
		rs.stageErr = nil
	}
	edits := append(rs.stages.Peek(), edit)
	rs.stages.Set(edits)
	if rs.ShipOpen.Peek() && rs.ShipTab.Peek() == "commit" && !rs.ShipBusy.Peek() {
		rs.previewCommit()
	}
	if len(edits) == 1 {
		rs.runStage()
	}
}

func (rs *ReviewScreen) runStage() {
	e := rs.stages.Peek()[0]
	finish := func(err error) {
		remaining := slices.Delete(rs.stages.Peek(), 0, 1)
		rs.stages.Set(remaining)
		if err != nil && rs.opts.Notify != nil {
			rs.opts.Notify(err.Error())
		}
		rs.stageErr = cmp.Or(rs.stageErr, err)
		if rs.loadSeq == e.seq {
			rs.StatusErr.Set(err != nil)
			if err != nil {
				rs.StatusText.Set(err.Error())
			} else {
				target := path.Base(e.file)
				signal, key := rs.StagedFiles, e.file
				if e.header != "" {
					signal, key, target = rs.StagedHunks, key+"\x00"+e.header, "hunk"
				}
				m := maps.Clone(signal.Peek())
				m[key] = !e.unstage
				signal.Set(m)
				if e.header == "" && len(rs.StagedHunks.Peek()) != 0 {
					hunks := maps.Clone(rs.StagedHunks.Peek())
					maps.DeleteFunc(hunks, func(key string, _ bool) bool { return strings.HasPrefix(key, e.file+"\x00") })
					rs.StagedHunks.Set(hunks)
				}
				rs.refreshStageIndex()
				rs.lastStage.file, rs.lastStage.hunk, rs.lastStage.unstage = e.file, e.header, e.unstage
				verb := "Staged "
				if e.unstage {
					verb = "Unstaged "
				}
				rs.StatusText.Set(verb + target + ".")
			}
		}
		if len(remaining) > 0 {
			rs.runStage()
		} else if next := rs.afterStages; next != nil {
			rs.afterStages = nil
			next(rs.stageErr)
		}
	}
	post := rs.opts.Post
	if post == nil && rs.ctx != nil {
		post = rs.ctx.Post
	}
	if post == nil {
		finish(e.run())
		return
	}
	go func() {
		err := e.run()
		post(func() { finish(err) })
	}()
}

// StepHunk moves SelectedRow to the next or previous hunk header in the current file.
func (rs *ReviewScreen) StepHunk(delta int) {
	d := rs.Diff.Peek()
	if d == nil {
		return
	}
	sel := rs.SelectedFile.Peek()
	var f *review.File
	for i := range d.Files {
		if d.Files[i].Path == sel {
			f = &d.Files[i]
			break
		}
	}
	if f == nil || len(f.Hunks) == 0 {
		return
	}
	cur := rs.SelectedRow.Peek()
	idx := -1
	for i := range f.Hunks {
		k := fmt.Sprintf("h:%d", i)
		if cur == k || strings.HasPrefix(cur, fmt.Sprintf("l:%d:", i)) || strings.HasPrefix(cur, fmt.Sprintf("s:%d:", i)) {
			idx = i
			break
		}
	}
	if idx < 0 {
		if delta >= 0 {
			idx = 0
		} else {
			idx = len(f.Hunks) - 1
		}
	} else {
		idx = (idx + delta + len(f.Hunks)) % len(f.Hunks)
	}
	rs.SelectedRow.Set(fmt.Sprintf("h:%d", idx))
}

// UndoLastStage reverses the most recent file or hunk stage/unstage operation.
func (rs *ReviewScreen) UndoLastStage() {
	if rs.lastStage.file == "" {
		rs.StatusErr.Set(false)
		rs.StatusText.Set("Nothing to undo.")
		return
	}
	file, hunk, prevUnstage := rs.lastStage.file, rs.lastStage.hunk, rs.lastStage.unstage
	if hunk != "" {
		rs.toggleStageHunk(file, hunk, !prevUnstage)
		return
	}
	rs.toggleStageFile(file)
}

func (rs *ReviewScreen) diffBody(f review.File) {
	rows := ui.NewMemoFunc(func() []diffRow { return rs.buildRows(&f) }, func(a, b []diffRow) bool { return false })
	ui.List(rows, func(r diffRow) string { return r.key }, func(r diffRow, _ ui.ListRow) {
		switch r.kind {
		case diffRowHunk:
			rs.hunkRow(f.Path, r)
		case diffRowLine:
			rs.codeLineRow(f.Path, r)
		case diffRowSplit:
			rs.splitLineRow(f.Path, r)
		case diffRowNote:
			rs.noteCardRow(r.note)
		case diffRowCompose:
			rs.composeCardRow(r)
		}
	}).EstimatedRowHeight(26).Label("Diff lines").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
}

func (rs *ReviewScreen) hunkRow(filePath string, r diffRow) {
	mark := ui.NewMemo(func() review.HunkStage { return rs.hunkMark(filePath, r.hunkHeader) })
	ui.Row().Style(rvHunkRow, s.Background(theme.Well), s.BorderColor(theme.Line)).Children(func() {
		ui.Icon(rvIcChevDown).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
		ui.Text(r.hunkHeader).Style(s.Font(rs.opts.MonoFont), s.FontSize(12.5), s.TextColor(theme.Text3), s.Grow(1), s.SingleLine(true))
		if rs.opts.OnStageHunk != nil {
			ui.Dynamic(func() {
				m := mark.Get()
				if m == review.InIndex {
					ui.Text("Staged").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Ok), s.MarginEnd(4))
				} else if m == review.InIndex|review.InWork {
					ui.Text("Partly staged").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.AccentText), s.MarginEnd(4))
				}
				if m != review.InIndex {
					ui.ButtonBase().Style(s.Height(26), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2)).
						Label("Stage hunk").OnClick(func() { rs.toggleStageHunk(filePath, r.hunkHeader, false) }).
						Children(func() { ui.Text("Stage hunk") })
				}
				if m&review.InIndex != 0 {
					ui.ButtonBase().Style(s.Height(26), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Ok)).
						Label("Unstage hunk").OnClick(func() { rs.toggleStageHunk(filePath, r.hunkHeader, true) }).
						Children(func() { ui.Text("Unstage hunk") })
				}
			})
		}
	})
}

func (rs *ReviewScreen) codeLineRow(filePath string, r diffRow) {
	ln := r.line
	selected := ui.NewMemo(func() bool { return rs.SelectedRow.Get() == r.key })
	bg := func() s.Color {
		if selected.Get() {
			return theme.SessionCard()
		}
		switch ln.Op {
		case review.OpAdd:
			return theme.OkSoft()
		case review.OpDelete:
			return theme.ErrSoft()
		}
		return s.Transparent
	}
	opChar, opCol := " ", theme.Text3
	switch ln.Op {
	case review.OpAdd:
		opChar, opCol = "+", theme.Ok
	case review.OpDelete:
		opChar, opCol = "-", theme.Err
	}
	oldNum, newNum := "", ""
	if ln.Old > 0 {
		oldNum = strconv.Itoa(ln.Old)
	}
	if ln.New > 0 {
		newNum = strconv.Itoa(ln.New)
	}
	ui.Row().Style(rvCodeRow, s.Background(bg)).
		Focusable().Role(ui.RoleButton).Label(fmt.Sprintf("Line %d", r.lineNum)).
		OnClick(func() {
			rs.SelectedRow.Set(r.key)
			rs.StartNote(filePath, r.side, r.lineNum, ln.Text)
		}).Children(func() {
		ui.Text(oldNum).Style(rvLineNum, s.Font(rs.opts.MonoFont), s.TextColor(theme.Text3))
		ui.Text(newNum).Style(rvLineNum, s.Font(rs.opts.MonoFont), s.TextColor(theme.Text3))
		ui.Text(opChar).Style(rvOpSign, s.Font(rs.opts.MonoFont), s.TextColor(opCol))
		ui.Spans(theme.CodeSpans(ln.Text, r.spans)).Style(rvCodeTxt, s.Font(rs.opts.MonoFont))
		ui.Show(selected.Get, func() {
			ui.Icon(rvIcNote).Style(s.Width(14), s.Height(14), s.TextColor(theme.AccentText), s.NoShrink(true))
		})
	})
}

func (rs *ReviewScreen) splitLineRow(filePath string, r diffRow) {
	ui.Row().Style(rvSplitRow).Children(func() {
		rs.splitCell(filePath, r.key, r.leftLine, r.leftSpans, review.SideOld)
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(theme.Line), s.NoShrink(true))
		rs.splitCell(filePath, r.key, r.rightLine, r.rightSpans, review.SideNew)
	})
}

func (rs *ReviewScreen) splitCell(filePath, rowKey string, ln *review.Line, spans []diffview.Span, side string) {
	if ln == nil {
		ui.Box().Style(rvSplitHalf, s.Background(theme.Well))
		return
	}
	bg := func() s.Color { return s.Transparent }
	opChar, opCol := " ", theme.Text3
	switch ln.Op {
	case review.OpAdd:
		bg = theme.OkSoft
		opChar, opCol = "+", theme.Ok
	case review.OpDelete:
		bg = theme.ErrSoft
		opChar, opCol = "-", theme.Err
	}
	num := ln.New
	if side == review.SideOld {
		num = ln.Old
	}
	numStr := ""
	if num > 0 {
		numStr = strconv.Itoa(num)
	}
	ui.Row().Style(rvSplitHalf, s.Background(bg)).
		Focusable().Role(ui.RoleButton).Label(fmt.Sprintf("%s line %d", side, num)).
		OnClick(func() {
			rs.SelectedRow.Set(rowKey)
			rs.StartNote(filePath, side, num, ln.Text)
		}).Children(func() {
		ui.Text(numStr).Style(rvLineNum, s.Font(rs.opts.MonoFont), s.TextColor(theme.Text3))
		ui.Text(opChar).Style(rvOpSign, s.Font(rs.opts.MonoFont), s.TextColor(opCol))
		ui.Spans(theme.CodeSpans(ln.Text, spans)).Style(rvCodeTxt, s.Font(rs.opts.MonoFont))
	})
}

func (rs *ReviewScreen) noteCardRow(n review.Note) {
	ui.Column().Style(rvInlineCard, s.Background(theme.AskCard), s.BorderColor(theme.Line2)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Icon(rvIcNote).Style(s.Width(14), s.Height(14), s.TextColor(theme.AccentText))
			ui.Text("You").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			ui.Text(fmt.Sprintf("Line %d", n.Line)).Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.FontFeatures("tnum"))
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(s.Height(22), s.Padding(0, 8), s.Radius(6), s.Background(theme.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("Draft").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
			})
		})
		ui.Text(n.Text).Style(s.FontSize(13.5), s.LineHeight(1.45), s.TextColor(theme.Text))
	})
}

func (rs *ReviewScreen) composeCardRow(r diffRow) {
	ui.Column().Style(rvInlineCard, s.Background(theme.AskCard), s.BorderColor(theme.Accent)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(rvIcNote).Style(s.Width(14), s.Height(14), s.TextColor(theme.AccentText))
			ui.Text("Add note").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			ui.Text(fmt.Sprintf("Line %d", r.lineNum)).Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.FontFeatures("tnum"))
		})
		in := ui.TextInputBase(rs.draftText).Placeholder("Write a note for the agent…").OnSubmit(rs.CommitDraft)
		in.Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Radius(8), s.BorderWidth(1),
			s.Background(theme.Well), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)), s.FontSize(13.5), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).
			Label("Review note text").AutoFocus().FocusRing(false)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			ui.ButtonBase().Style(rvActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
				Label("Cancel note").OnClick(func() { rs.composing.Set(nil) }).
				Children(func() { ui.Text("Cancel") })
			ui.ButtonBase().Style(rvActBtn, s.Background(theme.Accent), s.BorderColor(s.Transparent), s.TextColor(theme.AccentInk)).
				Label("Save note").OnClick(rs.CommitDraft).
				Children(func() { ui.Text("Save note") })
		})
	})
}

func (rs *ReviewScreen) detailFooter() {
	ui.Row().Style(rvDetailFoot, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
		ui.Show(func() bool { return rs.AgentName.Get() != "" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(22), s.Height(22), s.Radius(6), s.Background(theme.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(rvIcSparkle).Style(s.Width(13), s.Height(13), s.TextColor(theme.AccentText))
				})
				ui.Text(rs.AgentName).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text))
			})
		})
		ui.Show(func() bool { return rs.AgentStatus.Get() != "" }, func() {
			ui.Box().Style(s.Width(1), s.Height(14), s.Background(theme.Line2))
			ui.DynamicOn(rs.AgentStatus.Get, func(status string) {
				ic, iconCol, textCol, weight := rvIcCheck, theme.Ok, theme.Text2, s.Regular
				switch strings.ToLower(strings.TrimSpace(status)) {
				case "needs you", "waiting":
					ic, iconCol, textCol, weight = rvIcQuestion, theme.Need, theme.Need, s.Medium
				case "failed", "error", "errored":
					ic, iconCol, textCol, weight = rvIcAlert, theme.Err, theme.Err, s.Medium
				case "working", "running":
					ic, iconCol, textCol, weight = rvIcWorking, theme.AccentText, theme.AccentText, s.Medium
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(ic).Style(s.Width(14), s.Height(14), s.TextColor(iconCol))
					ui.Text(status).Style(s.FontSize(13), s.FontWeight(weight), s.TextColor(textCol))
				})
			})
		})
		ui.Show(func() bool { return rs.StatusText.Get() != "" }, func() {
			ui.Text(rs.StatusText).Style(s.FontSize(12.5), s.MarginStart(8), s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color {
				if rs.StatusErr.Get() {
					return theme.Err()
				}
				return theme.Ok()
			}))
		})
		ui.Box().Style(s.Grow(1))
		ui.ButtonBase().Style(rvSendBtn, s.Background(theme.Accent), s.TextColor(theme.AccentInk),
			s.Hover(s.Opacity(0.92)), s.Pressed(s.Opacity(0.85))).
			Label("Send note").OnClick(rs.SendNotes).Children(func() {
			ui.Icon(rvIcNote).Style(s.Width(15), s.Height(15), s.TextColor(theme.AccentInk))
			ui.Text(func() string {
				n := len(rs.Notes.Get())
				if n > 1 {
					return fmt.Sprintf("Send %d notes", n)
				}
				return "Send note"
			})
		})
	})
}
