package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const childAsksForTests = `sleep 3
stty raw -echo
printf '\033[2J\033[H Bash command\r\n   go test ./...\r\n Do you want to proceed?\r\n \342\235\257 1. Yes\r\n   2. No\r\n'
c=$(dd bs=1 count=1 2>/dev/null)
printf '\033[2J\033[H Bash command\r\n   go vet ./...\r\n Do you want to proceed?\r\n \342\235\257 1. Yes\r\n   2. No\r\n'
c=$(dd bs=1 count=1 2>/dev/null)
stty sane
printf '\033[2J\033[H'
echo "GOT-$c"
exec sleep 600
`

// TestALeadHearsOfItsWorkersPromptFirst: a worker stops on a command that its
// lead may approve. The lead is at rest, and its prompt gets the question with
// the command that answers it, in under 3 seconds. The person is not asked
// meanwhile. The next question of the worker reaches the lead too, though the
// worker never left needs_input.
//
// How this could pass wrongly, written down first:
//   - The clock could start late. It starts when the worker reads needs_input,
//     which the test polls every 100 ms.
//   - The two questions could come as one message. Each has its own command in
//     it, and the second comes after the answer to the first.
//   - The person's item could be missing, not held. It must be there, held.
//
// Negative controls (NEGATIVE_CONTROLS.md, The lead of a waiting worker).
func TestALeadHearsOfItsWorkersPromptFirst(t *testing.T) {
	f := newChildBoundsFixture(t, "", map[string]string{"tests.sh": childAsksForTests})
	buildFakeAgy(t, f.base)
	lead := startFakeAgy(t, f.base, f.sess, "agy-lead")
	mustCLI(t, f.base, "set-lead-answers", "-s", f.sess, "-w", lead, "--allow", "tools")
	f.child("tester", "tests.sh", lead)
	f.waitNeedsInput("tester")
	stopped := time.Now()

	first := waitAgyGot(t, f.base, lead, 1, 20*time.Second)[0]
	took := time.Since(stopped)
	if took > scaled(3*time.Second) {
		t.Errorf("ASSERTION: the lead heard of the prompt after %v", took)
	}
	if !strings.Contains(first, "go test ./...") || !strings.Contains(first, " --prompt-id ") || strings.Contains(first, "read-agent-messages") {
		t.Fatalf("ASSERTION: the lead took %q, want the question and the command that answers it", first)
	}
	if held, found, raw := f.inboxItemOf("tester"); !found || !held {
		t.Errorf("ASSERTION: the person is asked while the lead may answer:\n%s", raw)
	}

	mustCLI(t, f.base, "send-keys", "-s", f.sess, "-w", "tester", "1")
	second := waitAgyGot(t, f.base, lead, 2, 30*time.Second)[1]
	if !strings.Contains(second, "go vet ./...") {
		t.Fatalf("ASSERTION: the lead took %q, want the second question", second)
	}
	text := "the lead heard of the prompt after " + took.Round(time.Millisecond).String() + "\n\n" + first + "\n\n" + second + "\n"
	if err := os.WriteFile(filepath.Join(artifactDir(t), "lead-hears-first.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log(text)
}
