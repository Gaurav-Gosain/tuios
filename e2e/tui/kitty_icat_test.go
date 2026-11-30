package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// kitten icat draws nothing inside tuios, reported while recording.
//
// Two bugs, one cause. kitten icat is written in Go and encodes its payloads
// with base64.RawStdEncoding, so nothing it sends is padded, and tuios decoded
// with StdEncoding, which requires padding:
//
//   - In its default mode for a PNG, icat sends the file's path (t=f). A path
//     whose length is not a multiple of three decoded to nothing, and the
//     command was dropped. icat exits 0 and nothing is drawn.
//   - In stream mode (t=d, m=1 chunks) the unpadded final chunk failed to
//     decode and was passed on as raw base64 text inside the image bytes, so
//     the host was handed a corrupt PNG.
//
// Both tests run in the standalone TUI and against a daemon, whose kitty query
// answers are its own and not the standalone passthrough's.

// icatImage is the PNG these tests draw, with dimensions nothing else in tuios
// transmits so its commands can be told apart on the wire.
const (
	icatImageW = 37
	icatImageH = 23
)

// writeIcatPNG writes the test PNG under dir at a path whose length is not a
// multiple of three, so its unpadded base64 needs the padding it lacks.
func writeIcatPNG(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, icatImageW, icatImageH))
	for y := range icatImageH {
		for x := range icatImageW {
			img.Set(x, y, color.RGBA{uint8(x * 7), uint8(y * 11), 99, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	name := "icat.png"
	for len(filepath.Join(dir, name))%3 == 0 {
		name = "x" + name
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, buf.Bytes()
}

// startGraphicsPane boots tuios against a host that answers like kitty, opens
// one pane and leaves it in terminal mode at a shell prompt.
func startGraphicsPane(t *testing.T, daemon bool) (*tuitest.Terminal, *kittyHost) {
	t.Helper()
	host := newKittyHost()
	term, base := start(t, startOpts{
		cols: 120, rows: 40,
		env:           []string{"TUIOS_SIXEL_GRAPHICS=0"},
		out:           host,
		daemonDefault: daemon,
	})
	if daemon {
		killDaemon(t, base)
	}
	host.answerProbe(t, term)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo RE\"\"ADY", "READY", shellTimeout)
	return term, host
}

// runToExit types a command and waits for the exit status it prints. The
// marker is split in the typed text so the echo of the command cannot match.
func runToExit(t *testing.T, term *tuitest.Terminal, cmd string) {
	t.Helper()
	typeLine(t, term, cmd+`; echo "DONE""-RC=$?"`)
	if err := term.WaitForText("DONE-RC=0", shellTimeout); err != nil {
		t.Fatalf("%s did not finish cleanly: %v\n%s", cmd, err, term.Snapshot())
	}
}

// hostTransmits returns what the host was told about the test image after the
// "icat" mark: the path of each file transmission, and the decoded bytes of
// each direct one, chunks joined.
func hostTransmits(t *testing.T, stream []byte) (paths []string, direct [][]byte) {
	t.Helper()
	if i := bytes.Index(stream, []byte(phaseMark+"icat")); i >= 0 {
		stream = stream[i:]
	}
	var run []byte
	inRun := false
	for _, m := range graphicsRE.FindAllSubmatch(stream, -1) {
		params, payload := string(m[1]), m[2]
		first := strings.Contains(params, fmt.Sprintf("s=%d,v=%d", icatImageW, icatImageH))
		switch {
		case first && strings.Contains(params, "t=f"):
			dec, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(string(payload), "="))
			if err != nil {
				t.Fatalf("host was handed a path it cannot decode: %q", payload)
			}
			paths = append(paths, string(dec))
			continue
		case first:
			inRun, run = true, nil
		case !inRun || strings.Contains(params, "a="):
			continue
		}
		run = append(run, payload...)
		if !strings.Contains(params, "m=1") {
			dec, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(string(run), "="))
			if err != nil {
				t.Fatalf("host was handed image data it cannot decode: %v", err)
			}
			direct = append(direct, dec)
			inRun = false
		}
	}
	return paths, direct
}

// TestIcatStyleStreamReachesHost is the fixture half, which needs nothing but
// a shell: printf writes an image the way kitten icat streams one, a first
// m=1 chunk and an unpadded final chunk, and the host must receive the bytes.
func TestIcatStyleStreamReachesHost(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			term, host := startGraphicsPane(t, daemon)
			_, img := writeIcatPNG(t, t.TempDir())
			enc := base64.RawStdEncoding.EncodeToString(img)
			if len(enc)%4 == 0 {
				t.Fatal("the image needs padding, or this tests nothing")
			}
			cut := len(enc) / 2 / 4 * 4
			first := fmt.Sprintf(`\033_Ga=T,q=2,f=100,s=%d,v=%d,m=1;%s\033\\`, icatImageW, icatImageH, enc[:cut])
			last := fmt.Sprintf(`\033_Ga=T,q=2;%s\033\\`, enc[cut:])
			host.mark("icat")
			runToExit(t, term, "printf '"+first+last+"'")
			pause(t, "the state must stay as it is", time.Second)

			_, direct := hostTransmits(t, host.bytes())
			if len(direct) != 1 {
				t.Fatalf("host received %d transmissions of the image, want 1", len(direct))
			}
			if !bytes.Equal(direct[0], img) {
				t.Fatalf("host received %d bytes, want the %d-byte PNG the guest sent", len(direct[0]), len(img))
			}
		})
	}
}

// TestKittenIcatDrawsInAPane runs the real kitten icat, when it is installed,
// in its default file mode and in stream mode.
//
// It also asks icat which medium it would pick. tuios offers shared memory on
// Linux, where an object is a file, and on macOS, where it opens one by name.
// Anywhere else it cannot read one, so it must not offer it: a host that does
// not read files on this machine would draw nothing (#1236). With the medium
// offered, icat sends an object and the host is handed its name.
func TestKittenIcatDrawsInAPane(t *testing.T) {
	kitten, err := exec.LookPath("kitten")
	if err != nil {
		kitten = "/Applications/kitty.app/Contents/MacOS/kitten"
		if _, statErr := os.Stat(kitten); statErr != nil {
			t.Skip("kitten is not installed")
		}
	}
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			term, host := startGraphicsPane(t, daemon)
			path, img := writeIcatPNG(t, t.TempDir())
			host.mark("icat")

			// Default mode. The host answered that it reads files, so icat
			// sends the path and tuios hands it to the host.
			runToExit(t, term, kitten+" icat --stdin=no "+path)
			// Stream mode. The bytes go through tuios.
			runToExit(t, term, kitten+" icat --stdin=no --transfer-mode=stream "+path)
			pause(t, "the state must stay as it is", time.Second)

			paths, direct := hostTransmits(t, host.bytes())
			// tuios follows symlinks before it hands a path on, and /tmp is one
			// on macOS.
			wantPath, err := filepath.EvalSymlinks(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) != 1 || paths[0] != wantPath {
				t.Errorf("file mode: host was handed paths %q, want [%q]", paths, wantPath)
			}
			if len(direct) != 1 || !bytes.Equal(direct[0], img) {
				lens := make([]int, len(direct))
				for i, d := range direct {
					lens[i] = len(d)
				}
				t.Errorf("stream mode: host received transmissions of %v bytes, want one of the %d-byte PNG", lens, len(img))
			}

			// Asked last, with a marker of its own, so it cannot change what
			// the checks above read.
			runTagged(t, term, "medium", kitten+" icat --detect-support 2>&1 | tr a-z A-Z | sed 's/^/MEDIUM-/'")
			_, statErr := os.Stat("/dev/shm")
			reachable := statErr == nil || runtime.GOOS == "darwin"
			offered := strings.Contains(term.Snapshot(), "MEDIUM-MEMORY")
			if offered != reachable {
				t.Errorf("tuios can read shared memory here: %v. It offered it: %v.\n%s", reachable, offered, term.Snapshot())
			}
			if reachable {
				runToExit(t, term, kitten+" icat --stdin=no --transfer-mode=memory "+path)
				pause(t, "the state must stay as it is", time.Second)
				names := forwardedShmNames(host.bytes())
				if len(names) != 1 {
					t.Errorf("memory mode: host was handed shared memory names %v, want one", names)
				}
				t.Cleanup(func() {
					for name := range names {
						_ = removeShmObject(name)
					}
				})
			}
		})
	}
}

// TestKittyImageRowsSurviveAReattach: the line printed after a kitty image
// stays on its row when a client attaches again and when the client resizes.
//
// The client moved the cursor to column 0 under the image, and the daemon's
// emulator moved it as kitty does, to the image's last row after its last
// column. A reattach takes the daemon's grid, so the text under every image
// came up one row. Both now take kitty's rule (vt.Emulator.ReserveKittyImageSpace
// and ReserveKittyPlacement). kitten icat is the real program, a printf with
// c= and r= the fixture when it is not installed.
func TestKittyImageRowsSurviveAReattach(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "krows", "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	attach := func() *tuitest.Terminal {
		host := newKittyHost()
		term := attachIn(t, base, "krows", startOpts{
			cols: 120, rows: 40,
			env: []string{"TUIOS_SIXEL_GRAPHICS=0"},
			out: host,
		})
		host.answerProbe(t, term)
		if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) >= 1 }, bootTimeout); err != nil {
			t.Fatalf("the pane never showed: %v\n%s", err, term.Snapshot())
		}
		return term
	}
	// rows is the row of the line before the image and of the line after it.
	rows := func(term *tuitest.Terminal) (int, int) {
		_ = term.WaitStable(uiTimeout)
		s := term.Screen()
		return findRow(s, "BEFORE-IMG"), findRow(s, "AFTER-IMG")
	}
	first := attach()
	enterTerminalMode(t, first)
	path, img := writeIcatPNG(t, t.TempDir())
	draw := fmt.Sprintf(`printf '\033_Ga=T,q=2,f=100,c=8,r=4;%s\033\\'`, base64.StdEncoding.EncodeToString(img))
	if kitten, err := exec.LookPath("kitten"); err == nil {
		draw = kitten + " icat --stdin=no --transfer-mode=stream " + path
	}
	runInShell(t, first, `printf 'BEF%s\n' ORE-IMG; `+draw+`; printf 'AFT%s\n' ER-IMG`, "AFTER-IMG", shellTimeout)
	pause(t, "the state must stay as it is", time.Second)
	before, after := rows(first)
	if before < 0 || after <= before+1 {
		t.Fatalf("the image took no rows (before %d, after %d), so this tests nothing\n%s", before, after, first.Snapshot())
	}

	if err := first.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
		t.Fatalf("to window mode: %v", err)
	}
	time.Sleep(insertGuard)
	if err := first.SendKeys(tuitest.Ctrl('b'), "d"); err != nil {
		t.Fatalf("detach: %v", err)
	}
	waitExit(t, first, "after leader d")

	second := attach()
	pause(t, "the state must stay as it is", time.Second)
	if b, a := rows(second); b != before || a != after {
		t.Fatalf("after the reattach the lines are on rows %d and %d, want %d and %d\n%s", b, a, before, after, second.Snapshot())
	}
	if err := second.Resize(100, 34); err != nil {
		t.Fatalf("resize: %v", err)
	}
	pause(t, "the state must stay as it is", 2*time.Second)
	if b, a := rows(second); a-b != after-before {
		t.Fatalf("after the resize the lines are %d rows apart, want %d\n%s", a-b, after-before, second.Snapshot())
	}
}
