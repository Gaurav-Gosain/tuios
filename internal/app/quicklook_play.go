package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	quickLookPlayFPS        = 30
	quickLookPlayFPSRemote  = 10
	quickLookPlayFPSCells   = 8
	quickLookPlayCellsFar   = 4
	quickLookPlayFilmFPS    = 15
	quickLookPlayFilmFar    = 8
	quickLookPlayGIFRun     = 12
	quickLookPlayFilmRunSec = 4
	quickLookPlayPx         = 1280
	quickLookPlayPxRemote   = 480
	quickLookPlayAhead      = 3
	quickLookPlayKeepFilm   = 24
	quickLookPlayKeepClip   = 64
	quickLookPlayClipAhead  = 24
)

type quickLookPlay struct {
	target  quickLookTarget
	film    bool
	on      bool
	ticking bool
	gen     int
	frames  []*composer.Image
	delays  []int
	at      int
	startMs int64
	stepMs  int64
	ended   bool
	out     bool
	cancel  context.CancelFunc
	still   *composer.Image
	rawDir  string
	rawW    int
	rawH    int
}

const quickLookRawFormat = "rgb24-file"

type quickLookPlayTick struct{ gen int }

type quickLookPlayMsg struct {
	target    quickLookTarget
	gen       int
	from      int
	frames    []*composer.Image
	delays    []int
	total     int
	ended     bool
	answered  bool
	note      string
	cancelled bool
}

type quickLookPlayReply struct {
	Frames    *[]string `json:"frames"`
	Files     []string  `json:"files"`
	RawW      int       `json:"raw_w"`
	RawH      int       `json:"raw_h"`
	Delays    []int     `json:"delays"`
	FrameFrom int       `json:"frame_from"`
	Pages     int       `json:"pages"`
	Ended     bool      `json:"ended"`
	Note      string    `json:"note"`
}

func quickLookClip(r *quickLookResult) bool {
	return quickLookPaged(r) && r.kind == "image" && quickLookClipExt(strings.ToLower(filepath.Ext(r.target.name)))
}

func quickLookClipExt(ext string) bool { return ext == ".gif" || ext == ".webp" }

func (m *OS) quickLookPlays(r *quickLookResult) bool {
	if r == nil || m.replyPreviewer().Mode() == composer.PreviewText {
		return false
	}
	return quickLookClip(r) || quickLookFilm(r) && !r.older
}

func (ql *quickLookState) playing() bool {
	p := ql.play
	return p != nil && p.on && p.target == ql.target
}

func (ql *quickLookState) playOf() *quickLookPlay {
	if p := ql.play; p != nil && p.target == ql.target {
		return p
	}
	return nil
}

func (m *OS) quickLookPlayFar() bool { return m.quickLook.target.host != "" || m.RemoteClient }

func (m *OS) quickLookPlayMinMs() int {
	fps := quickLookPlayFPS
	cells := m.replyPreviewer().Mode() == composer.PreviewCells
	switch {
	case cells && m.quickLookPlayFar():
		fps = quickLookPlayCellsFar
	case cells:
		fps = quickLookPlayFPSCells
	case m.quickLookPlayFar():
		fps = quickLookPlayFPSRemote
	}
	return 1000 / fps
}

func (m *OS) quickLookPlayFilmFPS() int {
	fps := quickLookPlayFilmFPS
	if m.quickLookPlayFar() {
		fps = quickLookPlayFilmFar
	}
	return min(fps, 1000/m.quickLookPlayMinMs())
}

// QuickLookPlayPause starts the playback of a GIF, a WebP or a film, or pauses it. It
// reports false when the preview shows nothing that plays.
func (m *OS) QuickLookPlayPause() bool {
	ql := &m.quickLook
	r := ql.res
	if !ql.open || r == nil || r.target != ql.target || ql.quickLookOffMain() {
		return false
	}
	if !quickLookClip(r) && !quickLookFilm(r) {
		return false
	}
	if m.replyPreviewer().Mode() == composer.PreviewText {
		ql.status, ql.statusLine = "This terminal cannot draw the frames, so the file cannot play.", true
		return true
	}
	if r.older {
		ql.status, ql.statusLine = "This machine runs an older tuios. It cannot play the file.", true
		return true
	}
	ql.status = ""
	if p := ql.playOf(); p != nil {
		if p.on {
			m.quickLookPlayStop(false)
			return true
		}
		if p.film && p.ended && p.at >= len(p.frames)-1 {
			ql.play = nil
			ql.filmWant = 0
		} else {
			p.on = true
			return true
		}
	}
	p := &quickLookPlay{target: ql.target, film: quickLookFilm(r), on: true, gen: ql.playGen + 1, still: r.img}
	ql.playGen++
	if p.film {
		p.startMs = ql.filmWant
		if p.film && ql.filmWant >= r.durationMs-quickLookFilmEndMs {
			p.startMs = 0
		}
		p.stepMs = int64(1000 / m.quickLookPlayFilmFPS())
	} else {
		p.frames = make([]*composer.Image, r.pages)
		p.delays = make([]int, r.pages)
		p.at = max(ql.pageWant-1, 0)
		if r.img != nil && p.at < len(p.frames) && r.page == ql.pageWant {
			p.frames[p.at] = r.img
		}
	}
	ql.play = p
	return true
}

func (m *OS) quickLookPlayStop(drop bool) {
	ql := &m.quickLook
	p := ql.play
	if p == nil {
		return
	}
	p.on = false
	if r := ql.res; r != nil && r.img != nil && r.img.Format == quickLookRawFormat {
		n := *r
		n.atMs = -1
		ql.res = &n
	}
	if drop {
		if p.cancel != nil {
			p.cancel()
		}
		if dir := p.rawDir; dir != "" {
			time.AfterFunc(2*time.Second, func() { _ = os.RemoveAll(dir) })
		}
		ql.play = nil
		ql.playGen++
	}
}

func (m *OS) quickLookPlayVisible() bool {
	ql := &m.quickLook
	r := ql.res
	return ql.open && r != nil && r.target == ql.target && !ql.quickLookOffMain() &&
		!m.quickLookCovered() && m.ContextMenu == nil && m.HostLooking()
}

func (m *OS) quickLookPlayAfter() tea.Cmd {
	ql := &m.quickLook
	p := ql.play
	if p == nil {
		return nil
	}
	if !ql.open || p.target != ql.target {
		m.quickLookPlayStop(true)
		return nil
	}
	if !p.on {
		return nil
	}
	cmd := m.quickLookPlayRead()
	if !p.ticking && m.quickLookPlayVisible() {
		p.ticking = true
		gen := p.gen
		cmd = batchCmds(cmd, tea.Tick(m.quickLookPlayDelay(p), func(time.Time) tea.Msg { return quickLookPlayTick{gen: gen} }))
	}
	return cmd
}

func (m *OS) quickLookPlayDelay(p *quickLookPlay) time.Duration {
	ms := m.quickLookPlayMinMs()
	if p.at < len(p.delays) {
		ms = max(ms, p.delays[p.at])
	}
	return time.Duration(ms) * time.Millisecond
}

func (m *OS) quickLookPlayRead() tea.Cmd {
	ql := &m.quickLook
	p := ql.play
	if p.out {
		return nil
	}
	from := -1
	count := quickLookPlayGIFRun
	var atMs int64
	raw := p.film && m.quickLookPlayRaw(p)
	if p.film {
		ahead := m.quickLookPlayFilmFPS()
		count = ahead * quickLookPlayFilmRunSec
		if raw {
			ahead = max(ahead/2, 1)
			count = ahead
		}
		if p.ended || len(p.frames)-p.at > ahead {
			return nil
		}
		atMs = p.startMs + int64(len(p.frames))*p.stepMs
		from = len(p.frames)
	} else {
		n := len(p.frames)
		ahead := n
		if n > quickLookPlayKeepClip {
			ahead = quickLookPlayClipAhead
		}
		for k := range ahead {
			if i := (p.at + k) % n; p.frames[i] == nil {
				from = i
				break
			}
		}
		if from < 0 {
			return nil
		}
		count = min(count, n-from)
	}
	t := p.target
	maxPx := min(m.quickLookPlayBoxPx(), quickLookPlayPx)
	if m.quickLookPlayFar() {
		maxPx = min(maxPx, quickLookPlayPxRemote)
	}
	want := session.PreviewWant{MaxPx: maxPx, Frames: count, FrameFrom: from, FPS: m.quickLookPlayFilmFPS()}
	if p.film {
		want.FrameFrom, want.Seek, want.AtMs, want.DurationKnown = 0, true, atMs, true
	}
	if raw {
		want.RawDir, want.RawW, want.RawH = p.rawDir, p.rawW, p.rawH
	}
	var call func(host, verb string, params map[string]any) (json.RawMessage, error)
	if t.host != "" {
		call = m.verbOnHostCaller()
	}
	ctx, cancel := context.WithTimeout(context.Background(), quickLookTimeout)
	p.out, p.cancel = true, cancel
	gen := p.gen
	return func() tea.Msg {
		defer cancel()
		raw, err := quickLookWantReply(ctx, call, t, want)
		msg := quickLookPlayMsg{target: t, gen: gen, from: from, cancelled: errors.Is(ctx.Err(), context.Canceled)}
		if msg.cancelled {
			return msg
		}
		if err != nil {
			msg.note = quickLookErrorText(t, err)
			return msg
		}
		var r quickLookPlayReply
		if jsonx.Unmarshal(raw, &r) != nil {
			msg.note = "The answer could not be read."
			return msg
		}
		msg.note, msg.total, msg.ended = r.Note, r.Pages, r.Ended
		if r.Frames == nil {
			return msg
		}
		msg.answered = true
		for i, path := range r.Files {
			if r.RawW <= 0 || r.RawH <= 0 {
				break
			}
			img := &composer.Image{Data: []byte(path), Format: quickLookRawFormat, Width: r.RawW, Height: r.RawH, Sum: sha256.Sum256([]byte(path)), Name: t.name}
			d := 100
			if i < len(r.Delays) {
				d = r.Delays[i]
			}
			msg.frames = append(msg.frames, img)
			msg.delays = append(msg.delays, d)
		}
		for i, b64 := range *r.Frames {
			data, derr := base64.StdEncoding.DecodeString(b64)
			if derr != nil {
				break
			}
			img, ierr := composer.NewImage(data)
			if ierr != nil || img.Width <= 0 || img.Height <= 0 {
				break
			}
			img.Name = t.name
			d := 100
			if i < len(r.Delays) {
				d = r.Delays[i]
			}
			msg.frames = append(msg.frames, img)
			msg.delays = append(msg.delays, d)
		}
		return msg
	}
}

func (m *OS) quickLookPlayBoxPx() int {
	r := m.quickLook.res
	if r == nil || r.img == nil {
		return m.quickLookPagePx()
	}
	innerW, bodyH := m.quickLookSize()
	_, _, cols, rows := m.quickLookPicBox(m.quickLookBoxImage(r.img), innerW, bodyH)
	cw, ch := m.quickLookCell()
	return max(cols*cw, rows*ch, 64)
}

func (m *OS) applyQuickLookPlay(msg quickLookPlayMsg) tea.Cmd {
	ql := &m.quickLook
	p := ql.play
	if p == nil || msg.gen != p.gen || msg.target != p.target {
		return nil
	}
	p.out, p.cancel = false, nil
	if msg.cancelled {
		return nil
	}
	if !msg.answered {
		note := msg.note
		if note == "" {
			note = "This machine runs an older tuios. It cannot play the file."
		}
		ql.status, ql.statusLine = note, true
		m.quickLookPlayStop(true)
		return nil
	}
	if p.film {
		p.frames = append(p.frames, msg.frames...)
		p.delays = append(p.delays, msg.delays...)
		p.ended = msg.ended || len(msg.frames) == 0
		if p.ended && len(p.frames) == 0 {
			ql.status, ql.statusLine = "No frame could be read here.", true
			m.quickLookPlayStop(true)
		}
		return nil
	}
	for i, img := range msg.frames {
		if at := msg.from + i; at < len(p.frames) {
			p.frames[at], p.delays[at] = img, msg.delays[i]
		}
	}
	if len(msg.frames) == 0 {
		ql.status, ql.statusLine = "No frame could be read here.", true
		m.quickLookPlayStop(true)
	}
	return nil
}

func (m *OS) applyQuickLookPlayTick(msg quickLookPlayTick) {
	ql := &m.quickLook
	p := ql.play
	if p == nil || msg.gen != p.gen {
		return
	}
	p.ticking = false
	if !p.on || !m.quickLookPlayVisible() {
		return
	}
	next := p.at + 1
	if !p.film && next >= len(p.frames) {
		next = 0
	}
	if next >= len(p.frames) {
		if p.film && p.ended {
			m.quickLookPlayStop(false)
		}
		return
	}
	img := p.frames[next]
	if img == nil || !m.quickLookFrameReady(img) {
		return
	}
	p.at = next
	m.quickLookPlayShow()
	if n := len(p.frames); !p.film && n > quickLookPlayKeepClip {
		p.frames[(next-quickLookPlayAhead+n)%n] = nil
	}
	if p.film && p.at > quickLookPlayKeepFilm {
		drop := p.at - quickLookPlayAhead
		clear(p.frames[:drop])
		p.frames, p.delays = p.frames[drop:], p.delays[drop:]
		p.startMs += int64(drop) * p.stepMs
		p.at -= drop
	}
}

func (m *OS) quickLookPlayShow() {
	ql := &m.quickLook
	p := ql.play
	r := ql.res
	if p == nil || r == nil || p.at >= len(p.frames) || p.frames[p.at] == nil {
		return
	}
	n := *r
	n.img = p.frames[p.at]
	if p.film {
		n.atMs = p.startMs + int64(p.at)*p.stepMs
		ql.filmWant = n.atMs
	} else {
		n.page = p.at + 1
		ql.pageWant = n.page
	}
	ql.res = &n
}

func (m *OS) quickLookPlayFrameAt(page int) bool {
	p := m.quickLook.playOf()
	if p == nil || p.film || page < 1 || page > len(p.frames) || p.frames[page-1] == nil {
		return false
	}
	p.at = page - 1
	m.quickLookPlayShow()
	return true
}

func (m *OS) quickLookFrameReady(img *composer.Image) bool {
	p := m.replyPreviewer()
	k, ok := m.quickLookFrameKey(img)
	if !ok {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ready := p.pics[k]
	return ready
}

func (m *OS) quickLookPixelsKey(img *composer.Image, cols, rows int) previewKey {
	k := pixelsKey(img, cols, rows)
	if p := m.quickLook.playOf(); p != nil && img != p.still {
		k.fast = true
	}
	return k
}

func (m *OS) quickLookFrameKey(img *composer.Image) (previewKey, bool) {
	p := m.replyPreviewer()
	if p.Mode() == composer.PreviewText {
		return previewKey{}, false
	}
	innerW, bodyH := m.quickLookSize()
	_, _, cols, rows := m.quickLookPicBox(m.quickLookBoxImage(img), innerW, bodyH)
	if p.Mode() == composer.PreviewCells {
		return quickLookCellsKey(p, img, cols, rows), true
	}
	return m.quickLookPixelsKey(img, cols, rows), true
}

func (m *OS) quickLookBoxImage(img *composer.Image) *composer.Image {
	if p := m.quickLook.playOf(); p != nil && p.still != nil {
		return p.still
	}
	return img
}

func (m *OS) quickLookPlayPrepare(cols, rows int) tea.Cmd {
	p := m.quickLook.playOf()
	if p == nil || !p.on || len(p.frames) == 0 {
		return nil
	}
	var cmd tea.Cmd
	for k := 1; k <= quickLookPlayAhead; k++ {
		i := p.at + k
		if !p.film {
			i %= len(p.frames)
		}
		if i < len(p.frames) && p.frames[i] != nil {
			cmd = batchCmds(cmd, m.quickLookPrepare(p.frames[i], cols, rows))
		}
	}
	return cmd
}

func (m *OS) quickLookPlayGlyph() string {
	playing := m.quickLook.playing()
	switch {
	case chromekit.UseASCII():
		if playing {
			return "||"
		}
		return ">"
	case m.Settings.NoNerdFont:
		if playing {
			return "||"
		}
		return "►"
	case playing:
		return "󰏤"
	}
	return "󰐊"
}

func (m *OS) quickLookPlayClick(x, y int) bool {
	ql := &m.quickLook
	b := ql.playBtn
	x, y = x-ql.box.X0-1, y-ql.box.Y0-1
	if !b.ok || y != b.row || x < b.x0 || x >= b.x1 {
		return false
	}
	return m.QuickLookPlayPause()
}

func (m *OS) quickLookPlayRaw(p *quickLookPlay) bool {
	if m.quickLookPlayFar() || m.replyPreviewer().Mode() != composer.PreviewPixels || !m.hostCaps().KittyFileTransfer {
		return false
	}
	r := m.quickLook.res
	if r == nil || p.still == nil || p.still.Width <= 0 || p.still.Height <= 0 {
		return false
	}
	innerW, bodyH := m.quickLookSize()
	_, _, cols, rows := m.quickLookPicBox(p.still, innerW, bodyH)
	cw, ch := m.quickLookCell()
	bw, bh := float64(cols*cw), float64(rows*ch)
	sw, sh := float64(p.still.Width), float64(p.still.Height)
	if r.width > 0 && r.height > 0 {
		sw, sh = float64(r.width), float64(r.height)
	}
	f := min(1, float64(quickLookPlayPx)/max(sw, sh))
	if box := min(bw/sw, bh/sh); box < f*0.6 {
		f = box
	}
	w, h := max(int(sw*f+0.5), 1), max(int(sh*f+0.5), 1)
	if p.rawDir != "" && (w != p.rawW || h != p.rawH) {
		dir := p.rawDir
		time.AfterFunc(2*time.Second, func() { _ = os.RemoveAll(dir) })
		p.rawDir = ""
	}
	if p.rawDir == "" {
		quickLookRawSweep()
		dir, err := os.MkdirTemp(quickLookRawBase(), "tuios-tty-graphics-protocol-")
		if err != nil {
			return false
		}
		p.rawDir = dir
	}
	p.rawW, p.rawH = w, h
	return true
}

func quickLookRawBase() string {
	if fi, err := os.Stat("/dev/shm"); err == nil && fi.IsDir() {
		return "/dev/shm"
	}
	return os.TempDir()
}

func quickLookRawSweep() {
	old, _ := filepath.Glob(filepath.Join(quickLookRawBase(), "tuios-tty-graphics-protocol-*"))
	for _, dir := range old {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() && time.Since(fi.ModTime()) > 10*time.Minute {
			_ = os.RemoveAll(dir)
		}
	}
}
