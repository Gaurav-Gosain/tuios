package tmlview

import (
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"tuios.dev/loom"
	"tuios.dev/tml"
)

type fakeVerbs struct {
	mu    sync.Mutex
	doc   json.RawMessage
	state map[string]any
	sent  []map[string]any
}

func (f *fakeVerbs) VerbInto(name string, params map[string]any, _ bool, out any) error {
	if name != "tml-get" {
		return errors.New("no verb " + name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(map[string]any{"doc": f.doc, "state": f.state, "version": 1, "title": "Test"})
	return json.Unmarshal(raw, out)
}

func (f *fakeVerbs) Verb(name string, params map[string]any, _ bool) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "tml-input" {
		f.sent = append(f.sent, params)
	}
	return json.RawMessage("{}"), nil
}

func (f *fakeVerbs) HumanNonce() (string, error) { return "n", nil }

func (f *fakeVerbs) inputs() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.sent...)
}

func surface(t *testing.T, src string) (*fakeVerbs, *tml.Node) {
	t.Helper()
	doc, _, err := tml.Check([]byte(src), nil)
	if err != nil {
		t.Fatalf("the document does not check: %v", err)
	}
	st, err := tml.StoreFor(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeVerbs{doc: tml.FormatJSON(doc, false), state: st.State()}, doc
}

func tester(t *testing.T, f *fakeVerbs, dark bool, w, h float32) (*ui.Tester, *View, *[]string) {
	t.Helper()
	var toasts []string
	v := New(Options{Verbs: f, Surface: "s1", Mono: "JetBrainsMono Nerd Font Mono", Toast: func(x string) { toasts = append(toasts, x) }})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.PaneGap)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Radius(theme.PaneRadius), s.Background(theme.Pane)).Children(func() { v.View() })
		})
	}, w, h, ui.TesterOptions{Dark: dark})
	return tt, v, &toasts
}

func wait(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s: %q", what, tt.Texts())
}

const buildDoc = `<tml version="1" title="Build">
  <state>{"pct": 40, "step": "Compiling", "ok": 412, "bad": 4}</state>
  <card title="Build" meta="main">
    <text>Step: <b>{state.step}</b> at <c role="accent">{state.pct}%</c></text>
    <progress value="{state.pct / 100}" label="Progress"/>
    <row gap="3">
      <stat label="passed" value="{state.ok}" role="success"/>
      <stat label="failed" value="{state.bad}" role="error"/>
    </row>
  </card>
</tml>`

// TestDrawsWhatLoomDraws checks guios2 against loom, which draws the same
// document in cells for the TUI: every word loom shows must show here.
func TestDrawsWhatLoomDraws(t *testing.T) {
	docs := map[string]string{
		"build": buildDoc,
		"list": `<tml version="1" title="Agents">
  <state>{"agents": [{"name": "api", "state": "working"}, {"name": "docs", "state": "done"}, {"name": "tests", "state": "errored"}], "hide": false}</state>
  <col gap="1">
    <heading>Agents</heading>
    <status each="state.agents" as="a" state="{a.state}" label="{a.name}"/>
    <text if="{state.hide}">hidden words</text>
    <badge role="warning">three running</badge>
  </col>
</tml>`,
		"kv": `<tml version="1" title="Release">
  <state>{"tag": "v0.12.2", "date": "2026-11-09"}</state>
  <kv>
    <item k="Tag" v="{state.tag}"/>
    <item k="Date" v="{state.date}"/>
  </kv>
  <code lang="sh">git tag {state.tag}</code>
</tml>`,
		"form": `<tml version="1" title="Deploy">
  <state>{"env": "staging", "dry": true, "name": "web"}</state>
  <form on-submit="emit('deploy', form)">
    <input name="name" label="Service" bind="state.name"/>
    <select name="env" label="Target" bind="state.env" options='["staging", "production"]'/>
    <checkbox name="dry" label="Dry run" bind="state.dry"/>
    <button submit="true">Deploy</button>
  </form>
</tml>`,
	}
	word := regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.%:-]*`)
	for name, src := range docs {
		t.Run(name, func(t *testing.T) {
			f, doc := surface(t, src)
			l, err := loom.New(doc, nil)
			if err != nil {
				t.Fatal(err)
			}
			cells := strings.NewReplacer("[x]", "", "[ ]", "").Replace(l.Render(100, 30).String())
			tt, v, _ := tester(t, f, true, 900, 700)
			defer tt.Close()
			wait(t, tt, "the surface", func() bool { return len(tt.Texts()) > 2 })
			texts := tt.Texts()
			for _, sig := range v.text {
				texts = append(texts, sig.Peek())
			}
			got := strings.ToLower(strings.Join(texts, " "))
			for _, w := range word.FindAllString(cells, -1) {
				if !strings.Contains(got, strings.ToLower(strings.TrimRight(w, ".:"))) {
					t.Errorf("loom shows %q, guios2 does not.\nloom:\n%s\nguios2: %s", w, cells, got)
				}
			}
			if strings.Contains(got, "hidden words") {
				t.Error("guios2 drew a node whose if is false")
			}
		})
	}
}

func TestPatchReachesTheView(t *testing.T) {
	f, _ := surface(t, `<tml version="1"><state>{"n": 1}</state><text>count {state.n}</text></tml>`)
	tt, v, _ := tester(t, f, true, 600, 400)
	defer tt.Close()
	wait(t, tt, "the first state", func() bool { return tt.HasText("count 1") })
	v.Event(&proto.TMLChange{Surface: "s1", Version: 2, Ops: []byte(`[{"op":"replace","path":"/n","value":7}]`)})
	tt.Frame()
	if !tt.HasText("count 7") {
		t.Fatalf("after the patch: %q", tt.Texts())
	}
	v.Event(&proto.TMLChange{Surface: "s1", Closed: true})
	tt.Frame()
	if !tt.HasText("The surface is closed.") {
		t.Fatalf("no closed note: %q", tt.Texts())
	}
}

func TestButtonRunsItsActions(t *testing.T) {
	f, _ := surface(t, `<tml version="1"><state>{"n": 1}</state><col><text>n is {state.n}</text>
  <button on-press="set('n', state.n + 1); emit('bumped', state.n)">Bump</button></col></tml>`)
	tt, _, _ := tester(t, f, true, 600, 400)
	defer tt.Close()
	wait(t, tt, "the button", func() bool { return tt.HasExactText("Bump") })
	if err := tt.Click("Bump"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "the new state", func() bool { return tt.HasText("n is 2") && len(f.inputs()) == 1 })
	in := f.inputs()[0]
	raw, _ := json.Marshal(in)
	if !strings.Contains(string(raw), `"path":"/n"`) || !strings.Contains(string(raw), `"name":"bumped"`) || in["human_nonce"] != "n" {
		t.Fatalf("tml-input sent %s", raw)
	}
}

func TestTypingInABoundFieldKeepsTheFocus(t *testing.T) {
	f, _ := surface(t, `<tml version="1"><state>{"name": ""}</state><col><text>hi {state.name}</text>
  <input name="name" label="Name" bind="state.name"/></col></tml>`)
	tt, _, _ := tester(t, f, true, 600, 400)
	defer tt.Close()
	wait(t, tt, "the field", func() bool { return tt.HasExactText("Name") })
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("ab")
	wait(t, tt, "the state", func() bool { return tt.HasText("hi ab") })
	tt.Type("c")
	wait(t, tt, "the third letter", func() bool { return tt.HasText("hi abc") })
	if !tt.Focused("Name") {
		t.Fatal("the field lost the focus when the state changed")
	}
}

func TestPaneActionAsksFirst(t *testing.T) {
	f, _ := surface(t, `<tml version="1"><button on-press="pane('send-text', {text: 'make test'})">Run</button></tml>`)
	tt, _, _ := tester(t, f, true, 600, 400)
	defer tt.Close()
	wait(t, tt, "the button", func() bool { return tt.HasExactText("Run") })
	if err := tt.Click("Run"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "the question", func() bool { return tt.HasText("The surface wants to type \"make test\" in its pane.") })
	if len(f.inputs()) != 0 {
		t.Fatal("the action ran before Allow")
	}
	if err := tt.Click("Allow"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "the action", func() bool { return len(f.inputs()) == 1 })
}

func TestFrames(t *testing.T) {
	out := os.Getenv("GUIOS2_FRAMES")
	if out == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	src := `<tml version="1" title="Deploy">
  <state>{"pct": 62, "step": "Linking", "ok": 412, "bad": 4, "env": "staging", "dry": true, "name": "web",
    "agents": [{"name": "api", "state": "working"}, {"name": "docs", "state": "done"}, {"name": "tests", "state": "errored"}]}</state>
  <col gap="2">
    <heading>Release 0.14</heading>
    <grid cols="2" gap="2">
      <card title="Build" meta="main">
        <text>Step: <b>{state.step}</b> at <c role="accent">{state.pct}%</c></text>
        <progress value="{state.pct / 100}" label="Progress"/>
        <row gap="4">
          <stat label="passed" value="{state.ok}" role="success"/>
          <stat label="failed" value="{state.bad}" role="error"/>
        </row>
      </card>
      <card title="Agents">
        <status each="state.agents" as="a" state="{a.state}" label="{a.name}"/>
        <row gap="1"><badge role="warning">one running</badge><badge role="success">one done</badge></row>
      </card>
    </grid>
    <card title="Deploy">
      <form on-submit="emit('deploy', form)">
        <input name="name" label="Service" bind="state.name"/>
        <select name="env" label="Target" bind="state.env" options='["staging", "production"]'/>
        <checkbox name="dry" label="Dry run" bind="state.dry"/>
        <kv><item k="Tag" v="v0.14.0"/><item k="Owner" v="release bot"/></kv>
        <row gap="1"><button submit="true">Deploy</button><button on-press="emit('cancel')">Cancel</button></row>
      </form>
    </card>
  </col>
</tml>`
	for _, dark := range []bool{true, false} {
		f, _ := surface(t, src)
		tt, _, _ := tester(t, f, dark, 900, 640)
		tt.SetScale(2)
		wait(t, tt, "the surface", func() bool { return tt.HasExactText("Deploy") })
		tt.MoveTo(ui.Point{X: 880, Y: 10})
		for range 10 {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}
		name := "tml-light.png"
		if dark {
			name = "tml-dark.png"
		}
		fh, err := os.Create(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(fh, tt.Image()); err != nil {
			t.Fatal(err)
		}
		fh.Close()
		tt.Close()
	}
}
