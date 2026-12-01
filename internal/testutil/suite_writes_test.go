package testutil

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const childMarker = "TUIOS_ISOLATION_CHILD"

// TestTheSuiteWritesNothingOutsideItsOwnTree is the guard this change exists to
// leave behind.
//
// It gives the whole suite a home of its own, seeded to look like a developer
// who has used tuios, runs it, and checksums the tree afterwards. A package
// that reaches a real path writes into that seeded tree instead, and the
// checksums say so.
//
// The tree is private, which is the point. The obvious cheaper design, having
// each test binary diff the developer's actual directories, was tried first and
// does not work: on a machine with tuios running, the live daemon rewrites its
// own session state while the tests run, and the check reports the daemon's
// writes as the suite's. A guard that fails for reasons the suite did not cause
// gets switched off, and then it guards nothing.
//
// CI runs the guard in two halves instead, so the suite runs once. With
// TUIOS_ISOLATION_SEED=DIR the test seeds DIR and records its checksums. The
// CI test steps then run with DIR as their home. With TUIOS_ISOLATION_VERIFY
// set to the same DIR, the test fails when the tree differs from the record.
func TestTheSuiteWritesNothingOutsideItsOwnTree(t *testing.T) {
	if dir := os.Getenv(seedEnv); dir != "" {
		seedAndRecord(t, dir)
		return
	}
	if dir := os.Getenv(verifyEnv); dir != "" {
		verifyRecord(t, dir)
		return
	}
	if os.Getenv(childMarker) != "" {
		t.Skip("this is the child suite")
	}
	if testing.Short() {
		t.Skip("runs the whole suite a second time")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain to run the suite with")
	}

	home := t.TempDir()
	seedUsedHome(t, home)
	watched := watchedDirs(home)

	before, err := checksum(watched)
	if err != nil {
		t.Fatalf("checksum the seeded tree: %v", err)
	}

	out, err := runSuite(t, home)
	if err != nil {
		t.Logf("the child suite did not pass, which this guard does not judge: %v", err)
	}

	after, err := checksum(watched)
	if err != nil {
		t.Fatalf("checksum the seeded tree: %v", err)
	}
	if diff := diffDirs(before, after); diff != nil {
		t.Fatalf("the suite reached outside its own directories:\n%v\n\nsuite output:\n%s", diff, tail(out))
	}
}

const (
	seedEnv   = "TUIOS_ISOLATION_SEED"
	verifyEnv = "TUIOS_ISOLATION_VERIFY"
)

const recordName = "isolation-sums.txt"

func watchedDirs(home string) []string {
	return []string{
		filepath.Join(home, "state"), filepath.Join(home, "config"),
		filepath.Join(home, "cache"), filepath.Join(home, "data"),
	}
}

func seedAndRecord(t *testing.T, home string) {
	t.Helper()
	seedUsedHome(t, home)
	sums, err := checksum(watchedDirs(home))
	if err != nil {
		t.Fatalf("checksum the seeded tree: %v", err)
	}
	var b strings.Builder
	for path, sum := range sums {
		b.WriteString(sum)
		b.WriteByte(' ')
		b.WriteString(path)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(home, recordName), []byte(b.String()), 0o600); err != nil {
		t.Fatalf("write the record: %v", err)
	}
}

func verifyRecord(t *testing.T, home string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, recordName))
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatal("The seed step did not run, because an earlier step failed. Fix that step first.")
	}
	if err != nil {
		t.Fatalf("read the record of the seeded tree: %v", err)
	}
	before := map[string]string{}
	for line := range strings.Lines(string(raw)) {
		sum, path, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if ok {
			before[path] = sum
		}
	}
	after, err := checksum(watchedDirs(home))
	if err != nil {
		t.Fatalf("checksum the seeded tree: %v", err)
	}
	if diff := diffDirs(before, after); diff != nil {
		t.Fatalf("the suite reached outside its own directories:\n%v", diff)
	}
}

func checksum(dirs []string) (map[string]string, error) {
	sums, err := hashDirs(dirs)
	if err != nil {
		return nil, err
	}
	for path := range sums {
		if strings.Contains(path, string(filepath.Separator)+"go"+string(filepath.Separator)+"telemetry"+string(filepath.Separator)) {
			delete(sums, path)
		}
	}
	return sums, nil
}

func seedUsedHome(t *testing.T, home string) {
	t.Helper()
	files := map[string]string{
		"state/tuios/sidebar.json":   `{"width":28,"accent_colors":{"real-window":"#ff8800"}}`,
		"config/tuios/config.toml":   "[appearance]\ntheme = \"catppuccin-mocha\"\n",
		"data/tuios/tape-trust.toml": "\n",
		"cache/tuios/marker":         "\n",
	}
	for rel, body := range files {
		path := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
}

const packagesEnv = "TUIOS_ISOLATION_PACKAGES"

func runSuite(t *testing.T, home string) (string, error) {
	t.Helper()
	root := moduleRootFrom(t)

	env := append(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_DATA_HOME="+filepath.Join(home, "data"),
		"XDG_STATE_HOME="+filepath.Join(home, "state"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"XDG_RUNTIME_DIR="+filepath.Join(home, "run"),
		"GOCACHE="+goEnv(t, "GOCACHE"),
		"GOMODCACHE="+goEnv(t, "GOMODCACHE"),
		childMarker+"=1",
	)

	pkgs := []string{"./internal/...", "./cmd/...", "./pkg/..."}
	if list := strings.Fields(os.Getenv(packagesEnv)); len(list) > 0 {
		pkgs = list
	}
	split := []string{}
	for _, p := range []string{"internal/app", "internal/session"} {
		if slices.ContainsFunc(pkgs, func(q string) bool {
			return strings.HasSuffix(q, "/"+p) || q == "./"+p || strings.HasPrefix(q, "./internal/...") || strings.HasPrefix(q, "./...")
		}) {
			split = append(split, "./"+p)
		}
	}
	cmd := exec.Command("go", append([]string{"test", "-count=1"}, pkgs...)...)
	lanes := filepath.Join(root, "scripts", "go-test-lanes.sh")
	if _, err := os.Stat(lanes); err == nil && len(split) > 0 && exec.Command("bash", "-c", `[ "${BASH_VERSINFO[0]}" -ge 4 ]`).Run() == nil {
		cmd = exec.Command("bash", append([]string{lanes, "-count=1", "--"}, pkgs...)...)
		env = append(env,
			"SPLIT="+strings.Join(split, " "),
			"LOG="+filepath.Join(t.TempDir(), "lanes.log"),
		)
	}
	cmd.Dir = root
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func goEnv(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		t.Fatalf("go env %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

func moduleRootFrom(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the package directory")
		}
		dir = parent
	}
}

func tail(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return strings.Join(lines, "\n")
}
