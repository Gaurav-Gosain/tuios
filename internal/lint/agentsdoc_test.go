package lint

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const agentsCoreLimit = 1024

var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// TestAgentsCoreStaysShort holds AGENTS.md under its size limit and checks that
// every relative link in it resolves.
func TestAgentsCoreStaysShort(t *testing.T) {
	root := repoRoot(t)
	core, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(core); n > agentsCoreLimit {
		t.Errorf("AGENTS.md is %d bytes, over the %d byte limit: put the rule in a check or a test instead", n, agentsCoreLimit)
	}
	for _, target := range relativeLinks(string(core)) {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(target))); err != nil {
			t.Errorf("AGENTS.md links to %s, which does not resolve", target)
		}
	}
}

func relativeLinks(text string) []string {
	var out []string
	inFence := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range mdLink.FindAllStringSubmatch(line, -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if i := strings.IndexByte(target, '#'); i >= 0 {
				target = target[:i]
			}
			out = append(out, target)
		}
	}
	return out
}
