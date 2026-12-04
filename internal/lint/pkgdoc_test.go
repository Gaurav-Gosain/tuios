package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

var pkgDocDirs = []string{"internal", "cmd", "pkg"}

// TestEveryPackageHasADocComment is the package comment lint. A package's doc
// comment is the one place that says what the package owns: go doc and go
// list print it, so it replaces a hand-kept map of the tree. Every package
// under internal/, cmd/ and pkg/ has one, in any of its non-test files.
//
// It fails on a package with none; see TestPackageDocLintCatchesAMissingDoc.
func TestEveryPackageHasADocComment(t *testing.T) {
	root := os.DirFS(repoRoot(t))
	var missing []string
	for _, dir := range pkgDocDirs {
		if _, err := fs.Stat(root, dir); err != nil {
			continue
		}
		missing = append(missing, packagesWithoutDoc(t, root, dir)...)
	}
	for _, dir := range missing {
		t.Errorf("%s: the package has no doc comment. Add a doc.go with \"// Package NAME ...\" that says what the package owns", dir)
	}
}

// TestPackageDocLintCatchesAMissingDoc is the negative control: a package with
// a doc comment in one file passes, a package with none fails, and test files,
// testdata and go:build ignore files do not count.
func TestPackageDocLintCatchesAMissingDoc(t *testing.T) {
	fsys := fstest.MapFS{
		"internal/good/a.go":           {Data: []byte("package good\n")},
		"internal/good/b.go":           {Data: []byte("// Package good is fine.\npackage good\n")},
		"internal/bad/a.go":            {Data: []byte("package bad\n")},
		"internal/bad/a_test.go":       {Data: []byte("// Package bad is not documented here.\npackage bad\n")},
		"internal/bad/gen.go":          {Data: []byte("//go:build ignore\n\n// Package main generates.\npackage main\n")},
		"internal/bad/testdata/x/x.go": {Data: []byte("package x\n")},
		"internal/onlytests/a_test.go": {Data: []byte("package onlytests\n")},
	}
	got := packagesWithoutDoc(t, fsys, "internal")
	if !slices.Equal(got, []string{"internal/bad"}) {
		t.Fatalf("the lint found %v, want only internal/bad", got)
	}
}

func buildIgnored(groups []*ast.CommentGroup) bool {
	for _, g := range groups {
		for _, c := range g.List {
			if strings.TrimSpace(c.Text) == "//go:build ignore" {
				return true
			}
		}
	}
	return false
}

func packagesWithoutDoc(t *testing.T, fsys fs.FS, dir string) []string {
	t.Helper()
	documented := map[string]bool{}
	var dirs []string
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == "testdata" || (strings.HasPrefix(name, ".") && p != dir) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, src, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil {
			return err
		}
		if buildIgnored(f.Comments) {
			return nil
		}
		pkg := path.Dir(p)
		if _, seen := documented[pkg]; !seen {
			dirs = append(dirs, pkg)
			documented[pkg] = false
		}
		if f.Doc != nil {
			documented[pkg] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, pkg := range dirs {
		if !documented[pkg] {
			missing = append(missing, pkg)
		}
	}
	slices.Sort(missing)
	return missing
}
