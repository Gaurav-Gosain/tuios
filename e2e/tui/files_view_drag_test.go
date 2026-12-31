package tuie2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestFilesViewDragAndDrop drags rows of the Files view with the mouse, the
// way a person does, between this machine and a linked host:
//
//   - three marked files onto a folder row on build: the label says the
//     copy, the folder opens when it is held, and the release copies the
//     files there. transfer-list shows the copies, into that folder, not
//     moves;
//   - a file that is there already: the label says it has the same bytes,
//     and esc puts it down;
//   - a file with alt: a move between machines;
//   - a file onto a crumb: a move on this machine;
//   - a folder onto itself: refused, in the warning colour;
//   - a file onto the pane on the drop shelf: the pane has its path.
//
// Frames of the label, the check, the refusal and the shelf are the
// artifact.
//
// Negative control: with filesArmDrag cut from FilesClick, the wait for
// the first label times out.
func TestFilesViewDragAndDrop(t *testing.T) {
	requireReal(t, "links a second daemon as a host")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	far := filepath.Join(remote, "HOME", "out", "inbox")
	if err := os.MkdirAll(far, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, remote, "new", "far-shell", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	project := filepath.Join(base, "HOME", "project")
	big := filepath.Join(project, "big")
	if err := os.MkdirAll(filepath.Join(big, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	blob := make([]byte, 1<<20)
	for i, name := range []string{"part1.bin", "part2.bin", "part3.bin", "whole.bin"} {
		for j := range blob {
			blob[j] = byte(i*31 + j*7)
		}
		if err := os.WriteFile(filepath.Join(big, name), blob, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: []string{"TUIOS_SSH=" + ssh}, cols: 160, rows: 44})
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := tuiosCLI(t, base, "transfers")
			t.Logf("copies at the end:\n%s\nscreen:\n%s", out, term.Snapshot())
		}
	})
	waitBoot(t, term)
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "cd ~/project/big && clear && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
	sendKeys(t, term, tuitest.Ctrl('b'), "f")
	railLists(t, term, "Ctrl+B f did not open the view on big", []string{"part1.bin", "whole.bin"}, []string{"Search files"})
	sendKeys(t, term, "\\", ":", "build:~/out", tuitest.Enter)
	railLists(t, term, "the second side did not go to build", []string{"build", "linked", "inbox"}, nil)
	sendKeys(t, term, tuitest.Tab)

	at := func(text string, right bool) (int, int) {
		t.Helper()
		s := term.Screen()
		_, rows := s.Size()
		for r := range rows {
			div := filesDividerCol(s, r)
			line := []rune(s.Line(r))
			for i := 0; i+len([]rune(text)) <= len(line); i++ {
				if string(line[i:i+len([]rune(text))]) != text {
					continue
				}
				if div < 0 || (i > div) == right {
					return i, r
				}
			}
		}
		t.Fatalf("no %q on the screen:\n%s", text, term.Snapshot())
		return 0, 0
	}
	carry := func(fromX, fromY, toX, toY int, mods tuitest.KeyMods, label string) {
		t.Helper()
		mousePress(t, term, fromX, fromY, tuitest.MouseLeft, mods)
		steps := max(abs(toX-fromX), abs(toY-fromY))
		for i := 1; i <= steps; i++ {
			mouseMotion(t, term, fromX+(toX-fromX)*i/steps, fromY+(toY-fromY)*i/steps, tuitest.MouseLeft, mods)
		}
		if err := term.WaitForText(label, uiTimeout); err != nil {
			t.Fatalf("the label never said %q: %v\n%s", label, err, term.Snapshot())
		}
	}
	below := func(right bool) (int, int) {
		x, y := at("Name", right)
		return x + 1, y + 5
	}

	sendKeys(t, term, "j", "x", "x", "x")
	railLists(t, term, "x did not mark three rows", []string{"3 marked"}, nil)
	px, py := at("part1.bin", false)
	ix, iy := at("inbox", true)
	carry(px+2, py, ix+2, iy, 0, "Copy 3 items")
	if err := term.WaitForText("out › inbox", uiTimeout); err != nil {
		t.Fatalf("inbox did not open while it was held: %v\n%s", err, term.Snapshot())
	}
	mouseMotion(t, term, ix+3, iy, tuitest.MouseLeft, 0)
	if err := term.WaitForText("Copy 3 items (3 MiB) into build ~/out/inbox.", uiTimeout); err != nil {
		t.Fatalf("the label does not name inbox: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "files-drag-label")
	mouseRelease(t, term, ix+3, iy, tuitest.MouseLeft, 0)
	for _, name := range []string{"part1.bin", "part2.bin", "part3.bin"} {
		filesWaitDisk(t, 60*time.Second, "the copy of "+name+" to land in inbox", func() bool {
			_, err := os.Stat(filepath.Join(far, name))
			return err == nil
		})
		if _, err := os.Stat(filepath.Join(big, name)); err != nil {
			t.Fatalf("ASSERTION: a drag between machines took %s away: %v", name, err)
		}
	}
	var list struct {
		Transfers []struct {
			Dst struct {
				Host string `json:"host"`
				Path string `json:"path"`
			} `json:"dst"`
			Move bool `json:"move"`
		} `json:"transfers"`
	}
	raw := dialFileVerbs(t, base).mustRaw("transfer-list", map[string]any{})
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("transfer-list: %v\n%s", err, raw)
	}
	copies := 0
	for _, tr := range list.Transfers {
		if tr.Dst.Host == "build" && strings.Contains(tr.Dst.Path, "out/inbox/part") {
			copies++
			if tr.Move {
				t.Errorf("ASSERTION: the drag to another machine is a move: %s", raw)
			}
		}
	}
	if copies != 3 {
		t.Fatalf("ASSERTION: transfer-list has %d copies into build ~/out/inbox, want 3:\n%s", copies, raw)
	}
	saveTransferArtifact(t, "files-drag-transfers", json.RawMessage(raw))

	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "marked") }, uiTimeout); err != nil {
		t.Fatalf("the drop left the marks: %v\n%s", err, term.Snapshot())
	}
	px, py = at("part1.bin", false)
	bx, by := below(true)
	carry(px+2, py, bx, by, 0, "1 is there with the same bytes: left as is.")
	copiesFrame(t, term, "files-drag-check")
	sendKeys(t, term, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "Copy part1.bin") }, uiTimeout); err != nil {
		t.Fatalf("esc did not put the file down: %v\n%s", err, term.Snapshot())
	}
	mouseRelease(t, term, bx, by, tuitest.MouseLeft, 0)

	wx, wy := at("whole.bin", false)
	carry(wx+2, wy, bx, by, tuitest.ModAlt, "Move whole.bin (1 MiB) into build ~/out/inbox.")
	mouseRelease(t, term, bx, by, tuitest.MouseLeft, tuitest.ModAlt)
	filesWaitDisk(t, 60*time.Second, "the move of whole.bin", func() bool {
		_, errSrc := os.Stat(filepath.Join(big, "whole.bin"))
		_, errDst := os.Stat(filepath.Join(far, "whole.bin"))
		return os.IsNotExist(errSrc) && errDst == nil
	})

	cx, cy := at("project", false)
	px, py = at("part3.bin", false)
	carry(px+2, py, cx+1, cy, 0, "into")
	if err := term.WaitForText("~/project.", uiTimeout); err != nil {
		t.Fatalf("the label does not name ~/project: %v\n%s", err, term.Snapshot())
	}
	if !strings.Contains(term.Screen().Text(), "Move part3.bin") {
		t.Fatalf("ASSERTION: a drag on one machine is not a move:\n%s", term.Snapshot())
	}
	mouseRelease(t, term, cx+1, cy, tuitest.MouseLeft, 0)
	filesWaitDisk(t, uiTimeout, "the move of part3.bin into project", func() bool {
		_, errSrc := os.Stat(filepath.Join(big, "part3.bin"))
		_, errDst := os.Stat(filepath.Join(project, "part3.bin"))
		return os.IsNotExist(errSrc) && errDst == nil
	})

	sx, sy := at("sub", false)
	mousePress(t, term, sx+1, sy, tuitest.MouseLeft, 0)
	mouseMotion(t, term, sx+4, sy, tuitest.MouseLeft, 0)
	mouseMotion(t, term, sx+6, sy, tuitest.MouseLeft, 0)
	if err := term.WaitForText("A folder cannot go into itself.", uiTimeout); err != nil {
		t.Fatalf("the label did not refuse a folder onto itself: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "files-drag-refused")
	mouseRelease(t, term, sx+6, sy, tuitest.MouseLeft, 0)
	if fi, err := os.Stat(filepath.Join(big, "sub")); err != nil || !fi.IsDir() {
		t.Fatalf("ASSERTION: the refused drop moved sub: %v", err)
	}

	px, py = at("part2.bin", false)
	mousePress(t, term, px+2, py, tuitest.MouseLeft, 0)
	mouseMotion(t, term, px+4, py+1, tuitest.MouseLeft, 0)
	mouseMotion(t, term, px+6, py+2, tuitest.MouseLeft, 0)
	if err := term.WaitForText("Drop on a pane:", uiTimeout); err != nil {
		t.Fatalf("the drop shelf did not show: %v\n%s", err, term.Snapshot())
	}
	hx, hy := at("Drop on a pane:", false)
	tx := hx + len("Drop on a pane:") + 3
	for y := py + 2; y <= hy; y++ {
		mouseMotion(t, term, tx, y, tuitest.MouseLeft, 0)
	}
	if err := term.WaitForText("part2.bin (1 MiB) → ", uiTimeout); err != nil {
		t.Fatalf("the label does not name the pane: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "files-drag-shelf")
	mouseRelease(t, term, tx, hy, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(unwrapped(paneBorderRows(s.Text())), "big/part2.bin")
	}, uiTimeout); err != nil {
		t.Fatalf("the pane did not get the path: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "files-drag-pane")
}

func TestSplitFilesBetweenMachines(t *testing.T) {
	requireReal(t, "uses separate daemons")
	for _, both := range []bool{false, true} {
		t.Run(map[bool]string{false: "local", true: "relay"}[both], func(t *testing.T) {
			base := t.TempDir()
			left, right := base, remoteMachine(t)
			hosts := []string{"east"}
			machines := map[string]string{"someone@eastbox": right}
			leftName := "~/project"
			if both {
				left = remoteMachine(t)
				hosts = append(hosts, "west")
				machines["someone@westbox"] = left
				leftName = "west:~/project"
			}
			writeMachinesConfig(t, base, hosts)
			ssh := writeFakeSSHMulti(t, base, machines)
			dirs := []string{filepath.Join(left, "HOME", "project"), filepath.Join(right, "HOME", ".config", "nvim")}
			prefixes := []string{"one", "two"}
			for i, dir := range dirs {
				for _, sub := range []string{"target", prefixes[i] + "-tree"} {
					if err := os.MkdirAll(filepath.Join(dir, sub), 0700); err != nil {
						t.Fatal(err)
					}
				}
				for _, suffix := range []string{"-tree/data", "-a", "-b", "-single", "-solo", "-keytree/data", "-c", "-d"} {
					file := prefixes[i] + suffix
					if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			downloads := filepath.Join(right, "HOME", "Downloads")
			payload := bytes.Repeat([]byte("download"), 256<<10)
			for path, data := range map[string][]byte{
				filepath.Join(dirs[0], "send.bin"):        payload,
				filepath.Join(dirs[0], "merge", "same"):   []byte("same"),
				filepath.Join(dirs[0], "merge", "new"):    []byte("new"),
				filepath.Join(downloads, "merge", "same"): []byte("same"),
				filepath.Join(downloads, "merge", "keep"): []byte("keep"),
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			hold := filepath.Join(base, "hold")
			for _, remote := range machines {
				if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
					t.Fatalf("%v %s", err, out)
				}
			}
			term := startIn(t, base, startOpts{args: []string{"new", "hub"}, env: []string{"TUIOS_SSH=" + ssh, "TUIOS_TEST_KNOBS=transfer_hold=" + hold}, cols: 160, rows: 44})
			waitBoot(t, term)
			for _, host := range hosts {
				waitForHostListing(t, base, func(s string) bool { return containsAll(s, host, "up") }, "waiting for "+host)
			}
			newWindow(t, term)
			enterTerminalMode(t, term)
			sendKeys(t, term, tuitest.Ctrl('b'), "f")
			railLists(t, term, "open Files", []string{"Name"}, nil)
			sendKeys(t, term, ":", leftName, tuitest.Enter)
			railLists(t, term, "open project", []string{"one-single"}, nil)
			sendKeys(t, term, "\\", ":", "east:~/.config/nvim", tuitest.Enter)
			railLists(t, term, "split", []string{"one-single", "two-single"}, nil)
			frame := func(name string) { copiesFrame(t, term, "split-"+filepath.Base(t.Name())+"-"+name) }
			frame("before")
			t.Cleanup(func() {
				if t.Failed() {
					t.Log(term.Snapshot())
				}
			})
			pos := func(side int, word string) (int, int) {
				t.Helper()
				s := term.Screen()
				for y := 2; y < 30; y++ {
					line := s.Line(y)
					if col := strings.Index(line, word); col >= 0 {
						x := len([]rune(line[:col])) + 1
						if (x > 80) == (side == 1) {
							return x, y
						}
						if side == 1 {
							if col := strings.LastIndex(line, word); col >= 0 && len([]rune(line[:col])) > 80 {
								return len([]rune(line[:col])) + 1, y
							}
						}
					}
				}
				t.Fatalf("missing %s on side %d\n%s", word, side, term.Snapshot())
				return 0, 0
			}
			for i, prefix := range prefixes {
				for _, item := range []struct {
					suffix            string
					keys, mark, under bool
				}{
					{"-single", false, false, true}, {"-a", false, true, false}, {"-tree", false, false, true},
					{"-single", false, false, false}, {"-a", false, true, true}, {"-tree", false, false, false},
					{"-solo", true, false, false}, {"-c", true, true, false}, {"-keytree", true, false, false},
				} {
					name := prefix + item.suffix
					x, y := pos(i, name)
					if item.mark || item.keys {
						mouseClick(t, term, x, y, tuitest.MouseLeft, 0)
					}
					if item.mark {
						sendKeys(t, term, "x", "x")
						railLists(t, term, "mark", []string{"2 marked"}, nil)
					}
					dest := dirs[1-i]
					if item.keys {
						sendKeys(t, term, "c")
					} else {
						dx, dy := pos(1-i, "target")
						if item.under {
							dest = filepath.Join(dest, "target")
						} else {
							dy = 25
						}
						mousePress(t, term, x, y, tuitest.MouseLeft, 0)
						mouseMotion(t, term, x+4, y, tuitest.MouseLeft, 0)
						mouseMotion(t, term, dx, dy, tuitest.MouseLeft, 0)
						mouseRelease(t, term, dx, dy, tuitest.MouseLeft, 0)
					}
					files := []string{name}
					if item.mark {
						files = append(files, prefix+map[string]string{"-a": "-b", "-c": "-d"}[item.suffix])
					}
					for _, file := range files {
						if strings.HasSuffix(file, "tree") {
							file += "/data"
						}
						filesWaitDisk(t, uiTimeout, "copy "+file+" to "+dest, func() bool {
							data, _ := os.ReadFile(filepath.Join(dest, file))
							return string(data) == file
						})
					}
					if !item.under {
						railLists(t, term, "refresh both sides", []string{name}, []string{"marked", "arriving"})
					}
					if item.under {
						frame(name + "-target")
					} else {
						frame(name)
					}
				}
			}
			x, y := pos(1, "target")
			mouseClick(t, term, x, y, tuitest.MouseLeft, 0)
			sendKeys(t, term, ":", "east:~/Downloads", tuitest.Enter)
			railLists(t, term, "open Downloads", []string{"~ › Downloads", "send.bin"}, nil)
			drop := func(word string) {
				sx, sy := pos(0, word)
				mousePress(t, term, sx, sy, tuitest.MouseLeft, 0)
				mouseMotion(t, term, sx+4, sy, tuitest.MouseLeft, 0)
				mouseMotion(t, term, 120, 22, tuitest.MouseLeft, 0)
				mouseRelease(t, term, 120, 22, tuitest.MouseLeft, 0)
			}
			frame("downloads")
			if err := os.WriteFile(hold, nil, 0600); err != nil {
				t.Fatal(err)
			}
			drop("send.bin")
			moving := regexp.MustCompile(" [1-9][0-9]?%")
			if err := term.WaitFor(func(sc tuitest.Screen) bool {
				return containsAll(sc.Text(), "Copies", "1 running", "Downloads", "send.bin") && moving.MatchString(sc.Text())
			}, uiTimeout); err != nil {
				t.Fatal(err)
			}
			frame("progress")
			if err := os.Remove(hold); err != nil {
				t.Fatal(err)
			}
			filesWaitDisk(t, uiTimeout, "drop in Downloads", func() bool {
				b, _ := os.ReadFile(filepath.Join(downloads, "send.bin"))
				return bytes.Equal(b, payload)
			})
			drop("merge")
			filesWaitDisk(t, uiTimeout, "merge in Downloads", func() bool {
				for _, name := range []string{"same", "keep", "new"} {
					b, _ := os.ReadFile(filepath.Join(downloads, "merge", name))
					if string(b) != name {
						return false
					}
				}
				return true
			})
			railLists(t, term, "finish", []string{"20 done"}, []string{"arriving"})
			frame("after")
		})
	}
}

func TestFileCopyNeedsConfirmation(t *testing.T) {
	requireReal(t, "uses two private daemons")
	base, remote := t.TempDir(), remoteMachine(t)
	writeRemoteConfig(t, remote, "[hosts.\"*\"]\nallow = [\"list\",\"files\",\"write\"]\n")
	home := xdgDir(remote, "HOME")
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "example.txt")
	src := filepath.Join(base, "example.txt")
	if err := os.WriteFile(src, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	c := dialFileVerbs(t, base)
	for _, choice := range []string{"skip", "replace"} {
		var r transferRow
		c.must("transfer-start", map[string]any{"src": map[string]string{"path": src}, "dst": map[string]string{"host": "build", "path": "~/.ssh/example.txt"}, "conflict": "ask"}, &r)
		filesWaitDisk(t, uiTimeout, "confirm the protected file", func() bool {
			current := transferNow(t, base, r.ID)
			if current.State == "failed" || current.State == "done" {
				t.Fatalf("no question: %+v", current)
			}
			return current.State == "conflict"
		})
		if b, _ := os.ReadFile(path); string(b) != "old" {
			t.Fatalf("wrote before confirmation: %q", b)
		}
		c.must("transfer-answer", map[string]any{"id": r.ID, "choice": choice, "rel": "example.txt"}, nil)
		if row := waitTransferEnd(t, base, r.ID, uiTimeout); row.State != "done" {
			t.Fatalf("%s: %+v", choice, row)
		}
		want := "old"
		if choice == "replace" {
			want = "new"
		}
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Fatalf("%s: got %q", choice, b)
		}
	}
}
