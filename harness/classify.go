package harness

import (
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Classify matches a harness's screen rules against the bottom of a pane and
// returns the state the best matching rule names, with the index of that rule so
// a diagnostic can say which one fired.
//
// A miss returns ok=false and never a state. A rule is written against one
// agent's TUI at one version, and agent TUIs change in patch releases, so a rule
// that stops matching has to degrade to no opinion. Falling back to a state here
// would turn a stale rule into a confident lie, which is worse than the silence
// it replaces.
//
// Rules are considered highest priority first, and ties go to the one declared
// first, so a manifest reads in the order it is evaluated.
func (r *Registry) Classify(id string, tail []string) (state string, rule int, ok bool) {
	m := r.Lookup(id)
	if m == nil {
		return "", -1, false
	}
	tail, _ = m.withoutRecap(tail, nil)
	return m.matchScreen(tail, "")
}

func (m *Manifest) matchScreen(tail []string, only string) (state string, rule int, ok bool) {
	s := &m.Screen
	if !s.Enabled || len(s.Rule) == 0 || len(tail) == 0 {
		return "", -1, false
	}

	text := newRegionText(tail, s.FoldCase)
	return firstMatch(s.order, s.Rule, func(rl *ScreenRule) bool {
		if only != "" && rl.State != only {
			return false
		}
		hay, folded, ok := text.get(rl.Region, rl.substrings)
		if !ok || !checkRule(rl, hay, folded, nil, strings.Contains) {
			return false
		}
		return (rl.Show != ShowDialog || len(dialogsHolding(regionLines(tail, rl.Region), rl.All, s.FoldCase)) > 0) && (only != "" || !m.wentOn(rl, tail))
	})
}

var (
	runningLineOnce sync.Once
	runningLineVal  *regexp.Regexp
)

func runningLine() *regexp.Regexp {
	runningLineOnce.Do(func() {
		runningLineVal = regexp.MustCompile(`^\s*(?:[*·✢\x{2733}✶✻✽•]|[\x{2801}-\x{28FF}]+)\s+\S.*\((?:[^()]*[\s,])?\d+[hms]\b`)
	})
	return runningLineVal
}

func (b *BoxRule) emptyLast(tail []string) bool {
	i := b.markerRow(tail)
	if i >= 0 {
		tail, i = tail[i:], 0
	} else {
		for j, line := range slices.Backward(tail) {
			if isBoxBorder(line) || strings.Contains(line, "▀▀▀") {
				i = j
				break
			}
		}
	}
	below := tail[i+1:]
	return b.matchesEmpty(tail) && b.isPresent(tail) && !b.isBlocked(tail) && !formBelow(below) && !dialogFooterBelow(below)
}

func (m *Manifest) wentOn(rl *ScreenRule, tail []string) bool {
	if rl.State != "needs_input" {
		return false
	}
	if m.Box.Region != RegionPromptBox && m.Box.emptyLast(tail) {
		return true
	}
	from := 0
	for i, line := range slices.Backward(tail) {
		if runningLine().MatchString(line) && !strings.Contains(line, "aiting for") {
			from = i + 1
			break
		}
	}
	if rl.Region == "" && m.Box.Region == RegionPromptBox {
		if top, bottom, ok := promptBox(tail); ok && top+1 < bottom && m.Box.matchesEmpty(tail[top+1:bottom]) {
			from = max(from, bottom+1)
		}
	}
	if from == 0 {
		return false
	}
	hay, folded, ok := newRegionText(tail[from:], m.Screen.FoldCase).get(rl.Region, true)
	return !ok || !checkRule(rl, hay, folded, nil, strings.Contains)
}

// RuleReport says what one rule made of a pane's screen, and when it refused,
// which strings were the reason.
type RuleReport struct {
	Index    int    `json:"index"`
	State    string `json:"state"`
	Priority int    `json:"priority"`
	Matched  bool   `json:"matched"`
	// Missing lists the all[] strings the screen does not contain. Each one
	// alone is enough to refuse.
	Missing []string `json:"missing,omitempty"`
	// MissingRegex lists the regex[] patterns that matched nothing.
	MissingRegex []string `json:"missing_regex,omitempty"`
	// NoneOf is the any[] list when the screen contains none of it.
	NoneOf []string `json:"none_of,omitempty"`
	// Blocked lists the not[] strings the screen does contain. Each one alone is
	// enough to refuse.
	Blocked []string `json:"blocked,omitempty"`
	// BlockedRegex lists the not_regex[] patterns that matched.
	BlockedRegex []string `json:"blocked_regex,omitempty"`
	// Groups names each nested group that refused, by its path in the rule:
	// "all_of[1] did not match", "no any_of group matched", "none_of[0]
	// matched".
	Groups []string `json:"groups,omitempty"`
	// Empty marks a rule that names no strings at all, which would otherwise
	// match every pane the harness runs in and is refused for that reason.
	Empty bool `json:"empty,omitempty"`
	// Region is the part of the screen the rule reads, empty for the whole
	// tail.
	Region string `json:"region,omitempty"`
	// NoRegion marks a rule whose region is not on the screen at all, such as
	// a prompt_box rule on a screen with no input box.
	NoRegion bool `json:"no_region,omitempty"`
	// NoDialog marks a show = "dialog" rule whose strings are on the screen
	// with no box around them that holds them all.
	NoDialog bool `json:"no_dialog,omitempty"`
	// WentOn marks a needs_input rule whose prompt has a running line or an
	// empty prompt box under it. The agent went on, so the text is old or only
	// printed.
	WentOn bool `json:"went_on,omitempty"`
	// Text is what the rule read: its region's lines joined with newlines, cut
	// to maxReportText bytes. Omitted for a rule reading the whole tail, which
	// the caller already has.
	Text string `json:"text,omitempty"`
}

const maxReportText = 2048

func reportText(s string) string {
	if len(s) <= maxReportText {
		return s
	}
	cut := maxReportText
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "..."
}

// Explain classifies tail and reports what every rule made of it.
//
// It exists because writing a screen rule was otherwise guesswork: the rule is
// matched against text nobody can see, inside a daemon, against a pane that has
// already moved on by the time anyone looks. This answers both halves at once,
// what the classifier read and what each rule did with it, which turns adding a
// harness into an edit and a re-run.
func (r *Registry) Explain(id string, tail []string) (state string, rule int, reports []RuleReport) {
	m := r.Lookup(id)
	if m == nil {
		return "", -1, nil
	}
	tail, _ = m.withoutRecap(tail, nil)
	text := newRegionText(tail, m.Screen.FoldCase)
	reports = make([]RuleReport, 0, len(m.Screen.Rule))
	best, bestIdx, bestPri := "", -1, 0
	for i := range m.Screen.Rule {
		rl := &m.Screen.Rule[i]
		rep := RuleReport{Index: i, State: rl.State, Priority: rl.Priority, Region: rl.Region}
		hay, folded, ok := text.get(rl.Region, true)
		if ok {
			rep.Matched = checkRule(rl, hay, folded, &rep, strings.Contains)
			if rep.Matched && rl.Show == ShowDialog && len(dialogsHolding(regionLines(tail, rl.Region), rl.All, m.Screen.FoldCase)) == 0 {
				rep.Matched, rep.NoDialog = false, true
			}
			if rep.Matched && m.wentOn(rl, tail) {
				rep.Matched, rep.WentOn = false, true
			}
			if rl.Region != "" {
				rep.Text = reportText(hay)
			}
		} else {
			rep.NoRegion = true
		}
		reports = append(reports, rep)
		if !rep.Matched || !m.Screen.Enabled || len(tail) == 0 {
			continue
		}
		if bestIdx == -1 || rl.Priority > bestPri {
			best, bestIdx, bestPri = rl.State, i, rl.Priority
		}
	}
	return best, bestIdx, reports
}

// RuleMessage is the reason a harness's rule reports with its state, or a
// default in the rule's state's own words when the manifest gives none.
func (r *Registry) RuleMessage(id string, rule int) string {
	m := r.Lookup(id)
	if m == nil || rule < 0 || rule >= len(m.Screen.Rule) {
		return ""
	}
	if msg := m.Screen.Rule[rule].Message; msg != "" {
		return msg
	}
	if m.Screen.Rule[rule].State == "needs_input" {
		return "Waits for your answer on the screen."
	}
	return ""
}

// ScreenLines is how many lines from the bottom this harness's rules see, or the
// default when the manifest does not say. Callers read the tail before they know
// whether any rule will match, so this has to be answerable without classifying.
func (r *Registry) ScreenLines(id string) int {
	m := r.Lookup(id)
	if m == nil || !m.Screen.Enabled {
		return 0
	}
	if m.Screen.Lines > 0 {
		return m.Screen.Lines
	}
	return defaultScreenLines
}
