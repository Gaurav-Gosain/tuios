package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/release"
	"github.com/charmbracelet/x/xpty"
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/vt"
)

const exportExample = `<tml version="1"><col gap="1" pad="1">
<card title="Production"><text>All services are ready</text></card>
<button key="s" on-press="close('save')">Save</button>
</col></tml>`

func tmlCLI(t *testing.T, doc string, args ...string) error {
	t.Helper()
	cmd := newTMLCommand()
	cmd.SetArgs(args)
	cmd.SetIn(strings.NewReader(doc))
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SilenceUsage = true
	return cmd.Execute()
}

func TestTMLExportFiles(t *testing.T) {
	dir := t.TempDir()
	args := []string{"export", "-", "--go", dir}
	if err := tmlCLI(t, "<broken>", args...); err == nil {
		t.Fatal("export accepted invalid TML")
	}
	if err := tmlCLI(t, exportExample, args...); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main.go", "run.go", "go.mod", "go.sum", "design.tml"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "design.tml" && string(data) != exportExample {
			t.Fatal("export changed the design")
		}
	}
	if err := tmlCLI(t, exportExample, args...); err == nil {
		t.Fatal("export overwrote existing code")
	}
}

func TestTMLBuildRunner(t *testing.T) {
	if testing.Short() || (runtime.GOOS != "linux" && runtime.GOOS != "darwin") || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("requires a local Go build and Unix PTY")
	}
	dir := t.TempDir()
	runner := filepath.Join(dir, "tml-runner")
	build := exec.Command("go", "build", "-o", runner, "../tml-runner")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build runner: %v\n%s", err, out)
	}
	app := filepath.Join(dir, "dashboard")
	t.Setenv("PATH", dir)
	args := []string{"build", "-", "-o", app, "--runner", runner}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	beside := filepath.Join(filepath.Dir(exe), "tml-runner")
	if err := os.Link(runner, beside); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(beside) })
	if err := tmlCLI(t, exportExample, args[:4]...); err != nil {
		t.Fatal(err)
	}
	compareTMLFrame(t, app)

	commands := `<tml version="1"><data bind="state.x" cmd="echo ready"/>
		<button on-press="set('x', 1); run('state.x', ['echo', state.x])">Go</button></tml>`
	if err := tmlCLI(t, commands, args...); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(app, "--commands").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "echo ready") || !strings.Contains(string(out), "['echo', state.x]") {
		t.Fatalf("list commands: %v\n%s", err, out)
	}
	made := &appBuilder{runners: map[string][]byte{}, beside: runner, fetch: func(context.Context, string, string) ([]byte, error) { return os.ReadFile(runner) }}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	view := startApp(t, made, dir, commands)
	view.until(t, "This app wants to run a program")
	view.Close()

	view = startApp(t, made, dir, exportExample)
	view.until(t, "All services are ready")
	x, y := view.find("Save")
	view.Mouse(ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Press})
	view.Mouse(ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Release})
	for start := time.Now(); !view.Ended(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("a click on Save does not close the app")
		}
	}
	if _, err := made.Build([]byte(exportExample), "windows"); runtime.GOOS != "windows" && err == nil {
		t.Fatal("built a Windows app from the runner of this computer")
	}
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile(app)
		if err != nil {
			t.Fatal(err)
		}
		cut := filepath.Join(dir, "cut")
		if err := os.WriteFile(cut, data[:len(data)-1], 0o700); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(cut, "--commands").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("damaged")) {
			t.Fatalf("cut file: %v\n%s", err, out)
		}
	}
}

type startedApp struct{ *appView }

func startApp(t *testing.T, b *appBuilder, dir, doc string) startedApp {
	t.Helper()
	program, err := b.Build([]byte(doc), "")
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "made")
	_ = os.Remove(app)
	if err := os.WriteFile(app, program, 0o700); err != nil {
		t.Fatal(err)
	}
	if !b.Ours(app) || b.Ours("tml_make.go") {
		t.Fatal("cannot tell a made app from another file")
	}
	run, err := b.Start(app, editor.Order{Cols: 80, Rows: 24}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return startedApp{run.(*appView)}
}

func (a startedApp) lines() []string {
	b := cell.NewBuffer(80, 24, cell.NewTable())
	a.Draw(b, cell.Rect{W: 80, H: 24})
	return strings.Split(b.String(), "\n")
}

func (a startedApp) find(s string) (x, y int) {
	for y, line := range a.lines() {
		if before, _, ok := strings.Cut(line, s); ok {
			return ui.Width(before), y
		}
	}
	return -1, -1
}

func (a startedApp) until(t *testing.T, want string) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(10 * time.Millisecond) {
		if x, _ := a.find(want); x >= 0 {
			return
		}
	}
	t.Fatalf("no %q:\n%s", want, strings.Join(a.lines(), "\n"))
}

func compareTMLFrame(t *testing.T, app string) {
	t.Helper()
	const w, h = 60, 12
	var rendered bytes.Buffer
	if err := runTMLRender("-", tmlRenderOptions{width: w + 4, height: h + 2, popup: true}, strings.NewReader(exportExample), &rendered, &rendered); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(rendered.String(), "\n")[1 : h+1]
	for i := range lines {
		lines[i] = strings.TrimPrefix(lines[i], "  ")
	}
	want := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	pty, err := xpty.NewPty(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer pty.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, app)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "NO_COLOR=")
	if err := pty.Start(cmd); err != nil {
		t.Fatal(err)
	}
	term := vt.New(w, h)
	defer term.Close()
	buf := make([]byte, 8192)
	for {
		n, err := pty.Read(buf)
		if err != nil {
			t.Fatalf("read: %v\n%s", err, term.String())
		}
		_, _ = term.Write(buf[:n])
		if strings.Contains(term.String(), strings.TrimSpace(lines[4])) {
			break
		}
	}
	got := strings.TrimRight(term.String(), "\n")
	if got != want {
		t.Errorf("runner:\n%q\nrender:\n%q", got, want)
	}
	_, _ = pty.Write([]byte("s"))
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestTMLRunnerDownload(t *testing.T) {
	const name = "tml-runner_1.2.3_Windows_x86_64.tar.gz"
	archive := tarGzOne(t, "tml-runner.exe", "windows runner")
	src := &fakeSource{
		rel: release.Release{Tag: "v1.2.3", Assets: []release.Asset{
			{Name: name, URL: "runner"}, {Name: release.ChecksumFile, URL: "checksums"},
		}},
		bodies: map[string][]byte{
			"runner":    archive,
			"checksums": fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(archive), name),
		},
	}
	get := func() ([]byte, error) {
		return runnerFromRelease(t.Context(), src, src.rel, "windows", "amd64")
	}
	if data, err := get(); err != nil || string(data) != "windows runner" {
		t.Fatalf("download = %q, %v", data, err)
	}
	src.bodies["runner"] = tarGzOne(t, "tml-runner.exe", "wrong runner")
	if _, err := get(); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("wrong checksum: %v", err)
	}
	delete(src.bodies, "checksums")
	if _, err := get(); err == nil {
		t.Fatal("accepted a runner without a checksum file")
	}
}
