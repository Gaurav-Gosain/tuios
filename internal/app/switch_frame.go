package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/adrg/xdg"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

type switchFrame struct {
	text       string
	x, y, w, h int
	rw, rh     int
	panes      []string
	at         time.Time
}

type switchFrames struct {
	byKey   map[string]*switchFrame
	preview *switchFrame
	layer   *lipgloss.Layer
	queue   bool
	keys    []tea.KeyPressMsg
}

const (
	switchFrameKeep = 32
	switchKeysMax   = 256
)

func switchFrameKey(host, name string) string {
	if host == "" {
		host = federation.LocalHostName
	}
	return host + "\x00" + name
}

func (m *OS) beginSwitch(host, name string) {
	fs := &m.switchFrames
	m.captureSwitchFrame()
	fs.preview, fs.layer = nil, nil
	fs.queue, fs.keys = true, nil
	if f := m.switchFrameOf(switchFrameKey(host, name)); f != nil && m.switchFrameFits(f) {
		fs.preview = f
	}
	m.MarkAllDirty()
	m.frameRowsAll = true
}

func (m *OS) endSwitch(landed bool) {
	fs := &m.switchFrames
	if !fs.queue && fs.preview == nil {
		return
	}
	had := fs.preview != nil
	fs.preview, fs.layer, fs.queue = nil, nil, false
	if !landed {
		fs.keys = nil
	}
	if had {
		m.MarkAllDirty()
		m.frameRowsAll = true
	}
}

func (m *OS) switchPreviewOn() bool { return m.switchFrames.preview != nil }

// QueueSwitchKey keeps a key typed for a pane while a switch is in flight and
// reports whether it did.
func (m *OS) QueueSwitchKey(k tea.KeyPressMsg) bool {
	fs := &m.switchFrames
	if !fs.queue {
		return false
	}
	if len(fs.keys) < switchKeysMax {
		fs.keys = append(fs.keys, k)
	}
	return true
}

func (m *OS) takeSwitchKeys() tea.Cmd {
	keys := m.switchFrames.keys
	m.switchFrames.keys = nil
	if len(keys) == 0 || m.switchFrames.queue {
		return nil
	}
	cmds := make([]tea.Cmd, len(keys))
	for i, k := range keys {
		cmds[i] = func() tea.Msg { return k }
	}
	return tea.Sequence(cmds...)
}

func (m *OS) switchFrameFits(f *switchFrame) bool {
	return f.rw == m.GetRenderWidth() && f.rh == m.GetRenderHeight() &&
		f.x == m.GetLeftMargin() && f.y == m.GetTopMargin() &&
		f.w == m.GetContentWidth() && f.h == m.GetUsableHeight()
}

func (m *OS) switchFrameScreens(host, name string) []string {
	if f := m.switchFrames.byKey[switchFrameKey(host, name)]; f != nil {
		return slices.Clone(f.panes)
	}
	return nil
}

func (m *OS) captureSwitchFrame() {
	if m.SessionName == "" || len(m.Windows) == 0 || m.switchPreviewOn() {
		return
	}
	x, y, w, h := m.GetLeftMargin(), m.GetTopMargin(), m.GetContentWidth(), m.GetUsableHeight()
	rw, rh := m.GetRenderWidth(), m.GetRenderHeight()
	if w < 1 || h < 1 {
		return
	}
	var panes []string
	for _, win := range m.Windows {
		if win.Workspace == m.CurrentWorkspace && !win.Minimized && win.DaemonMode && win.PTYID != "" {
			panes = append(panes, win.PTYID)
		}
	}
	if len(panes) == 0 {
		return
	}
	m.MarkAllDirty()
	lines := strings.Split(m.GetCanvas(false).Render(), "\n")
	m.MarkAllDirty()
	m.frameRowsAll = true
	out := make([]string, 0, h)
	for row := y; row < y+h; row++ {
		line := ""
		if row < len(lines) {
			line = ansi.Cut(lines[row], x, x+w)
		}
		out = append(out, line)
	}
	f := &switchFrame{text: strings.Join(out, "\n"), x: x, y: y, w: w, h: h, rw: rw, rh: rh, panes: panes, at: time.Now()}
	key := switchFrameKey(m.attachedMachine(), m.SessionName)
	if m.switchFrames.byKey == nil {
		m.switchFrames.byKey = make(map[string]*switchFrame)
	}
	m.switchFrames.byKey[key] = f
	m.pruneSwitchFrames()
	if m.keepsSwitchFrames() {
		go saveSwitchFrame(key, f)
	}
}

func (m *OS) pruneSwitchFrames() {
	fs := &m.switchFrames
	for len(fs.byKey) > switchFrameKeep {
		oldest, at := "", time.Time{}
		for k, f := range fs.byKey {
			if oldest == "" || f.at.Before(at) {
				oldest, at = k, f.at
			}
		}
		delete(fs.byKey, oldest)
	}
}

func (m *OS) switchPreviewLayer() *lipgloss.Layer {
	fs := &m.switchFrames
	if fs.layer == nil {
		f := fs.preview
		fs.layer = lipgloss.NewLayer(f.text).X(f.x).Y(f.y).Z(0).ID("switch-preview")
	}
	return fs.layer
}

func (m *OS) switchFrameOf(key string) *switchFrame {
	if f := m.switchFrames.byKey[key]; f != nil {
		return f
	}
	if !m.keepsSwitchFrames() {
		return nil
	}
	f := loadSwitchFrame(key)
	if f == nil {
		return nil
	}
	if m.switchFrames.byKey == nil {
		m.switchFrames.byKey = make(map[string]*switchFrame)
	}
	m.switchFrames.byKey[key] = f
	return f
}

func (m *OS) keepsSwitchFrames() bool {
	return m.DaemonClient != nil && !m.DaemonClient.Served && switchFrameDir() != ""
}

func switchFrameDir() string {
	if xdg.CacheHome == "" {
		return ""
	}
	return filepath.Join(xdg.CacheHome, "tuios", "frames")
}

func switchFramePath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(switchFrameDir(), hex.EncodeToString(sum[:12]))
}

const switchFrameMagic = "tuios-frame 1"

func saveSwitchFrame(key string, f *switchFrame) {
	dir := switchFrameDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	head := fmt.Sprintf("%s %d %d %d %d %d %d %d %s\n%s\n", switchFrameMagic, f.x, f.y, f.w, f.h, f.rw, f.rh, f.at.Unix(), strings.Join(f.panes, ","), key)
	path := switchFramePath(key)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(head+f.text), 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return
	}
	pruneSwitchFrameDir(dir)
}

func pruneSwitchFrameDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= switchFrameKeep {
		return
	}
	type aged struct {
		name string
		at   time.Time
	}
	files := make([]aged, 0, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			files = append(files, aged{e.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(files, func(a, b aged) int { return b.at.Compare(a.at) })
	for _, f := range files[min(switchFrameKeep, len(files)):] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}

func loadSwitchFrame(key string) *switchFrame {
	data, err := os.ReadFile(switchFramePath(key))
	if err != nil {
		return nil
	}
	head, rest, ok := strings.Cut(string(data), "\n")
	if !ok {
		return nil
	}
	storedKey, text, ok := strings.Cut(rest, "\n")
	if !ok || storedKey != key {
		return nil
	}
	var magic1, magic2 string
	var unix int64
	var panes string
	f := &switchFrame{text: text}
	n, _ := fmt.Sscanf(head, "%s %s %d %d %d %d %d %d %d %s", &magic1, &magic2, &f.x, &f.y, &f.w, &f.h, &f.rw, &f.rh, &unix, &panes)
	if n < 9 || magic1+" "+magic2 != switchFrameMagic {
		return nil
	}
	if panes != "" {
		f.panes = strings.Split(panes, ",")
	}
	f.at = time.Unix(unix, 0)
	return f
}
