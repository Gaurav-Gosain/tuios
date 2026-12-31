package config

import (
	"strings"
	"testing"
)

func TestSidebarEdgeSourceWarnings(t *testing.T) {
	custom := &SidebarCustomConfig{Command: "echo '[]'", Source: "stream", Refresh: "push"}
	sb := SidebarConfig{Position: "left", Left: &SidebarEdgeConfig{Sections: "sessions,custom", Custom: custom}}
	var result ValidationResult
	validateSidebarEdges(sb, &result)
	if len(result.Warnings) != 1 {
		t.Fatalf("stream warnings = %v", result.Warnings)
	}
	w := result.Warnings[0]
	if w.Field != "appearance.sidebar.left" || w.Key != "custom.refresh" || !strings.Contains(w.Message, "ignores") || strings.Contains(w.Message, "runs nothing") {
		t.Errorf("stream warning = %v", w)
	}
	custom.Source = "strem"
	custom.MaxRows = SidebarCustomMaxRows + 1
	custom.Refresh = "once"
	sb.Position, sb.Right, sb.Left = "right", sb.Left, nil
	result = ValidationResult{}
	validateSidebarEdges(sb, &result)
	found := map[string]bool{}
	for _, w := range result.Warnings {
		if w.Field == "appearance.sidebar.right" {
			found[w.Key] = true
		}
	}
	if !found["custom.source"] || !found["custom.max_rows"] {
		t.Errorf("source and row limit warnings = %v", result.Warnings)
	}
}
