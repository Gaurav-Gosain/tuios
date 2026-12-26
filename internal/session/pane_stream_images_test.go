package session

import (
	"bytes"
	"compress/zlib"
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
	"strings"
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
	return fileCommandWithID(7, keys, path)
}

func fileCommandWithID(id int, keys, path string) []byte {
	return fmt.Appendf(nil, "\x1b_Ga=t,q=2,t=f,i=%d,%s;%s\x1b\\", id, keys, base64.StdEncoding.EncodeToString([]byte(path)))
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

// TestPictureIn holds the check of the bytes to the pictures that real programs
// send, and to data that is not one.
func TestPictureIn(t *testing.T) {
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
	packed := func(b []byte) []byte {
		var out bytes.Buffer
		z := zlib.NewWriter(&out)
		_, _ = z.Write(b)
		_ = z.Close()
		return out.Bytes()
	}
	more := func(b []byte) []byte { return append(bytes.Clone(b), make([]byte, 100)...) }
	raw := bytes.Repeat([]byte{7}, 18)
	for _, tc := range []struct {
		name, keys string
		data, want []byte
	}{
		{"png", "t=f,f=100", rgba, rgba},
		{"png of 16 bit gray", "t=f,f=100", gray, gray},
		{"png of two colors", "t=f,f=100", few, few},
		{"png with bytes after it", "t=s,f=100", more(rgba), rgba},
		{"packed png", "t=f,f=100,o=z", packed(rgba), packed(rgba)},
		{"png with a wrong byte", "t=f,f=100", broken, nil},
		{"png that ends early", "t=f,f=100", rgba[:len(rgba)-12], nil},
		{"text", "t=f,f=100", []byte("PRIVATE KEY"), nil},
		{"raw", "t=f,f=24,s=3,v=2", raw, raw},
		{"raw with no format", "t=f,s=3,v=2", make([]byte, 24), make([]byte, 24)},
		{"packed raw with bytes after it", "t=s,f=24,s=3,v=2,o=z", more(packed(raw)), packed(raw)},
		{"a file that is too long", "t=f,f=24,s=3,v=2", more(raw), nil},
		{"shared memory in whole pages", "t=s,f=24,s=3,v=2", more(raw), raw},
		{"a temporary file that is too long", "t=t,f=24,s=3,v=2", more(raw), raw},
		{"shared memory that is too short", "t=s,f=24,s=3,v=2", raw[:17], nil},
		{"raw with no size", "t=s,f=32", make([]byte, 24), nil},
	} {
		cmd, err := vt.ParseKittyCommand([]byte("a=t," + tc.keys + ";"))
		if err != nil {
			t.Fatal(err)
		}
		if got := pictureIn(cmd, tc.data); !bytes.Equal(got, tc.want) {
			t.Errorf("%s: %d bytes, want %d", tc.name, len(got), len(tc.want))
		}
	}
}

// TestSharedMemoryInWholePages prints a picture from an object that is larger
// than the picture. The open stream and a later one get the picture, without
// the bytes after it.
func TestSharedMemoryInWholePages(t *testing.T) {
	name := fmt.Sprintf("tuios-unit-pages-%d", os.Getpid())
	data := bytes.Repeat([]byte{1, 2, 3, 255}, 20*20)
	path := fanoutShm(t, name, append(bytes.Clone(data), make([]byte, 4096-len(data))...))
	pixels := []byte(",t=d;" + base64.StdEncoding.EncodeToString(data))
	a := paneThatPrints(t, shmCommand(name, 20, 20))
	live := a.stream(t, dialVerb(t, a.sp), `,"images":true`)
	a.print(t)
	if out, refused := untilEnd(t, live); !bytes.Contains(out, append(bytes.Clone(pixels), 0x1b)) {
		t.Errorf("the open stream has no picture: %.200q, marks %q", out, refused)
	}
	waitFor(t, "the screen to read the command", func() bool {
		a.pty.terminalMu.RLock()
		defer a.pty.terminalMu.RUnlock()
		return len(a.pty.kittyReplayLocked()) > 0
	})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	late := a.stream(t, dialVerb(t, a.sp), `,"images":true`)
	for {
		typ, body := streamFrameOf(t, late)
		var g daemonclient.PaneGraphics
		if typ != 'G' || json.Unmarshal(body, &g) != nil || len(g.Kitty) == 0 {
			continue
		}
		if !bytes.HasSuffix(g.Kitty, pixels) {
			t.Errorf("the later stream got %.200q", g.Kitty)
		}
		return
	}
}

// TestRefusalDoesNotTellIfAFileExists names a file, a picture, a folder and a
// path that does not exist. A link without the files right gets one and the
// same mark for all of them.
func TestRefusalDoesNotTellIfAFileExists(t *testing.T) {
	dir := t.TempDir()
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewNRGBA(image.Rect(0, 0, 123, 45))); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"text": []byte("x"), "empty": nil, "picture": pic.Bytes()}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"missing", "text", "empty", "picture", "."}
	var out []byte
	for _, name := range names {
		out = append(out, fileCommand("f=100", filepath.Join(dir, name))...)
	}
	a := paneThatPrints(t, out)
	a.d.SetLinkPolicies(map[string]config.HostConfig{"list": {Allow: []string{config.LinkAllowList}}})
	link := dialLink(t, a.sp)
	result(t, linkPeer(t, link, "list"))
	alone, person := a.stream(t, link, `,"images":true`), a.stream(t, dialVerb(t, a.sp), `,"images":true`)
	a.print(t)
	untilEnd(t, person)
	var marks []string
	for typ, body := streamFrameOf(t, alone); !bytes.HasSuffix(body, []byte("END")); typ, body = streamFrameOf(t, alone) {
		if typ == 'G' && bytes.Contains(body, []byte("refused")) {
			marks = append(marks, string(body))
		}
	}
	if len(marks) != len(names) {
		t.Fatalf("%d marks, want %d: %q", len(marks), len(names), marks)
	}
	for i, mark := range marks {
		if mark != marks[0] || !strings.Contains(mark, daemonclient.PictureNoRight) {
			t.Errorf("%s: %s, want the mark of a missing file with no_right", names[i], mark)
		}
	}
}

// TestPicturesOfAllPanesShareOneLimit holds the pictures of six panes. The
// oldest one that no viewer is reading goes when the daemon's limit is full.
func TestPicturesOfAllPanesShareOneLimit(t *testing.T) {
	var s pictureShelf
	var pics []*viewerPicture
	for range 6 {
		v := &viewerPicture{home: &viewerPictures{}, n: 24 << 20, done: make(chan struct{})}
		if len(s.hold(v.home, []*viewerPicture{v})) != 1 {
			t.Fatal("a new picture was refused while an older one could go")
		}
		if s.bytes > maxDaemonPictures {
			t.Fatalf("%d MiB held", s.bytes>>20)
		}
		if len(pics) == 0 {
			v.busy = 1
		}
		pics = append(pics, v)
	}
	for i, v := range pics {
		if want := i == 1 || i == 2; v.dropped != want {
			t.Errorf("picture %d: dropped %v, want %v", i, v.dropped, want)
		}
	}
	for _, v := range pics {
		v.busy = 1
	}
	last := &viewerPicture{home: &viewerPictures{}, n: 24 << 20, done: make(chan struct{})}
	if len(s.hold(last.home, []*viewerPicture{last})) != 0 || last.why != daemonclient.PictureTooMuch || last.home.bytes != 0 {
		t.Errorf("a picture over the limit is held, %q", last.why)
	}
}

// TestSmallFilesThatInflateCostLittle names a small file that becomes 100 MiB
// ten times, and one that becomes 256 MiB. The daemon opens only what fits in
// its limit for a second, and reads the size before it inflates. Each request
// needs its own image ID so a later PTY read cannot replace a queued frame.
func TestSmallFilesThatInflateCostLittle(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, size int) string {
		var b bytes.Buffer
		z, _ := zlib.NewWriterLevel(&b, zlib.BestSpeed)
		_, _ = z.Write(make([]byte, size))
		_ = z.Close()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	many := write("many", 100<<20)
	var out []byte
	for id := 1; id <= 10; id++ {
		out = append(out, fileCommandWithID(id, "f=32,o=z,s=5120,v=5120", many)...)
	}
	out = append(out, fileCommandWithID(11, "f=32,o=z,s=8192,v=8192", write("huge", 256<<20))...)
	a := paneThatPrints(t, out)
	c := a.stream(t, dialVerb(t, a.sp), `,"images":true`)
	a.print(t)
	got, refused := untilEnd(t, c)
	if skipped := a.pty.framesSkipped.Load(); skipped != 0 {
		t.Errorf("the stream skipped %d distinct pictures", skipped)
	}
	if bytes.Contains(got, []byte(",i=11,")) {
		t.Error("the stream sent the 256 MiB picture")
	}
	if n := bytes.Count(got, []byte(",t=d;")); n < 1 || n > 4 || n+len(refused) != 11 {
		t.Errorf("%d pictures and %d marks, want at most 4 pictures and a mark for each other one", n, len(refused))
	}
	for _, why := range refused {
		if why != daemonclient.PictureTooMuch {
			t.Errorf("refused as %s", why)
		}
	}
}

// TestSnapshotKeepsTheCursorColor opens a stream after a program set the color
// of the cursor. The snapshot sets the same color.
func TestSnapshotKeepsTheCursorColor(t *testing.T) {
	a := paneThatPrints(t, []byte("\x1b]12;#ff8800\x1b\\"))
	first := a.stream(t, dialVerb(t, a.sp), "")
	a.print(t)
	untilEnd(t, first)
	waitFor(t, "the screen to read the color", func() bool { return a.pty.cursorColor() != "" })
	typ, body := streamFrameOf(t, a.stream(t, dialVerb(t, a.sp), ""))
	if typ != 'S' || !bytes.Contains(body, []byte("\x1b]12;#ff8800")) {
		t.Errorf("the first frame is %c, with no color of the cursor", typ)
	}
}
