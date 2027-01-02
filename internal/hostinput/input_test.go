package hostinput

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/muesli/cancelreader"
)

type readResult struct {
	text string
	err  error
}

func readOnce(r io.Reader) chan readResult {
	got := make(chan readResult, 1)
	go func() {
		var b [64]byte
		n, err := r.Read(b[:])
		got <- readResult{string(b[:n]), err}
	}()
	return got
}

func take(t *testing.T, got chan readResult) readResult {
	t.Helper()
	select {
	case r := <-got:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("the read did not end")
		return readResult{}
	}
}

func inputReader(t *testing.T) (*Reader, io.Writer) {
	t.Helper()
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close() })
	r, err := NewPipe(pr, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r, pw
}

func waitReading(t *testing.T, r *Reader) {
	t.Helper()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for range 5000 {
		r.input.mu.Lock()
		reading := r.input.reading
		r.input.mu.Unlock()
		if reading {
			return
		}
		<-tick.C
	}
	t.Fatal("no read started")
}

// TestEndReadKeepsTheKeys ends the read that an editor interrupts. The keys
// that come next belong to the reader that starts after the editor.
func TestEndReadKeepsTheKeys(t *testing.T) {
	r, w := inputReader(t)
	old := readOnce(r.Input())
	waitReading(t, r)
	r.EndRead()
	if got := take(t, old); !errors.Is(got.err, cancelreader.ErrCanceled) || got.text != "" {
		t.Fatalf("the ended read returned %+v", got)
	}
	_, _ = w.Write([]byte("k"))
	if got := take(t, readOnce(r.Input())); got.err != nil || got.text != "k" {
		t.Fatalf("the next read returned %+v, want the key", got)
	}
}

// TestEndReadWithNoReaderIsForgotten calls EndRead between two reads. It
// must not end the read that starts later, or the keyboard is dead.
func TestEndReadWithNoReaderIsForgotten(t *testing.T) {
	r, w := inputReader(t)
	r.EndRead()
	_, _ = w.Write([]byte("k"))
	if got := take(t, readOnce(r.Input())); got.err != nil || got.text != "k" {
		t.Fatalf("the read returned %+v, want the key", got)
	}
}

// TestANewReadTakesOver starts a read while a forgotten one waits. The key
// must go to the new one.
func TestANewReadTakesOver(t *testing.T) {
	r, w := inputReader(t)
	old := readOnce(r.Input())
	waitReading(t, r)
	next := readOnce(r.Input())
	if got := take(t, old); !errors.Is(got.err, cancelreader.ErrCanceled) {
		t.Fatalf("the old read returned %+v", got)
	}
	_, _ = w.Write([]byte("k"))
	if got := take(t, next); got.err != nil || got.text != "k" {
		t.Fatalf("the new read returned %+v, want the key", got)
	}
}

func TestInputEndsWithTheReader(t *testing.T) {
	r, _ := inputReader(t)
	got := readOnce(r.Input())
	waitReading(t, r)
	r.Close()
	if res := take(t, got); res.err == nil {
		t.Fatal("the read outlived its Reader")
	}
}

type execModel struct {
	in   *Reader
	w    io.Writer
	keys strings.Builder
	t0   time.Time
	wait time.Duration
}

type editorRun struct {
	tea.ExecCommand
	run func()
}

func (e editorRun) Run() error        { e.run(); return nil }
func (editorRun) SetStdin(io.Reader)  {}
func (editorRun) SetStdout(io.Writer) {}
func (editorRun) SetStderr(io.Writer) {}
func (m *execModel) Init() tea.Cmd    { return nil }
func (m *execModel) View() tea.View   { return tea.NewView("") }
func (m *execModel) typed(s string)   { _, _ = m.w.Write([]byte(s)) }
func (m *execModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.keys.WriteString(key.Text)
	switch key.Text {
	case "e":
		m.in.EndRead()
		m.t0 = time.Now()
		return m, tea.Exec(editorRun{run: func() {
			m.wait = time.Since(m.t0)
			m.typed("d")
		}}, func(error) tea.Msg { m.typed("a"); return nil })
	case "a":
		return m, tea.Quit
	}
	return m, nil
}

// TestKeysAroundAnEditor runs a program that gives its terminal to an editor.
// A key typed while the editor runs and a key typed after it both arrive.
func TestKeysAroundAnEditor(t *testing.T) {
	r, w := inputReader(t)
	m := &execModel{in: r, w: w}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(r.Input()), tea.WithOutput(io.Discard), tea.WithoutSignals())
	go m.typed("e")
	if _, err := p.Run(); err != nil {
		t.Fatalf("the program ended with %v after the keys %q", err, m.keys.String())
	}
	if got := m.keys.String(); got != "eda" {
		t.Fatalf("got the keys %q, want eda", got)
	}
	t.Logf("the editor started after %v", m.wait)
}
