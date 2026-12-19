package play

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type screen struct {
	mu  sync.Mutex
	out strings.Builder
}

func (s *screen) write(p []byte) {
	s.mu.Lock()
	s.out.Write(p)
	s.mu.Unlock()
}

func (s *screen) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		got := s.out.String()
		s.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the screen never showed %q", want)
}

const doc = `<tml version="1">
  <state>{"out": ""}</state>
  <col>
    <text>Hello from the playground</text>
    <data bind="state.files" cmd="ls" format="lines"/>
    <button key="r" on-press="run('state.out', 'git status')">Run</button>
    <code value="{state.out}"/>
  </col>
</tml>`

func TestCheckReportsProblemsAndNotes(t *testing.T) {
	_, r := Check([]byte(`<tml version="1"><stat label="a" val="1"/></tml>`))
	if r.OK || len(r.Problems) == 0 || r.Problems[0].Line != 1 {
		t.Fatalf("a bad attribute gave %+v", r)
	}
	_, r = Check([]byte(doc))
	if !r.OK || len(r.Notes) != 1 || !strings.Contains(r.Notes[0].Message, Note+"ls") {
		t.Fatalf("a data element gave %+v", r)
	}
}

func TestPlayerDrawsAndRunsNoCommand(t *testing.T) {
	var s screen
	p := Start(60, 12, "dark", s.write)
	defer p.Close()
	if r := p.SetDocument([]byte(doc)); !r.OK {
		t.Fatalf("the document has problems: %+v", r)
	}
	s.waitFor(t, "Hello")
	p.Input([]byte("r"))
	s.waitFor(t, "Runs")
	if r := p.SetDocument([]byte("<tml")); r.OK {
		t.Fatal("a broken document checked OK")
	}
}
