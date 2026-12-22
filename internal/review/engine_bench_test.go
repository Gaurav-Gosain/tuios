//go:build unix

package review

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type benchRepo struct {
	dir       string
	base      Base
	touchPath string
	touchOrig []byte
	touchTime time.Time
	files     int
}

var (
	largeRepoOnce sync.Once
	largeRepoData *benchRepo
	largeRepoErr  error
)

func getLargeBenchRepo(tb testing.TB) *benchRepo {
	tb.Helper()
	largeRepoOnce.Do(func() {
		largeRepoData, largeRepoErr = buildLargeBenchRepo()
		if largeRepoData != nil {
			dir := largeRepoData.dir
			testMainCleanup = append(testMainCleanup, func() { _ = os.RemoveAll(dir) })
		}
	})
	if largeRepoErr != nil {
		tb.Fatalf("build large bench repo: %v", largeRepoErr)
	}
	return largeRepoData
}

func runBenchGit(dir string, env []string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return nil
}

// buildLargeBenchRepo creates a deterministic git repository with 7910 changed
// files across 100 directories: modified, untracked, deleted, renamed, binary
// and large paged files. Every working file has its mtime backdated so cache
// reuse is not blocked by racyGap.
func buildLargeBenchRepo() (*benchRepo, error) {
	tmp, err := os.MkdirTemp("", "tuios-review-bench-")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	env := append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(tmp, "gitconfig"),
		"GIT_AUTHOR_NAME=tuios-test",
		"GIT_COMMITTER_NAME=tuios-test",
		"GIT_AUTHOR_EMAIL=tuios-test",
		"GIT_COMMITTER_EMAIL=tuios-test",
	)
	if err := runBenchGit(dir, env, "init", "-q", "-b", "main"); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}

	const (
		numDirs      = 100
		numModified  = 6200
		numUntracked = 1200
		numDeleted   = 400
		numRenamed   = 40
		numBinary    = 40
		numPaged     = 30
	)
	for d := range numDirs {
		if err := os.MkdirAll(filepath.Join(dir, fmt.Sprintf("pkg/d%02d", d)), 0o755); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}

	makeBody := func(seed, lines int, edited bool) []byte {
		var b bytes.Buffer
		b.Grow(lines * 42)
		fmt.Fprintf(&b, "package d%02d\n\nfunc F%d() int {\n", seed%numDirs, seed)
		for i := range lines {
			if edited && i%12 == 3 {
				fmt.Fprintf(&b, "\tv += %d // updated %d\n", i*3+seed, seed)
				continue
			}
			fmt.Fprintf(&b, "\tv += %d // line %d of file %d\n", i+seed, i, seed)
		}
		b.WriteString("\treturn v\n}\n")
		return b.Bytes()
	}

	writeFile := func(rel string, data []byte) error {
		return os.WriteFile(filepath.Join(dir, rel), data, 0o644)
	}

	// Base commit files: modified + deleted + renamed + binary + paged.
	for i := range numModified {
		rel := fmt.Sprintf("pkg/d%02d/mod_%04d.go", i%numDirs, i)
		if err := writeFile(rel, makeBody(i, 90+(i%40), false)); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	for i := range numDeleted {
		rel := fmt.Sprintf("pkg/d%02d/del_%04d.go", i%numDirs, i)
		if err := writeFile(rel, makeBody(10000+i, 60, false)); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	for i := range numRenamed {
		rel := fmt.Sprintf("pkg/d%02d/ren_old_%04d.go", i%numDirs, i)
		if err := writeFile(rel, makeBody(20000+i, 80, false)); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	for i := range numBinary {
		rel := fmt.Sprintf("pkg/d%02d/bin_%04d.dat", i%numDirs, i)
		buf := make([]byte, 512)
		buf[0], buf[1], buf[2] = 0x89, 0x00, byte(i)
		if err := writeFile(rel, buf); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	for i := range numPaged {
		rel := fmt.Sprintf("pkg/d%02d/big_%04d.go", i%numDirs, i)
		if err := writeFile(rel, makeBody(30000+i, 6000, false)); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}

	if err := runBenchGit(dir, env, "add", "-A"); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if err := runBenchGit(dir, env, "commit", "-q", "-m", "base"); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}

	// Apply working-tree changes totaling 7910 files.
	oldTime := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	setOld := func(rel string) error {
		return os.Chtimes(filepath.Join(dir, rel), oldTime, oldTime)
	}

	var touchOrig []byte
	touchRel := "pkg/d00/mod_0000.go"
	for i := range numModified {
		rel := fmt.Sprintf("pkg/d%02d/mod_%04d.go", i%numDirs, i)
		body := makeBody(i, 90+(i%40), true)
		if rel == touchRel {
			touchOrig = body
		}
		if err := writeFile(rel, body); err != nil || setOld(rel) != nil {
			_ = os.RemoveAll(tmp)
			return nil, fmt.Errorf("write %s: %w", rel, err)
		}
	}
	for i := range numUntracked {
		rel := fmt.Sprintf("pkg/d%02d/new_%04d.go", i%numDirs, i)
		if err := writeFile(rel, makeBody(40000+i, 50+(i%30), false)); err != nil || setOld(rel) != nil {
			_ = os.RemoveAll(tmp)
			return nil, fmt.Errorf("write %s: %w", rel, err)
		}
	}
	for i := range numDeleted {
		rel := fmt.Sprintf("pkg/d%02d/del_%04d.go", i%numDirs, i)
		if err := os.Remove(filepath.Join(dir, rel)); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	var renPaths []string
	for i := range numRenamed {
		oldRel := fmt.Sprintf("pkg/d%02d/ren_old_%04d.go", i%numDirs, i)
		newRel := fmt.Sprintf("pkg/d%02d/ren_new_%04d.go", i%numDirs, i)
		if err := os.Rename(filepath.Join(dir, oldRel), filepath.Join(dir, newRel)); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
		if err := writeFile(newRel, makeBody(20000+i, 80, true)); err != nil || setOld(newRel) != nil {
			_ = os.RemoveAll(tmp)
			return nil, fmt.Errorf("write %s: %w", newRel, err)
		}
		renPaths = append(renPaths, oldRel, newRel)
	}
	if err := runBenchGit(dir, env, append([]string{"add", "-A", "--"}, renPaths...)...); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	for i := range numBinary {
		rel := fmt.Sprintf("pkg/d%02d/bin_%04d.dat", i%numDirs, i)
		buf := make([]byte, 512)
		buf[0], buf[1], buf[2], buf[3] = 0x89, 0x00, byte(i), 0xff
		if err := writeFile(rel, buf); err != nil || setOld(rel) != nil {
			_ = os.RemoveAll(tmp)
			return nil, fmt.Errorf("write %s: %w", rel, err)
		}
	}
	for i := range numPaged {
		rel := fmt.Sprintf("pkg/d%02d/big_%04d.go", i%numDirs, i)
		var b bytes.Buffer
		b.Grow(6000 * 44)
		fmt.Fprintf(&b, "package d%02d\n\nfunc F%d() int {\n", (30000+i)%numDirs, 30000+i)
		for l := range 6000 {
			if l%2 == 0 {
				fmt.Fprintf(&b, "\tv += %d // changed %d\n", l*2+i, i)
			} else {
				fmt.Fprintf(&b, "\tv += %d // line %d of file %d\n", l+30000+i, l, 30000+i)
			}
		}
		b.WriteString("\treturn v\n}\n")
		if err := writeFile(rel, b.Bytes()); err != nil || setOld(rel) != nil {
			_ = os.RemoveAll(tmp)
			return nil, fmt.Errorf("write %s: %w", rel, err)
		}
	}

	ctx := context.Background()
	base, err := ResolveBase(ctx, dir, "", "", true)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	return &benchRepo{
		dir:       dir,
		base:      base,
		touchPath: filepath.Join(dir, touchRel),
		touchOrig: touchOrig,
		touchTime: oldTime,
		files:     numModified + numUntracked + numDeleted + numRenamed + numBinary + numPaged,
	}, nil
}

func BenchmarkReviewLarge(b *testing.B) {
	r := getLargeBenchRepo(b)
	ctx := context.Background()
	baseOpt := Options{
		Dir:          r.dir,
		Base:         r.base,
		Context:      3,
		MaxUntracked: 1 << 20,
		Paged:        true,
	}

	b.Run("Open", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			opt := baseOpt
			opt.Engine = NewEngine()
			d, err := Build(ctx, opt)
			if err != nil {
				b.Fatal(err)
			}
			if len(d.Files) != r.files {
				b.Fatalf("got %d files, want %d", len(d.Files), r.files)
			}
		}
	})

	b.Run("Warm", func(b *testing.B) {
		opt := baseOpt
		opt.Engine = NewEngine()
		if _, err := Build(ctx, opt); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			d, err := Build(ctx, opt)
			if err != nil {
				b.Fatal(err)
			}
			if len(d.Files) != r.files {
				b.Fatalf("got %d files, want %d", len(d.Files), r.files)
			}
		}
	})

	b.Run("Refresh", func(b *testing.B) {
		opt := baseOpt
		opt.Engine = NewEngine()
		if _, err := Build(ctx, opt); err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() {
			_ = os.WriteFile(r.touchPath, r.touchOrig, 0o644)
			_ = os.Chtimes(r.touchPath, r.touchTime, r.touchTime)
		})
		b.ReportAllocs()
		b.ResetTimer()
		i := 0
		for b.Loop() {
			b.StopTimer()
			i++
			var buf bytes.Buffer
			buf.Write(r.touchOrig)
			buf.WriteString("// refresh ")
			buf.WriteString(strconv.Itoa(i))
			buf.WriteByte('\n')
			if err := os.WriteFile(r.touchPath, buf.Bytes(), 0o644); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
			d, err := Build(ctx, opt)
			if err != nil {
				b.Fatal(err)
			}
			if len(d.Files) != r.files {
				b.Fatalf("got %d files, want %d", len(d.Files), r.files)
			}
		}
	})
}
