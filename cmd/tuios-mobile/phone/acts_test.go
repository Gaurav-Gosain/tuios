package phone

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// sawIt is the condition of a verb that acts on a pane: the call carries a
// dc.Expect with what the person saw.
const sawIt = "expect"

// actions are the verbs with which the app changes something, and for each the
// parameter with which it names what the person saw. The machine compares it as
// it acts. An empty one is an action that takes nothing away and that no other
// work can be in the way of.
var actions = map[string]string{
	"send-keys":     sawIt,
	"send-text":     sawIt,
	"queue-prompt":  sawIt,
	"cancel-queued": sawIt,
	"close-window":  sawIt,

	"respond":           "prompt_id",
	"reply-approval":    "id",
	"mark-attention":    "id",
	"dismiss-attention": "id",

	"kill-session":   "SessionID",
	"rename-session": "SessionID",

	"restore-checkpoint": "n",
	"resume-agent":       "window",
	"set-layout-tree":    "leaves",
	"set-window":         "window",
	"set-workspace-name": "workspace",

	"file-rename":  "path",
	"file-trash":   "path",
	"file-untrash": "",
	"file-mkdir":   "",

	"send-agent-message": "forOther",
	"new-session":        "",
	"new-window":         "",
	"split-window":       "",
	"request-access":     "",
	"register-push":      "",
	"remove-push":        "",
	"trp-pin":            "",
}

var reads = []string{"agent-transcript", "attach-presence", "file-drop-dir", "file-find", "file-list", "file-preview", "file-read", "file-stat", "get-task", "layout-tree",
	"list-agents", "list-attention", "list-checkpoints", "list-keys", "list-ports", "list-push", "list-queued", "list-sessions", "list-verbs", "list-windows", "pane-cwd", "peek-prompt",
	"port-connect", "read-agent-messages", "read-approval", "session-info", "stash-list"}

var callsVerb = regexp.MustCompile(`^(Do|Call|CallAs|CallRun|CallHuman|CallHumanAs|callHuman|actOn|callOn|do|call|addPane)$`)

var isVerb = regexp.MustCompile(`^[a-z]+(-[a-z]+)+$|^respond$`)

// TestEachActionHasItsCondition reads the code of the app: each verb that it
// sends is a read, or an action that names what the person saw.
func TestEachActionHasItsCondition(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, dir := range []string{"../*.go", "../files/*.go", "../../../internal/daemonclient/remote.go"} {
		more, _ := filepath.Glob(dir)
		files = append(files, more...)
	}
	fset, found := token.NewFileSet(), map[string]bool{}
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(string(src), "//go:build mygo0") {
			continue
		}
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			for verb, call := range verbsIn(fn) {
				found[verb] = true
				want, acts := actions[verb]
				switch at := fset.Position(call.Pos()); {
				case slices.Contains(reads, verb):
				case !acts:
					t.Errorf("%s: %s is not in the list of actions. Say what the person saw as they chose it", at, verb)
				case want == sawIt && !names(call, "On") && !names(fn, "On") && !names(fn, "check_images"):
					t.Errorf("%s: %s goes out without what the person saw (dc.Expect)", at, verb)
				}
			}
		}
	}
	for verb, want := range actions {
		if want == sawIt && !found[verb] {
			t.Errorf("the test does not find %s in the code any more", verb)
		}
	}
}

func verbsIn(fn *ast.FuncDecl) map[string]*ast.CallExpr {
	out := map[string]*ast.CallExpr{}
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := ""
		switch f := call.Fun.(type) {
		case *ast.SelectorExpr:
			name = f.Sel.Name
		case *ast.Ident:
			name = f.Name
		}
		if !callsVerb.MatchString(name) {
			return true
		}
		for _, arg := range call.Args {
			if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, _ := strconv.Unquote(lit.Value); isVerb.MatchString(s) {
					out[s] = call
				}
			}
		}
		return true
	})
	return out
}

func names(at ast.Node, word string) (ok bool) {
	ast.Inspect(at, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			ok = ok || n.Name == word
		case *ast.BasicLit:
			ok = ok || n.Value == strconv.Quote(word)
		}
		return !ok
	})
	return ok
}

// failed is the answer of a machine that saw something else than the person.
func failed(name string) error {
	return &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Message: "no", Hint: &dc.VerbHint{Param: "expect." + name}}
}

// written is a message for the agent in w1, from a time without a link.
func written(t *testing.T, was dc.Agent) (*sendRig, string, *[]dc.QueuedPrompt) {
	t.Helper()
	var got []dc.QueuedPrompt
	r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) { got = append(got, q); return "q1", nil })
	was.Session, was.Window = "web", "w1"
	r.b.set(func(m *Machine) { m.State.Agents, m.Status.State = []dc.Agent{was}, dc.TransportDown })
	r.a.step()
	id := r.add("Delete the old tests")
	return r, id, &got
}

func (r *sendRig) comes(now dc.Agent) {
	now.Session, now.Window = "web", "w1"
	r.b.set(func(m *Machine) { m.State.Agents, m.Status.State = []dc.Agent{now}, dc.TransportUp })
	r.a.step()
	r.a.step()
}

// TestUnsentStaysWithItsAgent: a message from a time without a link goes only to
// the agent that the person wrote it for. For another one it waits for the
// person, and Send anyway gives it to the one that is there.
func TestUnsentStaysWithItsAgent(t *testing.T) {
	for _, c := range []struct {
		name     string
		was, now dc.Agent
		stays    bool
	}{
		{"another harness", dc.Agent{Harness: "claude-code", AgentSessionID: "A"}, dc.Agent{Harness: "codex", AgentSessionID: "B"}, true},
		{"another harness, no conversation known", dc.Agent{Harness: "claude-code"}, dc.Agent{Harness: "codex"}, true},
		{"the same harness with a new conversation", dc.Agent{Harness: "claude-code", AgentSessionID: "A"}, dc.Agent{Harness: "claude-code", AgentSessionID: "B"}, true},
		{"not known as the person wrote", dc.Agent{Harness: "claude-code"}, dc.Agent{Harness: "claude-code", AgentSessionID: "B"}, false},
		{"not known now", dc.Agent{Harness: "claude-code", AgentSessionID: "A"}, dc.Agent{Harness: "claude-code"}, false},
		{"the same agent", dc.Agent{Harness: "claude-code", AgentSessionID: "A"}, dc.Agent{Harness: "claude-code", AgentSessionID: "A"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, id, got := written(t, c.was)
			r.comes(c.now)
			if !c.stays {
				r.until("sent", func() bool { return r.state(id) == "" })
				if x := (*got)[0].Expect; x.Harness != c.was.Harness || x.AgentSessionID != c.was.AgentSessionID {
					t.Errorf("the machine compares %+v", x)
				}
				return
			}
			if r.state(id) != sendOther || r.b.tries() != 0 {
				t.Fatalf("the message is %q after %d sends", r.state(id), r.b.tries())
			}
			if why := r.a.unsentWhy(r.a.out.all()[0], true); why != "auth-refresh is no longer in this terminal." {
				t.Errorf("says %q", why)
			}
			r.a.sendAnyway(id)
			r.until("sent", func() bool { return r.state(id) == "" })
			if x := (*got)[0].Expect; x.Harness != c.now.Harness || x.AgentSessionID != c.now.AgentSessionID {
				t.Errorf("Send anyway goes to %+v", x)
			}
		})
	}
}

// TestUnsentOfAnOldApp: a message that an older app kept has no conversation, so
// its harness decides.
func TestUnsentOfAnOldApp(t *testing.T) {
	const old = `[{"id":"phone-1","machine":"devbox","session":"web","window":"w1","title":"auth-refresh","harness":"claude-code","text":"one","at":1,"state":"waits"}]`
	for _, now := range []string{"claude-code", "codex"} {
		r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { return "q1", nil })
		r.a.out.load([]byte(old))
		r.comes(dc.Agent{Harness: now, AgentSessionID: "B"})
		if now == "codex" {
			if r.state("phone-1") != sendOther || r.b.tries() != 0 {
				t.Errorf("the message went to %s", now)
			}
			continue
		}
		r.until("sent", func() bool { return r.state("phone-1") == "" })
	}
}

// TestMachineRefusesForAnotherAgent: another agent comes between the look of the
// app and the send. The machine says so, and the message stays. One that the
// machine did not confirm before can have arrived.
func TestMachineRefusesForAnotherAgent(t *testing.T) {
	for _, name := range []string{dc.ExpectHarness, dc.ExpectConversation} {
		r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { return "", failed(name) })
		id := r.add("one")
		r.until("it stays", func() bool { return r.state(id) == sendOther })
		_ = r.a.out.change(id, func(u *Unsent) { u.State, u.Daemon, u.SentAt = sendUnsure, "run1", r.now.UnixNano() })
		r.until("it asks", func() bool { return r.state(id) == sendAsks })
	}
}

// TestUnsentWaitsForFreshLists: right after a link comes back the app still has
// the agents from before, and that is no proof.
func TestUnsentWaitsForFreshLists(t *testing.T) {
	r, id, _ := written(t, dc.Agent{Harness: "claude-code", AgentSessionID: "A"})
	r.b.set(func(m *Machine) { m.State.Up, m.State.Opened, m.Status.State = true, 2, dc.TransportUp })
	r.a.step()
	r.a.step()
	if r.b.tries() != 0 || r.state(id) != sendWaits {
		t.Fatalf("the message is %q after %d sends", r.state(id), r.b.tries())
	}
	r.b.set(func(m *Machine) { m.State.Read = 2 })
	r.until("sent", func() bool { return r.state(id) == "" })
}
