package app

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/framecache"
)

type switchFrame struct {
	text       string
	x, y, w, h int
	rw, rh     int
	panes      []string
	at         time.Time
	gone       atomic.Bool
}

type switchFrames struct {
	listed  map[string]string
	hosts   []string
	byKey   map[string]*switchFrame
	preview *switchFrame
	layer   *lipgloss.Layer
	queue   bool
	keys    []tea.Msg
}

const (
	switchFrameKeep = framecache.Max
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

func (m *OS) switchPreviewOn() bool { return !m.privacy.on && m.switchFrames.preview != nil }

// QueueSwitchInput holds pane keys and pastes in order until the switch finishes.
func (m *OS) QueueSwitchInput(msg tea.Msg) bool {
	fs := &m.switchFrames
	if !fs.queue {
		return false
	}
	if len(fs.keys) < switchKeysMax {
		fs.keys = append(fs.keys, msg)
	}
	return true
}

func (m *OS) takeSwitchKeys() tea.Cmd {
	handler := getInputHandler()
	if handler == nil {
		return nil
	}
	fs := &m.switchFrames
	var cmds []tea.Cmd
	for !fs.queue && len(fs.keys) > 0 {
		msg := fs.keys[0]
		fs.keys = fs.keys[1:]
		_, cmd := handler(msg, m)
		cmds = append(cmds, cmd)
	}
	if len(fs.keys) == 0 {
		fs.keys = nil
	}
	return batchCmds(cmds...)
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
		go saveSwitchFrame(framecache.Dir(), key, f)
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
	if m.DaemonClient == nil || m.DaemonClient.Served {
		return false
	}
	on := m.UserConfig == nil || m.UserConfig.Daemon.PersistScrollback == nil || *m.UserConfig.Daemon.PersistScrollback
	framecache.SetOff(!on)
	return on && framecache.Dir() != ""
}

func (m *OS) forgetSwitchFrame(host, name string) {
	fs := &m.switchFrames
	key := switchFrameKey(host, name)
	if f := fs.byKey[key]; f != nil {
		f.gone.Store(true)
		delete(fs.byKey, key)
	}
	if m.keepsSwitchFrames() {
		host, name, _ = strings.Cut(key, "\x00")
		framecache.Remove(host, name)
	}
}

func (m *OS) keepSwitchFrames(host string, sessions []string) {
	fs := &m.switchFrames
	for key, f := range fs.byKey {
		if h, name, _ := strings.Cut(key, "\x00"); h == host && !slices.Contains(sessions, name) {
			f.gone.Store(true)
			delete(fs.byKey, key)
		}
	}
	sessions = slices.Sorted(slices.Values(sessions))
	listed := strings.Join(sessions, "\x00")
	if last, ok := fs.listed[host]; ok && last == listed {
		return
	}
	if fs.listed == nil {
		fs.listed = make(map[string]string)
	}
	fs.listed[host] = listed
	if m.keepsSwitchFrames() {
		go framecache.KeepSessions(framecache.Dir(), host, sessions)
	}
}

func (m *OS) keepSwitchFrameHosts() {
	if len(m.FederationHosts) == 0 {
		return
	}
	hosts := []string{federation.LocalHostName, m.attachedMachine()}
	for _, h := range m.FederationHosts {
		hosts = append(hosts, h.Name)
		if !h.Listed {
			continue
		}
		names := make([]string, len(h.Sessions))
		for i, s := range h.Sessions {
			names[i] = s.Name
		}
		m.keepSwitchFrames(h.Name, names)
	}
	fs := &m.switchFrames
	for key, f := range fs.byKey {
		if h, _, _ := strings.Cut(key, "\x00"); !slices.Contains(hosts, h) {
			f.gone.Store(true)
			delete(fs.byKey, key)
		}
	}
	if slices.Equal(fs.hosts, hosts) {
		return
	}
	fs.hosts = hosts
	if m.keepsSwitchFrames() {
		go framecache.KeepHosts(framecache.Dir(), hosts)
	}
}

const switchFrameMagic = "tuios-frame 1"

func saveSwitchFrame(dir, key string, f *switchFrame) {
	head := fmt.Sprintf("%s %d %d %d %d %d %d %d %s\n%s\n", switchFrameMagic, f.x, f.y, f.w, f.h, f.rw, f.rh, f.at.Unix(), strings.Join(f.panes, ","), key)
	host, name, _ := strings.Cut(key, "\x00")
	framecache.Save(dir, host, name, []byte(head+f.text), func() bool { return !f.gone.Load() })
}

func loadSwitchFrame(key string) *switchFrame {
	host, name, _ := strings.Cut(key, "\x00")
	data := framecache.Load(host, name)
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
