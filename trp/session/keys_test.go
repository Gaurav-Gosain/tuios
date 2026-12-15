package session

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

// TestAuthorizedKeysSeeAnEditWithTheSameStamp swaps one key for another of
// the same length and gives the file back the time it had. The file then has
// the size and the time that the server saw, and the removed key must still
// be refused.
func TestAuthorizedKeysSeeAnEditWithTheSameStamp(t *testing.T) {
	newKey := func() ssh.PublicKey {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		k, err := ssh.NewPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	removed, kept := newKey(), newKey()
	p := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(p, ssh.MarshalAuthorizedKey(removed), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	a := &AuthorizedKeys{Path: p}
	if _, err := a.Authorize(removed, nil); err != nil {
		t.Fatalf("a listed key was refused: %v", err)
	}
	if err := os.WriteFile(p, ssh.MarshalAuthorizedKey(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(p); err != nil || after.Size() != before.Size() {
		t.Fatalf("the file changed size, so the test proves nothing: %v", err)
	}
	if _, err := a.Authorize(removed, nil); err == nil {
		t.Fatal("the server accepted a removed key")
	}
	if _, err := a.Authorize(kept, nil); err != nil {
		t.Fatalf("the new key was refused: %v", err)
	}
}
