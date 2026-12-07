package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestAHostOverTRP links a daemon to a host whose [hosts] address is
// tuios://, and runs tuios cp through that link: the daemon transfer engine,
// with folders and the far machine's files_roots, over TRP in place of ssh.
//
// What it must do, and how each check could pass wrongly:
//   - With no pin kept, the host is not up and the listing names the fix,
//     'tuios connect --pin'. A link that fell back to ssh shows an ssh error
//     in its place, since no ssh stand-in is set.
//   - With the pin kept, the host comes up, and the TRP server logs a host
//     link. The listing marks the address as TRP and experimental.
//   - A folder copied to the host and back has the same files with the same
//     SHA-256. The hub has no ssh stand-in, so the bytes can only go over TRP.
//   - A command that needs ssh refuses the host and says why.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "A host over TRP").
func TestAHostOverTRP(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	trpAuthorize(t, remote, trpKey(t, base))
	writeRemoteConfig(t, remote, "[hosts.\"*\"]\nfiles_roots = [\"~\"]\nfiles_min_free = \"0\"\n")
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("start the far daemon: %v\n%s", err, out)
	}
	srv := startTRPServer(t, remote)
	addr := "tuios://127.0.0.1:" + strconv.Itoa(srv.port)

	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf("[hosts.build]\naddr = %q\nconnect_timeout = 5\n", addr)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "home", "--detach"); err != nil {
		t.Fatalf("start the hub daemon: %v\n%s", err, out)
	}
	art := artifactDir(t)
	var report strings.Builder
	brief := func(s string) string {
		var keep []string
		for line := range strings.SplitSeq(s, "\n") {
			if !strings.Contains(line, `"event":"file"`) && !strings.Contains(line, `"event":"progress"`) {
				keep = append(keep, line)
			}
		}
		return strings.Join(keep, "\n")
	}
	defer func() {
		fmt.Fprintf(&report, "--- the TRP server log\n%s", trpReadLog(srv.log))
		_ = os.WriteFile(filepath.Join(art, "trp-host.txt"), []byte(report.String()), 0o644)
	}()

	listing := waitForHostListing(t, base, func(s string) bool {
		return strings.Contains(s, "build") && strings.Contains(s, "tuios connect --pin")
	}, "with no pin kept, the listing never named 'tuios connect --pin'")
	fmt.Fprintf(&report, "$ tuios hosts, with no pin kept\n%s\n", listing)

	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, addr, "--call", "list-sessions"); err != nil {
		t.Fatalf("keep the pin of the server: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "call", "retry-host", `{"host":"build"}`); err != nil {
		t.Fatalf("retry the host: %v: %s", err, out)
	}
	listing = waitForHostListing(t, base, func(s string) bool {
		return strings.Contains(s, "build") && strings.Contains(s, "up")
	}, "with the pin kept, the hub never reported build up over TRP")
	fmt.Fprintf(&report, "$ tuios hosts, with the pin kept\n%s\n", listing)
	if !strings.Contains(listing, "(TRP, experimental)") {
		t.Fatalf("ASSERTION: the listing does not mark the TRP host as experimental:\n%s", listing)
	}
	if log := trpReadLog(srv.log); !strings.Contains(log, "a host link opened") {
		t.Fatalf("ASSERTION: the host came up, but not over a TRP link:\n%s", log)
	}

	tree := filepath.Join(base, "work", "tree")
	makeSmallTree(t, tree, 200, 7)
	want := treeSums(t, tree)
	r := runTuios(t, base, "cp", "--json", tree, "build:~/")
	fmt.Fprintf(&report, "$ tuios cp --json work/tree build:~/\nexit %d\n%s\n%s\n", r.Code, brief(r.Stdout), r.Stderr)
	if r.Code != 0 {
		t.Fatalf("ASSERTION: cp of a folder to the TRP host exited %d\n%s\n%s", r.Code, r.Stdout, r.Stderr)
	}
	if got := treeSums(t, filepath.Join(farHome(remote), "tree")); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("ASSERTION: the folder on the TRP host differs from the source")
	}
	back := filepath.Join(base, "back")
	if err := os.MkdirAll(back, 0o755); err != nil {
		t.Fatal(err)
	}
	r = runTuios(t, base, "cp", "--json", "build:~/tree", back+"/")
	fmt.Fprintf(&report, "$ tuios cp --json build:~/tree back/\nexit %d\n%s\n%s\n", r.Code, brief(r.Stdout), r.Stderr)
	if r.Code != 0 {
		t.Fatalf("ASSERTION: cp of a folder from the TRP host exited %d\n%s\n%s", r.Code, r.Stdout, r.Stderr)
	}
	if got := treeSums(t, filepath.Join(back, "tree")); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("ASSERTION: the folder copied back from the TRP host differs from the source")
	}

	out, err := tuiosCLI(t, base, "new", "--host", "build", "--ssh", "-d", "x")
	fmt.Fprintf(&report, "$ tuios new --host build --ssh -d x\n%s\n", out)
	if err == nil || !strings.Contains(out, "needs ssh") {
		t.Fatalf("ASSERTION: a command that runs ssh did not refuse the TRP host: %v\n%s", err, out)
	}
}
