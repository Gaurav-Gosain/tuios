//go:build mygo0

package phone

import (
	"strings"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestACommandThatDoesNotFitAsksForAReview(t *testing.T) {
	for cmd, want := range map[string]bool{
		"Bash: go test ./internal/auth/... -run Refresh -count=1": false,
		"Bash: echo ok && " + strings.Repeat("a", 130):            true,
		"Bash: one\ntwo\nthree":                                   true,
		"Bash: curl example.com \u2026":                           true,
	} {
		if got := reviewFirst(&dc.AttentionItem{Kind: dc.AttentionApproval, Summary: cmd}); got != want {
			t.Errorf("%q: review first is %v, want %v", cmd, got, want)
		}
	}
}
