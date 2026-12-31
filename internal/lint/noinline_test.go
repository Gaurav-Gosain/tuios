package lint

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	buildsTuios   = regexp.MustCompile(`(?s)\bgo (build|install)\b.*\./cmd/tuios(\s|$|["')])`)
	goBuildsTuios = regexp.MustCompile(`"build".*"\./cmd/tuios"`)
)

// TestEveryTuiosBuildReadsTheNoinlineList is the one-list rule for the
// release flags. A shipped tuios is built with inlining off in the packages
// scripts/noinline-packages.txt lists, which takes about 1 MB off the binary
// (docs/perf.md, "Binary size budget"). Go has no file that carries build
// flags, so each build path has to read the list itself: a shell line through
// scripts/goflags.sh, GoReleaser through TUIOS_GOFLAGS, the Nix package and Go
// code through the file. A build path that skips it builds a binary of
// another size, and a binary-size job that skips it measures one nobody ships.
//
// A build that only checks the code compiles, and ships nothing, carries
// tuios:allow-build and its reason on the line.
func TestEveryTuiosBuildReadsTheNoinlineList(t *testing.T) {
	root := repoRoot(t)
	read := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			n := d.Name()
			if rel == "docs" || n == "node_modules" || n == "testdata" || n == "vendor" ||
				rel != "." && strings.HasPrefix(n, ".") && n != ".github" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		switch {
		case name == ".goreleaser.yml" || name == "tuios.nix":
			return nil
		case strings.HasSuffix(name, ".go"):
			if !strings.HasPrefix(rel, "internal/lint/") {
				checkGoBuilds(t, rel, read(rel))
			}
		case name == "justfile" || name == "Dockerfile" || path.Ext(name) == ".sh" ||
			path.Ext(name) == ".yml" || path.Ext(name) == ".yaml":
			checkShellBuilds(t, rel, read(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	linkFlags := func(goos, goarch string) string {
		cmd := exec.Command("sh", "scripts/ldflags.sh")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("scripts/ldflags.sh for %s/%s: %v", goos, goarch, err)
		}
		return strings.TrimSpace(string(out))
	}
	amd64Link := linkFlags("linux", "amd64")
	darwinLink := linkFlags("darwin", "amd64")
	if amd64Link == "" || darwinLink == "" {
		t.Fatal("scripts/ldflags.sh prints nothing for amd64; the .goreleaser.yml check below assumes one flag")
	}
	for _, goarch := range []string{"arm64", "arm", "386"} {
		if got := linkFlags("linux", goarch); got != "" {
			t.Errorf("scripts/ldflags.sh prints %q for %s, and .goreleaser.yml adds the flags only on amd64", got, goarch)
		}
	}

	if !strings.Contains(read(".goreleaser.yml"), "    - go run ./scripts/deferoverlay\n") {
		t.Error("GoReleaser must generate the overlay before it builds tuios")
	}
	builds := 0
	for block := range strings.SplitSeq(read(".goreleaser.yml"), "\n  - id: ") {
		if !strings.Contains(block, "main: ./cmd/tuios\n") {
			continue
		}
		builds++
		id, _, _ := strings.Cut(block, "\n")
		if !strings.Contains(block, "- GOFLAGS={{ .Env.TUIOS_GOFLAGS }}") {
			t.Errorf(".goreleaser.yml: build %s has no GOFLAGS={{ .Env.TUIOS_GOFLAGS }} in its env", id)
		}
		if !strings.Contains(block, "- -overlay=.dev/overlay/overlay.json") {
			t.Errorf(".goreleaser.yml: build %s does not use the defer overlay", id)
		}
		flags := amd64Link
		if id == "tuios" {
			flags = `{{ if eq .Os "darwin" }}` + darwinLink + "{{ else }}" + amd64Link + "{{ end }}"
		}
		if want := "- '{{ if eq .Arch \"amd64\" }}" + flags + "{{ end }}'"; !strings.Contains(block, want) {
			t.Errorf(".goreleaser.yml: build %s has no %s in its ldflags, the flags scripts/ldflags.sh prints for amd64", id, want)
		}
	}
	if builds == 0 {
		t.Error(".goreleaser.yml: no build of ./cmd/tuios found; the check no longer reads the file right")
	}
	if !strings.Contains(read(".github/workflows/release.yml"), `TUIOS_GOFLAGS=$(scripts/goflags.sh)`) {
		t.Error(`release.yml does not set TUIOS_GOFLAGS=$(scripts/goflags.sh) for GoReleaser`)
	}
	if nix := read("tuios.nix"); !strings.Contains(nix, "./scripts/noinline-packages.txt") && !strings.Contains(nix, "tuios:allow-build ") {
		t.Error("tuios.nix does not build its GOFLAGS from ./scripts/noinline-packages.txt, and has no tuios:allow-build with the reason")
	}

	list := exec.Command("go", "list", "-buildvcs=false", "-deps", "./cmd/tuios")
	list.Dir = root
	list.Env = append(os.Environ(), "GOOS=linux")
	deps, err := list.Output()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/tuios: %v", err)
	}
	linked := strings.Fields(string(deps))
	for line := range strings.Lines(read("scripts/noinline-packages.txt")) {
		line, _, _ = strings.Cut(line, "#")
		pattern := strings.TrimSpace(line)
		if pattern == "" {
			continue
		}
		if !matchesAny(pattern, linked) {
			t.Errorf("scripts/noinline-packages.txt: %s matches no package tuios links", pattern)
		}
	}
}

func matchesAny(pattern string, pkgs []string) bool {
	prefix, tree := strings.CutSuffix(pattern, "/...")
	for _, p := range pkgs {
		if p == prefix || tree && strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

func checkShellBuilds(t *testing.T, rel, text string) {
	t.Helper()
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		start := i
		cmd := lines[i]
		for strings.HasSuffix(strings.TrimRight(cmd, " \t"), `\`) && i+1 < len(lines) {
			i++
			cmd += "\n" + lines[i]
		}
		first, _, _ := strings.Cut(strings.TrimSpace(cmd), " ")
		if first == "#" || first == "echo" || first == "printf" || !buildsTuios.MatchString(cmd) ||
			strings.Contains(cmd, "tuios:allow-build ") {
			continue
		}
		if !strings.Contains(cmd, "-overlay=.dev/overlay/overlay.json") ||
			!strings.Contains(text, "go run ./scripts/deferoverlay") {
			t.Errorf("%s:%d: build must generate and use the defer overlay", rel, start+1)
		}
		if !strings.Contains(cmd, "scripts/goflags.sh") {
			t.Errorf(`%s:%d: builds ./cmd/tuios without GOFLAGS="$(scripts/goflags.sh)"`, rel, start+1)
		}
		if strings.Contains(cmd, "-ldflags") && !strings.Contains(cmd, "scripts/ldflags.sh") {
			t.Errorf(`%s:%d: builds ./cmd/tuios with its own -ldflags and without $(scripts/ldflags.sh) in them`, rel, start+1)
		}
	}
}

func checkGoBuilds(t *testing.T, rel, text string) {
	t.Helper()
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if !goBuildsTuios.MatchString(line) || strings.Contains(line, "tuios:allow-build ") {
			continue
		}
		start, end := i, i
		for start > 0 && !strings.HasPrefix(lines[start], "func ") {
			start--
		}
		for end < len(lines)-1 && lines[end] != "}" {
			end++
		}
		block := strings.Join(lines[start:end+1], "\n")
		if !strings.Contains(block, "NoinlineGoFlags(") {
			t.Errorf("%s:%d: builds ./cmd/tuios without the noinline list: use hostsync.NoinlineGoFlags, or goBuild in e2e/tui", rel, i+1)
		}
		if strings.Contains(block, "-ldflags") && !strings.Contains(block, "LinkFlags(") {
			t.Errorf("%s:%d: builds ./cmd/tuios with its own -ldflags and without hostsync.LinkFlags", rel, i+1)
		}
	}
}
