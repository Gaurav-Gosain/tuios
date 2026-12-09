package tuie2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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

// TestAPinnedKeyLinksOnlyAsItsHost links a hub over tuios:// with a key that
// its authorized_keys line pins to the name phone, as tuios pair writes it.
// The far machine gives phone no file roots and every other machine its home.
// The hub names itself in the link's open frame, and that name is not phone.
//
// What it must do, and how each check could pass wrongly:
//   - The TRP server refuses the link and logs the pinned name. A refusal for
//     another reason (no link at all) would not log it.
//   - tuios hosts says that the host refused the link, and names the pinned
//     name. A host that is down for another reason would not name it.
//   - tuios cp of a file to the far home stops at once with that reason. A
//     copy to a host that is only down waits for it, so a deadline catches a
//     copy that waits.
//   - The file is not on the far machine. A cp that reports a failure after
//     it wrote the file would pass the exit check alone.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "A pinned key links only as
// its host").
func TestAPinnedKeyLinksOnlyAsItsHost(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	pub := strings.TrimSpace(trpKey(t, base))
	trpAuthorize(t, remote, `command="`+tuiosBin+` stdio-proxy --as phone",restrict `+pub+" phone\n")
	writeRemoteConfig(t, remote, "[hosts.phone]\nfiles_roots = []\n\n[hosts.\"*\"]\nfiles_roots = [\"~\"]\nfiles_min_free = \"0\"\n")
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
	var report strings.Builder
	defer func() {
		fmt.Fprintf(&report, "--- the TRP server log\n%s", trpReadLog(srv.log))
		_ = os.WriteFile(filepath.Join(artifactDir(t), "trp-pinned-link.txt"), []byte(report.String()), 0o644)
	}()

	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, addr, "--call", "list-sessions"); err != nil {
		t.Fatalf("keep the pin of the server: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "call", "retry-host", `{"host":"build"}`); err != nil {
		t.Fatalf("retry the host: %v: %s", err, out)
	}

	src := filepath.Join(base, "work", "secret.txt")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("not for phone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The hub probes the host once the pin is kept. With the fix the host
	// refuses that link, and the listing says so and why. Without it the host
	// comes up.
	var listing string
	waitUntil(t, "the listing named the refused link, or build came up", 30*time.Second, func() (bool, string) {
		listing, _ = tuiosCLI(t, base, "hosts")
		return strings.Contains(listing, "refused this link") || strings.Contains(listing, " up "), listing
	})
	fmt.Fprintf(&report, "$ tuios hosts\n%s\n", listing)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tuiosBin, "cp", "--json", src, "build:~/")
	cmd.Dir = workDirIn(t, base)
	cmd.Env = cliEnv(base)
	out, err := cmd.CombinedOutput()
	fmt.Fprintf(&report, "$ tuios cp --json work/secret.txt build:~/\n%v\n%s\n", err, out)
	if err == nil {
		t.Fatalf("ASSERTION: a key pinned to phone copied a file to the far home as another machine\n%s", out)
	}
	if !strings.Contains(listing, "refused this link") || !strings.Contains(listing, "only as phone") {
		t.Fatalf("ASSERTION: the listing does not say that the host refused the link, and why:\n%s", listing)
	}
	if ctx.Err() != nil {
		t.Fatalf("ASSERTION: cp waited for a host that refused the link, and did not stop:\n%s", out)
	}
	if !strings.Contains(string(out), "only as phone") {
		t.Fatalf("ASSERTION: cp stopped without the reason the host gave:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(farHome(remote), "secret.txt")); err == nil {
		t.Fatalf("ASSERTION: cp failed, but the file is on the far machine")
	}
	if log := trpReadLog(srv.log); !strings.Contains(log, "only as phone") {
		t.Fatalf("ASSERTION: cp failed, but the TRP server log does not name the pin:\n%s", log)
	}
}
