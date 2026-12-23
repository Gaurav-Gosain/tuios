package harness

import (
	"regexp"
	"slices"
	"strings"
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
	// Hints are whole rows, with the prompt sign, that an empty box shows in a
	// color that is not faint. A narrow pane cuts such a row and ends it with
	// "...". The cut row reads as an empty one when it starts like a hint, is
	// straight under a border, and fills the box up to its last cell.
	Hints []string `toml:"hints"`
	// Source says how the patterns were obtained, the way [input] does:
	// measured on a release, or derived from a description.
	Source string `toml:"source"`

	empty  []*regexp.Regexp
	marker *regexp.Regexp
	noise  *regexp.Regexp
}

func (b *BoxRule) check(lines int, screenOn bool) error {
	if len(b.Empty) == 0 {
		if strings.TrimSpace(b.Region) != "" || b.Marker != "" || b.Noise != "" || len(b.Hints) > 0 {
			return errorf("region, marker, noise or hints without empty patterns")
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
	if b.Marker != "" {
		marker, err := compilePatterns([]string{b.Marker})
		if err != nil {
			return err
		}
		b.marker = marker[0]
	}
	if b.Noise != "" {
		if b.marker == nil {
			return errorf("noise without a marker")
		}
		noise, err := compilePatterns([]string{b.Noise})
		if err != nil {
			return err
		}
		b.noise = noise[0]
	}
	return nil
}

const hintCut = "..."

func (b *BoxRule) cutHint(border, row string) (sign string, ok bool) {
	kept, cut := strings.CutSuffix(row, hintCut)
	if !cut || !isBoxBorder(border) || ansi.StringWidth(row) != ansi.StringWidth(border)-1 {
		return "", false
	}
	for _, hint := range b.Hints {
		sign, text, _ := strings.Cut(hint, " ")
		if text != "" && len(kept) > len(sign)+1 && len(kept) < len(hint) && strings.HasPrefix(hint, kept) {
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
		if sign, ok := b.cutHint(tail[i-1], tail[i]); ok {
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
		text = b.noise.ReplaceAllLiteralString(text, "")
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
	for _, line := range slices.Backward(tail) {
		at := b.marker.FindStringIndex(line)
		if at == nil {
			continue
		}
		return hasScrollArrow(b.stripNoise(line[at[1]:]))
	}
	return false
}

func (b *BoxRule) showsPlaceholder(tail, shown []string) bool {
	if b.marker == nil {
		return false
	}
	for i, line := range slices.Backward(tail) {
		at := b.marker.FindStringIndex(line)
		if at == nil {
			continue
		}
		left := b.marker.FindStringIndex(shown[i])
		rest := strings.TrimSpace(b.stripNoise(line[at[1]:]))
		return left != nil && !hasScrollArrow(rest) && strings.ContainsFunc(rest, unicode.IsLetter) && b.blank(shown[i][left[1]:])
	}
	return false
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
}

var formFooter = regexp.MustCompile(`(?i)(?:(?:\b(?:enter\s+to\s+(?:confirm|select|submit)|space\s+to\s+toggle|arrows?\s+to\s+navigate)|(?:↑/↓|↑↓)\s+to\s+navigate)\b[\s\S]*\besc\s+to\s+(?:cancel|exit)\b|\besc\s+to\s+cancel\b[\s\S]*\btab\s+to\s+amend\b)`)

var dialogBoxFooter = regexp.MustCompile(`(?i)\b(?:enter\s+submit|esc\s+back|enter\s+confirm|esc\s+skip)\b`)

const formFooterRows = 4

func formAbove(tail []string, top int) bool {
	above := tail[max(top-formFooterRows, 0):top]
	if formFooter.MatchString(strings.Join(above, "\n")) {
		return true
	}
	for _, line := range above {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, promptSign) && menuOption(s) {
			return true
		}
	}
	return false
}

func dialogFooterBelow(tail []string) bool {
	return dialogBoxFooter.MatchString(strings.Join(tail[max(len(tail)-formFooterRows, 0):], "\n"))
}

func (r *Registry) readCutBox(m *Manifest, tail, shown []string, top, below int) Box {
	if state, _, ok := r.Classify(m.ID, tail); ok && state == "needs_input" {
		return Box{Cut: true}
	}
	rows := shown[top+1:]
	if !m.Box.matchesEmpty(rows) {
		return Box{Known: true, Draft: true, Cut: true}
	}
	return Box{Known: len(rows) == 1 && below == 0, Cut: true}
}

func (b *BoxRule) matchesEmpty(rows []string) bool {
	var kept []string
	for _, line := range rows {
		if strings.TrimFunc(line, unicode.IsSpace) != "" {
			kept = append(kept, strings.TrimRightFunc(line, unicode.IsSpace))
		}
	}
	text := strings.Join(kept, "\n")
	for _, re := range b.empty {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

// ReadBox reads the harness's input box as BoxDraft does, and also a box that
// the end of a short pane cuts off. below is how many blank rows the screen has
// under the last line of tail, or -1 when the caller does not know. The bottom
// of a box is cut off only when below is 0. A box under a form that waits for
// an answer is not known, since the keys go to the form.
func (r *Registry) ReadBox(id string, tail, shown []string, below int) Box {
	if r == nil {
		return Box{}
	}
	m := r.Lookup(id)
	if m == nil || len(m.Box.empty) == 0 {
		return Box{}
	}
	if len(shown) != len(tail) {
		shown = tail
	}
	shown = m.Box.withoutHints(tail, shown)
	if m.Box.Region == RegionPromptBox {
		top, ok := promptBoxTop(tail)
		if !ok || formAbove(tail, top) {
			return Box{}
		}
		if _, cut := cutPromptBox(tail); cut {
			return r.readCutBox(m, tail, shown, top, below)
		}
	}
	lo, hi, ok := regionBounds(tail, m.Box.Region)
	if !ok {
		return Box{}
	}
	if m.Box.Region == RegionPromptBox && lo == hi {
		return Box{}
	}
	if m.Box.marker != nil {
		markerSeen := false
		for _, line := range shown[lo:hi] {
			if m.Box.marker.MatchString(line) {
				if markerSeen {
					return Box{Known: true, Draft: true}
				}
				markerSeen = true
			}
		}
	}
	if m.Box.scrolledMarker(tail[lo:hi]) {
		return Box{Known: true, Draft: true}
	}
	if m.Box.showsPlaceholder(tail[lo:hi], shown[lo:hi]) {
		if m.Box.Region != RegionPromptBox && dialogFooterBelow(tail[lo:hi]) {
			return Box{}
		}
		return Box{Known: true}
	}
	if m.Box.matchesEmpty(shown[lo:hi]) {
		if m.Box.Region != RegionPromptBox && dialogFooterBelow(tail[lo:hi]) {
			return Box{}
		}
		return Box{Known: true}
	}
	return Box{Known: true, Draft: true}
}
