package app

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestSetProgramFPS pins the one thing frame_rate.go assumes about Bubble Tea
// that its API does not promise: an unexported int field fps that the frame
// ticker starts from, which NewProgram clamps to 120. A release that renames it
// would leave every max_fps above 120 drawing at 120 again, with nothing else
// failing, so this is the test that notices.
func TestSetProgramFPS(t *testing.T) {
	p := tea.NewProgram(nil, tea.WithFPS(240), tea.WithInput(strings.NewReader("")), tea.WithOutput(io.Discard))
	fps := reflect.ValueOf(p).Elem().FieldByName("fps")
	if !fps.IsValid() {
		t.Fatal("tea.Program has no fps field; setProgramFPS cannot lift the 120 clamp")
	}
	if got := fps.Int(); got != 120 {
		t.Fatalf("NewProgram left fps at %d for WithFPS(240); the clamp moved, so re-check MaxFPSCap and setProgramFPS", got)
	}
	if !setProgramFPS(p, 240) {
		t.Fatal("setProgramFPS did not reach the fps field")
	}
	if got := fps.Int(); got != 240 {
		t.Fatalf("fps is %d after setProgramFPS(240)", got)
	}
}

type kickModel struct{ text string }

func (k kickModel) Init() tea.Cmd { return nil }

func (k kickModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if s, ok := msg.(string); ok {
		k.text = s
	}
	return k, nil
}

func (k kickModel) View() tea.View { return tea.NewView(k.text) }

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestAChangedViewIsWrittenAtOnce pins what kickFlush assumes about Bubble
// Tea: a view that changed is written as soon as Update returns, not on the
// next tick of the frame ticker, also after the ticker stopped for an idle
// program. The frame rate is 1, so a frame that waited for a tick would take
// up to a second. A release that renders some other way would leave every
// frame waiting for the next tick again, with nothing else failing.
func TestAChangedViewIsWrittenAtOnce(t *testing.T) {
	in, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	out := &syncBuffer{}
	p := tea.NewProgram(kickModel{}, tea.WithInput(in), tea.WithOutput(out),
		tea.WithoutSignalHandler(), tea.WithWindowSize(80, 24),
		tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	if !setProgramFPS(p, 1) {
		t.Fatal("setProgramFPS did not reach the fps field")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = p.Run()
	}()
	defer func() {
		p.Quit()
		<-done
	}()

	deadline := time.Now().Add(3 * time.Second)
	for out.String() == "" {
		if time.Now().After(deadline) {
			t.Fatal("the program never wrote a frame")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, text := range []string{"first-change", "after-idle"} {
		time.Sleep(1500 * time.Millisecond)
		start := time.Now()
		p.Send(text)
		for !strings.Contains(out.String(), text) {
			if time.Since(start) > 300*time.Millisecond {
				t.Fatalf("the changed view %q was not written within %v; output so far %q", text, time.Since(start), out.String())
			}
			time.Sleep(time.Millisecond)
		}
	}
}
