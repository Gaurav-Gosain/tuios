package harness

import "testing"

func TestMatchExeGlob(t *testing.T) {
	tests := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"*/claude", "/usr/bin/claude", true},
		{"*/claude", "/home/u/.local/bin/claude", true},
		{"*/share/claude/versions/*", "/home/u/.local/share/claude/versions/2.1.235", true},
		{"*/codex", "/usr/bin/codex", true},
		{"*/codex", "/home/u/.local/share/npm/bin/codex", true},
		{"*/cursor-agent", "/usr/local/bin/cursor-agent", true},
		{"*/.cursor/*/agent", "/home/u/.cursor/1.2.3/agent", true},
		{"**/.cursor/**/agent", "/home/u/.cursor/versions/1.2.3/agent", true},

		{"*/claude", "/usr/bin/claude-helper", false},
		{"*/claude", "/usr/bin/notclaude", false},
		{"*/share/claude/versions/*", "/home/u/share/claude/2.1.235", false},

		{"**/claude", "/a/b/c/d/claude", true},
		{"/usr/**/claude", "/usr/local/lib/claude", true},
		{"/usr/**/claude", "/opt/local/lib/claude", false},
		{"/usr/bin/claude", "/usr/bin/claude", true},
		{"/usr/bin/claude", "/home/u/bin/claude", false},

		{"claude", "/usr/bin/claude", true},
		{"claude", "/usr/bin/claude/inner", false},

		{"**/winget/links/agy.exe", `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy.exe`, true},
		{"**/bin/agy", `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy.exe`, false},
		{"**/bin/agy", "/home/u/.local/bin/agy.exe", false},
		{"**/winget/links/agy.exe", `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy`, false},
	}
	for _, tt := range tests {
		if got := matchExeGlob(tt.pattern, tt.path); got != tt.want {
			t.Errorf("matchExeGlob(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

// TestBaseName checks the name a comm value or an argv token is matched by,
// including the ".exe" a native Windows binary carries in every name a Windows
// pane reports.
func TestBaseName(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"claude", "claude"},
		{"/usr/local/bin/claude", "claude"},
		{"-bash", "bash"},
		{"claude\x00", "claude"},
		{"/n/node_modules/@openai/codex/bin/codex.js", "codex"},
		{"agy.exe", "agy"},
		{"AGY.EXE", "agy"},
		{`C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy.exe`, "agy"},
		{`C:\Program Files\nodejs\node.exe`, "node"},
		{`C:\Users\u\AppData\Roaming\npm\node_modules\@openai\codex\bin\codex.js`, "codex"},
		{"agy.exe.bak", "agy.exe.bak"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := BaseName(tt.in); got != tt.want {
			t.Errorf("BaseName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestIdentify checks the shapes a harness launches in resolve to the right
// id, and that unrelated programs resolve to none.
//
// It pins the rule this registry exists to get right: argv is read only for
// an interpreter, and only the token it was asked to run. The first class
// harnesses are held to process identities measured on a real machine rather
// than to shapes invented to suit the matcher, and each such case says how it
// was obtained.
func TestIdentify(t *testing.T) {
	r, errs := Load()
	if len(errs) > 0 {
		t.Fatalf("bundled manifests failed to load: %v", errs)
	}
	tests := []struct {
		name string
		proc ProcInfo
		want string
	}{
		{"native claude", ProcInfo{Comm: "claude", Argv: []string{"claude"}}, "claude-code"},
		{"claude renamed over a versioned binary", ProcInfo{Comm: "2.1.222", Argv: []string{"claude", "--resume"},
			Exe: "/home/u/.local/share/claude/versions/2.1.222"}, "claude-code"},
		{"claude from npm", ProcInfo{Comm: "node",
			Argv: []string{"node", "/n/node_modules/@anthropic-ai/claude-code/cli.js"}}, "claude-code"},
		{"claude by install path alone", ProcInfo{Comm: "node", Exe: "/usr/bin/claude",
			Argv: []string{"node"}}, "claude-code"},
		{"claude", ProcInfo{Comm: "claude", Argv: []string{"claude", "--dangerously-skip-permissions", "-c"},
			Exe: "/home/u/.local/share/claude/versions/2.1.235"}, "claude-code"},
		{"codex native", ProcInfo{Comm: "codex", Argv: []string{"codex"}}, "codex"},
		{"codex native with its path", ProcInfo{Comm: "codex", Argv: []string{"codex"}, Exe: "/usr/local/bin/codex"}, "codex"},
		{"codex from the npm shim", ProcInfo{Comm: "node",
			Argv: []string{"node", "/n/node_modules/@openai/codex/bin/codex.js"}}, "codex"},
		{"codex from npm under node", ProcInfo{Comm: "node", Exe: "/usr/bin/node",
			Argv: []string{"node", "/u/n_m/@openai/codex/bin/codex.js"}}, "codex"},
		{"gemini", ProcInfo{Comm: "gemini", Argv: []string{"gemini"}}, "gemini-cli"},
		{"gemini under node", ProcInfo{Comm: "MainThread",
			Argv: []string{"/home/u/node/bin/node", "/home/u/.bun/bin/gemini"},
			Exe:  "/home/u/node/bin/node"}, "gemini-cli"},
		{"opencode", ProcInfo{Comm: "opencode", Argv: []string{"opencode"}, Exe: "/usr/bin/opencode"}, "opencode"},
		{"crush", ProcInfo{Comm: "crush", Argv: []string{"crush"}, Exe: "/usr/bin/crush"}, "crush"},
		{"droid via platform package", ProcInfo{Comm: "droid", Argv: []string{"droid"}}, "droid"},
		{"pi", ProcInfo{Comm: "pi", Argv: []string{"pi"},
			Exe: "/home/u/.vite-plus/js_runtime/node/24.19.0/bin/node"}, "pi"},
		{"a static binary called pi", ProcInfo{Comm: "pi", Argv: []string{"pi"},
			Exe: "/usr/local/bin/pi"}, ""},
		{"pi with no readable executable", ProcInfo{Comm: "pi", Argv: []string{"pi"}}, ""},
		{"omp native", ProcInfo{Comm: "omp", Argv: []string{"omp"},
			Exe: "/home/u/.local/bin/omp"}, "omp"},
		{"omp launched from a Node shim", ProcInfo{Comm: "omp", Argv: []string{"omp"},
			Exe: "/home/u/node/bin/node"}, "omp"},
		{"omp npm script", ProcInfo{Comm: "node", Argv: []string{"node", "/n/node_modules/@oh-my-pi/pi-coding-agent/dist/cli.js"},
			Exe: "/usr/bin/node"}, "omp"},
		{"omp without an executable", ProcInfo{Comm: "omp", Argv: []string{"omp"}}, ""},
		{"omp script mentioned as an argument", ProcInfo{Comm: "node", Argv: []string{"node", "/usr/bin/node", "/n/node_modules/@oh-my-pi/pi-coding-agent/dist/cli.js"},
			Exe: "/usr/bin/node"}, ""},

		{"editor in an opencode checkout", ProcInfo{Comm: "tail", Exe: "/usr/bin/tail",
			Argv: []string{"tail", "-f", "/home/u/dev/opencode/main.go"}}, ""},
		{"grep over a vendored claude-code", ProcInfo{Comm: "grep", Exe: "/usr/bin/grep",
			Argv: []string{"grep", "-r", "x", "/u/n_m/@anthropic-ai/claude-code/"}}, ""},
		{"build in an aider tree", ProcInfo{Comm: "go", Exe: "/usr/bin/go",
			Argv: []string{"go", "build", "./aider/..."}}, ""},
		{"plain shell", ProcInfo{Comm: "bash", Argv: []string{"-bash"}, Exe: "/usr/bin/bash"}, ""},
		{"unrelated tool", ProcInfo{Comm: "htop", Argv: []string{"htop"}, Exe: "/usr/bin/htop"}, ""},
		{"nothing at all", ProcInfo{}, ""},
	}
	for _, tt := range tests {
		got, _, ok := r.IdentifyDetail(tt.proc)
		if tt.want == "" && ok {
			t.Errorf("%s: identified as %q, want no match", tt.name, got)
		}
		if tt.want != "" && (!ok || got != tt.want) {
			t.Errorf("%s: identified as %q (%v), want %q", tt.name, got, ok, tt.want)
		}
	}
}

// TestWrapsSandbox: an agent started under a sandbox wrapper runs as its
// child, so the wrapper is read through like any other launcher.
func TestWrapsSandbox(t *testing.T) {
	for _, p := range []ProcInfo{
		{Comm: "nono", Argv: []string{"nono", "run", "--", "claude"}},
		{Comm: "sandbox-exec", Exe: "/usr/bin/sandbox-exec"},
		{Comm: "bwrap", Exe: "/usr/bin/bwrap"},
		{Comm: "firejail", Exe: "/usr/bin/firejail"},
	} {
		if !p.Wraps() {
			t.Errorf("%s: Wraps() = false, want true", p.Comm)
		}
	}
	if (ProcInfo{Comm: "vim", Exe: "/usr/bin/vim"}).Wraps() {
		t.Error("vim: Wraps() = true, want false")
	}
}
