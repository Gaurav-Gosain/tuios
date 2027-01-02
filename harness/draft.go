package harness

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// BoxRule is a manifest's [prompt_box] block: where the input box is, and what
// it reads when it is empty.
type BoxRule struct {
	// Region is the screen region that holds the box (region.go). A screen
	// where that region is missing has no box to judge, and BoxDraft says it
	// cannot tell.
	Region string `toml:"region"`
	// Empty holds patterns for the region's text with nothing typed in it:
	// its lines with blank ones dropped, joined with newlines. The box is
	// empty when one of them matches. Write them anchored, with \A and \z,
	// since a pattern that matches part of the text matches a draft too.
	Empty []string `toml:"empty"`
	// Present holds patterns that must match the region's text for the screen
	// to hold a prompt box at all. When none matches, ReadBox reports an
	// unseen box rather than a draft.
	Present []string `toml:"present"`
	// Blocked holds patterns checked against the whole visible screen. When
	// any matches, an overlay, command palette or shell mode owns the keys,
	// and ReadBox reports an unseen box even if the empty box stays visible.
	Blocked []string `toml:"blocked"`
	// RuleBorders marks a box framed by two horizontal rules of equal display
	// width, such as Pi's composer. Matching the bottom border's width keeps a
	// short line of dashes inside a draft from posing as the top border.
	RuleBorders bool `toml:"rule_borders"`
	// Marker matches the start of the row the person types on, for a harness
	// that draws its placeholder faint on that row. When the last such row
	// holds faint text and nothing else, the box is empty, whatever the rows
	// under it wrap to in a narrow pane.
	Marker string `toml:"marker"`
	// Noise matches the characters a harness draws over its placeholder as
	// decoration, such as the moving dots of Codex. The marker row is read
	// without them. They never make a row empty on their own: the placeholder
	// must still be there.
	Noise string `toml:"noise"`
	// Hints list the exact rows drawn by an empty box, including the prompt
	// sign. Match before hiding faint cells, as the cursor can highlight one
	// letter of a faint hint. A narrow pane cuts such a row and ends it with
	// "...". The cut row reads as an empty one when it starts like a hint, is
	// straight under a border, and fills the box up to its last cell.
	Hints []string `toml:"hints"`
	// Rest marks a harness whose empty box proves that it waits, when no
	// screen rule matches: it draws its working row for a whole turn, and it
	// takes text from the first frame that holds the box. Set it only when
	// both were measured.
	Rest bool `toml:"rest"`
	// Source says how the patterns were obtained, the way [input] does:
	// measured on a release, or derived from a description.
	Source string `toml:"source"`

	empty   []compiledRegex
	present []compiledRegex
	blocked []compiledRegex
	marker  *compiledRegex
	noise   *compiledRegex
}

func (b *BoxRule) check(lines int, screenOn bool) error {
	if len(b.Empty) == 0 {
		if strings.TrimSpace(b.Region) != "" || len(b.Present) > 0 || len(b.Blocked) > 0 || b.RuleBorders || b.Marker != "" || b.Noise != "" || len(b.Hints) > 0 || b.Rest {
			return errorf("region, present, blocked, rule_borders, marker, noise, hints or rest without empty patterns")
		}
		return nil
	}
	if !screenOn {
		return errorf("needs [screen] enabled, which reads the box")
	}
	region, bottom, err := normalizeScreenRegion(b.Region)
	if err != nil {
		return err
	}
	if bottom > lines {
		return errorf("region %s reads past the %d lines the manifest reads; raise [screen] lines", region, lines)
	}
	b.Region = region
	res, err := compilePatterns(b.Empty)
	if err != nil {
		return err
	}
	b.empty = res
	if len(b.Present) > 0 {
		present, err := compilePatterns(b.Present)
		if err != nil {
			return err
		}
		b.present = present
	}
	if len(b.Blocked) > 0 {
		blocked, err := compilePatterns(b.Blocked)
		if err != nil {
			return err
		}
		b.blocked = blocked
	}
	if b.Marker != "" {
		marker, err := compilePatterns([]string{b.Marker})
		if err != nil {
			return err
		}
		b.marker = &marker[0]
	}
	if b.Noise != "" {
		if b.marker == nil {
			return errorf("noise without a marker")
		}
		noise, err := compilePatterns([]string{b.Noise})
		if err != nil {
			return err
		}
		b.noise = &noise[0]
	}
	return nil
}

const hintCut = "..."

func (b *BoxRule) hintSign(border, row string) (sign string, ok bool) {
	if !isBoxBorder(border) {
		return "", false
	}
	kept, cut := strings.CutSuffix(row, hintCut)
	cut = cut && ansi.StringWidth(row) == ansi.StringWidth(border)-1
	for _, hint := range b.Hints {
		sign, text, _ := strings.Cut(hint, " ")
		if text != "" && (row == hint || row == sign+"\u00a0"+text) {
			return sign, true
		}
		if cut && text != "" && len(kept) > len(sign)+1 && len(kept) < len(hint) && strings.HasPrefix(hint, kept) {
			return sign, true
		}
	}
	return "", false
}

func (b *BoxRule) withoutHints(tail, shown []string) []string {
	if len(b.Hints) == 0 {
		return shown
	}
	out := shown
	for i := 1; i < len(tail); i++ {
		if sign, ok := b.hintSign(tail[i-1], tail[i]); ok {
			if &out[0] == &shown[0] {
				out = slices.Clone(shown)
			}
			out[i] = sign
		}
	}
	return out
}

func (b *BoxRule) stripNoise(text string) string {
	if b.noise != nil {
		text = b.noise.regexp().ReplaceAllLiteralString(text, "")
	}
	return text
}

func (b *BoxRule) blank(text string) bool {
	return strings.TrimSpace(b.stripNoise(text)) == ""
}

func hasScrollArrow(text string) bool {
	s := strings.TrimRightFunc(text, unicode.IsSpace)
	return strings.HasSuffix(s, "↑") || strings.HasSuffix(s, "↓")
}

func (b *BoxRule) scrolledMarker(tail []string) bool {
	if b.marker == nil {
		return false
	}
	re := b.marker.regexp()
	for _, line := range slices.Backward(tail) {
		at := re.FindStringIndex(line)
		if at == nil {
			continue
		}
		return hasScrollArrow(b.stripNoise(line[at[1]:]))
	}
	return false
}

func shellPromptRow(line string) bool {
	t := strings.TrimSpace(line)
	return t == "!" || strings.HasPrefix(t, "! ")
}

func (b *BoxRule) markerRow(tail []string) int {
	if b.marker == nil {
		return -1
	}
	for i, line := range slices.Backward(tail) {
		if b.marker.matchString(line) {
			return i
		}
	}
	return -1
}

func (b *BoxRule) showsPlaceholder(tail, shown []string) (int, bool) {
	if b.marker == nil {
		return -1, false
	}
	re := b.marker.regexp()
	for i, line := range slices.Backward(tail) {
		at := re.FindStringIndex(line)
		if at == nil {
			continue
		}
		for _, after := range tail[i+1:] {
			if shellPromptRow(after) {
				return -1, false
			}
		}
		left := re.FindStringIndex(shown[i])
		rest := strings.TrimSpace(b.stripNoise(line[at[1]:]))
		return i, left != nil && !hasScrollArrow(rest) && strings.ContainsFunc(rest, unicode.IsLetter) && b.blank(shown[i][left[1]:])
	}
	return -1, false
}

// HasBoxRule reports whether the harness says what its empty input box looks
// like. A nil registry knows no harness.
func (r *Registry) HasBoxRule(id string) bool {
	if r == nil {
		return false
	}
	m := r.Lookup(id)
	return m != nil && len(m.Box.empty) > 0
}

// EmptyBoxIsRest reports whether the harness waits for a prompt when its
// screen shows an empty input box and no screen rule matches. See BoxRule.Rest.
// CanProveIdle does not count it: a harness can draw a box that the patterns
// do not know, and then only silence tells that it waits.
func (r *Registry) EmptyBoxIsRest(id string) bool {
	if r == nil {
		return false
	}
	m := r.Lookup(id)
	return m != nil && m.Screen.Enabled && m.Box.Rest
}

// BoxDraft reads the harness's input box. tail is the pane's tail as TailText
// reads it, and shown is the same lines with every cell the program drew faint
// left blank, or nil to read tail itself. Placeholders and suggestions are
// drawn faint (Codex's "Explain this codebase", Claude Code's suggested next
// prompt), so the person's own text is what shown keeps. known is false when
// the harness has no [prompt_box] block or the screen shows no box, and draft
// is then false. A box whose bottom is below the end of the screen is not known
// to be empty here: ReadBox can tell.
func (r *Registry) BoxDraft(id string, tail, shown []string) (draft, known bool) {
	b := r.ReadBox(id, tail, shown, -1)
	return b.Draft, b.Known
}

// Box is what ReadBox makes of an input box.
type Box struct {
	// Known is false when the screen does not say what the box holds.
	Known bool
	// Draft is true when the box holds text. It is false when Known is false.
	Draft bool
	// Cut is true when the pane is too short to show the bottom of the box. A
	// cut box with Draft false shows an empty first row. Text on a later row
	// of the box is below the end of the screen and cannot be seen, so a
	// caller that types must know in another way that nobody wrote there.
	Cut bool
	// Form means that a menu could take input instead of the box.
	Form bool
	// Blocked means that the screen shows something the manifest or the form
	// rules know and that is not the prompt box, such as a shell mode or a
	// palette. Known is false too. When both are false, the drawing is new to
	// the rules, which proves nothing. Only ReadMailBox sets it.
	Blocked bool
}

func lazyRE(pattern string) func() *regexp.Regexp {
	var once sync.Once
	var re *regexp.Regexp
	return func() *regexp.Regexp {
		once.Do(func() { re = regexp.MustCompile(pattern) })
		return re
	}
}

var (
	formChoice      = lazyRE(`^\s*[❯›»>]\s*[0-9]+[.)]`)
	formOptionRow   = lazyRE(`^\s*(?:[❯›»>→●]\s+\S|[0-9]+[.)]\s+\S|\S+\s+[❯›]\s+\S)`)
	formFooterStart = lazyRE(`(?i)^[\s─]*(?:press|enter|esc|tab|space|shift\+tab|ctrl|arrows?|\^|↑|↓|←|→)`)
	formFooter      = lazyRE(`(?i)(?:enter\s+(?:to\s+)?(?:confirm|select|submit)|space\s+to\s+toggle|arrows?\s+to\s+navigate|arrow\s+keys\s+to\s+navigate|(?:↑/↓|↑↓)\s+(?:to\s+)?(?:navigate|select|choose)|←/→\s+(?:to\s+)?(?:switch|navigate|filter)|tab\s+(?:to\s+)?(?:amend|add\s+notes|complete)|esc\s+(?:to\s+)?(?:cancel|exit|close)|navigate)[^\n.]*(?:·|•|\||,|\bor\b)[^\n.]*(?:enter\s+(?:to\s+)?(?:confirm|select|submit)|space\s+to\s+toggle|arrows?\s+to\s+navigate|arrow\s+keys\s+to\s+navigate|(?:↑/↓|↑↓)\s+(?:to\s+)?(?:navigate|select|choose)|←/→\s+(?:to\s+)?(?:switch|navigate|filter)|tab\s+(?:to\s+)?(?:amend|add\s+notes|complete)|esc\s+(?:to\s+)?(?:cancel|exit|close|go\s+back|interrupt)|ctrl\+[a-z]\s+to\s+\S+)`)
	formActionHint  = lazyRE(`(?i)^\s*(?:press\s+)?(?:enter\s+(?:to\s+)?(?:confirm|select|submit)|space\s+to\s+toggle|(?:↑/↓|↑↓)\s+(?:to\s+)?(?:navigate|select|choose)|arrows?\s+to\s+navigate|arrow\s+keys\s+to\s+navigate|esc\s+(?:to\s+)?(?:cancel|exit|close))\s*$`)

	dialogBoxFooter  = lazyRE(`(?i)\b(?:enter\s+submit|esc\s+back|enter\s+confirm|esc\s+skip)\b`)
	belowBoxFooter   = lazyRE(`(?i)\b(?:enter\s+(?:to\s+)?(?:submit|confirm|select)|esc\s+(?:to\s+)?(?:back|skip|exit|close)|(?:↑/↓|↑↓)\s+(?:to\s+)?(?:navigate|select|choose)|arrows?\s+to\s+navigate|space to toggle)\b`)
	bareCancelFooter = lazyRE(`(?i)^\s*esc\s+(?:to\s+)?cancel\s*$`)
)

const formFooterRows = 4

func footerEndsSentence(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasSuffix(t, ".") || strings.HasSuffix(t, "?") || strings.HasSuffix(t, "!")
}

func hasMenuOptionRow(rows []string) bool {
	re := formOptionRow()
	for _, row := range rows {
		if re.MatchString(row) {
			return true
		}
	}
	return false
}

func menuFooterAbove(rows []string) bool {
	if len(rows) == 0 {
		return false
	}
	start := max(0, len(rows)-formFooterRows)
	for i := start; i < len(rows); i++ {
		line := rows[i]
		if !formFooterStart().MatchString(line) && (i > 0 || !strings.ContainsAny(line, "·|") || startsWithSpinner(line)) {
			continue
		}
		chunk := make([]string, 0, len(rows)-i)
		for _, row := range rows[i:] {
			chunk = append(chunk, strings.TrimSpace(row))
		}
		joined := strings.Join(chunk, " ")
		if footerEndsSentence(joined) {
			continue
		}
		compact := strings.Join(chunk, "")
		if ff := formFooter(); ff.MatchString(compact) || ff.MatchString(joined) {
			return true
		}
		if hasMenuOptionRow(rows[max(0, i-formFooterRows):i]) {
			if fh := formActionHint(); fh.MatchString(compact) || fh.MatchString(joined) {
				return true
			}
		}
	}
	return false
}

func startsWithSpinner(line string) bool {
	t := strings.TrimSpace(line)
	for _, r := range t {
		return r >= 0x2800 && r <= 0x28FF
	}
	return false
}

func formAbove(tail []string, top int, sent []string) bool {
	fc := formChoice()
	for i, line := range tail[:top] {
		if fc.MatchString(line) && !sentPrompt(line, sent) && !(i > 0 && cutArrow(tail[i-1], line)) {
			return true
		}
	}
	return menuFooterAbove(tail[:top])
}

var arrowStem = lazyRE(`[^\s─-][^\n]*[^=-][=-]\s*$`)

func cutArrow(above, line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), ">") && arrowStem().MatchString(above)
}

const sentPromptMin = 12

func sentPrompt(line string, sent []string) bool {
	for _, sign := range []string{"❯", "›", ">"} {
		text, ok := strings.CutPrefix(line, sign)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		return len(text) >= sentPromptMin && slices.ContainsFunc(sent, func(s string) bool {
			return strings.HasPrefix(s, text)
		})
	}
	return false
}

func dialogFooterBelow(tail []string) bool {
	return dialogBoxFooter().MatchString(strings.Join(tail, "\n"))
}

func formBelow(tail []string) bool {
	if len(tail) == 0 {
		return false
	}
	joined := strings.Join(tail, "\n")
	if footerEndsSentence(joined) {
		return false
	}
	for _, line := range tail {
		if bareCancelFooter().MatchString(line) {
			return true
		}
	}
	return belowBoxFooter().MatchString(joined) || formFooter().MatchString(joined)
}

func isPureRule(line string) bool {
	t := strings.TrimSpace(line)
	n := 0
	for _, r := range t {
		if r != '─' && r != '━' {
			return false
		}
		n++
	}
	return n >= 3
}

func startsWithRule(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "───") || strings.HasPrefix(t, "━━━")
}

func ruleBoxBounds(tail []string) (top, bottom int, ok bool) {
	bottom = -1
	for i, row := range slices.Backward(tail) {
		if isPureRule(row) {
			bottom = i
			break
		}
	}
	if bottom <= 0 {
		return -1, -1, false
	}
	w := ansi.StringWidth(strings.TrimSpace(tail[bottom]))
	for i := bottom - 1; i >= 0; i-- {
		if startsWithRule(tail[i]) && ansi.StringWidth(strings.TrimSpace(tail[i])) == w {
			return i, bottom, true
		}
	}
	return -1, -1, false
}

func mailBoxTop(m *Manifest, tail []string) int {
	if m.Box.RuleBorders {
		if top, _, ok := ruleBoxBounds(tail); ok {
			return top
		}
		return len(tail)
	}
	for i, row := range slices.Backward(tail) {
		t := strings.TrimSpace(row)
		if m.Box.marker != nil && m.Box.marker.matchString(row) ||
			strings.HasPrefix(row, ">") || strings.HasPrefix(row, promptSign) || strings.HasPrefix(row, "╰─") ||
			strings.HasPrefix(t, "╻▄▄▄") {
			return i
		}
		if strings.HasPrefix(t, "╹▀▀▀") {
			top := i
			for top > 0 && strings.HasPrefix(strings.TrimSpace(tail[top-1]), "┃") {
				top--
			}
			return top
		}
		if strings.HasPrefix(t, "> ") || t == ">" {
			if i+1 < len(tail) && strings.HasPrefix(strings.TrimSpace(tail[i+1]), ":::") {
				return i
			}
		}
	}
	return len(tail)
}

func (b *BoxRule) readCutBox(shown []string, top, below int) Box {
	rows := shown[top+1:]
	if !b.matchesEmpty(rows) {
		return Box{Known: true, Draft: true, Cut: true}
	}
	return Box{Known: len(rows) == 1 && below == 0, Cut: true}
}

func joinNonBlank(rows []string) string {
	var kept []string
	for _, line := range rows {
		if strings.TrimFunc(line, unicode.IsSpace) != "" {
			kept = append(kept, strings.TrimRightFunc(line, unicode.IsSpace))
		}
	}
	return strings.Join(kept, "\n")
}

func matchesAny(patterns []compiledRegex, rows []string) bool {
	text := joinNonBlank(rows)
	for i := range patterns {
		if patterns[i].matchString(text) {
			return true
		}
	}
	return false
}

func (b *BoxRule) isBlocked(tail []string) bool {
	return len(b.blocked) > 0 && matchesAny(b.blocked, tail)
}

func (b *BoxRule) isPresent(rows []string) bool {
	return len(b.present) == 0 || matchesAny(b.present, rows)
}

func (b *BoxRule) matchesEmpty(rows []string) bool {
	return matchesAny(b.empty, rows)
}

// ReadBox reads the harness's input box as BoxDraft does, and also a box that
// the end of a short pane cuts off. below is how many blank rows the screen has
// under the last line of tail, or -1 when the caller does not know. The bottom
// of a box is cut off only when below is 0. A box under a form that waits for
// an answer is not known, since the keys go to the form.
// Any matching needs_input rule sets Form, even when a higher priority rule
// decides the state.
func (r *Registry) ReadBox(id string, tail, shown []string, below int) Box {
	return r.readBox(id, tail, shown, below, false, nil)
}

// ReadBoxNoForm reads the harness's input box like ReadBox when the caller has
// already verified that no needs_input screen rule matches tail.
func (r *Registry) ReadBoxNoForm(id string, tail, shown []string, below int) Box {
	if r == nil {
		return Box{}
	}
	m := r.Lookup(id)
	if m == nil || len(m.Box.empty) == 0 {
		return Box{}
	}
	tail, shown = m.withoutRecap(tail, shown)
	box := m.Box.read(tail, shown, below, nil)
	box.Blocked = false
	return box
}

// ReadMailBox checks the whole visible screen for a form before reading the
// input region. A tail rule can have old prompts outside its input region. sent
// holds the first lines of prompts that the agent already took: such a row
// above the box is part of the conversation, also when it starts with a number.
func (r *Registry) ReadMailBox(id string, tail, shown []string, below int, sent ...string) Box {
	return r.readBox(id, tail, shown, below, true, sent)
}

func (r *Registry) readBox(id string, tail, shown []string, below int, mail bool, sent []string) Box {
	if r == nil {
		return Box{}
	}
	m := r.Lookup(id)
	if m == nil {
		return Box{}
	}
	tail, shown = m.withoutRecap(tail, shown)
	start := 0
	if mail {
		start = max(0, len(tail)-m.Screen.Lines)
	}
	if _, _, form := m.matchScreen(tail[start:], "needs_input"); form {
		return Box{Form: true}
	}
	if len(m.Box.empty) == 0 {
		return Box{}
	}
	if mail {
		return m.readMailBox(tail, shown, below, start, sent)
	}
	box := m.Box.read(tail, shown, below, sent)
	box.Blocked = false
	return box
}

func (b *BoxRule) read(tail, shown []string, below int, sent []string) Box {
	if b.isBlocked(tail) {
		return Box{Blocked: true}
	}
	if len(shown) != len(tail) {
		shown = tail
	}
	shown = b.withoutHints(tail, shown)
	if b.Region == RegionPromptBox {
		top, ok := promptBoxTop(tail)
		if !ok {
			return Box{}
		}
		if formAbove(tail, top, sent) {
			return Box{Blocked: true}
		}
		if _, cut := cutPromptBox(tail); cut {
			return b.readCutBox(shown, top, below)
		}
		if _, bottom, ok := promptBox(tail); ok && formBelow(tail[bottom+1:]) {
			return Box{Blocked: true}
		}
	}
	lo, hi, ok := regionBounds(tail, b.Region)
	if !ok {
		return Box{}
	}
	if b.Region == RegionPromptBox && lo == hi {
		return Box{}
	}
	if b.RuleBorders {
		top, bottom, ok := ruleBoxBounds(tail[lo:hi])
		if !ok {
			return Box{}
		}
		if formAbove(tail, lo+top, sent) || formBelow(tail[lo+bottom+1:hi]) {
			return Box{Blocked: true}
		}
		boxTail, boxShown := tail[lo+top:hi], shown[lo+top:hi]
		if !b.isPresent(boxTail) {
			return Box{}
		}
		if top+1 == bottom && isPureRule(tail[lo+top]) && b.matchesEmpty(boxShown) {
			return Box{Known: true}
		}
		return Box{Known: true, Draft: true}
	}
	if !b.isPresent(tail[lo:hi]) {
		return Box{}
	}
	if b.marker != nil {
		markerSeen := false
		for _, line := range shown[lo:hi] {
			if b.marker.matchString(line) {
				if markerSeen {
					return Box{Known: true, Draft: true}
				}
				markerSeen = true
			}
		}
	}
	if b.scrolledMarker(tail[lo:hi]) {
		return Box{Known: true, Draft: true}
	}
	if i, ok := b.showsPlaceholder(tail[lo:hi], shown[lo:hi]); ok {
		if b.Region != RegionPromptBox && formBelow(tail[lo+i+1:hi]) {
			return Box{Blocked: true}
		}
		return Box{Known: true}
	}
	if b.matchesEmpty(shown[lo:hi]) {
		if b.Region != RegionPromptBox {
			if i := b.markerRow(tail[lo:hi]); i >= 0 {
				if formBelow(tail[lo+i+1 : hi]) {
					return Box{Blocked: true}
				}
			} else if dialogFooterBelow(tail[lo:hi]) {
				return Box{Blocked: true}
			}
		}
		return Box{Known: true}
	}
	return Box{Known: true, Draft: true}
}

func (m *Manifest) readMailBox(tail, shown []string, below, start int, sent []string) Box {
	if m.Box.isBlocked(tail) {
		return Box{Blocked: true}
	}
	if m.Box.Region == RegionPromptBox {
		top, found := promptBoxTop(tail)
		if !found {
			top = len(tail)
		}
		if formAbove(tail, top, sent) {
			return Box{Form: true}
		}
		if _, bottom, ok := promptBox(tail); ok && formBelow(tail[bottom+1:]) {
			return Box{Form: true}
		}
		box := m.Box.read(tail, shown, below, sent)
		if !box.Known && len(m.Box.present) == 0 {
			for _, row := range tail {
				if strings.HasPrefix(row, promptSign) {
					return Box{Known: true, Draft: true}
				}
			}
		}
		return box
	}
	top := mailBoxTop(m, tail)
	if formAbove(tail, top, sent) || top < len(tail) && formChoice().MatchString(tail[top]) {
		return Box{Form: true}
	}
	if m.Box.RuleBorders {
		if top < len(tail) {
			if _, bottom, ok := ruleBoxBounds(tail); ok && formBelow(tail[bottom+1:]) {
				return Box{Form: true}
			}
			if len(shown) == len(tail) {
				shown = shown[top:]
			}
			return m.Box.read(tail[top:], shown, below, sent)
		}
		return Box{}
	}
	if top == len(tail) && (m.ID == "codex" || m.ID == "antigravity") {
		return Box{}
	}
	if m.Box.marker != nil && top < len(tail) {
		start = max(start, top)
	}
	if len(shown) == len(tail) {
		shown = shown[start:]
	}
	return m.Box.read(tail[start:], shown, below, sent)
}
