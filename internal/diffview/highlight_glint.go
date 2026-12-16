//go:build !js && !nochroma && !chroma

package diffview

import (
	"unicode/utf8"

	"tuios.dev/glint"
)

const (
	maxHighlightBytes = 4 << 20
	maxHighlightLine  = 4096
)

// Enabled reports whether this build highlights at all. The browser build
// does not: it never shows a review.
const Enabled = true

// Highlight tokenises lines of the file at path as one text, and returns the
// spans of each line. It returns nil when the file type is not known or the
// text is past the limits: the caller draws those lines plain.
//
// The lines are one side of one hunk, in order. Scanning them in order with
// the state of the line before is what keeps a block comment or a
// multi-line string coloured on its later lines. A hunk starts wherever the
// diff does, so a hunk that opens inside a comment is read as code until the
// comment ends; that is the most a view of part of a file can do.
func Highlight(path string, lines []string) [][]Span {
	if len(lines) == 0 {
		return nil
	}
	return highlight(glint.Detect(path, lines[0]), lines)
}

// HighlightLang is Highlight for a code block whose language is named, as
// a Markdown fence names it, rather than known by its file name. It returns
// nil for an empty or unknown name.
func HighlightLang(lang string, lines []string) [][]Span {
	if lang == "" || len(lang) > 32 || len(lines) == 0 {
		return nil
	}
	return highlight(glint.ByName(lang), lines)
}

func highlight(l glint.Lang, lines []string) [][]Span {
	if l == 0 || !withinLimits(lines) {
		return nil
	}
	out := make([][]Span, len(lines))
	var st glint.State
	var toks []glint.Token
	for i, line := range lines {
		st, toks = l.Line(st, line, toks[:0])
		var spans []Span
		start := 0
		for _, t := range toks {
			spans = addSpan(spans, wordStart(line, start, t), wordEnd(line, start, t), classOf(t.Class()))
			start = t.End()
		}
		out[i] = spans
	}
	return out
}

func withinLimits(lines []string) bool {
	total := 0
	for _, l := range lines {
		if len(l) > maxHighlightLine {
			return false
		}
		total += len(l) + 1
	}
	return total <= maxHighlightBytes
}

// Token is a run of one token class in a line, in bytes of the line's text.
// Class is chroma's short CSS class name for the token type: "k" for a
// keyword, "s2" for a double-quoted string, "c1" for a line comment.
type Token struct {
	Start, End int
	Class      string
}

// Tokens is Highlight for a client that colours the code itself. It picks
// the language the same way and keeps the same limits, and gives each run
// chroma's CSS class name rather than a Class. Plain text gets no token. A
// line longer than skipLine characters is read as empty and gets no tokens,
// so one long line costs the others nothing; 0 keeps every line.
func Tokens(path string, lines []string, skipLine int) [][]Token {
	if len(lines) == 0 {
		return nil
	}
	text := lines
	copied := false
	for i, l := range lines {
		if skipLine > 0 && len(l) > skipLine && utf8.RuneCountInString(l) > skipLine {
			if !copied {
				text, copied = append([]string(nil), lines...), true
			}
			text[i] = ""
		}
	}
	l := glint.Detect(path, text[0])
	if l == 0 || !withinLimits(text) {
		return nil
	}
	out := make([][]Token, len(text))
	var st glint.State
	var toks []glint.Token
	for i, line := range text {
		st, toks = l.Line(st, line, toks[:0])
		var row []Token
		start := 0
		for _, t := range toks {
			from, end := wordStart(line, start, t), wordEnd(line, start, t)
			if class := t.Class().CSS(); class != "" && end > from {
				if n := len(row); n > 0 && row[n-1].Class == class && row[n-1].End == from {
					row[n-1].End = end
				} else {
					row = append(row, Token{Start: from, End: end, Class: class})
				}
			}
			start = t.End()
		}
		out[i] = row
	}
	return out
}

func wordStart(line string, start int, t glint.Token) int {
	if start != 0 {
		return start
	}
	end := t.End()
	for start < end && (line[start] == ' ' || line[start] == '\t') {
		start++
	}
	return start
}

func wordEnd(line string, start int, t glint.Token) int {
	end := t.End()
	if t.Class().Category() == glint.Comment {
		return end
	}
	for end > start && (line[end-1] == ' ' || line[end-1] == '\t') {
		end--
	}
	return end
}

func addSpan(spans []Span, start, end int, class Class) []Span {
	if class == Plain || end <= start {
		return spans
	}
	if n := len(spans); n > 0 && spans[n-1].Class == class && spans[n-1].End == start {
		spans[n-1].End = end
		return spans
	}
	return append(spans, Span{Start: start, End: end, Class: class})
}

func classOf(c glint.Class) Class {
	switch {
	case c == glint.CommentPreproc || c == glint.CommentPreprocFile:
		return Preproc
	case c.Category() == glint.Comment:
		return Comment
	case c == glint.KeywordType:
		return Type
	case c == glint.KeywordConstant:
		return Number
	case c.Category() == glint.Keyword:
		return Keyword
	case c == glint.NameFunction || c == glint.NameFunctionMagic:
		return Func
	case c == glint.NameBuiltin || c == glint.NameBuiltinPseudo:
		return Builtin
	case c == glint.NameClass || c == glint.NameException:
		return Type
	case c == glint.NameConstant:
		return Number
	case c == glint.NameDecorator:
		return Preproc
	case c == glint.NameTag:
		return Tag
	case c == glint.NameAttribute || c == glint.NameProperty:
		return Attr
	case c.Category() == glint.String:
		return String
	case c.Category() == glint.Number:
		return Number
	case c == glint.Literal || c == glint.LiteralDate:
		return String
	case c.Category() == glint.Operator:
		return Operator
	case c == glint.Punctuation:
		return Punct
	case c == glint.GenericHeading || c == glint.GenericSubheading:
		return Heading
	}
	return Plain
}
