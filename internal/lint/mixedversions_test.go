package lint

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	releaseNote = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)\.md$`)
	oldVersion  = regexp.MustCompile(`(?m)^\s*OLD_VERSION:\s*"?([0-9.]+)"?\s*$`)
)

func previousMinor(names []string) string {
	type rel struct{ major, minor, patch int }
	var all []rel
	for _, n := range names {
		m := releaseNote.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		c, _ := strconv.Atoi(m[3])
		all = append(all, rel{a, b, c})
	}
	less := func(x, y rel) bool {
		if x.major != y.major {
			return x.major < y.major
		}
		if x.minor != y.minor {
			return x.minor < y.minor
		}
		return x.patch < y.patch
	}
	var newest rel
	for _, r := range all {
		if less(newest, r) {
			newest = r
		}
	}
	var best rel
	found := false
	for _, r := range all {
		if r.major == newest.major && r.minor == newest.minor {
			continue
		}
		if !found || less(best, r) {
			best, found = r, true
		}
	}
	if !found {
		return ""
	}
	return strconv.Itoa(best.major) + "." + strconv.Itoa(best.minor) + "." + strconv.Itoa(best.patch)
}

// TestMixedVersionsPairsThePreviousMinor is the mixed-versions lint. The
// mixed-versions job runs this build beside an old release, so that a client
// and a daemon one minor release apart keep working together. The old release
// is the newest release of the minor before the newest one in
// docs/release-notes. A release of a new minor moves it.
//
// It fails on a stale release; see TestPreviousMinorPicksTheNewestOfTheMinorBefore.
func TestMixedVersionsPairsThePreviousMinor(t *testing.T) {
	root := repoRoot(t)
	entries, err := os.ReadDir(filepath.Join(root, "docs", "release-notes"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := previousMinor(names)
	if want == "" {
		t.Fatal("docs/release-notes holds no two minor releases")
	}
	wf, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "mixed-versions.yml"))
	if err != nil {
		t.Fatal(err)
	}
	m := oldVersion.FindSubmatch(wf)
	if m == nil {
		t.Fatal(".github/workflows/mixed-versions.yml has no OLD_VERSION line")
	}
	if got := string(m[1]); got != want {
		t.Errorf(".github/workflows/mixed-versions.yml pairs this build with %s, but the previous minor release is %s. "+
			"Set OLD_VERSION to %s and OLD_SHA256 to the sha256 of tuios_%s_Linux_x86_64.tar.gz from that release", got, want, want, want)
	}
}

// TestPreviousMinorPicksTheNewestOfTheMinorBefore is the negative control of
// the mixed-versions lint: it skips the newest minor, takes the newest patch
// of the minor before it, compares numbers and not strings, and ignores other
// files.
func TestPreviousMinorPicksTheNewestOfTheMinorBefore(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"v0.12.1.md", "v0.13.1.md", "v0.13.3.md", "v0.12.0.md"}, "0.12.1"},
		{[]string{"v0.9.4.md", "v0.10.0.md", "README.md"}, "0.9.4"},
		{[]string{"v0.12.1.md", "v0.13.3.md", "v0.14.0.md"}, "0.13.3"},
		{[]string{"v1.0.0.md", "v0.13.3.md"}, "0.13.3"},
		{[]string{"v0.13.0.md"}, ""},
	} {
		if got := previousMinor(c.names); got != c.want {
			t.Errorf("previousMinor(%s) = %q, want %q", strings.Join(c.names, " "), got, c.want)
		}
	}
}
