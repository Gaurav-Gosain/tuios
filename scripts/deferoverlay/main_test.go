package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestRewrite(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"defer x.mu.Unlock() // release", "unlock := x.mu.Unlock; defer unlock() // release"},
		{"defer m.RUnlock()", "unlock := m.RUnlock; defer unlock()"},
		{"defer w.RUnlockIO()", "unlock := w.RUnlockIO; defer unlock()"},
		{"defer tick.Stop()", "stop_tick := tick.Stop; defer stop_tick()"},
		{"defer a.Stop(); defer b.Stop()", "stop_a := a.Stop; defer stop_a(); stop_b := b.Stop; defer stop_b()"},
		{"defer a.Unlock(); defer b.Unlock(); unlock2()", "unlock := a.Unlock; defer unlock(); defer b.Unlock(); unlock2()"},
		{"defer x.mu.Unlock(); defer y.mu.Unlock()", "unlock := x.mu.Unlock; defer unlock(); unlock2 := y.mu.Unlock; defer unlock2()"},
	} {
		testRewrite(t, tt.in, tt.want)
	}
	for _, body := range []string{
		"defer get().mu.Unlock()", "defer xs[i].Unlock()", "defer (*m).Unlock()",
		"defer x.mu.Unlock(1)", "defer x.Close()", "defer /* keep */ x.mu.Unlock()",
		"defer x.mu.\nUnlock()", "L: defer x.mu.Unlock()", "goto L; defer x.mu.Unlock(); L: return",
		"for { defer x.mu.Unlock() }", "for range xs { defer x.mu.Unlock() }",
		"unlock := x.mu.Unlock; defer x.mu.Unlock()", "defer x.mu.Unlock(); unlock()",
		"defer tick.Stop(); go func(){ stop_tick() }()", "if x := other; ok { defer x.mu.Unlock() }",
		"f := func(x T) { defer x.mu.Unlock() }; f(x)",
	} {
		testRewrite(t, body, body)
	}
}

func testRewrite(t *testing.T, in, want string) {
	t.Helper()
	const prefix = "package p\r\nfunc f(x T) { "
	const suffix = "\r\n}\r\n"
	got, err := rewrite("x.go", []byte(prefix+in+suffix))
	if err != nil || string(got) != prefix+want+suffix {
		t.Errorf("rewrite(%q) = %q, %v, want %q", in, got, err, want)
	}
}

func TestStackLineAndCache(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cmd", "tuios")
	for _, sub := range []string{dir, filepath.Join(root, "internal"), filepath.Join(root, "pkg")} {
		if err := os.MkdirAll(sub, 0755); err != nil {
			t.Fatal(err)
		}
	}
	const src = `package main
import "sync"
func main() {
	var x *struct{ mu sync.Mutex }
	defer x.mu.Unlock()
}
`
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	overlay, err := generate(root, out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(read(t, filepath.Join(out, "cmd", "tuios", "main.go")), []byte("defer unlock()")) {
		t.Fatal("missing rewrite")
	}
	bin := filepath.Join(root, "panic.exe")
	build := func() []byte {
		cmd := exec.Command("go", "build", "-x", "-overlay="+overlay, "-o", bin, ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GO111MODULE=off")
		log, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("build failed: %v\n%s", err, log)
		}
		return log
	}
	build()
	if _, err := generate(root, out); err != nil {
		t.Fatal(err)
	}
	if log := build(); regexp.MustCompile(`[/\\](compile|link)(\.exe)? `).Match(log) {
		t.Fatalf("the second build missed the cache:\n%s", log)
	}
	trace, err := exec.Command(bin).CombinedOutput()
	if err == nil || !bytes.Contains(trace, []byte("main.go:5")) || !bytes.Contains(trace, []byte("main.main()")) ||
		bytes.Contains(trace, []byte(filepath.ToSlash(out))) {
		t.Fatalf("want a panic on the defer line, got %v\n%s", err, trace)
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTreeRoundTrip(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, err := generate(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	first := read(t, path)
	var overlay struct{ Replace map[string]string }
	if err := json.Unmarshal(first, &overlay); err != nil || len(overlay.Replace) == 0 {
		t.Fatalf("invalid or empty overlay: %v", err)
	}
	undo := regexp.MustCompile(`(unlock\d*|stop_[\pL\pN_]+) := ([\pL\pN_.]+\.(?:R?Unlock(?:IO)?|Stop)); defer (unlock\d*|stop_[\pL\pN_]+)\(\)`)
	firstCopies := make(map[string][]byte)
	for src, dst := range overlay.Replace {
		old, new := read(t, src), read(t, dst)
		firstCopies[dst] = new
		if bytes.Equal(old, new) || !bytes.Equal(old, undo.ReplaceAll(new, []byte("defer $2()"))) {
			t.Fatalf("%s did not round-trip", src)
		}
		if strings.HasSuffix(src, "_test.go") {
			t.Fatalf("rewrote test %s", src)
		}
	}
	if _, err := generate(root, dir); err != nil || !bytes.Equal(first, read(t, path)) {
		t.Fatalf("overlay changed on a second run: %v", err)
	}
	for dst, want := range firstCopies {
		if !bytes.Equal(read(t, dst), want) {
			t.Fatalf("%s changed on a second run", dst)
		}
	}
	t.Logf("reversed %d files", len(overlay.Replace))
}
