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
	for _, how := range []string{"session", "workspace", "reattach"} {
		t.Run(how, func(t *testing.T) {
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
			host.mark("shown")
			runToExit(t, term, "clear; cat "+seq+"; echo; echo AFT''ER")
			time.Sleep(time.Second)
			if len(switchPlacements(sinceMark(host.bytes(), "shown"))) == 0 {
				t.Fatalf("the host never placed the image\n%s", graphicsReport(host.bytes()))
			}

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
			time.Sleep(time.Second)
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
			time.Sleep(2 * time.Second)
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
			if how == "reattach" && !bytes.Contains(back, []byte("f=100")) {
				t.Fatalf("ASSERTION: the new client placed an image it never sent to its host\n%s", report)
			}
			// The pane is where it was, so the image is too.
			if got := lastPlacedAt(back); shownAt == "" || got != shownAt {
				t.Fatalf("ASSERTION: the image came back at host cell %q, it was first at %q\n%s", got, shownAt, report)
			}
		})
	}
}
