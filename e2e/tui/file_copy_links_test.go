package tuie2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestCopyFiveThousandFiles(t *testing.T) {
	if os.Getenv("TUIOS_E2E_CP_BENCH") == "" {
		t.Skip("Set TUIOS_E2E_CP_BENCH to measure the copy.")
	}
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	src := filepath.Join(base, "project")
	makeSmallTree(t, src, 5000, 7)
	want := treeSums(t, src)
	r := runTuios(t, base, "cp", "-r", src, "build:~/project")
	if r.Code != 0 {
		t.Fatalf("cp exited %d: %s %s", r.Code, r.Stderr, r.Stdout)
	}
	t.Logf("5000 files in %d ms", r.Ms)
	sameTrees(t, "copy", want, treeSums(t, filepath.Join(farHome(remote), "project")))
}

func linkProject(t *testing.T, dir string) map[string]string {
	t.Helper()
	writeFarFile(t, filepath.Join(dir, "node_modules/pkg/tool"), "tool\n", 0755)
	if err := os.MkdirAll(filepath.Join(dir, "node_modules/.bin"), 0755); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		"node_modules/.bin/tool": "../pkg/tool",
		"loop":                   ".",
		"broken":                 "missing",
		"passwd":                 "/etc/passwd",
		"absolute":               filepath.Join(dir, "node_modules/pkg/tool"),
		"with\nnewline":          "./two//lines\nhere",
		"raw":                    "\xff",
	}
	for rel, target := range links {
		if err := os.Symlink(target, filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	return links
}

func TestCopyProjectLinks(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	src := filepath.Join(base, "project")
	links := linkProject(t, src)
	check := func(r cpRun, root string) {
		t.Helper()
		if r.Code != 0 {
			t.Fatalf("copy exited %d: %s %s", r.Code, r.Stderr, r.Stdout)
		}
		for rel, want := range links {
			got, err := os.Readlink(filepath.Join(root, rel))
			if err != nil || got != want {
				t.Fatalf("%q: got %q, %v, want %q", rel, got, err, want)
			}
		}
		sameTrees(t, "ordinary files", treeSums(t, src), treeSums(t, root))
	}
	check(runTuios(t, base, "cp", "-r", src, "build:~/tree"), filepath.Join(farHome(remote), "tree"))
	check(runTuios(t, base, "cp", "-rn", "--contents", src, "build:~/tree"), filepath.Join(farHome(remote), "tree"))
	back := filepath.Join(base, "back")
	check(runTuios(t, base, "cp", "-r", "build:~/tree", back), back)
	if r := runTuios(t, base, "cp", "-r", "build:~/tree/broken", filepath.Join(base, "one")); r.Code != 0 {
		t.Fatal(r)
	}
	if got, err := os.Readlink(filepath.Join(base, "one")); got != "missing" || err != nil {
		t.Fatal(got, err)
	}
}

func TestCopyHardLinksAsFiles(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	root := filepath.Join(farHome(remote), "src")
	writeFarFile(t, filepath.Join(root, "one"), "bytes\n", 0644)
	if err := os.Link(filepath.Join(root, "one"), filepath.Join(root, "two")); err != nil {
		t.Fatal(err)
	}
	randomFile(t, filepath.Join(root, "big"), 9<<20)
	if err := os.Mkdir(filepath.Join(root, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(root, "big"), filepath.Join(root, "sub", "also-big")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(base, "dst")
	if r := runTuios(t, base, "cp", "-r", "build:src", dst); r.Code != 0 {
		t.Fatal(r)
	}
	sameTrees(t, "hard links", treeSums(t, root), treeSums(t, dst))
	a, _ := os.Lstat(filepath.Join(dst, "one"))
	b, _ := os.Lstat(filepath.Join(dst, "two"))
	if os.SameFile(a, b) {
		t.Fatal("the copies share one inode")
	}
	if r := runTuios(t, base, "cp", "build:src/one", filepath.Join(base, "single")); r.Code != 0 {
		t.Fatal(r)
	}
}

func TestCopyNeverWritesThroughDestinationLinks(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	for _, pull := range []bool{true, false} {
		src, dst := filepath.Join(base, "source"), filepath.Join(farHome(remote), "out")
		from, to := src, "build:out"
		if pull {
			src, dst = filepath.Join(farHome(remote), "source"), filepath.Join(base, "out")
			from, to = "build:source", dst
		}
		other := filepath.Join(filepath.Dir(dst), "elsewhere")
		writeFarFile(t, filepath.Join(other, "ordinary"), "original", 0644)
		writeFarFile(t, filepath.Join(src, "d", "ordinary"), "changed", 0644)
		if err := os.Mkdir(dst, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, filepath.Join(dst, "d")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("target", filepath.Join(src, "d", "link")); err != nil {
			t.Fatal(err)
		}
		r := runTuios(t, base, "cp", "-rf", "--contents", from, to)
		if msg := r.Stderr + r.Stdout; !strings.Contains(msg, "symbolic link") || !strings.Contains(msg, "/d") {
			t.Errorf("the error did not name the link: %+v", r)
		}
		if data, err := os.ReadFile(filepath.Join(other, "ordinary")); string(data) != "original" || err != nil || r.Code == 0 {
			t.Fatalf("pull=%t, file=%q: %v %+v", pull, data, err, r)
		}
		if _, err := os.Lstat(filepath.Join(other, "link")); !os.IsNotExist(err) {
			t.Fatalf("link outside the folder: %v", err)
		}
	}
}

func TestCopyLinksWithOldDaemon(t *testing.T) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("Set TUIOS_E2E_OLD_BIN to the previous binary.")
	}
	base, remote := t.TempDir(), remoteMachine(t)
	writeRemoteConfig(t, remote, "[hosts.\"*\"]\nfiles_roots = [\"~\"]\nfiles_min_free = \"0\"\n")
	cmd := exec.Command(old, "new", "far", "--detach")
	cmd.Env = cliEnv(remote)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	writeOneHostConfig(t, base, old)
	killDaemon(t, base)
	if out, err := tuiosCLIEnv(t, base, []string{"TUIOS_SSH=" + writeFakeSSHTo(t, base, remote)}, "new", "home", "--detach"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool { return strings.Contains(s, "build") && strings.Contains(s, "up") }, "build did not connect")
	src := filepath.Join(base, "tree")
	linkProject(t, src)
	check := func(r cpRun, dst string) {
		t.Helper()
		if r.Code != 3 || strings.Count(r.Stderr, "skipped symbolic links") != 1 {
			t.Fatalf("want a single warning and exit 3: %+v", r)
		}
		sameTrees(t, "ordinary files", treeSums(t, src), treeSums(t, dst))
		if _, err := os.Lstat(filepath.Join(dst, "broken")); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	far := filepath.Join(farHome(remote), "tree")
	check(runTuios(t, base, "cp", "-r", src, "build:tree"), far)
	if err := os.Symlink("missing", filepath.Join(far, "broken")); err != nil {
		t.Fatal(err)
	}
	back := filepath.Join(base, "back")
	check(runTuios(t, base, "cp", "-r", "build:tree", back), back)
}

func waitCopyPart(t *testing.T, remote string) string {
	t.Helper()
	dir := privateParts(remote)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(dir); err == nil {
			for _, part := range partsIn(t, dir) {
				p := filepath.Join(dir, part)
				if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
					return p
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the receiver did not write a part")
	return ""
}

func TestCopyRemovesParts(t *testing.T) {
	for _, test := range []string{"changed", "interrupt", "offline", "restart", "missing"} {
		t.Run(test, func(t *testing.T) {
			base, remote := t.TempDir(), remoteMachine(t)
			hold := filepath.Join(base, "hold")
			writeFarFile(t, hold, "hold", 0600)
			src := filepath.Join(base, "file")
			from, to, receiver, folder := src, "build:file", remote, farHome(remote)
			size := 12 << 20
			if test == "changed" {
				src = filepath.Join(farHome(remote), "original")
				from, to, receiver, folder = "build:original", filepath.Join(base, "out"), base, base
				size = 32 << 20
			}
			want := randomFile(t, src, size)
			ssh := writeFakeSSHTo(t, base, remote)
			env := hubWithFileHost(t, base, remote, ssh, "TUIOS_TEST_KNOBS=transfer_hold="+hold)
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, tuiosBin, "cp", "--json", from, to)
			cmd.Env, cmd.Dir = cliEnv(base), workDirIn(t, base)
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			part := waitCopyPart(t, receiver)
			code := 130
			switch test {
			case "changed":
				code = 6
				if err := os.Truncate(src, int64(size+1)); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(hold); err != nil {
					t.Fatal(err)
				}
			case "offline":
				if err := os.Rename(ssh, ssh+".off"); err != nil {
					t.Fatal(err)
				}
				pid := daemonPID(t, remote)
				if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				waitProcessGone(t, "the daemon did not exit", pid)
				fallthrough
			case "interrupt":
				if err := cmd.Process.Signal(os.Interrupt); err != nil {
					t.Fatal(err)
				}
			case "restart", "missing":
				pid := daemonPID(t, base)
				if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				waitProcessGone(t, "the daemon did not exit", pid)
				if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
					t.Fatal(err)
				}
			}
			_ = cmd.Wait()
			if test != "restart" && test != "missing" && cmd.ProcessState.ExitCode() != code {
				t.Fatalf("want exit %d, got %d: %s", code, cmd.ProcessState.ExitCode(), out.String())
			}
			if test == "missing" {
				if err := os.Rename(src, src+".away"); err != nil {
					t.Fatal(err)
				}
			}
			if test == "offline" || test == "restart" || test == "missing" {
				if err := os.Remove(hold); err != nil {
					t.Fatal(err)
				}
				if test == "offline" {
					if err := os.Rename(ssh+".off", ssh); err != nil {
						t.Fatal(err)
					}
					if out, err := tuiosCLI(t, remote, "new", "again", "--detach"); err != nil {
						t.Fatalf("%v: %s", err, out)
					}
				} else {
					if out, err := tuiosCLIEnv(t, base, env, "new", "again", "--detach"); err != nil {
						t.Fatalf("%v: %s", err, out)
					}
				}
				waitForHostListing(t, base, func(s string) bool { return strings.Contains(s, "build") && strings.Contains(s, "up") }, "build did not return")
				if test == "restart" || test == "missing" {
					_, id, _ := strings.Cut(part, ".tuios-part-")
					row := waitTransferEnd(t, base, id, 30*time.Second)
					if test == "missing" {
						if row.State != "failed" {
							t.Fatalf("missing file: %+v", row)
						}
					} else if row.State != "done" || row.ResumedFrom == 0 {
						t.Fatalf("resume: %+v", row)
					}
				} else {
					if r := runTuios(t, base, "cp", src, "build:file"); r.Code != 0 {
						t.Fatalf("retry: %+v", r)
					}
				}
				if test != "missing" && fileSHA(t, filepath.Join(farHome(remote), "file")) != want {
					t.Fatal("the copy changed")
				}
			}
			if parts := append(partsIn(t, privateParts(receiver)), partsIn(t, folder)...); len(parts) != 0 {
				t.Fatalf("leftover parts: %v", parts)
			}
		})
	}
}

func TestCopyFromOldHub(t *testing.T) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("Set TUIOS_E2E_OLD_BIN to the previous binary.")
	}
	base, remote := t.TempDir(), remoteMachine(t)
	writeRemoteConfig(t, remote, "[hosts.\"*\"]\nfiles_roots = [\"~\"]\nfiles_min_free = \"0\"\n")
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	writeOneHostConfig(t, base, tuiosBin)
	killDaemon(t, base)
	ssh := writeFakeSSHTo(t, base, remote)
	run := func(code int, args ...string) {
		t.Helper()
		cmd := exec.Command(old, args...)
		cmd.Env = append(cliEnv(base), "TUIOS_SSH="+ssh)
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != code {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	run(0, "new", "home", "--detach")
	waitForHostListing(t, base, func(s string) bool { return strings.Contains(s, "build") && strings.Contains(s, "up") }, "build did not connect")
	src := filepath.Join(farHome(remote), "tree")
	linkProject(t, src)
	back := filepath.Join(base, "back")
	run(3, "cp", "-r", "build:tree", back)
	sameTrees(t, "old reader", treeSums(t, src), treeSums(t, back))
	run(0, "cp", "-r", back, "build:again")
	sameTrees(t, "old sender", treeSums(t, src), treeSums(t, filepath.Join(farHome(remote), "again")))
}

func TestCopyNamedLinks(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	home := farHome(remote)
	source := filepath.Join(base, "real-source")
	writeFarFile(t, filepath.Join(source, "readme"), "project\n", 0644)
	writeFarFile(t, filepath.Join(home, "disk", "projects", "existing"), "keep", 0644)
	for name, target := range map[string]string{
		filepath.Join(source, "internal"): "readme",
		filepath.Join(base, "project"):    "real-source",
		filepath.Join(home, "dev"):        "disk/projects",
		filepath.Join(home, "from"):       "disk/projects/project",
		filepath.Join(base, "downloads"):  "local-disk",
	} {
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(base, "local-disk"), 0755); err != nil {
		t.Fatal(err)
	}
	check := func(from, to, dst string) {
		t.Helper()
		r := runTuios(t, base, "cp", "-r", from, to)
		if r.Code != 0 {
			t.Fatalf("%s to %s: %+v", from, to, r)
		}
		if fi, err := os.Lstat(dst); err != nil || !fi.IsDir() {
			t.Fatalf("expected a real folder at %s: %v", dst, err)
		}
		if link, err := os.Readlink(filepath.Join(dst, "internal")); err != nil || link != "readme" {
			t.Fatalf("inside link: %q %v", link, err)
		}
		if data, err := os.ReadFile(filepath.Join(dst, "readme")); err != nil || string(data) != "project\n" {
			t.Fatalf("readme: %q %v", data, err)
		}
	}
	check(filepath.Join(base, "project"), "build:~/dev", filepath.Join(home, "disk/projects/project"))
	check("build:~/from", filepath.Join(base, "downloads"), filepath.Join(base, "local-disk/from"))
	check(filepath.Join(base, "project"), "build:~/dev/nested", filepath.Join(home, "disk/projects/nested"))
	check("build:~/dev/project", filepath.Join(base, "downloads/back"), filepath.Join(base, "local-disk/back"))
	if r := runTuios(t, base, "cp", "build:~/from/internal", filepath.Join(base, "downloads/file")); r.Code != 0 {
		t.Fatal(r)
	}
	if fi, err := os.Lstat(filepath.Join(base, "local-disk/file")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("the named file link did not copy as a file: %v", err)
	}
}

func TestCopyHoldsNamedFolder(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	home := farHome(remote)
	hold := filepath.Join(base, "hold")
	writeFarFile(t, hold, "hold", 0600)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote), "TUIOS_TEST_KNOBS=transfer_hold="+hold)
	old, other := filepath.Join(home, "old"), filepath.Join(home, "other")
	link, moved := filepath.Join(home, "dev"), filepath.Join(home, "moved")
	for _, p := range []string{old, other} {
		if err := os.Mkdir(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(old, link); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(base, "payload")
	want := randomFile(t, src, 12<<20)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tuiosBin, "cp", "--json", src, "build:~/dev")
	var out bytes.Buffer
	cmd.Env, cmd.Dir = cliEnv(base), workDirIn(t, base)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitCopyPart(t, remote)
	if err := os.Rename(old, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(old, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, link+".new"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(link+".new", link); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	for _, p := range []string{old, other} {
		if _, err := os.Lstat(filepath.Join(p, "payload")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("wrote into %s: %v", p, err)
		}
	}
	if fileSHA(t, filepath.Join(moved, "payload")) != want {
		t.Fatal("the original folder did not receive the file")
	}
}

func TestCopyNamedLinkToProtectedFolder(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	home := farHome(remote)
	key := filepath.Join(home, ".ssh", "id_ed25519")
	src := filepath.Join(base, "id_ed25519")
	writeFarFile(t, src, "changed", 0600)
	writeFarFile(t, key, "original", 0600)
	if err := os.Symlink(".ssh", filepath.Join(home, "dev")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{src, "build:~/dev"}, {src, "build:~/dev/id_ed25519"}, {"build:~/dev", filepath.Join(base, "out")}} {
		if r := runTuios(t, base, "cp", "-rf", args[0], args[1]); r.Code != 4 {
			t.Fatalf("expected a refusal: %+v", r)
		}
	}
	if got, err := os.ReadFile(key); err != nil || string(got) != "original" {
		t.Fatal(string(got), err)
	}
}

func TestCopyHardLinkOutsideSource(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	home := farHome(remote)
	file := filepath.Join(home, "project", "alias")
	writeFarFile(t, file, "data", 0644)
	if err := os.Link(file, filepath.Join(home, "outside")); err != nil {
		t.Fatal(err)
	}
	r := runTuios(t, base, "cp", "-r", "build:project", filepath.Join(base, "out"))
	if r.Code != 4 || !strings.Contains(r.Stdout+r.Stderr, "outside the source folder") || !strings.Contains(r.Stdout+r.Stderr, "new file") {
		t.Fatalf("missing refusal or recovery step: %+v", r)
	}
}

func TestCopyExplorerLinkedFolder(t *testing.T) {
	requireReal(t, "uses two daemons")
	base, remote := t.TempDir(), remoteMachine(t)
	writeRemoteConfig(t, remote, relayFilesPolicy+"files_roots = [\"~\"]\n")
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	far := filepath.Join(farHome(remote), "disk")
	if err := os.MkdirAll(far, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("disk", filepath.Join(farHome(remote), "dev")); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("remote: %v %s", err, out)
	}
	writeFarFile(t, filepath.Join(base, "HOME", "project", "paper.txt"), "text", 0644)
	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: []string{"TUIOS_SSH=" + ssh}, cols: 160, rows: 44})
	waitBoot(t, term)
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "build did not connect")
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "cd ~/project && clear && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
	sendKeys(t, term, tuitest.Ctrl('b'), "f")
	railLists(t, term, "the explorer did not open", []string{"paper.txt"}, []string{"Search files"})
	sendKeys(t, term, "c", "build:~/dev", tuitest.Enter)
	filesWaitDisk(t, 30*time.Second, "the file to land in the linked folder", func() bool {
		data, err := os.ReadFile(filepath.Join(far, "paper.txt"))
		return err == nil && string(data) == "text"
	})
}
