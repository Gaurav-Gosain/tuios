package harness

import (
	"bytes"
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

	// Whole says that the reader found the top of the dialog, that no agent
	// can draw a line it takes for that top, and that no text is cut. Only a
	// person answers a prompt that is not whole.
	Whole bool

	identity []string
	question []string
	answers  *harness.Answers
	menu     *agentMenu
}

func (p Prompt) IdentityLines() []string {
	if p.identity != nil {
		return p.identity
	}
	return p.Lines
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
	target     int
}

func (p Prompt) Ready(reply Reply) bool {
	if reply.target != 0 {
		return p.menu != nil && p.menu.cursor == reply.target
	}
	return len(reply.Move) == 0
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
		if p.menu != nil && reply.target == 0 && bytes.Equal(reply.Keys, []byte("\r")) {
			switch action {
			case ActionApprove:
				if p.menu.moveApprove != "" || len(reply.Move) == 0 {
					reply.Move = []byte(p.menu.moveApprove)
				}
			case ActionDeny:
				if p.menu.moveDeny != "" || len(reply.Move) == 0 {
					reply.Move = []byte(p.menu.moveDeny)
				}
			}
		}
		return reply, err
	case ActionChoose:
		if a.Choose != ChooseDigit && !(a.Choose == harness.ChooseCursor && p.menu != nil && p.menu.cursor > 0) {
			return Reply{}, ErrNoAnswer{"this prompt takes no numbered choice"}
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n <= 0 || n > 9 {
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
			reply.Move = []byte(p.menu.moveText)
		}
		return reply, nil
	}
	return Reply{}, ErrNoAnswer{"unknown action " + strconv.Quote(action)}
}

func (p *Prompt) matchesOption(action, want, label string) bool {
	switch {
	case action == ActionApprove:
		if p.FolderTrust && want == "yes" && label == "yes, proceed" {
			return true
		}
		if want == "yes, and switch to default" {
			return label == "yes, and switch to default (ask each time) for this session"
		}
		return label == want
	case want == "yes,":
		return strings.HasPrefix(label, "yes, and always allow ") || strings.HasPrefix(label, "yes, and don't ask again") || label == "yes, allow all edits during this session"
	case want == "no":
		return label == "no" || strings.HasPrefix(label, "no, ")
	default:
		return strings.HasPrefix(label, want)
	}
}

func (p *Prompt) resolveAnswer(action string, ans *harness.Answer) (Reply, error) {
	digit := 0
	if want := strings.ToLower(strings.TrimSpace(ans.Option)); want != "" {
		for _, o := range p.Options {
			label := strings.ToLower(o.Label)
			if !p.matchesOption(action, want, label) {
				continue
			}
			if digit != 0 || o.N < 1 || o.N > 9 {
				return Reply{}, ErrNoAnswer{"Open the pane to select this option."}
			}
			digit = o.N
		}
		if digit == 0 {
			return Reply{}, ErrNoAnswer{"no option starting " + strconv.Quote(ans.Option) + " is on the screen, so " + action + " is not offered"}
		}
	}
	if len(ans.Keys) > 0 {
		if key := ans.Keys[0]; digit != 0 && len(key) == 1 && key[0] >= '0' && key[0] <= '9' && key != strconv.Itoa(digit) {
			return Reply{}, ErrNoAnswer{"The option moved. Open the pane to answer."}
		}
		keys, err := ans.KeyBytes()
		if err != nil {
			return Reply{}, ErrNoAnswer{err.Error()}
		}
		reply := Reply{Keys: keys, Sent: strings.Join(ans.Keys, " ")}
		if digit != 0 && len(ans.Keys) == 2 && ans.Keys[1] == "enter" && ans.Keys[0] == strconv.Itoa(digit) {
			if p.menu == nil || p.menu.cursor == 0 {
				return Reply{}, ErrNoAnswer{"Open the pane to check the selection."}
			}
			reply.Move, reply.Keys = keys[:1], keys[1:]
			reply.target = digit
		}
		if digit == 0 && len(ans.Keys) == 2 && (ans.Keys[0] == "up" || ans.Keys[0] == "down" || ans.Keys[0] == "left" || ans.Keys[0] == "right") && ans.Keys[1] == "enter" {
			reply.Move, reply.Keys = keys[:len(keys)-1], keys[len(keys)-1:]
		}
		return reply, nil
	}
	return Reply{Keys: []byte(strconv.Itoa(digit)), Sent: strconv.Itoa(digit)}, nil
}

func (r *Registry) PanePrompt(id string, rows []string) (Prompt, bool) {
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		if s := strings.TrimRight(row, " \t"); s != "" {
			lines = append(lines, s)
		}
	}
	lines = DialogRows(id, lines)
	tail := lines[max(0, len(lines)-r.ScreenLines(id)):]
	return r.screenPrompt(id, tail, lines, rows)
}

// ScreenPrompt reads the prompt a harness's screen rules find on a pane. tail
// is what the rules read, the pane's last ScreenLines(id) non-empty lines, and
// context is a longer tail the numbered options are read from, since a rule
// can read only the footer of a menu whose options sit above it. ok is false
// when no needs_input rule is the best match: the pane shows no prompt these
// rules can read.
func (r *Registry) ScreenPrompt(id string, tail, context []string) (Prompt, bool) {
	return r.screenPrompt(id, DialogRows(id, tail), DialogRows(id, context), context)
}

func (r *Registry) screenPrompt(id string, tail, context, screen []string) (Prompt, bool) {
	tail = joinDialogFooter(id, tail)
	context = joinDialogFooter(id, context)
	state, rule, ok := r.Classify(id, tail)
	if !ok || state != "needs_input" {
		return Prompt{}, false
	}
	m := r.Lookup(id)
	rl := &m.Screen.Rule[rule]
	lines := r.RuleLines(id, rule, tail)
	if rl.Region == harness.RegionAfterLastRule || rl.Region == harness.RegionFramedAbovePromptBox {
		if m.ID == "claude-code" && rl.Region == harness.RegionAfterLastRule {
			lines = claudeForm(context, lines)
		}
		context = regionToMargin(context, lines)
	}
	answers := &rl.Answers
	bounded, whole := false, false
	if rl.Show == harness.ShowDialog {
		if inside, ok := r.RuleDialog(id, rule, tail); ok {
			lines, context, bounded = inside, inside, true
			whole = !nestedBox(tail, inside)
		} else {
			answers = nil
		}
	}
	options, first := parseOptions(context)
	visible, visibleFirst := context, first
	if !bounded {
		edge := findDialog(m.ID, context, first, screen)
		bounded, whole = edge.found, edge.whole
		context = context[edge.start:]
		if first >= edge.start {
			first -= edge.start
		} else if first >= 0 {
			options, first = nil, -1
		}
	}
	whole = whole && !clippedDialog(context, first)
	if whole {
		visible, visibleFirst = context, first
	}
	if bounded || first >= 0 && m.ID == "claude-code" {
		lines = context
	} else if first >= 0 {
		if start := max(first-linesAboveOptions, 0); len(context)-start > len(lines) {
			lines = context[start:]
		}
	}
	msg := r.RulePrompt(id, rule, tail)
	if msg == "" {
		msg = r.RuleMessage(id, rule)
	}
	p := Prompt{
		Whole:       whole && !strings.HasSuffix(msg, "(not all shown)"),
		identity:    identityRows(m.ID, visible, visibleFirst),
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
	if bounded {
		p.question = identityRows(m.ID, context, first)
		if first >= 0 {
			p.question = p.question[:first]
		}
	}
	if len(options) > 9 || untrustedPrompt(screen) {
		return p.WithoutAnswers(), true
	}
	p.readDialog(m.ID, context, first, screen)
	return p, true
}

func regionToMargin(context, region []string) []string {
	if len(region) == 0 {
		return region
	}
	for end := len(context); end >= len(region); end-- {
		start := end - len(region)
		if !slices.Equal(context[start:end], region) {
			continue
		}
		for start > 0 && !ruleAtMargin(context[start-1]) {
			start--
		}
		return context[max(start-1, 0):end]
	}
	return region
}

func claudeForm(context, region []string) []string {
	if len(region) == 0 {
		return region
	}
	n, label, ok := parseOptionLine(region[0])
	if !ok || label != "Chat about this" || n < 3 || n > 9 {
		return region
	}
	end := len(context)
	if end > 0 && strings.HasPrefix(strings.TrimSpace(context[end-1]), "───") {
		end--
	}
	i := end - len(region)
	if i < 2 || !slices.Equal(context[i:end], region) || !strings.HasPrefix(strings.TrimSpace(context[i-1]), "───") {
		return region
	}
	prev, text, ok := parseOptionLine(context[i-2])
	if !ok || prev != n-1 || text != "Type something." {
		return region
	}
	start := i - 2
	for start > 0 && !strings.HasPrefix(strings.TrimSpace(context[start-1]), "───") {
		start--
	}
	form := context[start:end]
	options, first := parseOptions(form)
	if len(options) != n || first < 1 || menuCursor(form[first:], "❯", n) == 0 {
		return region
	}
	return form
}

func untrustedPrompt(lines []string) bool {
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if strings.Contains(s, "--- end untrusted content ---") || strings.Contains(s, "--- begin untrusted content") || strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
			return true
		}
	}
	return false
}

func joinDialogFooter(id string, lines []string) []string {
	if id != "claude-code" && id != "codex" {
		return lines
	}
	for i := len(lines) - 2; i >= max(0, len(lines)-5); i-- {
		s := strings.TrimSpace(lines[i])
		if id == "claude-code" && strings.HasPrefix(s, "↑/↓ to navigate") || id == "codex" && strings.HasPrefix(s, "tab to add notes") {
			parts := slices.Clone(lines[i:])
			for j := range parts {
				parts[j] = strings.TrimSpace(parts[j])
			}
			return append(lines[:i:i], strings.Join(parts, " "))
		}
	}
	return lines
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
const OptionCursors = "❯›>▶→*●"

var optionLine = lazyre.New(`^(?:[` + OptionCursors + `]\s*)?(?:([0-9]{1,2})[.)]|\[([0-9]{1,2})\])\s+(\S.*)$`)

const maxOptionGap = 3

func parseOptions(lines []string) ([]Option, int) {
	var out []Option
	want, gap, first := 0, 0, -1
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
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
