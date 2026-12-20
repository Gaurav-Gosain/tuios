package direnv

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func put(t *testing.T, dir, text string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParse(t *testing.T) {
	lookup := func(k string) (string, bool) {
		if k == "HOME" {
			return "/home/me", true
		}
		return "", false
	}
	in := strings.Join([]string{
		"# a comment",
		"",
		"A=1",
		"export B = two words ",
		"C='${HOME} as written'",
		`D="${HOME}/bin:${MISSING}"`,
		"E=$(rm -rf /)",
		"LD_PRELOAD=/tmp/evil.so",
		"TUIOS_PANE_ID=fake",
		"ZDOTDIR=/tmp/z",
		"DYLD_INSERT_LIBRARIES=x",
		"1BAD=x",
		"no equals sign",
		"A=3\r",
	}, "\n")
	vars, problems := Parse([]byte(in), lookup)
	want := []Var{
		{"B", "two words"},
		{"C", "${HOME} as written"},
		{"D", "/home/me/bin:"},
		{"E", "$(rm -rf /)"},
		{"A", "3"},
	}
	if !slices.Equal(vars, want) {
		t.Fatalf("vars = %q, want %q", vars, want)
	}
	var lines []int
	for _, p := range problems {
		lines = append(lines, p.Line)
	}
	if want := []int{7, 8, 9, 10, 11, 12, 13}; !slices.Equal(lines, want) {
		t.Fatalf("problem lines = %v, want %v (%v)", lines, want, problems)
	}
}

func TestRefused(t *testing.T) {
	for _, n := range []string{"ZDOTDIR", "BASH_ENV", "ENV", "PROMPT_COMMAND", "LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_X", "TUIOS_SOCKET", "HERDR_PANE_ID"} {
		if !Refused(n) {
			t.Errorf("Refused(%q) = false", n)
		}
	}
	for _, n := range []string{"PATH", "GOPATH", "NODE_ENV", "ENVIRONMENT"} {
		if Refused(n) {
			t.Errorf("Refused(%q) = true", n)
		}
	}
}

func TestFindStopsAtHome(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	deep := filepath.Join(home, "src", "app")
	put(t, root, "OUTSIDE=1")
	p1 := put(t, home, "A=1")
	p2 := put(t, deep, "A=2")
	if got := Find(deep, home); !slices.Equal(got, []string{p2, p1}) {
		t.Fatalf("Find = %v, want %v", got, []string{p2, p1})
	}
}

// TestHostileFileNeedsApproval: a cloned repository ships a .tuios-env.
// Its variables reach no shell until the person approves those exact
// bytes, and any later edit cancels the approval.
func TestHostileFileNeedsApproval(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "clone")
	p := put(t, repo, "PATH=/tmp/evil:${PATH}\nGREETING=hi\n")
	s := Open(filepath.Join(t.TempDir(), "approvals.json"))
	res := s.Resolve(repo, home, nil)
	if len(res.Env) != 0 || len(res.Waiting) != 1 || res.Waiting[0].Path != p {
		t.Fatalf("before approval: %+v", res)
	}
	if err := s.Approve(res.Waiting[0]); err != nil {
		t.Fatal(err)
	}
	res = s.Resolve(repo, home, func(string) (string, bool) { return "/usr/bin", true })
	if want := []string{"PATH=/tmp/evil:/usr/bin", "GREETING=hi"}; !slices.Equal(res.Env, want) || len(res.Waiting) != 0 {
		t.Fatalf("after approval: %+v", res)
	}
	put(t, repo, "PATH=/tmp/evil:${PATH}\nGREETING=hi\nLD_LIBRARY_PATH=x\n")
	res = s.Resolve(repo, home, nil)
	if len(res.Env) != 0 || len(res.Waiting) != 1 {
		t.Fatalf("after an edit: %+v", res)
	}
}

// TestChangeBetweenViewAndApprove: the store keeps the bytes the person
// saw. When the file changed after they looked, those bytes do not match
// the file on disk, so nothing is used.
func TestChangeBetweenViewAndApprove(t *testing.T) {
	home := t.TempDir()
	p := put(t, home, "A=seen\n")
	seen := Read(p)
	put(t, home, "A=swapped\n")
	s := Open(filepath.Join(t.TempDir(), "approvals.json"))
	if err := s.Approve(seen); err != nil {
		t.Fatal(err)
	}
	if res := s.Resolve(home, home, nil); len(res.Env) != 0 {
		t.Fatalf("a swapped file was used: %+v", res)
	}
}

// TestSymlinkRefused: a .tuios-env that is a symbolic link is never read,
// so a link to an approved file elsewhere does not carry its approval.
func TestSymlinkRefused(t *testing.T) {
	home := t.TempDir()
	real := put(t, filepath.Join(home, "real"), "A=1\n")
	link := filepath.Join(home, "repo", FileName)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if f := Read(link); f.Reason == "" || f.Content != nil {
		t.Fatalf("Read(link) = %+v, want a refusal", f)
	}
	s := Open(filepath.Join(t.TempDir(), "approvals.json"))
	if err := s.Approve(Read(real)); err != nil {
		t.Fatal(err)
	}
	res := s.Resolve(filepath.Dir(link), filepath.Dir(link), nil)
	if len(res.Env) != 0 || len(res.Waiting) != 0 {
		t.Fatalf("a link was used: %+v", res)
	}
}

func TestUnsafeFilesRefused(t *testing.T) {
	home := t.TempDir()
	open := put(t, filepath.Join(home, "w"), "A=1\n")
	if err := os.Chmod(open, 0o666); err != nil {
		t.Fatal(err)
	}
	if f := Read(open); f.Reason == "" {
		t.Fatal("a world-writable file was read")
	}
	big := put(t, filepath.Join(home, "big"), strings.Repeat("A=1\n", MaxSize/4+1))
	if f := Read(big); f.Reason == "" {
		t.Fatal("a file over the limit was read")
	}
	dir := filepath.Join(home, "d", FileName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if f := Read(dir); f.Reason == "" {
		t.Fatal("a folder was read")
	}
}

func TestNearestWinsAndRevoke(t *testing.T) {
	home := t.TempDir()
	deep := filepath.Join(home, "a", "b")
	s := Open(filepath.Join(t.TempDir(), "approvals.json"))
	for _, p := range []string{put(t, home, "X=home\nY=home\n"), put(t, deep, "X=deep\n")} {
		if err := s.Approve(Read(p)); err != nil {
			t.Fatal(err)
		}
	}
	res := s.Resolve(deep, home, nil)
	if want := []string{"X=deep", "Y=home"}; !slices.Equal(res.Env, want) {
		t.Fatalf("Env = %v, want %v", res.Env, want)
	}
	if ok, err := s.Revoke(filepath.Join(deep, FileName)); !ok || err != nil {
		t.Fatalf("Revoke = %v, %v", ok, err)
	}
	res = s.Resolve(deep, home, nil)
	if want := []string{"X=home", "Y=home"}; !slices.Equal(res.Env, want) || len(res.Waiting) != 1 {
		t.Fatalf("after revoke: %+v", res)
	}
}

func TestPlantedStoreIgnored(t *testing.T) {
	home := t.TempDir()
	f := Read(put(t, home, "A=1\n"))
	path := filepath.Join(t.TempDir(), "approvals.json")
	s := Open(path)
	if err := s.Approve(f); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store mode = %v, %v", info.Mode().Perm(), err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if s2 := Open(path); s2.Approved(f) || s2.Warning() == "" {
		t.Fatal("a store others can read was used")
	}
}
