package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"tuios.dev/shot/mosaic"
)

const overlayKindQuickLook = "quicklook"

const (
	quickLookMarkdownMax = 256 << 10
	quickLookMaxPx       = 1600
	quickLookMaxW        = 110
	quickLookMaxH        = 48
	quickLookPicW        = 180
	quickLookPicH        = 60
	quickLookSmallW      = 60
	quickLookSmallH      = 20
	quickLookTimeout     = 25 * time.Second
	quickLookWheelStep   = 3
	quickLookPromptMax   = 256
)

type quickLookTarget struct {
	result *resultTarget
	host   string
	path   string
	name   string
	dir    bool
	up     bool
	source bool
	refuse string
}

type quickLookResult struct {
	target           quickLookTarget
	kind             string
	size             int64
	mime             string
	note             string
	lines            []string
	spans            [][]diffview.Span
	more             bool
	older            bool
	stopped          bool
	startOff, endOff int64
	parts            []quickLookPart
	firstLine        int
	cutLong          bool
	md               string
	img              *composer.Image
	width, height    int
	baseW, baseH     int
	pages            int
	durationMs       int64
	page             int
	atMs             int64
	table            *quickLookTable
	archive          []quickLookArchiveRow
	archiveItems     int
	unpacked         int64
	formatted        bool
	facts            string
	folder           fileListing
	capped           bool
	previewers       []string
	mtime            int64
}

type quickLookMsg struct{ res *quickLookResult }

type quickLookState struct {
	open                          bool
	target                        quickLookTarget
	fetching                      bool
	res                           *quickLookResult
	scroll                        int
	jump                          quickLookMove
	inside                        bool
	full                          bool
	seek                          session.PreviewSeek
	resume                        int64
	prompt                        quickLookPromptKind
	input                         textedit.Line
	query                         string
	status                        string
	statusLine                    bool
	wrap                          bool
	wrapSet                       bool
	rowSpans                      []diffview.Span
	copy                          *quickLookCopy
	textX, textY, textW, bodyRows int
	cur                           quickLookCursor
	drawn                         []quickLookDrawnRow
	mouse                         CopyMouseGesture
	held                          bool
	mdImgs                        map[string]*ckThreadImage
	mdImgsFor                     *quickLookResult
	mdNeed                        bool
	mdGen                         int
	mdPics                        []previewPlacement
	mdFrom                        int
	mdHeadAt, mdHeadLevel         []int
	ruler                         quickLookRuler
	rulerDrag                     bool
	rulerGrab                     int
	atOff                         int64
	hostOlder                     map[string]bool
	hostAsked                     map[string]bool
	borrowed                      bool
	free                          bool
	wantLine                      int
	files                         bool
	box                           overlay.Rect
	pic                           quickLookPic
	shown                         quickLookShown
	zoom                          quickLookZoom
	pageWant                      int
	pageHeld                      []*quickLookResult
	pageOut                       int
	pageCancel                    context.CancelFunc
	pageSlow                      bool
	pageBar                       quickLookBarBox
	barDrag                       bool
	view                          string
	viewScroll                    int
	details                       *quickLookDetails
	detailsOut                    bool
	column                        int
	filmWant                      int64
	filmOut                       int64
	stripOn                       bool
	strip                         [quickLookStripFrames]*composer.Image
	stripFailed                   [quickLookStripFrames]bool
	stripPics                     []quickLookPic
	mdOpen                        bool
	mdLines                       []ckLine
	mdKey                         quickLookMDKey
	look                          ckLook
	dv                            *diffview.Theme
	lookKey                       ckLookKey
	framed                        quickLookFrame
	walked                        bool
	walkFrom                      quickLookTarget
	rejoin                        bool
	dirSel                        int
	dirWant                       string
	dirTop                        int
	dirRows                       int
	dirCols                       bool
	dirStats                      map[string]quickLookStat
	dirStatsFor                   *quickLookResult
	dirStatsGen                   int
	dirExpires                    time.Time
	dirStatOut                    bool
	dirStatFailed                 bool
	run                           *quickLookRun
	runKept                       []*quickLookRun
	runOut                        bool
	runGen                        int
	runCancel                     context.CancelFunc
	runProbed                     bool
	play                          *quickLookPlay
	playGen                       int
	playBtn                       quickLookBarBox
	caret                         quickLookCaret
}

type quickLookFrame struct {
	mdGen                                              int
	mdOpen                                             bool
	dirSel, dirStats                                   int
	run                                                *quickLookRun
	ok                                                 bool
	look                                               ckLookKey
	gitDraw                                            uint64
	res                                                *quickLookResult
	target                                             quickLookTarget
	scroll                                             int
	cur                                                quickLookCursor
	inside                                             bool
	prompt                                             quickLookPromptKind
	input                                              string
	inputAt                                            int
	query                                              string
	status                                             string
	wrap                                               bool
	view                                               string
	viewScroll, column                                 int
	details                                            *quickLookDetails
	innerW, bodyH                                      int
	files                                              bool
	key                                                string
	seekKey                                            string
	insideKey                                          string
	canvas, fgMute, frame, accent, accentBright, fgDim color.Color
	border                                             lipgloss.Border
	content                                            string
	geo                                                overlay.Geometry
}

type quickLookPic struct {
	ok         bool
	key        previewKey
	x, y       int
	cols, rows int
	crop       image.Rectangle
	inX, inY   int
}

type quickLookMDKey struct {
	gen   int
	open  bool
	res   *quickLookResult
	width int
	rows  int
	look  ckLookKey
}

// QuickLookOpen reports whether the preview is up.
func (m *OS) QuickLookOpen() bool { return m.quickLook.open }

// SidebarQuickLook opens the preview of the row under the files cursor, or
// closes it when it is up.
func (m *OS) SidebarQuickLook() tea.Cmd {
	if f := m.menuFile; f.Active() && f.Name != "" && !f.Up {
		return m.quickLookMenu(f)
	}
	if m.quickLook.open {
		m.CloseQuickLook()
		return nil
	}
	if !m.SidebarFocused || m.SidebarFocusOnSecondary() || !m.filesOn() {
		return nil
	}
	t, ok := m.quickLookCursorTarget()
	if !ok {
		m.ShowNotification("Put the cursor on a file first.", "info", m.Settings.NotificationDuration)
		return nil
	}
	m.quickLook.open = true
	m.retrySketch()
	return m.quickLookShow(t)
}

func (m *OS) quickLookMenu(f fileMenuTarget) tea.Cmd {
	if !m.filesOn() {
		return nil
	}
	t := quickLookTarget{path: filepath.Join(f.Dir, f.Name), name: f.Name, dir: f.IsDir}
	m.quickLookPlace(&t)
	row := -1
	for i, r := range m.SidebarNav {
		if got, ok := m.quickLookRowTarget(r); ok && got == t {
			row = i
			break
		}
	}
	if row < 0 {
		m.ShowNotification("The file is not in the list now.", "info", m.Settings.NotificationDuration)
		return nil
	}
	ql := &m.quickLook
	if !m.SidebarFocused {
		ql.borrowed = true
	}
	if !m.SidebarFocused || m.SidebarFocusOnSecondary() {
		m.EnterSidebarFocus()
		m.sidebarFollowSession = ""
	}
	m.sidebarSetCursor(row)
	ql.open = true
	m.retrySketch()
	return m.quickLookShow(t)
}

func (m *OS) quickLookPlace(t *quickLookTarget) {
	switch {
	case m.filesView.Host != "" && m.AttachedHost != "":
		t.refuse = "tuios cannot show a file on a host that you reach through another host."
	case m.filesView.Host != "":
		t.host = m.filesView.Host
	case m.AttachedHost != "":
		t.host = m.AttachedHost
	}
	if m.learnFiles() {
		t.refuse = "Quick look is not in this demo."
	}
}

// CloseQuickLook closes the preview for a key or a click. When Preview took the
// keyboard for the rail, the rail gives it back here, the way it does when esc
// leaves it, so the pane the person was typing in has the keys again.
func (m *OS) CloseQuickLook() {
	borrowed := m.quickLook.borrowed
	m.dropQuickLook()
	if borrowed {
		m.ExitSidebarFocus()
	}
}

func (m *OS) dropQuickLook() {
	ql := &m.quickLook
	ql.open = false
	ql.copy = nil
	ql.mouse, ql.held, ql.textW = CopyMouseGesture{}, false, 0
	ql.mdImgs, ql.mdImgsFor, ql.mdNeed = nil, nil, false
	ql.mdPics = ql.mdPics[:0]
	ql.target = quickLookTarget{}
	ql.borrowed = false
	ql.free, ql.wantLine = false, 0
	ql.files = false
	ql.res = nil
	ql.scroll = 0
	ql.jump = quickLookNoMove
	ql.inside = false
	ql.full = false
	ql.prompt, ql.query, ql.status = quickLookNoPrompt, "", ""
	ql.input.Set("")
	ql.wrapSet = false
	ql.box = overlay.Rect{}
	ql.pic = quickLookPic{}
	ql.shown = quickLookShown{}
	ql.quickLookZoomReset()
	ql.mdLines = nil
	ql.framed = quickLookFrame{}
	m.quickLookDropPages()
	ql.view, ql.viewScroll, ql.details, ql.column, ql.mdOpen = "", 0, nil, 0, false
	ql.walked, ql.rejoin, ql.dirSel, ql.dirWant, ql.walkFrom = false, false, 0, "", quickLookTarget{}
	ql.dirStats, ql.dirStatsFor, ql.dirStatFailed = nil, nil, false
	ql.quickLookRunEnd()
	ql.run, ql.runKept, ql.runProbed = nil, nil, false
}

// QuickLookSync keeps the preview on the row under the cursor. The input
// path calls it after every key and click, and the loop after a resize. It
// is one comparison while the preview is closed.
func (m *OS) QuickLookSync() tea.Cmd {
	ql := &m.quickLook
	if key := ql.target.result; key != nil && !m.resultCurrent(key) {
		m.dropQuickLook()
	}
	if ql.files || !ql.open && m.explorer.open && m.explorer.look {
		return m.quickLookFilesSync()
	}
	if !ql.open || ql.free {
		return nil
	}
	if !m.SidebarFocused || m.SidebarFocusOnSecondary() || !m.filesOn() {
		m.dropQuickLook()
		return nil
	}
	t, ok := m.quickLookCursorTarget()
	if ql.walked {
		if !ok || t == ql.walkFrom {
			return nil
		}
		ql.walked, ql.rejoin, ql.inside, ql.dirWant = false, false, false, ""
	}
	if !ok {
		m.dropQuickLook()
		return nil
	}
	if t != ql.target {
		return m.quickLookShow(t)
	}
	return nil
}

func (m *OS) quickLookCursorTarget() (quickLookTarget, bool) {
	if m.quickLook.files {
		return m.filesLookTarget()
	}
	row, ok := m.sidebarCursorRow()
	if !ok {
		return quickLookTarget{}, false
	}
	return m.quickLookRowTarget(row)
}

func (m *OS) quickLookRowTarget(row sidebarNavRow) (quickLookTarget, bool) {
	switch row.Kind {
	case sidebarRowFileUp:
		return quickLookTarget{up: true, name: ".."}, true
	case sidebarRowFileEntry:
	default:
		return quickLookTarget{}, false
	}
	var dir string
	var e fileEntry
	var ok bool
	if m.filesTreeOn() {
		dir, e, ok = m.fileTreeEntry(row.WindowID)
	} else if i := row.WindowIndex; i >= 0 && i < len(m.filesView.Entries) {
		dir, e, ok = m.filesView.Dir, m.filesView.Entries[i], true
	}
	if !ok {
		return quickLookTarget{}, false
	}
	t := quickLookTarget{path: filepath.Join(dir, e.Name), name: e.Name, dir: e.Dir}
	m.quickLookPlace(&t)
	return t, true
}

func (m *OS) quickLookShow(t quickLookTarget) tea.Cmd {
	if t.result != nil {
		return nil
	}
	ql := &m.quickLook
	if ql.target != t {
		m.QuickLookCopyEnd()
		m.quickLookDropPages()
		ql.quickLookZoomReset()
		ql.view, ql.viewScroll, ql.details, ql.column, ql.mdOpen = "", 0, nil, 0, false
		if _, f := m.filesGitFileOf(t); f != nil {
			ql.view = quickLookViewChanges
		}
		ql.dirSel = 0
		ql.quickLookRunEnd()
		ql.run, ql.runProbed = nil, false
		ql.res = nil
	}
	ql.target = t
	ql.scroll = 0
	ql.cursorTo(0, 0)
	ql.jump = quickLookNoMove
	if !ql.walked && !ql.free {
		ql.inside = false
	}
	ql.prompt, ql.query, ql.status = quickLookNoPrompt, "", ""
	ql.input.Set("")
	if !ql.wrapSet {
		ql.wrap = quickLookWrapsByDefault(t.name)
	}
	if t.up || t.refuse != "" {
		return nil
	}
	if ql.res != nil && ql.res.target == t {
		return nil
	}
	if ql.fetching {
		return nil
	}
	ql.fetching = true
	return m.quickLookFetch(t)
}

func (m *OS) quickLookFetch(t quickLookTarget) tea.Cmd {
	var call func(host, verb string, params map[string]any) (json.RawMessage, error)
	if t.host != "" {
		call = m.verbOnHostCaller()
	}
	if t.dir {
		client, attached, origin := m.DaemonClient, m.AttachedHost, m.filesView.Origin
		files := m.quickLook.files
		if files {
			origin = ""
		}
		here := m.quickLookHere(t)
		return func() tea.Msg {
			var l fileListing
			if files && t.host != "" {
				l, _, _, _ = readListingDetails(call, t.host, t.path)
			} else {
				l = readListing(client, attached, origin, t.path, true, 0, false)
			}
			res := &quickLookResult{target: t, kind: "dir", folder: l}
			if l.Err != "" {
				res.kind, res.note = "error", l.Err
			}
			if here {
				for _, p := range session.PreviewersFor(t.path, true, nil) {
					res.previewers = append(res.previewers, p.Name)
				}
			}
			return quickLookMsg{res: res}
		}
	}
	ascii := chromekit.UseASCII()
	ext := strings.ToLower(filepath.Ext(t.name))
	if isPDF, isFilm := ext == ".pdf", session.PreviewIsFilm(t.name); isPDF || isFilm || quickLookClipExt(ext) || ext == ".json" {
		noPicture := m.replyPreviewer().Mode() == composer.PreviewText
		want := session.PreviewWant{MaxPx: m.quickLookPagePx(), Words: isPDF && noPicture, NoFrame: isFilm && noPicture}
		if isPDF || quickLookClipExt(ext) {
			want.Page = 1
		}
		want.Format = ext == ".json" && !t.source
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), quickLookTimeout)
			defer cancel()
			raw, err := quickLookWantReply(ctx, call, t, want)
			return quickLookMsg{res: quickLookDecode(t, raw, err, ascii)}
		}
	}
	return func() tea.Msg {
		var raw json.RawMessage
		var err error
		if t.host == "" {
			ctx, cancel := context.WithTimeout(context.Background(), quickLookTimeout)
			out, perr := session.PreviewLocalFile(ctx, t.path, quickLookMaxPx)
			cancel()
			if perr == nil {
				raw, err = jsonx.Marshal(out)
			} else {
				err = perr
			}
		} else {
			raw, err = call(t.host, "file-preview", map[string]any{"path": t.path, "max_px": quickLookMaxPx})
		}
		return quickLookMsg{res: quickLookDecode(t, raw, err, ascii)}
	}
}

type quickLookReply struct {
	Kind       string                        `json:"kind"`
	Size       int64                         `json:"size"`
	Mime       string                        `json:"mime"`
	Note       string                        `json:"note"`
	Text       string                        `json:"text"`
	Truncated  bool                          `json:"truncated"`
	Image      string                        `json:"image"`
	Width      int                           `json:"width"`
	Height     int                           `json:"height"`
	Pages      int                           `json:"pages"`
	DurationMs int64                         `json:"duration_ms"`
	Page       int                           `json:"page"`
	Words      *string                       `json:"words"`
	NoTool     string                        `json:"no_tool"`
	Formatted  bool                          `json:"formatted"`
	Entries    []session.PreviewArchiveEntry `json:"entries"`
	Capped     bool                          `json:"capped"`
	Head       string                        `json:"head"`
	AtMs       *int64                        `json:"at_ms"`
	VideoCodec string                        `json:"video_codec"`
	AudioCodec string                        `json:"audio_codec"`
	FPS        float64                       `json:"fps"`
	Previewers []string                      `json:"previewers"`
	MTime      int64                         `json:"mtime"`
}

func quickLookDecode(t quickLookTarget, raw json.RawMessage, err error, ascii bool) *quickLookResult {
	res := &quickLookResult{target: t}
	if err != nil {
		res.kind, res.note = "error", quickLookErrorText(t, err)
		return res
	}
	var r quickLookReply
	if jsonx.Unmarshal(raw, &r) != nil {
		res.kind, res.note = "error", "The answer could not be read."
		return res
	}
	res.size, res.mime, res.note = r.Size, r.Mime, r.Note
	res.previewers, res.mtime = r.Previewers, r.MTime
	res.width, res.height, res.pages, res.durationMs = r.Width, r.Height, r.Pages, r.DurationMs
	res.page = max(r.Page, 1)
	if r.Kind == "video" {
		res.facts = quickLookFilmFacts(&r)
		if r.AtMs != nil {
			res.atMs = *r.AtMs
		} else {
			res.atMs, res.older = r.DurationMs/20, r.Image != ""
		}
	}
	switch r.Kind {
	case "text", "svg":
		if !t.source && isMarkdownName(t.name) {
			res.kind = "markdown"
			res.md, res.more = r.Text, r.Truncated
			if len(res.md) > quickLookMarkdownMax {
				cut := strings.LastIndexByte(res.md[:quickLookMarkdownMax], '\n')
				res.md, res.more = res.md[:max(cut, 0)], true
			}
			return res
		}
		res.kind = "text"
		res.formatted = r.Formatted
		text := r.Text
		if r.Truncated {
			if i := strings.LastIndexByte(text, '\n'); i >= 0 {
				text = text[:i+1]
			}
		}
		res.lines, res.spans, res.cutLong = quickLookLines(t.path, text, ascii)
		res.more = r.Truncated
		if comma, ok := quickLookIsCSV(t.name); ok && !t.source {
			if res.table = quickLookParseTable(text, comma, r.Truncated, ascii); res.table != nil {
				res.kind = "table"
				return res
			}
		}
		res.endOff = int64(len(text))
		res.firstLine = 1
		res.parts = []quickLookPart{{lines: len(res.lines), bytes: res.endOff}}
	case "image", "pdf", "video":
		res.kind = r.Kind
		if r.Image != "" {
			if data, derr := base64.StdEncoding.DecodeString(r.Image); derr == nil {
				if img, ierr := composer.NewImage(data); ierr == nil && img.Width > 0 && img.Height > 0 {
					img.Name = t.name
					res.img = img
				}
			}
		}
		if r.Words != nil {
			if words := strings.Trim(*r.Words, " \f\r\n"); words != "" {
				res.lines, _, _ = quickLookLines("", words, ascii)
			} else {
				res.note = "This page has no words."
			}
		}
		if r.NoTool != "" {
			res.note = "This machine has no " + r.NoTool + "."
		}
		if res.img == nil && res.note == "" && res.lines == nil {
			res.note = "tuios cannot draw this picture."
		}
		quickLookSetBase(res)
	case "dir":
		res.kind, res.note = "binary", "This is a folder."
	case "archive":
		res.kind = "archive"
		res.archive, res.unpacked = quickLookArchiveRows(r.Entries, ascii)
		res.archiveItems, res.capped = len(r.Entries), r.Capped
	default:
		res.kind = "binary"
		if res.note == "" && r.Head != "" {
			quickLookDecodeHead(res, r.Head)
		}
	}
	return res
}

func quickLookErrorText(t quickLookTarget, err error) string {
	if ve, ok := errors.AsType[*session.VerbCallError](err); ok && ve.Message != "" {
		return ve.Message
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "The file is not there now."
	case errors.Is(err, fs.ErrPermission):
		return "tuios has no permission to read the file."
	case t.host != "":
		return "tuios could not reach " + t.host + "."
	}
	return "tuios could not read the file."
}

func isMarkdownName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd":
		return true
	}
	return false
}

func (m *OS) applyQuickLook(msg quickLookMsg) tea.Cmd {
	ql := &m.quickLook
	if msg.res != nil && msg.res.target.result != nil {
		key := msg.res.target.result
		if ql.target.result != key {
			return nil
		}
		if !m.resultCurrent(key) {
			m.dropQuickLook()
			return nil
		}
		ql.target = msg.res.target
	}
	ql.fetching = false
	if !ql.open || msg.res == nil {
		return nil
	}
	if msg.res.target == ql.target {
		ql.res = msg.res
		if ql.target.source && quickLookText(msg.res) {
			ql.quickLookSetView(quickLookViewMain)
		} else if ql.view == "" && len(msg.res.previewers) > 0 {
			ql.quickLookSetView(quickLookViewRun + msg.res.previewers[0])
		}
		if quickLookPaged(msg.res) || msg.res.kind == "pdf" {
			ql.pageWant = msg.res.page
			ql.quickLookHoldPage(msg.res)
		}
		ql.filmWant = msg.res.atMs
		if msg.res.kind == "dir" {
			_, bodyH := m.quickLookSize()
			ql.quickLookDirPick(msg.res, bodyH-1)
		}
		if n := ql.wantLine; n > 0 {
			ql.wantLine = 0
			m.quickLookGoToLine(int64(n))
		}
		return nil
	}
	return m.quickLookShow(ql.target)
}

func (m *OS) quickLookSize() (innerW, bodyH int) {
	rw, rh := m.GetRenderWidth(), m.GetRenderHeight()
	cw := m.ViewContentWidth()
	if cw <= 0 {
		cw = rw
	}
	clear := m.modalRoomWidth()
	if clear <= 0 {
		clear = rw
	}
	r := m.viewReserve()
	usable := max(rh-r.Top-r.Bottom, 1)
	ql := &m.quickLook
	if b := m.explorer.lookBox; ql.files && !ql.full && b.w > 0 {
		return max(b.w, overlay.MinDialogWidth), max(b.h-filesLookHeader, 1)
	}
	switch {
	case ql.full:
		innerW = min(max(cw-4, 24), clear-4, rw-2)
		bodyH = min(max(usable-4, 3), max(rh-2, 1))
	case rw < quickLookSmallW || rh < quickLookSmallH:
		innerW = max(rw-2, 1)
		bodyH = max(rh-2, 1)
	default:
		capW, capH := quickLookMaxW, quickLookMaxH
		if session.PreviewShowsPicture(ql.target.name) {
			capW, capH = quickLookPicW, quickLookPicH
		}
		innerW = min(max(cw*4/5, 24), capW, clear-4, rw-2)
		bodyH = min(max(usable*4/5-2, 3), capH, max(rh-2, 1))
	}
	return max(innerW, overlay.MinDialogWidth), bodyH
}

func (m *OS) quickLookPicBox(img *composer.Image, innerW, bodyH int) (x, y, cols, rows int) {
	cw, ch := m.quickLookCell()
	availW, availH := m.quickLookPicArea(innerW, bodyH)
	cols, rows = ckFitBox(img, availW, availH, float64(ch)/float64(cw), 1)
	if m.replyPreviewer().Mode() == composer.PreviewPixels && cols*cw > img.Width {
		f := float64(img.Width) / float64(cols*cw)
		cols, rows = max(int(float64(cols)*f+0.5), 1), max(int(float64(rows)*f+0.5), 1)
	}
	return 1 + (availW-cols)/2, 1 + (availH-rows)/2, cols, rows
}

func (m *OS) quickLookPicArea(innerW, bodyH int) (availW, availH int) {
	availW, availH = max(innerW-2, 1), max(bodyH-1, 1)
	if quickLookHasBar(m.quickLook.res) {
		availH = max(availH-1, 1)
	}
	if m.quickLookStripShows(bodyH) {
		_, rows := m.quickLookStripBox(innerW)
		availH = max(availH-rows-2, 1)
	}
	return availW, availH
}

func (m *OS) previewResizing() bool {
	return m.viewportResizing && time.Since(m.viewportResizeAt) <= resizeDeferralTimeout
}

func (m *OS) quickLookPicture() tea.Cmd {
	ql := &m.quickLook
	if !ql.open {
		return nil
	}
	r := ql.res
	if pr := ql.quickLookRunPictureRes(); pr != nil {
		r = pr
	} else if ql.quickLookOffMain() {
		return nil
	}
	if r != nil && r.kind == "markdown" && !m.previewResizing() {
		return m.quickLookMDImagesCmd()
	}
	if r == nil || r.img == nil || r.target != ql.target || m.previewResizing() {
		return nil
	}
	if m.replyPreviewer().Mode() == composer.PreviewText {
		return nil
	}
	innerW, bodyH := m.quickLookSize()
	_, _, cols, rows := m.quickLookPicBox(m.quickLookBoxImage(r.img), innerW, bodyH)
	cmd := batchCmds(m.quickLookPrepare(r.img, cols, rows), m.quickLookPlayPrepare(cols, rows))
	if p := m.replyPreviewer(); p.Mode() == composer.PreviewPixels {
		cmd = batchCmds(cmd, m.quickLookZoomPrepare(innerW, bodyH))
	}
	if m.quickLookStripShows(bodyH) {
		cols, rows = m.quickLookStripBox(innerW)
		for _, img := range ql.strip {
			if img != nil {
				cmd = batchCmds(cmd, m.quickLookPrepare(img, cols, rows))
			}
		}
	}
	return cmd
}

func (m *OS) quickLookPrepare(img *composer.Image, cols, rows int) tea.Cmd {
	p := m.replyPreviewer()
	k := m.quickLookPixelsKey(img, cols, rows)
	if p.Mode() == composer.PreviewCells {
		k = quickLookCellsKey(p, img, cols, rows)
	}
	return m.prepareKey(img, k, m.overlayUI().Canvas)
}

func (m *OS) prepareKey(img *composer.Image, k previewKey, ground color.Color) tea.Cmd {
	p := m.replyPreviewer()
	p.mu.Lock()
	if p.asked[k] {
		p.mu.Unlock()
		return nil
	}
	p.asked[k] = true
	p.mu.Unlock()
	cw, ch := m.quickLookCell()
	return func() tea.Msg {
		return replyPreviewMsg{pics: map[previewKey]*previewPicture{k: preparePicture(img, k, cw, ch, ground)}}
	}
}

// QuickLookMouseClick handles a press while the preview is up. A press on
// the panel stops there. A press anywhere else closes the preview and goes
// on to what it was aimed at, so a click on a rail row still acts on it.
func (m *OS) QuickLookMouseClick(x, y int) bool {
	ql := &m.quickLook
	if !ql.open {
		return false
	}
	if ql.box.Contains(x, y) {
		ql.held = true
		if m.quickLookPanPress(x, y) {
			return true
		}
		if q := ql.copy; q != nil && q.cm.Implicit && !m.QuickLookCopyOnText(x, y) {
			m.QuickLookCopyEnd()
		}
		if cmd, ok := m.quickLookFolderClick(x, y); ok {
			m.queueSidebarCmd(cmd)
			return true
		}
		if m.quickLookPlayClick(x, y) {
			return true
		}
		if !m.quickLookRulerClick(x, y) {
			m.quickLookBarClick(x, y)
			m.quickLookBlockClick(x, y)
		}
		return true
	}
	if ql.files {
		return false
	}
	m.CloseQuickLook()
	return false
}

// QuickLookWheel scrolls the preview's text when the wheel turns over it.
func (m *OS) QuickLookWheel(x, y int, up bool) bool {
	ql := &m.quickLook
	if !ql.open || !ql.box.Contains(x, y) {
		return false
	}
	if m.quickLookCopyWheel(quickLookWheelStep * wheelDelta(up)) {
		return true
	}
	if m.quickLookZoomWheel(x, y, up) {
		return true
	}
	if up {
		m.QuickLookScroll(-quickLookWheelStep)
	} else {
		m.QuickLookScroll(quickLookWheelStep)
	}
	return true
}

func (m *OS) quickLookPlacement() (previewPlacement, bool) {
	pic := m.quickLook.pic
	if !m.quickLook.open || !pic.ok || pic.key.mode != composer.PreviewPixels ||
		m.quickLookCovered() || m.ContextMenu != nil {
		return previewPlacement{}, false
	}
	return previewPlacement{key: pic.key, x: pic.x, y: pic.y, cols: pic.cols, rows: pic.rows, crop: pic.crop}, true
}

func (m *OS) quickLookMDPlacements(want []previewPlacement) []previewPlacement {
	ql := &m.quickLook
	if !ql.open || len(ql.mdPics) == 0 || m.quickLookCovered() || m.ContextMenu != nil {
		return want
	}
	for _, pl := range ql.mdPics {
		pl.x += ql.box.X0 + 1
		pl.y += ql.box.Y0 + 1
		want = append(want, pl)
	}
	return want
}

func (m *OS) quickLookStripPlacements(want []previewPlacement) []previewPlacement {
	if _, ok := m.quickLookPlacement(); !ok {
		return want
	}
	for _, pic := range m.quickLook.stripPics {
		if pic.key.mode == composer.PreviewPixels {
			want = append(want, previewPlacement{key: pic.key, x: pic.x, y: pic.y, cols: pic.cols, rows: pic.rows})
		}
	}
	return want
}

func (m *OS) quickLookLook(pal *chromekit.Palette) (ckLook, *diffview.Theme) {
	ql := &m.quickLook
	key := ckLookKey{theme: theme.Generation(), depth: pal.Depth, ascii: chromekit.UseASCII(), plain: m.Settings.NoNerdFont,
		canvas: pal.Canvas, panel: pal.Panel, fg: pal.Fg, accent: pal.Accent, glyphs: theme.Glyphs()}
	if ql.dv == nil || ql.lookKey != key {
		ql.look = m.buildCockpitLook(*pal)
		ql.dv = diffTheme(pal, pal.Canvas)
		ql.lookKey = key
	}
	return ql.look, ql.dv
}

func (m *OS) renderQuickLook() (string, int, int) {
	ql := &m.quickLook
	if !ql.dirExpires.IsZero() && !time.Now().Before(ql.dirExpires) {
		ql.framed.ok = false
	}
	pal := m.overlayUI()
	innerW, bodyH := m.quickLookSize()
	l, dv := m.quickLookLook(pal)
	key := "space"
	if keys := m.KeybindRegistry.Keys(config.TableSidebarFiles, "file_quick_look"); len(keys) > 0 {
		key = keys[0]
	}
	var seekKey, insideKey string
	if keys := m.KeybindRegistry.Keys(config.TableQuickLook, "seek_down"); len(keys) > 0 {
		seekKey = keys[0]
	}
	if keys := m.KeybindRegistry.Keys(config.TableQuickLook, "go_inside"); len(keys) > 0 {
		insideKey = keys[0]
	}
	f := quickLookFrame{mdGen: ql.mdGen, mdOpen: ql.mdOpen, dirSel: ql.dirSel, dirStats: ql.dirStatsGen, run: ql.run, view: ql.view, viewScroll: ql.viewScroll, column: ql.column, details: ql.details, ok: true, look: ql.lookKey, res: ql.res, target: ql.target, scroll: ql.scroll, cur: ql.cur, inside: ql.inside,
		prompt: ql.prompt, input: ql.input.String(), inputAt: ql.inputAt(), query: ql.query, status: ql.status, wrap: ql.wrap,
		innerW: innerW, bodyH: bodyH, files: ql.files, key: key, seekKey: seekKey, insideKey: insideKey, border: lipgloss.Border(m.Settings.OverlayBorder()),
		canvas: pal.Canvas, fgMute: pal.FgMute, frame: pal.Frame, accent: pal.Accent,
		accentBright: pal.AccentBright, fgDim: pal.FgDim, gitDraw: m.filesGit.draw}
	var content string
	var geo overlay.Geometry
	var pic quickLookPic
	if k := &ql.framed; ql.copy == nil && k.ok && k.look == f.look && k.res == f.res && k.target == f.target && k.scroll == f.scroll && k.cur == f.cur && k.inside == f.inside &&
		k.prompt == f.prompt && k.input == f.input && k.inputAt == f.inputAt && k.query == f.query && k.status == f.status && k.wrap == f.wrap && k.view == f.view && k.mdOpen == f.mdOpen && k.mdGen == f.mdGen && k.dirSel == f.dirSel && k.dirStats == f.dirStats && k.run == f.run && k.viewScroll == f.viewScroll && k.column == f.column && k.details == f.details &&
		k.innerW == f.innerW && k.bodyH == f.bodyH && k.files == f.files && k.key == f.key && k.seekKey == f.seekKey && k.insideKey == f.insideKey && k.border == f.border &&
		k.canvas == f.canvas && k.fgMute == f.fgMute && k.frame == f.frame && k.accent == f.accent &&
		k.accentBright == f.accentBright && k.fgDim == f.fgDim && k.gitDraw == f.gitDraw {
		content, geo = k.content, k.geo
	} else {
		ql.stripPics = ql.stripPics[:0]
		c := (*ckCanvas)(nil).reset(innerW, bodyH, ckColor(pal.Canvas))
		ql.dirExpires = time.Time{}
		pic = m.drawQuickLook(c, l, dv, innerW, bodyH)
		title := printableTitle(ql.target.name)
		if ql.target.dir && !strings.HasSuffix(title, "/") {
			title += "/"
		}
		if ql.files && !ql.full {
			content = m.filesLookHeader(pal, innerW) + "\n" + c.render()
			geo = overlay.Geometry{Width: innerW, Height: bodyH + filesLookHeader}
		} else {
			hints := m.quickLookHints(key)
			content, geo = overlay.Dialog{Title: title, Width: innerW, Body: c.render(), Hints: hints, Framed: true}.Render(pal)
		}
		ql.framed = quickLookFrame{}
		if r := ql.res; ql.copy == nil && r != nil && r.target == ql.target && r.kind != "image" && r.kind != "pdf" && r.kind != "video" && ql.quickLookRunPictureRes() == nil {
			f.scroll, f.cur = ql.scroll, ql.cur
			f.viewScroll = ql.viewScroll
			f.content, f.geo = content, geo
			ql.framed = f
		}
	}
	x, y := m.overlayOrigin(overlayKindQuickLook, geo)
	bx, by := x+1, y+1
	ql.box = overlay.Rect{X0: x, Y0: y, X1: x + geo.Width, Y1: y + geo.Height}
	if b := m.explorer.lookBox; ql.files && !ql.full && b.w > 0 {
		x, y = b.x, b.y
		bx, by = x, y+filesLookHeader
		ql.box = overlay.Rect{X0: bx - 1, Y0: by - 1, X1: bx + innerW + 1, Y1: by + bodyH + 1}
	}
	ql.pic = quickLookPic{}
	if pic.ok {
		pic.x += bx
		pic.y += by
		ql.pic = pic
	}
	for i := range ql.stripPics {
		ql.stripPics[i].x += bx
		ql.stripPics[i].y += by
	}
	return content, x, y
}

func (m *OS) drawQuickLook(c *ckCanvas, l ckLook, dv *diffview.Theme, w, h int) quickLookPic {
	ql := &m.quickLook
	ql.textW = 0
	ql.caret = quickLookCaret{}
	ql.ruler = quickLookRuler{}
	ql.mdPics = ql.mdPics[:0]
	pal := &l.pal
	t := ql.target
	center := func(y int, s string, warn bool) {
		ink := pal.FgDim
		if warn {
			ink = pal.Warn
		}
		lines := wrapPlain(s, max(w-4, 1))
		y = max(y-len(lines)/2, 1)
		for i, ln := range lines {
			seg := ckSeg{t: ln, fg: ink}
			c.text(max((w-ckWidth(seg))/2, 1), y+i, w-1, seg)
		}
	}
	mid := max(h/2, 1)
	switch {
	case t.up:
		center(mid, "Move the cursor to a file.", false)
		return quickLookPic{}
	case t.refuse != "":
		center(mid, t.refuse, true)
		return quickLookPic{}
	}
	r := ql.res
	if r == nil || r.target != t {
		c.text(1, 0, w-1, ckSeg{t: "Reading" + chromekit.Ellipsis(), fg: pal.FgMute})
		return quickLookPic{}
	}

	bodyTop, bodyRows := 1, max(h-1, 0)
	if quickLookText(r) && m.quickLookSearchRow() {
		bodyRows = max(bodyRows-1, 1)
		quickLookDrawSearchRow(c, pal, ql, h-1, w)
	}
	meta := quickLookMeta(r)
	right := []ckSeg{}
	addRight := func(s ckSeg) {
		if len(right) > 0 {
			right = append(right, ckSeg{t: "· ", fg: pal.FgMute})
		}
		right = append(right, s, ckSeg{t: " "})
	}
	if ql.inside {
		inside := "Inside the file"
		if r := ql.res; r != nil && r.kind == "dir" {
			inside = "Inside the folder"
		}
		addRight(ckSeg{t: inside, fg: pal.AccentBright, attrs: ckBold})
	}
	ql.pageBar, ql.playBtn = quickLookBarBox{}, quickLookBarBox{}
	if len(m.quickLookViews()) > 1 {
		m.quickLookDrawTabs(c, pal, r, bodyTop, w)
		bodyTop, bodyRows = bodyTop+2, max(bodyRows-2, 1)
	}
	if ql.quickLookOffMain() {
		if st := ql.status; st != "" {
			c.text(1, h-1, w-1, ckSeg{t: st, fg: pal.FgDim})
			bodyRows = max(bodyRows-1, 1)
		}
		rx := c.textR(w, 0, right...)
		if r.kind == "dir" {
			meta = quickLookDirPlace(r.target, rx-2-len(meta)-3) + " · " + meta
		}
		c.text(1, 0, rx-1, ckSeg{t: meta, fg: pal.FgMute})
		if pr := ql.quickLookRunPictureRes(); pr != nil {
			return m.drawQuickLookPicture(c, l, pr, w, h, center, mid)
		}
		m.quickLookDrawView(c, pal, r, bodyTop, bodyRows, w)
		return quickLookPic{}
	}
	if r.table != nil {
		if s := quickLookColumnsShown(r.table, ql.column, w); s != "" {
			addRight(ckSeg{t: s, fg: pal.FgMute})
		}
	}
	if quickLookPaged(r) {
		addRight(ckSeg{t: quickLookPagePosition(r, ql.pageWant), fg: pal.Fg})
	}
	if quickLookFilm(r) && r.atMs != ql.filmWant && !r.older && m.replyPreviewer().Mode() != composer.PreviewText {
		addRight(ckSeg{t: "Reading", fg: pal.FgMute})
	}
	if quickLookHasBar(r) {
		bodyRows = max(bodyRows-1, 1)
		btn := ""
		if m.quickLookPlays(r) {
			btn = m.quickLookPlayGlyph()
		}
		switch {
		case m.quickLookSearchRow():
			quickLookDrawSearchRow(c, pal, ql, h-1, w)
		case quickLookPaged(r):
			quickLookDrawBar(c, pal, ql, btn, quickLookUnit(r)+" "+strconv.Itoa(ql.pageWant), strconv.Itoa(r.pages), int64(ql.pageWant-1), int64(r.pages-1), h-1, w)
		default:
			quickLookDrawBar(c, pal, ql, btn, quickLookClock(ql.filmWant), quickLookClock(r.durationMs), ql.filmWant, r.durationMs, h-1, w)
		}
	}
	if pos := quickLookPosition(r, ql.scroll, bodyRows); pos != "" {
		addRight(ckSeg{t: pos, fg: pal.FgMute})
	}
	if t.host != "" {
		addRight(ckSeg{t: "on " + t.host, fg: pal.FgMute})
	}
	rx := c.textR(w, 0, right...)
	if r.kind == "dir" {
		meta = quickLookDirPlace(r.target, rx-2-len(meta)-3) + " · " + meta
	}
	c.text(1, 0, rx-1, ckSeg{t: meta, fg: pal.FgMute})

	scrollTo := func(n int) int {
		ql.scroll = max(min(ql.scroll, n-bodyRows), 0)
		return ql.scroll
	}
	switch r.kind {
	case "text":
		codeX := 1
		gutter := 0
		if r.firstLine > 0 {
			gutter = len(strconv.Itoa(r.firstLine + len(r.lines) - 1))
			codeX = 1 + gutter + 2
		}
		codeW := max(w-codeX-2, 1)
		last := len(r.lines) - bodyRows
		if ql.wrap {
			last = quickLookLastWrapped(r.lines, bodyRows, codeW)
		}
		from := max(min(ql.scroll, last), 0)
		if ql.scroll > from && (!r.more || r.older || r.stopped) {
			ql.scroll = from
		}
		if ql.scroll < 0 && (r.startOff == 0 || r.older || r.stopped) {
			ql.scroll = 0
		}
		ql.textX, ql.textY, ql.textW, ql.bodyRows = codeX, bodyTop, codeW, bodyRows
		if q := ql.copy; q != nil {
			if q.w == codeW && q.h == bodyRows {
				m.drawQuickLookCopy(c, pal, dv, r, q, codeX, gutter, bodyTop)
				break
			}
			m.QuickLookCopyEnd()
		}
		m.drawQuickLookRuler(c, l, quickLookTextRuler(r, from), w-1, bodyTop, bodyRows)
		cursor := ql.cursorShown()
		if cursor {
			ql.cursorIntoView(from)
		}
		ql.drawn = ql.drawn[:0]
		row := 0
		for n := from; row < bodyRows && n < len(r.lines); n++ {
			onCursor := cursor && n == ql.cur.line
			if r.firstLine > 0 {
				num := strconv.Itoa(r.firstLine + n)
				ink := pal.FgMute
				if onCursor {
					ink = pal.Fg
				}
				c.text(1+gutter-len(num), bodyTop+row, 0, ckSeg{t: num, fg: ink})
			}
			var sp []diffview.Span
			if n < len(r.spans) {
				sp = r.spans[n]
			}
			if !ql.wrap {
				text := r.lines[n]
				if end := quickLookCutEnd(text, codeW); end < len(text) {
					ql.rowSpans = quickLookRowSpans(ql.rowSpans, sp, 0, end)
					sp, text = ql.rowSpans, text[:end]
				}
				c.draw(codeX, bodyTop+row, codeW, dv.Code(text, sp, diffview.Range{}, diffview.Context, false, 0, codeW))
				if onCursor {
					m.drawQuickLookCursorRow(c, pal, codeX, bodyTop+row, codeW, 0, len(r.lines[n]), 0, true)
				}
				quickLookLightMatches(c, pal, ql.query, r.lines[n], codeX, bodyTop+row, codeW, 0)
				ql.drawn = append(ql.drawn, quickLookDrawnRow{line: n})
				row++
				continue
			}
			rows := quickLookWrapRows(r.lines[n], codeW)
			at, col := 0, 0
			for k := 0; k < rows && row < bodyRows; k++ {
				end, cells := quickLookWrapNext(r.lines[n], at, codeW)
				ql.rowSpans = quickLookRowSpans(ql.rowSpans, sp, at, end)
				c.draw(codeX, bodyTop+row, codeW, dv.Code(r.lines[n][at:end], ql.rowSpans, diffview.Range{}, diffview.Context, false, 0, codeW))
				if onCursor {
					m.drawQuickLookCursorRow(c, pal, codeX, bodyTop+row, codeW, at, end, col, end >= len(r.lines[n]))
				}
				quickLookLightMatches(c, pal, ql.query, r.lines[n], codeX, bodyTop+row, cells, col)
				ql.drawn = append(ql.drawn, quickLookDrawnRow{line: n, at: at, col: col})
				at, col = end, col+cells
				row++
			}
		}
	case "markdown":
		width := max(w-3, 4)
		ql.textX, ql.textY, ql.textW, ql.bodyRows = 1, bodyTop, width, bodyRows
		if q := ql.copy; q != nil && q.md != nil {
			if q.res == r && q.w == width && q.h == bodyRows {
				m.drawQuickLookMDCopy(c, q, 1, bodyTop)
				break
			}
			m.QuickLookCopyEnd()
		}
		mk := quickLookMDKey{gen: ql.mdGen, res: r, width: width, rows: bodyRows, look: ql.lookKey, open: ql.mdOpen}
		if ql.mdKey != mk || ql.mdLines == nil {
			ql.mdLines, ql.mdKey = m.quickLookMDLayout(l, r, width, ql.mdOpen), mk
		}
		from := scrollTo(len(ql.mdLines))
		for i := 0; i < bodyRows && from+i < len(ql.mdLines); i++ {
			drawCkLineAt(c, 1, bodyTop+i, width, ql.mdLines[from+i])
		}
		marks := quickLookMDHeadMarks(ql.mdHeadAt, ql.mdHeadLevel, len(ql.mdLines), bodyRows)
		m.drawQuickLookRuler(c, l, quickLookRuler{r: ckRuler{lines: len(ql.mdLines), start: from, marks: marks, track: true}}, w-1, bodyTop, bodyRows)
		m.quickLookMDMarks(ql.mdLines, from, bodyRows, bodyTop)
		if ql.mdCursorShown() {
			m.drawQuickLookMDCursor(c, pal, 1, bodyTop, from, bodyRows, width)
		}
		ql.mdFrom = from
	case "table":
		quickLookDrawTable(c, pal, ql, r.table, bodyTop, bodyRows, w)
	case "archive":
		quickLookDrawArchive(c, pal, ql, r, bodyTop, bodyRows, w)
	case "hex":
		quickLookDrawHex(c, pal, ql, r, bodyTop, bodyRows, w)
	case "dir":
		if len(r.folder.Entries) == 0 {
			center(mid, "This folder is empty.", false)
			break
		}
		m.drawQuickLookDir(c, pal, r, bodyTop, bodyRows, w)
	case "image", "pdf", "video":
		if r.img == nil && r.lines != nil {
			quickLookDrawPageWords(c, pal, r.lines, bodyTop, bodyRows, w)
			break
		}
		if r.kind == "video" && m.replyPreviewer().Mode() == composer.PreviewText {
			center(mid, "This terminal cannot draw the frame.", false)
			if r.facts != "" {
				center(mid+1, r.facts, false)
			}
			break
		}
		if r.img == nil {
			center(mid, r.note, false)
			break
		}
		return m.drawQuickLookPicture(c, l, r, w, h, center, mid)
	case "error":
		center(mid, r.note, true)
	default:
		note := r.note
		if note == "" {
			note = "This file is not text. It has no preview."
		}
		center(mid, note, false)
	}
	return quickLookPic{}
}

func (m *OS) drawQuickLookPicture(c *ckCanvas, l ckLook, r *quickLookResult, w, h int, center func(int, string, bool), mid int) quickLookPic {
	p := m.replyPreviewer()
	x, y, cols, rows := m.quickLookPicBox(m.quickLookBoxImage(r.img), w, h)
	if m.quickLookStripShows(h) {
		m.drawQuickLookStrip(c, w, h)
	}
	switch p.Mode() {
	case composer.PreviewText:
		center(mid, "This terminal cannot draw the picture.", false)
		return quickLookPic{}
	case composer.PreviewCells:
		k := quickLookCellsKey(p, r.img, cols, rows)
		p.mu.Lock()
		pic := p.pics[k]
		p.mu.Unlock()
		if pic != nil {
			for i, s := range pic.lines {
				c.draw(x, y+i, cols, s)
			}
		}
		return quickLookPic{ok: true, key: k, x: x, y: y, cols: cols, rows: rows}
	}
	if m.quickLook.zoom.Scale > 0 {
		if g, ok := m.quickLookZoomGeomAt(w, h); ok {
			return m.quickLookZoomPic(g, r, cols, rows)
		}
	}
	return m.quickLookKeepShown(r, quickLookPic{ok: true, key: m.quickLookPixelsKey(r.img, cols, rows), x: x, y: y, cols: cols, rows: rows, inX: x - 1, inY: y - 1})
}

func quickLookMeta(r *quickLookResult) string {
	var parts []string
	switch r.kind {
	case "text":
		parts = append(parts, units.Bytes(r.size))
		switch {
		case r.older:
			parts = append(parts, "This machine runs an older tuios. It sends only the start of the file.")
		case r.stopped:
			parts = append(parts, "tuios could not read the rest of the file.")
		case !r.more && r.startOff == 0:
			parts = append(parts, plural.Count(len(r.lines), "line"))
		}
		if r.formatted {
			parts = append(parts, "Laid out for reading.")
		}
		if r.cutLong {
			parts = append(parts, "Long lines are cut.")
		}
	case "markdown":
		parts = append(parts, "Markdown", units.Bytes(r.size))
		if r.more {
			parts = append(parts, "Showing the start of the file.")
		}
	case "table", "archive", "hex":
		parts = quickLookViewMeta(r)
	case "dir":
		n := plural.Count(len(r.folder.Entries), "item")
		if r.folder.Capped {
			n = "More than " + n
		}
		parts = append(parts, n)
	case "image":
		parts = append(parts, "Image")
		if r.width > 0 && r.height > 0 {
			parts = append(parts, strconv.Itoa(r.width)+" x "+strconv.Itoa(r.height))
		} else if r.img != nil {
			parts = append(parts, strconv.Itoa(r.img.Width)+" x "+strconv.Itoa(r.img.Height))
		}
		parts = append(parts, units.Bytes(r.size))
	case "pdf":
		parts = append(parts, "PDF")
		if r.pages == 1 {
			parts = append(parts, plural.Count(r.pages, "page"))
		}
		parts = append(parts, units.Bytes(r.size))
	case "video":
		parts = append(parts, "Film")
		if r.width > 0 && r.height > 0 {
			parts = append(parts, strconv.Itoa(r.width)+" x "+strconv.Itoa(r.height))
		} else if r.durationMs > 0 {
			s := r.durationMs / 1000
			parts = append(parts, strconv.FormatInt(s/60, 10)+":"+pad2(s%60))
		}
		parts = append(parts, units.Bytes(r.size))
	case "error":
		return "No preview"
	default:
		if r.mime != "" {
			mime, _, _ := strings.Cut(r.mime, ";")
			parts = append(parts, mime)
		}
		parts = append(parts, units.Bytes(r.size))
	}
	return strings.Join(parts, " · ")
}

func pad2(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

func drawCkLineAt(c *ckCanvas, x, y, width int, ln ckLine) {
	if ln.bg != nil {
		c.fill(x+ln.bgAt, y, width-ln.bgAt, 1, ln.bg)
	}
	if ln.bar != "" {
		c.text(x, y, x+width, ckSeg{t: ln.bar, fg: ln.barInk})
	}
	right := x + width
	if ln.right != nil {
		right = c.textR(x+width, y, ln.right...) - 1
	}
	if ln.raw != "" {
		c.draw(x+ln.indent, y, width-ln.indent, ln.raw)
		return
	}
	c.text(x+ln.indent, y, right, ln.segs...)
}

// SidebarCursorOnListing reports whether the rail has the keyboard and its
// cursor is on a row of the files section. It is SidebarCursorOnFile without
// the file actions switch, for the keys that read and change nothing.
func (m *OS) SidebarCursorOnListing() bool {
	if !m.SidebarFocused || !m.filesOn() {
		return false
	}
	row, ok := m.sidebarCursorRow()
	return ok && (row.Kind == sidebarRowFileEntry || row.Kind == sidebarRowFileUp)
}

func quickLookCellsKey(p *replyPreview, img *composer.Image, cols, rows int) previewKey {
	k := p.cellsKey(img, cols, rows)
	k.kind = mosaic.Half
	return k
}

func quickLookMoves(r *quickLookResult) bool {
	return r != nil && (r.kind == "text" || r.kind == "markdown" || r.kind == "dir" || r.kind == "table" || r.kind == "archive" || r.kind == "hex" || quickLookHasBar(r))
}

func (m *OS) quickLookHints(closeKey string) []overlay.Hint {
	ql := &m.quickLook
	reg := m.KeybindRegistry
	if ql.copy != nil && !ql.copy.cm.Implicit {
		return m.copyModeLegend(ql.copy.cm.State)
	}
	if ql.free && !ql.inside {
		h := appendHint(nil, "esc", "close")
		return appendHint(h, firstTableKey(reg, config.TableQuickLook, "full_size"), "full size")
	}
	zoom := m.quickLookZoomable()
	if ql.inside {
		const tbl = config.TableQuickLookInside
		h := appendHint(nil, firstTableKey(reg, tbl, "go_back"), "back to files")
		if ql.free {
			h, closeKey = appendHint(nil, firstTableKey(reg, tbl, "go_back"), "close"), ""
		}
		if zoom {
			h = m.quickLookZoomHints(h, tbl)
		}
		if ql.zoom.Scale > 0 {
			h = appendHint(h, firstTableKey(reg, tbl, "full_size"), "full size")
			return appendHint(h, closeKey, "close")
		}
		if ql.quickLookOffMain() {
			h = appendHint(h, firstTableKey(reg, tbl, "next_view"), "next view")
			h = appendHint(h, pairKeys(reg, tbl, "line_down", "line_up"), "line")
			return appendHint(h, closeKey, "close")
		}
		if ql.quickLookOnFolder() {
			for _, a := range [...][2]string{{"open_details", "open"}, {"parent", "up"}, {"reveal_in_rail", "show in rail"}, {"line_down", "move"}} {
				h = appendHint(h, firstTableKey(reg, tbl, a[0]), a[1])
			}
			return appendHint(h, closeKey, "close")
		}
		if ql.walked || ql.free && ql.target.result == nil {
			h = appendHint(h, firstTableKey(reg, tbl, "parent"), "folder")
		}
		if ql.res != nil && ql.res.table != nil {
			h = appendHint(h, pairKeys(reg, tbl, "column_left", "column_right"), "columns")
		}
		if quickLookHasDetails(ql) {
			h = appendHint(h, firstTableKey(reg, tbl, "open_details"), "open details")
		}
		if m.quickLookPlays(ql.res) {
			label := "play"
			if ql.playing() {
				label = "pause"
			}
			h = appendHint(h, firstTableKey(reg, tbl, "play_pause"), label)
		}
		if quickLookPaged(ql.res) {
			unit := strings.ToLower(quickLookUnit(ql.res))
			h = appendHint(h, firstTableKey(reg, tbl, "go_to"), "go to "+unit)
			h = appendHint(h, pairKeys(reg, tbl, "line_down", "line_up"), unit)
			h = appendHint(h, pairKeys(reg, tbl, "start", "end"), "first, last")
			h = appendHint(h, firstTableKey(reg, tbl, "full_size"), "full size")
			return appendHint(h, closeKey, "close")
		}
		if quickLookFilm(ql.res) {
			h = appendHint(h, pairKeys(reg, tbl, "line_down", "line_up"), "1 second")
			h = appendHint(h, pairKeys(reg, tbl, "half_down", "half_up"), "skip 5%")
			if m.replyPreviewer().Mode() != composer.PreviewText {
				h = appendHint(h, firstTableKey(reg, tbl, "filmstrip"), "filmstrip")
			}
			h = appendHint(h, pairKeys(reg, tbl, "start", "end"), "start, end")
			h = appendHint(h, firstTableKey(reg, tbl, "full_size"), "full size")
			return appendHint(h, closeKey, "close")
		}
		if quickLookText(ql.res) {
			h = appendHint(h, firstTableKey(reg, tbl, "find"), "search")
			h = appendHint(h, firstTableKey(reg, tbl, "select_text"), "select")
			wrap := "wrap"
			if ql.wrap {
				wrap = "cut lines"
			}
			h = appendHint(h, firstTableKey(reg, tbl, "wrap"), wrap)
			h = appendHint(h, firstTableKey(reg, tbl, "go_to"), "go to line")
			if ql.target.host == "" && ql.target.path != "" {
				h = appendHint(h, firstTableKey(reg, tbl, "open_editor"), "editor")
			}
			h = appendHint(h, firstTableKey(reg, tbl, config.ActionCopyMode), "copy mode")
		}
		if ql.res != nil && ql.res.kind == "markdown" {
			h = appendHint(h, firstTableKey(reg, tbl, "select_text"), "select")
			h = appendHint(h, firstTableKey(reg, tbl, config.ActionCopyMode), "copy mode")
		}
		h = appendHint(h, pairKeys(reg, tbl, "line_down", "line_up"), "line")
		h = appendHint(h, pairKeys(reg, tbl, "half_down", "half_up"), "half page")
		h = appendHint(h, pairKeys(reg, tbl, "start", "end"), "start, end")
		h = appendHint(h, firstTableKey(reg, tbl, "full_size"), "full size")
		return appendHint(h, closeKey, "close")
	}
	const tbl = config.TableQuickLook
	h := appendHint(nil, closeKey, "close")
	if zoom {
		h = m.quickLookZoomHints(h, tbl)
	}
	if quickLookMoves(ql.res) {
		label := "half page"
		if quickLookPaged(ql.res) {
			label = strings.ToLower(quickLookUnit(ql.res))
		}
		if quickLookFilm(ql.res) {
			label = "skip 5%"
		}
		h = appendHint(h, pairKeys(reg, tbl, "seek_down", "seek_up"), label)
		if quickLookFilm(ql.res) && m.replyPreviewer().Mode() != composer.PreviewText {
			h = appendHint(h, firstTableKey(reg, tbl, "filmstrip"), "filmstrip")
		}
		h = appendHint(h, firstTableKey(reg, tbl, "go_inside"), "go inside")
	}
	h = append(h, overlay.Hint{Key: "↑↓", Label: "other files"})
	h = appendHint(h, firstTableKey(reg, tbl, "full_size"), "full size")
	if ql.res != nil && ql.res.kind != "error" && (ql.res.kind != "dir" || len(ql.res.previewers) > 0) {
		h = appendHint(h, firstTableKey(reg, tbl, "next_view"), "next view")
	}
	return h
}

// QuickLookInside reports whether the keyboard is inside the previewed file.
func (m *OS) QuickLookInside() bool { return m.quickLook.open && m.quickLook.inside }

// QuickLookGoInside moves the keyboard inside the file. It reports false for a
// file with nothing to move through.
func (m *OS) QuickLookGoInside() bool {
	ql := &m.quickLook
	if !ql.open || !quickLookMoves(ql.res) && !ql.quickLookOffMain() && ql.zoom.Scale <= 0 {
		return false
	}
	ql.inside = true
	return true
}

// QuickLookGoBack moves the keyboard back to the list. A panel the keys walked
// away from the rail's row follows the rail's cursor again.
func (m *OS) QuickLookGoBack() {
	ql := &m.quickLook
	ql.inside, ql.walked, ql.rejoin, ql.dirWant = false, false, false, ""
}

// QuickLookFullSize fills the area of the panes, or goes back.
func (m *OS) QuickLookFullSize() { m.quickLook.full = !m.quickLook.full }

// QuickLookOpenGIFForTest opens the preview on the row under the cursor as a
// GIF of four frames, with no read. It reports false off a file row.
func (m *OS) QuickLookOpenGIFForTest() bool {
	t, ok := m.quickLookCursorTarget()
	if !ok {
		return false
	}
	t.name, t.path = "spin.gif", t.path+".gif"
	ql := &m.quickLook
	ql.open, ql.target, ql.pageWant = true, t, 1
	ql.res = &quickLookResult{target: t, kind: "image", pages: 4, page: 1, width: 8, height: 8}
	return true
}

// QuickLookOpenTextForTest opens the preview on the row under the cursor with
// text as its result, with no read. It reports false off a file row.
func (m *OS) QuickLookOpenTextForTest(text string) bool {
	t, ok := m.quickLookCursorTarget()
	if !ok {
		return false
	}
	ql := &m.quickLook
	ql.open, ql.target = true, t
	lines, spans, _ := quickLookLines(t.path, text, false)
	ql.res = &quickLookResult{target: t, kind: "text", lines: lines, spans: spans, size: int64(len(text)), endOff: int64(len(text)), firstLine: 1}
	return true
}
