package harness

import (
	"strings"
	"testing"
)

func TestInterruptFollowsTheQueuedPrompt(t *testing.T) {
	r := testRegistry(t)
	for _, tc := range []struct{ id, queued, ended string }{
		{"claude-code", "❯ second\n  ⎿  Queued · ctrl+enter to send now", "∷ Interrupted · What should Claude do\n  instead?\n❯ second\n⏺ working"},
		{"opencode", " ┃\n ┃  second\n ┃\n ┃\n ┃\n ┃\n ┃ Local\n ╹▀▀▀▀▀▀▀▀▀▀▀▀", "    Build · Local · 3.8s · interrupted\n ┃\n ┃  second\n ┃\n    working"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			in := r.Lookup(tc.id).Input
			rows := func(s string) []string { return strings.Split(s, "\n") }
			if in.WatchInterrupt(rows(tc.ended+"\n"+tc.queued)) != nil {
				t.Fatal("a previous interrupt names the same prompt")
			}
			watch := in.WatchInterrupt(rows(tc.queued))
			if watch == nil || !watch(rows(tc.ended)) {
				t.Fatal("did not recognize the queued prompt after the interrupt")
			}
			for _, other := range []string{tc.queued, "second", strings.Replace(tc.ended, "second", "other", 1), tc.ended + "\n" + tc.queued} {
				if watch(rows(other)) {
					t.Fatalf("confirmed a stop from %q", other)
				}
			}
		})
	}
}
