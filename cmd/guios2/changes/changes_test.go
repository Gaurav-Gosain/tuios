package changes

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
)

type change struct {
	status, old, now string
}

type fakeFS struct {
	mu      sync.Mutex
	files   map[string]*change
	order   []string
	bases   []string
	reverts []proto.GitWriteParams
	delay   time.Duration
}

func (f *fakeFS) Call(method string, params, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch method {
	case "git.changes":
		p := params.(proto.GitParams)
		f.bases = append(f.bases, p.Base)
		res := out.(*proto.GitChanges)
		res.Root, res.BaseName = "/repo", "main"
		for _, path := range f.order {
			c := f.files[path]
			add, rem := lineCount(c.now), lineCount(c.old)
			res.Files = append(res.Files, proto.GitFile{Path: path, Status: c.status, Added: add, Removed: rem})
		}
		return nil
	case "git.file":
		if f.delay > 0 {
			f.mu.Unlock()
			time.Sleep(f.delay)
			f.mu.Lock()
		}
		p := params.(proto.GitParams)
		c := f.files[p.Path]
		if c == nil {
			return errors.New("no file " + p.Path)
		}
		*out.(*proto.GitText) = proto.GitText{Old: c.old, New: c.now, Hash: "h" + strconv.Itoa(len(c.now))}
		return nil
	case "git.revert":
		p := params.(proto.GitWriteParams)
		f.reverts = append(f.reverts, p)
		f.files[p.Path].now = p.Text
		*out.(*string) = "h" + strconv.Itoa(len(p.Text))
		return nil
	}
	return errors.New("no method " + method)
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n")
}

func (f *fakeFS) baseLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.bases...)
}

func fixture() *fakeFS {
	big := strings.Repeat("line\n", 700)
	return &fakeFS{
		files: map[string]*change{
			"src/app.go":   {"modified", "package app\n\nfunc One() int {\n\treturn 1\n}\n", "package app\n\nfunc One() int {\n\treturn 2\n}\n"},
			"docs/new.md":  {"added", "", "# New page\n\nSome text.\n"},
			"data/big.txt": {"modified", "", big},
		},
		order: []string{"data/big.txt", "docs/new.md", "src/app.go"},
	}
}

func here() *proto.Pane {
	return &proto.Pane{ID: "p1", Git: &proto.GitInfo{Root: "/repo", Branch: "feat", Head: "abc", Default: "main", Files: 3}}
}

func tester(t *testing.T, fs *fakeFS, turn bool, dark bool) (*ui.Tester, *View, *[]string) {
	t.Helper()
	var opened []string
	o := Options{FS: fs, Here: here, Mono: "JetBrainsMono Nerd Font Mono", OnOpen: func(p string) { opened = append(opened, p) }}
	if turn {
		o.Turn = func() *proto.Pane {
			p := here()
			p.Turn = &proto.Turn{Tree: "t1", Root: "/repo"}
			return p
		}
	}
	v := New(o)
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.PaneGap)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Radius(theme.PaneRadius), s.Background(theme.Pane)).Children(func() { v.View() })
		})
	}, 1000, 700, ui.TesterOptions{Dark: dark})
	return tt, v, &opened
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

func TestListsFilesWithCounts(t *testing.T) {
	tt, _, opened := tester(t, fixture(), false, true)
	defer tt.Close()
	wait(t, tt, "the files", func() bool { return tt.HasExactText("app.go") && tt.HasExactText("new.md") })
	for _, want := range []string{"3 files", "Uncommitted", "Branch", "M", "A", "+700", "Unified"} {
		if !tt.HasExactText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(*opened) != 1 || !strings.HasPrefix((*opened)[0], filepath.FromSlash("/repo/")) {
		t.Fatalf("Open opened %q", *opened)
	}
}

func TestBigFileStartsCollapsed(t *testing.T) {
	tt, v, _ := tester(t, fixture(), false, true)
	defer tt.Close()
	wait(t, tt, "the files", func() bool { return tt.HasExactText("big.txt") })
	wait(t, tt, "the small diffs", func() bool { return len(v.rows.Peek()) == 5 })
	if err := tt.Click("big.txt"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "the big diff", func() bool { return len(v.rows.Peek()) == 6 })
	if err := tt.Click("Collapse all"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "every file collapsed", func() bool { return len(v.rows.Peek()) == 3 && tt.HasExactText("Expand all") })
}

func TestBaseChipReadsAgain(t *testing.T) {
	fs := fixture()
	tt, _, _ := tester(t, fs, true, true)
	defer tt.Close()
	wait(t, tt, "the files", func() bool { return tt.HasExactText("app.go") })
	if b := fs.baseLog(); len(b) == 0 || b[0] != git.BaseTurn {
		t.Fatalf("first base %q, want the last turn", b)
	}
	if err := tt.Click("Branch"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "the branch base", func() bool {
		b := fs.baseLog()
		return b[len(b)-1] == git.BaseBranch && tt.HasExactText("3 files since main")
	})
}

func loaded(v *View) bool {
	n := 0
	for _, sf := range v.files {
		if strings.HasPrefix(sf.state.Peek(), "ready:") {
			n++
		}
	}
	return n == 2
}

func TestRevertWritesTheFileBack(t *testing.T) {
	fs := fixture()
	fs.delay = 60 * time.Millisecond
	tt, v, _ := tester(t, fs, true, true)
	defer tt.Close()
	wait(t, tt, "the diffs", func() bool { return len(v.rows.Peek()) == 5 && loaded(v) })
	tt.MoveTo(ui.Point{X: 700, Y: 331})
	wait(t, tt, "the hunk buttons", func() bool { return tt.HasExactText("Revert") })
	if err := tt.Click("Revert"); err != nil {
		t.Fatal(err)
	}
	wait(t, tt, "the write", func() bool {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return len(fs.reverts) > 0
	})
	fs.mu.Lock()
	got := fs.reverts[0]
	fs.mu.Unlock()
	if got.Base != git.BaseTurn || got.Path != "src/app.go" || !strings.Contains(got.Text, "return 1") || got.Hash == "" {
		t.Fatalf("revert wrote %+v", got)
	}
}

func TestNoRepository(t *testing.T) {
	v := New(Options{FS: fixture(), Here: func() *proto.Pane { return &proto.Pane{ID: "p"} }})
	tt := ui.NewTester(func() { theme.Apply(); v.View() }, 600, 400)
	defer tt.Close()
	tt.Frame()
	if !tt.HasExactText("No repository") {
		t.Fatalf("no note: %q", tt.Texts())
	}
}

func TestEditReviewCountsLinesInView(t *testing.T) {
	var old, now []string
	for i := range 80 {
		old = append(old, "old line "+strconv.Itoa(i))
		now = append(now, "new line "+strconv.Itoa(i))
	}
	r := NewEditReview(integration.EditBody{Tool: "Edit", Path: "/repo/a.go", Hunks: []integration.EditHunk{{Old: strings.Join(old, "\n"), New: strings.Join(now, "\n")}}}, "", 12)
	tt := ui.NewTester(func() {
		theme.Apply()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { r.View() })
	}, 600, 300)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if r.done.Peek() || r.left.Peek() <= 0 {
		t.Fatalf("complete before a scroll: left %d", r.left.Peek())
	}
	if !tt.HasExactText("- old line 0") {
		t.Fatalf("no first line: %q", tt.Texts())
	}
	for range 60 {
		tt.Scroll(ui.Point{X: 300, Y: 150}, 0, 300)
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if !r.done.Peek() {
		t.Fatalf("not complete after a scroll to the end: left %d", r.left.Peek())
	}
}

func TestFrames(t *testing.T) {
	out := os.Getenv("GUIOS2_FRAMES")
	if out == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		tt, v, _ := tester(t, fixture(), true, dark)
		tt.SetScale(2)
		wait(t, tt, "the diffs", func() bool { return len(v.rows.Peek()) == 5 && loaded(v) })
		tt.MoveTo(ui.Point{X: 700, Y: 331})
		for range 20 {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}
		name := "changes-light.png"
		if dark {
			name = "changes-dark.png"
		}
		f, err := os.Create(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
		tt.Close()
	}
}
