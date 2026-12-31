// Package play runs a TML document as a live surface for the playground
// page. A Player draws the document into a terminal through a write
// function and reads the terminal's input bytes. It runs no commands: a
// data element keeps its starting state, and a run action writes a note
// into its output path.
package play

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/cell"
	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/examples/gallery/themes"
	"tuios.dev/ui/token"
)

// Note is the text that a run action writes into its output path.
const Note = "Runs in your terminal: "

// Problem gives a line and a UTF-16 column for the browser editor.
type Problem struct {
	Line       int    `json:"line,omitempty"`
	Col        int    `json:"col,omitempty"`
	Message    string `json:"message"`
	Severity   string `json:"severity,omitempty"`
	DidYouMean string `json:"did_you_mean,omitempty"`
}

// Report is the result of a check: the problems, and notes about the parts
// that run only in a terminal.
type Report struct {
	OK       bool      `json:"ok"`
	Problems []Problem `json:"problems"`
	Notes    []Problem `json:"notes"`
}

// JSON returns the report as JSON.
func (r Report) JSON() string {
	b, _ := json.Marshal(r)
	return string(b)
}

// Check checks src with the limits of a document a person runs.
func Check(src []byte) (*tml.Node, Report) {
	r := Report{Problems: []Problem{}, Notes: []Problem{}}
	limits := tml.PersonLimits()
	if len(src) > limits.DocBytes {
		r.Problems = append(r.Problems, Problem{Message: "The document is too large.", Severity: "error"})
		return nil, r
	}
	doc, problems, err := tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	var lines []string
	column := func(line, col int) int {
		if line < 1 || col < 2 {
			return col
		}
		if lines == nil {
			lines = strings.Split(string(src), "\n")
		}
		if line > len(lines) || col-1 > len(lines[line-1]) {
			return col
		}
		units := 1
		for _, r := range lines[line-1][:col-1] {
			units += utf16.RuneLen(r)
		}
		return units
	}
	for _, p := range problems {
		sev := string(p.Severity)
		if sev == "" {
			sev = "error"
		}
		r.Problems = append(r.Problems, Problem{Line: p.Line, Col: column(p.Line, p.Col), Message: p.Message, Severity: sev, DidYouMean: p.DidYouMean})
	}
	if err != nil {
		if len(problems) == 0 {
			r.Problems = append(r.Problems, Problem{Message: err.Error(), Severity: "error"})
		}
		return nil, r
	}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" {
			r.Notes = append(r.Notes, Problem{Line: n.Pos.Line, Col: column(n.Pos.Line, n.Pos.Col), Message: Note + n.AttrString("cmd") + n.AttrString("file")})
		}
		return true
	})
	r.OK = true
	return doc, r
}

// Player draws one document at a time. Its methods are safe to call from
// any goroutine, and none of them blocks on drawing.
type Player struct {
	write  func([]byte)
	keys   chan []byte
	jobs   chan func()
	cancel context.CancelFunc

	closeOnce sync.Once
	in        *io.PipeWriter

	frame  *ui.Frame
	enc    *cell.Encoder
	s      *loom.Surface
	out    []byte
	setup  bool
	limits tml.Limits
}

// Start makes a player of w by h cells in the gallery theme called theme.
// write gets the terminal output. It runs until Close.
func Start(w, h int, theme string, write func([]byte)) *Player {
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	p := &Player{
		write: write, keys: make(chan []byte, 256), jobs: make(chan func(), 64), cancel: cancel, in: pw,
		frame: ui.NewFrame(w, h, fitted(theme)), limits: tml.PersonLimits(),
	}
	p.newEncoder()
	events := make(chan uv.Event, 64)
	go func() {
		r := uv.NewTerminalReader(pr, "xterm-256color")
		_ = r.StreamEvents(ctx, events)
	}()
	go func() {
		for {
			select {
			case b := <-p.keys:
				if _, err := pw.Write(b); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	go p.loop(ctx, events)
	return p
}

func fitted(theme string) *token.Fitted {
	return token.MustDerive(themes.List[themes.Index(theme)].Seeds).Fit(token.TrueColor)
}

func (p *Player) newEncoder() {
	p.enc = cell.NewEncoder(cell.DefaultCaps &^ cell.CapScroll)
	p.setup = false
}

func (p *Player) do(f func()) {
	select {
	case p.jobs <- f:
	default:
		go func() { p.jobs <- f }()
	}
}

// Input gives the player bytes the person typed into the terminal.
func (p *Player) Input(b []byte) {
	select {
	case p.keys <- b:
	default:
	}
}

// Resize changes the size of the terminal.
func (p *Player) Resize(w, h int) {
	p.do(func() {
		p.frame.Buf.Resize(w, h)
		p.frame.Buf.TouchAll()
		p.enc.Invalidate()
	})
}

// Redraw draws the whole screen again at w by h, for a new terminal.
func (p *Player) Redraw(w, h int) {
	p.do(func() {
		p.frame.Buf.Resize(w, h)
		p.frame.Buf.TouchAll()
		p.newEncoder()
	})
}

// SetDocument checks src and, when it has no errors, draws it in place of
// the document before. A document with errors leaves the last good one on
// the screen. The state starts again from the new document.
func (p *Player) SetDocument(src []byte) Report {
	doc, r := Check(src)
	if doc == nil {
		return r
	}
	p.do(func() {
		if p.s != nil && p.s.Replace(doc, false) == nil {
			return
		}
		s, err := loom.New(doc, &loom.Options{Palette: loom.ThemePalette(p.frame.Theme, false), Limits: &p.limits, Placement: "pane", Motion: true})
		if err == nil {
			p.s = s
		}
	})
	return r
}

// Close stops the player.
func (p *Player) Close() {
	p.closeOnce.Do(func() {
		p.cancel()
		_ = p.in.Close()
	})
}

func (p *Player) loop(ctx context.Context, events chan uv.Event) {
	var timer *time.Timer
	var tick <-chan time.Time
	for {
		wait, ok := p.draw()
		if timer != nil {
			timer.Stop()
			tick = nil
		}
		if ok {
			timer = time.NewTimer(wait)
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			p.event(ev)
		case f := <-p.jobs:
			f()
		case <-tick:
			if p.s != nil && p.s.NeedsClock() {
				p.s.Tick()
			}
		}
	}
}

func (p *Player) draw() (time.Duration, bool) {
	f := p.frame
	f.Begin(time.Now())
	if p.s != nil {
		src := p.s.Render(f.Buf.W, f.Buf.H).Cells()
		src.TouchAll()
		src.Blit(f.Buf, 0, 0, f.Rect())
	} else {
		f.Buf.Clear()
	}
	f.End()
	p.out = p.out[:0]
	if !p.setup {
		p.out = append(p.out, "\x1b[?25l\x1b[?2004h\x1b[?1003h\x1b[?1006h\x1b[2J"...)
		p.setup = true
	}
	p.out = p.enc.Encode(p.out, f.Buf, cell.Cursor{})
	if len(p.out) > 0 {
		p.write(p.out)
	}
	if p.s == nil {
		return 0, false
	}
	if d, ok := p.s.NextFrame(); ok {
		return d, true
	}
	if p.s.NeedsClock() {
		return time.Second, true
	}
	return 0, false
}

func (p *Player) event(raw uv.Event) {
	if p.s == nil {
		return
	}
	var res loom.Result
	var err error
	switch e := raw.(type) {
	case uv.KeyPressEvent:
		res, err = p.s.Key(uv.Key(e).String())
	case uv.PasteEvent:
		res, err = p.s.Paste(e.Content)
	case uv.MouseClickEvent:
		res, err = p.mouse(uv.Mouse(e), loom.Press)
	case uv.MouseReleaseEvent:
		res, err = p.mouse(uv.Mouse(e), loom.Release)
	case uv.MouseMotionEvent:
		res, err = p.mouse(uv.Mouse(e), loom.Motion)
	case uv.MouseWheelEvent:
		res, err = p.mouse(uv.Mouse(e), loom.Press)
	default:
		return
	}
	if err != nil {
		return
	}
	for _, e := range res.Effects {
		if e.Action != "run" {
			continue
		}
		ptr, perr := tml.PathPointer(e.Name)
		if perr != nil {
			continue
		}
		raw, _ := json.Marshal(Note + command(e.Value))
		_ = p.s.Patch([]tml.Op{{Op: "add", Path: ptr, Value: raw}})
	}
}

func (p *Player) mouse(m uv.Mouse, a loom.MouseAction) (loom.Result, error) {
	b := loom.MouseNone
	switch m.Button {
	case uv.MouseLeft:
		b = loom.MouseLeft
	case uv.MouseMiddle:
		b = loom.MouseMiddle
	case uv.MouseRight:
		b = loom.MouseRight
	case uv.MouseWheelUp:
		b = loom.WheelUp
	case uv.MouseWheelDown:
		b = loom.WheelDown
	}
	return p.s.Mouse(loom.Mouse{X: m.X, Y: m.Y, Button: b, Action: a})
}

func command(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		parts := make([]string, 0, len(c))
		for _, x := range c {
			if s, ok := x.(string); ok {
				parts = append(parts, s)
			} else {
				b, _ := json.Marshal(x)
				parts = append(parts, string(b))
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}
