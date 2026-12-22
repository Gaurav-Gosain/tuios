package review

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func diffLines(d *Diff) string {
	var b strings.Builder
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				fmt.Fprintf(&b, "%s %s %s\n", f.Path, l.Op, l.Text)
			}
		}
	}
	return b.String()
}

func swapForLink(t *testing.T, repo, name, target string) {
	t.Helper()
	full := filepath.Join(repo, name)
	if err := os.RemoveAll(full); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, full); err != nil {
		t.Fatal(err)
	}
}

// TestReviewStaysInsideTheRepositoryPastALinkedFolder: when a folder of the
// repository is replaced by a link to a folder outside it, the files that
// were in it are shown as deleted. A file of the same name in the other
// folder is not read, whether the link is committed or not.
func TestReviewStaysInsideTheRepositoryPastALinkedFolder(t *testing.T) {
	for _, committed := range []bool{false, true} {
		out := t.TempDir()
		write(t, out, "config", "OUTSIDE\n")
		repo := testutil.GitRepo(t)
		write(t, repo, "dir/config", "inside\n")
		commitAll(t, repo, "base")
		from := strings.TrimSpace(testutil.Git(t, repo, "rev-parse", "HEAD"))
		swapForLink(t, repo, "dir", out)
		if committed {
			commitAll(t, repo, "link")
		}
		base, err := ResolveBase(ctx(t), repo, from, "", false)
		if err != nil {
			t.Fatal(err)
		}
		opt := Options{Dir: repo, Base: base, Context: 3}
		d, err := Build(ctx(t), opt)
		if err != nil {
			t.Fatal(err)
		}
		if committed {
			compareWithGit(t, opt, true)
		}
		if got := diffLines(d); strings.Contains(got, "OUTSIDE") || !strings.Contains(got, "dir/config delete inside") {
			t.Errorf("committed %v: the diff is\n%s\nwant dir/config deleted and nothing from outside", committed, got)
		}
		if f := fileOf(t, d, "dir/config"); f.Status != StatusDeleted {
			t.Errorf("committed %v: dir/config has status %s, want D", committed, f.Status)
		}
		step, err := WorkStepDiff(ctx(t), repo, from, []string{"dir/config"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(step, "OUTSIDE") || !strings.Contains(step, "+++ /dev/null") {
			t.Errorf("committed %v: the step diff is %q, want dir/config deleted", committed, step)
		}
	}
}

// TestReviewReadsThroughALinkInsideTheRepository: a file under a folder that
// is a link to another folder of the same repository is read, for a relative
// link and an absolute one. A link that is itself the changed file shows its
// target, wherever it points.
func TestReviewReadsThroughALinkInsideTheRepository(t *testing.T) {
	for _, absolute := range []bool{false, true} {
		repo := testutil.GitRepo(t)
		write(t, repo, "a/dir/config", "one\n")
		write(t, repo, "real/config", "one\n")
		write(t, repo, "file", "text\n")
		commitAll(t, repo, "base")
		target := "../real"
		if absolute {
			target = filepath.Join(repo, "real")
		}
		swapForLink(t, repo, "a/dir", target)
		swapForLink(t, repo, "file", "/etc/hostname")
		write(t, repo, "real/config", "two\n")
		got := diffLines(buildUncommitted(t, repo, nil))
		for _, want := range []string{"a/dir/config add two", "real/config add two", "file add /etc/hostname"} {
			if !strings.Contains(got, want+"\n") {
				t.Errorf("absolute %v: the diff lacks %q:\n%s", absolute, want, got)
			}
		}
	}
}

// TestReadDoesNotFollowAFileSwappedForALink: a file that becomes a link after
// it was listed as a plain file is not followed.
func TestReadDoesNotFollowAFileSwappedForALink(t *testing.T) {
	top := t.TempDir()
	write(t, top, "real.txt", "real\n")
	write(t, top, "f.txt", "text\n")
	work, err := openWorkTree(top)
	if err != nil {
		t.Fatal(err)
	}
	defer work.close()
	fp, ok := work.stat("f.txt")
	if b, err := work.read("f.txt", fp.mode, 100); !ok || err != nil || string(b) != "text\n" {
		t.Fatalf("read = %q, %v, want its text", b, err)
	}
	swapForLink(t, top, "f.txt", "real.txt")
	if b, err := work.read("f.txt", fp.mode, 100); err == nil {
		t.Errorf("read followed the link and gave %q", b)
	}
}
