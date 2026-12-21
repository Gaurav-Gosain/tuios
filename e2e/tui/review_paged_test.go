package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

// TestReviewPagesAHugeFile opens the review on a 20000-line file with every
// line changed: 40000 lines of diff, eight times the per-file limit. The file
// shows, its first lines are there at once, and the end key reaches its last
// line, read a page at a time.
//
// How it could pass wrongly, written down first:
//   - The first page could be all the review has. The last added line must
//     show after the end key, and the first line again after home.
//   - The file could be cut with a notice. The notice must not show.
func TestReviewPagesAHugeFile(t *testing.T) {
	base, repo := fanFixture(t)
	const n = 20000
	write := func(dir, suffix string) {
		t.Helper()
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "row %05d%s\n", i, suffix)
		}
		if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(repo, "")
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "big")
	session, path := reviewFanAt(t, base, repo, "paged")
	write(path, " edited")

	term := attachIn(t, base, session, startOpts{cols: 110, rows: 30})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never showed the first lines of the huge file", "big.txt", "row 00001")
	if screenHas(term.Screen(), "Too large to show here") {
		t.Fatalf("ASSERTION: the huge file is cut\n%s", term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the review never settled: %v", err)
	}
	if screenHas(term.Screen(), "tab diff") {
		sendKeys(t, term, tuitest.Tab)
		waitScreen(t, term, "tab never moved to the diff", "c note")
	}
	sendKeys(t, term, tuitest.End)
	waitScreen(t, term, "the end key never reached the last line of the huge file", fmt.Sprintf("row %05d edited", n))
	saveReviewFrame(t, term.Screen(), hostPalette(t, ""), "paged-end-2x")
	sendKeys(t, term, tuitest.Home)
	waitScreen(t, term, "the home key never came back to the first line", "row 00001", "row 00002")
}
