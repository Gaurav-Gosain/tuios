package phone

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type artBackend struct{ t *termview.Term }

func (b *artBackend) Snapshot() Snapshot                                      { return Snapshot{} }
func (b *artBackend) Decide(string, dc.AttentionItem, dc.ApprovalReply) error { return nil }
func (b *artBackend) AnswerAsk(string, dc.AttentionItem, string) error        { return nil }
func (b *artBackend) Approval(string, string) (dc.Approval, error)            { return dc.Approval{}, nil }
func (b *artBackend) Prompt(string, string, string) (dc.Prompt, error)        { return dc.Prompt{}, nil }
func (b *artBackend) Answer(string, string, string, dc.PromptAnswer) (dc.PromptResult, error) {
	return dc.PromptResult{}, nil
}
func (b *artBackend) Mail(string, string, string, string) error        { return nil }
func (b *artBackend) Thread(string, string) ([]dc.Message, error)      { return nil, nil }
func (b *artBackend) Call(string, string, map[string]any, any) error   { return nil }
func (b *artBackend) CallAs(Target, string, map[string]any, any) error { return nil }
func (b *artBackend) Conditions(Target) (bool, error)                  { return true, nil }
func (b *artBackend) Windows(string, string) ([]dc.WindowRow, error)   { return nil, errors.New("none") }
func (b *artBackend) Layout(string, string) (*Tree, error)             { return nil, errors.New("none") }
func (b *artBackend) SetLayout(string, string, *Tree) error            { return nil }
func (b *artBackend) OpenPane(string, string, string, func()) Pane     { return artPane{b.t} }
func (b *artBackend) Pair(context.Context, string, string, func(PairStep)) (Paired, error) {
	return Paired{}, nil
}
func (b *artBackend) DeviceName() string                                  { return "" }
func (b *artBackend) Retry(string)                                        {}
func (b *artBackend) Add(context.Context, string, string) (string, error) { return "", nil }
func (b *artBackend) Forget(string) error                                 { return nil }
func (b *artBackend) AskRights(string) Rights                             { return Rights{} }
func (b *artBackend) Mark(string, map[string]any) (string, error)         { return "", nil }
func (b *artBackend) Dismiss(string, string) error                        { return nil }
func (b *artBackend) Refresh()                                            {}
func (b *artBackend) PublicKey() string                                   { return "" }
func (b *artBackend) TranscriptImage(string, string, string, string) ([]byte, error) {
	return nil, nil
}

func (b *artBackend) Transcript(string, string, string, string, string) (appui.Page, error) {
	return appui.Page{}, nil
}
func (b *artBackend) Do(string, string, map[string]any) (map[string]any, error) {
	return nil, nil
}
func (b *artBackend) Queue(string, dc.QueuedPrompt) (string, error) { return "", nil }
func (b *artBackend) Queued(Target) ([]Queued, error)               { return nil, nil }
func (b *artBackend) Unqueue(Target, string, dc.Expect) error       { return nil }
func (b *artBackend) SendNow(Target, string, dc.Expect) error       { return nil }

type artPane struct{ t *termview.Term }

func (p artPane) Term() *termview.Term { return p.t }
func (p artPane) Send([]byte)          {}
func (p artPane) Err() string          { return "" }
func (p artPane) Refusal() error       { return nil }
func (p artPane) Fit(int, int)         {}
func (p artPane) Used()                {}
func (p artPane) Unsent() (int, int)   { return 0, 0 }
func (p artPane) SendUnsent()          {}
func (p artPane) DropUnsent()          {}
func (p artPane) Closed() bool         { return false }
func (p artPane) Close()               {}

type typedPane struct {
	artPane
	got string
}

func (p *typedPane) Send(b []byte) { p.got += string(b) }

func onePane(title string) Route {
	return Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: title}
}

func openWith(t *testing.T, b Backend, r Route, p Pane, w, h, scale float32) (*App, *ui.Tester) {
	t.Helper()
	a := New(b, Hooks{}, Settings{})
	if p != nil {
		o := &openPane{Pane: p, a: a, route: r, state: ui.NewSignal(paneHealth{})}
		o.state.Set(o.health())
		a.term.open[r.key()] = o
	}
	a.Open(r, false)
	tt := ui.NewTesterWith(a.ClockView, w, h, ui.TesterOptions{Dark: true, Now: talkNow})
	t.Cleanup(tt.Close)
	tt.SetScale(scale)
	frames(tt)
	return a, tt
}

func (a *App) viewOf(t *testing.T, r Route) *paneView {
	t.Helper()
	p := a.openOf(r)
	if p == nil || len(p.views) == 0 {
		t.Fatalf("the pane %q does not show", r.Window)
	}
	return p.views[0]
}

func frames(tt *ui.Tester) {
	for range 4 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

func TestPromptFitsBelowTheQuestion(t *testing.T) {
	p := artPane{termview.New(34, 24, TermPalette(true), nil)}
	_, _ = p.t.Write([]byte(strings.Repeat("build logs\r\n", 23) + "$ "))
	r := onePane("one")
	a, tt := openWith(t, &artBackend{}, r, p, 320, 568, 1)
	v := a.viewOf(t, r)
	b := v.box.Bounds()
	edge := b.H - v.ps.cellH - 6
	a.askCover.Set(trayLift{r.key(), edge})
	v.box.Repaint()
	frames(tt)
	caret := v.ps.caret
	if caret.H <= 0 || caret.Y < edge-termPad/2 || caret.Y+caret.H > b.H {
		t.Errorf("The prompt at %v must fit between the question at %g and the tray at %g.", caret, edge-termPad/2, b.H)
	}
}

func TestSelectionTargetsStaySeparate(t *testing.T) {
	p := artPane{termview.New(34, 24, TermPalette(true), nil)}
	_, _ = p.t.Write([]byte(strings.Repeat("build logs\r\n", 23) + "run tests"))
	r := onePane("one")
	a, tt := openWith(t, &artBackend{}, r, p, 320, 568, 1)
	tt.SetPreferences(ui.Preferences{TextScale: 2})
	a.Set(func(s *Settings) { s.KeyBar = KeyBarAlways })
	frames(tt)
	v := a.viewOf(t, r)
	v.write()
	tt.SetInsets(20, 0, 253, 0)
	tt.Advance(time.Second)
	frames(tt)
	first, last := v.ps.shownFrom, v.ps.shownTo-1
	if first >= last {
		t.Fatalf("The terminal shows rows %d to %d.", first, last)
	}
	names := [...]string{"Selection start", "Selection end", "Copy", "Paste"}
	for i := first; i <= last; i++ {
		for j := i; j <= last; j++ {
			p.t.Select(p.t.PointAt(1, i))
			p.t.Extend(p.t.PointAt(1, j))
			v.box.Repaint()
			frames(tt)
			var targets [len(names)]ui.Rect
			for k, name := range names {
				el, ok := tt.AccessNamed(name)
				b := el.Bounds.Intersect(v.box.Bounds())
				if !ok || b.W < touch-0.01 || b.H < touch-0.01 {
					t.Fatalf("Rows %d to %d leave %s with a target of %v.", i, j, name, b)
				}
				for m, prev := range targets[:k] {
					if hit := b.Intersect(prev); hit.W > 0.01 && hit.H > 0.01 {
						t.Fatalf("Rows %d to %d put %s over %s by %v.", i, j, name, names[m], hit)
					}
				}
				targets[k] = b
			}
		}
	}
}

func TestFindShowsTheMatchOnAShortPane(t *testing.T) {
	p := artPane{termview.New(80, 24, TermPalette(true), nil)}
	_, _ = p.t.Write([]byte("\x1b[1;58Hneedle\x1b[24;1H$ "))
	r := onePane("one")
	a, tt := openWith(t, &artBackend{}, r, p, 320, 568, 1)
	tt.SetPreferences(ui.Preferences{TextScale: 2})
	v := a.viewOf(t, r)
	a.openFind(r)
	frames(tt)
	v.find.query.Set("needle")
	frames(tt)
	v.findStep(false)
	frames(tt)
	ps := &v.ps
	if ps.shownFrom != 0 || ps.panX > 57*ps.cellW || ps.panX+ps.visibleCols*ps.cellW < 63*ps.cellW-1 {
		t.Fatalf("The match starts in row 0 at column 57. The first row is %d. The first column is %g.", ps.shownFrom, ps.panX/ps.cellW)
	}
	v.closeFind()
	frames(tt)
	if ps.shownTo < 24 || ps.panX > 2*ps.cellW {
		t.Fatalf("The prompt is outside rows %d to %d at offset %g.", ps.shownFrom, ps.shownTo, ps.panX)
	}
}

func press(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt)
}

type finger struct {
	tt *ui.Tester
	id uint64
}

func (f finger) send(phase ui.TouchPhase, x, y float32) {
	at := ui.Point{X: x, Y: y}
	f.tt.Touch(f.id, phase, at)
	if f.id != 1 {
		return
	}
	switch phase {
	case ui.TouchBegan:
		f.tt.FingerDown(at)
	case ui.TouchMoved:
		f.tt.FingerMove(at)
	default:
		f.tt.FingerUp(at)
	}
}

func (f finger) down(x, y float32) { f.send(ui.TouchBegan, x, y) }
func (f finger) move(x, y float32) { f.send(ui.TouchMoved, x, y) }
func (f finger) up(x, y float32)   { f.send(ui.TouchEnded, x, y) }

func tapAt(tt *ui.Tester, x, y float32) {
	f := finger{tt, 1}
	f.down(x, y)
	f.up(x, y)
	frames(tt)
}
