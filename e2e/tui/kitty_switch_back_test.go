package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A kitty image is gone after a session switch, reported on #2616: the text of
// the pane comes back, and the picture does not. A switch rebuilds every pane
// from the daemon's snapshot, which holds cells and no graphics, and the
// placements of the panes it closed were dropped by the next refresh.
//
// The same holds for a client that detaches and attaches again: the new client
// starts with no image at all. A workspace switch hides the image and shows it
// again, which is what the other two must match.
//
// Each case shows an image in a pane, leaves the pane and comes back, and
// requires the host to place the image again, inside the pane, and to take it
// down while the pane is away.

// switchBackPlaceRE matches a graphics command that puts an image on the host
// screen.
var switchBackPlaceRE = regexp.MustCompile(`(?:^|,)a=[pT](?:,|$)`)

// writeSwitchImage writes a file that, printed with cat, sends the icat test
// PNG as one a=T command at the cursor.
func writeSwitchImage(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	_, img := writeIcatPNG(t, dir)
	seq := fmt.Sprintf("\x1b_Ga=T,f=100,q=2,i=7;%s\x1b\\", base64.StdEncoding.EncodeToString(img))
	path := filepath.Join(dir, "img.seq")
	if err := os.WriteFile(path, []byte(seq), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeSwitchShmImage writes the icat test PNG to a shared memory object and
// a file that, printed with cat, uploads it from there at the cursor, the
// way yazi sends a preview on a local host. It returns the file, or "" where
// shared memory is not a file.
func writeSwitchShmImage(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat("/dev/shm"); err != nil {
		return ""
	}
	dir := t.TempDir()
	_, img := writeIcatPNG(t, dir)
	name := fmt.Sprintf("tty-graphics-protocol-e2e-%d", time.Now().UnixNano())
	if err := os.WriteFile("/dev/shm/"+name, img, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove("/dev/shm/" + name) })
	seq := fmt.Sprintf("\x1b_Ga=T,f=100,t=s,q=2,i=8,S=%d;%s\x1b\\", len(img), base64.StdEncoding.EncodeToString([]byte(name)))
	path := filepath.Join(dir, "shm.seq")
	if err := os.WriteFile(path, []byte(seq), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// placements lists the graphics commands in stream that place an image.
func switchPlacements(stream []byte) []string {
	var out []string
	for _, m := range graphicsRE.FindAllSubmatch(stream, -1) {
		if switchBackPlaceRE.Match(m[1]) {
			out = append(out, string(m[1]))
		}
	}
	return out
}

// switchPlacedAtRE matches a cursor move, then a save, then the graphics command
// that follows it.
var switchPlacedAtRE = regexp.MustCompile(`\x1b\[(\d+);(\d+)H(?:\x1b7)?\x1b_G([^;\x1b]*)`)

// lastPlacedAt is the host cell, row;col, of the last placement in stream, or
// "" when there is none.
func lastPlacedAt(stream []byte) string {
	at := ""
	for _, m := range switchPlacedAtRE.FindAllSubmatch(stream, -1) {
		if switchBackPlaceRE.Match(m[3]) {
			at = string(m[1]) + ";" + string(m[2])
		}
	}
	return at
}

// sinceMark is the part of stream after the last mark name.
func sinceMark(stream []byte, name string) []byte {
	if i := bytes.LastIndex(stream, []byte(phaseMark+name)); i >= 0 {
		return stream[i:]
	}
	// A host made after the mark sees only what came after it.
	return stream
}

// graphicsReport lists every graphics command in stream, without payloads.
func graphicsReport(stream []byte) string {
	var b strings.Builder
	for _, m := range graphicsRE.FindAllSubmatch(stream, -1) {
		fmt.Fprintf(&b, "%s (%d payload bytes)\n", m[1], len(m[2]))
	}
	return b.String()
}

func TestKittyImageComesBackAfterLeavingThePane(t *testing.T) {
	for _, how := range []string{"session", "workspace", "reattach", "shm"} {
		t.Run(how, func(t *testing.T) {
			// shm is a session switch with the image uploaded from shared
			// memory, which the host deletes once it has read it.
			shm := how == "shm"
			if shm {
				how = "session"
			}
			base := t.TempDir()
			killDaemon(t, base)
			for _, name := range []string{"main", "other"} {
				if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
					t.Fatalf("create %s: %v: %s", name, err, out)
				}
			}
			opts := startOpts{cols: 120, rows: 40, env: []string{"TUIOS_SIXEL_GRAPHICS=0"}}
			host := newKittyHost()
			opts.out = host
			term := attachIn(t, base, "main", opts)
			host.answerProbe(t, term)
			clientShows(t, base, "main")

			enterTerminalMode(t, term)
			seq := writeSwitchImage(t)
			if shm {
				if seq = writeSwitchShmImage(t); seq == "" {
					t.Skip("shared memory is not a file here")
				}
			}
			host.mark("shown")
			runToExit(t, term, "clear; cat "+seq+"; echo; echo AFT''ER")
			waitUntil(t, "the host places the image", uiTimeout, func() (bool, string) {
				shown := sinceMark(host.bytes(), "shown")
				return len(switchPlacements(shown)) > 0, graphicsReport(shown)
			})

			shownAt := lastPlacedAt(sinceMark(host.bytes(), "shown"))
			report := &strings.Builder{}
			fmt.Fprintf(report, "shown:\n%s\n", graphicsReport(sinceMark(host.bytes(), "shown")))
			host.mark("away")
			switch how {
			case "session":
				if out, err := tuiosCLI(t, base, "switch-session", "-s", "main", "other"); err != nil {
					t.Fatalf("switch to other: %v: %s", err, out)
				}
				clientShows(t, base, "other")
			case "workspace":
				switchWorkspace(t, term, "2", 0)
			case "reattach":
				if err := term.Close(); err != nil {
					t.Logf("close the client: %v", err)
				}
				waitNoClientOn(t, base, "main")
			}
			if how != "reattach" {
				waitUntil(t, "the host takes the image down while its pane is away", uiTimeout, func() (bool, string) {
					away := sinceMark(host.bytes(), "away")
					return bytes.Contains(away, []byte("a=d")), graphicsReport(away)
				})
			}
			away := sinceMark(host.bytes(), "away")
			fmt.Fprintf(report, "away:\n%s\n", graphicsReport(away))
			if how != "reattach" && !bytes.Contains(away, []byte("a=d")) {
				t.Errorf("the image stayed on the host while its pane was away")
			}

			host.mark("back")
			switch how {
			case "session":
				if out, err := tuiosCLI(t, base, "switch-session", "-s", "other", "main"); err != nil {
					t.Fatalf("switch back to main: %v: %s", err, out)
				}
				clientShows(t, base, "main")
			case "workspace":
				switchWorkspace(t, term, "1", 1)
			case "reattach":
				host = newKittyHost()
				opts.out = host
				term = attachIn(t, base, "main", opts)
				host.answerProbe(t, term)
				clientShows(t, base, "main")
			}
			if err := term.WaitForText("AFTER", uiTimeout); err != nil {
				t.Fatalf("the pane's text did not come back: %v\n%s", err, term.Snapshot())
			}
			waitUntil(t, "the host places the image again, where it was, after the "+how, uiTimeout, func() (bool, string) {
				back := sinceMark(host.bytes(), "back")
				return lastPlacedAt(back) == shownAt, report.String() + "back:\n" + graphicsReport(back)
			})
			back := sinceMark(host.bytes(), "back")
			fmt.Fprintf(report, "back:\n%s\n", graphicsReport(back))
			saveFrame(t, term, "kitty-back-"+how)
			if err := os.WriteFile(filepath.Join(artifactDir(t), "kitty-back-"+how+".txt"), []byte(report.String()), 0o644); err != nil {
				t.Logf("save the report: %v", err)
			}

			placed := switchPlacements(back)
			if len(placed) == 0 {
				t.Fatalf("ASSERTION: the host was not told to place the image again after the %s\n%s", how, report)
			}
			if (how == "reattach" || shm) && !bytes.Contains(back, []byte("f=100")) {
				t.Fatalf("ASSERTION: the new client placed an image it never sent to its host\n%s", report)
			}
			// The pane is where it was, so the image is too.
			if got := lastPlacedAt(back); shownAt == "" || got != shownAt {
				t.Fatalf("ASSERTION: the image came back at host cell %q, it was first at %q\n%s", got, shownAt, report)
			}
		})
	}
}

// TestKittyImageRemovedStaysGone: what removed an image also removes it from
// what the daemon keeps for a client that comes back. An image cleared,
// reset, deleted or left on the alternate screen is not placed again after a
// session switch, and an image uploaded twice under one id comes back once.
// The daemon keeps only the images still on the screen or in the
// scrollback, so a program that flips through images does not fill it with
// stale ones.
func TestKittyImageRemovedStaysGone(t *testing.T) {
	cases := []struct {
		name, cmd string
		uploads   int // uploads of the image the host gets after the switch back
	}{
		{"clear", "clear", 0},
		{"reset", `printf '\033c'`, 0},
		{"delete-all", `printf '\033_Ga=d,d=A,q=2\033\\'`, 0},
		{"delete-id", `printf '\033_Ga=d,d=I,i=7,q=2\033\\'`, 0},
		{"alt-screen", "", 0},
		{"uploaded-again", "", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			for _, name := range []string{"main", "other"} {
				if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
					t.Fatalf("create %s: %v: %s", name, err, out)
				}
			}
			host := newKittyHost()
			term := attachIn(t, base, "main", startOpts{cols: 120, rows: 40, env: []string{"TUIOS_SIXEL_GRAPHICS=0"}, out: host})
			host.answerProbe(t, term)
			clientShows(t, base, "main")
			enterTerminalMode(t, term)
			seq := writeSwitchImage(t)
			switch c.name {
			case "alt-screen":
				runToExit(t, term, `printf '\033[?1049h'; cat `+seq+`; sleep 1; printf '\033[?1049l'`)
			case "uploaded-again":
				runToExit(t, term, "clear; cat "+seq+"; cat "+seq+"; echo")
			default:
				runToExit(t, term, "clear; cat "+seq+"; echo")
				waitUntil(t, "the host places the image", uiTimeout, func() (bool, string) {
					return len(switchPlacements(host.bytes())) > 0, graphicsReport(host.bytes())
				})
				runToExit(t, term, c.cmd)
			}
			runToExit(t, term, "echo AFT''ER")
			pause(t, "the daemon's emulator reads the pane's output on its own goroutine, and the log must have taken the last command before the switch", time.Second)

			if out, err := tuiosCLI(t, base, "switch-session", "-s", "main", "other"); err != nil {
				t.Fatalf("switch to other: %v: %s", err, out)
			}
			clientShows(t, base, "other")
			host.mark("back")
			if out, err := tuiosCLI(t, base, "switch-session", "-s", "other", "main"); err != nil {
				t.Fatalf("switch back to main: %v: %s", err, out)
			}
			clientShows(t, base, "main")
			if err := term.WaitForText("AFTER", uiTimeout); err != nil {
				t.Fatalf("the pane's text did not come back: %v\n%s", err, term.Snapshot())
			}
			pause(t, "nothing may be placed after the switch back, and only time shows that the replay sent nothing", 2*time.Second)
			back := sinceMark(host.bytes(), "back")
			report := graphicsReport(back)
			if err := os.WriteFile(filepath.Join(artifactDir(t), "kitty-removed-"+c.name+".txt"), []byte(report), 0o644); err != nil {
				t.Logf("save the report: %v", err)
			}
			uploads := 0
			for _, m := range graphicsRE.FindAllSubmatch(back, -1) {
				if bytes.Contains(m[1], []byte("f=100")) {
					uploads++
				}
			}
			if uploads != c.uploads {
				t.Fatalf("ASSERTION: the host got %d uploads of the image after the switch back, want %d\n%s", uploads, c.uploads, report)
			}
			if placed := switchPlacements(back); c.uploads == 0 && len(placed) > 0 {
				t.Fatalf("ASSERTION: an image that was removed was placed again: %q\n%s", placed, report)
			}
		})
	}
}
