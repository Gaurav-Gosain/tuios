package tuie2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

// TestServerBinaryRunsSessions runs cmd/tuios-server, the daemon with no TUI,
// built with -tags nolipgloss,nochroma as it ships, as the daemon of an isolated base,
// and drives it with the tuios CLI. A session and a pane come up on it, the
// pane's output reaches capture-pane, and the pid file names the server, so
// no tuios daemon started in its place. A screenshot of the pane must match,
// byte for byte, the one a tuios daemon takes of the same pane, since the server
// reads themes and colours without lipgloss. A TML pane shows the line the
// server has no drawing code: capture-pane on it answers the cannot_render
// refusal, list-verbs marks capture-pane render.available false, and a tuios
// daemon draws the same pane. review-diff on tuios-server sends the changed
// words with no syntax spans, list-verbs says so, and an attached client still
// draws the diff highlighted, from its own lexers. The capture, the refusal,
// the screenshot and the review frame go to TUIOS_E2E_ARTIFACTS.
func TestServerBinaryRunsSessions(t *testing.T) {
	requireReal(t, "runs cmd/tuios-server as a process of its own")
	bin := filepath.Join(t.TempDir(), "tuios-server")
	build := goBuild("-tags", "nolipgloss,nochroma", "-o", bin, "./cmd/tuios-server")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/tuios-server: %v\n%s", err, out)
	}

	base := t.TempDir()
	writeConfig(t, base, defaultPaneBackground)
	server := exec.Command(bin)
	server.Dir = workDirIn(t, base)
	server.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		server.Env = append(server.Env, key+"="+xdgDir(base, key))
	}
	ownTuiosEnvGuard(t, server.Env)
	logPath := filepath.Join(base, "server.out")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	server.Stdout, server.Stderr = logFile, logFile
	if err := server.Start(); err != nil {
		t.Fatalf("start tuios-server: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- server.Wait() }()
	t.Cleanup(func() {
		_ = server.Process.Kill()
		<-exited
	})
	serverLog := func() string {
		data, _ := os.ReadFile(logPath)
		return string(data)
	}

	pid := strconv.Itoa(server.Process.Pid)
	runtimeDir := xdgDir(base, "XDG_RUNTIME_DIR")
	waitUntil(t, "tuios-server writes its pid file", 30*time.Second, func() (bool, string) {
		select {
		case err := <-exited:
			exited <- err
			t.Fatalf("tuios-server exited before it served: %v\n%s", err, serverLog())
		default:
		}
		found := pidFilesIn(runtimeDir)
		return strings.Contains(strings.Join(found, " "), "="+pid), strings.Join(found, " ")
	})
	killDaemon(t, base)

	pane, served := servePane(t, base, serverLog)
	if found := pidFilesIn(runtimeDir); !strings.Contains(strings.Join(found, " "), "="+pid) {
		t.Fatalf("the daemon pid file does not name tuios-server (pid %s): %v", pid, found)
	}

	plain := t.TempDir()
	writeConfig(t, plain, defaultPaneBackground)
	killDaemon(t, plain)
	_, own := servePane(t, plain, func() string { return "" })
	if !bytes.Equal(served, own) {
		dir := artifactDir(t)
		_ = os.WriteFile(filepath.Join(dir, "tuios-server-shot.png"), served, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "tuios-daemon-shot.png"), own, 0o644)
		t.Fatalf("the screenshot from tuios-server (%d bytes) differs from the one a tuios daemon takes (%d bytes); both are in %s",
			len(served), len(own), dir)
	}

	refusal, render := captureTMLPaneOn(t, plain)
	if refusal != "" || !strings.Contains(render, "TML-DRAWN") {
		t.Fatalf("a tuios daemon must draw the TML pane; capture-pane said %q", refusal)
	}
	refusal, render = captureTMLPaneOn(t, base)
	if !strings.Contains(refusal, "This build cannot render this. Run it with tuios.") {
		t.Fatalf("tuios-server must refuse to draw the TML pane; capture-pane said %q", refusal)
	}
	if !strings.Contains(render, `"available":false`) {
		t.Fatalf("list-verbs on tuios-server must mark capture-pane render.available false: %s", render)
	}

	repo := testutil.GitRepo(t)
	src := filepath.Join(repo, "a.go")
	if err := os.WriteFile(src, []byte("package a\n\n// Old is old.\nfunc Old() int {\n\treturn 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", "a.go")
	testutil.Git(t, repo, "commit", "-q", "-m", "a")
	if err := os.WriteFile(src, []byte("package a\n\n// Old is old.\nfunc NewName() int {\n\treturn 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if spans, changed, _ := reviewDiffOn(t, plain, repo); spans == 0 || changed == 0 {
		t.Fatalf("a tuios daemon must send syntax spans and changed words: %d spans, %d changed", spans, changed)
	}
	spans, changed, verbs := reviewDiffOn(t, base, repo)
	if spans != 0 || changed == 0 {
		t.Fatalf("tuios-server must send changed words and no syntax spans: %d spans, %d changed", spans, changed)
	}
	if !strings.Contains(verbs, `"render":{"available":false,"when":"highlight"}`) {
		t.Fatalf("list-verbs on tuios-server must mark review-diff render.available false: %s", verbs)
	}
	term := attachIn(t, base, "rv", startOpts{cols: 140, rows: 40})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "func NewName() int {")
	if colours := lineColours(term.Screen(), "return 1"); colours < 2 {
		t.Fatalf("the client drew the diff on tuios-server in %d colour, want its own highlighting\n%s", colours, term.SnapshotStyled())
	}
	frames := artifactDir(t)
	saveArtifact(t, term, frames, "tuios-server-review")
	savePNG(t, term.Screen(), hostPalette(t, ""), frames, "tuios-server-review")

	if dir := os.Getenv("TUIOS_E2E_ARTIFACTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "tuios-server-refusal.txt"), []byte(refusal), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tuios-server-pane.txt"), []byte(pane), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tuios-server-shot.png"), served, 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
	}
}

const defaultPaneBackground = "[appearance]\npane_background = \"bg\"\n"

func servePane(t *testing.T, base string, daemonLog func() string) (string, []byte) {
	t.Helper()
	if out, err := tuiosCLI(t, base, "new", "-d", "srv"); err != nil {
		t.Fatalf("new -d srv: %v\n%s\n%s", err, out, daemonLog())
	}
	if out, err := tuiosCLI(t, base, "new-window", "echo", "-s", "srv", "--no-focus", "--",
		"/bin/sh", "-c", "printf '\\033[1;31mserved\\033[m-%s\\n' $((6*7)); exec sleep 900"); err != nil {
		t.Fatalf("new-window: %v\n%s\n%s", err, out, daemonLog())
	}
	var pane string
	waitUntil(t, "the pane output reaches capture-pane", 30*time.Second, func() (bool, string) {
		pane, _ = tuiosCLI(t, base, "capture-pane", "-s", "srv", "-w", "echo")
		return strings.Contains(pane, "served-42"), pane
	})
	shot := filepath.Join(base, "shot.png")
	if out, err := tuiosCLI(t, base, "screenshot", "-s", "srv", "-w", "echo", "--format", "png",
		"--frame", "none", "--out", shot, "--no-copy"); err != nil {
		t.Fatalf("tuios screenshot: %v\n%s\n%s", err, out, daemonLog())
	}
	data, err := os.ReadFile(shot)
	if err != nil {
		t.Fatal(err)
	}
	return pane, data
}

const serverTMLDoc = `<tml version="1" title="Server"><col pad="1"><text>TML-DRAWN</text></col></tml>`

func captureTMLPaneOn(t *testing.T, base string) (refusal, drawn string) {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"session": "srv", "doc": serverTMLDoc, "target": "pane"})
	out, err := tuiosCLI(t, base, "call", "tml-open", string(params))
	if err != nil {
		t.Fatalf("tml-open: %v\n%s", err, out)
	}
	var opened struct {
		WindowID string `json:"window_id"`
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &opened); err != nil || opened.WindowID == "" {
		t.Fatalf("tml-open gave no window id: %v\n%s", err, out)
	}
	verbs, err := tuiosCLI(t, base, "call", "list-verbs", `{"verb":"capture-pane"}`)
	if err != nil {
		t.Fatalf("list-verbs: %v\n%s", err, verbs)
	}
	got, err := tuiosCLI(t, base, "capture-pane", "-s", "srv", "-w", opened.WindowID)
	if err != nil {
		return got, verbs
	}
	return "", got + "\n" + verbs
}

func reviewDiffOn(t *testing.T, base, repo string) (spans, changed int, verbs string) {
	t.Helper()
	if out, err := tuiosCLIIn(t, base, repo, "new", "rv", "--detach"); err != nil {
		t.Fatalf("new session in the repository: %v: %s", err, out)
	}
	out, err := tuiosCLI(t, base, "call", "review-diff", `{"session":"rv","index":"unstaged","highlight":true}`)
	if err != nil {
		t.Fatalf("review-diff: %v\n%s", err, out)
	}
	var d struct {
		Files []struct {
			Hunks []struct {
				Lines []struct {
					HL      [][3]int `json:"hl"`
					Changed []int    `json:"changed"`
				} `json:"lines"`
			} `json:"hunks"`
		} `json:"files"`
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &d); err != nil {
		t.Fatalf("decode review-diff: %v\n%s", err, out)
	}
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				spans += len(l.HL)
				changed += len(l.Changed)
			}
		}
	}
	verbs, err = tuiosCLI(t, base, "call", "list-verbs", `{"verb":"review-diff"}`)
	if err != nil {
		t.Fatalf("list-verbs: %v\n%s", err, verbs)
	}
	return spans, changed, verbs
}

func lineColours(s tuitest.Screen, text string) int {
	row, col, ok := textAt(s, text, 0)
	if !ok {
		return 0
	}
	seen := map[tuitest.Color]bool{}
	for x := col; x < col+len(text); x++ {
		if strings.TrimSpace(s.Cell(x, row).Content) != "" {
			seen[s.Cell(x, row).Fg] = true
		}
	}
	return len(seen)
}

func pidFilesIn(dir string) []string {
	var found []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".pid") {
			if data, err := os.ReadFile(p); err == nil {
				found = append(found, p+"="+strings.TrimSpace(string(data)))
			}
		}
		return nil
	})
	return found
}
