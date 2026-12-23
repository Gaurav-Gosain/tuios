package session

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// AgentName returns a pane name for display in at most width terminal cells.
func AgentName(name string, width int) string {
	if width <= 0 {
		return ""
	}
	name = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Quotation_Mark, r) || strings.ContainsRune("\x60❛❜❝❞❟❠", r) {
			return -1
		}
		return r
	}, printableLine(name))
	return ansi.Truncate(strings.TrimSpace(name), width, "…")
}

// QuotedAgentName puts the display name in one pair of quotes.
func QuotedAgentName(name string, width int) string {
	return "“" + AgentName(name, width) + "”"
}
