package palette

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

type sent struct {
	method string
	params any
}

type fakeDaemon struct {
	mu   sync.Mutex
	sent []sent
}

func (f *fakeDaemon) Go(method string, params any, fn func(error)) {
	f.mu.Lock()
	f.sent = append(f.sent, sent{method, params})
	f.mu.Unlock()
	if fn != nil {
		fn(nil)
	}
}

func (f *fakeDaemon) last(method string) (any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range slices.Backward(f.sent) {
		if s.method == method {
			return s.params, true
		}
	}
	return nil, false
}

func state() *proto.State {
	st := &proto.State{Viewed: "s0"}
	for i := range 12 {
		id := fmt.Sprintf("s%d", i)
		ss := proto.Session{ID: id, Name: fmt.Sprintf("session %d", i), Project: "devbox", Workspace: 1,
			Workspaces: []proto.Workspace{{N: 1, Panes: 1}, {N: 2, Panes: 1}}}
		if i == 0 {
			ss.Panes = []proto.Pane{{ID: "a", Title: "auth refresh", Process: "claude", Agent: "claude", Status: proto.Waiting}, {ID: "b", Title: "go test", Process: "zsh"}}
			ss.Layout = &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "a"}, B: &proto.Layout{Pane: "b"}}
			ss.Focus = "a"
			ss.Status = proto.Waiting
		} else {
			ss.Panes = []proto.Pane{{ID: id + "p", Title: "shell " + id, Process: "zsh"}}
			ss.Focus = id + "p"
		}
		ss.Pane = ss.Panes[0]
		st.Sessions = append(st.Sessions, ss)
	}
	return st
}

type rig struct {
	tt    *ui.Tester
	st    *store.Store
	d     *fakeDaemon
	pal   *Palette
	gt    *Palette
	reg   *actions.Registry
	asker *dialog.Asker
	toast []string
	set   *ui.Signal[settings.Settings]
}

func setup(t *testing.T) *rig {
	t.Helper()
	r := &rig{d: &fakeDaemon{}}
	r.st = store.New(r.d)
	r.st.Conn.Set(store.Conn{Phase: store.Connected})
	r.st.Apply(state())
	sh := shell.New(r.st, shell.Options{})
	reg := actions.NewRegistry()
	r.asker = dialog.NewAsker()
	cfg := config.DefaultConfig()
	r.pal = New(r.st, reg, func() *config.UserConfig { return cfg })
	r.set = ui.NewSignalFunc(settings.Default(), func(a, b settings.Settings) bool { return false })
	reg.Missing = func(e actions.Entry) { r.toast = append(r.toast, e.Title) }
	r.reg = reg
	h := actions.NewHandlers(reg, actions.Deps{Store: r.st, Ask: r.asker.Ask, Notify: func(t string) { r.toast = append(r.toast, t) },
		Sidebar: sh.SidebarShown, Settings: r.set, Config: func() *config.UserConfig { return cfg }, Palette: r.pal.Show,
		Goto: func(q string) { r.gt.ShowWith(q) }, NewAgent: func() {}, Quit: func() {}, Post: func(fn func()) { fn() }})
	r.gt = NewGoto(r.st, func() *config.UserConfig { return cfg }, GotoDeps{
		RenameSession: h.RenameSession, RenameWorkspace: h.RenameWorkspace, NewSession: h.NewSession})
	r.tt = ui.NewTester(func() {
		sh.View()
		h.View()
		r.pal.View()
		r.gt.View()
		r.asker.View()
	}, 1440, 900)
	t.Cleanup(r.tt.Close)
	t.Cleanup(func() {
		if w := r.tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	return r
}

func (r *rig) open(t *testing.T) {
	t.Helper()
	r.tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	r.tt.Frame()
	if !r.pal.Open.Peek() {
		t.Fatal("the palette did not open")
	}
}

func (r *rig) search(t *testing.T, q string) {
	t.Helper()
	r.open(t)
	r.tt.Type(q)
	r.tt.Frame()
}

func TestOpensWithSessionsPanesAndCommands(t *testing.T) {
	r := setup(t)
	r.open(t)
	for _, want := range []string{"Sessions", "session 0", "Panes", "auth refresh"} {
		if !r.tt.HasText(want) {
			t.Errorf("no %q in %q", want, r.tt.Texts())
		}
	}
	if got := r.pal.Chosen.Peek(); got != "s:s0" {
		t.Errorf("chosen %q, want the first session", got)
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.pal.Open.Peek() {
		t.Error("Escape did not close the palette")
	}
}

func TestEnterSelectsASession(t *testing.T) {
	r := setup(t)
	r.search(t, "session 7")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if got := r.st.Selected.Peek(); got != "s7" || r.pal.Open.Peek() {
		t.Fatalf("selected %q, open %v", got, r.pal.Open.Peek())
	}
}

func TestArrowsMoveAndEnterRunsAnAction(t *testing.T) {
	r := setup(t)
	r.search(t, "equalize")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	p, ok := r.d.last("arrange")
	if !ok || p.(proto.ArrangeParams).Op != "equalize" || p.(proto.ArrangeParams).Session != "s0" {
		t.Fatalf("arrange sent %v", p)
	}
	r.search(t, "workspace")
	first := r.pal.Chosen.Peek()
	r.tt.Key(0, ui.KeyDown)
	r.tt.Frame()
	if r.pal.Chosen.Peek() == first {
		t.Fatal("Down did not move the choice")
	}
	r.tt.Key(0, ui.KeyUp)
	r.tt.Frame()
	if r.pal.Chosen.Peek() != first {
		t.Fatal("Up did not move the choice back")
	}
}

func TestRenameAsksForTheName(t *testing.T) {
	r := setup(t)
	r.search(t, "rename session")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if !r.tt.HasText("Rename the session session 0?") {
		t.Fatalf("no rename question in %q", r.tt.Texts())
	}
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type("web")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	p, ok := r.d.last("rename")
	if !ok || p.(proto.RenameParams).Name != "web" || p.(proto.RenameParams).ID != "s0" {
		t.Fatalf("rename sent %v", p)
	}
}

func TestCloseABusySessionAsksFirst(t *testing.T) {
	r := setup(t)
	r.search(t, "close session")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if _, ok := r.d.last("close"); ok {
		t.Fatal("a busy session closed with no question")
	}
	if r.asker.Shown.Peek() == nil {
		t.Fatalf("no question in %q", r.tt.Texts())
	}
	if err := r.tt.Click(r.asker.Shown.Peek().Action); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if p, ok := r.d.last("close"); !ok || p.(proto.CloseParams).ID != "s0" {
		t.Fatalf("close sent %v", p)
	}
	if r.st.Selected.Peek() != "s1" {
		t.Errorf("the stage shows %q after its session closed", r.st.Selected.Peek())
	}
}

func TestEntriesNothingRunsAreOff(t *testing.T) {
	r := setup(t)
	r.search(t, "open mailbox")
	if !r.tt.HasText("Not available yet") {
		t.Fatalf("the mailbox entry is not marked: %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if len(r.toast) != 0 {
		t.Errorf("an entry nothing runs ran: %v", r.toast)
	}
}

func TestTextSizeSavesTheSetting(t *testing.T) {
	r := setup(t)
	before := r.set.Peek().FontSize
	r.search(t, "bigger")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if got := r.set.Peek().FontSize; got != before+1 {
		t.Fatalf("font size %v after bigger, was %v", got, before)
	}
}

func TestHighlightFollowsTheQuery(t *testing.T) {
	r := setup(t)
	r.search(t, "p")
	r.tt.Type("ane")
	r.tt.Frame()
	for _, it := range r.pal.Items() {
		if it.Title != "Pane left" {
			continue
		}
		var m fuzzy.Matcher
		_, hits, ok := match(&m, "pane", it)
		if !ok || len(hits) != 4 {
			t.Fatalf("pane on %q: hits %v", it.Title, hits)
		}
	}
}

func TestTypingMakesOnlyTheRows(t *testing.T) {
	r := setup(t)
	r.open(t)
	before := r.tt.Stats()
	r.tt.Type("s")
	r.tt.Frame()
	made := r.tt.Stats().Made - before.Made
	t.Logf("a letter made %d nodes", made)
	if made > 400 {
		t.Errorf("a letter made %d nodes: rows out of view are made", made)
	}
}

func TestCatalogCoversEveryEntry(t *testing.T) {
	r := setup(t)
	byArea := map[actions.Area][]string{}
	for _, e := range actions.Catalog() {
		if e.Title == "" || e.Area == "" {
			t.Errorf("entry %q has no title or area", e.ID)
		}
		reg := r.pal.reg
		state := "runs"
		if !reg.Runs(e) {
			state = "later"
		}
		byArea[e.Area] = append(byArea[e.Area], state+" "+e.ID)
	}
	out := os.Getenv("GUIOS2_OWNERS")
	if out == "" {
		return
	}
	var b strings.Builder
	areas := make([]string, 0, len(byArea))
	for a := range byArea {
		areas = append(areas, string(a))
	}
	sort.Strings(areas)
	for _, a := range areas {
		ids := byArea[actions.Area(a)]
		sort.Strings(ids)
		fmt.Fprintf(&b, "## %s (%d)\n\n", a, len(ids))
		for _, id := range ids {
			fmt.Fprintf(&b, "- %s\n", id)
		}
		b.WriteString("\n")
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestFrame writes 2x frames of the palette to $GUIOS2_FRAMES.
func TestFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		r := setup(t)
		r.tt.SetScale(2)
		r.tt.SetDark(dark)
		r.open(t)
		r.tt.Type("pane")
		r.tt.Frame()
		r.tt.Advance(300 * time.Millisecond)
		r.tt.Frame()
		name := map[bool]string{true: "palette-dark.png", false: "palette-light.png"}[dark]
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, r.tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestExactPaneBeatSessionDetail(t *testing.T) {
	r := setup(t)
	far := &proto.State{Sessions: []proto.Session{{ID: "lab", Name: "Atlas", Pane: proto.Pane{Process: "Deploy"}, Panes: []proto.Pane{{ID: "one", Title: "Deploy", Named: true}, {ID: "two", Title: "Shell"}}}}}
	r.st.ApplyHost("juniper", far)
	r.pal.ShowWith("Deploy")
	r.tt.Frame()
	if r.pal.Chosen.Peek() != "p:one" || !r.tt.HasText("juniper / Atlas") {
		t.Fatal(r.pal.Chosen.Peek(), r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEnter)
	if r.st.Selected.Peek() != "lab" || r.st.Session("lab").Focus.Peek() != "one" {
		t.Fatal("wrong pane")
	}
}

func TestPaletteReadsSnapshot(t *testing.T) {
	r := setup(t)
	n := len(r.tt.Untracked())
	r.search(t, "auth")
	if reads := r.tt.Untracked(); len(reads) > n {
		t.Fatalf("search added %d untracked reads", len(reads)-n)
	}
}
