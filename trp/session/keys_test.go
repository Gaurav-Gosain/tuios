package session

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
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

// TestAuthorizedKeysTheFirstLineOfAKeyDecides puts one key on two lines: a
// first line that sshd holds to a forced command or restrictions, then a bare
// line. sshd uses the first line, so the server must never take the second.
// It applies the first line when it can, and refuses the key when it cannot.
func TestAuthorizedKeysTheFirstLineOfAKeyDecides(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	bare := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	refused := []string{
		`command="/usr/bin/rrsync -ro /srv",restrict,expiry-time="20991231"`,
		`command="/bin/true",restrict,permitopen="localhost:80"`,
		`command="/bin/true",restrict,permitlisten="8080"`,
		`command="/bin/true",restrict,environment="A=b"`,
		`command="/bin/true",restrict,pty`,
		`command="/bin/true",restrict,no-touch-required`,
		`command="/bin/true",restrict,verify-required`,
		`command="/bin/true",restrict,tunnel="1"`,
		`command="/bin/true",restrict,from="*"`,
		`command="/bin/true",restrict,some-future-option`,
		`command="/bin/true",command="/bin/false"`,
		`command="",restrict`,
		`cert-authority`,
		`restrict`,
		`from="*"`,
	}
	write := func(t *testing.T, first string) string {
		p := filepath.Join(t.TempDir(), "authorized_keys")
		data := first + " " + bare + " first\n" + bare + " second\n"
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, commands := range []bool{false, true} {
		for _, first := range refused {
			a := &AuthorizedKeys{Path: write(t, first), Commands: commands}
			if p, err := a.Authorize(key, nil); err == nil {
				t.Errorf("Commands=%v: a later line let in a key whose first line is %s (comment %q, command %q)", commands, first, p.Comment, p.Command)
			}
		}
		a := &AuthorizedKeys{Path: write(t, `command="/bin/true",restrict`), Commands: commands}
		p, err := a.Authorize(key, nil)
		switch {
		case !commands && err == nil:
			t.Errorf("Commands=false: a later line let in a key whose first line has a forced command (comment %q)", p.Comment)
		case commands && (err != nil || p.Command != "/bin/true" || p.Comment != "first"):
			t.Errorf("Commands=true: got %+v, %v, want the forced command of the first line", p, err)
		}
		a = &AuthorizedKeys{Path: write(t, "no-agent-forwarding"), Commands: commands}
		if p, err := a.Authorize(key, nil); err != nil || p.Comment != "first" || p.Command != "" {
			t.Errorf("Commands=%v: got %+v, %v, want the first line", commands, p, err)
		}
	}
}

// TestAuthorizedKeysALineThatDoesNotParseStillHoldsItsKey writes a first line
// that the parser cannot read but that names the key. sshd may read that
// line, so the server must not fall through to a later bare line.
func TestAuthorizedKeysALineThatDoesNotParseStillHoldsItsKey(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	bare := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	p := filepath.Join(t.TempDir(), "authorized_keys")
	data := `command="unterminated ` + bare + "\n" + bare + "\n"
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&AuthorizedKeys{Path: p, Commands: true}).Authorize(key, nil); err == nil {
		t.Error("a later line let in a key that an unreadable first line holds")
	}
}

// TestAuthorizedKeysSplitALineAsSSHD puts a line with an unusual byte before a
// second line of the same key. The want column is what OpenSSH 10 does with the
// same file: the line that sshd takes, or "" for a file that lets the key in by
// no line. The server may refuse where sshd takes a line. It must never take
// another line.
func TestAuthorizedKeysSplitALineAsSSHD(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	bare := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	name, blob, _ := strings.Cut(bare, " ")
	held := "command=\"/bin/true\",restrict "
	split := func(s string) string { return held + name + " " + blob[:20] + s + blob[20:] + " first" }
	for _, c := range []struct{ what, line, want string }{
		{"form feed in the key", split("\f"), "first"},
		{"vertical tab in the key", split("\v"), "first"},
		{"carriage return in the key", split("\r"), "first"},
		{"zero byte after the key", held + bare + "\x00", "none"},
		{"zero byte in the command", "command=\"a\x00b\" " + bare + " first", "second"},
		{"form feed before the line", "\f" + bare + " first", "second"},
		{"no-break space before the line", "\xc2\xa0" + bare + " first", "second"},
		{"quote in the command", "command=\"tuios\"\" stdio-proxy\" " + bare + " first", "second"},
		{"line longer than 64 KiB", held + bare + " first" + strings.Repeat(" ", 70000) + "x", "long"},
	} {
		for _, later := range []string{bare + " second", ""} {
			p := filepath.Join(t.TempDir(), "authorized_keys")
			if err := os.WriteFile(p, []byte(c.line+"\n"+later+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := (&AuthorizedKeys{Path: p, Commands: true}).Authorize(key, nil)
			if err != nil {
				if c.want != "second" {
					t.Errorf("%s: the key was refused, want line 1", c.what)
				}
				continue
			}
			switch c.want {
			case "second":
				if got.Comment != "second" || got.Command != "" {
					t.Errorf("%s: the server took line 1 (%q), and sshd skips it", c.what, got.Command)
				}
			default:
				if got.Command != "/bin/true" {
					t.Errorf("%s: the command is %q, want the forced command of line 1", c.what, got.Command)
				}
			}
		}
	}
}
