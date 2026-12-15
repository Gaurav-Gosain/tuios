package trptoken

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRevokeHoldsWhenTheStampRepeats rewrites the token file with a revoke
// and a create of the same shape, and gives it back the time it had. The
// file then has the size and the time that the server saw, and the server
// must still refuse the revoked token.
func TestRevokeHoldsWhenTheStampRepeats(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tokens.json")
	spec := Spec{Grants: []string{"read"}, SessionID: "0123456789abcdef", Session: "work", TTL: time.Hour}
	now := time.Now()
	tokA, recA, err := (&Store{Path: p}).Create(spec, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := (&Store{Path: p}).Create(spec, now); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	server := &Store{Path: p}
	if _, err := server.Check(tokA, now); err != nil {
		t.Fatalf("a live token was refused: %v", err)
	}
	if ok, err := (&Store{Path: p}).Revoke(recA.ID); !ok || err != nil {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if _, _, err := (&Store{Path: p}).Create(spec, now); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() != before.Size() {
		t.Fatalf("the file changed size from %d to %d bytes, so the test proves nothing", before.Size(), after.Size())
	}
	if _, err := server.Check(tokA, now); err == nil {
		t.Fatal("the server accepted a revoked token")
	}
}
