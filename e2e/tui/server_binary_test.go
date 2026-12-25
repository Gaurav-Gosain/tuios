package tuie2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
// the screenshot and the review frame go to TUIOS_E2E_ARTIFACTS. Started with
// --tuios, the server gives a pane an SSH_ASKPASS and a HERDR_BIN_PATH that
// lead to that tuios binary, and daemon-upgrade answers upgrade_refused, since
// tuios-server cannot hand over its panes. The refusal goes to the artifacts.
func TestServerBinaryRunsSessions(t *testing.T) {
	requireReal(t, "runs cmd/tuios-server as a process of its own")
	bin := buildServer(t)
	base := t.TempDir()
	writeConfig(t, base, defaultPaneBackground)
	tool, err := filepath.Abs(tuiosBin)
	if err != nil {
		t.Fatal(err)
	}
	serverLog, pid := startServer(t, bin, base, os.Getenv("PATH"), "--tuios", tool)
	runtimeDir := xdgDir(base, "XDG_RUNTIME_DIR")
	killDaemon(t, base)

	pane, served := servePane(t, base, serverLog)
	if found := pidFilesIn(runtimeDir); !strings.Contains(strings.Join(found, " "), "="+pid) {
		t.Fatalf("the daemon pid file does not name tuios-server (pid %s): %v", pid, found)
	}

	helpers := paneHelperEnv(t, base, serverLog)
	for _, key := range []string{"SSH_ASKPASS", "HERDR_BIN_PATH"} {
		link := helpers[key]
		target, err := filepath.EvalSymlinks(link)
		want, _ := filepath.EvalSymlinks(tool)
		if link == "" || err != nil || target != want {
			t.Fatalf("the pane's %s is %q (%v), which must lead to the tuios binary %s\n%s", key, link, err, tool, serverLog())
		}
	}
	upgrade, err := tuiosCLI(t, base, "call", "daemon-upgrade", `{"binary":"`+tool+`"}`)
	if err == nil || !strings.Contains(upgrade, "upgrade_refused") || !strings.Contains(upgrade, "tuios-server cannot hand over its panes. Restart it.") {
		t.Fatalf("daemon-upgrade on tuios-server must answer upgrade_refused: %v\n%s", err, upgrade)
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
	if !regexp.MustCompile(`"render":\{("when":"highlight","available":false|"available":false,"when":"highlight")\}`).MatchString(verbs) {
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
		if err := os.WriteFile(filepath.Join(dir, "tuios-server-upgrade.txt"), []byte(upgrade), 0o644); err != nil {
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

// TestServerBinaryWithoutTuios is the negative control of the helper
// programs: tuios-server started with no --tuios, no tuios beside it and none
// on PATH warns at start, and its panes get no SSH_ASKPASS and no
// HERDR_BIN_PATH, since both would name a binary with no tuios CLI. The
// server log goes to TUIOS_E2E_ARTIFACTS.
func TestServerBinaryWithoutTuios(t *testing.T) {
	requireReal(t, "runs cmd/tuios-server as a process of its own")
	bin := buildServer(t)
	base := t.TempDir()
	writeConfig(t, base, defaultPaneBackground)
	serverLog, _ := startServer(t, bin, base, t.TempDir())
	killDaemon(t, base)
	const warning = "tuios-server found no tuios binary beside it or on PATH. The agent bridge, the herdr link, SSH_ASKPASS and program resume are off."
	waitUntil(t, "tuios-server warns that it has no tuios binary", 10*time.Second, func() (bool, string) {
		return strings.Contains(serverLog(), warning), serverLog()
	})
	if out, err := tuiosCLI(t, base, "new", "-d", "srv"); err != nil {
		t.Fatalf("new -d srv: %v\n%s\n%s", err, out, serverLog())
	}
	helpers := paneHelperEnv(t, base, serverLog)
	if helpers["SSH_ASKPASS"] != "" || helpers["HERDR_BIN_PATH"] != "" {
		t.Fatalf("with no tuios binary the pane must get no SSH_ASKPASS and no HERDR_BIN_PATH: %v", helpers)
	}
	if dir := os.Getenv("TUIOS_E2E_ARTIFACTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "tuios-server-no-tuios.log"), []byte(serverLog()), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
	}
}

func buildServer(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tuios-server")
	build := goBuild("-tags", "nolipgloss,nochroma", "-o", bin, "./cmd/tuios-server")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/tuios-server: %v\n%s", err, out)
	}
	return bin
}

func startServer(t *testing.T, bin, base, path string, args ...string) (func() string, string) {
	t.Helper()
	server := exec.Command(bin, args...)
	server.Dir = workDirIn(t, base)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SSH_ASKPASS") && !strings.HasPrefix(kv, "HERDR_") {
			server.Env = append(server.Env, kv)
		}
	}
	server.Env = append(server.Env, "SHELL=/bin/sh", "PATH="+path)
	for _, key := range xdgKeys {
		server.Env = append(server.Env, key+"="+xdgDir(base, key))
	}
	ownTuiosEnvGuard(t, server.Env)
	logPath := filepath.Join(base, "server.out")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logFile.Close() })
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
	return serverLog, pid
}

func paneHelperEnv(t *testing.T, base string, daemonLog func() string) map[string]string {
	t.Helper()
	if out, err := tuiosCLI(t, base, "new-window", "helpers", "-s", "srv", "--no-focus", "--",
		"/bin/sh", "-c", `echo "ASKPASS=[${SSH_ASKPASS-}]"; echo "HERDRBIN=[${HERDR_BIN_PATH-}]"; echo HELPERS-DONE; while read -r line; do :; done`); err != nil {
		t.Fatalf("new-window: %v\n%s\n%s", err, out, daemonLog())
	}
	var pane string
	waitUntil(t, "the helper pane prints its environment", 30*time.Second, func() (bool, string) {
		pane, _ = tuiosCLI(t, base, "capture-pane", "-s", "srv", "-w", "helpers")
		return strings.Contains(pane, "HELPERS-DONE"), pane
	})
	value := func(tag string) string {
		_, rest, ok := strings.Cut(pane, tag+"=[")
		if !ok {
			t.Fatalf("the pane printed no %s line:\n%s", tag, pane)
		}
		v, _, _ := strings.Cut(rest, "]")
		return v
	}
	return map[string]string{"SSH_ASKPASS": value("ASKPASS"), "HERDR_BIN_PATH": value("HERDRBIN")}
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
