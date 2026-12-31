package harness

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// SchemaVersion is the manifest format this build understands. A manifest
// naming a different version fails to load by name rather than being skipped:
// a detection registry that silently ignores files rots without anyone noticing.
const SchemaVersion = 1

// Manifest describes one harness.
type Manifest struct {
	SchemaVersion int    `toml:"schema_version"`
	ID            string `toml:"id"`
	DisplayName   string `toml:"display_name"`
	// Aliases are other names a person or a config may use for the harness,
	// such as "claude" for claude-code. The id is always a name too. An alias
	// another manifest already uses as its id or an alias is dropped, with a
	// load error. Names resolve through the bundled manifests only (see
	// BundledCanonical).
	Aliases []string `toml:"aliases"`
	// Priority breaks a tie when two manifests match the same process. Higher
	// wins; equal priorities fall back to the id so the answer is stable.
	Priority int `toml:"priority"`
	// SharedServer marks a harness whose hooks run in one server process for
	// every conversation the user has open, wherever the conversation is shown.
	// Codex does this: a codex started in a pane starts an app-server there,
	// and a Codex in another terminal can attach to the same server, so its
	// hooks inherit the pane's environment and carry the same harness pid. For
	// such a harness the daemon lets a different conversation take a pane over
	// only on its SessionStart. In tuios, see sessionGuard in internal/session.
	SharedServer bool   `toml:"shared_server"`
	Detect       Detect `toml:"detect"`
	Screen       Screen `toml:"screen"`
	Title        Title  `toml:"title"`
	// Notify is the rules matched against a desktop notification the program
	// sent with OSC 9, OSC 777 or OSC 99. It has the shape of Title.
	Notify     Title      `toml:"notify"`
	Transcript Transcript `toml:"transcript"`
	// Input is how a prompt is typed into the harness. See Input.
	Input Input `toml:"input"`
	// Resume is how a conversation of the harness is reopened. See Resume.
	Resume Resume `toml:"resume"`
	// Launch is the model, effort and permission flags a new agent of the
	// harness takes, and how to ask it whether it is signed in. See Launch.
	Launch Launch `toml:"launch"`
	// Box says what the input box reads with nothing typed in it, so a
	// queued message waits while the person has a draft there. See draft.go.
	Box BoxRule `toml:"prompt_box"`

	source          string
	replacedBundled bool
}

// Source says where the manifest was loaded from, "bundled" or a file path,
// and whether that file replaced a bundled manifest with the same id.
func (m *Manifest) Source() (source string, replacedBundled bool) {
	return m.source, m.replacedBundled
}

// Title is the rules matched against the pane's window title, the string the
// program sets with OSC 0 or OSC 2.
//
// It is a channel the agents already use and tuios parsed and threw away.
// Claude Code puts a braille spinner in the title while it works and a mark
// when it is idle; Codex writes "Action Required" there when it is blocked. A
// title is one short string the program chose to publish about itself, which
// makes it cheaper to read than the screen and less likely to rot than a rule
// written against a rendered frame.
//
// Two things bound what it is allowed to do, and both are about what a title
// can honestly prove.
//
// It never creates an identity claim. A spinner proves that something is
// animating, not that the something is an agent, and any program can set any
// title; a pane with no claim has nothing for a title rule to move. So these
// rules only ever move the state of a pane some other tier already recognised.
//
// And a substring here has to match whole tokens. The screen tier matches
// anywhere because a rendered frame is prose, but a title is mostly paths and
// names: a rule for "opencode" matching a pane sitting in ~/src/opencode-blinker
// would be a false positive with the agent's own name on it. See containsToken.
type Title struct {
	Enabled bool `toml:"enabled"`
	// FoldCase lowercases the title and every substring predicate before
	// matching, exactly as Screen.FoldCase does for the screen.
	FoldCase bool         `toml:"fold_case"`
	Rule     []ScreenRule `toml:"rule"`

	order []int
}

// Detect is how a process is recognised as this harness. Any one predicate
// matching is enough; they are alternatives, not requirements, because the same
// harness looks different installed from npm, from pip, or as a native binary.
type Detect struct {
	// Comm matches the base name of the process name the kernel reports.
	Comm []string `toml:"comm"`
	// Argv0 matches the base name of argv[0], with a script extension stripped,
	// and the base name of the token an interpreter was asked to run. Both are
	// "the name of the program this process is": a Gemini CLI launched from a bun
	// shim runs as "node /home/u/.bun/bin/gemini" with comm rewritten to
	// "MainThread", and the only place it says gemini is that second token.
	Argv0 []string `toml:"argv0"`
	// ArgvPath matches a package name in the path of the token an interpreter was
	// asked to run. It is how an npm package name identifies a harness whose
	// entry point is a generic cli.js. It is the one predicate that reads argv,
	// so it is the one predicate that is gated: see ProcInfo.RunToken for why
	// only one token is read, and packageSegments for why the name has to sit
	// under a package directory rather than anywhere in the path.
	ArgvPath []string `toml:"argv_path"`
	// ExeGlob matches the resolved executable path against a component-wise glob.
	// It is how an installer that names its binary after the release is
	// recognised by the directory it installs into. "*" and "?" stay inside one
	// component, "**" spans any number, and a pattern that does not start with
	// "/" matches any suffix of the path.
	ExeGlob []string `toml:"exe_glob"`
	// Require is corroboration a bare-name match must have. See Require.
	Require Require `toml:"require"`

	argvSegments [][]string
}

// Require is the evidence a name match needs beyond the name itself.
//
// It exists because a name is not always enough to be worth acting on. "pi" is a
// coding agent and also a plotting tool, a pi calculator and a plausible alias;
// matching every process called pi mislabels panes, and refusing to match any
// leaves a real harness undetectable. Corroboration is the way out: pi is a
// Node program, so a process called pi whose executable is a node runtime is pi,
// and one called pi that is a static binary somebody wrote is not.
//
// It constrains only the bare-name predicates, Comm and Argv0. ArgvPath and
// ExeGlob already name a specific install layout and carry their own evidence.
// An empty Require constrains nothing, which is what almost every manifest wants.
type Require struct {
	// ExeBase matches the base name of the resolved executable.
	ExeBase []string `toml:"exe_base"`
	// ExeGlob matches the resolved executable path, with the same component-wise
	// glob syntax as Detect.ExeGlob.
	ExeGlob []string `toml:"exe_glob"`
}

func (r *Require) any() bool { return len(r.ExeBase)+len(r.ExeGlob) > 0 }

func (r *Require) satisfied(p ProcInfo) bool {
	if !r.any() {
		return true
	}
	if p.Exe == "" {
		return false
	}
	if contains(r.ExeBase, p.ExeBase()) {
		return true
	}
	for _, pattern := range r.ExeGlob {
		if matchExeGlob(pattern, p.Exe) {
			return true
		}
	}
	return false
}

// Screen holds optional rules matched against a pane's rendered text.
//
// Bundled manifests ship needs_input rules, and working and idle rules for the
// harnesses whose screens have a stable shape to key on. An idle rule has to
// prove an input box is on the screen, with region = "prompt_box" or with a
// regex pinning the box's structure, because the absence of work is not
// evidence of rest (the policy test in registry_test.go makes the full
// argument). The daemon also holds an idle verdict through a short
// confirmation window before it publishes it, so a redraw cannot flap the
// pane. A rule here is coupled to one agent's TUI at one version,
// and agent TUIs change in patch releases, so a rule that silently stops matching
// degrades to no opinion without telling anyone. The signals tuios prefers (the
// harness reporting for itself, and the escape sequences it emits) are
// contractual and do not rot, which is why this is the last resort rather than
// the foundation.
type Screen struct {
	Enabled bool `toml:"enabled"`
	// FoldCase lowercases the screen text and every substring predicate before
	// matching, so a rule written in lowercase matches however the TUI cases its
	// prompt this release. Regex predicates are exempt: a pattern opts into
	// folding with (?i), and folding the text under one that did not ask would
	// silently change what its character classes mean. Manifests converted from
	// herdr need this on, because herdr always matches substrings case-folded.
	FoldCase bool `toml:"fold_case"`
	// Lines is how many non-empty lines from the bottom of the pane a rule
	// sees. A rule reading bottom_non_empty_lines(N) must fit inside it; the
	// loader refuses one that asks for more rather than widening what every
	// other rule reads.
	Lines int          `toml:"lines"`
	Rule  []ScreenRule `toml:"rule"`
	// WaitsOn reads what an agent at rest still waits on, such as a
	// background shell; see waits_on.go.
	WaitsOn []WaitsOn `toml:"waits_on"`

	order []int
}

func scanOrder(order []int, rules []ScreenRule) []int {
	if len(order) == len(rules) {
		return order
	}
	return priorityOrder(rules)
}

func firstMatch(order []int, rules []ScreenRule, match func(*ScreenRule) bool) (state string, rule int, ok bool) {
	for _, i := range scanOrder(order, rules) {
		if match(&rules[i]) {
			return rules[i].State, i, true
		}
	}
	return "", -1, false
}

func priorityOrder(rules []ScreenRule) []int {
	order := make([]int, len(rules))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return rules[order[j]].Priority < rules[order[i]].Priority })
	return order
}

// ScreenRule is one rule: a state, and the gate that says when the rule's
// region shows it. The same shape serves screen, title and notify rules. See
// Gate for how the predicates combine.
type ScreenRule struct {
	State    string `toml:"state"`
	Priority int    `toml:"priority"`
	// Message is the reason the rule reports with its state, in plain words:
	// what the agent waits for. A blocked state is one state with a reason
	// attached, not a family of states, and this is where the reason lives.
	Message string `toml:"message"`
	// Kind says what sort of block a needs_input rule reads: "approval" for a
	// prompt that wants a yes or a no on something the agent proposed, and
	// "question" for one that wants an answer in words. It fronts the prompt
	// line in the pane's message ("approval: Do you want to ..."). Empty means
	// guess from the rule's own words; see RuleKind.
	Kind string `toml:"kind"`
	// Gate holds the predicates, flat and nested. Regex and NotRegex hold RE2
	// patterns, compiled once at load and matched with ^ and $ anchoring lines
	// rather than the whole region, because a region is lines and a rule
	// almost always means "some line looks like this". RE2 guarantees
	// matching linear in the text, so a pathological pattern can cost a load
	// error but never a stalled screen scan.
	Gate
	// Region is the part of what the pane shows that the rule reads; see
	// region.go for the names. A screen rule reads the whole tail by default,
	// a title rule the title. A rule reading a box region matches nothing when
	// no box is on the screen, which is what lets an idle rule prove a prompt
	// box is there. Notify rules take no region.
	Region string `toml:"region"`
	// Answers says which keys answer the prompt a needs_input rule reads, so
	// a person can answer it without attaching. See answers.go. Empty on
	// every other rule.
	Answers Answers `toml:"answers"`
	// Asks says what the prompt is about, for a caller that may answer only
	// some prompts: AsksStartup for a prompt that a harness shows before its
	// first turn, such as folder trust, and AsksTool for the approval of one
	// tool call. Empty says neither, and tuios then leaves the prompt to the
	// person. Only a needs_input screen or title rule takes it.
	Asks string `toml:"asks"`
	// FolderTrust marks the start-up prompt that asks whether the harness may
	// trust the folder it runs in, and nothing else: not its hooks, not an
	// update. Its approve answer trusts the folder. It needs asks = "startup".
	FolderTrust bool `toml:"folder_trust"`
	// Show is what a peek shows of the prompt the rule reads. Empty shows the
	// rule's region. "dialog" shows only the bordered dialog that holds the
	// line the rule matched on, cut out of the screen drawn around it, for a
	// harness that draws its prompt as a box over its transcript (Crush).
	// Only a needs_input screen rule takes it.
	Show string `toml:"show"`
	// ToolField and WhatFields build the rule's message from the dialog's
	// field lines, a label and its value ("Tool bash"), in the form tuios's
	// hooks report an approval and its risk rules read: "approve <tool>:
	// <what>". ToolField is the label of the tool. WhatFields are labels
	// tried in order for what the tool acts on; the word "body" stands for
	// the first line of the block under the fields, such as a command, when
	// the dialog shows one (see dialogBody). With no tool on the dialog the message is the
	// matched line as usual. Both need show = "dialog".
	ToolField  string   `toml:"tool_field"`
	WhatFields []string `toml:"what_fields"`
	// HintFields are labels tried after WhatFields whose value only
	// describes the call, such as the model's own words for a command. A
	// message built from one ends with PartialSuffix, so the risk rules read
	// it as cut short. It needs tool_field.
	HintFields []string `toml:"hint_fields"`
}

// The values of asks.
const (
	AsksStartup = "startup"
	AsksTool    = "tool"
)

const maxWhatFields = 8

// WhatBody is the what_fields word for the dialog's first line under its
// fields.
const WhatBody = "body"

// ShowDialog is the one Show value: the dialog that holds the prompt line.
const ShowDialog = "dialog"

const maxScreenPattern = 512

const defaultScreenLines = 6

// DefaultScreenLines is defaultScreenLines for callers outside the package. The
// diagnostic dumps a pane's tail before it knows whether a harness has been
// named at all, so it needs an answer no manifest can give it.
const DefaultScreenLines = defaultScreenLines

const genericNameLimit = 5

func parseManifest(name string, data []byte) (*Manifest, error) {
	var m Manifest
	if err := toml.Unmarshal(data, &m); err != nil {
		return nil, errorf("%s: %w", name, err)
	}
	if m.SchemaVersion != SchemaVersion {
		return nil, errorf("%s: schema_version %d, this build understands %d",
			name, m.SchemaVersion, SchemaVersion)
	}
	if m.ID = strings.TrimSpace(m.ID); m.ID == "" {
		return nil, errorf("%s: no id", name)
	}
	aliases := m.Aliases[:0]
	for _, a := range m.Aliases {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" && a != m.ID {
			aliases = append(aliases, a)
		}
	}
	m.Aliases = aliases
	m.Detect.normalize()
	if !m.Detect.any() {
		return nil, errorf("%s: manifest %q matches nothing", name, m.ID)
	}
	if err := m.Detect.checkGenericNames(name, m.ID); err != nil {
		return nil, err
	}
	if m.Screen.Lines <= 0 {
		m.Screen.Lines = defaultScreenLines
	}
	if m.Screen.Lines > maxRegionLines {
		return nil, errorf("%s: manifest %q screen lines %d, limit %d", name, m.ID, m.Screen.Lines, maxRegionLines)
	}
	var budget gateBudget
	for i := range m.Screen.Rule {
		if err := m.Screen.Rule[i].check("screen", screenStates, m.Screen.FoldCase, m.Screen.Lines, &budget); err != nil {
			return nil, errorf("%s: manifest %q screen rule %d: %w", name, m.ID, i, err)
		}
	}
	if err := checkWaitsOn(m.Screen.WaitsOn); err != nil {
		return nil, errorf("%s: manifest %q screen: %w", name, m.ID, err)
	}
	for i := range m.Title.Rule {
		if err := m.Title.Rule[i].check("title", screenStates, m.Title.FoldCase, 0, &budget); err != nil {
			return nil, errorf("%s: manifest %q title rule %d: %w", name, m.ID, i, err)
		}
	}
	for i := range m.Notify.Rule {
		if err := m.Notify.Rule[i].check("notify", notifyStates, m.Notify.FoldCase, 0, &budget); err != nil {
			return nil, errorf("%s: manifest %q notify rule %d: %w", name, m.ID, i, err)
		}
	}
	m.Screen.order = priorityOrder(m.Screen.Rule)
	m.Title.order = priorityOrder(m.Title.Rule)
	m.Notify.order = priorityOrder(m.Notify.Rule)
	if err := m.Input.normalize(); err != nil {
		return nil, errorf("%s: manifest %q input: %w", name, m.ID, err)
	}
	m.Resume.harness = m.ID
	if err := m.Resume.normalize(); err != nil {
		return nil, errorf("%s: manifest %q resume: %w", name, m.ID, err)
	}
	if err := m.Launch.normalize(); err != nil {
		return nil, errorf("%s: manifest %q launch: %w", name, m.ID, err)
	}
	if err := m.Box.check(m.Screen.Lines, m.Screen.Enabled); err != nil {
		return nil, errorf("%s: manifest %q prompt_box: %w", name, m.ID, err)
	}
	if err := checkTranscript(name, m.ID, &m.Transcript); err != nil {
		return nil, err
	}
	if m.DisplayName == "" {
		m.DisplayName = m.ID
	}
	return &m, nil
}

func (r *ScreenRule) check(block string, states map[string]struct{}, foldCase bool, lines int, b *gateBudget) error {
	if _, ok := states[r.State]; !ok {
		return errorf("unknown state %q", r.State)
	}
	if err := r.Gate.compile(foldCase, 0, b); err != nil {
		return err
	}
	if r.Kind = strings.ToLower(strings.TrimSpace(r.Kind)); r.Kind != "" && !promptKinds[r.Kind] {
		return errorf("unknown kind %q (approval or question)", r.Kind)
	}
	if err := r.Answers.check(block, r.State); err != nil {
		return err
	}
	switch r.Asks = strings.ToLower(strings.TrimSpace(r.Asks)); r.Asks {
	case "":
	case AsksStartup, AsksTool:
		if block == "notify" || r.State != "needs_input" {
			return errorf("asks: only a needs_input rule that reads a prompt takes it")
		}
	default:
		return errorf("unknown asks %q (%s or %s)", r.Asks, AsksStartup, AsksTool)
	}
	if r.FolderTrust && r.Asks != AsksStartup {
		return errorf("folder_trust: only a rule with asks = %q takes it", AsksStartup)
	}
	if r.Show = strings.ToLower(strings.TrimSpace(r.Show)); r.Show != "" {
		if r.Show != ShowDialog {
			return errorf("unknown show %q (%s)", r.Show, ShowDialog)
		}
		if block != "screen" || r.State != "needs_input" {
			return errorf("show: only a needs_input screen rule shows a prompt")
		}
	}
	if len(r.HintFields) > 0 && r.ToolField == "" {
		return errorf("hint_fields needs tool_field")
	}
	if r.ToolField != "" || len(r.WhatFields) > 0 {
		if r.Show != ShowDialog {
			return errorf("tool_field and what_fields need show = %q", ShowDialog)
		}
		if len(r.WhatFields) > maxWhatFields {
			return errorf("what_fields: %d labels, limit %d", len(r.WhatFields), maxWhatFields)
		}
		if len(r.WhatFields)+len(r.HintFields) > maxWhatFields {
			return errorf("what_fields and hint_fields: %d labels, limit %d", len(r.WhatFields)+len(r.HintFields), maxWhatFields)
		}
		labels := append(append([]string{r.ToolField}, r.WhatFields...), r.HintFields...)
		for i, f := range labels {
			f = strings.ToLower(strings.TrimSpace(f))
			if f == "" || strings.ContainsFunc(f, unicode.IsSpace) {
				return errorf("tool_field and what_fields: %q is not one word", labels[i])
			}
			labels[i] = f
		}
		r.ToolField = labels[0]
		r.WhatFields = labels[1 : 1+len(r.WhatFields)]
		r.HintFields = labels[1+len(r.WhatFields):]
	}
	switch block {
	case "notify":
		if strings.TrimSpace(r.Region) != "" {
			return errorf("region %q: a notify rule reads the notification and takes no region", r.Region)
		}
		return nil
	case "title":
		region, err := normalizeTitleRegion(r.Region)
		if err != nil {
			return err
		}
		r.Region = region
		return nil
	}
	region, bottom, err := normalizeScreenRegion(r.Region)
	if err != nil {
		return err
	}
	if bottom > lines {
		return errorf("region %s reads past the %d lines the manifest reads; raise [screen] lines", region, lines)
	}
	r.Region = region
	if r.State == "idle" && r.Region != RegionPromptBox && !r.provesShape() {
		return errorf("an idle rule must read region = %q or carry a regex that pins the input box", RegionPromptBox)
	}
	return nil
}

var regexCompileMu sync.Mutex

type compiledRegex struct {
	src    string
	lit    string
	re     atomic.Pointer[regexp.Regexp]
	subexp int
	fold   bool
}

func (c *compiledRegex) regexp() *regexp.Regexp {
	if re := c.re.Load(); re != nil {
		return re
	}
	regexCompileMu.Lock()
	defer regexCompileMu.Unlock()
	if re := c.re.Load(); re != nil {
		return re
	}
	re := regexp.MustCompile(c.src)
	c.re.Store(re)
	return re
}

func (c *compiledRegex) mayMatch(s string) bool {
	if c.lit == "" {
		return true
	}
	if c.fold {
		return containsASCIIFold(s, c.lit)
	}
	return strings.Contains(s, c.lit)
}

func (c *compiledRegex) matchString(s string) bool {
	return c.mayMatch(s) && c.regexp().MatchString(s)
}

func initPattern(dst *compiledRegex, full string) error {
	ast, err := syntax.Parse(full, syntax.Perl)
	if err != nil {
		return err
	}
	dst.src = full
	dst.subexp = ast.MaxCap()
	dst.lit, dst.fold = requiredLiteral(ast.Simplify())
	return nil
}

func compileOnePattern(full string) (*compiledRegex, error) {
	cr := new(compiledRegex)
	if err := initPattern(cr, full); err != nil {
		return nil, err
	}
	return cr, nil
}

func compilePatterns(patterns []string) ([]compiledRegex, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	out := make([]compiledRegex, len(patterns))
	for i, p := range patterns {
		if len(p) > maxScreenPattern {
			return nil, errorf("pattern %d is %d bytes, limit %d", i, len(p), maxScreenPattern)
		}
		if err := initPattern(&out[i], "(?m)"+p); err != nil {
			return nil, errorf("pattern %q: %w", p, err)
		}
	}
	return out, nil
}

func requiredLiteral(r *syntax.Regexp) (string, bool) {
	if r == nil {
		return "", false
	}
	switch r.Op {
	case syntax.OpLiteral:
		if len(r.Rune) == 0 {
			return "", false
		}
		if r.Flags&syntax.FoldCase == 0 {
			var best, cur []rune
			for _, ch := range r.Rune {
				if ch != unicode.ReplacementChar {
					cur = append(cur, ch)
					if len(cur) > len(best) {
						best = append(best[:0], cur...)
					}
				} else {
					cur = cur[:0]
				}
			}
			return string(best), false
		}
		var best, cur []byte
		for _, ch := range r.Rune {
			safe := ch < utf8.RuneSelf
			for f := unicode.SimpleFold(ch); safe && f != ch; f = unicode.SimpleFold(f) {
				safe = f < utf8.RuneSelf
			}
			if safe {
				if 'A' <= ch && ch <= 'Z' {
					ch += 'a' - 'A'
				}
				cur = append(cur, byte(ch))
				if len(cur) > len(best) {
					best = append(best[:0], cur...)
				}
			} else {
				cur = cur[:0]
			}
		}
		return string(best), len(best) > 0
	case syntax.OpCapture, syntax.OpPlus:
		if len(r.Sub) == 1 {
			return requiredLiteral(r.Sub[0])
		}
	case syntax.OpRepeat:
		if r.Min >= 1 && len(r.Sub) == 1 {
			return requiredLiteral(r.Sub[0])
		}
	case syntax.OpConcat:
		var best string
		var bestFold bool
		bestScore := 0
		for _, sub := range r.Sub {
			lit, fold := requiredLiteral(sub)
			if lit == "" {
				continue
			}
			score := len(lit) * 2
			if !fold {
				score++
			}
			if score > bestScore {
				best, bestFold, bestScore = lit, fold, score
			}
		}
		return best, bestFold
	}
	return "", false
}

func containsASCIIFold(hay, lower string) bool {
	n := len(lower)
	if n == 0 {
		return true
	}
	if len(hay) < n {
		return false
	}
	b0 := lower[0]
	b0u := b0
	if 'a' <= b0 && b0 <= 'z' {
		b0u = b0 - 32
	}
	limit := len(hay) - n
	for i := 0; i <= limit; i++ {
		c := hay[i]
		if c != b0 && c != b0u {
			continue
		}
		j := 1
		for ; j < n; j++ {
			hc, lc := hay[i+j], lower[j]
			if hc == lc {
				continue
			}
			if 'a' <= lc && lc <= 'z' && hc == lc-32 {
				continue
			}
			break
		}
		if j == n {
			return true
		}
	}
	return false
}

var screenStates = map[string]struct{}{
	"working":       {},
	"needs_input":   {},
	"idle":          {},
	"limit_reached": {},
}

var notifyStates = map[string]struct{}{
	"working":     {},
	"needs_input": {},
	"idle":        {},
	"done":        {},
}

func (d *Detect) normalize() {
	for _, list := range []*[]string{&d.Comm, &d.Argv0, &d.ArgvPath, &d.ExeGlob} {
		out := (*list)[:0]
		for _, v := range *list {
			if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
				out = append(out, v)
			}
		}
		*list = out
	}
	d.argvSegments = make([][]string, len(d.ArgvPath))
	for i, want := range d.ArgvPath {
		d.argvSegments[i] = segments(want)
	}
}

func (d *Detect) any() bool {
	return len(d.Comm)+len(d.Argv0)+len(d.ArgvPath)+len(d.ExeGlob) > 0
}

func (d *Detect) checkGenericNames(file, id string) error {
	if d.Require.any() {
		return nil
	}
	for _, n := range append(append([]string{}, d.Comm...), d.Argv0...) {
		if len(n) < genericNameLimit {
			return errorf(
				"%s: manifest %q matches on the generic name %q alone; add a [detect.require] block",
				file, id, n)
		}
	}
	return nil
}

func (d *Detect) matches(p ProcInfo, run string) (string, bool) {
	if d.Require.satisfied(p) {
		if comm := p.CommBase(); contains(d.Comm, comm) {
			return "comm=" + comm, true
		}
		if argv0 := p.Argv0Base(); contains(d.Argv0, argv0) {
			return "argv0=" + argv0, true
		}
		if runName := BaseName(run); run != "" && contains(d.Argv0, runName) {
			return "argv0=" + runName + " (run token)", true
		}
	}
	if p.Exe != "" {
		for _, pattern := range d.ExeGlob {
			if matchExeGlob(pattern, p.Exe) {
				return "exe_glob=" + pattern, true
			}
		}
	}
	if run != "" {
		have := segments(run)
		for i, want := range d.argvSegments {
			if packageSegments(have, want) {
				return "argv_path=" + d.ArgvPath[i], true
			}
		}
	}
	return "", false
}

func contains(list []string, v string) bool {
	if v == "" {
		return false
	}
	return slices.Contains(list, v)
}
