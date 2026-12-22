package harness

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"tuios.dev/harness"
)

// AnswerActions lists the actions in the order a peek offers them.
var AnswerActions = []string{ActionApprove, ActionApproveAlways, ActionDeny, ActionChoose, ActionText, ActionSkip}

// Option is one numbered choice a prompt shows.
type Option struct {
	N     int    `json:"n"`
	Label string `json:"label"`
}

// Prompt is a prompt a needs_input rule reads on a pane right now, and what
// may answer it.
type Prompt struct {
	// Source is "screen" or "title": which rules read it.
	Source string
	// Rule is the rule's index in its block.
	Rule int
	// Kind is approval or question.
	Kind string
	// Asks is what the rule says the prompt is about: harness.AsksStartup,
	// harness.AsksTool, or empty.
	Asks string
	// FolderTrust says the prompt asks whether to trust the folder, and
	// nothing else.
	FolderTrust bool
	// Message is the prompt line the rule matched, or the rule's message.
	Message string
	Detail  []string
	// Lines is what the rule read: its region of the screen, or the title.
	Lines []string
	// Options are the numbered choices at the bottom of the screen, in order,
	// empty when none are there.
	Options []Option

	answers *harness.Answers
	menu    *agentMenu
}

// Prompt sources.
const (
	PromptSourceScreen = "screen"
	PromptSourceTitle  = "title"
)

// WithoutAnswers is the prompt with no answers offered.
func (p Prompt) WithoutAnswers() Prompt {
	p.answers = nil
	return p
}

// Answerable reports whether the rule that read the prompt declares any answer.
func (p *Prompt) Answerable() bool {
	return p.answers != nil && p.answers.Any()
}

// Actions lists the actions that can answer the prompt as it is on the screen
// now: an answer bound to an option is left out while that option is not
// shown, and choose is left out when no numbered options are shown.
func (p *Prompt) Actions() []string {
	if !p.Answerable() {
		return nil
	}
	var out []string
	for _, action := range AnswerActions {
		if _, err := p.Resolve(action, p.sampleValue(action)); err == nil {
			out = append(out, action)
		}
	}
	return out
}

func (p *Prompt) sampleValue(action string) string {
	switch action {
	case ActionChoose:
		if len(p.Options) > 0 {
			return strconv.Itoa(p.Options[0].N)
		}
	case ActionText:
		return "x"
	}
	return ""
}

// Reply is what answering a prompt sends: Keys to write to the pane as they
// are, or Text to paste and submit as a prompt. Exactly one is set. Sent says
// in words what was pressed, for the caller and the log.
type Reply struct {
	Move       []byte
	BeforeText []byte
	Keys       []byte
	Text       string
	Sent       string
}

// ErrNoAnswer is the error Resolve returns for an action the prompt does not
// offer, with the reason in words.
type ErrNoAnswer struct{ Reason string }

func (e ErrNoAnswer) Error() string { return e.Reason }

// Resolve says what answering the prompt with action and value would send, or
// why it cannot be answered that way.
func (p *Prompt) Resolve(action, value string) (Reply, error) {
	if !p.Answerable() {
		return Reply{}, ErrNoAnswer{"the rule that reads this prompt declares no answers"}
	}
	a := p.answers
	switch action {
	case ActionApprove, ActionApproveAlways, ActionDeny, ActionSkip:
		if action == ActionDeny && value != "" && p.menu != nil && a.Deny != nil && p.Kind == PromptKindApproval && a.Text {
			return p.Resolve(ActionText, value)
		}
		ans := map[string]*Answer{ActionApprove: a.Approve, ActionApproveAlways: a.ApproveAlways, ActionDeny: a.Deny, ActionSkip: a.Skip}[action]
		if ans == nil {
			return Reply{}, ErrNoAnswer{"this prompt has no " + action + " answer"}
		}
		reply, err := p.resolveAnswer(action, ans)
		if action == ActionApprove && p.menu != nil {
			reply.Move = []byte(p.menu.moveApprove)
		} else if action == ActionDeny && p.menu != nil {
			reply.Move = []byte(p.menu.moveDeny)
		}
		return reply, err
	case ActionChoose:
		if a.Choose != ChooseDigit && !(a.Choose == harness.ChooseCursor && p.menu != nil && p.menu.cursor > 0) {
			return Reply{}, ErrNoAnswer{"this prompt takes no numbered choice"}
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n <= 0 {
			return Reply{}, ErrNoAnswer{"choose needs the number of an option as its value"}
		}
		for _, o := range p.Options {
			if o.N == n {
				reply := Reply{Keys: []byte(strconv.Itoa(n)), Sent: strconv.Itoa(n)}
				if p.menu != nil {
					if a.Choose == harness.ChooseCursor {
						reply.Keys = []byte("\r")
						reply.Move = []byte(rowMovement(p.menu.cursor, n))
						return reply, nil
					}
					reply.Move = []byte(p.menu.moveChoice)
					if n == p.menu.next {
						reply.Keys = []byte("\t")
						reply.Sent = "tab"
					} else if n == p.menu.submit {
						reply.Move = []byte(p.menu.moveSubmit)
						reply.Keys = []byte("\r")
						reply.Sent = "enter"
					}
				}
				return reply, nil
			}
		}
		if len(p.Options) == 0 {
			return Reply{}, ErrNoAnswer{"no numbered options are on the screen"}
		}
		return Reply{}, ErrNoAnswer{"no option " + strconv.Itoa(n) + " is on the screen"}
	case ActionText:
		if !a.Text {
			return Reply{}, ErrNoAnswer{"this prompt takes no typed answer"}
		}
		if strings.TrimSpace(value) == "" {
			return Reply{}, ErrNoAnswer{"text needs the answer as its value"}
		}
		reply := Reply{Text: value, Sent: "text"}
		if p.menu != nil {
			reply.BeforeText = p.menu.beforeText
		}
		return reply, nil
	}
	return Reply{}, ErrNoAnswer{"unknown action " + strconv.Quote(action)}
}

func (p *Prompt) resolveAnswer(action string, ans *harness.Answer) (Reply, error) {
	digit := 0
	if want := strings.ToLower(strings.TrimSpace(ans.Option)); want != "" {
		for _, o := range p.Options {
			if strings.HasPrefix(strings.ToLower(o.Label), want) {
				digit = o.N
				break
			}
		}
		if digit == 0 {
			return Reply{}, ErrNoAnswer{"no option starting " + strconv.Quote(ans.Option) + " is on the screen, so " + action + " is not offered"}
		}
	}
	if len(ans.Keys) > 0 {
		keys, err := ans.KeyBytes()
		if err != nil {
			return Reply{}, ErrNoAnswer{err.Error()}
		}
		return Reply{Keys: keys, Sent: strings.Join(ans.Keys, " ")}, nil
	}
	return Reply{Keys: []byte(strconv.Itoa(digit)), Sent: strconv.Itoa(digit)}, nil
}

// ScreenPrompt reads the prompt a harness's screen rules find on a pane. tail
// is what the rules read, the pane's last ScreenLines(id) non-empty lines, and
// context is a longer tail the numbered options are read from, since a rule
// can read only the footer of a menu whose options sit above it. ok is false
// when no needs_input rule is the best match: the pane shows no prompt these
// rules can read.
func (r *Registry) ScreenPrompt(id string, tail, context []string) (Prompt, bool) {
	state, rule, ok := r.Classify(id, tail)
	if !ok || state != "needs_input" {
		return Prompt{}, false
	}
	m := r.Lookup(id)
	rl := &m.Screen.Rule[rule]
	lines := r.RuleLines(id, rule, tail)
	options, first := parseOptions(context)
	if first >= 0 {
		if start := max(first-linesAboveOptions, 0); len(context)-start > len(lines) {
			lines = context[start:]
		}
	}
	answers := &rl.Answers
	if rl.Show == harness.ShowDialog {
		if inside, ok := r.RuleDialog(id, rule, tail); ok {
			lines = inside
		} else {
			answers = nil
		}
	}
	msg := r.RulePrompt(id, rule, tail)
	if msg == "" {
		msg = r.RuleMessage(id, rule)
	}
	p := Prompt{
		Source:      PromptSourceScreen,
		Rule:        rule,
		Kind:        r.RuleKind(id, rule),
		Asks:        rl.Asks,
		FolderTrust: rl.FolderTrust,
		Message:     msg,
		Lines:       append([]string(nil), lines...),
		Options:     options,
		answers:     answers,
	}
	p.readDialog(m.ID, context, first)
	return p, true
}

const linesAboveOptions = 6

// TitlePrompt reads the prompt a harness's title rules find in a pane's title.
func (r *Registry) TitlePrompt(id, title string) (Prompt, bool) {
	if title == "" {
		return Prompt{}, false
	}
	state, rule, ok := r.ClassifyTitle(id, title)
	if !ok || state != "needs_input" {
		return Prompt{}, false
	}
	m := r.Lookup(id)
	rl := &m.Title.Rule[rule]
	return Prompt{
		Source:      PromptSourceTitle,
		Rule:        rule,
		Kind:        r.TitleRuleKind(id, rule),
		Asks:        rl.Asks,
		FolderTrust: rl.FolderTrust,
		Message:     rl.Message,
		Lines:       []string{title},
		answers:     &rl.Answers,
	}, true
}

// OptionCursors are the marks a menu draws before its active option. The
// Inbox peek keeps them when it cleans a dialog line for the panel.
const OptionCursors = "❯›>▶→*"

var optionLine = lazyre.New(`^(?:[` + OptionCursors + `]\s*)?(?:([0-9]{1,2})[.)]|\[([0-9]{1,2})\])\s+(\S.*)$`)

const maxOptionGap = 3

func parseOptions(lines []string) ([]Option, int) {
	var out []Option
	want, gap, first := 0, 0, -1
	for i, line := range slices.Backward(lines) {
		n, label, ok := parseOptionLine(line)
		if !ok {
			if len(out) > 0 {
				if gap++; gap > maxOptionGap {
					break
				}
			}
			continue
		}
		if len(out) > 0 && n != want {
			break
		}
		out = append(out, Option{N: n, Label: label})
		want, gap, first = n-1, 0, i
		if want == 0 {
			break
		}
	}
	if len(out) == 0 || out[len(out)-1].N != 1 {
		return nil, -1
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, first
}

func parseOptionLine(line string) (int, string, bool) {
	trimmed := strings.TrimFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || (r >= 0x2500 && r <= 0x259f)
	})
	m := optionLine().FindStringSubmatch(trimmed)
	if m == nil {
		return 0, "", false
	}
	num := m[1]
	if num == "" {
		num = m[2]
	}
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 {
		return 0, "", false
	}
	label := CleanPromptLine(m[3])
	if label == "" {
		return 0, "", false
	}
	return n, label, true
}
