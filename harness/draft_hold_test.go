package harness

import (
	"strings"
	"testing"
)

func TestDraftHoldRecordedScreens(t *testing.T) {
	r := testRegistry(t)
	found := 0
	for _, fx := range loadScreenFixtures(t) {
		if fx.file != "codex-0.179.0.txt#2" && fx.file != "claude-code-idle.txt" && fx.file != "opencode-idle.txt" && fx.file != "gemini-cli-idle.txt" {
			continue
		}
		found++
		rows := fixtureTail(fx.screen, len(fx.screen))
		if b := r.ReadMailBox(fx.harness, rows, nil, 0); b.Draft || b.Known != (fx.harness != "gemini-cli") {
			t.Errorf("%s: %+v", fx.file, b)
		}
		if fx.harness == "gemini-cli" {
			continue
		}
		for i, line := range rows {
			switch fx.harness {
			case "codex":
				if !strings.HasPrefix(line, "›") {
					continue
				}
				rows[i] = "› h"
			case "claude-code":
				if line != "❯" {
					continue
				}
				rows[i] += " h"
			case "opencode":
				if !strings.Contains(line, "Ask anything") {
					continue
				}
				rows[i] = strings.Split(line, "Ask anything")[0] + "h"
			}
			break
		}
		if b := r.ReadMailBox(fx.harness, rows, nil, 0); !b.Known || !b.Draft {
			t.Errorf("%s with h: %+v", fx.file, b)
		}
	}
	if found != 4 {
		t.Fatal(found)
	}
}
