package fang

import (
	"bytes"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

func TestExampleLinesKeepContinuations(t *testing.T) {
	long := "atlas mark " + strings.Repeat("x", 148) + " END"
	example := long + "\natlas pair \\\n  --label blue\n" + long
	for _, profile := range []colorprofile.Profile{colorprofile.NoTTY, colorprofile.TrueColor} {
		c := &cobra.Command{Use: "atlas", Example: example}
		c.Flags().Bool("sample", false, "Marker")
		var b bytes.Buffer
		w := &colorprofile.Writer{Forward: &b, Profile: profile}
		helpFn(c, w, makeStyles(DefaultColorScheme(lipgloss.LightDark(true))))
		out := ansi.Strip(b.String())
		if strings.Count(out, long) != 2 || !strings.Contains(out, "atlas pair \\\n") || !strings.Contains(out, "FLAGS") {
			t.Errorf("profile %v changed the example or lost the next heading: %q", profile, out)
		}
	}
}

func TestExampleQuotedLineBreak(t *testing.T) {
	const sample = "atlas note 'part one\n      part two'\natlas label 'left\tright'"
	for _, profile := range []colorprofile.Profile{colorprofile.NoTTY, colorprofile.TrueColor} {
		var b bytes.Buffer
		c := &cobra.Command{Use: "atlas", Example: sample}
		w := &colorprofile.Writer{Forward: &b, Profile: profile}
		helpFn(c, w, makeStyles(DefaultColorScheme(lipgloss.LightDark(true))))
		if !strings.Contains(ansi.Strip(b.String()), sample) {
			t.Errorf("profile %v changed the quoted text: %q", profile, ansi.Strip(b.String()))
		}
	}
}

func TestExampleTabAtRightEdge(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		style := exampleStyle(makeStyles(DefaultColorScheme(lipgloss.LightDark(true))), terminal)
		want := "q\tz"
		if terminal {
			want = "q    z"
		}
		if got := ansi.Strip(style.Render("q\tz")); got != want {
			t.Errorf("terminal %t gave %q, want %q", terminal, got, want)
		}
	}
}
