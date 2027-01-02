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
		{"defer x.Close()", "close_1 := x.Close; defer close_1()"},
		{"defer a.Close(); defer b.close()", "close_1 := a.Close; defer close_1(); close_2 := b.close; defer close_2()"},
		{"defer func() { _ = x.Close() }()", "lit_close_1 := x.Close; defer lit_close_1()"},
		{"defer func() { _ = a.Close() }(); defer func() { _ = b.close() }()", "lit_close_1 := a.Close; defer lit_close_1(); lit_close_2 := b.close; defer lit_close_2()"},
		{"defer x.Done()", "defer_1 := x.Done; defer defer_1()"},
	} {
		testRewrite(t, tt.in, tt.want)
	}
	for _, body := range []string{
		"defer get().mu.Unlock()", "defer xs[i].Unlock()", "defer (*m).Unlock()",
		"defer x.mu.Unlock(1)", "defer x.Flush()", "defer /* keep */ x.mu.Unlock()",
		"defer x.mu.\nUnlock()", "L: defer x.mu.Unlock()", "goto L; defer x.mu.Unlock(); L: return",
		"for { defer x.mu.Unlock() }", "for range xs { defer x.mu.Unlock() }",
		"unlock := x.mu.Unlock; defer x.mu.Unlock()", "defer x.mu.Unlock(); unlock()",
		"defer tick.Stop(); go func(){ stop_tick() }()", "if x := other; ok { defer x.mu.Unlock() }",
		"f := func(x T) { defer x.mu.Unlock() }; f(x)",
		"defer func() { _ = x.Close() }(); x = y",
		"defer func() { if x != nil { _ = x.Close() } }()",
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
	if !bytes.Contains(read(t, filepath.Join(out, "cmd", "tuios", "main.go.src")), []byte("defer unlock()")) {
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
	const methPat = `([\pL\pN_.]+\.(?:R?Unlock(?:IO)?|Stop|Close|close|Done|Recover|leave|remove|cockpitTouch|reviewMoved|bump))`
	const varPat = `(?:unlock\d*|stop_[\pL\pN_]+|close_\d+|defer_\d+)`
	undoLit := regexp.MustCompile(`lit_` + varPat + ` := ` + methPat + `; defer lit_` + varPat + `\(\)`)
	undoCall := regexp.MustCompile(`call_` + varPat + ` := ` + methPat + `; defer call_` + varPat + `\(\)`)
	undoDirect := regexp.MustCompile(varPat + ` := ` + methPat + `; defer ` + varPat + `\(\)`)
	undoError := regexp.MustCompile(`errfmt\.Errorf[1-4]\(`)
	firstCopies := make(map[string][]byte)
	for src, dst := range overlay.Replace {
		old, new := read(t, src), read(t, dst)
		firstCopies[dst] = new
		rev := undoAppend(t, src, new)
		rev = undoObjects(t, src, rev)
		rev = undoFmt(rev)
		rev = undoPrint(t, src, rev)
		rev = undoError.ReplaceAll(rev, []byte("errfmt.Errorf("))
		rev = undoLit.ReplaceAll(rev, []byte("defer func() { _ = $1() }()"))
		rev = undoCall.ReplaceAll(rev, []byte("defer func() { $1() }()"))
		rev = undoDirect.ReplaceAll(rev, []byte("defer $1()"))
		if bytes.Equal(old, new) || !bytes.Equal(old, rev) {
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

func TestCloseSemantics(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cmd", "tuios")
	for _, sub := range []string{dir, filepath.Join(root, "internal"), filepath.Join(root, "pkg")} {
		if err := os.MkdirAll(sub, 0755); err != nil {
			t.Fatal(err)
		}
	}
	const src = `package main

import (
	"fmt"
	"io"
)

type closer struct {
	name string
	log  *[]string
}

func (c *closer) Close() error {
	if c == nil {
		fmt.Println("nil-safe-close")
		return nil
	}
	*c.log = append(*c.log, c.name)
	return nil
}

type panicCloser struct {
	x int
}

func (c *panicCloser) Close() error {
	c.x = 1
	return nil
}

func panicBetween() (closed []string, recovered any) {
	defer func() { recovered = recover() }()
	a := &closer{name: "a", log: &closed}
	b := &closer{name: "b", log: &closed}
	defer a.Close()
	if len(closed) == 0 {
		panic("mid")
	}
	defer b.Close()
	return closed, nil
}

func panicAfterTwo() (closed []string, recovered any) {
	defer func() { recovered = recover() }()
	a := &closer{name: "a", log: &closed}
	b := &closer{name: "b", log: &closed}
	defer a.Close()
	defer b.Close()
	panic("after")
}

func nilPtrSafe() (step string, recovered any) {
	defer func() { recovered = recover() }()
	var c *closer
	defer c.Close()
	step = "after-defer"
	return step, nil
}

func nilPtrPanic() (step string, recovered any) {
	defer func() { recovered = recover() }()
	var c *panicCloser
	defer c.Close()
	step = "after-defer"
	return step, nil
}

func nilIface() (step string, recovered any) {
	defer func() { recovered = recover() }()
	var c io.Closer
	defer c.Close()
	step = "after-defer"
	return step, nil
}

func main() {
	c1, r1 := panicBetween()
	fmt.Printf("between:%v:%v\n", c1, r1)
	c2, r2 := panicAfterTwo()
	fmt.Printf("after2:%v:%v\n", c2, r2)
	s3, r3 := nilPtrSafe()
	fmt.Printf("nilPtrSafe:%s:%v\n", s3, r3 != nil)
	s4, r4 := nilPtrPanic()
	fmt.Printf("nilPtrPanic:%s:%v\n", s4, r4 != nil)
	s5, r5 := nilIface()
	fmt.Printf("nilIface:%s:%v\n", s5, r5 != nil)
}
`
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	overlay, err := generate(root, outDir)
	if err != nil {
		t.Fatal(err)
	}
	rewritten := read(t, filepath.Join(outDir, "cmd", "tuios", "main.go.src"))
	if !bytes.Contains(rewritten, []byte("close_1 := a.Close; defer close_1()")) {
		t.Fatalf("missing close_1 rewrite:\n%s", rewritten)
	}
	runWith := func(extra ...string) string {
		bin := filepath.Join(t.TempDir(), "prog")
		args := append([]string{"build"}, extra...)
		args = append(args, "-o", bin, ".")
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GO111MODULE=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %v: %v\n%s", extra, err, out)
		}
		out, err := exec.Command(bin).CombinedOutput()
		if err != nil {
			t.Fatalf("run %v: %v\n%s", extra, err, out)
		}
		return string(out)
	}
	want := runWith()
	got := runWith("-overlay=" + overlay)
	if got != want {
		t.Fatalf("overlay behavior differs:\nwant:\n%s\ngot:\n%s", want, got)
	}
	t.Logf("matched:\n%s", got)
}
