package spawn

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type call struct {
	verb   string
	params map[string]any
}

type daemon struct {
	mu    sync.Mutex
	calls []call
	reply string
}

func (d *daemon) Go(string, any, func(error)) {}

func (d *daemon) LongVerb(name string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, call{name, params})
	return json.RawMessage(d.reply), nil
}

func (d *daemon) last() (call, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.calls) == 0 {
		return call{}, false
	}
	return d.calls[len(d.calls)-1], true
}

type rig struct {
	tt    *ui.Tester
	sh    *Sheet
	d     *daemon
	toast []string
	posts chan func()
}

var repoInfo = Info{
	Agents: []Agent{{ID: "claude-code", Cmd: "claude", Installed: true}, {ID: "codex", Cmd: "codex", Installed: true}, {ID: "gemini", Cmd: "gemini"}},
	Repo:   "web", Root: "/src/web", Head: "main", Branches: []string{"main", "hotfix"}, Dirty: 2,
}

func setup(t *testing.T, info Info) *rig {
	t.Helper()
	r := &rig{d: &daemon{reply: `{"session":"web","ready":true}`}, posts: make(chan func(), 16)}
	st := store.New(r.d)
	st.Apply(&proto.State{Sessions: []proto.Session{{ID: "s1", Name: "web", Project: "devbox",
		Panes: []proto.Pane{{ID: "p1", Process: "zsh", ProcessDir: "/src/web"}}, Focus: "p1", Pane: proto.Pane{ID: "p1", ProcessDir: "/src/web"}}}})
	r.sh = New(Deps{Store: st, Notify: func(t string) { r.toast = append(r.toast, t) },
		Post: func(fn func()) { r.posts <- fn }, Read: func(string) Info { return info }})
	r.tt = ui.NewTester(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		r.sh.View()
	}, 1200, 860)
	t.Cleanup(r.tt.Close)
	t.Cleanup(func() {
		if w := r.tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	r.tt.Frame()
	return r
}

func (r *rig) drain(t *testing.T) {
	t.Helper()
	for {
		select {
		case fn := <-r.posts:
			fn()
			r.tt.Frame()
		case <-time.After(300 * time.Millisecond):
			return
		}
	}
}

func (r *rig) open(t *testing.T) {
	t.Helper()
	r.sh.Show()
	r.tt.Frame()
	r.drain(t)
	if !r.sh.Open.Peek() {
		t.Fatal("the dialog did not open")
	}
}

func TestShowsTheAgentsAndAsksForATask(t *testing.T) {
	r := setup(t, repoInfo)
	r.open(t)
	for _, want := range []string{"claude", "codex", "More"} {
		if !r.tt.HasText(want) {
			t.Errorf("no %q in %q", want, r.tt.Texts())
		}
	}
	if r.tt.HasText("gemini") {
		t.Error("an agent that is not installed shows before More")
	}
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if !r.sh.Open.Peek() || r.sh.NoticeAt.Peek() != FieldTask {
		t.Fatalf("Enter with no task: open %v, notice %q at %d", r.sh.Open.Peek(), r.sh.Notice.Peek(), r.sh.NoticeAt.Peek())
	}
	if _, ok := r.d.last(); ok {
		t.Fatal("it started with no task")
	}

	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !r.tt.HasText("gemini") {
		t.Errorf("More shows no gemini: %q", r.tt.Texts())
	}
}

func TestStartsInTheFolder(t *testing.T) {
	r := setup(t, repoInfo)
	r.open(t)
	r.tt.Type("fix the login bug")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	r.drain(t)
	c, ok := r.d.last()
	if !ok || c.verb != "start-agent" {
		t.Fatalf("sent %#v", c)
	}
	for k, want := range map[string]any{"prompt": "fix the login bug", "agent": "claude", "cwd": "/src/web", "session": "web", "name": "fix-login-bug"} {
		if c.params[k] != want {
			t.Errorf("%s = %#v, want %#v", k, c.params[k], want)
		}
	}
	if r.sh.Open.Peek() || r.sh.Task.Peek() != "" {
		t.Errorf("after the start: open %v, task %q", r.sh.Open.Peek(), r.sh.Task.Peek())
	}
	if len(r.toast) != 2 {
		t.Errorf("toasts %q, want starting and started", r.toast)
	}
}

func TestStartsAttemptsInWorktrees(t *testing.T) {
	r := setup(t, repoInfo)
	r.open(t)
	r.tt.Type("fix the login bug")
	if err := r.tt.Click("New worktree"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if got := r.sh.Branch.Peek(); got != "agent/fix-login-bug" {
		t.Fatalf("branch %q", got)
	}
	if !r.tt.HasText("From the task") && !r.tt.HasText("from the task") {
		t.Logf("texts %q", r.tt.Texts())
	}
	r.sh.SetAttempts(3)
	if err := r.tt.Click("codex"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.sh.Start()
	r.tt.Frame()
	r.drain(t)
	c, ok := r.d.last()
	if !ok || c.verb != "fan" {
		t.Fatalf("sent %#v", c)
	}
	for k, want := range map[string]any{"count": 3, "name": "agent/fix-login-bug", "agent": "codex", "repo": "/src/web", "base": "main"} {
		if c.params[k] != want {
			t.Errorf("%s = %#v, want %#v", k, c.params[k], want)
		}
	}
}

func TestRefusesWhatCannotStart(t *testing.T) {
	r := setup(t, repoInfo)
	r.open(t)
	r.tt.Type("write docs")
	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if err := r.tt.Click("gemini"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.sh.Start()
	if r.sh.NoticeAt.Peek() != FieldAgent {
		t.Fatalf("a missing agent: notice %q at %d", r.sh.Notice.Peek(), r.sh.NoticeAt.Peek())
	}

	r2 := setup(t, Info{Agents: repoInfo.Agents})
	r2.open(t)
	r2.sh.SetWhere(InWorktree)
	if r2.sh.Where.Peek() != InFolder || r2.sh.NoticeAt.Peek() != FieldWhere {
		t.Fatalf("a worktree outside git: where %d, notice %q", r2.sh.Where.Peek(), r2.sh.Notice.Peek())
	}
	r2.sh.SetAttempts(4)
	if int(r2.sh.Attempts.Peek()) != 1 {
		t.Fatalf("attempts %v outside git", r2.sh.Attempts.Peek())
	}
}

// TestFrame writes 2x frames of the dialog to $GUIOS2_FRAMES.
func TestFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		r := setup(t, repoInfo)
		r.tt.SetScale(2)
		r.tt.SetDark(dark)
		r.open(t)
		r.tt.Type("Fix the token refresh race in auth")
		r.sh.SetWhere(InWorktree)
		r.sh.SetAttempts(2)
		r.tt.Frame()
		r.tt.Advance(300 * time.Millisecond)
		r.tt.Frame()
		name := "spawn-light.png"
		if dark {
			name = "spawn-dark.png"
		}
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
