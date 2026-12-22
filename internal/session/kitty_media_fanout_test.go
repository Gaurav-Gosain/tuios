package session

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fanoutShm(t testing.TB, name string, data []byte) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("shared memory objects are files only on Linux")
	}
	if info, err := os.Stat("/dev/shm"); err != nil || !info.IsDir() {
		t.Skip("no /dev/shm")
	}
	path := filepath.Join("/dev/shm", name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		matches, _ := filepath.Glob(path + "*")
		for _, m := range matches {
			_ = os.Remove(m)
		}
	})
	return path
}

func fanoutPTY(kinds ...int32) (*PTY, []*ptySubscriber) {
	p := &PTY{subscribers: map[string]*ptySubscriber{}}
	var subs []*ptySubscriber
	for i, k := range kinds {
		sub := newSubscriber()
		sub.mediaReader.Store(k)
		p.subscribers[fmt.Sprint("client-", i)] = sub
		subs = append(subs, sub)
	}
	return p, subs
}

func shmCommand(name string, w, h int) []byte {
	return fmt.Appendf(nil, "\x1b_Ga=T,t=s,f=32,s=%d,v=%d,i=7,q=2;%s\x1b\\", w, h,
		base64.StdEncoding.EncodeToString([]byte(name)))
}

// TestFarClientReadsNoFiles: a client that says it is on another machine gets
// the bytes of an image file, also when both machines have the same name.
func TestFarClientReadsNoFiles(t *testing.T) {
	for _, far := range []bool{false, true} {
		want := mediaLocalReader
		if far {
			want = mediaFarReader
		}
		if got := mediaReaderFor(&connState{machine: localHostLabel(), farClient: far}); got != want {
			t.Errorf("far client %v: media reader %d, want %d", far, got, want)
		}
	}
}

func fileSegOf(t *testing.T, segs []gfxSeg) []byte {
	t.Helper()
	var found []byte
	for _, sg := range segs {
		if sg.file {
			if found != nil {
				t.Fatalf("two file segments: %q and %q", found, sg.b)
			}
			found = sg.b
		}
	}
	if found == nil {
		t.Fatalf("no file segment")
	}
	return found
}

// TestFanOutMediaGivesEachReaderItsOwnFrame streams one t=s command, split
// inside its payload, to two local clients, a far client and a recorder. The
// first local client gets the pane's object. The second gets a link of its
// own. The far client gets the pixels inline, and the recorder the bytes as
// they were.
func TestFanOutMediaGivesEachReaderItsOwnFrame(t *testing.T) {
	data := bytes.Repeat([]byte{1, 2, 3, 4}, 4)
	name := fmt.Sprintf("tuios-unit-fanout-%d", os.Getpid())
	path := fanoutShm(t, name, data)
	cmd := shmCommand(name, 2, 2)
	stream := append(append([]byte("ab"), cmd...), "cd"...)
	cut := bytes.IndexByte(stream, ';') + 4

	var s gfxScanner
	segs, _ := s.scan(stream[:cut], int64(cut))
	for _, sg := range segs {
		if sg.file {
			t.Fatalf("a command whose end has not arrived was taken as whole: %q", sg.b)
		}
	}
	segs, _ = s.scan(stream[cut:], int64(len(stream)))
	if got := fileSegOf(t, segs); !bytes.Equal(got, cmd) {
		t.Fatalf("file segment %q, want %q", got, cmd)
	}

	p, subs := fanoutPTY(mediaLocalReader, mediaLocalReader, mediaFarReader, mediaNoReader)
	fan := p.fanOutMedia(segs)
	if fan == nil {
		t.Fatal("two local readers and a far one got no fan-out")
	}
	got := make([][]byte, len(subs))
	for i, sub := range subs {
		got[i] = append([]byte(nil), fileSegOf(t, fan.segsFor(sub, segs))...)
	}
	fan.finish()

	original, linked := got[0], got[1]
	if !bytes.Equal(original, cmd) {
		original, linked = linked, original
	}
	if !bytes.Equal(original, cmd) {
		t.Fatalf("no local client got the pane's object: %q and %q", got[0], got[1])
	}
	_, payload, _ := bytes.Cut(linked[:len(linked)-2], []byte{';'})
	linkName, err := base64.StdEncoding.DecodeString(string(payload))
	if err != nil || string(linkName) == name || !strings.HasPrefix(string(linkName), name) {
		t.Fatalf("second local client got %q, want a name of its own", linked)
	}
	if b, err := os.ReadFile("/dev/shm/" + string(linkName)); err != nil || !bytes.Equal(b, data) {
		t.Fatalf("the link holds %v, %v", b, err)
	}
	want := "\x1b_Ga=T,f=32,s=2,v=2,i=7,q=2,t=d;" + base64.StdEncoding.EncodeToString(data) + "\x1b\\"
	if string(got[2]) != want {
		t.Fatalf("far client got %q, want %q", got[2], want)
	}
	if !bytes.Equal(got[3], cmd) {
		t.Fatalf("the recorder got %q, want the bytes as they were", got[3])
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the object a local client was handed is gone: %v", err)
	}
}

// TestFanOutMediaDeletesWhatNoLocalClientReads streams a t=s command to far
// clients only. Nothing on this machine reads the object, so the daemon
// deletes it once it has the pixels.
func TestFanOutMediaDeletesWhatNoLocalClientReads(t *testing.T) {
	data := bytes.Repeat([]byte{9, 8, 7, 6}, 4)
	name := fmt.Sprintf("tuios-unit-fanout-far-%d", os.Getpid())
	path := fanoutShm(t, name, data)
	var s gfxScanner
	cmd := shmCommand(name, 2, 2)
	segs, _ := s.scan(cmd, int64(len(cmd)))
	p, subs := fanoutPTY(mediaFarReader, mediaFarReader)
	fan := p.fanOutMedia(segs)
	if fan == nil {
		t.Fatal("far readers got no fan-out")
	}
	for _, sub := range subs {
		if b := fileSegOf(t, fan.segsFor(sub, segs)); !bytes.Contains(b, []byte(",t=d;")) {
			t.Fatalf("far client got %q", b)
		}
	}
	fan.finish()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the object no local client got is still there: %v", err)
	}
}

func benchmarkFanOut(b *testing.B, kinds ...int32) {
	const w, h = 800, 450
	data := make([]byte, w*h*4)
	name := fmt.Sprintf("tuios-bench-fanout-%d", os.Getpid())
	path := fanoutShm(b, name, data)
	cmd := shmCommand(name, w, h)
	p, subs := fanoutPTY(kinds...)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var s gfxScanner
		segs, _ := s.scan(cmd, int64(len(cmd)))
		if fan := p.fanOutMedia(segs); fan != nil {
			for _, sub := range subs {
				fan.segsFor(sub, segs)
			}
			fan.finish()
		}
		b.StopTimer()
		matches, _ := filepath.Glob(path + ".tuios*")
		for _, m := range matches {
			_ = os.Remove(m)
		}
		if _, err := os.Stat(path); err != nil {
			_ = os.WriteFile(path, data, 0o600)
		}
		b.StartTimer()
	}
}

func BenchmarkFanOutMediaOneLocal(b *testing.B) { benchmarkFanOut(b, mediaLocalReader) }
func BenchmarkFanOutMediaThreeLocal(b *testing.B) {
	benchmarkFanOut(b, mediaLocalReader, mediaLocalReader, mediaLocalReader)
}
func BenchmarkFanOutMediaLocalAndTwoFar(b *testing.B) {
	benchmarkFanOut(b, mediaLocalReader, mediaFarReader, mediaFarReader)
}
