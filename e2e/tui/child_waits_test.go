package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const childAsksForTests = `sleep 3
stty raw -echo
printf '\033[2J\033[H\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\r\n Bash command\r\n   go test ./...\r\n Do you want to proceed?\r\n \342\235\257 1. Yes\r\n   2. No\r\n'
c=$(dd bs=1 count=1 2>/dev/null)
printf '\033[2J\033[H\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\342\224\200\r\n Bash command\r\n   go vet ./...\r\n Do you want to proceed?\r\n \342\235\257 1. Yes\r\n   2. No\r\n'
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

// TestThePersonHandsOnePromptToALead: a worker stops on a command that its
// lead may not approve. The lead is refused, also when it hands the prompt to
// itself. The card in the agents view offers the lead by name, one key takes
// the offer, and the lead gets the exact command. The command answers that
// prompt, and the next prompt of the worker is the person's again.
//
// How this could pass wrongly, written down first:
//   - The lead could have a right already. Its answer with the right id is
//     refused before the key.
//   - The handover could cover the next prompt. The lead answers that one with
//     its own right id, and is refused.
//   - The answer could stay in the daemon. The worker shows its next prompt
//     only after it read the key.
//
// Negative controls (NEGATIVE_CONTROLS.md, One prompt for the lead).
func TestThePersonHandsOnePromptToALead(t *testing.T) {
	f := newChildBoundsFixture(t, "", map[string]string{"tests.sh": childAsksForTests})
	f.leadProgram()
	mustCLI(t, f.base, "new", "e2e-home", "--detach")
	f.child("tester", "tests.sh", f.lead)
	f.waitNeedsInput("tester")
	promptID := func() string {
		t.Helper()
		var peek struct {
			PromptID string `json:"prompt_id"`
		}
		waitUntil(t, "peek-prompt names the prompt", 10*time.Second, func() (bool, string) {
			raw, _ := tuiosCLI(t, f.base, "peek-prompt", "-s", f.sess, "-w", "tester", "--json")
			return json.Unmarshal([]byte(raw), &peek) == nil && peek.PromptID != "", raw
		})
		return peek.PromptID
	}
	first := promptID()
	answer := func(id string) string {
		return "tuios respond -s " + f.sess + " -w tester --prompt-id " + id + " approve"
	}
	if got := f.fromPane(f.lead, "before", answer(first)); strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead answered before the person let it:\n%s", got)
	}
	self := `tuios call let-lead-answer '{"session":"` + f.sess + `","window":"tester","prompt_id":"` + first + `"}'`
	if got := f.fromPane(f.lead, "self", self); strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead handed the prompt to itself:\n%s", got)
	}

	term := startIn(t, f.base, startOpts{args: []string{"attach", "e2e-home"}, cols: 160, rows: 45})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Alt(tuitest.Esc))
	waitWindowMode(t, term)
	pause(t, "no sign on screen says a client that just booted is ready for keys", insertGuard)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "the offer on the worker's card", "Let “lead” answer this one")
	waitText(t, term, "the command that waits, on the same card", "go test ./...")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "offer")
	sendKeys(t, term, "Y")
	waitText(t, term, "the notice that the lead has the prompt", "“lead” now answers this one prompt of “tester”")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "taken")

	if mail := f.mailOf(f.lead); !strings.Contains(mail, "--prompt-id "+first+" approve") || !strings.Contains(mail, "go test ./...") {
		t.Fatalf("ASSERTION: the lead has no command for the prompt:\n%s", mail)
	}
	if got := f.fromPane(f.lead, "after", answer(first)); !strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead's answer failed:\n%s", got)
	}
	waitUntil(t, "the worker shows its next prompt", 20*time.Second, func() (bool, string) {
		screen, _ := tuiosCLI(t, f.base, "capture-pane", "-s", f.sess, "-w", "tester")
		return strings.Contains(screen, "go vet"), screen
	})
	second := promptID()
	if got := f.fromPane(f.lead, "second", answer(second)); second == first || strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead answered the next prompt too:\n%s", got)
	}
	waitText(t, term, "the next prompt in the agents view", "go vet ./...")
	waitText(t, term, "the offer for the next prompt", "Let “lead” answer this one")
}
