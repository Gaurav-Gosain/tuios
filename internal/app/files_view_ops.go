package app

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/fileops"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

type filesClip struct {
	host, dir string
	local     bool
	names     []string
}

type filesChange struct {
	side      uint64
	host, dir string
	names     []string
	isDir     map[string]bool
}

func filesTargetDirs(entries []fileEntry) map[string]bool {
	dirs := make(map[string]bool, len(entries))
	for _, en := range entries {
		dirs[en.Name] = en.Dir
	}
	return dirs
}

func (c filesChange) lostTarget(list fileListing) bool {
	if list.Err != "" || len(c.isDir) == 0 {
		return false
	}
	left := maps.Clone(c.isDir)
	for _, en := range list.Entries {
		if dir, ok := left[en.Name]; ok && dir != en.Dir {
			return true
		}
		delete(left, en.Name)
		if len(left) == 0 {
			return false
		}
	}
	return !list.Capped
}

func (m *OS) filesStartChange(prompt filesPrompt, input string, entries []fileEntry) {
	e, s := &m.explorer, m.filesCur()
	e.prompt, e.input = prompt, input
	e.change = filesChange{
		side: s.id, host: m.filesHostOf(s), dir: filesSideDir(s),
		names: filesNames(entries), isDir: filesTargetDirs(entries),
	}
	e.gen++
}

type filesUndo struct {
	kind   string
	pairs  [][2]string
	info   []string
	at     []fileStamp
	folder os.FileInfo
	far    bool
	host   string
}

type fileStamp struct {
	size  int64
	mtime time.Time
}

func stampOf(p string) fileStamp {
	fi, err := os.Lstat(p)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{size: fi.Size(), mtime: fi.ModTime()}
}

type filesOpMsg struct {
	note, warn string
	undo       *filesUndo
	undone     bool
	host       string
	dirs       []string
}

func (m *OS) filesHostOf(s *filesSide) string {
	return s.host
}

func (m *OS) filesLocal(s *filesSide) bool {
	return s.host == ""
}

func (s *filesSide) marked(name string) bool { return s.marks[name] }

func filesTargets(s *filesSide) []fileEntry {
	var out []fileEntry
	if len(s.marks) > 0 {
		for _, i := range s.rows {
			if s.marks[s.Entries[i].Name] {
				out = append(out, s.Entries[i])
			}
		}
		return out
	}
	if en, _, ok := filesSideEntry(s); ok {
		out = append(out, en)
	}
	return out
}

func filesMarkedSize(s *filesSide) (int, int64) {
	if len(s.marks) == 0 {
		return 0, 0
	}
	n, size := 0, int64(0)
	for _, i := range s.rows {
		if s.marks[s.Entries[i].Name] {
			n++
			if i < len(s.infos) {
				size += s.infos[i].Size
			}
		}
	}
	return n, size
}

// FilesMark marks the row under the cursor, or takes the mark off, and
// moves the cursor down.
func (m *OS) FilesMark() {
	s := m.filesCur()
	en, _, ok := filesSideEntry(s)
	if !ok {
		return
	}
	if s.marks == nil {
		s.marks = map[string]bool{}
	}
	if s.marks[en.Name] {
		delete(s.marks, en.Name)
	} else {
		s.marks[en.Name] = true
	}
	m.FilesMove(1)
	m.explorer.gen++
}

// FilesMarkAll marks every row on screen, or none when every one is marked.
func (m *OS) FilesMarkAll() {
	s := m.filesCur()
	if n, _ := filesMarkedSize(s); n == len(s.rows) && n > 0 {
		s.marks = nil
		m.explorer.gen++
		return
	}
	s.marks = map[string]bool{}
	for _, i := range s.rows {
		s.marks[s.Entries[i].Name] = true
	}
	m.explorer.gen++
}

func (m *OS) filesClearMarks(s *filesSide) bool {
	if len(s.marks) == 0 {
		return false
	}
	s.marks = nil
	m.explorer.gen++
	return true
}

func (m *OS) filesOther() *filesSide {
	t := m.filesTabCur()
	if !t.two {
		return nil
	}
	return t.sides[1-t.focus]
}

// FilesCopy copies the targets to the other side's folder, or moves them
// there. With one side it asks where, as : does.
func (m *OS) FilesCopy(move bool) tea.Cmd {
	s := m.filesCur()
	entries := filesTargets(s)
	if len(entries) == 0 {
		return nil
	}
	o := m.filesOther()
	if o != nil && (m.filesRefuseWrite(o) || move && m.filesRefuseWrite(s)) {
		return nil
	}
	if o == nil || filesSideDir(o) == "" {
		prompt := filesPromptCopy
		if move {
			prompt = filesPromptMove
		}
		m.filesStartChange(prompt, "", entries)
		return nil
	}
	m.filesClearMarks(s)
	return m.filesSend(m.filesHostOf(s), filesSideDir(s), m.filesLocal(s), filesNames(entries), m.filesHostOf(o), filesSideDir(o), m.filesLocal(o), move)
}

func filesNames(entries []fileEntry) []string {
	out := make([]string, len(entries))
	for i, en := range entries {
		out[i] = en.Name
	}
	return out
}

func (m *OS) filesSend(srcHost, srcDir string, srcLocal bool, names []string, dstHost, dstDir string, dstLocal bool, move bool) tea.Cmd {
	if srcHost == dstHost && srcDir == dstDir {
		m.ShowNotification("That is the folder they are in.", "info", m.Settings.NotificationDuration)
		return nil
	}
	if srcHost == dstHost {
		if srcLocal && dstLocal {
			return m.filesLocalPaste(srcDir, names, dstDir, move)
		}
		if move {
			return m.filesFarMove(srcHost, srcDir, names, dstDir)
		}
		m.ShowNotification("tuios cannot copy inside another machine yet. m moves there.", "info", m.Settings.NotificationDuration)
		return nil
	}
	job := m.filesNewJob(srcHost, srcDir, names, dstHost, dstDir, move)
	jobID := job.id
	cmds := make([]tea.Cmd, 0, len(names))
	call := m.transferCaller()
	for _, name := range names {
		params := map[string]any{
			"src":      map[string]any{"host": srcHost, "path": filesJoinOn(srcDir, name)},
			"dst":      map[string]any{"host": dstHost, "path": dstDir},
			"place":    "into",
			"conflict": "ask",
			"each":     "ask",
			"move":     move,
		}
		name := name
		cmds = append(cmds, func() tea.Msg {
			raw, err := call("transfer-start", params, transferCallTimeout)
			msg := transferCallMsg{Verb: "transfer-start", Name: name, Err: err}
			if err == nil {
				var row session.TransferRow
				if jsonx.Unmarshal(raw, &row) == nil && row.ID != "" {
					msg.Row = &row
				}
			}
			return filesJobCallMsg{job: jobID, call: msg}
		})
	}
	return tea.Sequence(cmds...)
}

func filesJoinOn(dir, name string) string {
	if strings.Contains(dir, "\\") && !strings.Contains(dir, "/") {
		return dir + "\\" + name
	}
	return path.Join(dir, name)
}

func (m *OS) filesLocalPaste(srcDir string, names []string, dstDir string, move bool) tea.Cmd {
	return func() tea.Msg {
		var renamed int
		undo := &filesUndo{kind: "move"}
		var firstErr error
		done := 0
		for _, name := range names {
			src := filepath.Join(srcDir, name)
			dst, err := fileops.PasteOne(dstDir, src, move, &renamed)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			done++
			undo.pairs = append(undo.pairs, [2]string{src, dst})
			undo.at = append(undo.at, stampOf(dst))
		}
		msg := filesOpMsg{dirs: []string{srcDir, dstDir}}
		verb := "Copied"
		if move {
			verb = "Moved"
			msg.undo = undo
		}
		if done > 0 {
			msg.note = verb + " " + countOf(done, "item") + "."
		}
		if firstErr != nil {
			msg.warn = "tuios could not paste everything: " + fileops.Explain(firstErr)
		}
		return msg
	}
}

func (m *OS) filesFarCall(host, dir, verb string, params map[string]any, note, fail string) tea.Cmd {
	call := m.verbOnHostCaller()
	return func() tea.Msg {
		if _, err := call(host, verb, params); err != nil {
			return filesOpMsg{warn: fail + verbErrText(err)}
		}
		return filesOpMsg{note: note, host: host, dirs: []string{dir}}
	}
}

func (m *OS) filesFarMove(host, srcDir string, names []string, dstDir string) tea.Cmd {
	call := m.verbOnHostCaller()
	return func() tea.Msg {
		done := 0
		var firstErr error
		for _, name := range names {
			_, err := call(host, "file-rename", map[string]any{"from": filesJoinOn(srcDir, name), "to": filesJoinOn(dstDir, name)})
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			done++
		}
		msg := filesOpMsg{host: host, dirs: []string{srcDir, dstDir}}
		if done > 0 {
			msg.note = "Moved " + countOf(done, "item") + " on " + host + "."
		}
		if firstErr != nil {
			msg.warn = "tuios could not move everything: " + verbErrText(firstErr)
		}
		return msg
	}
}

// FilesYank takes the targets for a paste.
func (m *OS) FilesYank() {
	s := m.filesCur()
	names := filesNames(filesTargets(s))
	if len(names) == 0 {
		return
	}
	m.explorer.clip = &filesClip{host: m.filesHostOf(s), dir: filesSideDir(s), local: m.filesLocal(s), names: names}
	m.filesClearMarks(s)
	m.ShowNotification("Took "+countOf(len(names), "item")+". p pastes a copy here, P moves them here.", "info", m.Settings.NotificationDuration)
}

// FilesPaste pastes what y took into the side with the keys: a copy, or
// with move the items themselves.
func (m *OS) FilesPaste(move bool) tea.Cmd {
	c := m.explorer.clip
	if c == nil {
		m.ShowNotification("Nothing is taken. y takes the marked rows.", "info", m.Settings.NotificationDuration)
		return nil
	}
	s := m.filesCur()
	if m.filesRefuseWrite(s) {
		return nil
	}
	if move {
		m.explorer.clip = nil
	}
	return m.filesSend(c.host, c.dir, c.local, c.names, m.filesHostOf(s), filesSideDir(s), m.filesLocal(s), move)
}

// FilesRename starts a rename of the row under the cursor, in the row.
func (m *OS) FilesRename() {
	en, _, ok := m.filesCursorEntry()
	if !ok || m.filesRefuseWrite(m.filesCur()) {
		return
	}
	m.filesStartChange(filesPromptRename, en.Name, []fileEntry{en})
}

// FilesNew asks for the name of a new file or folder.
func (m *OS) FilesNew() {
	if m.filesRefuseWrite(m.filesCur()) {
		return
	}
	m.filesStartChange(filesPromptNew, "", nil)
}

func (m *OS) filesChangeMatches(p filesPrompt, change filesChange) bool {
	s := m.filesCur()
	same := p == filesPromptNew
	switch p {
	case filesPromptRename:
		en, _, ok := filesSideEntry(s)
		same = ok && len(change.names) == 1 && en.Name == change.names[0] && en.Dir == change.isDir[en.Name]
	case filesPromptMove, filesPromptCopy:
		current := filesTargets(s)
		same = len(current) == len(change.names) && maps.Equal(change.isDir, filesTargetDirs(current))
	}
	return same && s.id == change.side && m.filesHostOf(s) == change.host && filesSideDir(s) == change.dir
}

func (m *OS) filesSubmitChange(p filesPrompt, text string) tea.Cmd {
	s := m.filesCur()
	dir := filesSideDir(s)
	change := m.explorer.change
	m.explorer.change = filesChange{}
	if !m.filesChangeMatches(p, change) {
		m.ShowNotification("The selection changed. Check the folder and try again.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	switch p {
	case filesPromptRename:
		old := change.names[0]
		if text == "" || text == old {
			return nil
		}
		if m.filesLocal(s) {
			return func() tea.Msg {
				said, err := fileops.Rename(dir, old, text)
				if err != nil {
					return filesOpMsg{warn: "tuios could not rename " + old + ": " + fileops.Explain(err)}
				}
				from, to := filepath.Join(dir, old), filepath.Join(dir, filepath.Clean(text))
				return filesOpMsg{note: said + ".", dirs: []string{dir},
					undo: &filesUndo{kind: "rename", pairs: [][2]string{{from, to}}, at: []fileStamp{stampOf(to)}}}
			}
		}
		return m.filesFarCall(m.filesHostOf(s), dir, "file-rename", map[string]any{"from": filesJoinOn(dir, old), "to": filesJoinOn(dir, text)},
			"Renamed "+old+".", "tuios could not rename "+old+": ")
	case filesPromptNew:
		if text == "" {
			return nil
		}
		folder := strings.HasSuffix(text, "/")
		if m.filesLocal(s) {
			return func() tea.Msg {
				said, err := fileops.Create(dir, text)
				if err != nil {
					return filesOpMsg{warn: "tuios could not make " + text + ": " + fileops.Explain(err)}
				}
				msg := filesOpMsg{note: said + ".", dirs: []string{dir}}
				if folder {
					made := filepath.Join(dir, filepath.Clean(strings.TrimSuffix(text, "/")))
					msg.undo = &filesUndo{kind: "mkdir", pairs: [][2]string{{made, made}}}
					if f, err := os.Open(made); err == nil {
						msg.undo.folder, _ = f.Stat()
						_ = f.Close()
					}
				}
				return msg
			}
		}
		if !folder {
			m.ShowNotification("tuios can make a folder on another machine, not a file. End the name with /.", "info", m.Settings.NotificationDuration)
			return nil
		}
		return m.filesFarCall(m.filesHostOf(s), dir, "file-mkdir", map[string]any{"path": filesJoinOn(dir, strings.TrimSuffix(text, "/"))},
			"Made "+text+".", "tuios could not make "+text+": ")
	case filesPromptCopy, filesPromptMove:
		if text == "" {
			return nil
		}
		host, to := filesParseGoTo(text, s.host)
		names := change.names
		m.filesClearMarks(s)
		local := host == ""
		if local {
			to = expandHomeLocal(to)
		}
		return m.filesSend(m.filesHostOf(s), dir, m.filesLocal(s), names, host, to, local, p == filesPromptMove)
	}
	return nil
}

func expandHomeLocal(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

// FilesTrash moves the targets to this machine's trash.
func (m *OS) FilesTrash() tea.Cmd {
	s := m.filesCur()
	targets := filesTargets(s)
	if len(targets) == 0 {
		return nil
	}
	if m.filesRefuseWrite(s) {
		return nil
	}
	if !m.filesLocal(s) {
		host := m.filesHostOf(s)
		names := filesNames(targets)
		m.filesClearMarks(s)
		return m.filesFarTrash(host, filesSideDir(s), names)
	}
	if !trashAvailable() {
		m.ShowNotification("This machine has no trash tuios can use.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	dir := filesSideDir(s)
	paths := make([]string, len(targets))
	for i, en := range targets {
		paths[i] = filepath.Join(dir, en.Name)
	}
	m.filesClearMarks(s)
	return func() tea.Msg {
		got, err := trashPathsUndoable(paths, time.Now())
		msg := filesOpMsg{dirs: []string{dir}}
		if len(got) > 0 {
			u := &filesUndo{kind: "trash"}
			for _, g := range got {
				u.pairs = append(u.pairs, [2]string{g.From, g.File})
				u.info = append(u.info, g.Info)
				u.at = append(u.at, stampOf(g.File))
			}
			msg.undo = u
			msg.note = "Moved " + countOf(len(got), "item") + " to the trash. u brings them back."
		}
		if err != nil {
			msg.warn = "tuios could not trash everything: " + fileops.ExplainTrash(err)
		}
		return msg
	}
}

const filesUndoMax = 50

// FilesUndo takes back the last change, newest first.
func (m *OS) FilesUndo() tea.Cmd {
	e := &m.explorer
	if len(e.undo) == 0 {
		m.ShowNotification("Nothing to undo.", "info", m.Settings.NotificationDuration)
		return nil
	}
	u := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	if u.far {
		return m.undoFarTrash(u)
	}
	return func() tea.Msg { return undoFilesChange(u) }
}

var beforeUndoMove func(dst string)

func undoFilesChange(u filesUndo) filesOpMsg {
	msg := filesOpMsg{undone: true}
	for i, p := range u.pairs {
		msg.dirs = append(msg.dirs, filepath.Dir(p[0]), filepath.Dir(p[1]))
		if u.kind != "mkdir" && i < len(u.at) && stampOf(p[1]) != u.at[i] {
			msg.warn = filepath.Base(p[1]) + " changed since, so tuios left it as it is."
			continue
		}
		current, err := os.Lstat(p[0])
		if u.kind == "mkdir" {
			if err != nil || !current.IsDir() || u.folder == nil || !os.SameFile(u.folder, current) {
				msg.warn = "tuios could not verify the original folder. Check " + filepath.Base(p[0]) + "."
				continue
			}
		} else if err == nil {
			msg.warn = "A new " + filepath.Base(p[0]) + " is there now, so tuios left the old one where it is."
			continue
		}
		if beforeUndoMove != nil {
			beforeUndoMove(p[0])
		}
		switch u.kind {
		case "rename", "move":
			err = fileops.MoveNoReplace(p[1], p[0])
		case "trash":
			if err = fileops.RenameNoReplace(p[1], p[0]); err == nil && i < len(u.info) {
				_ = os.Remove(u.info[i])
			}
		case "mkdir":
			if err = syscall.Rmdir(p[0]); err != nil {
				msg.warn = "tuios could not remove " + filepath.Base(p[0]) + ". Check that the folder is empty."
				continue
			}
		}
		if errors.Is(err, fs.ErrExist) {
			msg.warn = "A new " + filepath.Base(p[0]) + " is there now, so tuios left the old one where it is."
			continue
		}
		if err != nil {
			msg.warn = "tuios could not undo it: " + fileops.Explain(err)
		}
	}
	if msg.warn == "" {
		msg.note = map[string]string{"rename": "The rename is undone.", "move": "The move is undone.",
			"trash": "Brought it back from the trash.", "mkdir": "The new folder is gone."}[u.kind]
	}
	return msg
}

// HandleFilesOp shows how a change went, keeps it for u, and reads the
// folders it touched again.
func (m *OS) HandleFilesOp(msg filesOpMsg) tea.Cmd {
	e := &m.explorer
	if msg.undo != nil && !msg.undone && len(msg.undo.pairs) > 0 {
		e.undo = append(e.undo, *msg.undo)
		if len(e.undo) > filesUndoMax {
			e.undo = e.undo[len(e.undo)-filesUndoMax:]
		}
	}
	switch {
	case msg.warn != "":
		m.ShowNotification(msg.warn, "warning", m.Settings.NotificationDuration)
	case msg.note != "":
		m.ShowNotification(msg.note, "success", m.Settings.NotificationDuration)
	}
	return m.filesRereadDirs(msg.host, msg.dirs)
}

func (m *OS) filesRereadDirs(host string, dirs []string) tea.Cmd {
	if !m.explorer.open {
		return nil
	}
	var cmds []tea.Cmd
	for _, t := range m.explorer.tabs {
		for _, s := range t.sides {
			if s == nil || m.filesHostOf(s) != host {
				continue
			}
			for _, d := range dirs {
				if d != "" && s.isDir(d) {
					if s.loading && s.want != "" && !s.isDir(s.want) {
						s.refreshOnError = true
						break
					}
					pick := ""
					if s.loading && s.isDir(s.want) {
						pick = s.pick
					}
					cmds = append(cmds, m.filesReadSide(s, filesSideDir(s), pick))
					break
				}
			}
		}
	}
	return batchCmds(cmds...)
}

func (m *OS) filesTransferLanded(row session.TransferRow) tea.Cmd {
	if !m.explorer.open || !transferEnded(row.State) {
		return nil
	}
	return batchCmds(m.filesRereadDirs(row.Dst.Host, []string{row.Dst.Path, path.Dir(row.Dst.Path)}),
		m.filesRereadDirs(row.Src.Host, []string{path.Dir(row.Src.Path)}))
}

func (m *OS) filesArrivals(s *filesSide) []session.TransferRow {
	host, now := m.filesHostOf(s), time.Now()
	var rows []session.TransferRow
	latest := make(map[string]int)
	clear(s.landed)
	for _, r := range m.transfers.rows {
		if r.Dst.Host != host || r.State == "cancelled" || r.State == "failed" {
			continue
		}
		r.Name = s.arrivalName(r)
		if r.Name == "" {
			continue
		}
		if r.State == "done" {
			if age := now.Sub(time.UnixMilli(r.Ended)); age < 0 || age >= filesLandedFor {
				continue
			}
			if i, ok := latest[r.Name]; ok {
				if r.Ended > rows[i].Ended || r.Ended == rows[i].Ended && (!r.Verified || filesCopyResult(r) != "done") {
					rows[i] = r
				}
				continue
			}
			latest[r.Name] = len(rows)
		}
		rows = append(rows, r)
	}
	out := rows[:0]
	for _, r := range rows {
		if r.State == "done" {
			if filesCopyResult(r) != "done" || !r.Verified && r.FilesDone == 0 {
				continue
			}
			if i := slices.IndexFunc(s.Entries, func(e fileEntry) bool { return e.Name == r.Name }); i >= 0 {
				if r.Verified && s.matchesArrival(i, r) {
					if s.landed == nil {
						s.landed = make(map[string]time.Time)
					}
					s.landed[r.Name] = time.UnixMilli(r.Ended)
				}
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

func (m *OS) filesSettleLanded(s *filesSide) tea.Cmd {
	dir := filesSideDir(s)
	missing := slices.ContainsFunc(m.filesArrivals(s), func(r session.TransferRow) bool { return r.State == "done" })
	if !missing || s.settle >= filesSettleReads {
		s.settle = 0
		return nil
	}
	s.settle++
	return m.filesReadSideAfter(s, dir, "", filesSettleWait)
}

const (
	filesLandedFor   = 5 * time.Second
	filesSettleReads = 5
	filesSettleWait  = 400 * time.Millisecond
)

func (s *filesSide) arrivalName(r session.TransferRow) string {
	p := cmp.Or(r.Final, r.Target)
	if p == "" {
		if s.isDir(r.Dst.Path) || s.isDir(path.Dir(r.Dst.Path)) && path.Base(r.Dst.Path) == r.Name {
			return r.Name
		}
		return ""
	}
	dir, name := path.Dir(p), path.Base(p)
	if i := strings.LastIndexByte(p, '\\'); i >= 2 && p[1] == ':' && !strings.Contains(p, "/") {
		dir, name = p[:max(3, i)], p[i+1:]
	}
	if s.isDir(dir) || r.Target != "" && s.isDir(path.Dir(r.Target)) {
		return name
	}
	return ""
}

func (s *filesSide) isDir(dir string) bool {
	want := filesSideDir(s)
	if dir == "" || want == "" {
		return false
	}
	if filepath.Clean(dir) == filepath.Clean(want) {
		return true
	}
	d, w := path.Clean(dir), path.Clean(want)
	return s.home != "" && (d == s.short(w) || s.short(d) == s.short(w))
}

func (s *filesSide) matchesArrival(i int, r session.TransferRow) bool {
	if r.Kind == "" {
		return true
	}
	if s.Entries[i].Dir != (r.Kind == "dir") {
		return false
	}
	if i >= len(s.infos) || s.infos[i].Kind == "" {
		return true
	}
	in := s.infos[i]
	return in.Kind == r.Kind && (r.Kind != "file" || in.Size == r.Size)
}

func filesSizeText(n int64) string { return units.Bytes(n) }

func (m *OS) filesShortOn(host, dir string) string {
	for _, t := range m.explorer.tabs {
		for _, s := range t.sides {
			if s != nil && s.home != "" && m.filesHostOf(s) == host {
				return s.short(dir)
			}
		}
	}
	if host == "" && m.AttachedHost == "" {
		return shortenHome(dir)
	}
	return dir
}
