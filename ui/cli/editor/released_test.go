package editor

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tuios.dev/plot"
	"tuios.dev/tml"
	"tuios.dev/ui"
)

// released holds the components, attributes and roles of tuios v0.13.3. A
// person gives an app to a friend whose tuios is not new, so the editor
// writes nothing else. A newer name may go in only when the oldest tuios
// that people still run has it.
//
//go:embed testdata/released.txt
var released string

type stage struct {
	name string
	src  []byte
}

func stagesOf(t *testing.T, i int) []stage {
	t.Helper()
	e, h := host(t, Options{}, 150, 47)
	e.start(i)
	h.Draw()
	out := []stage{{"new", bytes.Clone(e.Source())}}
	add := func(name string) {
		if bytes.Equal(out[len(out)-1].src, e.Source()) {
			t.Fatalf("%s: %s changed nothing", ideas[i].name, name)
		}
		out = append(out, stage{name, bytes.Clone(e.Source())})
	}
	x, y := at(t, h, "Table")
	drag := func(x, y, tx, ty int) {
		mouse(h, ui.Press, x, y)
		mouse(h, ui.Motion, x+4, y+1)
		mouse(h, ui.Motion, tx, ty)
		mouse(h, ui.Release, tx, ty)
	}
	drag(x, y, 100, 38)
	add("drop")
	u, ok := e.sc.unit(e.sel)
	if !ok {
		t.Fatal("the new part is not chosen")
	}
	r := e.onScreen(u.r)
	for _, to := range [][2]int{{e.canvas.X + e.canvas.W/2, e.canvas.Y + 2}, {e.canvas.X + 8, r.Y - 3}, {e.canvas.X + e.canvas.W - 8, r.Y - 3}} {
		if drag(r.X+4, r.Y, to[0], to[1]); !bytes.Equal(out[len(out)-1].src, e.Source()) {
			break
		}
	}
	if ideas[i].file != "empty" {
		add("move")
		h.Press("ctrl+z")
		add("undo")
	}
	for _, u := range e.sc.units {
		if n := e.doc.Root().At(u.in); n.Type != "stat" || len(e.sources()) == 0 {
			continue
		}
		e.sel = u.ptr
		for range 4 {
			e.openFrom(u.in)
			h.Press("down", "enter")
		}
		add("a number from a part")
		break
	}
	for k := range parts {
		e.carry(k, "")
		h.Press("enter")
	}
	add("every part")
	return out
}

func TestOnlyReleasedNames(t *testing.T) {
	known := map[string][]string{}
	for l := range strings.Lines(released) {
		name, words, _ := strings.Cut(l, ":")
		known[name] = strings.Fields(words)
	}
	var walk func(where string, n *tml.Node)
	walk = func(where string, n *tml.Node) {
		if n.IsText() {
			return
		}
		attrs, ok := known[n.Type]
		if !ok {
			t.Errorf("%s: a released tuios has no %s", where, n.Type)
			return
		}
		for _, a := range n.Attrs {
			if !slices.Contains(attrs, a.Name) {
				t.Errorf("%s: %s has no %s in a released tuios", where, n.Type, a.Name)
			}
			if v := n.AttrString(a.Name); a.Name == "role" && !isLive(v) && !slices.Contains(known["role"], v) {
				t.Errorf("%s: a released tuios has no role %s", where, v)
			}
		}
		for _, c := range n.Children {
			walk(where, c)
		}
	}
	check := func(where string, src []byte) {
		doc, _, err := tml.Check(src, nil)
		if err != nil {
			t.Fatalf("%s: %v\n%s", where, err, src)
		}
		walk(where, doc)
	}
	for i := range ideas {
		for _, s := range stagesOf(t, i) {
			check(ideas[i].name+", "+s.name, s.src)
		}
	}
	d := series{`[{"a":"x","b":1}]`, "a", "b"}
	for _, l := range chartLooks {
		check(l.name, []byte(`<tml version="1">`+l.make(&tml.Node{Type: "bar"}, d, "")+"</tml>"))
	}
}

func programs(t *testing.T) []string {
	t.Helper()
	if v := os.Getenv("TUIOS_PROGRAMS"); v != "" {
		return filepath.SplitList(v)
	}
	if p, err := exec.LookPath("tuios"); err == nil {
		return []string{p}
	}
	t.Skip("no tuios is installed. TUIOS_PROGRAMS names the programs to try")
	return nil
}

func quietEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(s, "TUIOS") })
	return append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
}

type screen struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *screen) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

const quitCode = 1

func runsAsApp(prog, file, want string) error {
	line := fmt.Sprintf("stty cols 150 rows 47; exec %s tml run %s", quote(prog), quote(file))
	cmd := exec.Command("script", "-qec", line, "/dev/null")
	cmd.Env = append(quietEnv(), "SHELL=/bin/sh")
	out := &screen{}
	cmd.Stdout, cmd.Stderr = out, out
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	late := time.After(20 * time.Second)
	sent := false
	for {
		select {
		case err := <-done:
			if !sent {
				return fmt.Errorf("it stopped by itself: %v\n%s", err, out)
			}
			if code := cmd.ProcessState.ExitCode(); code != quitCode {
				return fmt.Errorf("q gave exit code %d\n%s", code, out)
			}
			return nil
		case <-tick.C:
			if !sent && strings.Contains(out.String(), want) {
				sent = true
				if _, err := io.WriteString(in, "q"); err != nil {
					return err
				}
			}
		case <-late:
			_ = cmd.Process.Kill()
			<-done
			return fmt.Errorf("%q never showed, or q did not stop it\n%q", want, out)
		}
	}
}

func TestInstalledTuiosRunsTheFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs script from util-linux")
	}
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip(err)
	}
	progs := programs(t)
	dir := t.TempDir()
	for i := range ideas {
		for k, s := range stagesOf(t, i) {
			file := filepath.Join(dir, fmt.Sprintf("%d-%d.tml", i, k))
			if err := os.WriteFile(file, s.src, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, prog := range progs {
				where := ideas[i].name + ", " + s.name + ", " + prog
				for _, verb := range [][]string{{"validate"}, {"render", "--width", "150"}} {
					cmd := exec.Command(prog, append(append([]string{"tml"}, verb...), file)...)
					cmd.Env = quietEnv()
					out, err := cmd.CombinedOutput()
					if err != nil {
						t.Errorf("%s: %s: %v\n%s", where, verb[0], err, out)
					}
					for _, v := range numbersOf(t, s.src) {
						if verb[0] == "render" && !strings.Contains(string(out), v) && !strings.Contains(string(out), bigTop(v)) {
							t.Errorf("%s: the number %s is not readable\n%s", where, v, out)
						}
					}
				}
				if want := firstWord(t, s.src); want != "" {
					if err := runsAsApp(prog, file, want); err != nil {
						t.Errorf("%s: run: %v", where, err)
					}
				}
			}
		}
	}
}

func numbersOf(t *testing.T, src []byte) []string {
	t.Helper()
	doc, _, err := tml.Check(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(n *tml.Node)
	walk = func(n *tml.Node) {
		if v := n.AttrString("value"); n.Type == "stat" && !isLive(v) {
			out = append(out, v)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(doc)
	return out
}

func bigTop(v string) string {
	top, _, _ := strings.Cut(plot.Digits{Text: v}.DrawTo(nil, plot.Braille).String(), "\n")
	return strings.TrimSpace(top)
}

func firstWord(t *testing.T, src []byte) string {
	t.Helper()
	doc, _, err := tml.Check(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	word := ""
	var walk func(n *tml.Node)
	walk = func(n *tml.Node) {
		for _, s := range []string{n.AttrString("title"), wordsOf(n)} {
			if f := strings.Fields(s); n.Type != "tml" && word == "" && len(f) > 0 && !isLive(s) {
				word = f[0]
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(doc)
	return word
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
