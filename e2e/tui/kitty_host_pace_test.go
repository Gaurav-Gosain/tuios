package tuie2e

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// A game in a pane that draws with kitty graphics, as doom-term and
// terminal-doom do, against a host terminal that shows pictures more slowly
// than the game makes them. Three things have to hold, and each test here
// fails on the build before the fix:
//
//   - The game runs at the rate the host takes its frames. The client used to
//     read the pane as fast as the game wrote, and handed the host every frame
//     the game made: terminal-doom made four times as many as kitty showed.
//   - The host never shows a part-drawn frame. kitty applies a frame edit of
//     the picture on screen at once, inside a synchronized update too, and a
//     frame sent as several edits was shown with some of them applied.
//   - A host that answers the startup probe late still gets pictures. The
//     probe gave up after 300 ms, and a loaded kitty that answered after that
//     had every picture drawn as cells for the whole session.
//
// The host is modelled here: modelHost reads the client's output the way kitty
// applies it, and counts what it shows. How these could pass wrongly, written
// down first:
//   - The model could see no frames at all. Every test asks for a floor of
//     frames shown.
//   - A torn frame could go unseen because the model only looks at the end of
//     each write. It looks after every graphics command that changes the
//     picture on screen, as kitty may draw at any point.
//   - The guest could be slow for reasons of its own, which would read as
//     paced. The unpaced run is the negative control: on the build before the
//     fix the guest writes far more frames than the host shows.

// kittyStreamW and kittyStreamH are the guest's frame size in pixels. A frame
// is 72 KB of RGB, 96 KB as base64.
const kittyStreamW, kittyStreamH = 200, 120

// modelHost is a kitty terminal reduced to what these tests read: the images
// it holds, their frames, the frame each shows, and what reached the screen.
// rate, when set, is how many bytes a second it reads, which makes it the slow
// host: a Write that takes longer holds the client's writes back the way a
// terminal that reads slowly does.
type modelHost struct {
	rate float64
	// rw and rh are the guest's solid region, which must be one colour
	// whenever the host shows the picture.
	rw, rh int
	probe  chan struct{}

	mu      sync.Mutex
	carry   []byte
	inSync  bool
	images  map[uint32]*modelImage
	loading *modelLoad
	// shown counts the pictures presented: one at each end of a
	// synchronized update, or each write outside one, whose region differs
	// from the last presented. torn counts the times the picture on screen
	// had more than one colour in the region.
	shown, torn int
	last        [3]byte
	samples     []string
	transmits   int
	// edits counts the frame edits (a=f) the host applied.
	edits int
}

type modelImage struct {
	w, h   int
	frames [][]byte
	cur    int // index into frames
}

type modelLoad struct {
	keys map[string]string
	data []byte
}

func newModelHost(rate float64, rw, rh int) *modelHost {
	return &modelHost{rate: rate, rw: rw, rh: rh, probe: make(chan struct{}, 1), images: map[uint32]*modelImage{}}
}

func (h *modelHost) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(da1Query)) {
		select {
		case h.probe <- struct{}{}:
		default:
		}
	}
	if h.rate > 0 {
		modelLinkDelay(time.Duration(float64(len(p)) / h.rate * float64(time.Second)))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	data := append(h.carry, p...)
	h.carry = nil
	i := 0
	for i < len(data) {
		esc := bytes.IndexByte(data[i:], 0x1b)
		if esc < 0 {
			break
		}
		i += esc
		rest := data[i:]
		switch {
		case bytes.HasPrefix(rest, []byte("\x1b[?2026h")):
			h.inSync = true
			i += 8
		case bytes.HasPrefix(rest, []byte("\x1b[?2026l")):
			h.inSync = false
			h.present()
			i += 8
		case bytes.HasPrefix(rest, []byte("\x1b_G")):
			end := bytes.Index(rest, []byte("\x1b\\"))
			if end < 0 {
				h.carry = append([]byte(nil), rest...)
				return len(p), nil
			}
			h.command(rest[3:end])
			i += end + 2
		case len(rest) < 8:
			h.carry = append([]byte(nil), rest...)
			return len(p), nil
		default:
			i++
		}
	}
	if !h.inSync {
		h.present()
	}
	return len(p), nil
}

// command applies one graphics command, its keys and payload between ESC _ G
// and ST.
func (h *modelHost) command(body []byte) {
	head, payload, _ := bytes.Cut(body, []byte(";"))
	keys := map[string]string{}
	for kv := range strings.SplitSeq(string(head), ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			keys[k] = v
		}
	}
	num := func(k string) int { n, _ := strconv.Atoi(keys[k]); return n }
	action := keys["a"]
	if action == "" && h.loading != nil {
		action = "more"
	}
	switch action {
	case "t", "T", "more":
		if action != "more" {
			h.loading = &modelLoad{keys: keys}
		}
		h.loading.data = append(h.loading.data, payload...)
		if keys["m"] == "1" {
			return
		}
		load := h.loading
		h.loading = nil
		raw, err := base64.StdEncoding.DecodeString(string(load.data))
		if err != nil {
			return
		}
		if load.keys["o"] == "z" {
			r, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				return
			}
			if raw, err = io.ReadAll(r); err != nil {
				return
			}
		}
		id, _ := strconv.Atoi(load.keys["i"])
		w, _ := strconv.Atoi(load.keys["s"])
		ht, _ := strconv.Atoi(load.keys["v"])
		if len(raw) != w*ht*3 {
			return
		}
		h.transmits++
		h.images[uint32(id)] = &modelImage{w: w, h: ht, frames: [][]byte{raw}}
		h.check(uint32(id))
	case "f":
		img := h.images[uint32(num("i"))]
		if img == nil {
			return
		}
		raw, err := base64.StdEncoding.DecodeString(string(payload))
		if err != nil {
			return
		}
		target := num("r") - 1
		if num("r") == 0 {
			base := img.frames[max(num("c"), 1)-1]
			img.frames = append(img.frames, append([]byte(nil), base...))
			target = len(img.frames) - 1
		}
		if target < 0 || target >= len(img.frames) {
			return
		}
		h.edits++
		x, y, w, ht := num("x"), num("y"), num("s"), num("v")
		frame := img.frames[target]
		for row := range ht {
			copy(frame[((y+row)*img.w+x)*3:], raw[row*w*3:(row+1)*w*3])
		}
		if target == img.cur {
			h.check(uint32(num("i")))
		}
	case "c":
		img := h.images[uint32(num("i"))]
		src, dst := num("r")-1, num("c")-1
		if img == nil || src < 0 || dst < 0 || src >= len(img.frames) || dst >= len(img.frames) {
			return
		}
		copy(img.frames[dst], img.frames[src])
		if dst == img.cur {
			h.check(uint32(num("i")))
		}
	case "a":
		img := h.images[uint32(num("i"))]
		if c := num("c") - 1; img != nil && c >= 0 && c < len(img.frames) {
			img.cur = c
			h.check(uint32(num("i")))
		}
	}
}

// regionColour returns the colour of the region in the picture img shows,
// and whether the region is one colour.
func (h *modelHost) regionColour(img *modelImage) ([3]byte, bool) {
	frame := img.frames[img.cur]
	var first [3]byte
	copy(first[:], frame[:3])
	for y := range h.rh {
		for x := range h.rw {
			o := (y*img.w + x) * 3
			if frame[o] != first[0] || frame[o+1] != first[1] || frame[o+2] != first[2] {
				return first, false
			}
		}
	}
	return first, true
}

// check looks at the picture image id shows now, after a command changed it.
func (h *modelHost) check(id uint32) {
	img := h.images[id]
	if img == nil || img.w != kittyStreamW || img.h != kittyStreamH {
		return
	}
	if _, whole := h.regionColour(img); !whole {
		h.torn++
		if len(h.samples) < 5 {
			h.samples = append(h.samples, fmt.Sprintf("image %d frame %d of %d after %d edits", id, img.cur+1, len(img.frames), h.edits))
		}
	}
}

// present counts a picture that reached the screen.
func (h *modelHost) present() {
	for _, img := range h.images {
		if img.w != kittyStreamW || img.h != kittyStreamH {
			continue
		}
		if c, whole := h.regionColour(img); whole && c != h.last {
			h.last = c
			h.shown++
		}
	}
}

func (h *modelHost) counts() (shown, torn, transmits int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.shown, h.torn, h.transmits
}

// answerAnimatingProbe answers the startup probe as kitty does: graphics,
// files, and both halves of the animation probe, so frame edits are on.
func answerAnimatingProbe(t *testing.T, term *tuitest.Terminal, probe <-chan struct{}, cols, rows int) {
	t.Helper()
	go func() {
		for {
			select {
			case <-probe:
				_ = term.Type(fmt.Sprintf("\x1b[4;%d;%dt\x1b[6;%d;%dt", rows*cellH, cols*cellW, cellH, cellW) +
					"\x1b_Gi=1;OK\x1b\\\x1b_Gi=2;OK\x1b\\\x1b_Gi=3;OK\x1b\\" +
					"\x1b_Gi=4;EINVAL:Frame width 9 larger than image width: 4\x1b\\" + da1Reply)
			case <-time.After(bootTimeout):
				return
			}
		}
	}()
}

var (
	kittyStreamOnce sync.Once
	kittyStreamBin  string
	kittyStreamErr  error
)

// buildKittyStream compiles the game stand-in once per test binary.
func buildKittyStream(t *testing.T) string {
	t.Helper()
	kittyStreamOnce.Do(func() {
		dir, err := runScratchDir("kittystream")
		if err != nil {
			kittyStreamErr = err
			return
		}
		bin := filepath.Join(dir, "kittystream")
		if out, err := exec.Command("go", "build", "-o", bin, "./kittystream").CombinedOutput(); err != nil {
			kittyStreamErr = fmt.Errorf("build kittystream: %v\n%s", err, out)
			return
		}
		kittyStreamBin = bin
	})
	if kittyStreamErr != nil {
		t.Fatalf("%v", kittyStreamErr)
	}
	return kittyStreamBin
}

// startKittyStream attaches one client with host as its terminal to a fresh
// daemon session and runs the game in its pane with region rw x rh.
func startKittyStream(t *testing.T, host *modelHost) (term *tuitest.Terminal, count string) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "stream", "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	term = startIn(t, base, startOpts{
		cols: pacingCols, rows: pacingRows,
		args: []string{"attach", "stream"},
		// The probe's animation answer races the emulator's own answers,
		// and frame edits are what these tests look at.
		env: []string{"TUIOS_SIXEL_GRAPHICS=0", "TUIOS_KITTY_ANIMATION=1"},
		out: host,
	})
	answerAnimatingProbe(t, term, host.probe, pacingCols, pacingRows)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached: %v\n%s", err, term.Snapshot())
	}
	runInShell(t, term, "echo STREAM\"\"PANE", "STREAMPANE", shellTimeout)
	count = filepath.Join(t.TempDir(), "count")
	typeLine(t, term, fmt.Sprintf("%s %d %d %dx%d %s", buildKittyStream(t), kittyStreamW, kittyStreamH, host.rw, host.rh, count))
	waitUntil(t, "the game to write its first frames", shellTimeout, func() (bool, string) {
		n := guestFrames(count)
		return n >= 5, fmt.Sprintf("%d frames written", n)
	})
	return term, count
}

// streamRates counts, over d, the frames the game wrote and the pictures the
// host showed.
func streamRates(t *testing.T, host *modelHost, count string, d time.Duration) (wrote, shown, torn int) {
	g0 := guestFrames(count)
	s0, t0, _ := host.counts()
	pause(t, "count frames over a fixed window", d)
	s1, t1, _ := host.counts()
	return guestFrames(count) - g0, s1 - s0, t1 - t0
}

// writeStreamArtifact keeps what a run measured, for the PR and for a rerun.
func writeStreamArtifact(t *testing.T, lines ...string) {
	t.Helper()
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(artifactDir(t), "measure.txt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log(body)
}

// TestKittyGameIsPacedToTheHost: the host reads 3 MB a second, about 30 of the
// game's frames. The game must run at about the rate the host shows its
// frames, not at the rate the client can read the pane.
func TestKittyGameIsPacedToTheHost(t *testing.T) {
	requireReal(t, "runs a daemon and a game in a real pane")
	host := newModelHost(3e6, kittyStreamW, kittyStreamH*4/5)
	_, count := startKittyStream(t, host)

	const window = 4 * time.Second
	wrote, shown, torn := streamRates(t, host, count, window)
	host.mu.Lock()
	edits, transmits, samples := host.edits, host.transmits, strings.Join(host.samples, "; ")
	host.mu.Unlock()
	writeStreamArtifact(t,
		fmt.Sprintf("host reads 3 MB/s; in %s the game wrote %d frames and the host showed %d (%d torn; %d transmissions, %d edits in all: %s)",
			window, wrote, shown, torn, transmits, edits, samples))

	if shown < 8 {
		t.Errorf("the host showed only %d frames in %s", shown, window)
	}
	if wrote*2 > shown*3+6 {
		t.Errorf("the game wrote %d frames while the host showed %d: the pane was read faster than the host took frames", wrote, shown)
	}
}

// TestKittyGameFramesAreWhole: frames that change a small part of the picture,
// which go out as frame edits, and frames that change most of it. The host
// must never show a picture with part of a frame applied.
func TestKittyGameFramesAreWhole(t *testing.T) {
	requireReal(t, "runs a daemon and a game in a real pane")
	for _, tc := range []struct {
		name   string
		rw, rh int
	}{
		{"small change", 96, 24},
		{"most of the frame", kittyStreamW, kittyStreamH * 3 / 5},
	} {
		t.Run(strings.ReplaceAll(tc.name, " ", "-"), func(t *testing.T) {
			host := newModelHost(0, tc.rw, tc.rh)
			_, count := startKittyStream(t, host)
			const window = 3 * time.Second
			wrote, shown, torn := streamRates(t, host, count, window)
			host.mu.Lock()
			samples, edits, transmits := strings.Join(host.samples, "; "), host.edits, host.transmits
			host.mu.Unlock()
			writeStreamArtifact(t,
				fmt.Sprintf("%s: in %s the game wrote %d frames, the host showed %d, %d pictures torn (%d transmissions, %d edits in all): %s",
					tc.name, window, wrote, shown, torn, transmits, edits, samples))
			if shown < 10 {
				t.Fatalf("the host showed only %d frames in %s", shown, window)
			}
			if torn > 0 {
				t.Errorf("the host showed %d part-drawn pictures (%s)", torn, samples)
			}
		})
	}
}

// TestKittyLateProbeAnswerKeepsGraphics: the host answers the kitty graphics
// query and DA1 800 ms after it is asked, past the startup probe's 300 ms. The
// game must still reach the host as pictures, standalone and in daemon mode.
func TestKittyLateProbeAnswerKeepsGraphics(t *testing.T) {
	requireReal(t, "runs a stand-in host terminal in front of tuios")
	hostterm := buildHostTerm(t)
	for _, daemon := range []bool{false, true} {
		name := "standalone"
		if daemon {
			name = "daemon"
		}
		t.Run(name, func(t *testing.T) {
			host := newModelHost(0, 8, 8)
			term, base := start(t, startOpts{
				cols: 120, rows: 40,
				out:           host,
				daemonDefault: daemon,
				env:           []string{"TUIOS_SIXEL_GRAPHICS=0", "TUIOS_CELL_SIZE=10x20"},
				wrap: []string{hostterm, "run", "-kitty-delay", "800ms",
					"-da1", "?62;22c", "-da1-delay", "800ms", "--"},
			})
			if daemon {
				t.Cleanup(func() { killDaemon(t, base) })
			}
			waitBoot(t, term)
			newWindow(t, term)
			enterTerminalMode(t, term)
			runInShell(t, term, "echo RE''ADY", "READY", shellTimeout)
			count := filepath.Join(t.TempDir(), "count")
			runToExit(t, term, fmt.Sprintf("%s %d %d 8x8 %s 3", buildKittyStream(t), kittyStreamW, kittyStreamH, count))
			var transmits int
			waitUntil(t, "a picture to reach the host after a late probe answer", 5*time.Second, func() (bool, string) {
				_, _, transmits = host.counts()
				return transmits > 0, fmt.Sprintf("%d pictures reached the host", transmits)
			})
			writeStreamArtifact(t, fmt.Sprintf("%s: host answered the probe after 800 ms; the game wrote %d frames, %d pictures reached the host",
				name, guestFrames(count), transmits))
			if transmits == 0 {
				t.Errorf("no picture reached the host after a late probe answer: the session drew the game as cells")
			}
		})
	}
}
