package app

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/locate"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

const overlayKindLocate = "locate"

// LocateCommand is the remote command tuios locate sends: open, add and end
// a list of locations that a command in a pane printed.
const LocateCommand = "Locate"

const (
	locateMaxHits     = 10000
	locatePreviewMax  = 2 << 20
	locateLineReadMax = 64 << 10
)

type locateRow struct {
	hit   locate.Hit
	label string
	text  string
}

type locateState struct {
	open     bool
	asking   bool
	list     listnav.State
	source   string
	gen      uint64
	title    string
	cwd      string
	rows     []locateRow
	seen     map[string]bool
	filtered []int
	forQuery string
	stale    bool
	running  bool
	exit     string
	full     bool
	cancel   context.CancelFunc
	preview  locatePreview
	finder   *locateFinder
}

type locatePreview struct {
	hit     string
	key     string
	path    string
	lines   []string
	problem string
	cut     bool
}

type locateFinder struct {
	want  atomic.Pointer[string]
	mu    sync.Mutex
	found map[string]string
}

func (f *locateFinder) load(cwd, hit string) (p locatePreview, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if *f.want.Load() != hit {
		return p, false
	}
	path, ok := f.found[hit]
	if !ok {
		if path, ok = locate.Resolve(cwd, hit); ok {
			f.found[hit] = path
		}
	}
	p = loadLocatePreview(path)
	p.hit = hit
	return p, true
}

type locateFed struct {
	mu    sync.Mutex
	hits  []locate.Hit
	done  bool
	exit  string
	full  bool
	nudge chan struct{}
}

type locateFedMsg struct {
	gen  uint64
	feed *locateFed
}

type locatePreviewMsg struct {
	gen  uint64
	prev locatePreview
}

// LocateOpen reports whether the location picker is open.
func (m *OS) LocateOpen() bool { return m.locate.open }

// LocateAsking reports whether the picker waits for the command to run.
func (m *OS) LocateAsking() bool { return m.locate.open && m.locate.asking }

// LocateRows is how many locations the picker holds, and how many the filter
// shows.
func (m *OS) LocateRows() (all, shown int) {
	return len(m.locate.rows), len(m.locateFiltered())
}

// OpenLocateAsk opens the picker on its command field: the palette entry.
func (m *OS) OpenLocateAsk() {
	if w := m.GetFocusedWindow(); m.AttachedHost != "" || w != nil && !m.paneIsLocal(w) {
		m.ShowNotification("This command runs locally. Select a local pane first.", "warning", m.Settings.NotificationDuration)
		return
	}
	m.resetLocate()
	l := &m.locate
	l.open, l.asking = true, true
	l.cwd = m.locateDir()
	m.raiseOverlay(overlayKindLocate)
}

// CloseLocate puts the picker away and stops a command it runs.
func (m *OS) CloseLocate() {
	m.resetLocate()
}

func (m *OS) resetLocate() {
	l := &m.locate
	if l.cancel != nil {
		l.cancel()
	}
	gen := l.gen + 1
	*l = locateState{gen: gen}
}

func (m *OS) locateDir() string {
	if w := m.GetFocusedWindow(); w != nil {
		if m.paneIsLocal(w) {
			if dir, ok := paneShellDir(w, true); ok {
				return dir
			}
		}
		if dir := m.paneDir(w); dir != "" {
			return dir
		}
	}
	if d, err := os.Getwd(); err == nil {
		return d
	}
	home, _ := os.UserHomeDir()
	return home
}

// RunLocate runs line in dir and shows the locations it prints.
func (m *OS) RunLocate(line, dir string) tea.Cmd {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}
	m.resetLocate()
	l := &m.locate
	l.open, l.title, l.cwd, l.running = true, line, dir, true
	l.seen = map[string]bool{}
	m.raiseOverlay(overlayKindLocate)
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	feed := &locateFed{nudge: make(chan struct{}, 1)}
	go feed.run(ctx, cancel, line, dir)
	return m.listenLocate(l.gen, feed)
}

func (m *OS) listenLocate(gen uint64, feed *locateFed) tea.Cmd {
	stop := m.stopSignal()
	return func() tea.Msg {
		select {
		case <-feed.nudge:
		case <-stop:
			return nil
		}
		return locateFedMsg{gen: gen, feed: feed}
	}
}

func (f *locateFed) run(ctx context.Context, cancel context.CancelFunc, line, dir string) {
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", line)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", line)
	}
	cmd.Dir = dir
	pr, pw, err := os.Pipe()
	if err != nil {
		f.finish(err.Error(), false)
		return
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		_ = pr.Close()
		f.finish("did not start", false)
		return
	}
	full := f.read(pr, cancel)
	_ = pr.Close()
	err = cmd.Wait()
	exit := ""
	var ee *exec.ExitError
	switch {
	case full:
	case errors.As(err, &ee):
		exit = "exit " + strconv.Itoa(ee.ExitCode())
	case err != nil:
		exit = err.Error()
	}
	f.finish(exit, full)
}

func (f *locateFed) read(r io.Reader, cancel context.CancelFunc) (full bool) {
	br := bufio.NewReaderSize(r, 32<<10)
	var p locate.Parser
	count := 0
	for {
		line, err := readLocateLine(br)
		if h, ok := p.Feed(line); ok {
			f.mu.Lock()
			f.hits = append(f.hits, h)
			f.mu.Unlock()
			f.poke()
			if count++; count >= locateMaxHits {
				cancel()
				return true
			}
		}
		if err != nil {
			return false
		}
	}
}

func readLocateLine(br *bufio.Reader) (string, error) {
	var sb strings.Builder
	for {
		chunk, isPrefix, err := br.ReadLine()
		if sb.Len() < locateLineReadMax {
			sb.Write(chunk)
		}
		if err != nil {
			return sb.String(), err
		}
		if !isPrefix {
			return sb.String(), nil
		}
	}
}

func (f *locateFed) finish(exit string, full bool) {
	f.mu.Lock()
	f.done, f.exit, f.full = true, exit, full
	f.mu.Unlock()
	f.poke()
}

func (f *locateFed) poke() {
	select {
	case f.nudge <- struct{}{}:
	default:
	}
}

func (m *OS) locateFed(msg locateFedMsg) tea.Cmd {
	l := &m.locate
	if msg.gen != l.gen || !l.open {
		return nil
	}
	f := msg.feed
	f.mu.Lock()
	hits, done, exit, full := f.hits, f.done, f.exit, f.full
	f.hits = nil
	f.mu.Unlock()
	m.addLocateHits(hits)
	if done {
		l.running, l.exit, l.cancel = false, exit, nil
		l.full = l.full || full
		return m.locatePreviewCmd()
	}
	return batchCmds(m.listenLocate(msg.gen, f), m.locatePreviewCmd())
}

func (m *OS) addLocateHits(hits []locate.Hit) {
	l := &m.locate
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	for _, h := range hits {
		if len(l.rows) >= locateMaxHits {
			l.full = true
			break
		}
		k := h.Key()
		if l.seen[k] {
			continue
		}
		l.seen[k] = true
		label := h.Path + ":" + strconv.Itoa(h.Line)
		if h.Col > 0 {
			label += ":" + strconv.Itoa(h.Col)
		}
		l.rows = append(l.rows, locateRow{hit: h, label: label, text: strings.Join(strings.Fields(h.Text), " ")})
	}
	if len(hits) > 0 {
		l.stale = true
	}
}

func (m *OS) locateFiltered() []int {
	l := &m.locate
	q := strings.TrimSpace(l.list.Query.String())
	if l.asking {
		return nil
	}
	if !l.stale && q == l.forQuery && l.filtered != nil {
		return l.filtered
	}
	l.stale, l.forQuery = false, q
	l.filtered = l.filtered[:0]
	if q == "" {
		for i := range l.rows {
			l.filtered = append(l.filtered, i)
		}
		return l.filtered
	}
	var mt fuzzy.Matcher
	for _, h := range mt.FilterIndex(q, len(l.rows), func(i int) string {
		return l.rows[i].label + " " + l.rows[i].text
	}) {
		l.filtered = append(l.filtered, h.Index)
	}
	return l.filtered
}

func (m *OS) locateCurrent() (locateRow, bool) {
	rows := m.locateFiltered()
	c := m.locate.list.Cursor
	if c < 0 || c >= len(rows) {
		return locateRow{}, false
	}
	return m.locate.rows[rows[c]], true
}

// LocateAccept runs the command the field holds, or opens the location under
// the cursor in the editor.
func (m *OS) LocateAccept() tea.Cmd {
	l := &m.locate
	if l.source == "" && m.AttachedHost != "" {
		m.ShowNotification("These locations are local. Switch to a local session first.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	if l.asking {
		line := strings.TrimSpace(l.list.Query.String())
		if line == "" {
			m.ShowNotification("Type a command first, such as rg -n TODO.", "info", m.Settings.NotificationDuration)
			return nil
		}
		return m.RunLocate(line, l.cwd)
	}
	row, ok := m.locateCurrent()
	if !ok {
		return nil
	}
	path, found := locate.Resolve(l.cwd, row.hit.Path)
	if !found {
		m.ShowNotification("tuios can not find "+printableTitle(row.hit.Path)+" on this machine.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	m.CloseLocate()
	return m.openInEditor(path, row.hit.Line)
}

func (m *OS) locateRerun() tea.Cmd {
	l := &m.locate
	if l.asking || l.source != "" || l.title == "" {
		return nil
	}
	return m.RunLocate(l.title, l.cwd)
}

func locatePicker() *listPicker {
	return &listPicker{
		kind:  overlayKindLocate,
		state: func(m *OS) *listnav.State { return &m.locate.list },
		count: func(m *OS) int { return len(m.locateFiltered()) },
		visible: func(m *OS) int {
			_, rows, _ := m.listOverlayLayout(m.locateOverlay())
			return rows
		},
		keys: func(m *OS, key string) (tea.Cmd, bool) {
			switch key {
			case "ctrl+c":
				m.CloseLocate()
				return nil, true
			case "ctrl+r":
				return m.locateRerun(), true
			}
			return nil, false
		},
		accept:     func(m *OS) tea.Cmd { return m.LocateAccept() },
		moved:      func(m *OS) tea.Cmd { return m.locatePreviewCmd() },
		refiltered: func(m *OS) tea.Cmd { return m.locatePreviewCmd() },
		close: func(m *OS) tea.Cmd {
			m.CloseLocate()
			return nil
		},
		clearKey: true,
	}
}

func (m *OS) locatePreviewCmd() tea.Cmd {
	row, ok := m.locateCurrent()
	if !ok {
		return nil
	}
	l := &m.locate
	hit := row.hit.Path
	if l.preview.hit == hit && l.preview.key != "" {
		return nil
	}
	path := hit
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.cwd, path)
	}
	l.preview = locatePreview{hit: hit, key: "loading", path: path}
	if l.finder == nil {
		l.finder = &locateFinder{found: map[string]string{}}
	}
	l.finder.want.Store(&hit)
	gen, cwd, finder := l.gen, l.cwd, l.finder
	return func() tea.Msg {
		if p, ok := finder.load(cwd, hit); ok {
			return locatePreviewMsg{gen: gen, prev: p}
		}
		return nil
	}
}

func loadLocatePreview(path string) locatePreview {
	p := locatePreview{key: path, path: path}
	f, err := os.Open(path)
	if err != nil {
		p.problem = "tuios can not read " + filepath.Base(path) + "."
		return p
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, locatePreviewMax+1))
	if err != nil {
		p.problem = "tuios can not read " + filepath.Base(path) + "."
		return p
	}
	if len(b) > locatePreviewMax {
		p.cut = true
		b = b[:locatePreviewMax]
	}
	if strings.IndexByte(string(b[:min(len(b), 8000)]), 0) >= 0 {
		p.problem = filepath.Base(path) + " is a binary file."
		return p
	}
	p.lines = strings.Split(strings.ReplaceAll(string(b), "\t", "    "), "\n")
	return p
}

func (m *OS) locatePreviewLoaded(msg locatePreviewMsg) {
	l := &m.locate
	if msg.gen != l.gen || msg.prev.hit != l.preview.hit {
		return
	}
	l.preview = msg.prev
}

func (m *OS) locateRemote(args []string) (map[string]any, tea.Cmd, error) {
	if len(args) < 2 {
		return nil, nil, errors.New("the locate command needs an operation and an id")
	}
	op, id := args[0], args[1]
	l := &m.locate
	switch op {
	case "open":
		if len(args) < 4 {
			return nil, nil, errors.New("the locate open operation needs an id, a folder and a title")
		}
		m.resetLocate()
		l.open, l.source, l.cwd, l.title, l.running = true, id, args[2], args[3], true
		l.seen = map[string]bool{}
		m.raiseOverlay(overlayKindLocate)
		return map[string]any{"open": true, "session": m.SessionName}, nil, nil
	case "add":
		if !l.open || l.source != id {
			return map[string]any{"open": false}, nil, nil
		}
		if len(args) < 3 {
			return nil, nil, errors.New("the locate add operation needs the locations")
		}
		var hits []locate.Hit
		if err := jsonx.Unmarshal([]byte(args[2]), &hits); err != nil {
			return nil, nil, err
		}
		m.addLocateHits(hits)
		return map[string]any{"open": true, "full": l.full}, m.locatePreviewCmd(), nil
	case "end":
		if !l.open || l.source != id {
			return map[string]any{"open": false}, nil, nil
		}
		l.running = false
		if len(args) > 2 {
			l.exit = args[2]
		}
		return map[string]any{"open": true}, m.locatePreviewCmd(), nil
	}
	return nil, nil, errors.New("the locate command takes open, add or end")
}
