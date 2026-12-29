package fang

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

func TestExampleWordsKeepSpacing(t *testing.T) {
	const example = "  # A short note\natlas tab 'left\tright'\natlas label 'ice  blue' \\\n      --tag mid\n    atlas end"
	c := &cobra.Command{Use: "atlas", Example: example}
	lines := styleExamples(c, makeStyles(DefaultColorScheme(lipgloss.LightDark(true))))
	if got := ansi.Strip(strings.Join(lines, "\n")); got != example {
		t.Errorf("got %q, want %q", got, example)
	}
}
