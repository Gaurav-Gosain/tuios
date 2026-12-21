package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestEnginePagesAFilePastTheLineLimit(t *testing.T) {
	repo := testutil.GitRepo(t)
	var old, now strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&old, "line %d\n", i)
		if i%2 == 0 {
			fmt.Fprintf(&now, "line %d changed\n", i)
		} else {
			fmt.Fprintf(&now, "line %d\n", i)
		}
	}
	path := filepath.Join(repo, "big.txt")
	if err := os.WriteFile(path, []byte(old.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "big")
	if err := os.WriteFile(path, []byte(now.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	base, err := ResolveBase(ctx, repo, "HEAD", "", false)
	if err != nil {
		t.Fatal(err)
	}
	lim := Limits{Files: 400, Bytes: 2 << 20, LinesPerFile: 500}
	full, err := Build(ctx, Options{Dir: repo, Base: base, Context: 3, Limits: Limits{Files: 400, Bytes: 64 << 20, LinesPerFile: 1 << 20}})
	if err != nil {
		t.Fatal(err)
	}
	cut, err := Build(ctx, Options{Dir: repo, Base: base, Context: 3, Limits: lim, Engine: NewEngine()})
	if err != nil {
		t.Fatal(err)
	}
	if f := cut.FileByPath("big.txt"); f == nil || !f.Truncated || f.Paged {
		t.Fatalf("without Paged the file is not cut: %+v", f)
	}
	eng := NewEngine()
	d, err := Build(ctx, Options{Dir: repo, Base: base, Context: 3, Limits: lim, Engine: eng, Paged: true})
	if err != nil {
		t.Fatal(err)
	}
	f, want := d.FileByPath("big.txt"), full.FileByPath("big.txt")
	if f == nil || !f.Paged || f.Truncated || len(f.Hunks) != len(want.Hunks) {
		t.Fatalf("the file is not paged like the full diff: %+v", f)
	}
	for h, hk := range f.Hunks {
		w := want.Hunks[h]
		if hk.Header != w.Header || hk.Rows != len(w.Lines) || len(hk.Lines) != 0 {
			t.Fatalf("hunk %d: %q rows %d lines %d, want %q rows %d", h, hk.Header, hk.Rows, len(hk.Lines), w.Header, len(w.Lines))
		}
		for from := 0; from < hk.Rows; from += 700 {
			got, ok := eng.Page("big.txt", hk.Header, h, from, 700)
			if !ok {
				t.Fatalf("hunk %d from %d: no page", h, from)
			}
			for i, l := range got {
				if wl := w.Lines[from+i]; l.Op != wl.Op || l.Old != wl.Old || l.New != wl.New || l.Text != wl.Text {
					t.Fatalf("hunk %d line %d: %+v, want %+v", h, from+i, l, wl)
				}
			}
		}
	}
	if _, ok := eng.Page("big.txt", "@@ -1 +1 @@", 0, 0, 10); ok {
		t.Fatal("a page was read under a header the hunk does not have")
	}
}
