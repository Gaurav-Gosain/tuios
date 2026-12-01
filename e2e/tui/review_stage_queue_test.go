package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

// TestReviewKeyDuringAStageIsKept: the daemon answers each review-stage call
// 1.5 s after it changed the index, as a loaded machine can. The person
// stages the middle hunk with a and presses z at once, while the stage is
// still on its way. The client dropped a key pressed then, so the hunk stayed
// staged. TestReviewOverlayStagesAHunk failed that way on a CI runner: a live
// reload drew the mark before the answer of the undo came, and the next z
// was lost.
//
// How this could pass wrongly, written down first:
//   - z could land after the answer, so nothing was in flight. The hold is
//     longer than the time the keys take, and the cached diff must show the
//     stage before z takes it back.
//   - z could undo before the stage, so the stage is never seen. The test
//     waits for the staged diff first.
//
// Negative controls: NEGATIVE_CONTROLS.md, "A review key during a stage is kept".
func TestReviewKeyDuringAStageIsKept(t *testing.T) {
	requireReal(t, "stages through a real daemon and git")
	base := t.TempDir()
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "review_stage_reply_hold_ms=1500"))
	killDaemon(t, base)
	repo := testutil.GitRepo(t)

	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	file := filepath.Join(repo, "list.txt")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", "list.txt")
	testutil.Git(t, repo, "commit", "-q", "-m", "list")
	changed := slices.Clone(lines)
	changed[14] = "LINE 15"
	changed[27] = "LINE 28"
	if err := os.WriteFile(file, []byte(strings.Join(changed, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cached := func(step string, want ...string) {
		t.Helper()
		var got []string
		waitUntil(t, step, uiTimeout, func() (bool, string) {
			got = got[:0]
			for l := range strings.SplitSeq(testutil.Git(t, repo, "diff", "--cached", "-U0"), "\n") {
				if (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-")) && !strings.HasPrefix(l, "+++") && !strings.HasPrefix(l, "---") {
					got = append(got, l)
				}
			}
			return slices.Equal(got, want), fmt.Sprintf("git diff --cached holds %q, want %q", got, want)
		})
	}

	if out, err := tuiosCLIIn(t, base, repo, "new", "rq", "--detach"); err != nil {
		t.Fatalf("new session in the repository: %v: %s", err, out)
	}
	term := attachIn(t, base, "rq", startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "list.txt", "LINE 15", "a stage")

	sendKeys(t, term, "a", "z")
	cached("the stage of the first hunk", "-line 15", "+LINE 15")
	cached("z pressed while the stage was on its way")
	waitScreen(t, term, "the undo was not reported", "Undone")
	saveArtifact(t, term, artifactDir(t), "review-key-during-stage")
}
