// Package inbox holds the daemon's Inbox as signals: the agents, and the
// items that wait for the person, with the answers a client can send to an
// approval. The pane's decision bar reads it, and so will the agents view.
package inbox

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// Source is the daemon connection the Inbox lists and answers with.
type Source interface {
	Agents() ([]client.Agent, []daemonclient.AttentionItem, error)
	Verb(name string, params map[string]any, human bool) (json.RawMessage, error)
}

// Prompt is what the daemon read of a waiting agent's prompt on its screen
// (verb peek-prompt): the prompt's id, its lines, the answers it offers and
// the risks an allow must acknowledge.
type Prompt struct {
	ID      string
	Lines   []string
	Actions []string
	Risk    []string
}

// Inbox is the daemon's Inbox. Its methods run on the UI goroutine.
type Inbox struct {
	// Items are the things that wait for the person; Agents every agent
	// of every session.
	Items  *ui.Signal[[]daemonclient.AttentionItem]
	Agents *ui.Signal[[]client.Agent]
	// Notify shows a short message, such as the outcome of an answer.
	Notify func(text string)

	post            func(func())
	src             Source
	fetching, again bool
	answered        *ui.Signal[map[string]bool]
	prompts         map[string]*ui.Signal[*Prompt]
	peeking         map[string]bool
}

// New returns an empty Inbox. post runs a function on the UI goroutine.
func New(post func(func())) *Inbox {
	return &Inbox{
		Items:    ui.NewSignalFunc[[]daemonclient.AttentionItem](nil, same),
		Agents:   ui.NewSignalFunc[[]client.Agent](nil, same),
		post:     post,
		answered: ui.NewSignalFunc(map[string]bool{}, maps.Equal),
		prompts:  map[string]*ui.Signal[*Prompt]{},
		peeking:  map[string]bool{},
	}
}

func same[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

// SetSource sets the connection to list and answer with, nil while the app
// has none, and lists the Inbox.
func (in *Inbox) SetSource(src Source) {
	in.src = src
	if src == nil {
		in.Items.Set(nil)
		in.Agents.Set(nil)
		return
	}
	in.Refresh()
}

// Event lists the Inbox again after a daemon event that changes it.
func (in *Inbox) Event(m proto.Message) {
	if m.Event != "daemon" || m.Daemon == nil {
		return
	}
	switch m.Daemon.Type {
	case "agent-state", "attention", "window-closed", "window-created", "agent-seen", "agent-meta":
		in.Refresh()
	}
}

// Refresh lists the agents and the Inbox again.
func (in *Inbox) Refresh() {
	src := in.src
	if src == nil {
		return
	}
	if in.fetching {
		in.again = true
		return
	}
	in.fetching = true
	go func() {
		agents, items, err := src.Agents()
		in.post(func() {
			in.fetching = false
			if err == nil && in.src == src {
				in.Agents.Set(agents)
				in.Items.Set(items)
				in.forgetAnswered(items)
			}
			if in.again {
				in.again = false
				in.Refresh()
			}
		})
	}()
}

func (in *Inbox) forgetAnswered(items []daemonclient.AttentionItem) {
	old := in.answered.Peek()
	if len(old) == 0 {
		return
	}
	keep := map[string]bool{}
	for _, it := range items {
		if old[it.ID] {
			keep[it.ID] = true
		}
	}
	in.answered.Set(keep)
}

// Approval returns the approval the agent in pane waits on, which a client
// can answer: none for a question, a remote item or one already answered.
// It reads signals, so a view that calls it follows the Inbox.
func (in *Inbox) Approval(pane string) (daemonclient.AttentionItem, bool) {
	answered := in.answered.Get()
	for _, it := range in.Items.Get() {
		if it.Window != pane || !Answerable(it) || IsQuestion(it) {
			continue
		}
		if answered[it.ID] {
			break
		}
		return it, true
	}
	return daemonclient.AttentionItem{}, false
}

// Prompt returns what the daemon read of the prompt on pane, nil until
// Peek reads it. It reads a signal.
func (in *Inbox) Prompt(pane string) *Prompt { return in.prompt(pane).Get() }

func (in *Inbox) prompt(pane string) *ui.Signal[*Prompt] {
	s := in.prompts[pane]
	if s == nil {
		s = ui.NewSignal[*Prompt](nil)
		in.prompts[pane] = s
	}
	return s
}

// Peek reads the prompt of the agent in pane from its screen, for an item
// the daemon does not hold. done runs on the UI goroutine.
func (in *Inbox) Peek(it daemonclient.AttentionItem, done func()) {
	src := in.src
	if src == nil || Held(it) || in.peeking[it.Window] {
		return
	}
	in.peeking[it.Window] = true
	go func() {
		var out struct {
			PromptID string   `json:"prompt_id"`
			Lines    []string `json:"lines"`
			Actions  []any    `json:"actions"`
			Risk     []string `json:"risk"`
		}
		raw, err := src.Verb("peek-prompt", map[string]any{"session": it.Session, "window": it.Window}, false)
		if err == nil {
			err = json.Unmarshal(raw, &out)
		}
		in.post(func() {
			in.peeking[it.Window] = false
			if err == nil {
				pk := &Prompt{ID: out.PromptID, Lines: out.Lines, Risk: out.Risk}
				for _, x := range out.Actions {
					switch v := x.(type) {
					case string:
						pk.Actions = append(pk.Actions, v)
					case map[string]any:
						if s, ok := v["action"].(string); ok {
							pk.Actions = append(pk.Actions, s)
						}
					}
				}
				in.prompt(it.Window).Set(pk)
			}
			if done != nil {
				done()
			}
		})
	}()
}

// Options returns the answers a client can send to it, in the order to
// show them: "once", "always" and "deny". pk is the peeked prompt of an
// item the daemon does not hold, nil before Peek reads it.
func Options(it daemonclient.AttentionItem, pk *Prompt) []string {
	if Held(it) {
		var out []string
		for _, o := range []string{"once", "always", "deny"} {
			if IsEdit(it) && o != "deny" {
				continue
			}
			if slices.Contains(it.Options, o) {
				out = append(out, o)
			}
		}
		return out
	}
	if pk == nil {
		return []string{"once", "deny"}
	}
	var out []string
	for _, act := range pk.Actions {
		switch act {
		case "approve":
			out = append(out, "once")
		case "approve_always":
			out = append(out, "always")
		case "deny":
			out = append(out, "deny")
		}
	}
	return out
}

// Risky reports whether an allow of it must be confirmed.
func Risky(it daemonclient.AttentionItem, pk *Prompt) bool {
	return len(it.Risk) > 0 || pk != nil && len(pk.Risk) > 0
}

// Decide sends decision ("once", "always" or "deny") for it, which waits
// in the pane of agent name. pk is its peeked prompt. The item hides at
// once, and comes back when the daemon refuses the answer.
func (in *Inbox) Decide(it daemonclient.AttentionItem, pk *Prompt, decision string) {
	src := in.src
	if src == nil {
		return
	}
	allow := decision == "once" || decision == "always"
	var verb string
	var p map[string]any
	if Held(it) {
		verb = "reply-approval"
		p = map[string]any{"request_id": it.RequestID, "session": it.Session, "decision": decision, "summary": it.Summary}
		if allow && len(it.Risk) > 0 {
			p["risk_ack"] = it.Risk
		}
		if allow && it.Kind == daemonclient.AttentionPlan && it.PlanSHA != "" {
			p["plan_sha"] = it.PlanSHA
		}
	} else {
		verb = "respond"
		action := map[string]string{"once": "approve", "always": "approve_always", "deny": "deny"}[decision]
		p = map[string]any{"session": it.Session, "window": it.Window, "action": action, "timeout": 3000}
		if pk != nil {
			if pk.ID != "" {
				p["prompt_id"] = pk.ID
			}
			if allow && len(pk.Risk) > 0 {
				p["risk_ack"] = pk.Risk
			}
		}
	}
	in.setAnswered(it.ID, true)
	name := it.Name
	go func() {
		raw, err := src.Verb(verb, p, true)
		in.post(func() {
			taken, msg := outcome(verb, name, decision, raw, err)
			if !taken {
				in.setAnswered(it.ID, false)
			}
			in.prompt(it.Window).Set(nil)
			if in.Notify != nil && msg != "" {
				in.Notify(msg)
			}
			in.Refresh()
		})
	}()
}

func (in *Inbox) setAnswered(id string, on bool) {
	m := map[string]bool{}
	for k, v := range in.answered.Peek() {
		m[k] = v
	}
	if on {
		m[id] = true
	} else {
		delete(m, id)
	}
	in.answered.Set(m)
}

func outcome(verb, name, decision string, raw []byte, err error) (bool, string) {
	if err != nil {
		var ve *session.VerbCallError
		if verb == "reply-approval" && errors.As(err, &ve) && ve.Code == session.ErrVerbInvalidParams &&
			ve.Hint != nil && ve.Hint.Param == "request_id" {
			return false, locales.CockpitStoppedWaiting(name)
		}
		return false, answerError(err)
	}
	if verb == "reply-approval" {
		var out struct {
			Applied  bool   `json:"applied"`
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if json.Unmarshal(raw, &out) != nil || !out.Applied || out.Decision == "" {
			if out.Reason == "changed" {
				return false, locales.CockpitCallChanged(name)
			}
			return false, locales.CockpitStoppedWaiting(name)
		}
		return true, locales.CockpitAnswered(name, decisionWords(out.Decision))
	}
	var out struct {
		SettledBy string `json:"settled_by"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return false, locales.CockpitStillWaits(name)
	}
	switch out.SettledBy {
	case "state", "prompt":
		return true, locales.CockpitAnswered(name, decisionWords(decision))
	case "gone":
		return false, locales.CockpitStoppedWaiting(name)
	}
	return false, locales.CockpitStillWaits(name)
}

func answerError(err error) string {
	var ve *session.VerbCallError
	if !errors.As(err, &ve) {
		return locales.CockpitAnswerFailed()
	}
	switch ve.Code {
	case "prompt_changed", "not_blocked", "no_prompt", "no_rule":
		return locales.CockpitAnswerInPane()
	case "not_human":
		return locales.CockpitNotHuman()
	case "risk_unacknowledged":
		return locales.CockpitJustChanged()
	}
	return locales.CockpitAnswerFailed()
}

func decisionWords(d string) string {
	switch d {
	case "once":
		return locales.CockpitAllowOnce()
	case "always":
		return locales.CockpitAllowAlways()
	}
	return locales.CockpitReject()
}

// Held reports whether a harness hook holds the prompt of it for an
// answer, which the daemon then takes by request id.
func Held(it daemonclient.AttentionItem) bool {
	return (it.Kind == daemonclient.AttentionApproval || it.Kind == daemonclient.AttentionPlan) && it.RequestID != ""
}

// IsEdit reports whether it is a held edit, which a client allows only
// with its diff shown.
func IsEdit(it daemonclient.AttentionItem) bool {
	return Held(it) && it.Kind == daemonclient.AttentionApproval && it.HeldEdit
}

// Answerable reports whether a client on this machine can answer it.
func Answerable(it daemonclient.AttentionItem) bool {
	switch it.Kind {
	case daemonclient.AttentionApproval, daemonclient.AttentionPlan, daemonclient.AttentionQuestion:
		return it.Host == ""
	}
	return false
}

// IsQuestion reports whether it asks a question, which takes a written
// answer and not Allow or Deny.
func IsQuestion(it daemonclient.AttentionItem) bool {
	return it.Kind == daemonclient.AttentionQuestion || it.Kind == daemonclient.AttentionAsk
}

// Key identifies what a client shows of it: a change to any of these
// fields is a new question.
func Key(it daemonclient.AttentionItem) string {
	return strings.Join([]string{it.ID, it.RequestID, it.Summary, strings.Join(it.Options, ","),
		strings.Join(it.AlwaysScope, "\n"), it.Kind, strings.Join(it.Risk, ","), it.PlanSHA, strconv.FormatBool(it.HeldEdit)}, "\x00")
}

// Ask returns the question to show for it, such as "Allow Bash?", and the
// command or path it asks about. Shell is true for a shell command.
func Ask(it daemonclient.AttentionItem, pk *Prompt) (question, target string, shell bool) {
	if tool, t, ok := toolAsk(it.Summary); ok && !strings.EqualFold(tool, it.Kind) {
		shell := transcriptview.ShellTool(tool)
		if shell && !Held(it) && diffview.HasHeredoc(t) {
			// The bar has one row. Show the opener from the pane and
			// leave the body on its original lines in the terminal.
			if pk != nil {
				for _, line := range pk.Lines {
					if diffview.HasHeredoc(line) {
						return locales.CockpitAllowTool(tool) + "?", strings.TrimSpace(line), true
					}
				}
			}
			return locales.CockpitAllowTool(tool) + "?", "", false
		}
		return locales.CockpitAllowTool(tool) + "?", t, shell
	}
	if pk != nil {
		if q, t, shell := askLines(pk.Lines); q != "" {
			return q, t, shell
		}
	}
	if _, q, ok := strings.Cut(it.Summary, ": "); ok && strings.HasSuffix(q, "?") {
		return q, "", false
	}
	return "", "", false
}

func askLines(lines []string) (string, string, bool) {
	for i := 0; i+1 < len(lines); i++ {
		if tool, ok := strings.CutSuffix(strings.TrimSpace(lines[i]), " command"); ok && tool != "" && !strings.Contains(tool, " ") {
			return locales.CockpitAllowTool(tool) + "?", strings.TrimSpace(lines[i+1]), transcriptview.ShellTool(tool)
		}
	}
	for _, l := range lines {
		if l = strings.TrimSpace(l); strings.HasSuffix(l, "?") {
			return l, "", false
		}
	}
	return "", "", false
}

func toolAsk(summary string) (tool, target string, ok bool) {
	v, rest, found := strings.Cut(summary, " ")
	if !found {
		return "", "", false
	}
	switch strings.ToLower(v) {
	case "allow", "approve":
	default:
		if t, ok := strings.CutSuffix(v, ":"); ok && toolName(t) {
			return t, rest, true
		}
		return "", "", false
	}
	if t, r, found := strings.Cut(rest, ": "); found && !strings.Contains(t, " ") {
		return t, r, true
	}
	if t, r, found := strings.Cut(rest, " "); found {
		return t, r, true
	}
	return strings.TrimSuffix(rest, "?"), "", true
}

func toolName(s string) bool {
	if s == "" || !unicode.IsLetter(rune(s[0])) {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' && r != '-' {
			return false
		}
	}
	return true
}
