package lint

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const appModule = "github.com/Gaurav-Gosain/tuios"

var (
	workUse     = regexp.MustCompile(`(?m)^\s*(?:use\s+)?(\.[^\s()]*)\s*$`)
	goModLine   = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	justTest    = regexp.MustCompile(`(?m)^test \*args:\n(.*)$`)
	justPattern = regexp.MustCompile(`\./(?:([^\s]+)/)?\.\.\.`)
	checkList   = regexp.MustCompile(`(?m)^modules=\(([^)]*)\)`)
	libReplace  = regexp.MustCompile(`(?m)^\s*(?:replace\s+)?(tuios\.dev/\S+)(?:\s+\S+)?\s+=>`)
)

func workModules(work string) []string {
	var mods []string
	for _, m := range workUse.FindAllStringSubmatch(work, -1) {
		dir := path.Clean(m[1])
		mods = append(mods, dir)
	}
	slices.Sort(mods)
	return mods
}

func moduleListProblems(work, justfile, check string) []string {
	mods := workModules(work)
	var problems []string
	var tested []string
	if m := justTest.FindStringSubmatch(justfile); m != nil {
		for _, p := range justPattern.FindAllStringSubmatch(m[1], -1) {
			dir := p[1]
			if dir == "" {
				dir = "."
			}
			tested = append(tested, dir)
		}
	} else {
		problems = append(problems, "justfile: no test recipe")
	}
	var checked []string
	if m := checkList.FindStringSubmatch(check); m != nil {
		checked = strings.Fields(m[1])
	} else {
		problems = append(problems, "scripts/check.sh: no modules=(...) line")
	}
	for _, mod := range mods {
		if mod != "e2e/tui" && !slices.Contains(tested, mod) {
			problems = append(problems, "justfile: the test recipe does not run "+mod+": add ./"+strings.TrimPrefix(mod+"/...", "./"))
		}
		if !slices.Contains(checked, mod) {
			problems = append(problems, "scripts/check.sh: modules=(...) does not name "+mod+": add it")
		}
	}
	for _, dir := range tested {
		if !slices.Contains(mods, dir) {
			problems = append(problems, "justfile: the test recipe runs "+dir+", which go.work does not use")
		}
	}
	for _, dir := range checked {
		if !slices.Contains(mods, dir) {
			problems = append(problems, "scripts/check.sh: modules=(...) names "+dir+", which go.work does not use")
		}
	}
	return problems
}

// TestEveryModuleIsTestedAndChecked is the module list lint. go.work names
// every module of the repository, and two lists name them again by hand: the
// justfile's test recipe and the check gate's modules. A module missing from
// one is a module whose tests or checks never run on a developer's machine.
// The test recipe leaves out e2e/tui, which has its own recipe.
//
// It fails on a missing or extra module; see TestModuleListLintCatchesEachForm.
func TestEveryModuleIsTestedAndChecked(t *testing.T) {
	root := repoRoot(t)
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	work := read("go.work")
	if n := len(workModules(work)); n < 10 {
		t.Fatalf("found %d modules in go.work, want every one", n)
	}
	for _, p := range moduleListProblems(work, read("justfile"), read("scripts/check.sh")) {
		t.Error(p)
	}
}

// TestModuleListLintCatchesEachForm is the negative control of the module
// list lint: a module the test recipe or the check gate leaves out, and a
// folder they name that go.work does not use.
func TestModuleListLintCatchesEachForm(t *testing.T) {
	work := "go 1.27\n\nuse (\n\t.\n\t./e2e/tui\n\t./vt\n\t./tml\n)\n\nreplace tuios.dev/vt v1 => ./vt\n"
	if got := workModules(work); !slices.Equal(got, []string{".", "e2e/tui", "tml", "vt"}) {
		t.Fatalf("workModules = %v", got)
	}
	just := "test *args:\n    go test ./... ./vt/... ./old/... -timeout 20m\n"
	check := "modules=(. e2e/tui vt)\n"
	got := moduleListProblems(work, just, check)
	want := []string{
		"justfile: the test recipe does not run tml: add ./tml/...",
		"scripts/check.sh: modules=(...) does not name tml: add it",
		"justfile: the test recipe runs old, which go.work does not use",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the lint found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := moduleListProblems(work, "test *args:\n    go test ./... ./vt/... ./tml/...\n", "modules=(. e2e/tui vt tml)\n"); len(got) != 0 {
		t.Fatalf("a whole list fails: %v", got)
	}
}

func libraryImportProblems(t *testing.T, fsys fs.FS, dir string) []string {
	t.Helper()
	var problems []string
	gomod, err := fs.ReadFile(fsys, path.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?m)^\s*(?:require\s+)?` + regexp.QuoteMeta(appModule) + `\s`).Match(gomod) {
		problems = append(problems, path.Join(dir, "go.mod")+" requires "+appModule)
	}
	err = fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && d.Name() == "testdata" {
				return fs.SkipDir
			}
			if _, err := fs.Stat(fsys, path.Join(p, "go.mod")); err == nil && p != dir {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, src, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if ip := strings.Trim(imp.Path.Value, "\""); ip == appModule || strings.HasPrefix(ip, appModule+"/") {
				problems = append(problems, p+" imports "+ip)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

// TestLibrariesStandAlone is the library lint. A library folder is a module
// published under tuios.dev, and go install of a tagged tuios resolves it by
// its pin alone, without go.work. So a library imports no package of the app,
// and no go.mod of the app replaces a library: a replace works in this
// checkout and breaks every install.
//
// It fails on each form; see TestLibraryLintCatchesEachForm.
func TestLibrariesStandAlone(t *testing.T) {
	root := repoRoot(t)
	fsys := os.DirFS(root)
	work, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		t.Fatal(err)
	}
	libraries := 0
	for _, dir := range workModules(string(work)) {
		gomod, err := os.ReadFile(filepath.Join(root, dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if m := goModLine.FindSubmatch(gomod); m == nil || !strings.HasPrefix(string(m[1]), "tuios.dev/") {
			for _, r := range libReplace.FindAllSubmatch(gomod, -1) {
				t.Errorf("%s/go.mod replaces %s: remove the replace. go.work points the workspace at the folder, and scripts/library-pins.sh sync moves the pin", dir, r[1])
			}
			continue
		}
		libraries++
		for _, p := range libraryImportProblems(t, fsys, dir) {
			t.Errorf("%s: a library imports nothing from the app. Move the code into the library, or keep it in the app", p)
		}
	}
	if libraries < 8 {
		t.Fatalf("found %d libraries in go.work, want every tuios.dev module", libraries)
	}
}

// TestLibraryLintCatchesEachForm is the negative control of the library lint:
// an import of the app root, an import of an app package, a go.mod that
// requires the app, and a go.mod replace of a library.
func TestLibraryLintCatchesEachForm(t *testing.T) {
	fsys := fstest.MapFS{
		"lib/go.mod":        {Data: []byte("module tuios.dev/lib\n\nrequire (\n\t" + appModule + " v0.0.0\n)\n")},
		"lib/a.go":          {Data: []byte("package lib\n\nimport \"" + appModule + "/internal/config\"\n")},
		"lib/b_test.go":     {Data: []byte("package lib\n\nimport x \"" + appModule + "\"\n")},
		"lib/c.go":          {Data: []byte("package lib\n\nimport \"" + appModule + "x/other\"\n")},
		"lib/testdata/d.go": {Data: []byte("package d\n\nimport \"" + appModule + "\"\n")},
		"lib/nested/go.mod": {Data: []byte("module other\n")},
		"lib/nested/e.go":   {Data: []byte("package e\n\nimport \"" + appModule + "\"\n")},
	}
	got := libraryImportProblems(t, fsys, "lib")
	want := []string{
		"lib/go.mod requires " + appModule,
		"lib/a.go imports " + appModule + "/internal/config",
		"lib/b_test.go imports " + appModule,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the lint found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	gomod := "module " + appModule + "\n\nreplace tuios.dev/vt v0.1.0 => ./vt\n\nreplace (\n\ttuios.dev/tml => ../tml\n)\n\nreplace " + appModule + " => ../..\n"
	var replaced []string
	for _, r := range libReplace.FindAllStringSubmatch(gomod, -1) {
		replaced = append(replaced, r[1])
	}
	if !slices.Equal(replaced, []string{"tuios.dev/vt", "tuios.dev/tml"}) {
		t.Fatalf("the replace lint found %v, want tuios.dev/vt and tuios.dev/tml", replaced)
	}
}
