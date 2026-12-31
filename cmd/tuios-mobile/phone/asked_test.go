package phone

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/oneline"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
)

type answered struct {
	Kind, Request, Decision, Message, Value string
}

type askBack struct {
	Backend
	term     *termview.Term
	mu       sync.Mutex
	ms       []Machine
	rights   Rights
	answers  []answered
	reads    int
	prompt   dc.Prompt
	approval dc.Approval
	talk     appui.Page
	wins     []dc.WindowRow
	tree     *Tree
	err      error
	hold     chan struct{}
	call     func(verb string, params map[string]any, out any) error
}

func (b *askBack) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Snapshot{Machines: slices.Clone(b.ms)}
}

func (b *askBack) OpenPane(string, string, string, func()) Pane { return artPane{b.term} }
func (b *askBack) Transcript(string, string, string, string, string) (appui.Page, error) {
	return b.talk, nil
}
func (b *askBack) Queued(Target) ([]Queued, error) { return nil, nil }
func (b *askBack) Windows(string, string) ([]dc.WindowRow, error) {
	return append([]dc.WindowRow{{ID: "w1", Title: "reader"}, {ID: "w2", Title: "writer"}}, b.wins...), nil
}
func (b *askBack) Layout(string, string) (*Tree, error) {
	if b.tree == nil {
		return nil, errors.New("none")
	}
	return b.tree, nil
}
func (b *askBack) Refresh()                {}
func (b *askBack) AskRights(string) Rights { return b.rights }

func (b *askBack) took(a answered) error {
	b.mu.Lock()
	b.answers = append(b.answers, a)
	err, hold := b.err, b.hold
	b.mu.Unlock()
	if hold != nil {
		<-hold
	}
	return err
}

func (b *askBack) Decide(_ string, it dc.AttentionItem, r dc.ApprovalReply) error {
	return b.took(answered{Kind: "decide", Request: it.RequestID, Decision: r.Decision, Message: r.Message})
}

func (b *askBack) AnswerAsk(_ string, it dc.AttentionItem, answer string) error {
	return b.took(answered{Kind: "ask", Request: it.RequestID, Value: answer})
}

func (b *askBack) Answer(_, _, _ string, a dc.PromptAnswer) (dc.PromptResult, error) {
	return dc.PromptResult{SettledBy: "state"}, b.took(answered{Kind: a.Action, Request: a.PromptID, Value: a.Value})
}

func (b *askBack) Prompt(string, string, string) (dc.Prompt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	return b.prompt, nil
}

func (b *askBack) Approval(_, id string) (dc.Approval, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ap := b.approval
	ap.RequestID = id
	return ap, nil
}

func (b *askBack) CallAs(t Target, verb string, params map[string]any, out any) error {
	return b.Call(t.Machine, verb, params, out)
}

func (b *askBack) Call(_, verb string, params map[string]any, out any) error {
	if b.call == nil {
		return nil
	}
	return b.call(verb, params, out)
}

func (b *askBack) Do(m, verb string, params map[string]any) (map[string]any, error) {
	out := map[string]any{}
	return out, b.Call(m, verb, params, &out)
}

func (b *askBack) sent() []answered {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.answers)
}

type askRig struct {
	*ui.Tester
	t *testing.T
	a *App
	b *askBack
}

func askApp(t *testing.T, w, h float32, items ...dc.AttentionItem) *askRig {
	t.Helper()
	return askAppWith(t, w, h, Hooks{}, items...)
}

func askAppWith(t *testing.T, w, h float32, hooks Hooks, items ...dc.AttentionItem) *askRig {
	t.Helper()
	r := &askRig{t: t, b: &askBack{term: termview.New(60, 20, TermPalette(true), func() {}), ms: []Machine{{Name: "devbox"}}}}
	r.link(dc.TransportUp, 1)
	r.items(items...)
	r.a = New(r.b, hooks, Settings{})
	r.Tester = ui.NewTesterWith(r.a.ClockView, w, h, ui.TesterOptions{Dark: true, Now: talkNow})
	t.Cleanup(r.Close)
	r.settle()
	return r
}

func (r *askRig) set(fn func(m *Machine)) {
	r.b.mu.Lock()
	fn(&r.b.ms[0])
	m := &r.b.ms[0]
	m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	r.b.mu.Unlock()
	if r.a != nil {
		r.a.Redraw()
	}
}

func (r *askRig) items(items ...dc.AttentionItem) {
	r.set(func(m *Machine) {
		m.State.Items = items
		m.State.Agents = []dc.Agent{{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: dc.AgentIdle}, {Window: "w2", Session: "web", Name: "writer", Harness: "codex", State: dc.AgentIdle}}
		for i := range m.State.Agents {
			if slices.ContainsFunc(items, func(it dc.AttentionItem) bool { return it.Window == m.State.Agents[i].Window }) {
				m.State.Agents[i].State = dc.AgentNeedsInput
			}
		}
	})
}

func (r *askRig) link(state dc.TransportState, read uint64) {
	r.set(func(m *Machine) {
		m.Status.State = state
		m.State.Up, m.State.Opened, m.State.Read = state == dc.TransportUp, 1, read
	})
}

func (r *askRig) settle() {
	Settle(r.Tester)
	r.Advance(askSettle)
	Settle(r.Tester)
}

func (r *askRig) pass(d time.Duration) {
	r.Advance(d)
	r.settle()
}

func (r *askRig) until(what string, ok func() bool) {
	r.t.Helper()
	Until(r.t, r.Tester, what, ok)
}

func (r *askRig) tap(name string) {
	r.t.Helper()
	if err := r.Click(name); err != nil {
		r.t.Fatal(err)
	}
	r.settle()
}

func (r *askRig) shows(part string) bool {
	return strings.Contains(strings.Join(r.Texts(), "\n"), part)
}

func (r *askRig) sees(part string) {
	r.t.Helper()
	if !r.shows(part) {
		r.t.Fatalf("%q does not show: %q", part, r.Texts())
	}
}

func (r *askRig) at(name string) ui.AccessInfo {
	r.t.Helper()
	n, ok := r.AccessNamed(name)
	if !ok {
		r.t.Fatalf("no %q: %q", name, r.Texts())
	}
	return n
}

func (r *askRig) answers(want ...answered) {
	r.t.Helper()
	if len(want) > 0 {
		r.until("the answers arrive", func() bool { return len(r.b.sent()) >= len(want) })
	}
	if got := r.b.sent(); !slices.Equal(got, want) {
		r.t.Fatalf("the answers are %+v, want %+v", got, want)
	}
}

func (r *askRig) page() Route {
	to, _ := r.a.peekTop()
	return to
}

func (r *askRig) allow(w, h float32) ui.AccessInfo {
	r.t.Helper()
	for range 60 {
		if n, ok := r.AccessNamed("Allow once"); ok && n.Bounds.H > 0 {
			return n
		}
		if n, ok := r.AccessNamed("Read more"); ok && n.Bounds.H >= 44 {
			r.tap("Read more")
			continue
		}
		r.Scroll(ui.Point{X: w - 120, Y: h * 0.6}, 0, 80)
		r.settle()
	}
	return r.at("Allow once")
}

func centre(n ui.AccessInfo) ui.Point {
	return ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2}
}

func heldBash(id, cmd string) dc.AttentionItem {
	return dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "approve Bash: " + cmd, RequestID: id, Options: []string{"once", "deny"}}
}

func question(id string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: dc.AttentionQuestion, Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "Which name?"}
}

func otherAgent(it dc.AttentionItem) dc.AttentionItem {
	it.ID, it.RequestID, it.Window, it.Name, it.Since = "b1", "other", "w2", "writer", it.Since+1
	return it
}

func (r *askRig) openItem(id string) {
	r.t.Helper()
	r.a.OpenAlert(Row{Machine: "devbox", Item: &dc.AttentionItem{ID: id}})
	r.settle()
}

var lost = &dc.VerbCallError{Code: "invalid_params", Message: "refused"}

// TestALongCommandLeavesTheButtonsInReach: the last line of 40 can be read, and
// both buttons stay on the screen.
func TestALongCommandLeavesTheButtonsInReach(t *testing.T) {
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("echo step %02d", i+1))
	}
	cmd := strings.Join(lines, "\n")
	for _, size := range [][2]float32{{390, 844}, {360, 640}, {844, 390}, {800, 1280}, {1280, 800}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			r := askApp(t, size[0], size[1])
			r.b.approval = dc.Approval{Target: cmd}
			r.items(heldBash("r1", "echo step 01…"))
			r.openItem("a1")
			r.until("the command does not show", func() bool { return r.HasText(cmd) })
			r.settle()
			first := "Read more"
			if box, _ := r.Find(cmd); box.Y > 0 && box.Y+box.H < r.at("Reject").Bounds.Y {
				first = "Allow once"
			}
			for _, name := range []string{first, "Reject"} {
				if b := r.at(name).Bounds; b.Y < 0 || b.Y+b.H > size[1] || b.H < 48 {
					t.Errorf("%s is at %v", name, b)
				}
			}
			allow := r.allow(size[0], size[1]).Bounds
			r.Scroll(ui.Point{X: allow.X + allow.W/2, Y: allow.Y - 60}, 0, 6000)
			r.settle()
			if box, ok := r.Find(cmd); !ok || box.Y+box.H > r.at("Allow once").Bounds.Y {
				t.Errorf("the command ends at %v, under the buttons at %v", box.Y+box.H, r.at("Allow once").Bounds)
			}
		})
	}
}

// TestACutLineIsNoRiskRule: a daemon marks a long line that it cut. The app names
// that only when it does not have the rest, and never as a risk rule.
func TestACutLineIsNoRiskRule(t *testing.T) {
	whole := "go test " + strings.Repeat("./internal/session ", 9) + "-count=1"
	cut := heldBash("r1", whole)
	cut.Summary, cut.Risk = oneline.Clip(cut.Summary), []string{risk.RuleCutShort}
	inPane := cut
	inPane.RequestID, inPane.Options = "", nil
	for name, tc := range map[string]struct {
		item dc.AttentionItem
		want bool
	}{"the app has all of it": {cut, false}, "the pane shows no more": {inPane, true}} {
		t.Run(name, func(t *testing.T) {
			r := askApp(t, 393, 852)
			r.b.approval = dc.Approval{Target: whole}
			r.items(tc.item)
			r.openItem("a1")
			r.pass(time.Second)
			if r.shows("risk rule") || r.shows("cut short") {
				t.Errorf("the page shows the name of the mark: %q", r.Texts())
			}
			if r.shows(onlyStart) != tc.want || r.HasText(whole) == tc.want {
				t.Errorf("the page shows %q", r.Texts())
			}
		})
	}
	if al := AlertFor(Row{Machine: "devbox", Item: &cut}, nil, false); strings.Contains(al.Body, "risk rule") || !strings.Contains(al.Body, "Open tuios to see all of it") {
		t.Errorf("the notification says %q", al.Body)
	}
}

// TestAReplacedRequestTakesNoOldAnswer: a press meant for the request that went
// away does nothing, and the new one takes one answer.
func TestAReplacedRequestTakesNoOldAnswer(t *testing.T) {
	for name, open := range map[string]func(r *askRig){"on Home": func(*askRig) {}, "on its page": func(r *askRig) { r.openItem("a1") }} {
		t.Run(name, func(t *testing.T) {
			r := askApp(t, 393, 852, heldBash("r1", "ls"))
			open(r)
			p := centre(r.at("Allow once"))
			r.Press(p, 0)
			r.Frame()
			r.items(heldBash("r2", "touch build"))
			r.Advance(50 * time.Millisecond)
			r.Release(p)
			r.Advance(50 * time.Millisecond)
			r.ClickAt(p)
			r.Advance(50 * time.Millisecond)
			r.answers()
			r.sees("This is a new request.")
			r.pass(time.Second)
			r.tap("Allow once")
			r.ClickAt(p)
			r.pass(time.Second)
			r.answers(answered{Kind: "decide", Request: "r2", Decision: dc.DecideOnce})
		})
	}
}

// TestTwoTapsAnswerOneQuestion: the next question comes to the place of the one
// before. The second tap of a double tap does not answer it.
func TestTwoTapsAnswerOneQuestion(t *testing.T) {
	first := heldBash("r1", "ls")
	first.Since = 1
	next := otherAgent(first)
	next.Summary = "approve Bash: touch build"
	for name, tc := range map[string]struct {
		w, h float32
		open func(r *askRig)
	}{
		"the cards of Home": {393, 852, func(*askRig) {}},
		"beside the list":   {1280, 800, func(*askRig) {}},
		"a page beside it":  {1280, 800, func(r *askRig) { r.openItem("a1") }},
		"over a terminal": {393, 852, func(r *askRig) {
			r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
		}},
	} {
		t.Run(name, WithWorkers(func(t *testing.T) {
			r := askApp(t, tc.w, tc.h, first, next)
			tc.open(r)
			r.settle()
			p := centre(r.at("Allow once"))
			r.ClickAt(p)
			synctest.Wait()
			r.until("no answer went out", func() bool { return len(r.b.sent()) == 1 })
			r.items(next)
			for range 10 {
				r.Advance(20 * time.Millisecond)
				r.ClickAt(p)
			}
			synctest.Wait()
			r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideOnce})
			r.settle()
			r.sees("touch build")
			r.tap("Allow once")
			r.until("the next question takes no answer", func() bool { return len(r.b.sent()) == 2 })
		}))
	}
}

// TestAntigravityAnswersAreTheDesktopOnes: the question over the page offers what
// the daemon can press, in the words of the desktop, and the terminal for the
// rest.
func TestAntigravityAnswersAreTheDesktopOnes(t *testing.T) {
	approval := dc.AttentionItem{ID: "g1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Name: "reader", Harness: "antigravity", Summary: "approve Command: ls -la"}
	for name, tc := range map[string]struct {
		item  dc.AttentionItem
		p     dc.Prompt
		press string
		want  answered
	}{
		"in this chat": {approval, dc.Prompt{Actions: []string{"approve", "approve_always", "deny"}}, "Allow in this chat", answered{Kind: "approve_always", Request: "p1"}},
		"reject":       {approval, dc.Prompt{Actions: []string{"approve", "deny"}}, "Reject", answered{Kind: "deny", Request: "p1"}},
		"skip":         {question("q1"), dc.Prompt{Actions: []string{"choose", "text", "skip"}, Options: []dc.PromptOption{{N: 1, Label: "Blue"}, {N: 2, Label: "Write-in answer"}}}, "Skip", answered{Kind: "skip", Request: "p1"}},
		"choose":       {question("q1"), dc.Prompt{Actions: []string{"choose"}, Options: []dc.PromptOption{{N: 1, Label: "Blue"}, {N: 2, Label: "Green"}}}, "Green", answered{Kind: "choose", Request: "p1", Value: "2"}},
		"no answer":    {question("q1"), dc.Prompt{}, openPaneToAnswer, answered{}},
	} {
		t.Run(name, func(t *testing.T) {
			r := askApp(t, 393, 852)
			tc.p.Found, tc.p.PromptID, tc.p.Harness = true, "p1", "antigravity"
			r.b.prompt = tc.p
			r.items(tc.item)
			r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
			r.until("the answer does not show", func() bool { _, ok := r.AccessNamed(tc.press); return ok })
			r.settle()
			if n := r.at(tc.press); n.Bounds.H < 48 {
				t.Errorf("%s is %v high", tc.press, n.Bounds.H)
			}
			if r.HasText("Write-in answer") {
				t.Error("the text box and an option do the same")
			}
			r.tap(tc.press)
			if tc.want == (answered{}) {
				if to := r.page(); to.Kind != routePane {
					t.Fatalf("the terminal does not open: %+v", to)
				}
				return
			}
			r.until("no answer went out", func() bool { return len(r.b.sent()) == 1 })
			r.answers(tc.want)
		})
	}
}

// TestAKeyHintIsNoQuestion: the last line of a form in a terminal can be its
// keys. The person reads the question.
func TestAKeyHintIsNoQuestion(t *testing.T) {
	r := askApp(t, 393, 852)
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Enter to select · ↑/↓ to navigate · Esc to cancel", Actions: []string{"choose"}, Options: []dc.PromptOption{{N: 1, Label: "Red"}, {N: 2, Label: "Green"}}}
	r.items(question("q1"))
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.until("no answers", func() bool { return r.shows("Green") })
	r.sees("Which name?")
	if r.shows("to navigate") {
		t.Fatalf("%q", r.Texts())
	}
}

// TestAnAnswerInWords: the text box answers the question that shows, and keeps
// the words when the machine did not take them. Nothing goes out a second time by
// itself.
func TestAnAnswerInWords(t *testing.T) {
	r := askApp(t, 393, 852)
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which name?", Actions: []string{"text"}}
	r.b.err = lost
	r.items(question("q1"))
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.until("no text box", func() bool { _, ok := r.AccessNamed("Answer reader"); return ok })
	r.settle()
	if err := r.Focus("Answer reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("blue")
	r.settle()
	r.tap("Send")
	r.until("the question does not come back", func() bool { return r.shows("refused") })
	r.pass(time.Minute)
	r.answers(answered{Kind: "text", Request: "p1", Value: "blue"})
	r.sees("blue")
	r.tap("Send")
	r.until("the words do not go again", func() bool { return len(r.b.sent()) == 2 })
}

// TestAReasonComesBackWhenTheRejectFails: the words of a reject that did not go
// stay in the box, and go to the message box of the agent when the request
// closes.
func TestAReasonComesBackWhenTheRejectFails(t *testing.T) {
	r := askApp(t, 393, 852, heldBash("r1", "ls"))
	r.b.err = lost
	r.openItem("a1")
	if err := r.Focus("Reject and say why"); err != nil {
		t.Fatal(err)
	}
	r.Type("use the test database")
	r.settle()
	r.tap("Send")
	r.until("the page does not say why", func() bool { return r.shows("refused") })
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideDeny, Message: "use the test database"})
	r.sees("use the test database")
	r.items()
	r.settle()
	if got := r.a.draft(talkDraft + Route{Machine: "devbox", Session: "web", Window: "w1"}.key()).Peek(); got != "use the test database" {
		t.Fatalf("the closed request took the reason with it: %q", got)
	}
}

// TestLargeTextCutsNoAnswer: at large text a long word of an edit stays inside
// its box, and the buttons keep their whole labels.
func TestLargeTextCutsNoAnswer(t *testing.T) {
	word := "time.Now().Before(t.ExpiresAtOrAfterTheRefreshSkew)"
	edit := heldBash("r2", "")
	edit.Summary, edit.HeldEdit = "approve Edit: token.go", true
	r := askApp(t, 390, 844, heldBash("r1", "ls"))
	r.SetZoom(1.4)
	r.settle()
	for _, name := range []string{"Allow once", "Reject"} {
		if b := r.at(name).Bounds; b.W < r.a.pill(name)*1.4 || b.X+b.W > 390 {
			t.Errorf("%s is at %v", name, b)
		}
	}
	r.b.approval = dc.Approval{EditSHA: "e1", Edit: &dc.HeldEdit{Tool: "Edit", Path: "token.go", Hunks: []dc.EditHunk{{Old: word, New: "x"}}}}
	r.items(edit)
	r.openItem("a1")
	r.until("the edit does not show", func() bool { return r.HasText(word) })
	r.settle()
	if box, ok := r.Find(word); !ok || box.X+box.W > 390-margin || box.H < 56 {
		t.Errorf("the edit is at %v (shown %v)", box, ok)
	}
}

// TestLargeTextKeepsTheAnswers: at the largest text of the device each answer is
// on the screen, over the pane, in the conversation and on its page.
func TestLargeTextKeepsTheAnswers(t *testing.T) {
	for _, size := range [][2]float32{{360, 640}, {390, 844}, {844, 390}, {800, 1280}, {1280, 800}} {
		for _, scale := range []float32{1.3, 1.8} {
			for name, open := range map[string]func(r *askRig){
				"Home": func(*askRig) {},
				"page": func(r *askRig) { r.openItem("a1") },
				"terminal": func(r *askRig) {
					r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
				},
				"conversation": func(r *askRig) {
					r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
				},
			} {
				t.Run(fmt.Sprint(name, size, scale), func(t *testing.T) {
					r := askApp(t, size[0], size[1])
					r.SetPreferences(ui.Preferences{TextScale: scale})
					it := heldBash("r1", "go test ./internal/auth/... -run Refresh -count=1")
					it.Options, it.AlwaysScope = []string{"once", "always", "deny"}, []string{"Bash(go test:*)"}
					r.items(it)
					open(r)
					r.settle()
					if line := "reader asks to run a command"; name == "terminal" || name == "conversation" {
						if _, small := r.AccessNamed(line); small {
							r.tap(line)
						}
						if _, small := r.AccessNamed("Look: reader"); small {
							r.tap("Look: reader")
						}
					}
					if size[1] == 390 && scale == 1.8 {
						r.sees("Run this command?")
						r.Scroll(ui.Point{X: size[0] - 60, Y: size[1] - 60}, 0, 4000)
						r.settle()
						if b := r.at("Reject").Bounds; b.Y+b.H > size[1] {
							t.Errorf("Reject stays under the edge at %v", b)
						}
						return
					}
					for _, name := range []string{"Allow once", "Reject"} {
						if box, ok := r.Find("Run this command?"); name == "Allow once" && (!ok || box.Y < 0) {
							t.Errorf("the question is at %v (shown %v)", box, ok)
						}
						at := r.at
						if name == "Allow once" {
							at = func(string) ui.AccessInfo { return r.allow(size[0], size[1]) }
						}
						b := at(name).Bounds
						if b.X < 0 || b.X+b.W > size[0] || b.Y < 0 || name == "Allow once" && b.Y+b.H > size[1] || b.H < 44 {
							t.Errorf("%s is at %v", name, b)
						}
						r.Scroll(centre(at(name)), 0, 400)
						r.settle()
						if b := r.at("Reject").Bounds; b.Y+b.H > size[1] {
							t.Errorf("the answers stay under the edge at %v", b)
						}
					}
				})
			}
		}
	}
}

// TestARiskSaysWhyOnce: each rule has one line, and Allow once is not the main
// button.
func TestARiskSaysWhyOnce(t *testing.T) {
	it := heldBash("r1", "rm -rf build")
	it.Risk = []string{"recursive delete", "outside the worktree"}
	r := askApp(t, 393, 852)
	r.b.approval = dc.Approval{Target: "rm -rf build", Risk: []dc.RiskReason{{Rule: "recursive delete", Why: "deletes a tree of files without asking"}}}
	r.items(it)
	r.openItem("a1")
	r.until("the page does not say why", func() bool { return r.shows("This deletes a tree of files without asking.") })
	r.sees("This writes outside the pane's worktree.")
	if r.shows("recursive delete") {
		t.Errorf("the page says a rule twice: %q", r.Texts())
	}
	row, _ := r.a.itemRow(r.page())
	for _, b := range r.a.askButtons(row, r.a.askOf(row)) {
		if b.kind.look() == lookMain {
			t.Errorf("%s is the main button", b.label)
		}
	}
}

// TestMoreAnswersOpenInPlace: a card over the pane has no room for all answers.
// The rest comes on the same card, says what it allows, and takes no press in
// the moment that the buttons move.
func TestMoreAnswersOpenInPlace(t *testing.T) {
	it := heldBash("r1", "go test ./...")
	it.Options, it.AlwaysScope = []string{"once", "always", "deny"}, []string{"Bash(go test:*) for this session"}
	r := askApp(t, 393, 852, it)
	r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.settle()
	scope := "Always allow: each command that starts with go test, in this session."
	if r.shows("Always allow go test") || r.shows(scope) {
		t.Fatal("the small card shows an answer that it has no room for")
	}
	if err := r.Click("More answers"); err != nil {
		t.Fatal(err)
	}
	r.Advance(50 * time.Millisecond)
	r.sees(scope)
	r.ClickAt(centre(r.at("Always allow go test")))
	r.Advance(50 * time.Millisecond)
	r.answers()
	r.settle()
	r.tap("Always allow go test")
	r.pass(time.Second)
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideAlways})
}

// TestAQuestionStandsInItsPane: on a tablet the question of a pane is at the
// bottom of that pane, also when the person works in the other one. The last
// lines of the terminal move above it, and the other pane keeps its place.
func TestAQuestionStandsInItsPane(t *testing.T) {
	r := askApp(t, 1280, 800, heldBash("r1", "go test ./..."))
	r.b.tree = &Tree{Row: true, Ratio: 0.5, A: &Tree{Pane: "w1"}, B: &Tree{Pane: "w2"}}
	pane := func(w string) Route { return Route{Machine: "devbox", Session: "web", Window: w} }
	open := pane("w2")
	open.Kind = routePane
	r.a.SetTab(TabTerminal)
	r.a.Open(open, false)
	r.settle()
	first, other := r.at("Terminal reader").Bounds, r.at("Terminal writer").Bounds
	allow := r.at("Allow once").Bounds
	if allow.X < first.X || allow.X+allow.W > first.X+first.W || allow.X+allow.W > other.X {
		t.Errorf("Allow once is at %v, the panes at %v and %v", allow, first, other)
	}
	if first.Y+first.H > r.at("Later: reader").Bounds.Y {
		t.Errorf("the question covers the terminal: %v", first)
	}
	if other.H <= first.H || r.a.lifted(pane("w2")) != 0 {
		t.Errorf("the other pane moved: %v", other)
	}
	r.tap("Allow once")
	r.pass(time.Second)
	if after := r.at("Terminal reader").Bounds; after.H != other.H {
		t.Errorf("after the answer the pane is %v, the other %v", after, other)
	}
}

// TestASmallTileNamesItsAgent: a tile of a quarter of the screen shows the whole
// name of its agent and the whole count of the questions that follow.
func TestASmallTileNamesItsAgent(t *testing.T) {
	const name = "schema-drift-check"
	items := []dc.AttentionItem{heldBash("r1", "go vet")}
	items[0].Name = name
	for i := range 3 {
		it := otherAgent(heldBash("", "ls"))
		it.ID, it.RequestID, it.Since = "b"+itoa(i), "other"+itoa(i), it.Since+int64(i)
		items = append(items, it)
	}
	pane := func(w string) *Tree { return &Tree{Pane: w} }
	shown := func(w float32, tree *Tree) (who, more ui.Rect, r *askRig) {
		r = askApp(t, w, 834, items...)
		r.set(func(m *Machine) { m.State.Agents[0].Name = name })
		if r.b.tree = tree; !tree.Row {
			r.b.wins = nil
		} else {
			for _, id := range []string{"w3", "w4", "w5", "w6", "w7"} {
				r.b.wins = append(r.b.wins, dc.WindowRow{ID: id, Title: "tests " + id})
			}
		}
		r.a.SetTab(TabTerminal)
		r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
		r.settle()
		later := r.at("Later: " + name).Bounds
		for _, n := range r.AccessAll() {
			switch b := n.Bounds; {
			case b.Y+b.H < later.Y || b.Y > later.Y+later.H:
			case n.Name == name:
				who = b
			case strings.HasPrefix(n.Name, "3 more"):
				more = b
			}
		}
		return who, more, r
	}
	wide, count, _ := shown(1366, pane("w1"))
	who, more, r := shown(1366, &Tree{Row: true, Ratio: 0.25, A: pane("w3"), B: &Tree{Row: true, Ratio: 1.0 / 3, A: pane("w1"), B: &Tree{Row: true, Ratio: 0.5, A: pane("w4"), B: pane("w2")}}})
	if wide.W == 0 || who.W < wide.W-1 && who.H < 2*wide.H {
		t.Errorf("the name has %v, of %v: %q", who, wide, r.Texts())
	}
	if more.W < count.W*0.4 || count.W == 0 {
		t.Errorf("the count has %v, of %v", more, count)
	}
}

// TestALongCommandIsConfirmed: a command of 40 lines can be allowed after the
// person read it to its end. The page then says that all of it was there, keeps
// the risk beside the buttons, and starts again when the command changes.
func TestALongCommandIsConfirmed(t *testing.T) {
	const w, h = 360, 640
	cmd := func(word string) string {
		var lines []string
		for i := range 40 {
			lines = append(lines, "echo "+word+" "+itoa(100+i))
		}
		return strings.Join(lines, "\n")
	}
	const risk, seen = "This writes outside the pane's worktree.", "40 lines. You saw all of them."
	it := heldBash("r1", "echo first 100…")
	it.Risk = []string{"outside the worktree"}
	r := askApp(t, w, h, it)
	r.b.approval = dc.Approval{Target: cmd("first")}
	r.openItem("a1")
	r.until("the command does not show", func() bool { return r.HasText(cmd("first")) })
	r.settle()
	inSight := func(name string) {
		t.Helper()
		shown := false
		for _, n := range r.AccessAll() {
			b := n.Bounds
			shown = shown || n.Name == name && b.H > 0 && b.Y >= 64 && b.Y+b.H <= r.at("Reject").Bounds.Y+r.at("Reject").Bounds.H
		}
		if !shown {
			t.Fatalf("%q is not on the screen: %q", name, r.Texts())
		}
	}
	if r.HasText(seen) {
		t.Fatal("the page says that the person saw all lines at the start")
	}
	r.allow(w, h)
	inSight(seen)
	r.tap("Allow once")
	r.at(pressAgain)
	inSight(seen)
	inSight(risk)
	r.answers()

	next := it
	next.RequestID = "r2"
	r.b.approval = dc.Approval{Target: cmd("other")}
	r.items(next)
	r.settle()
	r.until("the new command does not show", func() bool { return r.HasText(cmd("other")) })
	r.pass(time.Second)
	if box, ok := r.Find(cmd("other")); !ok || box.Y < 64 {
		t.Errorf("the new command starts at %v", box)
	}
	r.at("Read more")
	if r.HasText(seen) || r.HasText(pressAgain) {
		t.Errorf("the new command counts as read: %q", r.Texts())
	}
	r.answers()
	r.allow(w, h)
	r.tap("Allow once")
	r.pass(time.Second)
	r.tap(pressAgain)
	r.pass(time.Second)
	r.answers(answered{Kind: "decide", Request: "r2", Decision: dc.DecideOnce})
}

// TestTheTextGrowsUnderAQuestion: the person makes the text larger while the page
// of a question is open. The page finds its places once, and the request can be
// read and allowed.
func TestTheTextGrowsUnderAQuestion(t *testing.T) {
	it := heldBash("r1", "rm -rf .terraform && terraform apply -auto-approve && git push --force")
	it.Risk = []string{"recursive delete", "force push", "infrastructure", "outside the worktree"}
	for _, h := range []float32{667, 852, 932} {
		for _, scale := range []float32{1.65, 1.94, 2.35, 2.76, 3.12} {
			t.Run(fmt.Sprint(h, scale), func(t *testing.T) {
				r := askApp(t, 393, h, it)
				r.SetInsets(59, 0, 34, 0)
				r.openItem("a1")
				r.pass(time.Second)
				r.SetPreferences(ui.Preferences{TextScale: scale})
				var ys []float32
				for range 60 {
					r.Advance(50 * time.Millisecond)
					ys = append(ys, r.at("Reject").Bounds.Y)
				}
				moves := 0
				for i := range ys[20:] {
					if ys[20+i] != ys[19+i] {
						moves++
					}
				}
				if moves > 0 {
					t.Fatalf("Reject moved %d times after a second: %v", moves, ys)
				}
				r.allow(393, h)
			})
		}
	}
}

// TestBeforeThis: the page of a question says what the agent did before it. The
// answers are at the thumb on a phone and under the question on a tablet.
func TestBeforeThis(t *testing.T) {
	step := func(id, target, status string) appui.Entry {
		return appui.Entry{ID: id, Role: "assistant", Kind: "tool_call", Tool: "Read", Target: target, Status: status, ToolID: id}
	}
	for name, tc := range map[string]struct {
		w, h  float32
		under bool
	}{"phone": {393, 852, false}, "tablet": {1280, 800, true}} {
		t.Run(name, func(t *testing.T) {
			r := askApp(t, tc.w, tc.h, heldBash("r1", "go test ./..."))
			r.b.talk = appui.Page{Cursor: "c1", Entries: []appui.Entry{
				step("s0", "before.go", "ok"),
				{ID: "p", Role: "user", Kind: "text", Text: "Fix the login."},
				step("s1", "one.go", "ok"), step("s2", "two.go", "ok"), step("s3", "three.go", "ok"), step("s4", "four.go", "ok"),
				{ID: "n", Role: "assistant", Kind: "text", Text: "Now the tests."},
				step("s5", "five.go", "running"),
			}}
			r.openItem("a1")
			r.until("the page does not say what came before", func() bool { return r.HasText("Now the tests.") })
			r.settle()
			for file, want := range map[string]bool{"before.go": false, "one.go": false, "two.go": true, "three.go": true, "four.go": true, "five.go": false} {
				if got := r.HasText("Read " + file); got != want {
					t.Errorf("the step on %s shows: %v", file, got)
				}
			}
			before, _ := r.Find("Before this")
			if allow := r.at("Allow once").Bounds; (allow.Y < before.Y) != tc.under {
				t.Errorf("Allow once is at %v, what came before at %v", allow, before)
			}
			r.tap("Open the conversation")
			r.settle()
			if top, _ := r.a.top(); top.Kind != routeTalk {
				t.Errorf("the link opens %v", top.Kind)
			}
		})
	}
}

// TestARiskyRequestTakesTwoPresses: one press on Allow once sends nothing when
// the command matches a risk rule. The second press sends one answer. Home does
// not allow it at all.
func TestARiskyRequestTakesTwoPresses(t *testing.T) {
	it := heldBash("r1", "rm -rf build")
	it.Risk = []string{"recursive delete"}
	it.Options, it.AlwaysScope = []string{"once", "always", "deny"}, []string{"Bash(rm:*)"}
	r := askApp(t, 390, 844, it)
	if _, ok := r.AccessNamed("Allow once"); ok {
		t.Fatal("the card of Home allows a risky command")
	}
	r.tap("Review")
	if r.shows("Always allow") {
		t.Fatal("the page offers to always allow a risky command")
	}
	r.tap("Allow once")
	r.pass(time.Second)
	r.answers()
	r.tap(pressAgain)
	r.until("no answer went out", func() bool { return len(r.b.sent()) > 0 })
	r.pass(time.Second)
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideOnce})
}

// TestNoNoticeCoversTheAnswers: the answers stay free of the notices, old and
// new.
func TestNoNoticeCoversTheAnswers(t *testing.T) {
	r := askApp(t, 390, 844, heldBash("build", "go test ./..."))
	r.a.Toast("Answered location")
	r.settle()
	r.sees("Answered location")
	r.openItem("a1")
	if r.shows("Answered location") {
		t.Fatal("an old notice is over the page")
	}
	r.a.Toast("Copied")
	r.settle()
	if box, ok := r.Find("Copied"); !ok || box.Y+box.H > r.at("Reject").Bounds.Y {
		t.Fatalf("the notice at %v is over the answers at %v", box, r.at("Reject").Bounds)
	}
}

// TestNoticeActionsAtLargeText: a narrow notice keeps its action above the
// keyboard. On a fold the notice leaves the question free.
func TestNoticeActionsAtLargeText(t *testing.T) {
	for _, d := range []struct {
		name, text, action string
		w, h, bottom       float32
	}{
		{"phone", "Snoozed billing-service-integration-tests for 1 hour.", "Undo", 320, 568, 253},
		{"landscape", "Snoozed billing-service-integration-tests for 1 hour.", "Undo", 568, 320, 160},
		{"fold", "Closed api-migration.", "Open again", 701, 841, 20},
	} {
		t.Run(d.name, func(t *testing.T) {
			r := askApp(t, d.w, d.h, heldBash("build", "go test ./..."))
			r.SetPreferences(ui.Preferences{TextScale: 2})
			if d.name != "fold" {
				r.a.Open(Route{Kind: routeActions, Title: "All actions"}, false)
				r.settle()
			}
			r.SetInsets(20, 0, d.bottom, 0)
			r.settle()
			var done atomic.Bool
			r.a.sayWith(d.text, d.action, func() error { done.Store(true); return nil })
			r.settle()
			box := r.at(d.text + " " + d.action).UnclippedBounds
			button := r.at(d.action).UnclippedBounds
			if box.X < margin || box.X+box.W > d.w-margin || box.Y < 20 || box.Y+box.H > d.h-d.bottom {
				t.Errorf("notice %v leaves the visible area", box)
			}
			if button.W < touch || button.H < touch || button.X < box.X || button.X+button.W > box.X+box.W || button.Y < box.Y || button.Y+button.H > box.Y+box.H {
				t.Errorf("action %v does not fit notice %v", button, box)
			}
			if d.name == "fold" {
				if answer := r.at("Allow once").UnclippedBounds; box.Y+box.H > answer.Y {
					t.Errorf("notice %v reaches the answer at %v", box, answer)
				}
			} else if field := r.at("Search").UnclippedBounds; box.Y < field.Y+field.H && box.Y+box.H > field.Y {
				t.Errorf("notice %v reaches the field at %v", box, field)
			}
			r.tap(d.action)
			r.until("the action did not run", done.Load)
		})
	}
}

// TestANoticeStaysOffTheNextQuestion: the notice of an answer in a terminal does
// not lie over the answers of the question that follows.
func TestANoticeStaysOffTheNextQuestion(t *testing.T) {
	for _, kind := range []routeKind{routePane, routeTalk} {
		r := askApp(t, 393, 852, heldBash("r1", "ls"))
		r.a.Open(Route{Kind: kind, Machine: "devbox", Session: "web", Window: "w1"}, false)
		r.settle()
		r.tap("Allow once")
		r.items(otherAgent(heldBash("", "touch build")), heldBash("r2", "make"))
		r.until("the next question does not come", func() bool { return r.shows("make") && r.shows("Allowed once for reader") })
		r.settle()
		box, ok := r.Find("Allowed once for reader")
		if card := r.at("Later: reader").Bounds; !ok || box.Y+box.H > card.Y {
			t.Fatalf("route %d: the notice at %v is over the question at %v", kind, box, card)
		}
	}
}

// TestAnAnswerOnItsWayIsNotAClosedQuestion: the machine takes a request off its
// list before the app has the reply to its answer. The app does not say that
// another person closed it.
func TestAnAnswerOnItsWayIsNotAClosedQuestion(t *testing.T) {
	r := askApp(t, 393, 852, heldBash("r1", "ls"))
	r.b.hold = make(chan struct{})
	r.openItem("a1")
	r.tap("Allow once")
	r.items()
	r.settle()
	if r.shows("This question is closed.") {
		t.Fatalf("%q", r.Texts())
	}
	close(r.b.hold)
	r.until("the app does not say what it did", func() bool { return r.shows("Allowed once for reader") })
}

// TestHomeAnswersAShortQuestion: a question with few short answers takes one
// touch on Home. One with long answers opens.
func TestHomeAnswersAShortQuestion(t *testing.T) {
	ask := dc.AttentionItem{ID: "h1", Kind: dc.AttentionAsk, RequestID: "q9", Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "Deploy to staging?", Options: []string{"yes", "no"}}
	r := askApp(t, 393, 852, ask)
	r.pass(time.Second)
	r.tap("no")
	r.until("no answer went out", func() bool { return len(r.b.sent()) > 0 })
	r.answers(answered{Kind: "ask", Request: "q9", Value: "no"})
	ask.ID, ask.RequestID, ask.Options = "h2", "q10", []string{"yes", strings.Repeat("a long answer ", 4)}
	r.items(ask)
	r.pass(time.Minute)
	r.at("Answer")
	if _, ok := r.AccessNamed("yes"); ok {
		t.Fatal("a long answer is cut on Home")
	}
}

// TestHomeAllowsForGood: the lasting answer is behind More answers and names
// what it allows. A risky command has none on Home.
func TestHomeAllowsForGood(t *testing.T) {
	it := heldBash("r1", "go test ./...")
	it.Options, it.AlwaysScope = []string{"once", "always", "deny"}, []string{"Bash(go test:*)"}
	r := askApp(t, 393, 852, it)
	r.pass(time.Second)
	if _, ok := r.AccessNamed("Always allow go test"); ok {
		t.Fatal("the lasting answer shows before the person asks for more")
	}
	r.tap("More answers")
	r.answers()
	r.tap("Always allow go test")
	r.until("no answer went out", func() bool { return len(r.b.sent()) > 0 })
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideAlways})
	risky := heldBash("r2", "rm -rf build")
	risky.Risk, risky.Options, risky.AlwaysScope = []string{"recursive delete"}, it.Options, []string{"Bash(rm:*)"}
	r = askApp(t, 393, 852, risky)
	r.at("Review")
	if _, ok := r.AccessNamed("More answers"); ok {
		t.Fatal("the card of a risky command offers more answers")
	}
}

// TestAQuestionWaitsForTheLink: a page of a question stays while the machine is
// away, and closes when a new list of the machine does not have it.
func TestAQuestionWaitsForTheLink(t *testing.T) {
	for _, w := range []float32{390, 1280} {
		it := heldBash("q1", "go test ./...")
		r := askApp(t, w, 844, it)
		r.openItem("a1")
		r.link(dc.TransportDown, 1)
		r.items()
		r.settle()
		if _, ok := r.AccessNamed("Allow once"); ok || !r.shows("You can answer when it connects again.") {
			t.Fatal(r.Texts())
		}
		r.link(dc.TransportUp, 0)
		r.settle()
		r.sees("Run this command?")
		r.items(it)
		r.link(dc.TransportUp, 1)
		r.settle()
		r.at("Allow once")
		r.items()
		r.settle()
		r.sees("This question is closed.")
		if _, open := r.a.peekTop(); open {
			t.Fatal("the page of a closed question stays")
		}
	}
}

// TestAnAnswerClearsTheQuestionAtOnce: Home does not show a question again while
// its machine still lists it. An answer keeps the app running until it arrived.
func TestAnAnswerClearsTheQuestionAtOnce(t *testing.T) {
	runs := make(chan string, 9)
	r := askAppWith(t, 393, 852, Hooks{KeepRunning: func(string) func() {
		runs <- "start"
		return func() { runs <- "end" }
	}}, heldBash("r1", "ls"), otherAgent(question("q")))
	r.b.hold = make(chan struct{})
	r.sees("2 need you")
	r.tap("Allow once")
	r.sees("Sending")
	if len(runs) != 1 {
		t.Fatalf("%d calls before the answer arrived", len(runs))
	}
	close(r.b.hold)
	r.until("the question stays", func() bool { return r.HasText("1 needs you") })
	r.sees("Allowed once for reader")
	if r.shows("Run this command?") || len(runs) != 2 {
		t.Fatalf("%d calls: %q", len(runs), r.Texts())
	}
	r.pass(askDone)
	r.sees("2 need you")
}

// TestAWorkerShowsItsWholeCommand: a question that the person reached from the
// lead of its agent takes no answer before the whole command is there.
func TestAWorkerShowsItsWholeCommand(t *testing.T) {
	r := askApp(t, 393, 852, heldBash("r1", "ls"))
	r.a.Open(Route{Kind: routeItem, Machine: "devbox", Session: "web", Window: "w1", Label: "a1", N: fromLead}, false)
	r.settle()
	r.sees("The command is unavailable. Check the terminal.")
	r.tap("Allow once")
	r.pass(time.Second)
	r.answers()
	r.a.back()
	r.settle()
	r.b.approval.Target = "ls -la"
	r.items(heldBash("r2", "ls"))
	r.a.Open(Route{Kind: routeItem, Machine: "devbox", Session: "web", Window: "w1", Label: "a1", N: fromLead}, false)
	r.until("the command does not show", func() bool { return r.HasText("ls -la") })
	r.settle()
	r.tap("Allow once")
	r.until("no answer went out", func() bool { return len(r.b.sent()) == 1 })
}

// TestNoRightNoAnswer: a device that may not answer says so, and shows how to
// allow it.
func TestNoRightNoAnswer(t *testing.T) {
	r := askApp(t, 393, 852)
	r.set(func(m *Machine) {
		m.Rights = Rights{May: map[string]bool{"list": true, "respond": false}, Table: "[hosts.tab-1]"}
	})
	r.items(heldBash("r1", "ls"))
	for _, at := range []string{"on Home", "on its page"} {
		if at != "on Home" {
			r.openItem("a1")
		}
		r.settle()
		r.sees("devbox does not let this device answer agents.")
		for _, name := range []string{"Allow once", "Reject", "Reject and say why"} {
			if _, ok := r.AccessNamed(name); ok {
				t.Errorf("%s: %q shows", at, name)
			}
		}
		r.tap(howToAllow)
		r.sees("allow = [..., \"respond\"]")
		r.tap("OK")
	}
	r.answers()
}

// TestAwayReadsNothing: the app reads no prompt while it is out of sight, and
// reads again when it comes back.
func TestAwayReadsNothing(t *testing.T) {
	r := askApp(t, 393, 852)
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which name?", Actions: []string{"text"}}
	r.items(question("q1"))
	r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
	count := func() int {
		r.b.mu.Lock()
		defer r.b.mu.Unlock()
		return r.b.reads
	}
	r.until("no read", func() bool { return count() > 0 })
	r.a.SetAway(true)
	r.settle()
	was := count()
	for range 10 {
		r.pass(promptEvery)
	}
	if n := count(); n != was {
		t.Fatalf("%d reads out of sight", n-was)
	}
	r.a.SetAway(false)
	r.until("no read after the return", func() bool { return count() > was })
	r.settle()
	was = count()
	r.pass(promptEvery)
	r.until("no second read", func() bool { return count() > was })
}

// TestTheQuestionComesToThePerson: the question of the agent on the screen shows
// in full. Another one is a line, opens in place, and goes away for later.
func TestTheQuestionComesToThePerson(t *testing.T) {
	r := askApp(t, 393, 852)
	r.items(otherAgent(heldBash("", "touch build")))
	r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.settle()
	r.sees("writer asks to run a command")
	if _, ok := r.AccessNamed("Allow once"); ok {
		t.Fatal("the question of another agent takes the screen")
	}
	r.tap("writer asks to run a command")
	r.sees("touch build")
	r.at("Allow once")
	r.tap("Later: writer")
	if r.shows("writer asks to run a command") {
		t.Fatalf("the question stays: %q", r.Texts())
	}
	r.a.SetAway(true)
	r.settle()
	r.a.SetAway(false)
	r.settle()
	r.sees("writer asks to run a command")
	r.items(otherAgent(heldBash("", "touch build")), heldBash("r1", "ls"))
	r.settle()
	r.sees("1 more")
	r.tap("Allow once")
	r.until("the next question does not follow in full", func() bool { return r.shows("touch build") })
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideOnce})
	if to := r.page(); to.Kind != routePane {
		t.Fatalf("the person is on another page: %+v", to)
	}
}

// TestAQuestionTakesNoText: a question that comes while the person writes is one
// line, and leaves the message box and its text alone. A touch opens it in place
// of the box, and Later brings the box back.
func TestAQuestionTakesNoText(t *testing.T) {
	r := askApp(t, 393, 852)
	r.items()
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.settle()
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("half a ")
	r.settle()
	r.items(heldBash("r1", "ls"))
	r.settle()
	r.sees("reader asks to run a command")
	if _, ok := r.AccessNamed("Allow once"); ok {
		t.Fatal("the question opens while the person writes")
	}
	r.Type("thought")
	r.settle()
	r.sees("half a thought")
	r.tap("reader asks to run a command")
	r.at("Allow once")
	if _, ok := r.AccessNamed("Message reader"); ok {
		t.Fatal("two boxes take text")
	}
	r.tap("Reject and say why")
	if err := r.Focus("Reject and say why"); err != nil {
		t.Fatal(err)
	}
	r.Type("no")
	r.settle()
	r.at("Allow once")
	r.tap("Later: reader")
	r.at("Message reader")
	r.sees("half a thought")
	r.answers()
}

// TestTheReasonStaysOpen: the field for a reason stays with its text while the
// keyboard comes and leaves little room, on each page that has it, and when the
// card of the question is built again. One touch opens the field and the
// keyboard.
func TestTheReasonStaysOpen(t *testing.T) {
	windows := []struct{ h, top, bottom, keyboard float32 }{{852, 59, 34, 380}, {852, 59, 34, 336}, {480, 20, 0, 216}}
	for _, kind := range []routeKind{routePane, routeItem, routeTalk} {
		for _, w := range windows {
			for _, scale := range []float32{1, 1.3, 1.8} {
				t.Run(fmt.Sprint(kind, w.h, w.keyboard, scale), func(t *testing.T) {
					if w.h < 852 && scale > 1.3 {
						t.Skip("no phone is this low with text this large")
					}
					if kind == routeTalk && w.h < overRoom*scale || kind == routePane && w.h < 852 {
						t.Skip("a page this low shows one line that opens the page of the question")
					}
					reasonStays(t, kind, w.h, ui.Insets{Top: w.top, Bottom: w.bottom}, w.keyboard, scale)
				})
			}
		}
	}
}

func reasonStays(t *testing.T, kind routeKind, high float32, safe ui.Insets, keyboard, scale float32) {
	const field = "Reject and say why"
	it := heldBash("r1", "rm -rf build")
	it.Risk = []string{"recursive delete", "outside the worktree"}
	r := askApp(t, 393, high, it)
	r.SetPreferences(ui.Preferences{TextScale: scale})
	r.SetInsets(safe.Top, 0, safe.Bottom, 0)
	r.a.Open(Route{Kind: kind, Machine: "devbox", Session: "web", Window: "w1", Label: map[bool]string{true: "a1"}[kind == routeItem]}, false)
	r.settle()
	for i := 0; i < 40 && r.at(field).Bounds.H < 40; i++ {
		r.Scroll(ui.Point{X: 200, Y: high * 0.6}, 0, 40)
		r.settle()
	}
	r.tap(field)
	typed := ""
	on := func(step float32) {
		t.Helper()
		if is, _ := r.TextInputActive(); !is {
			t.Fatalf("the keyboard closes at %.0f: %q", step, r.Texts())
		}
		if n, ok := r.AccessByRole(ui.RoleTextField, field); !ok || n.Value != typed {
			t.Fatalf("the field has %q at %.0f: %q", n.Value, step, r.Texts())
		}
	}
	on(0)
	KeyboardMoves(r.Tester, safe, keyboard, on)
	r.Type("use a copy")
	typed = "use a copy"
	r.pass(time.Second)
	on(keyboard)
	risk, there := r.AccessNamed("This writes outside the pane's worktree.")
	if _, ok := r.AccessNamed("Allow once"); ok && kind != routeItem {
		t.Error("Allow once stands beside the reason not to")
	}
	if allow, ok := r.AccessNamed("Allow once"); ok && (!there || risk.Offscreen) && !allow.Offscreen {
		t.Errorf("the risk is hidden at %v while Allow once is in reach at %v", risk.Bounds, allow.Bounds)
	}
	if b := r.at("Send").Bounds; b.Y < safe.Top || b.Y+b.H > high-keyboard+0.5 || b.H < 44 {
		t.Fatalf("Send is at %v", b)
	}
	KeyboardMoves(r.Tester, ui.Insets{Top: safe.Top, Bottom: keyboard}, safe.Bottom, func(float32) {})
	r.pass(time.Second)
	r.sees("use a copy")
	if kind == routeItem {
		return
	}
	r.items()
	r.settle()
	r.items(it)
	r.pass(time.Second)
	r.sees("use a copy")
	r.at("Send")
}

// TestATapOpensTheRequest: a notification opens its live request. It waits for
// the link, and says so when the request is closed.
func TestATapOpensTheRequest(t *testing.T) {
	held := otherAgent(heldBash("", "ls"))
	r := askApp(t, 1280, 800, question("1"), held)
	r.openItem("1")
	if to := r.page(); to.Kind != routeTalk || to.Window != "w1" {
		t.Fatalf("a question opens %+v", to)
	}
	r.openItem("b1")
	if to := r.page(); to.Kind != routeItem || to.Label != "b1" {
		t.Fatalf("an approval opens %+v", to)
	}
	r.link(dc.TransportConnecting, 1)
	r.items()
	r.openItem("b1")
	r.sees("Connecting to devbox")
	r.link(dc.TransportUp, 0)
	r.settle()
	if r.a.wantAsk == nil {
		t.Fatal("a list from before the link opened decides")
	}
	r.link(dc.TransportUp, 1)
	r.settle()
	r.sees("This is closed. Someone answered it, or the agent went on.")
	if r.a.wantAsk != nil {
		t.Fatal("the app still waits")
	}
	r.link(dc.TransportConnecting, 1)
	r.openItem("b1")
	r.pass(wantFor)
	r.sees("devbox is not connected. The request shows on Home when it connects.")
}

// TestWhatIsOnTheScreen: a request counts as seen only where the person can read
// it.
func TestWhatIsOnTheScreen(t *testing.T) {
	one, two := question("1"), otherAgent(question("2"))
	for _, w := range []float32{390, 1280} {
		r := askApp(t, w, 844, one, two)
		see := func(what, id string, want bool) {
			t.Helper()
			r.settle()
			if on, known := r.a.OnScreen("devbox", id); on != want || !known {
				t.Errorf("%v, %s: %s is on the screen %v (known %v), want %v", w, what, id, on, known, want)
			}
		}
		if _, known := r.a.OnScreen("devbox", "3"); known {
			t.Error("a request that is not in the list is known")
		}
		see("Home", "1", true)
		see("Home", "b1", true)
		r.a.SetTab(TabMore)
		see("More", "1", false)
		r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
		see("the terminal of agent 1", "1", true)
		r.a.SetTab(TabMore)
		see("More", "1", false)
	}
}

// TestTheInboxBelowTheScreen: a request in a card below the screen is not seen.
func TestTheInboxBelowTheScreen(t *testing.T) {
	var items []dc.AttentionItem
	for _, id := range strings.Split("abcdefghijkl", "") {
		it := question(id)
		it.Window, it.Since = "w-"+id, int64(id[0])
		items = append(items, it)
	}
	r := askApp(t, 390, 500, items...)
	first, _ := r.a.OnScreen("devbox", "a")
	last, known := r.a.OnScreen("devbox", "l")
	if !first || last || !known {
		t.Fatalf("first %v, last %v (known %v)", first, last, known)
	}
}

// TestInboxTouchShowsTheThing touches a row of each kind that Home can hold. Each
// touch must show the thing itself with what the person can do.
func TestInboxTouchShowsTheThing(t *testing.T) {
	item := func(kind, summary string) dc.AttentionItem {
		return dc.AttentionItem{ID: "i1", Kind: kind, Session: "web", Window: "w1", Harness: "claude-code", Name: "reader", Summary: summary, Since: 1}
	}
	with := func(it dc.AttentionItem, fn func(*dc.AttentionItem)) dc.AttentionItem {
		fn(&it)
		return it
	}
	failed := func(ag *dc.Agent) {
		ag.State, ag.Reason, ag.Meta = dc.AgentErrored, "the API refused the key", map[string]any{"prompt": "Add a dark mode switch"}
	}
	noPlace := func(it *dc.AttentionItem) { it.Session, it.Window, it.Harness = "", "", "" }
	for name, tc := range map[string]struct {
		item  dc.AttentionItem
		agent func(*dc.Agent)
		row   string
		want  []string
		not   []string
		talk  bool
	}{
		"mail": {item: with(item(dc.AttentionMail, "The build is green"), func(it *dc.AttentionItem) { it.Thread = 7 }), row: "The build is green",
			want: []string{"Mail from reader", "All 214 tests pass on both machines.", "Open the conversation", "Open the terminal"}, not: []string{"An older message"}},
		"failed":          {agent: failed, row: "the API refused the key", want: []string{"reader stopped with an error", "It worked on: Add a dark mode switch", "Open the conversation", "Open the terminal"}},
		"failed item":     {item: item(dc.AttentionErrored, "the API refused the key"), agent: failed, row: "the API refused the key", want: []string{"reader stopped with an error", "Dismiss"}},
		"notice":          {item: with(item(dc.AttentionErrored, "tuios does not start new agents."), func(it *dc.AttentionItem) { noPlace(it); it.Name = "Low memory" }), row: "Low memory on devbox. tuios does not start new agents.", want: []string{"tuios does not start new agents.", "Dismiss"}, not: []string{"stopped with an error", "Open the terminal"}},
		"resume":          {item: with(item(dc.AttentionResume, "claude --resume 4f2a"), func(it *dc.AttentionItem) { it.RiskyFlags = []string{"--dangerously-skip-permissions"} }), row: "It stopped when tuios", want: []string{"Resume reader?", "Resume", "This command turns off safety checks:\n--dangerously-skip-permissions", "claude --resume 4f2a"}},
		"resume waits":    {item: with(item(dc.AttentionResume, "claude --resume 4f2a"), func(it *dc.AttentionItem) { it.WaitsFor = "memory" }), row: "It stopped when tuios", want: []string{"It starts when devbox has enough free memory."}, not: []string{"Resume reader?"}},
		"mail that waits": {item: with(item(dc.AttentionHeldMail, "2 messages for this machine wait on laptop"), func(it *dc.AttentionItem) { noPlace(it); it.Name, it.ForHost = "laptop", "laptop" }), row: "laptop", want: []string{"Mail waits on laptop", "Dismiss"}, not: []string{"Snooze"}},
		"access": {item: with(item(dc.AttentionAsk, "reader asks to answer its workers"), func(it *dc.AttentionItem) {
			it.RequestID, it.Options = "r1", []string{"Yes", "No"}
			it.Access = &dc.AccessAsk{Who: "claude in pane w1", Reason: "Three workers wait.", Meaning: []string{"It can answer their questions."}, Warning: "It can allow commands."}
		}), row: "reader asks to answer its workers", want: []string{"Asked by claude in the pane reader.", "Three workers wait.", "It can answer their questions.", "It can allow commands.", "Answer this on devbox. tuios shows the question on its screen."}, not: []string{"Yes", "No", "Send"}},
		"upgrade": {item: with(item(dc.AttentionAsk, "Upgrade tuios to v0.15.0?"), func(it *dc.AttentionItem) {
			it.RequestID, it.Options, it.Upgrade = "r1", []string{"Yes", "No"}, &dc.UpgradeAsk{}
		}), row: "Upgrade tuios to v0.15.0?", want: []string{"Answer this on devbox. tuios shows the question on its screen."}, not: []string{"Yes", "No"}},
		"ask":      {item: with(item(dc.AttentionAsk, "Ship it now?"), func(it *dc.AttentionItem) { it.RequestID, it.Options = "r1", []string{"Ship", "Wait"} }), row: "Ship it now?", want: []string{"Ship", "Wait"}},
		"question": {item: item(dc.AttentionQuestion, "Which one?"), row: "Which one?", talk: true},
		"done": {agent: func(ag *dc.Agent) {
			ag.State, ag.FinishedUnread, ag.Meta = "done", true, map[string]any{"prompt": "Add a dark mode switch"}
		}, row: "Add a dark mode switch", talk: true},
		"working": {agent: func(ag *dc.Agent) { ag.State, ag.Message = dc.AgentWorking, "Editing split.go" }, row: "Editing split.go", talk: true},
	} {
		for size, wh := range map[string][2]float32{"phone": {393, 852}, "tablet": {1280, 800}} {
			t.Run(name+" "+size, func(t *testing.T) {
				r := askApp(t, wh[0], wh[1])
				r.b.call = func(verb string, p map[string]any, out any) error {
					if verb != "read-agent-messages" || p["thread"] != uint64(7) || p["peek"] != true {
						return nil
					}
					return json.Unmarshal([]byte(`{"messages":[{"from":"w1","to":"human","text":"An older message"},{"from":"human","to":"w1","text":"Tell me when it is green"},{"from":"w1","to":"human","was_unread":true,"text":"The build is green\nAll 214 tests pass on both machines."}]}`), out)
				}
				r.set(func(m *Machine) {
					m.State.Items = nil
					if tc.item.ID != "" {
						m.State.Items = []dc.AttentionItem{tc.item}
					}
					m.State.Agents = []dc.Agent{{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: dc.AgentIdle}}
					if tc.agent != nil {
						tc.agent(&m.State.Agents[0])
					}
				})
				r.settle()
				i := slices.IndexFunc(r.Texts(), func(x string) bool { return strings.Contains(x, tc.row) })
				if i < 0 {
					t.Fatalf("no row says %q: %q", tc.row, r.Texts())
				}
				r.tap(r.Texts()[i])
				if tc.talk {
					if to := r.page(); to.Kind != routeTalk || to.Window != "w1" {
						t.Fatalf("the touch opens %+v", to)
					}
					return
				}
				r.until("the touch does not show the thing", func() bool {
					return r.page().Kind == routeItem && !slices.ContainsFunc(tc.want, func(w string) bool { return !r.shows(w) })
				})
				for _, w := range tc.not {
					if r.HasText(w) {
						t.Errorf("the page shows %q: %q", w, r.Texts())
					}
				}
			})
		}
	}
}

// TestResumeFromHome: Resume asks the daemon to resume that pane, and then shows
// its conversation.
func TestResumeFromHome(t *testing.T) {
	r := askApp(t, 393, 852)
	got := make(chan string, 9)
	r.b.call = func(verb string, p map[string]any, _ any) error {
		if verb == "resume-agent" {
			got <- fmt.Sprint(verb, " ", p["session"], " ", p["window"])
		}
		return nil
	}
	r.items(dc.AttentionItem{ID: "i1", Kind: dc.AttentionResume, Session: "web", Window: "w1", Harness: "claude-code", Name: "reader", Summary: "claude --resume 4f2a"})
	r.openItem("i1")
	r.tap("Resume")
	r.until("the conversation does not open", func() bool { return r.page().Kind == routeTalk })
	if len(got) != 1 || <-got != "resume-agent web w1" {
		t.Fatal("the app did not ask for the pane")
	}
}

// TestSnoozeAndDismiss: the page of an item snoozes it for a time or takes it
// away, leaves, and offers Undo.
func TestSnoozeAndDismiss(t *testing.T) {
	r := askApp(t, 393, 852)
	marks := make(chan string, 9)
	r.a.B = marker{r.b, marks}
	mail := dc.AttentionItem{ID: "i1", Kind: dc.AttentionMail, Session: "web", Window: "w1", Harness: "claude-code", Name: "reader", Summary: "Green"}
	for _, step := range []struct{ tap, then, want, undo string }{
		{"Snooze", "1 hour", "snooze i1", "restore i1"},
		{"Dismiss", "", "dismiss i1", "restore i1"},
	} {
		r.items(mail)
		r.openItem("i1")
		r.tap(step.tap)
		if step.then != "" {
			r.tap(step.then)
		}
		r.until("no Undo", func() bool { _, ok := r.AccessNamed("Undo"); return ok })
		if _, open := r.a.peekTop(); open {
			t.Errorf("%s: the page stays", step.tap)
		}
		r.tap("Undo")
		r.until("the undo did not go", func() bool { return len(marks) == 2 })
		if a, b := <-marks, <-marks; a != step.want || b != step.undo {
			t.Errorf("%s: %q, then %q", step.tap, a, b)
		}
	}
}

type marker struct {
	*askBack
	marks chan string
}

func (m marker) Mark(_ string, p map[string]any) (string, error) {
	m.marks <- fmt.Sprint(p["action"], " ", p["id"])
	return "", nil
}

func (m marker) Dismiss(_, id string) error {
	m.marks <- "dismiss " + id
	return nil
}

// TestTheTerminalTakesItsOwnAnswer: a form that only the terminal can answer
// goes out of the way there, and leads there from every other page.
func TestTheTerminalTakesItsOwnAnswer(t *testing.T) {
	r := askApp(t, 393, 852)
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which name?"}
	r.items(question("q1"))
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.until("no way to the terminal", func() bool { return r.shows(openPaneToAnswer) })
	r.settle()
	r.tap(openPaneToAnswer)
	if to := r.page(); to.Kind != routePane {
		t.Fatalf("the person is on %+v", to)
	}
	r.until("the terminal sends the person away", func() bool { return r.shows("Answer in the terminal") })
	r.tap("Answer in the terminal")
	if r.shows("Which name?") || r.page().Kind != routePane {
		t.Fatalf("the question stays over its terminal: %q", r.Texts())
	}
}

// TestStuckAsksForTheTerminal: a prompt that stays after the answer sends the
// person to the terminal.
func TestStuckAsksForTheTerminal(t *testing.T) {
	r := askApp(t, 393, 852)
	r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Actions: []string{"approve", "deny"}}
	r.b.err = errStuck
	it := heldBash("", "ls")
	r.items(it)
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.until("no answer to press", func() bool { _, ok := r.AccessNamed("Allow once"); return ok })
	r.settle()
	r.tap("Allow once")
	r.until("the page does not say what happened", func() bool { return r.shows(errStuck.Error()) })
	if len(r.b.sent()) != 1 {
		t.Fatal(r.b.sent())
	}
	r.tap(openPaneToAnswer)
	if to := r.page(); to.Kind != routePane {
		t.Fatalf("opens %+v", to)
	}
}

func (r *askRig) down(name string) ui.Point {
	r.t.Helper()
	p := centre(r.at(name))
	r.Press(p, 0)
	r.Frame()
	return p
}

// TestAReasonStaysWithItsRequest: a request comes in the place of another while
// the finger is on Send. The reason goes to neither of them. It is at the new
// request only after the person takes it over.
func TestAReasonStaysWithItsRequest(t *testing.T) {
	r := askApp(t, 393, 852, heldBash("r1", "ls"))
	r.openItem("a1")
	if err := r.Focus("Reject and say why"); err != nil {
		t.Fatal(err)
	}
	r.Type("not this folder")
	r.settle()
	p := r.down("Send")
	r.items(heldBash("r2", "pwd"))
	r.Advance(50 * time.Millisecond)
	r.Release(p)
	r.settle()
	r.answers()
	r.sees("not this folder")
	r.pass(time.Second)
	r.tap("Send")
	r.answers()
	r.tap("Use it here")
	r.tap("Send")
	r.until("no answer", func() bool { return len(r.b.sent()) == 1 })
	r.answers(answered{Kind: "decide", Request: "r2", Decision: dc.DecideDeny, Message: "not this folder"})
}

// TestWordsStayWithTheirQuestion: the next question of the agent comes while the
// finger is on Send. The words do not answer it.
func TestWordsStayWithTheirQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := askApp(t, 393, 852)
		r.b.prompt = dc.Prompt{Found: true, PromptID: "p1", Message: "Which name?", Actions: []string{"text"}}
		r.items(question("q1"))
		r.openItem("q1")
		r.until("no text box", func() bool { _, ok := r.AccessNamed("Answer reader"); return ok })
		r.settle()
		if err := r.Focus("Answer reader"); err != nil {
			t.Fatal(err)
		}
		r.Type("blue")
		r.settle()
		p := r.down("Send")
		r.b.mu.Lock()
		r.b.prompt = dc.Prompt{Found: true, PromptID: "p2", Message: "Which city?", Actions: []string{"text"}}
		r.b.mu.Unlock()
		r.Advance(promptEvery)
		synctest.Wait()
		r.until("the next question", func() bool { return r.shows("Which city?") })
		r.settle()
		r.Release(p)
		r.settle()
		synctest.Wait()
		r.answers()
		r.sees("blue")
		r.tap("Delete these words")
		if r.shows("blue") {
			t.Fatalf("the words did not go: %q", r.Texts())
		}
	})
}

// TestWordsOutliveTheirRequest: the words for a request that another one took
// the place of go to the message box of the agent when no request is open.
func TestWordsOutliveTheirRequest(t *testing.T) {
	r := askApp(t, 393, 852, heldBash("r1", "ls"))
	r.openItem("a1")
	if err := r.Focus("Reject and say why"); err != nil {
		t.Fatal(err)
	}
	r.Type("not this folder")
	r.settle()
	r.items(heldBash("r2", "pwd"))
	r.settle()
	r.items()
	r.settle()
	if got := r.a.draft(talkDraft + Route{Machine: "devbox", Session: "web", Window: "w1"}.key()).Peek(); got != "not this folder" {
		t.Fatalf("the words are %q", got)
	}
}

func letter(id string) dc.AttentionItem {
	it := heldBash("", "")
	it.ID, it.Kind, it.Summary, it.Options = id, dc.AttentionMail, "status", nil
	return it
}

// TestMailDoesNotHideARequest: mail of an agent came before its request. Both
// show, and the request opens.
func TestMailDoesNotHideARequest(t *testing.T) {
	r := askApp(t, 393, 852, letter("m1"), heldBash("r1", "pwd"))
	if n := r.a.inbox.Peek().Count(); n != 2 {
		t.Fatalf("%d wait, want the mail and the request", n)
	}
	r.openItem("a1")
	r.tap("Allow once")
	r.until("no answer", func() bool { return len(r.b.sent()) == 1 })
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideOnce})
}

// TestMailLoadsAgain: the first read of a message fails. The app reads it again
// when the machine comes back, when the page opens again and when the person asks.
func TestMailLoadsAgain(t *testing.T) {
	for _, how := range []string{"the link", "the page", "the button"} {
		t.Run(how, func(t *testing.T) {
			r := askApp(t, 393, 852)
			var bad atomic.Bool
			bad.Store(true)
			r.b.call = func(verb string, _ map[string]any, out any) error {
				if verb != "read-agent-messages" {
					return nil
				}
				if bad.Load() {
					return errors.New("short outage")
				}
				return json.Unmarshal([]byte(`{"messages":[{"id":1,"from":"w1","text":"The build is green."}]}`), out)
			}
			r.items(letter("m1"))
			r.openItem("m1")
			r.until("no fault", func() bool { return r.shows("Check the connection and try again.") })
			bad.Store(false)
			switch how {
			case "the link":
				r.link(dc.TransportDown, 1)
				r.settle()
				r.link(dc.TransportUp, 1)
			case "the page":
				r.a.back()
				r.settle()
				r.openItem("m1")
			case "the button":
				r.tap("Try again")
			}
			r.until("the message does not load", func() bool { return r.shows("The build is green.") && !r.shows("Check the connection and try again.") })
		})
	}
}

// TestTheNextQuestionOfAnotherMachine: two machines can use the same id for
// their questions.
func TestTheNextQuestionOfAnotherMachine(t *testing.T) {
	r := askApp(t, 1280, 800, heldBash("r1", "ls"))
	r.b.mu.Lock()
	m := r.b.ms[0]
	m.Name = "laptop"
	it := heldBash("r9", "pwd")
	it.Since = 5
	m.State.Items = []dc.AttentionItem{it}
	m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	r.b.ms = append(r.b.ms, m)
	r.b.mu.Unlock()
	r.a.Redraw()
	r.settle()
	r.openItem("a1")
	r.tap("Allow once")
	r.until("the next question does not open", func() bool { to := r.page(); return to.Kind == routeItem && to.Machine == "laptop" })
}

// TestEveryAnswerWithItsCommand: at large text all answers and the command do not
// fit in the pane. They scroll together, and the card stays under the header.
func TestEveryAnswerWithItsCommand(t *testing.T) {
	it := heldBash("r1", "go test ./internal/auth/...")
	it.Options, it.AlwaysScope = []string{"once", "always", "deny"}, []string{"Bash(go test:*) in .claude/settings.local.json"}
	r := askApp(t, 393, 852, it)
	r.SetPreferences(ui.Preferences{TextScale: 1.8})
	r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.settle()
	r.tap("More answers")
	r.settle()
	top, later, allow := r.at("Close reader").Bounds, r.at("Later: reader").Bounds, r.at("Allow once").Bounds
	if later.Y < top.Y+top.H {
		t.Fatalf("the card %+v covers the header %+v", later, top)
	}
	if allow.Y < later.Y+later.H+100 {
		t.Fatalf("no room for the command between %+v and %+v", later, allow)
	}
}

// TestTheCardNamesAnotherAgentInFull: in a conversation the card of the same
// agent leaves its name to the title. The one of another agent has the whole
// name on lines of its own, and the place below it.
func TestTheCardNamesAnotherAgentInFull(t *testing.T) {
	const long = "retry-policy-of-the-upload-queue-and-its-tests"
	for _, on := range [][3]float32{{393, 852, 1}, {800, 1280, 1.8}} {
		scale := on[2]
		high := map[string]float32{}
		for _, name := range []string{"writer", long} {
			it := otherAgent(heldBash("", "touch build"))
			it.Name = name
			r := askApp(t, on[0], on[1], heldBash("r1", "ls"), it)
			r.set(func(m *Machine) { m.State.Agents[1].Name = name })
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
			r.settle()
			r.sees("Needs you")
			r.sees("1 more question")
			card := r.at("Later: reader").Bounds
			for _, n := range r.AccessAll() {
				if n.Name == "reader" && n.Bounds.Y+n.Bounds.H > card.Y {
					t.Errorf("at %v the card says the name in the title again", scale)
				}
			}
			r.tap("Later: reader")
			r.tap(name + " asks to run a command")
			who, later, place := r.at(name).Bounds, r.at("Later: "+name).Bounds, r.at("web on devbox").Bounds
			if who.X+who.W > later.X || place.Y < who.Y+who.H {
				t.Errorf("at %v the name %+v is over the place %+v or Later %+v", scale, who, place, later)
			}
			if mid := later.Y + later.H/2; mid < who.Y || mid > place.Y {
				t.Errorf("at %v Later %+v is not beside the name %+v", scale, later, who)
			}
			high[name] = who.H
		}
		if high[long] <= high["writer"] {
			t.Errorf("at %v the long name has one line: %v", scale, high)
		}
	}
}

func TestAnswerFailureWhileOffline(t *testing.T) {
	r := askApp(t, 393, 852, heldBash("r1", "ls"))
	hold := make(chan struct{})
	r.b.hold, r.b.err = hold, lost
	r.tap("Allow once")
	r.until("the answer did not leave", func() bool { return len(r.b.sent()) == 1 })
	r.link(dc.TransportDown, 1)
	r.settle()
	close(hold)
	r.until("the connection notice hid the answer failure", func() bool { return r.shows("refused") })
	r.link(dc.TransportUp, 1)
	r.settle()
	r.sees("refused")
	r.answers(answered{Kind: "decide", Request: "r1", Decision: dc.DecideOnce})
}

func TestAnswerShowsAgentSuffix(t *testing.T) {
	title := func(suffix string) string {
		it := heldBash("r1", "ls")
		it.Name = strings.Repeat("mobile-release-", 6) + suffix
		r := askApp(t, 393, 852, it)
		r.set(func(m *Machine) { m.State.Agents[0].Name = it.Name })
		r.settle()
		box, ok := r.Find(it.Name)
		if !ok {
			t.Fatal("missing agent name")
		}
		im := r.Image()
		var pixels []byte
		for y := int(box.Y); y < int(box.Y+box.H); y++ {
			for x := int(box.X); x < int(box.X+box.W); x++ {
				c := im.RGBAAt(x, y)
				pixels = append(pixels, c.R, c.G, c.B)
			}
		}
		return string(pixels)
	}
	if title("east") == title("west") {
		t.Fatal("two agent names have the same visible prefix and no suffix")
	}
}
