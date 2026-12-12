package files

import (
	"cmp"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type diskFS struct{}

func (diskFS) Call(method string, params, out any) error {
	switch method {
	case "fs.list":
		p := params.(proto.FSListParams)
		ents, err := os.ReadDir(p.Dir)
		if err != nil {
			return err
		}
		list := out.(*proto.FSList)
		for _, e := range ents {
			list.Entries = append(list.Entries, proto.FSEntry{Name: e.Name(), Dir: e.IsDir()})
		}
		slices.SortFunc(list.Entries, func(a, b proto.FSEntry) int {
			if a.Dir != b.Dir {
				if a.Dir {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.Name, b.Name)
		})
		return nil
	case "fs.create":
		p := params.(proto.FSCreateParams)
		if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil {
			return err
		}
		if p.Dir {
			return os.Mkdir(p.Path, 0o755)
		}
		f, err := os.OpenFile(p.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		return f.Close()
	case "fs.rename":
		p := params.(proto.FSRenameParams)
		return os.Rename(p.From, p.To)
	case "fs.delete":
		p := params.(proto.FSDeleteParams)
		return os.RemoveAll(p.Path)
	}
	return errors.New("no method " + method)
}

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# hi\n")
	write("go.mod", "module x\n")
	write("main.go", "package main\n")
	write("src/app.go", "package src\n")
	write("src/util/strings.go", "package util\n")
	write("docs/guide.md", "# guide\n")
	write("assets/logo.svg", "<svg/>")
	return dir
}

type opened struct {
	path  string
	focus bool
}

type slowFS struct {
	dir string
	d   time.Duration
}

func (f slowFS) Call(method string, params, out any) error {
	if p, ok := params.(proto.FSListParams); ok && p.Dir == f.dir {
		time.Sleep(f.d)
	}
	return diskFS{}.Call(method, params, out)
}

func tester(t *testing.T, dir string, dark bool) (*ui.Tester, *Tree, *[]opened) {
	t.Helper()
	return testerFS(t, diskFS{}, dir, dark)
}

func testerFS(t *testing.T, fs FS, dir string, dark bool) (*ui.Tester, *Tree, *[]opened) {
	t.Helper()
	var got []opened
	tr := New(Options{FS: fs, Root: func() string { return dir }, Remote: func() bool { return true },
		OnOpen: func(p string, focus bool) { got = append(got, opened{p, focus}) }})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		ui.Column().Style(s.Width(theme.SidebarWidth), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() { tr.View() })
	}, 900, 600, ui.TesterOptions{Dark: dark})
	return tt, tr, &got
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

func index(texts []string, s string) int { return slices.Index(texts, s) }

func TestShowsFoldersFirstAndOpensThem(t *testing.T) {
	dir := fixture(t)
	tt, tr, got := tester(t, dir, true)
	defer tt.Close()
	wait(t, tt, "the root", func() bool { return tt.HasExactText("README.md") })
	x := tt.Texts()
	if !(index(x, "assets") < index(x, "docs") && index(x, "src") < index(x, "README.md")) {
		t.Fatalf("folders do not come first: %q", x)
	}
	if tt.HasExactText("app.go") {
		t.Fatal("a closed folder shows its files")
	}
	if err := tt.Click("src"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the open folder", func() bool { return tt.HasExactText("app.go") })
	tt.Key(0, ui.KeyJ)
	tt.Key(0, ui.KeyL)
	wait(t, tt, "the nested folder", func() bool { return tt.HasExactText("strings.go") })
	tt.Key(0, ui.KeyJ)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(*got) != 1 || (*got)[0].path != filepath.Join(dir, "src/util/strings.go") || !(*got)[0].focus {
		t.Fatalf("Enter on a file opened %v", *got)
	}
	tt.Key(0, ui.KeySpace)
	if len(*got) != 2 || (*got)[1].focus {
		t.Fatalf("Space opened %v", *got)
	}
	tt.Key(0, ui.KeyH)
	tt.Key(0, ui.KeyH)
	tt.Frame()
	if tt.HasExactText("strings.go") {
		t.Fatal("h on the folder of a file does not close the folder")
	}
	_ = tr
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestCreateRenameDelete(t *testing.T) {
	dir := fixture(t)
	tt, _, _ := testerFS(t, slowFS{dir, 300 * time.Millisecond}, dir, true)
	defer tt.Close()
	wait(t, tt, "the root", func() bool { return tt.HasExactText("README.md") })
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyA)
	wait(t, tt, "the name field", func() bool { return tt.Focused("Name of the new file") })
	tt.Type("notes.txt")
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the new file", func() bool { return tt.HasExactText("notes.txt") })
	if _, err := os.Stat(filepath.Join(dir, "docs/notes.txt")); err != nil {
		t.Fatalf("the file was not made: %v", err)
	}
	tt.Key(0, ui.KeyR)
	wait(t, tt, "the rename field", func() bool { return tt.Focused("New name of notes.txt") })
	for range len("notes.txt") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("todo.txt")
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the new name", func() bool { return tt.HasExactText("todo.txt") && !tt.HasExactText("notes.txt") })
	if _, err := os.Stat(filepath.Join(dir, "docs/todo.txt")); err != nil {
		t.Fatalf("the file was not renamed: %v", err)
	}
	tt.Key(0, ui.KeyD)
	wait(t, tt, "the question", func() bool { return tt.HasText("Delete the file todo.txt for good?") })
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the delete", func() bool { return !tt.HasExactText("todo.txt") })
	if _, err := os.Stat(filepath.Join(dir, "docs/todo.txt")); !os.IsNotExist(err) {
		t.Fatalf("the file is still there: %v", err)
	}
	tt.Key(0, ui.KeyA)
	wait(t, tt, "the name field", func() bool { return tt.Focused("Name of the new file") })
	tt.Type("../x")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("is not a valid name") {
		t.Fatalf("no note for a bad name: %q", tt.Texts())
	}
}

func TestBigFolderMakesOnlyRowsInView(t *testing.T) {
	dir := t.TempDir()
	for i := range 3000 {
		if err := os.WriteFile(filepath.Join(dir, "file"+strconv.Itoa(10000+i)+".txt"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tt, _, _ := tester(t, dir, true)
	defer tt.Close()
	wait(t, tt, "the folder", func() bool { return tt.HasExactText("file10000.txt") })
	n := 0
	for _, x := range tt.Texts() {
		if len(x) > 4 && x[:4] == "file" {
			n++
		}
	}
	if n == 0 || n > 80 {
		t.Fatalf("%d rows made for 3,000 files", n)
	}
}

func TestFrames(t *testing.T) {
	out := os.Getenv("GUIOS2_FRAMES")
	if out == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	dir := fixture(t)
	for _, dark := range []bool{true, false} {
		tt, _, _ := tester(t, dir, dark)
		tt.SetScale(2)
		wait(t, tt, "the root", func() bool { return tt.HasExactText("README.md") })
		for _, name := range []string{"src", "util"} {
			wait(t, tt, name, func() bool { return tt.HasExactText(name) })
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnter)
		}
		wait(t, tt, "the nested folder", func() bool { return tt.HasExactText("strings.go") })
		tt.Key(0, ui.KeyJ)
		tt.Key(0, ui.KeyD)
		tt.MoveTo(ui.Point{X: 700, Y: 500})
		for range 10 {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}
		name := "files-light.png"
		if dark {
			name = "files-dark.png"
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
