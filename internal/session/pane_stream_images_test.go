package session

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"tuios.dev/vt"
)

func streamFrameOf(t *testing.T, c *verbConn) (byte, []byte) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(10 * time.Second * testDeadlineScale))
	var head [5]byte
	if _, err := io.ReadFull(c.r, head[:]); err != nil {
		t.Fatalf("read a frame: %v", err)
	}
	body := make([]byte, binary.BigEndian.Uint32(head[1:]))
	if _, err := io.ReadFull(c.r, body); err != nil {
		t.Fatalf("read a frame: %v", err)
	}
	return head[0], body
}

// TestStreamCarriesSharedMemoryPictures prints a picture that is in shared
// memory. A stream with images gets its bytes as they come, and so does a
// stream that opens after the object is gone. A stream that did not ask gets
// no G frame.
func TestStreamCarriesSharedMemoryPictures(t *testing.T) {
	data := bytes.Repeat([]byte{1, 2, 3, 255}, 200*200)
	name := fmt.Sprintf("tuios-unit-stream-%d", os.Getpid())
	path := fanoutShm(t, name, data)
	out := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(out, append(shmCommand(name, 200, 200), "END"...), 0o600); err != nil {
		t.Fatal(err)
	}
	pixels := []byte(",t=d;" + base64.StdEncoding.EncodeToString(data))

	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("work", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	cmd, _ := json.Marshal([]string{"sh", "-c", "read x; cat " + out + "; exec sleep 60"})
	result(t, dialVerb(t, sp).call(t, fmt.Sprintf(`{"id":1,"verb":"new-window","params":{"session":"work","name":"art","command":%s}}`, cmd)))

	open := func(more string) *verbConn {
		c := dialVerb(t, sp)
		result(t, c.call(t, `{"id":1,"verb":"stream-pane","params":{"session":"work","window":"art"`+more+`}}`))
		return c
	}
	live := open(`,"images":true,"viewer":{"kitty":true}`)
	if !sess.kittyAdvertised.Load() {
		t.Error("the only viewer shows images, and the pane's programs do not hear so")
	}
	if _, err := live.conn.Write([]byte{'I', 0, 0, 0, 1, '\r'}); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for !bytes.Contains(got, []byte("END")) {
		if typ, body := streamFrameOf(t, live); typ == 'O' {
			if len(body) > 2*maxPaneOutputFrame+8 {
				t.Errorf("an output frame of %d bytes", len(body))
			}
			got = append(got, body[8:]...)
		}
	}
	if !bytes.Contains(got, pixels) {
		t.Errorf("the open stream got %d bytes without the picture: %.80q", len(got), got)
	}
	waitFor(t, "the shared memory object to go", func() bool {
		_, err := os.Stat(path)
		return os.IsNotExist(err)
	})

	var kitty []byte
	late := open(`,"images":true`)
	for typ, body := streamFrameOf(t, late); ; typ, body = streamFrameOf(t, late) {
		if typ != 'G' {
			continue
		}
		var g daemonclient.PaneGraphics
		if err := json.Unmarshal(body, &g); err != nil {
			t.Fatal(err)
		}
		if kitty = append(kitty, g.Kitty...); len(g.Kitty) > 0 && !g.More {
			break
		}
	}
	if !bytes.Contains(kitty, pixels) {
		t.Errorf("the later stream got %d bytes without the picture: %.80q", len(kitty), kitty)
	}

	plain := open("")
	if typ, _ := streamFrameOf(t, plain); typ != 'S' {
		t.Fatalf("the first frame is %c, want S", typ)
	}
	if _, err := live.conn.Write([]byte{'I', 0, 0, 0, 1, 'z'}); err != nil {
		t.Fatal(err)
	}
	if typ, body := streamFrameOf(t, plain); typ != 'O' {
		t.Errorf("a stream that did not ask for pictures got %c: %.80q", typ, body)
	}
}

// TestImageAnswerCountsEveryViewer attaches a client that shows no images and
// a viewer that does. The answer to a program is yes while the viewer is
// there, and the client's own after it leaves.
func TestImageAnswerCountsEveryViewer(t *testing.T) {
	_, sess := newTestDaemonSession(t)
	sess.noteTUIGraphics(false, false)
	sess.noteTUIClients(1)
	if sess.kittyAdvertised.Load() {
		t.Fatal("a client that shows no images makes the answer yes")
	}
	sess.addViewer("tablet", "w", ViewerReport{Kitty: true, Sixel: true})
	if !sess.kittyAdvertised.Load() {
		t.Error("the viewer shows images, and the answer is no")
	}
	sess.removeViewer("tablet")
	if sess.kittyAdvertised.Load() {
		t.Error("the viewer left, and the answer is still yes")
	}
	sess.noteTUIGraphics(true, true)
	sess.noteTUIClients(1)
	sess.addViewer("phone", "w", ViewerReport{})
	if !sess.kittyAdvertised.Load() {
		t.Error("a viewer without images hides the client that shows them")
	}
}

type artPane struct {
	d   *Daemon
	sp  string
	pty *PTY
}

func paneThatPrints(t *testing.T, out []byte) artPane {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(path, append(out, "END"...), 0o600); err != nil {
		t.Fatal(err)
	}
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("work", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	cmd, _ := json.Marshal([]string{"sh", "-c", "read x; cat " + path + "; exec sleep 60"})
	result(t, dialVerb(t, sp).call(t, fmt.Sprintf(`{"id":1,"verb":"new-window","params":{"session":"work","name":"art","command":%s}}`, cmd)))
	pty, err := d.resolvePTYForTarget(sess, "art")
	if err != nil {
		t.Fatal(err)
	}
	return artPane{d: d, sp: sp, pty: pty}
}

func (a artPane) print(t *testing.T) {
	t.Helper()
	if _, err := a.pty.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
}

func (a artPane) stream(t *testing.T, c *verbConn, more string) *verbConn {
	t.Helper()
	result(t, c.call(t, `{"id":1,"verb":"stream-pane","params":{"session":"work","window":"art"`+more+`}}`))
	return c
}

func untilEnd(t *testing.T, c *verbConn) (out []byte, refused []string) {
	t.Helper()
	for !bytes.Contains(out, []byte("END")) {
		switch typ, body := streamFrameOf(t, c); typ {
		case 'O':
			out = append(out, body[8:]...)
		case 'G':
			var g daemonclient.PaneGraphics
			if err := json.Unmarshal(body, &g); err != nil {
				t.Fatal(err)
			}
			if g.Refused != "" {
				refused = append(refused, g.Refused)
			}
		}
	}
	return out, refused
}

func fileCommand(keys, path string) []byte {
	return []byte("\x1b_Ga=t,q=2,t=f,i=7," + keys + ";" + base64.StdEncoding.EncodeToString([]byte(path)) + "\x1b\\")
}

// TestSecondPictureUnderOneNameStays lets a program use the name of a shared
// memory object again before the daemon's screen has read the first command.
// The daemon must not delete the second picture, which nobody has read.
func TestSecondPictureUnderOneNameStays(t *testing.T) {
	name := fmt.Sprintf("tuios-unit-again-%d", os.Getpid())
	path := fanoutShm(t, name, bytes.Repeat([]byte{1, 2, 3, 255}, 20*20))
	a := paneThatPrints(t, shmCommand(name, 20, 20))
	sub, ok := a.pty.subscribeAt("far", 0, false)
	if !ok {
		t.Fatal("subscribe")
	}
	sub.readsPictures(a.d, nil)
	a.pty.terminalMu.RLock()
	a.print(t)
	waitFor(t, "the first picture to be read", func() bool {
		_, err := os.Stat(path)
		return os.IsNotExist(err)
	})
	second := bytes.Repeat([]byte{9, 9, 9, 255}, 20*20)
	if err := os.WriteFile(path, second, 0o600); err != nil {
		t.Fatal(err)
	}
	a.pty.terminalMu.RUnlock()
	waitFor(t, "the screen to read the command", func() bool {
		a.pty.terminalMu.RLock()
		defer a.pty.terminalMu.RUnlock()
		return a.pty.vtSeq > 0 && len(a.pty.kittyReplayLocked()) > 0
	})
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, second) {
		t.Fatalf("the second picture is gone: %v", err)
	}
}

// TestLinkReadsNoFileThroughAPicture prints a picture command that names a key
// of the person. A link with only the list right gets no byte of the file, and
// a stream with images hears why. A link with the files right gets no byte
// either, because the file is not a picture.
func TestLinkReadsNoFileThroughAPicture(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const text = "PRIVATE-KEY-TEXT"
	secret, plain := filepath.Join(home, ".ssh", "id_test"), filepath.Join(home, "notes")
	_ = os.Mkdir(filepath.Dir(secret), 0o700)
	for _, path := range []string{secret, plain} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := paneThatPrints(t, append(fileCommand("f=32,s=2,v=2", secret), fileCommand("f=100", plain)...))
	a.d.SetLinkPolicies(map[string]config.HostConfig{
		"list":  {Allow: []string{config.LinkAllowList}},
		"files": {Allow: []string{config.LinkAllowList, config.LinkAllowFiles}},
	})
	open := func(peer, more string) *verbConn {
		c := dialLink(t, a.sp)
		result(t, linkPeer(t, c, peer))
		return a.stream(t, c, more)
	}
	streams := map[string]*verbConn{
		"list": open("list", `,"images":true`), "list, no images": open("list", ""), "files": open("files", `,"images":true`),
	}
	want := map[string]string{
		"list": "[no_right no_right]", "list, no images": "[]", "files": "[no_right not_a_picture]",
	}
	a.print(t)
	secretBytes := []byte(base64.StdEncoding.EncodeToString([]byte(text)))
	for name, c := range streams {
		out, refused := untilEnd(t, c)
		if bytes.Contains(out, secretBytes) {
			t.Errorf("%s: the stream carries the bytes of the file", name)
		}
		if got := fmt.Sprint(refused); got != want[name] {
			t.Errorf("%s: refused %s, want %s", name, got, want[name])
		}
	}
}

// TestManyNamesOfOneFileCostLittle names a 4 MiB picture 60 times in one
// output. The daemon reads what fits in its limit and says that the rest is too
// much. A viewer that asked for no pictures gets the output while the daemon
// still reads.
func TestManyNamesOfOneFileCostLittle(t *testing.T) {
	big := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(big, make([]byte, 1024*1024*4), 0o600); err != nil {
		t.Fatal(err)
	}
	const names = 60
	a := paneThatPrints(t, bytes.Repeat(fileCommand("f=32,s=1024,v=1024", big), names))
	asks, plain := a.stream(t, dialVerb(t, a.sp), `,"images":true`), a.stream(t, dialVerb(t, a.sp), "")
	held := make(chan struct{})
	hold := func() { <-held }
	viewerPictureHeld.Store(&hold)
	t.Cleanup(func() { viewerPictureHeld.Store(nil) })
	a.print(t)
	if _, refused := untilEnd(t, plain); len(refused) > 0 {
		t.Errorf("a stream without images got %d marks", len(refused))
	}
	runtime.GC()
	var before, now runtime.MemStats
	runtime.ReadMemStats(&before)
	close(held)
	got, refused, peak := 0, 0, uint64(0)
	for typ, body := streamFrameOf(t, asks); !bytes.HasSuffix(body, []byte("END")); typ, body = streamFrameOf(t, asks) {
		runtime.ReadMemStats(&now)
		peak = max(peak, now.HeapAlloc)
		switch {
		case typ == 'O' && bytes.Contains(body, []byte(",t=d;")):
			got++
		case typ == 'G' && bytes.Contains(body, []byte(daemonclient.PictureTooMuch)):
			refused++
		}
	}
	if got < 8 || got > 24 || refused < names/3 {
		t.Errorf("%d pictures and %d marks, want 8 pictures for each read, and marks for the rest", got, refused)
	}
	if grew := (int64(peak) - int64(before.HeapAlloc)) >> 20; grew > 160 {
		t.Errorf("the heap grew by %d MiB", grew)
	}
}

// TestIsPicture holds the check of the bytes to the pictures that real programs
// send, and to data that is not one.
func TestIsPicture(t *testing.T) {
	encode := func(m image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, m); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	square := image.Rect(0, 0, 33, 17)
	rgba, gray := encode(image.NewNRGBA(square)), encode(image.NewGray16(square))
	few := encode(image.NewPaletted(square, color.Palette{color.Black, color.White}))
	broken := bytes.Clone(rgba)
	broken[len(broken)/2] ^= 0xff
	for _, tc := range []struct {
		name, keys string
		data       []byte
		want       bool
	}{
		{"png", "f=100", rgba, true},
		{"png of 16 bit gray", "f=100", gray, true},
		{"png of two colors", "f=100", few, true},
		{"png with a wrong byte", "f=100", broken, false},
		{"png that ends early", "f=100", rgba[:len(rgba)-12], false},
		{"text", "f=100", []byte("PRIVATE KEY"), false},
		{"raw", "f=24,s=3,v=2", make([]byte, 18), true},
		{"raw with no format", "s=3,v=2", make([]byte, 24), true},
		{"raw that is too long", "f=24,s=3,v=2", make([]byte, 19), false},
		{"raw with no size", "f=32", make([]byte, 24), false},
	} {
		cmd, err := vt.ParseKittyCommand([]byte("a=t," + tc.keys + ";"))
		if err != nil {
			t.Fatal(err)
		}
		if got := isPicture(cmd, tc.data); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
