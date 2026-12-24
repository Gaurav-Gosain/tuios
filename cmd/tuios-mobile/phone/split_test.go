//go:build mygo0

package phone

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type splitBackend struct {
	tilesBackend
	mu    sync.Mutex
	split map[string]any
	ratio float64
	wide  bool
	shut  []string
}

func (b *splitBackend) Windows(string, string) ([]dc.WindowRow, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ws := []dc.WindowRow{{ID: "api", Title: "api", Workspace: 1, Focused: true}, {ID: "logs", Title: "logs", Workspace: 1}, {ID: "docs", Title: "docs", Workspace: 2}}
	if !b.wide {
		ws = ws[:1]
	}
	if b.split != nil {
		ws = append(ws, dc.WindowRow{ID: "shell", Title: "shell", Workspace: 1})
	}
	return slices.DeleteFunc(ws, func(w dc.WindowRow) bool { return slices.Contains(b.shut, w.ID) }), nil
}

func (b *splitBackend) Do(_, verb string, p map[string]any) (map[string]any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch verb {
	case "split-window":
		b.split = p
	case "close-window":
		id, _ := p["window"].(string)
		b.shut = append(b.shut, id)
	}
	return map[string]any{"window_id": "shell", "name": "shell"}, nil
}

func (b *splitBackend) Layout(string, string) (*Tree, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	tree := line([]string{"api", "logs"}, true)
	if b.split != nil {
		tree.B = line([]string{"logs", "shell"}, false)
		tree.B.Ratio = b.ratio
	}
	for _, id := range b.shut {
		tree = tree.Without(id)
	}
	return tree, nil
}

func (b *splitBackend) SetLayout(_, _ string, t *Tree) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ratio = t.B.Ratio
	return nil
}

func splitView(t *testing.T, wide bool) (*App, *splitBackend, *ui.Tester) {
	t.Helper()
	b := &splitBackend{tilesBackend: tilesBackend{panes: map[string]*typedPane{}}, ratio: .5, wide: wide}
	a := New(b, Hooks{}, Settings{})
	w, h := 393, 852
	r := Route{Kind: routePane, Machine: "dev", Session: "web", Window: "api", Title: "api"}
	if wide {
		w, h = 1280, 800
		r.Kind = routeSession
	}
	a.SetTab(TabSessions)
	a.SystemDark = os.Getenv("SPLIT_LIGHT") == ""
	a.Open(r, false)
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: a.SystemDark})
	if os.Getenv("SPLIT_FRAMES") != "" {
		tt.SetScale(2)
		tt.SetInsets(24, 0, 16, 0)
	}
	if wide {
		splitWait(t, tt, "logs")
	} else {
		splitWait(t, tt, "Split")
	}
	return a, b, tt
}

func splitWait(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	for i := 0; i < 80; i++ {
		frames(tt)
		if r, ok := tt.Find(label); ok {
			return r
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("missing %s in %q", label, tt.Texts())
	return ui.Rect{}
}

func splitTap(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r := splitWait(t, tt, label)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	frames(tt)
}

func TestPhoneSplit(t *testing.T) {
	a, b, tt := splitView(t, false)
	shotSplit(t, tt, "phone-start")
	splitTap(t, tt, "Split")
	shotSplit(t, tt, "phone-choice")
	splitTap(t, tt, "Right")
	splitWait(t, tt, "shell")
	splitWait(t, tt, "api")
	shotSplit(t, tt, "phone-result")
	if b.split["focus"] != false || b.split["window"] != "api" || b.split["side"] != "right" || a.top().Window != "shell" {
		t.Fatal(b.split, a.top())
	}
	splitTap(t, tt, "api")
	splitTap(t, tt, "Split")
	if _, ok := tt.Access("Close the menu"); !ok || !tt.HasText("Below") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBack)
	frames(tt)
	shotSplit(t, tt, "phone-return")
	tt.SetSize(852, 393)
	frames(tt)
	tt.SetSize(393, 852)
	frames(tt)
	if a.top().Window != "api" || tt.HasText("Below") || tt.HasText("docs") {
		t.Fatal(a.top(), tt.Texts())
	}
}

func TestTabletSplit(t *testing.T) {
	a, b, tt := splitView(t, true)
	shotSplit(t, tt, "tablet-start")
	logs := splitWait(t, tt, "logs")
	button := splitWait(t, tt, "Split")
	api := splitWait(t, tt, "api")
	bx, by := button.X+button.W/2+logs.X-api.X, button.Y+button.H/2
	tt.FingerDown(bx, by)
	tt.FingerUp(bx, by)
	frames(tt)
	shotSplit(t, tt, "tablet-choice")
	splitTap(t, tt, "Below")
	shell := splitWait(t, tt, "shell")
	if b.split["window"] != "logs" || b.split["side"] != "down" || b.split["focus"] != false || shell.Y <= logs.Y || shell.X != logs.X || a.top().Window != "shell" {
		t.Fatal(b.split, a.top(), logs, shell)
	}
	shotSplit(t, tt, "tablet-result")
	x, y := shell.X+80, shell.Y-10
	tt.FingerDown(x, y)
	tt.FingerMove(x, y+64)
	tt.FingerUp(x, y+64)
	frames(tt)
	shotSplit(t, tt, "tablet-resize")
	splitTap(t, tt, "Workspace 2")
	splitWait(t, tt, "docs")
	shotSplit(t, tt, "tablet-docs")
	splitTap(t, tt, "Workspace 1")
	restored := splitWait(t, tt, "shell")
	if restored.Y-shell.Y < 55 || restored.Y-shell.Y > 75 {
		t.Fatal(shell, restored)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ratio < .57 || b.ratio > .63 || a.top().Window != "shell" {
		t.Fatal(b.ratio, a.top())
	}
}

func shotSplit(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("SPLIT_FRAMES")
	if dir == "" {
		return
	}
	frames(tt)
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func (b *splitBackend) Snapshot() Snapshot {
	m := Machine{Name: "dev", Status: dc.TransportStatus{State: dc.TransportUp}}
	m.State.Sessions = []dc.SessionRow{{Name: "web", Dir: "~/src/web"}, {Name: "infra", Dir: "~/src/infra"}, {Name: "tools", Dir: "~/src/tools"}}
	return Snapshot{Machines: []Machine{m}}
}

func (b *splitBackend) OpenPane(m, s, w string, changed func()) Pane {
	p := b.tilesBackend.OpenPane(m, s, w, changed)
	text := "  $ git status -sb\r\n  ## main\r\n  M  server.go\r\n\r\n  $ go test ./...\r\n"
	for i, pkg := range []string{"auth", "cache", "client", "config", "events", "http", "middleware", "queue", "router", "server", "store", "users"} {
		text += fmt.Sprintf("  \x1b[32mok\x1b[0m   web/%-12s 0.%03ds\r\n", pkg, 121+i*17)
	}
	if w == "logs" {
		text = "  $ tail -f web.log\r\n"
		for i := range 12 {
			text += fmt.Sprintf("  12:35:%02d  \x1b[32m200\x1b[0m  GET /api/events\r\n", i)
		}
	}
	if w == "shell" {
		text = "  $ git branch\r\n  * main\r\n    review\r\n"
	}
	p.Term().Resize(44, 32)
	_, _ = p.Term().Write([]byte(text + "  $ "))
	return p
}

func TestBackLeavesTheTopSheetBeforeTheSession(t *testing.T) {
	a, _, tt := splitView(t, false)
	a.renamePane(*a.top(), "api")
	frames(tt)
	tt.Key(0, ui.KeyBack)
	frames(tt)
	if a.ask != nil || a.top() == nil || !tt.HasText("Split") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBack)
	frames(tt)
	if a.top() != nil || a.tab != TabSessions {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBack)
	frames(tt)
	if a.tab != TabInbox {
		t.Fatal(tt.Texts())
	}
}

func TestSessionActionsBesideTheWorkspaceTabs(t *testing.T) {
	a, _, tt := splitView(t, true)
	click(t, tt, "Session menu")
	for _, label := range []string{"New pane", "Rename the session", "End the session"} {
		if !tt.HasText(label) {
			t.Fatal(tt.Texts())
		}
	}
	click(t, tt, "Rename the session")
	if a.ask == nil || a.ask.value != "web" {
		t.Fatal(tt.Texts())
	}
}

func TestEnlargeFocusedPaneAndRestoreWorkspace(t *testing.T) {
	a, b, tt := splitView(t, true)
	tt.SetInsets(24, 0, 300, 0)
	frames(tt)
	a.focusStage("logs")
	frames(tt)
	p := b.panes["logs"]
	click(t, tt, "Enlarge pane")
	if len(a.stageKeys) != 1 || !tt.HasText("logs") || !tt.HasText("Show workspace") {
		t.Fatal(tt.Texts())
	}
	tt.Type("pwd")
	if p.got != "pwd" {
		t.Fatalf("input went to %q", p.got)
	}
	click(t, tt, "Show workspace")
	if len(a.stageKeys) != 2 || !tt.HasText("logs") || a.stageFocus.Window != "logs" || b.panes["logs"] != p {
		t.Fatal(tt.Texts())
	}
}

func TestTabFadeOnlyWhenMorePanesFollow(t *testing.T) {
	b := &tilesBackend{panes: map[string]*typedPane{}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "dev", Session: "web", Window: "one", Title: "console"}, false)
	tt := ui.NewTesterWith(a.View, 190+closeWidth, 820, ui.TesterOptions{Dark: true})
	r := splitWait(t, tt, "two")
	frames(tt)
	y := int(r.Y) + 8
	sample := func(x int) uint32 { v, _, _, _ := tt.Image().At(x, y).RGBA(); return v }
	if sample(188) >= sample(174) {
		t.Fatalf("unseen tabs have no fade at %v: %d %d", r, sample(174), sample(188))
	}
	tt.Scroll(140, float32(y), 500, 0)
	frames(tt)
	last := splitWait(t, tt, "three")
	if last.X+last.W > 190 || sample(150) != sample(165) {
		t.Fatalf("last tab: %v %d %d", last, sample(150), sample(165))
	}
}
