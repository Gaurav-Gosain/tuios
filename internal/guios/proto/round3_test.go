package proto

import "testing"

func TestAgentDisplayName(t *testing.T) {
	cases := []struct {
		name, harness, cwd, want string
	}{
		{"gaurav@arch-btw:/var/tmp/g2/look2/work", "codex", "/var/tmp/g2/look2/work", "Codex in work"},
		{"gaurav@arch-btw:/var/tmp/g2/look2/work", "", "", "Agent in work"},
		{"bash", "claude-code", "/src/rillmap", "Claude Code in rillmap"},
		{"Terminal 12345678", "gemini-cli", "/src/api", "Gemini in api"},
		{"", "opencode", "", "OpenCode"},
		{"Tile cache", "claude-code", "/src/rillmap", "Tile cache"},
	}
	for _, tc := range cases {
		if got := AgentDisplayName(tc.name, tc.harness, tc.cwd); got != tc.want {
			t.Errorf("AgentDisplayName(%q, %q, %q) = %q, want %q", tc.name, tc.harness, tc.cwd, got, tc.want)
		}
	}
}

func TestPaneNamePrefersProgramThenLastCommandThenFolder(t *testing.T) {
	cases := []struct {
		desc string
		pane Pane
		want string
	}{
		{
			desc: "running program wins",
			pane: Pane{Process: "vim", Shell: "bash", LastCommand: "go test", Dir: "/tmp/work"},
			want: "vim",
		},
		{
			desc: "last command beats folder and shell",
			pane: Pane{Shell: "bash", LastCommand: "clear; go test -v ./cmd/guios2/theme", Dir: "/tmp/work"},
			want: "go test",
		},
		{
			desc: "folder beats bare shell when idle",
			pane: Pane{Shell: "bash", Dir: "/var/tmp/g2/work"},
			want: "work",
		},
		{
			desc: "unnamed agent shows kind and folder",
			pane: Pane{Title: "gaurav@arch-btw:/var/tmp/g2/work", Agent: "codex", Dir: "/var/tmp/g2/work", Shell: "bash"},
			want: "Codex in work",
		},
		{
			desc: "explicitly named pane keeps name",
			pane: Pane{Title: "cache-worker", Named: true, Agent: "codex", Dir: "/var/tmp/g2/work"},
			want: "cache-worker",
		},
	}
	for _, tc := range cases {
		if got := tc.pane.PaneName(); got != tc.want {
			t.Errorf("%s: PaneName() = %q, want %q", tc.desc, got, tc.want)
		}
	}
}
