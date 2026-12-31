package fang

import (
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"testing"
)

func TestUsageThroughCobra(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		kind any
	}{
		{"--missing", (*pflag.NotExistError)(nil)},
		{"-x", (*pflag.NotExistError)(nil)},
		{"--count", (*pflag.ValueRequiredError)(nil)},
		{"--count=x", (*pflag.InvalidValueError)(nil)},
		{"missing", nil},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			c := &cobra.Command{Use: "demo", SilenceUsage: true, SilenceErrors: true}
			c.Flags().Int("count", 0, "Number of items")
			c.AddCommand(&cobra.Command{Use: "run", Run: func(*cobra.Command, []string) {}})
			c.SetArgs([]string{tc.arg})
			err := c.Execute()
			if err == nil || !isUsageError(err) {
				t.Fatalf("missing hint for %v", err)
			}
			if tc.kind != nil {
				if fmt.Sprintf("%T", err) != fmt.Sprintf("%T", tc.kind) {
					t.Fatalf("got %T want %T", err, tc.kind)
				}
				if !isUsageError(fmt.Errorf("wrapped: %w", err)) {
					t.Fatal("wrapped flag error lost the hint")
				}
				if isUsageError(errors.New(err.Error())) {
					t.Fatal("unrelated text got a hint")
				}
			}
		})
	}
}
