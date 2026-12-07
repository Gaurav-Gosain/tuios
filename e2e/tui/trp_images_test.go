package tuie2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuitest"
)

// TestTRPImagesByHash shows a kitty image on a far pane through a client
// attached over TRP, twice.
//
// What it must do, and how each check could pass wrongly:
//   - The image is larger than the output ring of the TRP server, so a server
//     that sends image bytes inside the pane output loses the start of it.
//     The host terminal must get a picture with the same pixels as the source.
//   - The second time, the client already holds the image, so the server
//     sends only a reference: its log names the image as held by the client.
//     A server that sends the bytes again logs them as sent.
//   - A transmission with U=1 (a virtual placement for Unicode placeholders)
//     comes back with its keys: the picture is drawn on the row of the
//     placeholder cells, three rows below the cursor where a placement
//     without U=1 would go. The server still sends the bytes only once.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP images").
func TestTRPImagesByHash(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions"); err != nil {
		t.Fatalf("keep the pin of the server: %v: %s", err, out)
	}

	pic, pngBytes := noisePNG(t, 800, 600)
	seq := kittySequence(pngBytes, "a=T,f=100,i=7,q=2,c=40,r=15")
	if err := os.WriteFile(filepath.Join(farHome(remote), "img.kitty"), seq, 0o644); err != nil {
		t.Fatal(err)
	}
	cells := "\n\n\n\x1b[38;5;9m\U0010EEEE\u0305\u0305\U0010EEEE\u0305\u030D\x1b[39m\n"
	useq := append(kittySequence(pngBytes, "a=T,U=1,f=100,i=9,q=2,c=2,r=1"), cells...)
	if err := os.WriteFile(filepath.Join(farHome(remote), "img-u.kitty"), useq, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("image: %d bytes of PNG, %d bytes of escape sequence", len(pngBytes), len(seq))

	art := artifactDir(t)
	knobs := t.TempDir()
	clientLog := filepath.Join(knobs, "client.log")
	cut, hold := filepath.Join(knobs, "cut"), filepath.Join(knobs, "hold")
	host := newKittyHost()
	term := startIn(t, base, startOpts{
		cols: 120, rows: 40,
		args: []string{"connect", srv.uri("/work"), "--log", clientLog},
		env:  []string{"TUIOS_SIXEL_GRAPHICS=0", "SSH_AUTH_SOCK=", testknob.Env + "=trp_cut=" + cut + ",trp_hold=" + hold},
		out:  host,
	})
	host.answerProbe(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	defer func() {
		_ = os.WriteFile(filepath.Join(art, "trp-images.txt"), fmt.Appendf(nil,
			"--- the client log\n%s\n--- the TRP server log\n%s\n--- the host commands\n%s\n",
			trpReadLog(clientLog), trpReadLog(srv.log), hostCommandList(host.bytes())), 0o644)
	}()

	show := func(phase, mark string) {
		t.Helper()
		host.mark(phase)
		name := "img.kitty"
		if phase == "unicode" {
			name = "img-u.kitty"
		}
		line := "clear; cat ~/" + name + "; echo IMG-" + mark + "-$((1+1))"
		if out, err := tuiosCLI(t, remote, "send-text", "-s", "work", "-w", "0", line+"\n"); err != nil {
			t.Fatalf("type into the far shell: %v: %s", err, out)
		}
	}
	seen := func(phase, mark, why string) {
		t.Helper()
		if err := term.WaitForText("IMG-"+mark+"-2", shellTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: the far shell never finished the image: %v\n%s\n%s", phase, err, term.Snapshot(), trpReadLog(clientLog))
		}
		waitUntil(t, why, uiTimeout, func() (bool, string) {
			got := hostImages(t, host.bytes(), phase)
			for _, img := range got {
				if samePixels(img, pic) {
					return true, ""
				}
			}
			return false, fmt.Sprintf("%d pictures on the host in phase %s, none the source\n%s", len(got), phase, trpReadLog(clientLog))
		})
	}

	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cut, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the client never lost the link", uiTimeout, func() (bool, string) {
		return strings.Contains(trpReadLog(clientLog), "cut on purpose"), trpReadLog(clientLog)
	})
	show("down", "A")
	waitUntil(t, "the far pane never printed the image", shellTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, remote, "capture-pane", "-s", "work")
		return strings.Contains(out, "IMG-A-2"), out
	})
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	seen("down", "A", "with the link down while the far pane showed the image, the host never got it after the link came back")
	saveScreenPNG(t, term.Screen(), "trp-image-after-link-down", hostPictures(t, host.bytes())...)

	show("again", "B")
	seen("again", "B", "the host never got the image the second time")
	saveScreenPNG(t, term.Screen(), "trp-image-again", hostPictures(t, host.bytes())...)
	if n := strings.Count(trpReadLog(srv.log), "held by the client"); n != 1 {
		t.Fatalf("ASSERTION: the server sent the second image by reference %d times, want 1:\n%s", n, trpReadLog(srv.log))
	}

	show("unicode", "C")
	seen("unicode", "C", "the host never got the image of the U=1 placement")
	cellsRow := -1
	for y, line := range strings.Split(term.Screen().Text(), "\n") {
		if strings.Contains(line, "IMG-C-2") {
			cellsRow = y - 1
		}
	}
	waitUntil(t, "the U=1 image was not placed on the row of its placeholder cells", uiTimeout, func() (bool, string) {
		var rows []int
		for _, p := range hostPictures(t, host.bytes()) {
			if p.Cols == 2 && p.Rows == 1 {
				if p.Row == cellsRow {
					return true, ""
				}
				rows = append(rows, p.Row)
			}
		}
		return false, fmt.Sprintf("placeholder cells on row %d, 2x1 pictures on rows %v\n%s", cellsRow, rows, hostCommandList(host.bytes()))
	})
	saveScreenPNG(t, term.Screen(), "trp-image-unicode", hostPictures(t, host.bytes())...)
	if n := strings.Count(trpReadLog(srv.log), "sent image"); n != 1 {
		t.Fatalf("ASSERTION: the server sent the image bytes %d times, want 1:\n%s", n, trpReadLog(srv.log))
	}
}

func noisePNG(t *testing.T, w, h int) (*image.RGBA, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(7, 11))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32()), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return img, buf.Bytes()
}

func kittySequence(data []byte, keys string) []byte {
	b64 := base64.StdEncoding.EncodeToString(data)
	var out bytes.Buffer
	for i := 0; i < len(b64); i += 4096 {
		end := min(i+4096, len(b64))
		more := 0
		if end < len(b64) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&out, "\x1b_G%s,m=%d;%s\x1b\\", keys, more, b64[i:end])
		} else {
			fmt.Fprintf(&out, "\x1b_Gm=%d;%s\x1b\\", more, b64[i:end])
		}
	}
	return out.Bytes()
}

var hostAPC = regexp.MustCompile(`\x1b_G([^;\x1b]*)(?:;([^\x1b]*))?\x1b\\`)

func hostCommandList(stream []byte) string {
	var b strings.Builder
	for _, m := range hostAPC.FindAllSubmatch(stream, -1) {
		fmt.Fprintf(&b, "%s (%d bytes of payload)\n", m[1], len(m[2]))
	}
	return b.String()
}

func hostImages(t *testing.T, stream []byte, phase string) []image.Image {
	t.Helper()
	if i := bytes.Index(stream, []byte(phaseMark+phase+"\x00\x00")); i >= 0 {
		stream = stream[i:]
	}
	var out []image.Image
	var keys map[string]string
	var data []byte
	for _, m := range hostAPC.FindAllSubmatch(stream, -1) {
		p := kittyParams(string(m[1]))
		switch {
		case p["a"] == "t" || p["a"] == "T":
			keys, data = p, append([]byte(nil), m[2]...)
		case p["a"] == "" && keys != nil:
			data = append(data, m[2]...)
		default:
			continue
		}
		if p["m"] == "1" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(string(data))
		if err == nil {
			if img := decodeKitty(keys, raw); img != nil {
				out = append(out, img)
			}
		}
		keys = nil
	}
	return out
}

func decodeKitty(keys map[string]string, raw []byte) image.Image {
	switch keys["f"] {
	case "100":
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil
		}
		return img
	case "32", "", "24":
		w, h := int(atoiU32(keys["s"])), int(atoiU32(keys["v"]))
		px := 4
		if keys["f"] == "24" {
			px = 3
		}
		if w == 0 || h == 0 || len(raw) != w*h*px {
			return nil
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := range w * h {
			c := color.RGBA{raw[i*px], raw[i*px+1], raw[i*px+2], 255}
			if px == 4 {
				c.A = raw[i*px+3]
			}
			img.Set(i%w, i/w, c)
		}
		return img
	}
	return nil
}

func samePixels(a image.Image, b *image.RGBA) bool {
	if a.Bounds().Size() != b.Bounds().Size() {
		return false
	}
	h1, h2 := sha256.New(), sha256.New()
	for y := range b.Bounds().Dy() {
		for x := range b.Bounds().Dx() {
			r, g, bb, al := a.At(a.Bounds().Min.X+x, a.Bounds().Min.Y+y).RGBA()
			fmt.Fprint(h1, r>>8, g>>8, bb>>8, al>>8)
			r, g, bb, al = b.At(x, y).RGBA()
			fmt.Fprint(h2, r>>8, g>>8, bb>>8, al>>8)
		}
	}
	return bytes.Equal(h1.Sum(nil), h2.Sum(nil))
}
