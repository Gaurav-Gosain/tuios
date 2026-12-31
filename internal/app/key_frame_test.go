package app

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type keyDueSink struct{ due chan struct{} }

func (s keyDueSink) Init() tea.Cmd  { return nil }
func (s keyDueSink) View() tea.View { return tea.View{} }
func (s keyDueSink) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(keyFrameDueMsg); ok {
		s.due <- struct{}{}
	}
	return s, nil
}

func holdingOS(t *testing.T) (*OS, chan struct{}) {
	t.Helper()
	sink := keyDueSink{due: make(chan struct{}, 64)}
	in, inW := io.Pipe()
	p := tea.NewProgram(sink, tea.WithInput(in), tea.WithOutput(io.Discard),
		tea.WithoutSignalHandler(), tea.WithWindowSize(80, 24))
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = p.Run()
	}()
	t.Cleanup(func() {
		p.Quit()
		<-done
		_ = inW.Close()
	})
	m := keyPaneOS(t, io.Discard)
	m.frameRate.program = p
	m.frameRate.idle = true
	return m, sink.due
}

func paneKeyHandler(t *testing.T) {
	t.Helper()
	prev := getInputHandler()
	SetInputHandler(func(msg tea.Msg, m *OS) (tea.Model, tea.Cmd) {
		k, ok := msg.(tea.KeyPressMsg)
		if !ok {
			return m, nil
		}
		switch k.Code {
		case tea.KeyF1:
			m.ShowCommandPalette = !m.ShowCommandPalette
		case tea.KeyF2:
			m.Windows[0].CustomName += "x"
			m.KeyWentToPane()
		default:
			m.KeyWentToPane()
		}
		return m, nil
	})
	t.Cleanup(func() { SetInputHandler(prev) })
}

func echoTo(m *OS, s string) {
	w := m.Windows[0]
	w.LockIO()
	_, _ = w.Terminal.Write([]byte(s))
	w.UnlockIO()
	w.HasNewOutput.Store(true)
}

// lateAnswer puts the client where the wait for the pane's answer is over and
// the next frame is not due yet.
func lateAnswer(m *OS) {
	m.frameRate.replyUntil = time.Time{}
	m.frameRate.lastAnswered = time.Time{}
	m.frameRate.lastCompose = time.Now()
}

// drawDue gives the client the message of the timer that it armed for output
// that came too soon after a frame, as the program loop does.
func drawDue(t *testing.T, m *OS) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); m.frameRate.dueArmed; {
		if time.Now().After(deadline) {
			t.Fatal("the output never became due")
		}
		m.Update(frameDueMsg{})
		keyFrame(m)
	}
}

func pressKey(m *OS, code rune) {
	m.Update(tea.KeyPressMsg{Code: code, Text: string(code)})
	keyFrame(m)
}

func waitKeyDue(t *testing.T, due chan struct{}) {
	t.Helper()
	select {
	case <-due:
	case <-time.After(10 * time.Second):
		t.Fatal("the held frame never became due")
	}
}

func sameShown(t *testing.T, at string, got, want *OS) {
	t.Helper()
	g, w := cellLines(got.screen.Shown()), cellLines(want.screen.Shown())
	for y := range w {
		for x := range w[y] {
			if a, b := &g[y][x], &w[y][x]; !a.Equal(b) {
				t.Fatalf("%s: cell %d,%d is %q %+v, want %q %+v", at, x, y, a.Content, a.Style, b.Content, b.Style)
			}
		}
	}
}

// TestPaneKeyDrawsOneFrame holds a key that goes to a pane to one frame, the
// one with the pane's answer, and to no second frame when the wait ends late.
func TestPaneKeyDrawsOneFrame(t *testing.T) {
	paneKeyHandler(t)
	m, _ := holdingOS(t)
	keyFrame(m)
	before := m.tickStats.Composed
	pressKey(m, 'a')
	if n := m.tickStats.Composed - before; n != 0 {
		t.Fatalf("the key drew %d frames before the pane answered, want 0", n)
	}
	echoTo(m, "\x1b[2;3Ha")
	m.Update(PTYDataMsg{})
	keyFrame(m)
	m.Update(keyFrameDueMsg{})
	keyFrame(m)
	if n := m.tickStats.Composed - before; n != 1 {
		t.Fatalf("the key and its answer drew %d frames, want 1", n)
	}
}

// TestPaneKeyDrawsWithoutAnAnswer holds that a program that prints nothing
// does not keep a change the key itself made off the screen.
func TestPaneKeyDrawsWithoutAnAnswer(t *testing.T) {
	paneKeyHandler(t)
	m, due := holdingOS(t)
	want := keyPaneOS(t, io.Discard)
	keyFrame(m)
	keyFrame(want)
	for i := range 3 {
		pressKey(m, tea.KeyF2)
		pressKey(want, tea.KeyF2)
		waitKeyDue(t, due)
		m.Update(keyFrameDueMsg{})
		keyFrame(m)
		sameShown(t, fmt.Sprintf("key %d", i), m, want)
	}
}

// TestHeldKeyFramesEndTheSame types at random into a client that holds the
// frame of a pane key and into one that does not, with answers, late answers,
// silent keys, keys that change the client and other messages between, and compares every
// cell each time the wait is over.
func TestHeldKeyFramesEndTheSame(t *testing.T) {
	report := t.TempDir() + "/frame-check.log"
	prev := frameCheckPath
	frameCheckPath = report
	t.Cleanup(func() { frameCheckPath = prev })

	paneKeyHandler(t)
	m, due := holdingOS(t)
	want := keyPaneOS(t, io.Discard)
	keyFrame(m)
	keyFrame(want)
	r := rand.New(rand.NewPCG(1, 2))
	both := func(f func(*OS)) {
		f(m)
		f(want)
	}
	for i := range 400 {
		switch r.IntN(8) {
		case 0:
			both(func(m *OS) { pressKey(m, tea.KeyF1) })
		case 1:
			both(func(m *OS) { pressKey(m, tea.KeyF2) })
		case 2:
			both(func(m *OS) { pressKey(m, 'q') })
		case 3:
			both(func(m *OS) { m.MarkAllDirty(); m.Update(tea.FocusMsg{}); keyFrame(m) })
		default:
			s := fmt.Sprintf("\x1b[%d;%dH%c", 1+r.IntN(20), 1+r.IntN(60), 'a'+rune(r.IntN(26)))
			late := r.IntN(4) == 0
			both(func(m *OS) {
				pressKey(m, 'a')
				if late {
					lateAnswer(m)
				}
				echoTo(m, s)
				m.Update(PTYDataMsg{})
				keyFrame(m)
			})
		}
		if m.frameRate.keyWaiting {
			waitKeyDue(t, due)
			m.Update(keyFrameDueMsg{})
			keyFrame(m)
		}
		both(func(m *OS) { drawDue(t, m) })
		sameShown(t, fmt.Sprintf("step %d", i), m, want)
		if b, err := os.ReadFile(report); err == nil && len(b) > 0 {
			t.Fatalf("step %d: %s", i, b)
		}
	}
}

// TestAnswerDuringASettleIsDrawn holds that a pane's answer that arrives while
// a pointer move settles is drawn, also when the frame of a key drew the move
// first and the settle has no move left to draw.
func TestAnswerDuringASettleIsDrawn(t *testing.T) {
	paneKeyHandler(t)
	m := keyPaneOS(t, io.Discard)
	want := keyPaneOS(t, io.Discard)
	keyFrame(m)
	keyFrame(want)

	m.frameRate.lastCompose = time.Time{}
	m.pointerMotionPending = true
	m.settleMotion(time.Now())
	pressKey(m, 'a')
	if m.pointerMotionPending || !m.motionSettle.inflight {
		t.Fatal("the key frame did not draw the move before its settle")
	}
	for _, o := range []*OS{m, want} {
		echoTo(o, "\x1b[2;3Hanswer")
		o.frameRate.lastCompose = time.Time{}
		o.Update(PTYDataMsg{})
		keyFrame(o)
	}
	m.Update(motionSettleMsg{gen: m.motionSettle.gen})
	keyFrame(m)
	sameShown(t, "after the settle", m, want)
}
