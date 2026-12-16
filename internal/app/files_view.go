package app

import (
	"cmp"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const overlayKindFiles = "files"

const filesReadingAfter = 150 * time.Millisecond

const filesCallTimeout = 10 * time.Second

type filesSort uint8

const (
	filesSortName filesSort = iota
	filesSortSize
	filesSortTime
)

func (s filesSort) String() string {
	switch s {
	case filesSortSize:
		return "size"
	case filesSortTime:
		return "time"
	}
	return "name"
}

type filesPrompt uint8

const (
	filesNoPrompt filesPrompt = iota
	filesPromptFilter
	filesPromptGoTo
	filesPromptRename
	filesPromptNew
	filesPromptCopy
	filesPromptMove
)

type filesSide struct {
	host string
	fileListing
	infos          []session.FileInfo
	home           string
	access         filesAccess
	want           string
	gen            uint64
	loading        bool
	loadingAt      time.Time
	pick           string
	rows           []int
	cursor         int
	scroll         int
	id             uint64
	sort           filesSort
	reverse        bool
	hidden         bool
	filter         string
	marks          map[string]bool
	homeIfMissing  bool
	landed         map[string]time.Time
	settle         int
	rowsTop, rowsN int
	box            filesBox
	crumbsY        int
	crumbs         []filesCrumb
}

type filesTab struct {
	sides [2]*filesSide
	two   bool
	focus int
	ratio int
	zoom  bool
}

const filesRatioDefault = 50

func (t *filesTab) cur() *filesSide { return t.sides[t.focus] }

func (t *filesTab) shown() bool { return t.two && !t.zoom }

func (s *filesSide) short(dir string) string {
	h := s.home
	switch {
	case h == "" || h == "/":
		return dir
	case dir == h:
		return "~"
	case strings.HasPrefix(dir, h+"/"):
		return "~" + dir[len(h):]
	}
	return dir
}

type explorerState struct {
	open                  bool
	tabs                  []*filesTab
	tab                   int
	ids                   uint64
	origin                string
	sort                  filesSort
	reverse               bool
	hidden                bool
	prompt                filesPrompt
	input                 string
	renaming              string
	clip                  *filesClip
	undo                  []filesUndo
	jobs                  []*filesJob
	jobSeq                int
	jobOpen               map[int]bool
	copyHits              []filesCopyHit
	machineFor            uint64
	waitHost              filesWaitHost
	look                  bool
	gen                   uint64
	frame                 filesFrame
	lookBox               filesBox
	tabHits               []filesTabHit
	divX                  int
	segHits               [2]filesTabHit
	dividerDrag, clickDiv bool
	tabsY                 int
	clickAt               time.Time
	hints                 []filesHint
	hintsY                int
	drag                  filesDrag
	shelf                 []filesShelfHit
	sshChecked, sshAny    bool
}

type filesBox struct{ x, y, w, h int }

func (b filesBox) contains(x, y int) bool {
	return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h
}

type filesTabHit struct{ x0, x1 int }

type filesCrumb struct {
	dir    string
	x0, x1 int
}

type filesListMsg struct {
	id     uint64
	gen    uint64
	l      fileListing
	infos  []session.FileInfo
	home   string
	access filesAccess
}

type filesReadingMsg struct{ id, gen uint64 }

// FilesViewOpen reports whether the Files view is up.
func (m *OS) FilesViewOpen() bool { return m.explorer.open }

// FilesViewPrompt reports whether a line is being typed in the view, where
// every printable key is text.
func (m *OS) FilesViewPrompt() bool { return m.explorer.open && m.explorer.prompt != filesNoPrompt }

// OpenFilesView opens the view at the focused pane's folder, on the pane's
// machine. With no pane it opens at the home folder of this machine.
func (m *OS) OpenFilesView() tea.Cmd {
	if m.explorer.open {
		return nil
	}
	if m.learnOff(learnNoteFiles) {
		return nil
	}
	dir, host, origin := "~", m.AttachedHost, ""
	if w := m.GetFocusedWindow(); w != nil {
		origin = w.ID
		if w.CwdHost == "" {
			if d := m.paneDir(w); d != "" {
				dir = d
			}
		}
		if w.Host != "" {
			host = w.Host
		}
	}
	return m.openFilesViewAt(host, dir, origin)
}

func (m *OS) openFilesViewAt(host, dir, origin string) tea.Cmd {
	return m.openFilesViewPick(host, dir, "", origin)
}

func (m *OS) openFilesViewPick(host, dir, pick, origin string) tea.Cmd {
	e := &m.explorer
	m.filesGitStop()
	*e = explorerState{open: true, origin: origin, sort: e.sort, reverse: e.reverse, hidden: e.hidden, gen: e.gen + 1, ids: e.ids, divX: -1, undo: e.undo, clip: e.clip, jobs: e.jobs, jobSeq: e.jobSeq, jobOpen: e.jobOpen}
	t := &filesTab{ratio: filesRatioDefault}
	t.sides[0] = m.newFilesSide(host)
	e.tabs = []*filesTab{t}
	if m.quickLook.open {
		m.dropQuickLook()
	}
	m.reconcileOverlayZOrder()
	m.raiseOverlay(overlayKindFiles)
	return m.filesRead(dir, pick)
}

// CloseFilesView takes the view down. A read still out lands and is dropped.
func (m *OS) CloseFilesView() {
	e := &m.explorer
	if !e.open {
		return
	}
	if m.quickLook.open && m.quickLook.files {
		m.dropQuickLook()
	}
	m.filesGitStop()
	*e = explorerState{sort: e.sort, reverse: e.reverse, hidden: e.hidden, gen: e.gen + 1, ids: e.ids, divX: -1, undo: e.undo, clip: e.clip, jobs: e.jobs, jobSeq: e.jobSeq, jobOpen: e.jobOpen}
}

func (m *OS) filesCaller() func(host, verb string, params map[string]any) (json.RawMessage, error) {
	if m.DaemonClient == nil && m.transfers.call == nil {
		return nil
	}
	return m.verbOnHostCallerFor(nil, filesCallTimeout)
}

func (m *OS) filesRead(dir, pick string) tea.Cmd {
	return m.filesReadSide(m.filesCur(), dir, pick)
}

func (m *OS) filesReadSide(s *filesSide, dir, pick string) tea.Cmd {
	return m.filesReadSideAfter(s, dir, pick, 0)
}

func (m *OS) filesReadSideAfter(s *filesSide, dir, pick string, wait time.Duration) tea.Cmd {
	s.gen++
	s.want, s.pick = dir, pick
	s.loading, s.loadingAt = true, time.Now()
	id, gen, host := s.id, s.gen, s.host
	call := m.filesCaller()
	read := func() tea.Msg {
		l, infos, home, access := readListingDetails(call, host, dir)
		return filesListMsg{id: id, gen: gen, l: l, infos: infos, home: home, access: access}
	}
	tick := tea.Tick(wait+filesReadingAfter, func(time.Time) tea.Msg { return filesReadingMsg{id: id, gen: gen} })
	if wait > 0 {
		return tea.Batch(tea.Tick(wait, func(time.Time) tea.Msg { return read() }), tick)
	}
	return tea.Batch(read, tick)
}

// HandleFilesList applies a finished read, or drops a stale one. A read of
// the folder on screen keeps the cursor on its row. A read of another folder
// starts at the top, or on the row the read was asked to pick, and drops the
// filter, which was for the folder left.
func (m *OS) HandleFilesList(msg filesListMsg) tea.Cmd {
	e := &m.explorer
	s := m.filesSideByID(msg.id)
	if !e.open || s == nil || msg.gen != s.gen {
		return nil
	}
	if s.homeIfMissing {
		s.homeIfMissing = false
		if msg.l.Err != "" {
			return m.filesReadSide(s, "~", "")
		}
	}
	s.loading = false
	e.gen++
	if msg.l.Err != "" && len(s.Entries) > 0 {
		s.Err = msg.l.Err
		return nil
	}
	keep := ""
	if en, _, ok := filesSideEntry(s); ok {
		keep = en.Name
	}
	moved := s.Dir != msg.l.Dir
	s.fileListing, s.infos, s.access = msg.l, msg.infos, msg.access
	if s.Dir == "" {
		s.Dir = s.want
	}
	if msg.home != "" {
		s.home = msg.home
	}
	pick := s.pick
	s.pick = ""
	if moved {
		s.cursor, s.scroll = 0, 0
		s.filter = ""
		s.marks = nil
		s.landed = nil
	} else if pick == "" {
		pick = keep
	}
	m.filesRebuildSide(s)
	filesPickSide(s, pick)
	return m.filesSettleLanded(s)
}

// HandleFilesReading redraws the machine row once a read has run long
// enough to say so.
func (m *OS) HandleFilesReading(msg filesReadingMsg) {
	if s := m.filesSideByID(msg.id); m.explorer.open && s != nil && s.loading && msg.gen == s.gen {
		m.explorer.gen++
	}
}

func (m *OS) filesRebuild() { m.filesRebuildSide(m.filesCur()) }

func (m *OS) filesRebuildSide(s *filesSide) {
	e := &m.explorer
	s.rows = s.rows[:0]
	filter := strings.ToLower(s.filter)
	for i, en := range s.Entries {
		if !s.hidden && strings.HasPrefix(en.Name, ".") {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(en.Name), filter) {
			continue
		}
		s.rows = append(s.rows, i)
	}
	info := func(i int) session.FileInfo {
		if i < len(s.infos) {
			return s.infos[i]
		}
		return session.FileInfo{}
	}
	if s.sort != filesSortName || s.reverse {
		slices.SortStableFunc(s.rows, func(a, b int) int {
			ea, eb := s.Entries[a], s.Entries[b]
			if ea.Dir != eb.Dir {
				if ea.Dir {
					return -1
				}
				return 1
			}
			var c int
			switch s.sort {
			case filesSortSize:
				c = cmp.Compare(info(b).Size, info(a).Size)
			case filesSortTime:
				c = cmp.Compare(info(b).MTime, info(a).MTime)
			}
			if c == 0 {
				c = cmp.Compare(a, b)
			}
			if s.reverse {
				c = -c
			}
			return c
		})
	}
	s.cursor = max(min(s.cursor, len(s.rows)-1), 0)
	e.gen++
}

func (m *OS) filesPick(name string) { filesPickSide(m.filesCur(), name) }

func filesPickSide(s *filesSide, name string) {
	if name == "" {
		return
	}
	for i, r := range s.rows {
		if s.Entries[r].Name == name {
			s.cursor = i
			return
		}
	}
}

func (m *OS) filesCursorEntry() (fileEntry, session.FileInfo, bool) {
	return filesSideEntry(m.filesCur())
}

func filesSideEntry(s *filesSide) (fileEntry, session.FileInfo, bool) {
	if s.cursor < 0 || s.cursor >= len(s.rows) {
		return fileEntry{}, session.FileInfo{}, false
	}
	i := s.rows[s.cursor]
	var info session.FileInfo
	if i < len(s.infos) {
		info = s.infos[i]
	}
	return s.Entries[i], info, true
}

func (m *OS) filesJoin(name string) string { return m.filesJoinSide(m.filesCur(), name) }

func (m *OS) filesJoinSide(s *filesSide, name string) string {
	if s.host != "" || m.AttachedHost != "" {
		if strings.Contains(s.Dir, "\\") {
			return s.Dir + "\\" + name
		}
		return path.Join(s.Dir, name)
	}
	return filepath.Join(s.Dir, name)
}

// FilesMove moves the cursor by n rows, held to the rows.
func (m *OS) FilesMove(n int) {
	s := m.filesCur()
	if len(s.rows) == 0 {
		return
	}
	s.cursor = max(min(s.cursor+n, len(s.rows)-1), 0)
	m.explorer.gen++
}

// FilesPage moves the cursor by a screen of rows.
func (m *OS) FilesPage(down bool) {
	n := max(m.filesCur().rowsN-1, 1)
	if !down {
		n = -n
	}
	m.FilesMove(n)
}

// FilesEdge moves the cursor to the first or the last row.
func (m *OS) FilesEdge(last bool) {
	if last {
		m.FilesMove(len(m.filesCur().rows))
		return
	}
	m.FilesMove(-len(m.filesCur().rows))
}

// FilesOpen goes into the folder under the cursor. On a file it opens quick
// look beside the list, or takes the keyboard into it when it is open.
func (m *OS) FilesOpen() tea.Cmd {
	en, info, ok := m.filesCursorEntry()
	if !ok {
		return nil
	}
	if en.Dir || info.LinkKind == "dir" {
		return m.filesRead(m.filesJoin(en.Name), "")
	}
	if !m.explorer.look {
		return m.FilesToggleLook()
	}
	m.QuickLookGoInside()
	return nil
}

// FilesParent goes to the folder above, with the cursor on the folder left.
func (m *OS) FilesParent() tea.Cmd {
	s := m.filesCur()
	dir := s.Dir
	if dir == "" {
		return nil
	}
	parent, name := path.Dir(dir), path.Base(dir)
	if s.host == "" && m.AttachedHost == "" {
		parent, name = filepath.Dir(dir), filepath.Base(dir)
	}
	if parent == dir {
		return nil
	}
	return m.filesRead(parent, name)
}

// FilesHome goes to the home folder of the side's machine.
func (m *OS) FilesHome() tea.Cmd { return m.filesRead("~", "") }

// FilesFind searches below the side's folder, in the palette over the view.
// The search reads through the pane the view came from, so it finds on that
// pane's machine only.
func (m *OS) FilesFind() tea.Cmd {
	s := m.filesCur()
	root := cmp.Or(s.Dir, s.want)
	paneHost := m.AttachedHost
	if w := m.windowByID(m.explorer.origin); w != nil && w.Host != "" {
		paneHost = w.Host
	}
	if s.host != paneHost || root == "" || root == "~" {
		m.ShowNotification("Find works in the folders of the pane's machine. Go there first.", "info", m.Settings.NotificationDuration)
		return nil
	}
	return m.openFileSearchAt(root, m.explorer.origin, true)
}

// FilesToggleHidden shows or hides the names that start with a dot.
func (m *OS) FilesToggleHidden() {
	e := &m.explorer
	s := m.filesCur()
	en, _, ok := m.filesCursorEntry()
	s.hidden = !s.hidden
	e.hidden = s.hidden
	m.filesRebuild()
	if ok {
		m.filesPick(en.Name)
	}
}

// FilesSort takes the next order: name, size, time. reverse turns the
// order round instead.
func (m *OS) FilesSort(reverse bool) {
	e := &m.explorer
	s := m.filesCur()
	en, _, ok := m.filesCursorEntry()
	if reverse {
		s.reverse = !s.reverse
	} else {
		s.sort = (s.sort + 1) % 3
	}
	e.sort, e.reverse = s.sort, s.reverse
	m.filesRebuild()
	if ok {
		m.filesPick(en.Name)
	}
}

// FilesStartPrompt opens the filter line or the go to line.
func (m *OS) FilesStartPrompt(goTo bool) {
	e := &m.explorer
	e.prompt, e.input = filesPromptFilter, m.filesCur().filter
	if goTo {
		e.prompt, e.input = filesPromptGoTo, ""
	}
	e.gen++
}

// FilesPromptType adds text to the line being typed. The filter filters as
// it is typed.
func (m *OS) FilesPromptType(s string) {
	e := &m.explorer
	e.input += s
	m.filesPromptChanged()
}

// FilesPromptBackspace takes the last character off the line.
func (m *OS) FilesPromptBackspace() {
	e := &m.explorer
	if e.input == "" {
		return
	}
	r := []rune(e.input)
	e.input = string(r[:len(r)-1])
	m.filesPromptChanged()
}

func (m *OS) filesPromptChanged() {
	e := &m.explorer
	if e.prompt == filesPromptFilter {
		s := m.filesCur()
		s.filter = e.input
		s.cursor = 0
		m.filesRebuild()
	}
	e.gen++
}

// FilesPromptCancel drops the line. A filter goes with it.
func (m *OS) FilesPromptCancel() {
	e := &m.explorer
	if e.prompt == filesPromptFilter {
		en, _, ok := m.filesCursorEntry()
		m.filesCur().filter = ""
		m.filesRebuild()
		if ok {
			m.filesPick(en.Name)
		}
	}
	e.prompt, e.input, e.renaming = filesNoPrompt, "", ""
	e.gen++
}

// FilesPromptSubmit ends the line. A filter stays in effect; go to goes.
func (m *OS) FilesPromptSubmit() tea.Cmd {
	e := &m.explorer
	p, text := e.prompt, strings.TrimSpace(e.input)
	e.prompt, e.input = filesNoPrompt, ""
	e.gen++
	if p != filesPromptGoTo && p != filesPromptFilter {
		return m.filesSubmitChange(p, text)
	}
	if p != filesPromptGoTo || text == "" {
		return nil
	}
	t := m.filesTabCur()
	host, dir := filesParseGoTo(text, t.cur().host)
	if host != t.cur().host {
		t.sides[t.focus] = m.newFilesSide(host)
	}
	return m.filesRead(dir, "")
}

func filesParseGoTo(text, host string) (string, string) {
	h, p, ok := strings.Cut(text, ":")
	if !ok || len(h) == 1 || strings.ContainsAny(h, "/\\~") {
		return host, text
	}
	if h == "local" || h == localHostName() {
		h = ""
	}
	if p == "" {
		p = "~"
	}
	return h, p
}

// FilesEscape clears the line or the filter first, then quick look, and
// closes the view when there is nothing left to clear.
func (m *OS) FilesEscape() {
	e := &m.explorer
	switch {
	case e.prompt != filesNoPrompt:
		m.FilesPromptCancel()
	case m.filesClearMarks(m.filesCur()):
	case m.filesCur().filter != "":
		en, _, ok := m.filesCursorEntry()
		m.filesCur().filter = ""
		m.filesRebuild()
		if ok {
			m.filesPick(en.Name)
		}
	case e.look:
		m.FilesToggleLook()
	default:
		m.CloseFilesView()
	}
}

func (m *OS) filesSideMachine() (string, bool) { return m.filesMachineOf(m.filesCur()) }

func (m *OS) filesMachineOf(s *filesSide) (string, bool) {
	host := s.host
	if host == "" {
		host = m.AttachedHost
	}
	if host == "" {
		return thisMachineShort(), true
	}
	return host, false
}

func (m *OS) filesCopyPath(full string) string {
	if name, here := m.filesSideMachine(); !here {
		return name + ":" + full
	}
	return full
}

// FilesCopyPath copies the path of the row under the cursor.
func (m *OS) FilesCopyPath() tea.Cmd {
	en, _, ok := m.filesCursorEntry()
	if !ok {
		return nil
	}
	return m.copyFilePath(m.filesCopyPath(m.filesJoin(en.Name)))
}

// FilesInsertPath types the path of the row under the cursor into the pane
// the view was opened from, and goes back to that pane.
func (m *OS) FilesInsertPath() {
	en, _, ok := m.filesCursorEntry()
	if !ok {
		return
	}
	w := m.windowByID(m.explorer.origin)
	if w == nil {
		m.ShowNotification("The pane the view came from is gone.", "warning", m.Settings.NotificationDuration)
		return
	}
	src := dropSource{Path: m.filesJoin(en.Name), Name: en.Name, Dir: en.Dir}
	if name, here := m.filesSideMachine(); !here && m.filesCur().host != "" && m.filesCur().host != w.Host {
		src.Host = name
	}
	verdict := m.judgeDrop(w, src)
	if verdict.Refusal == "" {
		m.CloseFilesView()
	}
	m.deliverDrop(verdict, src, false)
}

// FilesEdit opens the file under the cursor in an editor pane on its
// machine, as the rail's edit does. A folder is gone into instead.
func (m *OS) FilesEdit() tea.Cmd {
	en, _, ok := m.filesCursorEntry()
	if !ok {
		return nil
	}
	if en.Dir {
		return m.filesRead(m.filesJoin(en.Name), "")
	}
	full := m.filesJoin(en.Name)
	editor := m.Settings.SidebarEditor
	host := m.filesCur().host
	if host != "" || m.AttachedHost != "" {
		other := host != "" && host != m.AttachedHost
		msg := remoteEditTarget(full, editor, false, other)
		if msg.Note == "" {
			m.CloseFilesView()
		}
		return m.handleFileEdit(msg)
	}
	return func() tea.Msg { return filesEditMsg{inspectEditTarget(full, editor)} }
}

type filesEditMsg struct{ fileEditMsg }

// HandleFilesEdit opens the editor pane the view asked for.
func (m *OS) HandleFilesEdit(msg filesEditMsg) tea.Cmd {
	if msg.Note == "" {
		m.CloseFilesView()
	}
	return m.handleFileEdit(msg.fileEditMsg)
}

// FilesOpenSystem opens the row under the cursor with a program on the
// desktop. A file on another machine is offered as a copy first, as in the
// rail.
func (m *OS) FilesOpenSystem() tea.Cmd {
	en, _, ok := m.filesCursorEntry()
	if !ok {
		return nil
	}
	full := m.filesJoin(en.Name)
	if m.IsRemoteClient() {
		m.ShowNotification("tuios did not open the file. This client is remote.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	if name, here := m.filesSideMachine(); !here {
		ask := farOpenAsk{host: name, path: full, name: en.Name, dir: en.Dir}
		m.offerFarOpen(ask, m.farOpenOfferText(ask))
		return nil
	}
	var rules config.FilesConfig
	if m.UserConfig != nil {
		rules = m.UserConfig.Files
	}
	return func() tea.Msg { return startFileOpener(full, rules) }
}

// FilesToggleLook shows quick look beside the list, or takes it away.
func (m *OS) FilesToggleLook() tea.Cmd {
	e := &m.explorer
	e.gen++
	if e.look {
		e.look = false
		if m.quickLook.open && m.quickLook.files {
			m.dropQuickLook()
		}
		return nil
	}
	e.look = true
	if m.quickLook.open {
		m.dropQuickLook()
	}
	m.quickLook.open, m.quickLook.files = true, true
	t, ok := m.filesLookTarget()
	if !ok {
		return nil
	}
	return m.quickLookShow(t)
}

func (m *OS) filesLookTarget() (quickLookTarget, bool) {
	en, _, ok := m.filesCursorEntry()
	if !ok {
		return quickLookTarget{}, false
	}
	t := quickLookTarget{path: m.filesJoin(en.Name), name: en.Name, dir: en.Dir}
	host := m.filesCur().host
	switch {
	case host != "" && m.AttachedHost != "" && host != m.AttachedHost:
		t.refuse = "tuios cannot show a file on a host that you reach through another host."
	case host != "":
		t.host = host
	case m.AttachedHost != "":
		t.host = m.AttachedHost
	}
	return t, true
}

func readListingDetails(call func(host, verb string, params map[string]any) (json.RawMessage, error), host, dir string) (fileListing, []session.FileInfo, string, filesAccess) {
	if call == nil {
		l, infos, home := readLocalDetails(dir)
		return l, infos, home, filesAccess{}
	}
	raw, err := call(host, "file-list", map[string]any{"dir": dir, "limit": fileListPage, "hidden": true})
	if err != nil {
		return fileListing{Dir: dir, Err: filesReadError(host, err)}, nil, "", filesAccess{}
	}
	var reply struct {
		Dir     string             `json:"dir"`
		Entries []session.FileInfo `json:"entries"`
		Total   int                `json:"total"`
		Capped  bool               `json:"capped"`
		Home    string             `json:"home"`
		filesAccessReply
	}
	if err := jsonx.Unmarshal(raw, &reply); err != nil {
		return fileListing{Dir: dir, Err: "tuios could not read the answer."}, nil, "", filesAccess{}
	}
	l := fileListing{Dir: cmp.Or(reply.Dir, dir), Capped: reply.Capped || reply.Total > len(reply.Entries)}
	l.Entries = make([]fileEntry, len(reply.Entries))
	for i, in := range reply.Entries {
		isDir := in.Kind == "dir"
		l.Entries[i] = fileEntry{Name: in.Name, Dir: isDir, Icon: fileIconFor(in.Name, isDir)}
	}
	return l, reply.Entries, reply.Home, reply.accessOf()
}

const fileListPage = 5000

func readLocalDetails(dir string) (fileListing, []session.FileInfo, string) {
	home, _ := os.UserHomeDir()
	full := pathroot.ExpandHome(dir)
	l := readListing(nil, "", "", full, true, 0, false)
	if l.Err != "" {
		return l, nil, home
	}
	names := make([]string, len(l.Entries))
	for i, en := range l.Entries {
		names[i] = en.Name
	}
	got := session.StatNames(full, names, nil)
	by := make(map[string]session.FileInfo, len(got))
	for _, in := range got {
		by[in.Name] = in
	}
	infos := make([]session.FileInfo, len(names))
	for i, n := range names {
		infos[i] = by[n]
	}
	return l, infos, home
}

func filesReadError(host string, err error) string {
	if host == "" {
		return verbErrText(err)
	}
	return host + " could not list it: " + verbErrText(err)
}
