package fang

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

func TestUsageErrorsPointAtHelp(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		text string
		hint bool
	}{
		{"unknown flag", []string{"sail", "--mast"}, "unknown flag: --mast", true},
		{"unknown shorthand flag", []string{"sail", "-z"}, "unknown shorthand flag: 'z' in -z", true},
		{"flag without its value", []string{"sail", "--knots"}, "flag needs an argument: --knots", true},
		{"shorthand without its value", []string{"sail", "-k"}, "flag needs an argument: 'k' in -k", true},
		{"value of the wrong type", []string{"sail", "--knots", "fast"}, "invalid argument \"fast\"", true},
		{"unknown command", []string{"row"}, "unknown command \"row\"", true},
		{"error of the command", []string{"sail", "no wind"}, "no wind", false},
		{"error of the command that reads like a flag error", []string{"sail", "invalid argument"}, "invalid argument", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &cobra.Command{Use: "boat"}
			sail := &cobra.Command{Use: "sail", RunE: func(_ *cobra.Command, args []string) error {
				return errors.New(strings.Join(args, " "))
			}}
			sail.Flags().IntP("knots", "k", 0, "")
			root.AddCommand(sail)
			root.SetArgs(tc.args)
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)

			err := Execute(t.Context(), root)
			if err == nil || !strings.HasPrefix(err.Error(), tc.text) {
				t.Fatalf("error is %v, want it to start with %q", err, tc.text)
			}
			got := ansi.Strip(out.String())
			if !strings.Contains(strings.ToLower(got), strings.ToLower(tc.text[:7])) {
				t.Fatalf("the error is not shown:\n%s", got)
			}
			if hint := strings.Contains(got, "--help"); hint != tc.hint {
				t.Errorf("--help hint shown: %v, want %v:\n%s", hint, tc.hint, got)
			}
		})
	}
}
