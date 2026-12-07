package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/capture"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	recordingCastName  = "screen.cast"
	recordingFramesDir = "frames"
	recordingMarksName = "marks.json"
	recordingFolderFmt = "tuios-recording-20060102-150405"

	recordingFrameStart = "\x1b[0m\x1b[H\x1b[2J"
)

const (
	recordingStarted     = "Recording the screen."
	recordingNoRecording = "No screen recording is on."
	recordingWriting     = "The recording stopped. Writing %d frames."
	recordingSaved       = "The recording is saved in %s: %d frames."
	recordingFailed      = "The recording failed: %v"
)

type recordingMark struct {
	Label string  `json:"label"`
	Frame int     `json:"frame"`
	File  string  `json:"file,omitempty"`
	Time  float64 `json:"time"`
}

type recordedPaint struct {
	text   string
	w, h   int
	at     time.Time
	labels []string
}

type screenRecorder struct {
	dir      string
	interval time.Duration
	frames   bool
	start    time.Time
	settings capture.Settings

	mu       sync.Mutex
	seen     string
	queue    []recordedPaint
	sealed   bool
	written  int
	lastT    float64
	cols     int
	rows     int
	marks    []recordingMark
	markSeq  int
	writeErr error

	f    *os.File
	w    *bufio.Writer
	kick chan struct{}
	stop chan struct{}
	done chan struct{}
}

type recordingSavedMsg struct {
	dir     string
	frames  int
	noIcons bool
	err     error
}

// ScreenRecording reports whether a screen recording is on.
func (m *OS) ScreenRecording() bool { return m.screenRec != nil }

// ToggleScreenRecording starts a recording of the screen, or stops the one
// that is on and returns the command that writes its PNG frames.
func (m *OS) ToggleScreenRecording() tea.Cmd {
	if m.screenRec != nil {
		return m.stopScreenRecording()
	}
	if m.learnOff(learnNoteRecord) {
		return nil
	}
	cfg := config.RecordingConfig{}
	if m.UserConfig != nil {
		cfg = m.UserConfig.Recording
	}
	settings := m.screenshotSettings()
	settings.Title = m.Settings.FormatScreenshotTitle(settings.Title, "screen", m.FocusedWindow+1, m.focusedCWD())
	r, err := startScreenRecorder(cfg.ResolveDirectory(), cfg.FramesPerSecond(), cfg.FramesEnabled(),
		m.GetRenderWidth(), m.GetRenderHeight(), settings, time.Now())
	if err != nil {
		m.ShowNotification(fmt.Sprintf(recordingFailed, err), "error", m.Settings.NotificationErrorDuration)
		return nil
	}
	m.screenRec = r
	m.ShowNotification(recordingStarted, "info", m.Settings.NotificationDuration)
	m.MarkAllDirty()
	return nil
}

// MarkScreenRecording names the frame on the screen now. The name goes into
// the cast as a marker and into marks.json with the frame's PNG.
func (m *OS) MarkScreenRecording() {
	if m.screenRec == nil {
		m.ShowNotification(recordingNoRecording, "warning", m.Settings.NotificationDuration)
		return
	}
	label := m.screenRec.mark(time.Now())
	m.ShowNotification(label+" is set.", "info", m.Settings.NotificationDuration)
}

func (m *OS) stopScreenRecording() tea.Cmd {
	r := m.screenRec
	m.screenRec = nil
	m.MarkAllDirty()
	n := r.finish()
	if r.frames {
		m.ShowNotification(fmt.Sprintf(recordingWriting, n), "info", m.Settings.NotificationDuration)
	}
	return func() tea.Msg {
		<-r.done
		return r.save()
	}
}

func (m *OS) handleRecordingSaved(msg recordingSavedMsg) {
	if msg.err != nil {
		m.ShowNotification(fmt.Sprintf(recordingFailed, msg.err), "error", m.Settings.NotificationErrorDuration)
		return
	}
	text := fmt.Sprintf(recordingSaved, filepath.Base(msg.dir), msg.frames)
	if msg.noIcons {
		text += " " + capture.FontFallbackNotice
	}
	m.ShowNotification(text, "success", m.Settings.NotificationDuration)
}

func (m *OS) recordPaint(render func() string) {
	if m.screenRec == nil {
		return
	}
	m.screenRec.paint(render(), m.GetRenderWidth(), m.GetRenderHeight(), time.Now())
}

func (m *OS) screenRecordingBadge() bool {
	if m.screenRec == nil {
		return false
	}
	return m.UserConfig == nil || m.UserConfig.Recording.BadgeEnabled()
}

func startScreenRecorder(parent string, fps int, frames bool, cols, rows int, settings capture.Settings, now time.Time) (*screenRecorder, error) {
	if cols <= 0 || rows <= 0 {
		return nil, errors.New("the screen has no size yet")
	}
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return nil, err
	}
	dir, err := newRecordingFolder(parent, now)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, recordingCastName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	r := &screenRecorder{
		dir: dir, interval: time.Second / time.Duration(max(fps, 1)), frames: frames, start: now,
		settings: settings, cols: cols, rows: rows, f: f, w: bufio.NewWriterSize(f, 256<<10),
		kick: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}),
		lastT: -1,
	}
	header := map[string]any{
		"version":   2,
		"width":     cols,
		"height":    rows,
		"timestamp": now.Unix(),
		"title":     "tuios",
		"env":       map[string]string{"TERM": "xterm-256color"},
	}
	err = r.writeLine(header)
	if err == nil {
		err = r.w.Flush()
	}
	if err != nil {
		_ = f.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	go r.run()
	return r, nil
}

func newRecordingFolder(parent string, now time.Time) (string, error) {
	base := filepath.Join(parent, now.Format(recordingFolderFmt))
	for i := 1; i < 100; i++ {
		dir := base
		if i > 1 {
			dir += "-" + strconv.Itoa(i)
		}
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many recordings started in the same second")
}

func (r *screenRecorder) paint(text string, w, h int, now time.Time) {
	r.mu.Lock()
	if text == r.seen {
		r.mu.Unlock()
		return
	}
	r.seen = text
	p := recordedPaint{text: text, w: w, h: h, at: now}
	if n := len(r.queue); n > 0 && !r.sealed {
		p.labels = r.queue[n-1].labels
		r.queue[n-1] = p
	} else {
		r.queue = append(r.queue, p)
		r.sealed = false
	}
	r.mu.Unlock()
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

func (r *screenRecorder) mark(now time.Time) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.markSeq++
	label := "Mark " + strconv.Itoa(r.markSeq)
	if n := len(r.queue); n > 0 {
		r.queue[n-1].labels = append(r.queue[n-1].labels, label)
		r.sealed = true
		return label
	}
	if r.written == 0 {
		r.queue = append(r.queue, recordedPaint{text: r.seen, w: r.cols, h: r.rows, at: now, labels: []string{label}})
		r.sealed = true
		return label
	}
	r.addMarkLocked(label, r.written, r.lastT)
	return label
}

func (r *screenRecorder) addMarkLocked(label string, frame int, t float64) {
	r.marks = append(r.marks, recordingMark{Label: label, Frame: frame, Time: t})
	if r.writeErr == nil {
		r.writeErr = r.writeLine([]any{t, "m", label})
		if r.writeErr == nil {
			r.writeErr = r.w.Flush()
		}
	}
}

func (r *screenRecorder) finish() int {
	close(r.stop)
	<-r.done
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.written
}

func (r *screenRecorder) run() {
	defer close(r.done)
	var next time.Time
	for {
		select {
		case <-r.kick:
		case <-r.stop:
			r.drain()
			return
		}
		for {
			if wait := time.Until(next); wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
				case <-r.stop:
					timer.Stop()
					r.drain()
					return
				}
			}
			if !r.writeNext() {
				break
			}
			next = time.Now().Add(r.interval)
		}
	}
}

func (r *screenRecorder) drain() {
	for r.writeNext() {
	}
	r.mu.Lock()
	if err := r.w.Flush(); err != nil && r.writeErr == nil {
		r.writeErr = err
	}
	if err := r.f.Close(); err != nil && r.writeErr == nil {
		r.writeErr = err
	}
	r.mu.Unlock()
}

func (r *screenRecorder) writeNext() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queue) == 0 {
		return false
	}
	p := r.queue[0]
	r.queue = r.queue[1:]
	if len(r.queue) == 0 {
		r.sealed = false
	}
	if r.writeErr != nil {
		return true
	}
	t := p.at.Sub(r.start).Seconds()
	if r.lastT >= 0 {
		t = max(t, r.lastT+r.interval.Seconds())
	}
	t = float64(int64(t*1e6)) / 1e6
	if p.w != r.cols || p.h != r.rows {
		r.cols, r.rows = p.w, p.h
		r.writeErr = r.writeLine([]any{t, "r", strconv.Itoa(p.w) + "x" + strconv.Itoa(p.h)})
	}
	if r.writeErr == nil {
		r.writeErr = r.writeLine([]any{t, "o", recordingFrameStart + strings.ReplaceAll(p.text, "\n", "\r\n")})
	}
	r.written++
	r.lastT = t
	for _, label := range p.labels {
		r.addMarkLocked(label, r.written, t)
	}
	if r.writeErr == nil {
		r.writeErr = r.w.Flush()
	}
	return true
}

func (r *screenRecorder) writeLine(v any) error {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = r.w.Write(b)
	return err
}

func (r *screenRecorder) save() recordingSavedMsg {
	r.mu.Lock()
	err, n := r.writeErr, r.written
	marks := append([]recordingMark(nil), r.marks...)
	r.mu.Unlock()
	msg := recordingSavedMsg{dir: r.dir, frames: n, err: err}
	if err != nil {
		return msg
	}
	if r.frames && n > 0 {
		noIcons, err := exportCastFrames(filepath.Join(r.dir, recordingCastName), filepath.Join(r.dir, recordingFramesDir), r.settings)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.noIcons = noIcons
		for i := range marks {
			marks[i].File = filepath.ToSlash(filepath.Join(recordingFramesDir, recordingFrameName(marks[i].Frame)))
		}
	}
	if marks == nil {
		marks = []recordingMark{}
	}
	b, err := json.MarshalIndent(marks, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(r.dir, recordingMarksName), append(b, '\n'), 0o600)
	}
	msg.err = err
	return msg
}

func recordingFrameName(n int) string { return fmt.Sprintf("%06d.png", n) }
