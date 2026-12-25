package term

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/inbox"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

type fakeInbox struct {
	mu    sync.Mutex
	items []daemonclient.AttentionItem
	verbs []string
	args  []map[string]any
}

func (f *fakeInbox) Agents() ([]client.Agent, []daemonclient.AttentionItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return nil, slices.Clone(f.items), nil
}

func (f *fakeInbox) Verb(name string, params map[string]any, _ bool) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verbs = append(f.verbs, name)
	f.args = append(f.args, params)
	if name == "reply-approval" {
		f.items = nil
		return json.RawMessage(`{"applied":true,"decision":"once"}`), nil
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeInbox) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.verbs)
}

func newBarRig(t *testing.T, it daemonclient.AttentionItem) (*copyRig, *fakeInbox) {
	t.Helper()
	var in *inbox.Inbox
	k := newCopyRig(t, func(k *copyRig) {
		in = inbox.New(func(fn func()) { k.p.ctx.Post(fn) })
		k.ps.Hooks.Inbox = in
	})
	src := &fakeInbox{items: []daemonclient.AttentionItem{it}}
	in.SetSource(src)
	if !settle(k.tt, func() bool { _, ok := in.Approval("p1"); return ok }) {
		t.Fatal("the Inbox did not list the approval")
	}
	k.tt.Frame()
	return k, src
}

func held(risk ...string) daemonclient.AttentionItem {
	return daemonclient.AttentionItem{ID: "i1", Kind: daemonclient.AttentionApproval, Session: "s", Window: "p1",
		Name: "fixer", Summary: "Allow Bash: go test ./...", Options: []string{"once", "deny"}, RequestID: "r1", Risk: risk}
}

// An agent that waits on an approval shows a decision bar on its pane
// with the question and the command. The allow key answers it through
// the daemon, the key does not reach the program, and the bar goes.
//
// Ways it can go wrong: no bar, the key typed into the pane, the answer
// sent with the wrong verb or decision, the bar left after the answer.
func TestDecisionBarAllowsWithTheKey(t *testing.T) {
	k, src := newBarRig(t, held())
	if !k.tt.HasText("Allow Bash?") || !k.tt.HasText("go test ./...") {
		t.Fatalf("the bar shows %q", k.tt.Texts())
	}
	k.tt.Key(allowMods, allowKey)
	if !settle(k.tt, func() bool { return len(src.sent()) > 0 }) {
		t.Fatal("the allow key sent no answer")
	}
	if got := src.sent()[0]; got != "reply-approval" || src.args[0]["decision"] != "once" || src.args[0]["request_id"] != "r1" {
		t.Errorf("sent %q with %v", got, src.args[0])
	}
	if strings.Contains(k.l.sent(), "\r") {
		t.Errorf("the pane got %q from the allow key", k.l.sent())
	}
	if !settle(k.tt, func() bool { k.tt.Frame(); return !k.tt.HasText("Allow Bash?") }) {
		t.Error("the bar stayed after the answer")
	}
}

// An allow of a risky command takes a second click. The first click only
// says so, and the answer names the risk.
//
// Ways it can go wrong: a risky allow sent on one click, or sent without
// the risk acknowledged.
func TestDecisionBarConfirmsARiskyAllow(t *testing.T) {
	k, src := newBarRig(t, held("rm -rf"))
	if err := k.tt.Click("Allow"); err != nil {
		t.Fatal(err)
	}
	k.tt.Frame()
	if n := len(src.sent()); n != 0 {
		t.Fatalf("one click on a risky allow sent %d answers", n)
	}
	if err := k.tt.Click("Allow"); err != nil {
		t.Fatal(err)
	}
	if !settle(k.tt, func() bool { return len(src.sent()) > 0 }) {
		t.Fatal("the second click sent no answer")
	}
	if ack, _ := src.args[0]["risk_ack"].([]string); !slices.Equal(ack, []string{"rm -rf"}) {
		t.Errorf("the answer acknowledged %v", src.args[0]["risk_ack"])
	}
}

func TestDecisionBarCommandText(t *testing.T) {
	it := held("delete")
	const text = "python3 - <<'PY' print(42) PY"
	it.Summary = "Allow Bash: " + text
	k, _ := newBarRig(t, it)
	if !k.tt.HasText(text) {
		t.Fatalf("the bar shows %q", k.tt.Texts())
	}
}

func TestDecisionBarLeavesHeredocInPane(t *testing.T) {
	it := held()
	it.RequestID = ""
	it.Summary = "approve Bash: python3 - <<'PY' if files: for path in files: print(path) PY"
	if q, target, _ := inbox.Ask(it, nil); q == "" || target != "" {
		t.Fatalf("the bar shows %q %q", q, target)
	}
}

func TestPromptDecisionTarget(t *testing.T) {
	it := held()
	it.RequestID = ""
	for _, cmd := range []string{"echo $((1 << 3))", "cat <<< text", "echo '<<EOF'"} {
		it.Summary = "approve Bash: " + cmd
		if _, target, shell := inbox.Ask(it, nil); target != cmd || !shell {
			t.Errorf("lost %q before the pane arrived", cmd)
		}
	}
	it.Summary = "approve Bash: cat <<EOF hello EOF"
	for _, lines := range [][]string{{"Bash command", "  cat <<EOF", "    hello", "EOF", "Do you want to proceed?"}, {"cat <<EOF", "    hello", "EOF"}} {
		if _, target, shell := inbox.Ask(it, &inbox.Prompt{Lines: lines}); target != "cat <<EOF" || !shell {
			t.Errorf("got %q for %q", target, lines)
		}
	}
}
