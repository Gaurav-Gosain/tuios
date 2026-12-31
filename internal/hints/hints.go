// Package hints finds the things on a terminal screen a person is likely to
// want to copy (URLs, paths, hashes, addresses and so on) and names each one
// with a short label to type. It is the text half of hints mode: it knows
// nothing about panes, cells or keys, only about lines of text and the
// alphabet the labels are drawn from.
package hints

import (
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// The built-in pattern names. They are what a config file writes in
// hints.builtins, so they are part of the config format and do not change.
const (
	URL    = "url"
	Path   = "path"
	Diff   = "diff"
	SHA    = "sha"
	IP     = "ip"
	UUID   = "uuid"
	Color  = "color"
	Hex    = "hex"
	Number = "number"
	Email  = "email"
	ID     = "id"
)

// Custom is the kind of a match found by a pattern from the config.
const Custom = "custom"

// Names lists every built-in pattern, in the order the docs describe them.
func Names() []string {
	return []string{URL, Path, Diff, SHA, IP, UUID, Color, Hex, Number, Email, ID}
}

// Match is one thing found on a line. Start and End are the byte range to
// highlight and copy. The range a pattern claimed on the line can be wider
// (a diff header claims the "a/" in front of the path it copies), and that
// wider range is what stops two patterns from matching the same text.
type Match struct {
	Start, End int
	Kind       string
	// Target is the address a link rule built for the match. It is empty for
	// every other match, whose text is what Ctrl and a label opens.
	Target string
}

type pattern struct {
	kind  string
	re    *regexp.Regexp
	find  func(line string) [][2]int
	group int
	line  *regexp.Regexp
	valid func(line string, start, end int) bool
	trim  func(s string) string
}

// Matcher finds matches on lines of text. A nil Matcher finds nothing.
type Matcher struct {
	custom  []pattern
	builtin []pattern
	links   *LinkRules
}

// WithLinkRules makes the matcher label the matches of the link rules too, as
// URL matches that open the address the rule built. It returns the matcher.
func (m *Matcher) WithLinkRules(rules *LinkRules) *Matcher {
	if m != nil && !rules.Empty() {
		m.links = rules
	}
	return m
}

// ParseBuiltins reads the hints.builtins value: "all" (or empty), "none", or
// a comma-separated list of names. It returns the enabled names and any name
// it did not recognise.
func ParseBuiltins(spec string) (enabled, unknown []string) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	switch spec {
	case "", "all":
		return Names(), nil
	case "none":
		return nil, nil
	}
	known := Names()
	for part := range strings.SplitSeq(spec, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if !slices.Contains(known, name) {
			unknown = append(unknown, name)
			continue
		}
		if !slices.Contains(enabled, name) {
			enabled = append(enabled, name)
		}
	}
	return enabled, unknown
}

// CompilePattern compiles one user pattern and reports why it cannot be used.
// A group named "match" narrows what is copied to that group, the way
// tmux-fingers does it.
func CompilePattern(expr string) (*regexp.Regexp, int, error) {
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, 0, err
	}
	if re.MatchString("") {
		return nil, 0, errfmt.Errorf("pattern %q matches empty text", expr)
	}
	return re, max(re.SubexpIndex("match"), 0), nil
}

// New builds a matcher from the enabled built-in names and the user's own
// patterns. A user pattern that does not compile is skipped and reported; the
// rest still work.
func New(builtins []string, custom []string) (*Matcher, []error) {
	m := &Matcher{}
	var errs []error
	for _, expr := range custom {
		re, group, err := CompilePattern(expr)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		m.custom = append(m.custom, pattern{kind: Custom, re: re, group: group})
	}
	for _, p := range builtinPatterns() {
		if slices.Contains(builtins, p.kind) {
			m.builtin = append(m.builtin, p)
		}
	}
	return m, errs
}

type candidate struct {
	claimStart, claimEnd int
	start, end           int
	kind                 string
	rank                 int
	target               string
}

// Find returns the matches on one line, sorted by position, none overlapping.
//
// Link rule matches are settled first: the detector already gave the URLs
// they overlap the win, and the rule is what makes the text open somewhere.
// The user's patterns come next, so a pattern somebody wrote for their own
// work wins over a built-in that happens to cover the same text. Among the
// built-ins the longest claim wins, then the pattern listed first: a URL beats
// the path inside it, and a diff header beats the plain path it contains.
func (m *Matcher) Find(line string) []Match {
	if m == nil || line == "" {
		return nil
	}
	var taken []candidate
	for _, l := range RuleLinks(line, m.links) {
		taken = append(taken, candidate{claimStart: l.Start, claimEnd: l.End, start: l.Start, end: l.End, kind: URL, target: l.Target})
	}
	taken = settle(taken, collect(m.custom, line))
	taken = settle(taken, collect(m.builtin, line))
	sort.Slice(taken, func(i, j int) bool { return taken[i].start < taken[j].start })
	out := make([]Match, 0, len(taken))
	for _, c := range taken {
		out = append(out, Match{Start: c.start, End: c.end, Kind: c.kind, Target: c.target})
	}
	return out
}

func collect(patterns []pattern, line string) []candidate {
	var out []candidate
	for rank, p := range patterns {
		if p.line != nil && !p.line.MatchString(line) {
			continue
		}
		var locs [][]int
		if p.find != nil {
			for _, r := range p.find(line) {
				locs = append(locs, []int{r[0], r[1]})
			}
		} else {
			locs = p.re.FindAllStringSubmatchIndex(line, -1)
		}
		for _, loc := range locs {
			cs, ce := loc[0], loc[1]
			s, e := cs, ce
			if p.group > 0 {
				s, e = loc[2*p.group], loc[2*p.group+1]
				if s < 0 {
					continue
				}
			}
			if p.trim != nil {
				e = s + len(p.trim(line[s:e]))
				ce = max(ce, e)
				if p.group == 0 {
					ce = e
				}
			}
			if e <= s {
				continue
			}
			if p.valid != nil && !p.valid(line, s, e) {
				continue
			}
			out = append(out, candidate{claimStart: cs, claimEnd: ce, start: s, end: e, kind: p.kind, rank: rank})
		}
	}
	return out
}

func settle(taken, cands []candidate) []candidate {
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if la, lb := a.claimEnd-a.claimStart, b.claimEnd-b.claimStart; la != lb {
			return lb < la
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.claimStart < b.claimStart
	})
	for _, c := range cands {
		clash := false
		for _, t := range taken {
			if c.claimStart < t.claimEnd && t.claimStart < c.claimEnd {
				clash = true
				break
			}
		}
		if !clash {
			taken = append(taken, c)
		}
	}
	return taken
}

func wordByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isolated(line string, start, end int, extra string) bool {
	if start > 0 {
		if c := line[start-1]; wordByte(c) || strings.IndexByte(extra, c) >= 0 {
			return false
		}
	}
	if end < len(line) {
		if c := line[end]; wordByte(c) || strings.IndexByte(extra, c) >= 0 {
			return false
		}
	}
	return true
}

func trimPath(s string) string {
	for len(s) > 1 && strings.IndexByte(".,;:", s[len(s)-1]) >= 0 {
		if strings.HasSuffix(s, "/..") || strings.HasSuffix(s, "/.") || s == ".." {
			break
		}
		s = s[:len(s)-1]
	}
	return s
}

func hasDigitAndLetter(s string) bool {
	digit, letter := false, false
	for i := range len(s) {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			digit = true
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
			letter = true
		}
	}
	return digit && letter
}

const kubeKinds = `pods?|po|deployments?|deploy|services?|svc|nodes?|no|jobs?|cronjobs?|cj|` +
	`statefulsets?|sts|daemonsets?|ds|replicasets?|rs|configmaps?|cm|secrets?|` +
	`ingress(?:es)?|ing|namespaces?|ns|persistentvolumeclaims?|pvc|persistentvolumes?|pv|` +
	`serviceaccounts?|sa|endpoints|ep|events?|ev|horizontalpodautoscalers?|hpa|` +
	`roles?|rolebindings?|clusterroles?|clusterrolebindings?|networkpolicies|netpol`

const pathSeg = `[\p{L}\p{M}\p{N}_.@+~%=-]+`

const wordChars = `\p{L}\p{M}\p{N}_`

var (
	builtinPatternsOnce sync.Once
	builtinPatternsVal  []pattern
)

func builtinPatterns() []pattern {
	builtinPatternsOnce.Do(func() {
		builtinPatternsVal = []pattern{
			{
				kind: URL,
				find: URLs,
			},
			{
				kind: URL,
				re:   regexp.MustCompile(`\bgit@[\w.-]+:[\w./~-]+`),
			},
			{
				kind:  Diff,
				re:    regexp.MustCompile(`(?:^|\s)[ab]/(\S+)`),
				line:  regexp.MustCompile(`^(?:diff --git |--- |\+\+\+ )`),
				group: 1,
			},
			{
				kind:  Diff,
				re:    regexp.MustCompile(`:\s+(?:\S+ -> )?(\S+)\s*$`),
				line:  regexp.MustCompile(`^\s*(?:modified|deleted|new file|renamed|copied|typechange|both modified|both added|both deleted|added by us|added by them|deleted by us|deleted by them):\s`),
				group: 1,
			},
			{
				kind: UUID,
				re:   regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`),
			},
			{
				kind: Email,
				re:   regexp.MustCompile(`[` + wordChars + `.+-]+@[` + wordChars + `-]+(?:\.[` + wordChars + `-]+)+`),
			},
			{
				kind: ID,
				re:   regexp.MustCompile(`\b(?:` + kubeKinds + `)(?:\.[a-z0-9.-]+)?/[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?\b`),
			},
			{
				kind: ID,
				re:   regexp.MustCompile(`\b[a-z0-9]+(?:-[a-z0-9]+)*-[a-z0-9]{8,10}-[a-z0-9]{5}\b`),
				valid: func(line string, s, e int) bool {
					tail := line[s:e]
					i := strings.LastIndexByte(tail, '-')
					j := strings.LastIndexByte(tail[:i], '-')
					return strings.ContainsAny(tail[j+1:], "0123456789")
				},
			},
			{
				kind: ID,
				re:   regexp.MustCompile(`\bsha256:[0-9a-f]{12,64}\b`),
			},
			{
				kind: IP,
				re:   regexp.MustCompile(`(?:[0-9a-fA-F]{0,4}:){2,7}[0-9a-fA-F]{0,4}(?:%[\w.]+)?`),
				valid: func(line string, s, e int) bool {
					text := line[s:e]
					if !strings.ContainsAny(text, "0123456789abcdefABCDEF") || !isolated(line, s, e, ":.") {
						return false
					}
					addr, err := netip.ParseAddr(text)
					return err == nil && addr.Is6()
				},
			},
			{
				kind: IP,
				re:   regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?:/\d{1,2}|:\d{1,5})?\b`),
				valid: func(line string, s, e int) bool {
					host := line[s:e]
					if i := strings.IndexAny(host, "/:"); i >= 0 {
						host = host[:i]
					}
					addr, err := netip.ParseAddr(host)
					return err == nil && addr.Is4() && isolated(line, s, e, ".")
				},
			},
			{
				kind: Path,
				re: regexp.MustCompile(`(?:(?:~|\.\.?)?(?:/` + pathSeg + `)+|` + pathSeg + `(?:/` + pathSeg + `)+)/?` +
					`(?::\d+(?::\d+)?)?`),
				trim: trimPath,
				valid: func(line string, s, e int) bool {
					text := line[s:e]
					if strings.Trim(text, "/.~") == "" {
						return false
					}
					if strings.HasPrefix(text, "//") {
						return false
					}
					if text[0] == '/' && s > 0 && (line[s-1] == '<' || wordByte(line[s-1])) {
						return false
					}
					return true
				},
			},
			{
				kind: SHA,
				re:   regexp.MustCompile(`\b[0-9a-f]{7,64}\b`),
				valid: func(line string, s, e int) bool {
					n := e - s
					return (n <= 40 || n == 64) && hasDigitAndLetter(line[s:e])
				},
			},
			{
				kind: Color,
				re:   regexp.MustCompile(`#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b`),
				valid: func(line string, s, e int) bool {
					if s > 0 && wordByte(line[s-1]) {
						return false
					}
					return e-s != 4 || strings.ContainsAny(line[s+1:e], "abcdefABCDEF")
				},
			},
			{
				kind: Hex,
				re:   regexp.MustCompile(`\b0x[0-9a-fA-F]+\b`),
			},
			{
				kind: Number,
				re:   regexp.MustCompile(`\b\d{4,}\b`),
			},
		}
	})
	return builtinPatternsVal
}
