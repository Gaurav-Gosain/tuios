package fang

import (
	"image/color"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"charm.land/tone"
	"github.com/charmbracelet/x/term"
)

// ColorScheme describes a colorscheme.
type ColorScheme struct {
	Base           color.Color
	Title          color.Color
	Description    color.Color
	Codeblock      color.Color
	Program        color.Color
	DimmedArgument color.Color
	Comment        color.Color
	Flag           color.Color
	FlagDefault    color.Color
	Command        color.Color
	QuotedString   color.Color
	Argument       color.Color
	Help           color.Color
	Dash           color.Color
	ErrorHeader    [2]color.Color // 0=fg 1=bg
	ErrorDetails   color.Color
}

// DefaultColorScheme is the default colorscheme.
func DefaultColorScheme(c lipgloss.LightDarkFunc) ColorScheme {
	return ColorScheme{
		Base:           c(tone.Charcoal, tone.Ash),
		Title:          tone.Charple,
		Codeblock:      c(tone.Salt, lipgloss.Color("#2F2E36")),
		Program:        c(tone.Malibu, tone.Guppy),
		Command:        c(tone.Pony, tone.Cheeky),
		DimmedArgument: c(tone.Squid, tone.Oyster),
		Comment:        c(tone.Squid, lipgloss.Color("#747282")),
		Flag:           c(lipgloss.Color("#0CB37F"), tone.Guac),
		Argument:       c(tone.Charcoal, tone.Ash),
		Description:    c(tone.Charcoal, tone.Ash),
		FlagDefault:    c(tone.Smoke, tone.Squid),
		QuotedString:   c(tone.Coral, tone.Salmon),
		ErrorHeader: [2]color.Color{
			tone.Butter,
			tone.Cherry,
		},
	}
}

// Styles represents all the styles used.
type Styles struct {
	Text            lipgloss.Style
	Title           lipgloss.Style
	Span            lipgloss.Style
	ErrorHeader     lipgloss.Style
	ErrorText       lipgloss.Style
	FlagDescription lipgloss.Style
	FlagDefault     lipgloss.Style
	Codeblock       Codeblock
	Program         Program
}

// Codeblock styles.
type Codeblock struct {
	Base    lipgloss.Style
	Program Program
	Text    lipgloss.Style
	Comment lipgloss.Style
}

// Program name, args, flags, styling.
type Program struct {
	Name           lipgloss.Style
	Command        lipgloss.Style
	Flag           lipgloss.Style
	Argument       lipgloss.Style
	DimmedArgument lipgloss.Style
	QuotedString   lipgloss.Style
}

func mustColorscheme(cs func(lipgloss.LightDarkFunc) ColorScheme) ColorScheme {
	var isDark bool
	if term.IsTerminal(os.Stdout.Fd()) {
		isDark = lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	}
	return cs(lipgloss.LightDark(isDark))
}

func fgStyle(bg, fg color.Color) lipgloss.Style {
	s := lipgloss.NewStyle()
	if bg != nil {
		s = s.Background(bg)
	}
	if fg != nil {
		s = s.Foreground(fg)
	}
	return s
}

func makeProgramStyles(bg color.Color, cs *ColorScheme) Program {
	return Program{
		Name:           fgStyle(bg, cs.Program),
		Command:        fgStyle(bg, cs.Command),
		Flag:           fgStyle(bg, cs.Flag),
		Argument:       fgStyle(bg, cs.Argument),
		DimmedArgument: fgStyle(bg, cs.DimmedArgument),
		QuotedString:   fgStyle(bg, cs.QuotedString),
	}
}

func makeStyles(cs ColorScheme) *Styles {
	//nolint:mnd
	return &Styles{
		Text: fgStyle(nil, cs.Base),
		Title: fgStyle(nil, cs.Title).
			Bold(true).
			Transform(strings.ToUpper).
			Padding(1, 0).
			Margin(0, 2),
		FlagDescription: fgStyle(nil, cs.Description).
			Transform(titleFirstWord),
		FlagDefault: fgStyle(nil, cs.FlagDefault),
		Codeblock: Codeblock{
			Base: fgStyle(cs.Codeblock, cs.Base).
				MarginLeft(2).
				Padding(1, 2),
			Text:    fgStyle(cs.Codeblock, nil),
			Comment: fgStyle(cs.Codeblock, cs.Comment),
			Program: makeProgramStyles(cs.Codeblock, &cs),
		},
		Program: makeProgramStyles(nil, &cs),
		Span:    fgStyle(cs.Codeblock, nil),
		ErrorText: lipgloss.NewStyle().
			MarginLeft(2).
			Width(width() - 4).
			Transform(titleFirstWord),
		ErrorHeader: fgStyle(cs.ErrorHeader[1], cs.ErrorHeader[0]).
			Bold(true).
			Padding(0, 1).
			Margin(1).
			MarginLeft(2).
			SetString("ERROR"),
	}
}

func titleFirstWord(s string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}
	words[0] = title(words[0])
	return strings.Join(words, " ")
}

func title(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	midWord, prevMid := false, false
	for _, r := range s {
		mid := isMidRune(r)
		if prevMid && mid {
			midWord = false
		}
		switch {
		case isCasedRune(r):
			if midWord {
				r = unicode.ToLower(r)
			} else {
				r = unicode.ToTitle(r)
				midWord = true
			}
		case isBreakRune(r):
			midWord = false
		}
		b.WriteRune(r)
		prevMid = mid
	}
	return b.String()
}

func isCasedRune(r rune) bool {
	if r < utf8.RuneSelf {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
}

func isMidRune(r rune) bool {
	switch r {
	case '\'', '.', ':', '·', '‘', '’', '․', '﹒', '﹕', '＇', '．', '：':
		return true
	}
	return false
}

func isBreakRune(r rune) bool {
	if r < utf8.RuneSelf {
		return !isCasedRune(r) && !isMidRune(r) && (r < '0' || r > '9') && r != '_'
	}
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
		return true
	}
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && !isMidRune(r)
}
