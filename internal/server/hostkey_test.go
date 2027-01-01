package server

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"
)

func TestHostKeyIsMadeOnceAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "host_key")
	if err := ensureHostKey(path); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for name, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600, path + ".pub": 0o600} {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s has mode %o, want %o", filepath.Base(name), got, want)
			}
		}
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(first, []byte("-----BEGIN OPENSSH PRIVATE KEY-----")) {
		t.Fatal("the key is not in the OpenSSH format")
	}
	signer, err := gossh.ParsePrivateKey(first)
	if err != nil {
		t.Fatal(err)
	}
	if got := signer.PublicKey().Type(); got != gossh.KeyAlgoED25519 {
		t.Fatalf("the key has type %s", got)
	}
	line, err := os.ReadFile(path + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	pub, _, _, _, err := gossh.ParseAuthorizedKey(line)
	if err != nil || !bytes.Equal(pub.Marshal(), signer.PublicKey().Marshal()) {
		t.Fatalf("the public key file %q does not match the key: %v", line, err)
	}
	if err := ensureHostKey(path); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); !bytes.Equal(first, again) {
		t.Fatal("the second start replaced the host key")
	}
	if err := new(ssh.Server).SetOption(ssh.HostKeyFile(path)); err != nil {
		t.Fatalf("the server cannot read the key: %v", err)
	}
}

// TestHostKeyLeavesOtherFilesAlone starts from the states a person can leave
// behind: a public key without its private key, a damaged key, and a file in
// the place of the folder. The server stops and no file changes.
func TestHostKeyLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	same := func(p, text string) {
		t.Helper()
		if got, _ := os.ReadFile(p); string(got) != text {
			t.Errorf("%s changed", filepath.Base(p))
		}
	}

	orphan := put("orphan.pub", "old public key")
	if err := ensureHostKey(strings.TrimSuffix(orphan, ".pub")); err == nil {
		t.Error("a public key without its private key was accepted")
	}
	same(orphan, "old public key")
	if _, err := os.Stat(strings.TrimSuffix(orphan, ".pub")); err == nil {
		t.Error("a private key was written beside another public key")
	}

	damaged := put("damaged", "not a key")
	if err := ensureHostKey(damaged); err != nil {
		t.Errorf("a key that exists was not left to the reader: %v", err)
	}
	same(damaged, "not a key")
	if err := new(ssh.Server).SetOption(ssh.HostKeyFile(damaged)); err == nil {
		t.Error("the server took a damaged key")
	}

	if err := writeHostKey(filepath.Join(put("file", "x"), "host_key")); err == nil {
		t.Error("a file was accepted as the folder of the key")
	}
}

func TestMiddlewareRunsFromTheLastToTheFirst(t *testing.T) {
	var got []string
	named := func(name string) middleware {
		return func(next ssh.Handler) ssh.Handler {
			return func(s ssh.Session) {
				got = append(got, name)
				next(s)
			}
		}
	}
	chain(named("session"), named("limit"), named("log"), named("recover"))(nil)
	if want := []string{"recover", "log", "limit", "session"}; !slices.Equal(got, want) {
		t.Fatalf("the order is %v, want %v", got, want)
	}
}

func TestHostKeyPreservesExistingFolderMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix folder permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "host_key.pub"), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureHostKey(filepath.Join(dir, "host_key")); err == nil {
		t.Fatal("Expected the existing public key to stop creation")
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o750 {
		t.Fatalf("The folder mode changed from 0750 to %04o", got)
	}
}
