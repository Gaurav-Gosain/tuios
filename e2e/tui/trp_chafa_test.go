package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// TestTRPImageAfterFarHistory shows a chafa-style kitty image on a far pane,
// once before and once after a flood, in a session that already holds
// thousands of history lines. It runs over tuios connect and over a host
// that links over TRP, as the sidebar attaches it.
//
// What it must do, and how each check could pass wrongly:
//   - The client holds only part of the far history: the rest stays on the
//     daemon, and a flood brings frames that clear the client's own history.
//     The picture must still sit on the rows the image took, right above the
//     line printed after it. A client that counts rows in its own history
//     only puts the picture rows above, or off the screen, so the pane looks
//     blank.
//   - The image is raw RGBA in blocks of one colour, with no id, a first command with no payload and a
//     last command with no payload, as chafa -f kitty writes it. The host
//     must get the source pixels each time. The server must send the first
//     show compressed with deflate, to less than half its size.
//   - On both paths the second show goes by reference only. Before the host
//     link attached through TRP, it sent the whole image again.
//   - A third show is followed by a flood of 1.8 MB that rewrites one row
//     below the picture. The server must send the flood as screen state:
//     its log must show at least 1 MB skipped. A server that streams output
//     while a picture is on screen fails that. The picture must stay on its
//     rows: screen state painted the client from a cleared screen (ED 2),
//     which took every kitty picture off it.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP images").
func TestTRPImageAfterFarHistory(t *testing.T) {
	for _, path := range []string{"connect", "host"} {
		t.Run(path, func(t *testing.T) { trpImageAfterFarHistory(t, path == "host") })
	}
}

func trpImageAfterFarHistory(t *testing.T, viaHost bool) {
	rig := startFarRig(t, viaHost, "", "HIST-2", func(farType func(string), remote string) {
		farType("seq 1 5000; echo HIST-$((1+1))")
		waitUntil(t, "the far pane never printed its history", shellTimeout, func() (bool, string) {
			out, _ := tuiosCLI(t, remote, "capture-pane", "-s", "work")
			return strings.Contains(out, "HIST-2"), out
		})
	})
	srv, term, host, clientLog, farType := rig.srv, rig.term, rig.host, rig.clientLog, rig.farType

	const imgRows = 8
	pic := blockRGBA(200, 160, 5)
	if err := os.WriteFile(filepath.Join(farHome(rig.remote), "img.chafa"), chafaSequence(pic, 20, imgRows), 0o644); err != nil {
		t.Fatal(err)
	}
	art := artifactDir(t)
	defer func() {
		_ = os.WriteFile(filepath.Join(art, "trp-image-far-history.txt"), fmt.Appendf(nil,
			"--- the client log\n%s\n--- the TRP server log\n%s\n--- the host commands\n%s\n",
			trpReadLog(clientLog), trpReadLog(srv.log), hostCommandList(host.bytes())), 0o644)
	}()

	show := func(mark, after, done string) {
		t.Helper()
		host.mark(mark)
		farType("clear; cat ~/img.chafa; echo IMG-" + mark + "-$((1+1))" + after)
		if err := term.WaitForText(done, shellTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: the far shell never finished the image: %v\n%s", mark, err, term.Snapshot())
		}
		markRow := -1
		for y, line := range strings.Split(term.Screen().Text(), "\n") {
			if strings.Contains(line, "IMG-"+mark+"-2") {
				markRow = y
			}
		}
		waitUntil(t, "show "+mark+": the picture is not on the rows the image took", uiTimeout, func() (bool, string) {
			var seen []string
			for _, p := range hostPictures(t, host.bytes()) {
				if p.Row == markRow-imgRows && p.Rows == imgRows && samePixels(p.Pixels, pic) {
					return true, ""
				}
				seen = append(seen, fmt.Sprintf("%v at row %d, %d rows", p.Pixels.Bounds(), p.Row, p.Rows))
			}
			return false, fmt.Sprintf("the line after the image is on row %d, so the picture belongs on row %d; the host has %v\n%s",
				markRow, markRow-imgRows, seen, trpReadLog(clientLog))
		})
		saveScreenPNG(t, term.Screen(), "trp-image-far-history-"+mark, hostPictures(t, host.bytes())...)
	}

	show("A", "", "IMG-A-2")
	waitUntil(t, "the server never sent the first image compressed", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		m := sentImage.FindStringSubmatch(log)
		if m == nil {
			return false, log
		}
		raw, _ := strconv.Atoi(m[1])
		wire, _ := strconv.Atoi(m[2])
		return wire < raw/2, "the server sent " + m[0] + ", not compressed to half:\n" + log
	})
	farType("seq 1 200000; echo FLOOD-$((1+1))")
	if err := term.WaitForText("FLOOD-2", shellTimeout); err != nil {
		t.Fatalf("the flood never ended on the client: %v\n%s", err, term.Snapshot())
	}
	show("B", "", "IMG-B-2")
	if !strings.Contains(trpReadLog(srv.log), "held by the client") {
		t.Fatalf("ASSERTION: the server did not send the second image by reference:\n%s", trpReadLog(srv.log))
	}
	before := len(trpReadLog(srv.log))
	show("C", `; awk 'BEGIN{for(i=0;i<100000;i++)printf "\033[30;1HTICK-%06d",i}'; printf '\033[12;1H'; echo TICKS-$((1+1))`, "TICKS-2")
	waitUntil(t, "show C: the server did not send the flood under the picture as screen state", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)[before:]
		skipped := stateSkipped(log)
		return skipped >= 1<<20, fmt.Sprintf("screen state skipped %d bytes of the 1.8 MB flood, want at least 1 MB:\n%s", skipped, log)
	})
}

func chafaSequence(img *image.RGBA, cols, rows int) []byte {
	b64 := base64.StdEncoding.EncodeToString(img.Pix)
	var out bytes.Buffer
	fmt.Fprintf(&out, "\x1b[?25l\x1b_Ga=T,f=32,s=%d,v=%d,c=%d,r=%d,m=1,q=2\x1b\\", img.Rect.Dx(), img.Rect.Dy(), cols, rows)
	for i := 0; i < len(b64); i += 4096 {
		fmt.Fprintf(&out, "\x1b_Gm=1;%s\x1b\\", b64[i:min(i+4096, len(b64))])
	}
	out.WriteString("\x1b_Gm=0\x1b\\\r\n\x1b[?25h")
	return out.Bytes()
}

var (
	stateFrom = regexp.MustCompile(`sending screen state from output (\d+)`)
	stateTo   = regexp.MustCompile(`caught up, sending output from (\d+)`)
)

func stateSkipped(log string) int {
	skipped, from := 0, -1
	for line := range strings.Lines(log) {
		if m := stateFrom.FindStringSubmatch(line); m != nil {
			from, _ = strconv.Atoi(m[1])
		} else if m := stateTo.FindStringSubmatch(line); m != nil && from >= 0 {
			to, _ := strconv.Atoi(m[1])
			skipped += to - from
			from = -1
		}
	}
	return skipped
}

var sentImage = regexp.MustCompile(`sent image \w+ \((\d+) bytes, (\d+) on the wire\)`)

func blockRGBA(w, h int, seed uint64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(seed, 3))
	colors := make([][4]uint8, (w/8+1)*(h/8+1))
	for i := range colors {
		colors[i] = [4]uint8{uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32()), 255}
	}
	for y := range h {
		for x := range w {
			c := colors[(y/8)*(w/8+1)+x/8]
			copy(img.Pix[y*img.Stride+x*4:], c[:])
		}
	}
	return img
}

type farRig struct {
	remote    string
	srv       trpServer
	term      *tuitest.Terminal
	host      *kittyHost
	clientLog string
	farType   func(string)
}

func startFarRig(t *testing.T, viaHost bool, knobs, ready string, prepare func(farType func(string), remote string)) farRig {
	t.Helper()
	t.Setenv("SSH_AUTH_SOCK", "")
	var base, remote string
	var env []string
	var srv trpServer
	if viaHost {
		base, env, _, srv = trpHostRigServer(t, func(s trpServer) string { return s.pin }, knobs)
		remote = srv.base
	} else {
		base = t.TempDir()
		remote = remoteMachine(t)
		killDaemon(t, base)
		trpAuthorize(t, remote, trpKey(t, base))
		if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
			t.Fatalf("create the far session: %v: %s", err, out)
		}
	}
	farType := func(line string) {
		t.Helper()
		if out, err := tuiosCLI(t, remote, "send-text", "-s", "work", "-w", "0", line+"\n"); err != nil {
			t.Fatalf("type into the far shell: %v: %s", err, out)
		}
	}
	prepare(farType, remote)
	if viaHost {
		waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
			h, out := farHost(t, base, env)
			return h.Status == "up", out
		})
	} else {
		var serverEnv []string
		if knobs != "" {
			serverEnv = []string{testknob.Env + "=" + knobs}
		}
		srv = startTRPServerEnv(t, remote, serverEnv)
		if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions"); err != nil {
			t.Fatalf("keep the pin of the server: %v: %s", err, out)
		}
	}
	clientLog := filepath.Join(t.TempDir(), "client.log")
	host := newKittyHost()
	args := []string{"connect", srv.uri("/work"), "--log", clientLog}
	termEnv := []string{"TUIOS_KITTY_GRAPHICS=1", "TUIOS_SIXEL_GRAPHICS=0", "SSH_AUTH_SOCK="}
	if viaHost {
		args = []string{"attach", "--host", "far", "work"}
		termEnv = append(termEnv, env...)
	}
	term := startIn(t, base, startOpts{cols: 120, rows: 40, args: args, env: termEnv, out: host})
	host.answerProbe(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), ready)
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	return farRig{remote: remote, srv: srv, term: term, host: host, clientLog: clientLog, farType: farType}
}

// TestTRPChafaAnimation plays a GIF the way chafa 1.18 does on a far pane,
// over tuios connect and over a host that links over TRP, as the sidebar
// attaches it. The byte stream has the shape of a recording of
// chafa -f kitty playing a GIF: the cursor moves down and back up to make
// room, SCOSC saves it, and each frame is a new image with no id, placed with
// the cursor moving past it, then SCORC puts the cursor back for the next
// frame. The frames come twice, as a GIF loops.
//
// What it must do, and how each check could pass wrongly:
//   - The server holds images up to a budget, and the ring holds a reference
//     to each image for as long as it holds the bytes after it. chafa writes
//     a few bytes per frame, so before the fix every frame stayed referenced,
//     the budget filled after a few loops, and each later frame went in the
//     output. That output flooded, the server sent screen state, and its
//     keyframe began with RIS, which dropped the cursor SCOSC saved: each
//     frame landed where the last one ended, in a staircase of ghosts. The
//     server here gets a budget of three frames, so the eleven frames must
//     fit by dropping the oldest. Its log must never say it had no room.
//   - Every picture on the host must sit on the rows and columns of the
//     image, right above the line printed after it, and the last frame must
//     be one of them. A frame placed from where the last one ended is off
//     to the right and below.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP images").
func TestTRPChafaAnimation(t *testing.T) {
	for _, path := range []string{"connect", "host"} {
		t.Run(path, func(t *testing.T) { trpChafaAnimation(t, path == "host") })
	}
}

func trpChafaAnimation(t *testing.T, viaHost bool) {
	const cols, rows, w, h = 16, 6, 160, 96
	frames := make([]*image.RGBA, 11)
	for i := range frames {
		frames[i] = blockRGBA(w, h, uint64(100+i))
	}
	budget := 3 * w * h * 4
	rig := startFarRig(t, viaHost, "trp_image_budget="+strconv.Itoa(budget), "READY", func(farType func(string), remote string) {
		if err := os.WriteFile(filepath.Join(farHome(remote), "gif.chafa"), chafaAnimation(frames, cols, rows, 2), 0o644); err != nil {
			t.Fatal(err)
		}
		farType("echo RE''ADY")
	})
	art := artifactDir(t)
	defer func() {
		_ = os.WriteFile(filepath.Join(art, "trp-chafa-animation.txt"), fmt.Appendf(nil,
			"--- the client log\n%s\n--- the TRP server log\n%s\n--- the host commands\n%s\n",
			trpReadLog(rig.clientLog), trpReadLog(rig.srv.log), hostCommandList(rig.host.bytes())), 0o644)
	}()
	rig.farType("clear; cat ~/gif.chafa; echo GIF-$((1+1))")
	if err := rig.term.WaitForText("GIF-2", shellTimeout); err != nil {
		t.Fatalf("ASSERTION: the far shell never finished the GIF: %v\n%s", err, rig.term.Snapshot())
	}
	markRow, markCol := -1, -1
	for y, line := range strings.Split(rig.term.Screen().Text(), "\n") {
		if x := strings.Index(line, "GIF-2"); x >= 0 {
			markRow, markCol = y, len([]rune(line[:x]))
		}
	}
	last := frames[len(frames)-1]
	waitUntil(t, "a picture is not where the GIF plays, or the last frame is not shown", uiTimeout, func() (bool, string) {
		pics := hostPictures(t, rig.host.bytes())
		var seen []string
		bad, shown := 0, false
		for _, p := range pics {
			if p.Row != markRow-rows || p.Col != markCol || p.Rows != rows || p.Cols != cols {
				bad++
			}
			shown = shown || samePixels(p.Pixels, last)
			seen = append(seen, fmt.Sprintf("%v at row %d col %d, %dx%d cells", p.Pixels.Bounds(), p.Row, p.Col, p.Cols, p.Rows))
		}
		return len(pics) > 0 && bad == 0 && shown, fmt.Sprintf(
			"the line after the GIF is at row %d col %d, so every picture belongs at row %d col %d, %dx%d cells; %d of %d are elsewhere, the last frame shown: %v; the host has %v",
			markRow, markCol, markRow-rows, markCol, cols, rows, bad, len(pics), shown, seen)
	})
	saveScreenPNG(t, rig.term.Screen(), "trp-chafa-animation", hostPictures(t, rig.host.bytes())...)
	if log := trpReadLog(rig.srv.log); strings.Contains(log, "no room to hold an image") {
		t.Errorf("ASSERTION: the server ran out of room for the frames and sent them in the output:\n%s", log)
	}
}

// TestTRPChafaPictureAfterGIF plays a GIF in one far pane, then shows a
// picture with chafa in a second pane of the same session, over a host that
// links over TRP, as the sidebar attaches it.
//
// What it must do, and how each check could pass wrongly:
//   - The server holds the images of a session up to one budget. The GIF
//     frames of the first pane filled it, and only the second pane could
//     drop its own old images to make room, so the picture found none. It
//     went in the output, the output flooded, and screen state took it off
//     the screen: chafa printed nothing and the prompt came back. The server
//     here gets a budget of three frames, so the picture fits only if the
//     server drops the oldest frames of the other pane. Its log must never
//     say it had no room.
//   - The host must get the picture's own pixels, on the rows right above
//     the line printed after it. A frame of the GIF there does not count.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP images").
func TestTRPChafaPictureAfterGIF(t *testing.T) {
	const cols, rows, w, h = 16, 6, 160, 96
	frames := make([]*image.RGBA, 11)
	for i := range frames {
		frames[i] = blockRGBA(w, h, uint64(200+i))
	}
	const picRows = 6
	pic := blockRGBA(240, 120, 7)
	rig := startFarRig(t, true, "trp_image_budget="+strconv.Itoa(3*w*h*4), "READY", func(farType func(string), remote string) {
		home := farHome(remote)
		if err := os.WriteFile(filepath.Join(home, "gif.chafa"), chafaAnimation(frames, cols, rows, 2), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "pic.chafa"), chafaSequence(pic, 24, picRows), 0o644); err != nil {
			t.Fatal(err)
		}
		farType("echo RE''ADY")
	})
	art := artifactDir(t)
	defer func() {
		_ = os.WriteFile(filepath.Join(art, "trp-chafa-picture-after-gif.txt"), fmt.Appendf(nil,
			"--- the TRP server log\n%s\n--- the host commands\n%s\n",
			trpReadLog(rig.srv.log), hostCommandList(rig.host.bytes())), 0o644)
	}()
	rig.farType("clear; cat ~/gif.chafa; echo GIF-$((1+1))")
	if err := rig.term.WaitForText("GIF-2", shellTimeout); err != nil {
		t.Fatalf("ASSERTION: the far shell never finished the GIF: %v\n%s", err, rig.term.Snapshot())
	}
	if out, err := tuiosCLI(t, rig.remote, "new-window", "-s", "work", "pic"); err != nil {
		t.Fatalf("open a second far pane: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, rig.remote, "send-text", "-s", "work", "-w", "pic", "clear; cat ~/pic.chafa; echo PIC-$((1+1))\n"); err != nil {
		t.Fatalf("type into the second far pane: %v: %s", err, out)
	}
	if err := rig.term.WaitForText("PIC-2", shellTimeout); err != nil {
		t.Fatalf("ASSERTION: the second far pane never finished the picture: %v\n%s", err, rig.term.Snapshot())
	}
	markRow := -1
	for y, line := range strings.Split(rig.term.Screen().Text(), "\n") {
		if strings.Contains(line, "PIC-2") {
			markRow = y
		}
	}
	waitUntil(t, "the picture is not on the rows above the line after it", uiTimeout, func() (bool, string) {
		var seen []string
		for _, p := range hostPictures(t, rig.host.bytes()) {
			if p.Row == markRow-picRows && p.Rows == picRows && samePixels(p.Pixels, pic) {
				return true, ""
			}
			seen = append(seen, fmt.Sprintf("%v at row %d, %d rows", p.Pixels.Bounds(), p.Row, p.Rows))
		}
		return false, fmt.Sprintf("the line after the picture is on row %d, so the picture belongs on row %d; the host has %v", markRow, markRow-picRows, seen)
	})
	saveScreenPNG(t, rig.term.Screen(), "trp-chafa-picture-after-gif", hostPictures(t, rig.host.bytes())...)
	if log := trpReadLog(rig.srv.log); strings.Contains(log, "no room to hold an image") {
		t.Errorf("ASSERTION: the server had no room for the picture and sent it in the output:\n%s", log)
	}
}

func chafaAnimation(frames []*image.RGBA, cols, rows, loops int) []byte {
	var out bytes.Buffer
	out.WriteString("\x1b[?25l")
	out.WriteString(strings.Repeat("\x1bD", rows))
	fmt.Fprintf(&out, "\x1b[%dA\x1b[s", rows)
	for i := range loops * len(frames) {
		img := frames[i%len(frames)]
		if i > 0 {
			out.WriteString("\x1b[u")
		}
		b64 := base64.StdEncoding.EncodeToString(img.Pix)
		fmt.Fprintf(&out, "\x1b_Ga=T,f=32,s=%d,v=%d,c=%d,r=%d,m=1,q=2\x1b\\", img.Rect.Dx(), img.Rect.Dy(), cols, rows)
		for j := 0; j < len(b64); j += 4096 {
			fmt.Fprintf(&out, "\x1b_Gm=1;%s\x1b\\", b64[j:min(j+4096, len(b64))])
		}
		out.WriteString("\x1b_Gm=0\x1b\\")
	}
	out.WriteString("\r\n\x1b[?25h")
	return out.Bytes()
}
