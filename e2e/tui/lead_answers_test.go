package tuie2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

const childTrustReadsAnswer = `sleep 3
printf '%s\n' \
 '╭───────────────────────────────────────────╮' \
 '│ Do you trust the files in this folder?    │' \
 '│ ❯ 1. Yes, proceed                         │' \
 '│   2. No, exit                             │' \
 '╰───────────────────────────────────────────╯'
stty raw -echo
c=$(dd bs=1 count=1 2>/dev/null)
stty sane
printf '\033[2J\033[H'
echo "GOT-$c"
exec sleep 600
`

// TestTheInboxLetsALeadAnswerAStartupPrompt: a worker waits on its folder
// trust question. Its lead is refused, also when it tries to let itself. The
// person's Inbox offers the lead by name, one key takes the offer, and the
// lead's answer with the prompt's id then reaches the worker and is recorded
// for the person.
//
// How it could pass wrongly, written down first:
//   - the lead could have been able to answer before the key: its respond
//     with the right id is refused first, and the refusal names the command;
//   - respond could succeed without the key reaching the worker: the worker
//     prints the key it read.
//
// NEGATIVE CONTROL: with setLeadOffer not called from childWaitRouted, the
// card has no offer and the wait for it fails.
func TestTheInboxLetsALeadAnswerAStartupPrompt(t *testing.T) {
	f := newChildBoundsFixture(t, "", map[string]string{"trust.sh": childTrustReadsAnswer})
	mustCLI(t, f.base, "new", "e2e-home", "--detach")
	f.child("worker", "trust.sh", f.lead)
	f.waitNeedsInput("worker")

	fromLead := func(name, line string) string {
		t.Helper()
		out := filepath.Join(f.base, name+".out")
		f.typeIn(f.lead, line+" > "+out+" 2>&1; echo RC=$? >> "+out)
		return waitForFileText(t, out, func(s string) bool { return strings.Contains(s, "RC=") }, name+" never finished")
	}
	raw := mustCLI(t, f.base, "peek-prompt", "-s", f.sess, "-w", "worker", "--json")
	var peek struct {
		PromptID string `json:"prompt_id"`
	}
	if err := json.Unmarshal([]byte(raw), &peek); err != nil || peek.PromptID == "" {
		t.Fatalf("peek-prompt gave no prompt_id: %v\n%s", err, raw)
	}
	answer := "tuios respond -s " + f.sess + " -w worker --prompt-id " + peek.PromptID + " approve"
	if got := fromLead("before", answer); strings.Contains(got, "RC=0") || !strings.Contains(got, "tuios set-lead-answers") {
		t.Fatalf("ASSERTION: before the person let it, the lead's answer gave:\n%s", got)
	}
	if got := fromLead("self", "tuios set-lead-answers -s "+f.sess+" -w "+f.lead+" --allow startup"); strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead let itself answer:\n%s", got)
	}

	term := startIn(t, f.base, startOpts{args: []string{"attach", "e2e-home"}, cols: 150, rows: 42})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Alt(tuitest.Esc))
	waitWindowMode(t, term)
	pause(t, "no sign on screen says a client that just booted is ready for keys", insertGuard)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "the offer on the worker's card", "Let “lead” answer these")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "offer")
	sendKeys(t, term, "Y")
	waitText(t, term, "the notice that the lead may answer", "“lead” now answers")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "taken")

	if got := fromLead("after", answer); !strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: after the person let it, the lead's answer failed:\n%s", got)
	}
	waitUntil(t, "the worker read the lead's answer", 20*time.Second, func() (bool, string) {
		screen, _ := tuiosCLI(t, f.base, "capture-pane", "-s", f.sess, "-w", "worker")
		return strings.Contains(screen, "GOT-1"), screen
	})
	waitText(t, term, "the record of the answer in the Inbox", "Answered worker")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "recorded")
}

// TestTheInboxTrustsAWholeRepository: a worker in a git worktree waits on its
// folder trust question. The person's Inbox names the repository, one key
// trusts it and answers the worker. A worker in a second worktree then waits on
// nobody, and one in a clone waits.
//
// How it could pass wrongly, written down first:
//   - the second worker could never have asked: it prints the key it read, and
//     no person pressed one;
//   - every folder could be trusted: the clone still waits.
func TestTheInboxTrustsAWholeRepository(t *testing.T) {
	f := newChildBoundsFixture(t, "", map[string]string{"trust.sh": childTrustReadsAnswer})
	mustCLI(t, f.base, "new", "e2e-home", "--detach")
	repo := filepath.Join(f.base, "orchard")
	testutil.Git(t, f.base, "clone", "-q", testutil.GitRepo(t), repo)
	testutil.Git(t, repo, "worktree", "add", "-q", filepath.Join(f.base, "login-form"))
	testutil.Git(t, repo, "worktree", "add", "-q", filepath.Join(f.base, "search-page"))
	testutil.Git(t, f.base, "clone", "-q", repo, filepath.Join(f.base, "copy"))
	start := func(name, wait string) {
		t.Helper()
		_, _ = tuiosCLI(t, f.base, "start-agent", "claude "+filepath.Join(f.base, "trust.sh"), "-s", f.sess, "--name", name, "--cwd", filepath.Join(f.base, name), "--ready-timeout", wait)
	}
	answered := func(name string) {
		t.Helper()
		waitUntil(t, name+" read an answer", 20*time.Second, func() (bool, string) {
			screen, _ := tuiosCLI(t, f.base, "capture-pane", "-s", f.sess, "-w", name)
			return strings.Contains(screen, "GOT-1"), screen
		})
	}
	start("login-form", "20000")
	f.waitNeedsInput("login-form")

	term := startIn(t, f.base, startOpts{args: []string{"attach", "e2e-home"}, cols: 150, rows: 42})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Alt(tuitest.Esc))
	waitWindowMode(t, term)
	pause(t, "no sign on screen says a client that just booted is ready for keys", insertGuard)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "the offer on the worker's card", "Trust all work folders of orchard")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "offer")
	pause(t, "a key pressed before the card settles is refused", answerSettle)
	sendKeys(t, term, "E")
	waitText(t, term, "the notice that the repository is trusted", "Agents now start trusted")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "trusted")
	answered("login-form")

	start("search-page", "1000")
	answered("search-page")
	start("copy", "20000")
	f.waitNeedsInput("copy")
	if out := mustCLI(t, f.base, "trusted-repos"); !strings.Contains(out, "orchard") || strings.Contains(out, "copy") {
		t.Fatalf("ASSERTION: the list of trusted repositories is:\n%s", out)
	}
}
