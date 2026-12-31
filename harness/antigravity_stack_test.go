package harness

import (
	"strings"
	"testing"
)

func TestAntigravityStackedFooter(t *testing.T) {
	r := testRegistry(t)
	for _, fx := range loadScreenFixtures(t) {
		if !strings.HasPrefix(fx.file, "antigravity-") || strings.HasPrefix(fx.file, "antigravity-stacked.") {
			continue
		}
		t.Run(fx.file, func(t *testing.T) {
			tail := fixtureTail(fx.screen, r.ScreenLines(fx.harness))
			want, rule, matched := r.Classify(fx.harness, tail)
			stack := append(tail, "Context 12%")
			if got, n, ok := r.Classify(fx.harness, stack); got != want || n != rule || ok != matched {
				t.Errorf("with status line got %s (%d), want %s (%d)", got, n, want, rule)
			}
			if got := r.WaitsOn(fx.harness, stack); got != fx.waits {
				t.Errorf("With a status line the agent waits on %q. Expected %q", got, fx.waits)
			}
			if fx.box != "" {
				if draft, ok := r.BoxDraft(fx.harness, stack, nil); !ok || draft != (fx.box == "draft") {
					t.Errorf("with status line got draft=%t known=%t, want %s", draft, ok, fx.box)
				}
			}
		})
	}
}
