package lint

import (
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var generatesArchive = regexp.MustCompile(`(?m)^//go:generate go run (?:\./)?(gen_\w+\.go)$`)

// TestPackedTablesMatchTheirSource holds the tables that the binary embeds as
// a gzip archive to the source a person edits. An edit of the source with no
// go generate after it ships the old table, and nothing else notices.
//
// It takes each package with a "go:generate go run gen_NAME.go" line, runs
// that generator in a temporary folder that holds the package's data files,
// and compares each archive that comes out with the committed one. It compares
// the unpacked bytes, because another Go release may pack them another way.
func TestPackedTablesMatchTheirSource(t *testing.T) {
	root := repoRoot(t)
	ran := 0
	for _, dir := range []string{"cmd/tuios", "glint", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range generatesArchive.FindAllSubmatch(src, -1) {
				ran++
				pkg, gen := filepath.Dir(p), string(m[1])
				rel, _ := filepath.Rel(root, filepath.Join(pkg, gen))
				t.Run(filepath.ToSlash(rel), func(t *testing.T) { checkArchives(t, pkg, gen) })
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if ran < 6 {
		t.Fatalf("found %d archive generators, want the six of cmd/tuios, glint, config, session and theme", ran)
	}
}

func checkArchives(t *testing.T, pkg, gen string) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "gen")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, gen)
	build.Dir = pkg
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", gen, err, out)
	}
	work := filepath.Join(tmp, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(pkg)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type().IsRegular() && filepath.Ext(e.Name()) == ".json" {
			data, err := os.ReadFile(filepath.Join(pkg, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(work, e.Name()), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := exec.Command(bin)
	run.Dir = work
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("run %s: %v\n%s", gen, err, out)
	}
	madeGz, err := filepath.Glob(filepath.Join(work, "*.gz"))
	if err != nil {
		t.Fatal(err)
	}
	madeBz, err := filepath.Glob(filepath.Join(work, "*.bz2"))
	if err != nil {
		t.Fatal(err)
	}
	made := append(madeGz, madeBz...)
	if len(made) == 0 {
		t.Fatalf("%s wrote no archive in the folder it runs in", gen)
	}
	for _, path := range made {
		name := filepath.Base(path)
		if !bytes.Equal(unpack(t, path), unpack(t, filepath.Join(pkg, name))) {
			t.Errorf("%s is not what its source gives: run go generate in %s and commit the archive", name, filepath.Base(pkg))
		}
	}
}

func unpack(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var r io.Reader
	if strings.HasSuffix(path, ".bz2") {
		r = bzip2.NewReader(f)
	} else {
		zr, err := gzip.NewReader(f)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		r = zr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return data
}
