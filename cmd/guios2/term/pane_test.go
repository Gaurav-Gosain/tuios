package term

import (
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

type fakeLink struct {
	r       *io.PipeReader
	out     *io.PipeWriter
	mu      sync.Mutex
	in      strings.Builder
	ended   chan struct{}
	resized func(cols, rows int)
	fetches int
}

func newFakeLink() *fakeLink {
	r, w := io.Pipe()
	return &fakeLink{r: r, out: w, ended: make(chan struct{})}
}

func (f *fakeLink) Read(b []byte) (int, error) { return f.r.Read(b) }
func (f *fakeLink) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.in.Write(b)
	return len(b), nil
}

func (f *fakeLink) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.in.String()
}
func (f *fakeLink) Close() error { f.r.Close(); return nil }
func (f *fakeLink) start(resized func(int, int), _ func(bool)) (int, int) {
	f.resized = resized
	return 40, 10
}
func (f *fakeLink) fetchHistory(client.HistoryHolder) { f.fetches++ }
func (f *fakeLink) clear() error                      { return nil }
func (f *fakeLink) gone() <-chan struct{}             { return f.ended }

func loadLib(t *testing.T) {
	t.Helper()
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
}

func settle(tt *ui.Tester, cond func() bool) bool {
	for range 100 {
		if cond() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
		tt.Advance(10 * time.Millisecond)
	}
	return cond()
}

// A pane attaches once, shows the daemon's output, and keeps its terminal
// when its view is mounted again, as a layout change does.
//
// Ways it can go wrong: no attach, a second attach on remount, a new
// terminal on remount (scrollback and stream lost), output not shown.
func TestPaneKeepsItsTerminalAcrossMounts(t *testing.T) {
	loadLib(t)
	l := newFakeLink()
	opens := 0
	p := New("p1", client.Local{NoStart: true}, settings.Default())
	p.open = func() (link, error) { opens++; return l, nil }
	shown := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Show(shown, func() { p.View() })
	}, 400, 200)
	tt.Frame()
	if !settle(tt, func() bool { return p.State.Peek() == Live }) {
		t.Fatalf("the pane did not attach: state %v", p.State.Peek())
	}
	go l.out.Write([]byte("hello from the daemon\r\n"))
	first := p.term.Peek()
	if !settle(tt, func() bool { return strings.Contains(first.RowText(0), "hello from the daemon") }) {
		t.Fatalf("the terminal shows %q", first.RowText(0))
	}
	shown.Set(false)
	tt.Frame()
	shown.Set(true)
	tt.Frame()
	settle(tt, func() bool { return false })
	if got := p.term.Peek(); got != first {
		t.Error("a new mount made a new terminal")
	}
	if opens != 1 {
		t.Errorf("the pane attached %d times, want 1", opens)
	}
	if !strings.Contains(first.RowText(0), "hello from the daemon") {
		t.Errorf("after the remount the terminal shows %q", first.RowText(0))
	}
	close(l.ended)
	if !settle(tt, func() bool { return p.State.Peek() == Ended }) {
		t.Errorf("the pane did not end with its stream: state %v", p.State.Peek())
	}
	p.Close()
}

// A pane whose stream does not open says why, and shows no terminal.
func TestPaneSaysWhyItFailed(t *testing.T) {
	p := New("p1", client.Local{NoStart: true}, settings.Default())
	p.open = func() (link, error) { return nil, errors.New("no such pane") }
	tt := ui.NewTester(func() { p.View() }, 400, 200)
	tt.Frame()
	if !settle(tt, func() bool { return tt.HasText("Cannot open the pane: no such pane") }) {
		t.Fatalf("texts: %v", tt.Texts())
	}
	if p.Terminal() != nil {
		t.Error("a failed pane has a terminal")
	}
}

// The daemon's size reaches the terminal as the stream says it resized.
func TestPaneTakesTheDaemonSize(t *testing.T) {
	loadLib(t)
	l := newFakeLink()
	p := New("p1", client.Local{NoStart: true}, settings.Default())
	p.open = func() (link, error) { return l, nil }
	tt := ui.NewTester(func() { p.View() }, 400, 200)
	tt.Frame()
	if !settle(tt, func() bool { return p.State.Peek() == Live }) {
		t.Fatal("the pane did not attach")
	}
	tm := p.term.Peek()
	l.resized(33, 7)
	if c, r := tm.Size(); c != 33 || r != 7 {
		t.Errorf("size %dx%d after the daemon resized to 33x7", c, r)
	}
	p.Close()
}
