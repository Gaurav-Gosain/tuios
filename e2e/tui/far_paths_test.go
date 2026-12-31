package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// A path printed in a pane names a file on the machine where the pane's
// program runs. These tests run a client here attached to a session on build,
// the second daemon over the fake ssh link, and print paths of build's home.
//
// How this could pass wrongly, written down first:
//   - The two daemons share a disk in this harness. So the files live only
//     under build's home, and every path the test prints starts with ~ or is
//     absolute under that home. The client's own home has none of them, so a
//     read on the client's disk finds nothing.
//   - A preview could come from a copy. The test checks that the opened
//     cache stays empty after the previews, and that the huge file is never
//     listed as a copy.
//   - The size question could be skipped, or show a size the far file does
//     not have. The huge file is a 20 GiB sparse file, and the question must
//     name 20 GiB.
//   - A switch could hide a row but leave its action working. Each switch
//     off is checked by its action, not by the row alone.
//   - A refused host could still answer from a cache of an earlier read. The
//     refused case runs in its own daemons, with no read before it.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "a path of another
// machine"):
//   - with paneFilesPlace answering this machine for an attached session, the
//     test fails at "the far path never underlined".
//   - with the host left out of the link in placedPathURL, ctrl+click reads
//     the client's disk and the test fails at "the preview of a far text
//     file".

const (
	farPathHuge = 20 << 30
	farPathBig  = 8 << 30
)

type farPathRig struct {
	base, remote string
	farHome      string
	record       string
	env          []string
	host         *lockedBuffer
}

func newFarPathRig(t *testing.T, farPolicy, clientConfig string) *farPathRig {
	t.Helper()
	r := &farPathRig{base: t.TempDir(), remote: remoteMachine(t)}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the near daemon's %s", daemonLogTail(r.base, 80))
			t.Logf("the far daemon's %s", daemonLogTail(r.remote, 80))
		}
	})
	if farPolicy != "" {
		writeRemoteConfig(t, r.remote, farPolicy)
	}
	r.farHome = xdgDir(r.remote, "HOME")
	proj := filepath.Join(r.farHome, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"notes.md": []byte("# far notes\n\nThis file is only on build.\n"),
		"pic.png":  gradientPNG(t, 64, 32),
	} {
		if err := os.WriteFile(filepath.Join(proj, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "tool.sh"), []byte("#!/bin/sh\necho ran\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int64{"huge.bin": farPathHuge, "big.bin": farPathBig} {
		f, err := os.Create(filepath.Join(proj, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	ssh := writeFakeSSHTo(t, r.base, r.remote)
	writeOneHostConfig(t, r.base, tuiosBin)
	if clientConfig != "" {
		cfg := filepath.Join(r.base, "XDG_CONFIG_HOME", "tuios", "config.toml")
		f, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("\n" + clientConfig); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	r.record = filepath.Join(r.base, "opened.txt")
	stubs, _ := openStubs(t, r.base, r.record)
	r.env = append([]string{"TUIOS_SSH=" + ssh}, openStubEnv(stubs)...)
	if out, err := tuiosCLI(t, r.remote, "new", "far-shell", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(xdgDir(r.base, "HOME"), "proj")); err == nil {
		t.Fatalf("the client's home holds proj, so a read here would find the files")
	}
	return r
}

func (r *farPathRig) attach(t *testing.T) *tuitest.Terminal {
	t.Helper()
	r.host = &lockedBuffer{}
	env := append([]string{"TERM=xterm-256color", "COLORTERM=truecolor"}, r.env...)
	term := startIn(t, r.base, startOpts{args: []string{"attach", "--host", "build", "far-shell"}, env: env, cols: 140, rows: 40, out: r.host})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "╰──") }, bootTimeout); err != nil {
		t.Fatalf("the client never drew the far session: %v\n%s", err, term.Snapshot())
	}
	line := "clear; for p in notes.md pic.png gone.md huge.bin big.bin tool.sh; do echo \"~/proj/$p\"; done; echo PRINT''ED"
	if err := term.SendKeys(line + "\r"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("PRINTED", uiTimeout); err != nil {
		t.Fatalf("the far shell did not print the paths: %v\n%s", err, term.Snapshot())
	}
	_ = term.WaitStable(uiTimeout)
	return term
}

func farPathAt(t *testing.T, term *tuitest.Terminal, name string) (int, int) {
	t.Helper()
	col, row := mustFind(t, term, "~/proj/"+name)
	return col + 3, row
}

func waitUnderlined(t *testing.T, term *tuitest.Terminal, col, row int, what string) {
	t.Helper()
	mouseHover(t, term, col, row)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return cellUnderlined(s, col, row) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: %s: %v\n%s", what, err, term.Snapshot())
	}
}

func farPathMenu(t *testing.T, term *tuitest.Terminal, name, row string) {
	t.Helper()
	col, r := farPathAt(t, term, name)
	mouseClick(t, term, col, r, tuitest.MouseRight, 0)
	waitText(t, term, "the path menu on "+name, "Copy path", row)
	c, rr := mustFind(t, term, row)
	mouseClick(t, term, c+1, rr, tuitest.MouseLeft, 0)
}

func closeQuickLook(t *testing.T, term *tuitest.Terminal, text string) {
	t.Helper()
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), text) }, uiTimeout); err != nil {
		t.Fatalf("esc did not close the preview: %v\n%s", err, term.Snapshot())
	}
}

type farPathCopy struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

func transferRows(t *testing.T, r *farPathRig) []farPathCopy {
	t.Helper()
	out, err := tuiosCLIEnv(t, r.base, r.env, "transfers", "--json")
	if err != nil {
		t.Fatalf("tuios transfers --json: %v\n%s", err, out)
	}
	var list struct {
		Transfers []farPathCopy `json:"transfers"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("tuios transfers --json: %v\n%s", err, out)
	}
	return list.Transfers
}

// TestFarPathsOpenWhereThePaneRuns is the case the feature is for: a client
// on one machine shows a session on another, a program there prints a path,
// and a click on it opens that machine's file. The frames far-path-hover,
// far-path-preview, far-path-image, far-path-size, far-path-menu and
// far-path-copy-ask are the artifacts.
func TestFarPathsOpenWhereThePaneRuns(t *testing.T) {
	r := newFarPathRig(t, "", "")
	term := r.attach(t)
	art := artifactDir(t)

	col, row := farPathAt(t, term, "notes.md")
	waitUnderlined(t, term, col, row, "the far path never underlined")
	waitText(t, term, "the label of the far path", "build:~/proj/notes.md")
	saveCockpitFrames(t, term, "far-path-hover")

	gcol, grow := farPathAt(t, term, "gone.md")
	mouseHover(t, term, gcol, grow)
	stayTrue(t, "the path that is not on build is not underlined", time.Second, func() (bool, string) {
		return !cellUnderlined(term.Screen(), gcol, grow), term.Snapshot()
	})

	mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
	waitText(t, term, "the preview of a far text file", "far notes", "This file is only on build.", "on build")
	saveCockpitFrames(t, term, "far-path-preview")
	closeQuickLook(t, term, "This file is only on build.")

	pcol, prow := farPathAt(t, term, "pic.png")
	mouseClick(t, term, pcol, prow, tuitest.MouseLeft, tuitest.ModCtrl)
	waitText(t, term, "the preview of a far picture", "pic.png", "on build", "64")
	if err := term.WaitFor(func(tuitest.Screen) bool {
		return len(hostPictures(t, []byte(r.host.String()))) > 0
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the preview of the far picture sent no picture to the host: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "far-path-image", hostPictures(t, []byte(r.host.String()))...)
	closeQuickLook(t, term, "on build")

	mouseClick(t, term, gcol, grow, tuitest.MouseLeft, tuitest.ModCtrl)
	waitText(t, term, "the note of a path that is not there", "gone.md is not on build. Check the path.")

	hcol, hrow := farPathAt(t, term, "huge.bin")
	mouseClick(t, term, hcol, hrow, tuitest.MouseLeft, tuitest.ModCtrl)
	waitText(t, term, "the size question of a huge far file", "huge.bin on build is 20 GiB.")
	saveCockpitFrames(t, term, "far-path-size")
	if _, err := os.Stat(farCopyRoot(r.base)); err == nil {
		t.Fatalf("ASSERTION: a preview put a copy in the cache %s", farCopyRoot(r.base))
	}
	for _, row := range transferRows(t, r) {
		if row.Name == "huge.bin" {
			t.Fatalf("ASSERTION: a ctrl+click on a huge far file started a copy: %+v", row)
		}
	}

	farPathMenu(t, term, "notes.md", "Open a read-only copy here")
	takeOffer(t, term, "Open a read-only copy of notes.md with the system app?")
	notes := filepath.Join(r.farHome, "proj", "notes.md")
	notesCopy := waitFarCopy(t, r.base, notes, "notes.md")
	want := []string{systemOpener + " " + notesCopy}
	waitOpenRecord(t, term, r.record, want, "the system app on a far file")
	sameCopyBytes(t, notesCopy, notes, "the copy the system app opened")
	if info, err := os.Stat(farCopyRoot(r.base)); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("ASSERTION: the cache of far copies is not private: %v %v", info.Mode(), err)
	}

	farPathMenu(t, term, "tool.sh", "Open a read-only copy here")
	waitText(t, term, "the refusal of a far script", "tool.sh can run as a program.")
	waitOpenRecord(t, term, r.record, want, "the system app on a far script")

	col, row = farPathAt(t, term, "huge.bin")
	mouseClick(t, term, col, row, tuitest.MouseRight, 0)
	waitText(t, term, "the far rows of the path menu", "Copy to this machine...", "Copy host:path", "Show in Files")
	saveCockpitFrames(t, term, "far-path-menu")
	c, rr := mustFind(t, term, "Copy to this machine...")
	mouseClick(t, term, c+1, rr, tuitest.MouseLeft, 0)
	waitText(t, term, "the copy question with the size", "huge.bin (20 GiB)", "The file is large.")
	saveCockpitFrames(t, term, "far-path-copy-ask")
	saveArtifact(t, term, art, "far-path-copy-ask")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	downloads := filepath.Join(xdgDir(r.base, "HOME"), "Downloads", "tuios")
	stayTrue(t, "esc on the copy question copies nothing", time.Second, func() (bool, string) {
		_, err := os.Stat(filepath.Join(downloads, "huge.bin"))
		return err != nil, term.Snapshot()
	})

	farPathMenu(t, term, "notes.md", "Copy to this machine...")
	waitText(t, term, "the copy question", "Send notes.md", "receive folder")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "ASSERTION: Copy to this machine copies the far file into Downloads", uiTimeout, func() (bool, string) {
		got, err := os.ReadFile(filepath.Join(downloads, "notes.md"))
		return err == nil && strings.Contains(string(got), "only on build"), term.Snapshot()
	})

	farPathMenu(t, term, "big.bin", "Copy to this machine...")
	waitText(t, term, "the copy question of the big file", "big.bin (8 GiB)")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	var id string
	waitUntil(t, "the copy of big.bin is listed", uiTimeout, func() (bool, string) {
		for _, row := range transferRows(t, r) {
			if row.Name == "big.bin" {
				id = row.ID
				return true, ""
			}
		}
		return false, term.Snapshot()
	})
	if out, err := tuiosCLIEnv(t, r.base, r.env, "transfers", "cancel", id); err != nil {
		t.Fatalf("tuios transfers cancel: %v\n%s", err, out)
	}
	waitUntil(t, "ASSERTION: a cancelled copy leaves no file and no part", uiTimeout, func() (bool, string) {
		entries, _ := os.ReadDir(downloads)
		for _, e := range entries {
			if strings.Contains(e.Name(), "big.bin") {
				return false, "still there: " + e.Name()
			}
		}
		return true, ""
	})
	alive(t, term, "after the far path clicks")
}

// TestFarPathSwitchesTurnEachUseOff turns each switch of [files.remote] off,
// one client at a time, and checks the action it names does nothing more
// than say so.
func TestFarPathSwitchesTurnEachUseOff(t *testing.T) {
	cases := []struct {
		name, config string
		check        func(t *testing.T, r *farPathRig, term *tuitest.Terminal)
	}{
		{"master", "[files.remote]\nenabled = false\n", farPathNoLink},
		{"deny", "[files.remote]\ndeny_hosts = [\"bui*\"]\n", farPathNoLink},
		{"preview", "[files.remote]\npreview = false\n", func(t *testing.T, r *farPathRig, term *tuitest.Terminal) {
			col, row := farPathAt(t, term, "notes.md")
			mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
			waitText(t, term, "the note of the preview switch", "The preview of files on other machines is off.")
			farPathNoPreview(t, term)
		}},
		{"open_system", "[files.remote]\nopen_system = false\n", func(t *testing.T, r *farPathRig, term *tuitest.Terminal) {
			col, row := farPathAt(t, term, "notes.md")
			mouseClick(t, term, col, row, tuitest.MouseRight, 0)
			waitText(t, term, "the path menu", "Copy path", "Open a read-only copy here")
			c, rr := mustFind(t, term, "Open a read-only copy here")
			mouseClick(t, term, c+1, rr, tuitest.MouseLeft, 0)
			stayTrue(t, "ASSERTION: the system app opened a far file with the switch off", time.Second, func() (bool, string) {
				_, err := os.Stat(farCopyRoot(r.base))
				return len(openRecord(r.record)) == 0 && err != nil, term.Snapshot()
			})
		}},
		{"copy_here", "[files.remote]\ncopy_here = false\n", func(t *testing.T, r *farPathRig, term *tuitest.Terminal) {
			col, row := farPathAt(t, term, "notes.md")
			mouseClick(t, term, col, row, tuitest.MouseRight, 0)
			waitText(t, term, "the path menu", "Copy path", "Copy to this machine...")
			c, rr := mustFind(t, term, "Copy to this machine...")
			mouseClick(t, term, c+1, rr, tuitest.MouseLeft, 0)
			stayTrue(t, "ASSERTION: the copy question opened with the switch off", time.Second, func() (bool, string) {
				return !strings.Contains(term.Screen().Text(), "receive folder"), term.Snapshot()
			})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newFarPathRig(t, "", c.config)
			term := r.attach(t)
			c.check(t, r, term)
			saveCockpitFrames(t, term, "far-path-off-"+c.name)
			alive(t, term, "with "+c.name+" off")
		})
	}
}

func farPathNoLink(t *testing.T, _ *farPathRig, term *tuitest.Terminal) {
	t.Helper()
	col, row := farPathAt(t, term, "notes.md")
	mouseHover(t, term, col, row)
	stayTrue(t, "ASSERTION: the far path is underlined with the switch off", time.Second, func() (bool, string) {
		return !cellUnderlined(term.Screen(), col, row), term.Snapshot()
	})
	mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
	farPathNoPreview(t, term)
}

func farPathNoPreview(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	stayTrue(t, "ASSERTION: the far file opened with the switch off", time.Second, func() (bool, string) {
		return !strings.Contains(term.Screen().Text(), "This file is only on build."), term.Snapshot()
	})
}

// TestFarPathOfARefusedHostIsNotRead runs build with a link policy that does
// not grant files. The list grant still lets the path underline, but the
// preview says build refused the read, and no byte of the file shows.
func TestFarPathOfARefusedHostIsNotRead(t *testing.T) {
	r := newFarPathRig(t, "[hosts.\"*\"]\nallow = [\"list\", \"mail\", \"open\", \"write\"]\n", "")
	term := r.attach(t)
	col, row := farPathAt(t, term, "notes.md")
	mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
	waitText(t, term, "the refusal in the preview", "refused")
	farPathNoPreview(t, term)
	closeQuickLook(t, term, "refused")
	farPathMenu(t, term, "notes.md", "Open a read-only copy here")
	takeOffer(t, term, "Open a read-only copy of notes.md with the system app?")
	stayTrue(t, "ASSERTION: a host that refuses files gave a copy to open", 2*time.Second, func() (bool, string) {
		return len(openRecord(r.record)) == 0, term.Snapshot()
	})
	saveCockpitFrames(t, term, "far-path-refused")
	alive(t, term, "after a refused read")
}
