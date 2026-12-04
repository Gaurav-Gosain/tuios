package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestServerBinaryRunsSessions runs cmd/tuios-server, the daemon with no TUI,
// as the daemon of an isolated base, and drives it with the tuios CLI. A
// session and a pane come up on it, the pane's output reaches capture-pane,
// and the pid file names the server, so no tuios daemon started in its place.
// The capture is written to TUIOS_E2E_ARTIFACTS as tuios-server-pane.txt.
func TestServerBinaryRunsSessions(t *testing.T) {
	requireReal(t, "runs cmd/tuios-server as a process of its own")
	bin := filepath.Join(t.TempDir(), "tuios-server")
	build := goBuild("-o", bin, "./cmd/tuios-server")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/tuios-server: %v\n%s", err, out)
	}

	base := t.TempDir()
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

	if out, err := tuiosCLI(t, base, "new", "-d", "srv"); err != nil {
		t.Fatalf("new -d srv: %v\n%s\n%s", err, out, serverLog())
	}
	if out, err := tuiosCLI(t, base, "new-window", "echo", "-s", "srv", "--no-focus", "--",
		"/bin/sh", "-c", "printf 'served-%s\\n' $((6*7)); exec sleep 900"); err != nil {
		t.Fatalf("new-window: %v\n%s\n%s", err, out, serverLog())
	}
	var pane string
	waitUntil(t, "the pane output reaches capture-pane", 30*time.Second, func() (bool, string) {
		pane, _ = tuiosCLI(t, base, "capture-pane", "-s", "srv", "-w", "echo")
		return strings.Contains(pane, "served-42"), pane
	})
	if found := pidFilesIn(runtimeDir); !strings.Contains(strings.Join(found, " "), "="+pid) {
		t.Fatalf("the daemon pid file does not name tuios-server (pid %s): %v", pid, found)
	}
	if dir := os.Getenv("TUIOS_E2E_ARTIFACTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "tuios-server-pane.txt"), []byte(pane), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
	}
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
