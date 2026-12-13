package app

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/tml"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const tmlPaneTestDoc = `<tml version="1" title="Count">
  <state>{"n": 1}</state>
  <col>
    <text>N-IS-{state.n}</text>
    <button key="f" on-press="set('state.n', 5)">Bump</button>
    <button key="e" on-press="emit('hello')">Hello</button>
  </col>
</tml>`

type tmlPaneCalls struct {
	mu      sync.Mutex
	calls   []tmlPaneCallRec
	version uint64
	state   string
}

type tmlPaneCallRec struct {
	verb   string
	params map[string]any
}

func (f *tmlPaneCalls) call(t *testing.T) TMLPaneCall {
	doc, err := tml.ParseXML([]byte(tmlPaneTestDoc), nil)
	if err != nil {
		t.Fatalf("parse the test document: %v", err)
	}
	docJSON := tml.FormatJSON(doc, false)
	return func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, tmlPaneCallRec{verb: verb, params: params})
		switch verb {
		case "tml-get":
			raw, _ := json.Marshal(map[string]any{"surface": "s1", "window_id": "w1", "title": "Count",
				"version": f.version, "doc_version": 1, "doc": json.RawMessage(docJSON), "state": json.RawMessage(f.state)})
			return raw, nil
		case "tml-input":
			if params["ops"] != nil {
				f.version++
			}
			return json.RawMessage(`{"version":` + jsonNum(f.version) + `}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
}

func jsonNum(n uint64) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}

func (f *tmlPaneCalls) of(verb string) []tmlPaneCallRec {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []tmlPaneCallRec
	for _, c := range f.calls {
		if c.verb == verb {
			out = append(out, c)
		}
	}
	return out
}

func (f *tmlPaneCalls) run(t *testing.T, v *TMLPaneView, cmd tea.Cmd) bool {
	t.Helper()
	queue := []tea.Cmd{cmd}
	quit := false
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		got := make(chan tea.Msg, 1)
		go func() { got <- c() }()
		var msg tea.Msg
		select {
		case msg = <-got:
		case <-time.After(200 * time.Millisecond):
			continue
		}
		switch msg := msg.(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case tea.QuitMsg:
			quit = true
		default:
			_, next := v.Update(msg)
			queue = append(queue, next)
		}
	}
	return quit
}

func newTMLPaneTest(t *testing.T, o TMLPaneOptions) (*TMLPaneView, *tmlPaneCalls) {
	t.Helper()
	f := &tmlPaneCalls{version: 1, state: `{"n": 1}`}
	o.Surface, o.Session, o.Call = "s1", "work", f.call(t)
	if o.Nonce == nil && o.NoInput == "" {
		o.Nonce = func() string { return "nonce-1" }
	}
	v := NewTMLPaneView(NewOS(OSOptions{UserConfig: config.DefaultConfig()}), o)
	v.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	f.run(t, v, v.Init())
	v.View()
	return v, f
}

func tmlPaneText(v *TMLPaneView) string {
	return ansi.Strip(v.View().Content)
}

func TestTMLPaneViewDrawsTheSurface(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{})
	if got := f.of("tml-get"); len(got) != 1 || got[0].params["surface"] != "s1" {
		t.Fatalf("the view read the surface with %+v, want one tml-get of s1", got)
	}
	text := tmlPaneText(v)
	if !strings.Contains(text, "N-IS-1") || !strings.Contains(text, "Bump") {
		t.Fatalf("the view does not draw the document:\n%s", text)
	}
	if strings.Contains(text, "cannot draw") {
		t.Fatalf("the view draws the placeholder:\n%s", text)
	}
	if title := v.View().WindowTitle; title != "Count" {
		t.Fatalf("the terminal title is %q, want the surface's title", title)
	}
}

func TestTMLPaneViewSendsAStateChange(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{})
	_, cmd := v.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	f.run(t, v, cmd)
	inputs := f.of("tml-input")
	if len(inputs) != 1 {
		t.Fatalf("the key sent %d tml-input calls, want 1", len(inputs))
	}
	p := inputs[0].params
	if p["human_nonce"] != "nonce-1" || p["surface"] != "s1" {
		t.Fatalf("tml-input params %v do not carry the surface and the nonce", p)
	}
	ops, _ := json.Marshal(p["ops"])
	if !strings.Contains(string(ops), `"path":"/n"`) || !strings.Contains(string(ops), `"value":5`) {
		t.Fatalf("tml-input ops are %s, want /n set to 5", ops)
	}
	if text := tmlPaneText(v); !strings.Contains(text, "N-IS-5") {
		t.Fatalf("the view does not show its own change:\n%s", text)
	}

	f.run(t, v, func() tea.Msg {
		return TMLPanePush{Version: 2, DocVersion: 1, Ops: json.RawMessage(`[{"op":"add","path":"/n","value":5}]`)}
	})
	if n := len(f.of("tml-get")); n != 1 {
		t.Fatalf("the push of the view's own change read the surface again (%d tml-get)", n)
	}
	if text := tmlPaneText(v); !strings.Contains(text, "N-IS-5") {
		t.Fatalf("the push of the view's own change rolled it back:\n%s", text)
	}
}

func TestTMLPaneViewSendsAnEmit(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{})
	_, cmd := v.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	f.run(t, v, cmd)
	inputs := f.of("tml-input")
	if len(inputs) != 1 {
		t.Fatalf("the key sent %d tml-input calls, want 1", len(inputs))
	}
	events, _ := json.Marshal(inputs[0].params["events"])
	if !strings.Contains(string(events), `"name":"hello"`) {
		t.Fatalf("tml-input events are %s, want hello", events)
	}
}

func TestTMLPaneViewAppliesAPushedPatch(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{})
	f.run(t, v, func() tea.Msg {
		return TMLPanePush{Version: 2, DocVersion: 1, Ops: json.RawMessage(`[{"op":"replace","path":"/n","value":9}]`)}
	})
	if text := tmlPaneText(v); !strings.Contains(text, "N-IS-9") {
		t.Fatalf("the pushed patch did not change the view:\n%s", text)
	}
	if n := len(f.of("tml-get")); n != 1 {
		t.Fatalf("a patch right after the version held read the surface again (%d tml-get)", n)
	}

	f.mu.Lock()
	f.version, f.state = 7, `{"n": 12}`
	f.mu.Unlock()
	f.run(t, v, func() tea.Msg {
		return TMLPanePush{Version: 7, DocVersion: 1, Ops: json.RawMessage(`[{"op":"replace","path":"/n","value":12}]`)}
	})
	if n := len(f.of("tml-get")); n != 2 {
		t.Fatalf("a push past a gap did not read the surface again (%d tml-get)", n)
	}
	if text := tmlPaneText(v); !strings.Contains(text, "N-IS-12") {
		t.Fatalf("the surface read after a gap is not drawn:\n%s", text)
	}
}

func TestTMLPaneViewEndsWhenTheSurfaceCloses(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{})
	_, cmd := v.Update(TMLPanePush{Version: 2, DocVersion: 1, Closed: true})
	if !v.Closed() {
		t.Fatal("the view does not say the surface closed")
	}
	if !f.run(t, v, cmd) {
		t.Fatal("the view did not quit when the surface closed")
	}
}

func TestTMLPaneViewPopupClosesOnEsc(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{Popup: true})
	_, cmd := v.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	f.run(t, v, cmd)
	inputs := f.of("tml-input")
	if len(inputs) != 1 || inputs[0].params["close"] != true {
		t.Fatalf("esc in a popup sent %+v, want one tml-input that closes", inputs)
	}
}

func TestTMLPaneViewReadOnly(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{NoInput: "Input is off: NO-INPUT-WHY"})
	_, cmd := v.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	f.run(t, v, cmd)
	if n := len(f.of("tml-input")); n != 0 {
		t.Fatalf("a read-only view sent %d tml-input calls", n)
	}
	text := tmlPaneText(v)
	if !strings.Contains(text, "N-IS-1") || !strings.Contains(text, "NO-INPUT-WHY") {
		t.Fatalf("a read-only view must draw the surface and say why input is off:\n%s", text)
	}
}
