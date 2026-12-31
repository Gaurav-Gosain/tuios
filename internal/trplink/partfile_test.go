package trplink

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tuios.dev/trp/msg"
)

type tcpStream struct{ *net.TCPConn }

func (s tcpStream) Abort(uint64) { _ = s.TCPConn.Close() }
func (s tcpStream) ID() uint64   { return 1 }

func streamPair(t *testing.T) (tcpStream, tcpStream) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		got <- c
	}()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-got
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	return tcpStream{a.(*net.TCPConn)}, tcpStream{b.(*net.TCPConn)}
}

func transfer(t *testing.T, src, target string) {
	t.Helper()
	send, recv := streamPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	errc := make(chan error, 1)
	go func() {
		_, err := SendFile(ctx, send, 1, src, "", nil)
		errc <- err
	}()
	_, rerr := ReceiveFile(ctx, recv, func(*msg.TransferOffer) (string, error) { return target, nil }, nil)
	serr := <-errc
	t.Logf("receive: %v, send: %v", rerr, serr)
}

// TestReceiveFileDoesNotFollowAPlantedPartLink is a security boundary test.
// A receiver keeps the bytes of a cut transfer beside the target, under a
// name that starts with the hash of the file. Anyone who can write in the
// folder of the target and knows the file (and so its hash) can put a
// symbolic link or a hard link there first. The receiver must not write
// through it into the file it names, and must not chmod that file.
func TestReceiveFileDoesNotFollowAPlantedPartLink(t *testing.T) {
	plant := map[string]func(victim, at string) error{
		"symbolic link": func(victim, at string) error { return os.Symlink(victim, at) },
		"hard link":     os.Link,
	}
	for kind, link := range plant {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "shared")
			victimDir := filepath.Join(root, "private")
			for _, d := range []string{dir, victimDir} {
				if err := os.Mkdir(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			victim := filepath.Join(victimDir, "victim")
			secret := bytes.Repeat([]byte("do not touch "), 100)
			if err := os.WriteFile(victim, secret, 0o600); err != nil {
				t.Fatal(err)
			}
			content := []byte("the public file that both sides know\n")
			src := filepath.Join(t.TempDir(), "report.txt")
			if err := os.WriteFile(src, content, 0o644); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "report.txt")
			key, err := KeyOf(src)
			if err != nil {
				t.Fatal(err)
			}
			prefix := partPrefix(target, key)
			for _, at := range []string{prefix + ".part", prefix + ".0123456789ab.part"} {
				if err := link(victim, at); err != nil {
					t.Fatal(err)
				}
			}

			transfer(t, src, target)

			after, err := os.ReadFile(victim)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(after, secret) {
				t.Fatalf("the receiver wrote through the planted link: the file it names now holds %q", after)
			}
			if fi, err := os.Stat(victim); err != nil || fi.Mode().Perm() != 0o600 {
				t.Fatalf("the receiver changed the mode of the file the planted link names: %v %v", fi.Mode(), err)
			}
			fi, err := os.Lstat(target)
			if err != nil || !fi.Mode().IsRegular() {
				t.Fatalf("the target is not a regular file: %v %v", fi, err)
			}
			if got, _ := os.ReadFile(target); !bytes.Equal(got, content) {
				t.Fatalf("the target holds %q, want %q", got, content)
			}
		})
	}
}

// TestReceiveFileResumesFromItsOwnPart: the checks above must still let a
// receiver resume from a part file it wrote itself, under the name of an
// older build too.
func TestReceiveFileResumesFromItsOwnPart(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("0123456789abcdef"), 4096)
	src := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(src, content, 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "big.bin")
	key, err := KeyOf(src)
	if err != nil {
		t.Fatal(err)
	}
	kept := partPrefix(target, key) + ".part"
	if err := os.WriteFile(kept, content[:20000], 0o600); err != nil {
		t.Fatal(err)
	}
	send, recv := streamPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go func() { _, _ = SendFile(ctx, send, 1, src, "", nil) }()
	res, err := ReceiveFile(ctx, recv, func(*msg.TransferOffer) (string, error) { return target, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Offset != 20000 {
		t.Fatalf("the receiver started at byte %d, want 20000 from its kept part", res.Offset)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, content) {
		t.Fatal("the resumed file differs from the source")
	}
	if _, err := os.Lstat(kept); !os.IsNotExist(err) {
		t.Fatalf("the part file stayed after the transfer: %v", err)
	}
}

func TestTargetPathRequiresFolderForTrailingSlash(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"keep/", "missing/", "missing/file", filepath.Join(dir, "missing") + "/"} {
		got, err := TargetPath(path, "src", dir)
		if err == nil || got != "" {
			t.Errorf("TargetPath(%q) = %q, %v, want a folder error", path, got, err)
		}
	}
	for path, want := range map[string]string{"keep": "keep", "new": "new", "./": "src", "": "src"} {
		got, err := TargetPath(path, "src", dir)
		if err != nil || got != filepath.Join(dir, want) {
			t.Errorf("TargetPath(%q) = %q, %v, want %q", path, got, err, want)
		}
	}
}

func TestReceiveFileKeepsBothNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "name.txt")
	part := filepath.Join(dir, "part")
	if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, []byte("after"), 0600); err != nil {
		t.Fatal(err)
	}
	final, err := publishCopy(part, path)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{path: "before", final: "after"} {
		if b, err := os.ReadFile(file); err != nil || string(b) != want {
			t.Fatal(file, string(b), err)
		}
	}
}
