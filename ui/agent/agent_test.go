package agent_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

var fruits = []string{"Apple", "Apricot", "Banana", "Blackberry", "Blueberry", "Cherry", "Coconut", "Date",
	"Fig", "Grape", "Guava", "Kiwi", "Lemon", "Lime", "Lychee", "Mango", "Melon", "Nectarine", "Olive",
	"Orange", "Papaya", "Peach", "Pear", "Plum", "Quince", "Raspberry", "Strawberry", "Tomato"}

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

type app struct {
	f      *ui.Frame
	link   *agent.Link
	in     chan ui.Event
	done   chan struct{}
	tabs   kit.Tabs
	list   kit.List[string]
	search kit.Input
	token  kit.Input
	focus  hit.ID
	saved  int
	ripe   bool
	modal  bool
	deaf   bool
	save   cell.Rect
	check  cell.Rect
	once   sync.Once
}

func newApp(t *testing.T) *app {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#000000"), Ink: token.Hex("#fffaf1"), Accent: token.Hex("#6b50ff")}).Fit(token.TrueColor)
	a := &app{f: ui.NewFrame(60, 16, th), in: make(chan ui.Event, 256), done: make(chan struct{})}
	a.link = &agent.Link{Post: func(ev ui.Event) { a.in <- ev }}
	a.tabs = kit.Tabs{ID: hit.Key("view"), Name: "view", Items: []kit.Tab{{Label: "Fruits"}, {Label: "Veg"}}}
	a.list = kit.List[string]{ID: hit.Key("fruits"), Name: "fruits",
		Items: func(i int) string { return fruits[i] }, Len: func() int { return len(fruits) }}
	a.list.Label = func(i int) string { return fruits[i] }
	a.search = kit.Input{ID: hit.Key("search"), Name: "search", Placeholder: "Search"}
	a.token = kit.Input{ID: hit.Key("token"), Name: "token", Placeholder: "Token", Mask: '*'}
	a.token.SetValue("s3cret")
	a.focus = a.list.ID
	a.draw()
	go a.run()
	t.Cleanup(a.stop)
	return a
}

func (a *app) stop() {
	a.once.Do(func() { close(a.in); <-a.done })
}

func (a *app) run() {
	defer close(a.done)
	for ev := range a.in {
		a.f.Seen = max(a.f.Seen, ev.Agent)
		a.update(ev)
		a.draw()
	}
}

func (a *app) update(ev ui.Event) {
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press {
		if r, ok := a.f.Hits.At(ev.Mouse.X, ev.Mouse.Y); ok {
			switch {
			case r.ID == hit.Key("save"):
				a.saved++
				return
			case r.ID == hit.Key("ripe"):
				a.ripe = !a.ripe
				return
			case r.ID == a.list.ID.Sub(r.Index):
				a.focus = a.list.ID
			case r.ID == a.tabs.ID.Sub(r.Index):
				a.focus = a.tabs.ID
			case r.ID == a.search.ID || r.ID == a.token.ID:
				a.focus = r.ID
			}
		}
	}
	if ev.Kind == ui.MouseEvent {
		a.list.Update(ev)
		a.tabs.Update(ev)
		a.search.Update(ev)
		a.token.Update(ev)
		return
	}
	if a.deaf {
		return
	}
	switch a.focus {
	case a.list.ID:
		a.list.Update(ev)
	case a.tabs.ID:
		a.tabs.Update(ev)
	case a.search.ID:
		a.search.Update(ev)
	case a.token.ID:
		a.token.Update(ev)
	}
}

func (a *app) draw() {
	f := a.f
	a.link.Begin(f)
	f.Begin(now)
	f.Focus = a.focus
	f.FillSlot(f.Rect(), ui.Surface, 0)
	a.list.Focused = a.focus == a.list.ID
	a.tabs.Focused = a.focus == a.tabs.ID
	a.tabs.Draw(f, cell.Rect{X: 1, Y: 0, W: 30, H: 1})
	a.list.Draw(f, cell.Rect{X: 1, Y: 2, W: 20, H: 8}, func(f *ui.Frame, r cell.Rect, it string, st token.State) {
		f.Text(r.X+2, r.Y, it, f.Style(ui.TextInk, 0), r.W-2)
	})
	a.search.Draw(f, cell.Rect{X: 24, Y: 2, W: 20, H: 1}, 0)
	a.token.Draw(f, cell.Rect{X: 24, Y: 4, W: 20, H: 1}, 0)
	a.save = cell.Rect{X: 24, Y: 6, W: kit.ButtonWidth("Save"), H: 1}
	kit.Button(f, a.save.X, a.save.Y, "Save", kit.Primary, 0)
	f.Region(hit.Region{Rect: a.save, ID: hit.Key("save"), Kind: hit.Button})
	a.check = cell.Rect{X: 24, Y: 8, W: kit.Checkbox(f, 24, 8, "Ripe", a.ripe, 0), H: 1}
	f.Region(hit.Region{Rect: a.check, ID: hit.Key("ripe"), Kind: hit.Button})
	if f.Reporting() {
		f.Report(&ui.Node{ID: hit.Key("save"), Name: "save", Kind: "button", Label: "Save", Rect: a.save, Acts: ui.CanPress, Cursor: -1})
		var fl ui.NodeFlag
		if a.ripe {
			fl = ui.NodeChecked
		}
		f.Report(&ui.Node{ID: hit.Key("ripe"), Name: "ripe", Kind: "checkbox", Label: "Ripe", Rect: a.check, Acts: ui.CanToggle, Flags: fl, Cursor: -1})
	}
	if a.modal {
		f.Hits.Trap(hit.Key("modal"))
	}
	f.End()
	a.link.End(f)
}

func part(t *testing.T, tr agent.Tree, ref string) agent.Part {
	t.Helper()
	for _, p := range tr.Parts {
		if p.Ref == ref {
			return p
		}
	}
	t.Fatalf("no part %q in %v", ref, tr.Text())
	return agent.Part{}
}

func TestSnapshot(t *testing.T) {
	a := newApp(t)
	tr, err := a.link.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, p := range tr.Parts {
		refs = append(refs, p.Kind+" "+p.Ref)
	}
	want := []string{"tabs view", "list fruits", "input search", "input token", "button save", "checkbox ripe"}
	if !slices.Equal(refs, want) {
		t.Fatalf("parts %v, want %v", refs, want)
	}
	if p := part(t, tr, "fruits"); p.Value != "Apple" || len(p.Items) != len(fruits) || p.Cursor != 0 {
		t.Errorf("fruits = %+v", p)
	}
	if tr.Focus != "fruits" {
		t.Errorf("focus %q, want fruits", tr.Focus)
	}
	tok := part(t, tr, "token")
	if tok.Value != "" || !slices.Contains(tok.State, "secret") {
		t.Errorf("token leaks: %+v", tok)
	}
	text := tr.Text()
	if strings.Contains(text, "s3cret") || strings.Contains(strings.Join(tr.Screen, "\n"), "s3cret") {
		t.Errorf("the secret is in the snapshot:\n%s", text)
	}
	for _, s := range []string{"list fruits = \"Apple\" (focused) [select]", "  > Apple", "button save \"Save\" [press]", "--- screen"} {
		if !strings.Contains(text, s) {
			t.Errorf("text has no %q:\n%s", s, text)
		}
	}
}

func TestAct(t *testing.T) {
	cases := []struct {
		name  string
		steps []agent.Step
		check func(t *testing.T, a *app, r agent.Result)
	}{
		{"select a row in view", []agent.Step{{Ref: "fruits", Action: "select", Args: []string{"Cherry"}}},
			func(t *testing.T, a *app, r agent.Result) {
				if p := part(t, r.Tree, "fruits"); p.Value != "Cherry" {
					t.Errorf("value %q", p.Value)
				}
				if len(r.Changes) == 0 || r.Changes[0] != (agent.Change{Ref: "fruits", Field: "value", From: "Apple", To: "Cherry"}) {
					t.Errorf("changes %+v", r.Changes)
				}
			}},
		{"select a row out of view, by label and by index", []agent.Step{
			{Ref: "fruits", Action: "select", Args: []string{"strawberry"}},
			{Ref: "fruits", Action: "select", Args: []string{"#12"}},
		}, func(t *testing.T, a *app, r agent.Result) {
			if p := part(t, r.Tree, "fruits"); p.Value != "Lemon" || a.list.Cursor != 12 {
				t.Errorf("value %q cursor %d", p.Value, a.list.Cursor)
			}
		}},
		{"select a tab", []agent.Step{{Ref: "view", Action: "select", Args: []string{"Veg"}}},
			func(t *testing.T, a *app, r agent.Result) {
				if a.tabs.Active != 1 {
					t.Errorf("active %d", a.tabs.Active)
				}
			}},
		{"fill, then type", []agent.Step{
			{Ref: "search", Action: "type", Args: []string{"old"}},
			{Ref: "search", Action: "fill", Args: []string{"black", "berry"}},
			{Ref: "search", Action: "type", Args: []string{"!"}},
		}, func(t *testing.T, a *app, r agent.Result) {
			if v := a.search.Value(); v != "black berry!" {
				t.Errorf("value %q", v)
			}
			if p := part(t, r.Tree, "search"); p.Value != "black berry!" || r.Tree.Focus != "search" {
				t.Errorf("part %+v focus %q", p, r.Tree.Focus)
			}
		}},
		{"press and toggle", []agent.Step{
			{Ref: "save", Action: "press"}, {Ref: "save", Action: "press"}, {Ref: "ripe", Action: "toggle"},
		}, func(t *testing.T, a *app, r agent.Result) {
			if a.saved != 2 || !a.ripe {
				t.Errorf("saved %d ripe %v", a.saved, a.ripe)
			}
			if !slices.Contains(part(t, r.Tree, "ripe").State, "checked") {
				t.Errorf("ripe not checked in the tree")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newApp(t)
			r, err := a.link.Act(context.Background(), c.steps)
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, a, r)
		})
	}
}

func TestActRefuses(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	for _, c := range []struct {
		step agent.Step
		want string
	}{
		{agent.Step{Ref: "nope", Action: "press"}, "no part"},
		{agent.Step{Ref: "fruits", Action: "press"}, "does not take press"},
		{agent.Step{Ref: "fruits", Action: "select", Args: []string{"Durian"}}, "no item"},
		{agent.Step{Ref: "save", Action: "jump"}, "unknown action"},
	} {
		if _, err := a.link.Act(ctx, []agent.Step{c.step}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: error %v, want %q", c.step, err, c.want)
		}
	}
	a.link.Allow = func(s agent.Step) error {
		if s.Ref == "save" {
			return fmt.Errorf("saving is for the person")
		}
		return nil
	}
	if _, err := a.link.Act(ctx, []agent.Step{{Ref: "save", Action: "press"}}); err == nil || a.saved != 0 {
		t.Errorf("allow did not refuse: %v, saved %d", err, a.saved)
	}
}

func TestActBlockedUnderDialog(t *testing.T) {
	a := newApp(t)
	a.modal = true
	tr, err := a.link.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p := part(t, tr, "fruits"); !slices.Contains(p.State, "blocked") || len(p.Actions) != 0 {
		t.Errorf("fruits under the dialog: %+v", p)
	}
	_, err = a.link.Act(context.Background(), []agent.Step{{Ref: "fruits", Action: "select", Args: []string{"Kiwi"}}})
	if err == nil || !strings.Contains(err.Error(), "dialog") {
		t.Errorf("error %v", err)
	}
}

func TestServe(t *testing.T) {
	dir, err := os.MkdirTemp("", "uiag")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	a := newApp(t)
	ln, err := agent.Listen(filepath.Join(dir, "s", "app.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() { _ = a.link.Serve(ln) }()
	fi, err := os.Stat(filepath.Join(dir, "s", "app.sock"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v, %v", fi.Mode(), err)
	}
	c, err := agent.Dial(filepath.Join(dir, "s", "app.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r, err := c.Do(agent.Request{Op: "act", Text: true, Steps: []agent.Step{{Ref: "fruits", Action: "select", Args: []string{"Fig"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "list fruits = \"Fig\"") || len(r.Changes) == 0 {
		t.Errorf("response %+v", r)
	}
	if _, err := c.Do(agent.Request{Op: "dance"}); err == nil {
		t.Error("an unknown op did not fail")
	}
}

// TestNoCostWhenIdle checks that a link with no agent waiting adds no
// allocation to a warm draw.
func TestNoCostWhenIdle(t *testing.T) {
	a := newApp(t)
	if _, err := a.link.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.stop()
	idle := testing.AllocsPerRun(50, a.draw)
	a.link = &agent.Link{}
	bare := testing.AllocsPerRun(50, a.draw)
	if idle != bare {
		t.Errorf("a warm draw allocates %v times with an idle link and %v times without one", idle, bare)
	}
}

func TestListenRefusesAnOpenDirectory(t *testing.T) {
	dir, err := os.MkdirTemp("", "uiag")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	open := filepath.Join(dir, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if ln, err := agent.Listen(filepath.Join(open, "app.sock")); err == nil {
		_ = ln.Close()
		t.Fatal("Listen took a directory others can open")
	}
	if _, err := os.Stat(filepath.Join(open, "app.sock")); err == nil {
		t.Error("Listen made the socket before it refused")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(open, link); err != nil {
		t.Fatal(err)
	}
	if ln, err := agent.Listen(filepath.Join(link, "app.sock")); err == nil {
		_ = ln.Close()
		t.Fatal("Listen took a link to a directory")
	}
}

func TestActReportsAStepTheAppIgnored(t *testing.T) {
	a := newApp(t)
	a.deaf = true
	_, err := a.link.Act(context.Background(), []agent.Step{{Ref: "fruits", Action: "select", Args: []string{"Tomato"}}})
	if err == nil || !strings.Contains(err.Error(), "did not move it") {
		t.Errorf("error %v", err)
	}
}

func TestGeneratedRefsRespectNamedControls(t *testing.T) {
	th := token.MustDerive(token.Seeds{Accent: token.Hex("#6b50ff")}).Fit(token.TrueColor)
	f := ui.NewFrame(30, 6, th)
	f.Begin(now)
	var rec agent.Recorder
	f.Reporter = &rec
	for i, name := range []string{"row", "row", "row.2", "row"} {
		f.Report(&ui.Node{ID: hit.Key(fmt.Sprintf("button%d", i)), Name: name, Kind: "button", Rect: cell.Rect{X: 1, Y: i, W: 4, H: 1}, Acts: ui.CanPress, Cursor: -1})
	}
	tree := rec.Tree(f)
	if len(tree.Parts) != 4 {
		t.Fatalf("Expected four buttons. Got %d.", len(tree.Parts))
	}
	for i, name := range []string{"row", "row.3", "row.2", "row.4"} {
		if got := tree.Parts[i].Ref; got != name {
			t.Errorf("Button %d has ID %q. Expected %q.", i, got, name)
		}
		evs, err := agent.Plan(&tree, agent.Step{Ref: name, Action: "press"})
		if err != nil || len(evs) == 0 || evs[0].Mouse.Y != i {
			t.Errorf("The press for %q missed row %d. Got %v and %v.", name, i, evs, err)
		}
	}
}
