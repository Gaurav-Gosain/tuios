package harness

import (
	"strings"
	"testing"
)

// The herdr-derived manifests, pinned the way the claude-code rules are: against
// screens written as the agent renders them, not against the substrings the
// rules happen to key on. The fixtures come from herdr's own manifests and the
// pane reads quoted in its comments (grok's are verbatim), which is the best
// evidence available for agents not installed here; the ones verified against a
// live pane are marked in their manifest.
func TestHerdrManifestsSpotTheirBlockers(t *testing.T) {
	r := testRegistry(t)
	for _, tc := range []struct {
		harness string
		name    string
		tail    []string
	}{
		{"amp", "tool approval", []string{
			"  Bash: go test ./...",
			"  Waiting for approval",
			"  [a] Allow all for this session   [d] Deny with feedback",
		}},
		{"amp", "login prompt", []string{
			"arch-btw% amp",
			"No API key found. Starting login flow...",
			"Would you like to log in to Amp? [(y)es, (n)o]:",
		}},
		{"antigravity", "permission prompt", []string{
			"Requesting permission for: run_command",
			"Do you want to proceed?",
			"  [y] yes   [n] no",
		}},
		{"cline", "act-mode command", []string{
			"[ACT MODE]",
			"Execute command?",
			"  > Yes",
			"    No",
		}},
		{"devin", "directory trust", []string{
			"Do you trust the authors of this directory?",
			"Devin may read files in this directory, even with untrusted content.",
			"  1. Yes, trust this directory",
			"  2. No",
		}},
		{"devin", "tool approval footer", []string{
			"  Approve once   Select   Confirm   Esc cancel",
		}},
		{"copilot", "folder trust dialog", []string{
			"│ Do you trust the files in this folder?                                     │",
			"│                                                                            │",
			"│ ❯ 1. Yes                                                                   │",
			"│   2. Yes, and remember this folder for future sessions                     │",
			"│   3. No (Esc)                                                              │",
			"│                                                                            │",
			"│ ↑/↓ to navigate · enter to select · esc to cancel                          │",
			"╰────────────────────────────────────────────────────────────────────────────╯",
		}},
		{"grok", "option dialog", []string{
			"┃  1 (●) Yes, proceed",
			"┃  2 (○) No, reject",
		}},
		{"grok", "permission footer hints", []string{
			"1/3:select │ Ctrl+o:yolo │ Ctrl+c:cancel",
		}},
		{"grok", "question dialog hints", []string{
			"Esc:unselect │ Tab:scrollback │ Shift+x:dismiss",
		}},
		{"hermes", "dangerous command", []string{
			"This command is dangerous:  rm -rf build/",
			"▸ 1. Allow once",
			"  2. Deny",
			"↑/↓ to select · Enter confirm",
		}},
		{"kilo", "permission banner", []string{
			"△ Permission required",
			"  bash: npm install",
		}},
		{"kimi", "approval panel", []string{
			"Run this command?  go build ./...",
			"  Approve  Reject  Revise",
			"  1/2/3 choose · ↵ confirm",
		}},
		{"kiro", "tool approval", []string{
			"Tool fs_write requires approval",
			"  y. Yes, single permission",
			"  t. Trust, always allow",
		}},
		{"maki", "permission prompt", []string{
			"Permission required: write src/main.rs",
			"  y allow · n deny",
		}},
		{"qoder", "user confirmation", []string{
			"Waiting for user confirmation",
			"  Allow   Reject",
		}},
		{"qwen", "folder trust", []string{
			"Do you trust this folder?",
			"  1. Trust folder (enter)",
			"  2. Don't trust (esc)",
		}},
		{"qwen", "tool confirmation", []string{
			"Shell Command Execution",
			"  go vet ./...",
			"Allow execution of: 'go'?",
			"● 1. Yes, allow once",
			"  2. Yes, allow always",
		}},
	} {
		t.Run(tc.harness+" "+tc.name, func(t *testing.T) {
			state, _, ok := r.Classify(tc.harness, tc.tail)
			if !ok {
				t.Fatalf("no rule matched a blocking prompt:\n%s", strings.Join(tc.tail, "\n"))
			}
			if state != "needs_input" {
				t.Errorf("classified as %q, want needs_input", state)
			}
		})
	}
}

// The working and idle chrome herdr has rules for now ships for these harnesses
// too, so a busy pane reads as working and a resting one as idle where herdr
// ships an idle rule, never as a blocker. A screen no rule knows stays silent.
// Every rule also has a fixture under testdata/screens/rules.
func TestHerdrManifestsReadWorkAndRest(t *testing.T) {
	r := testRegistry(t)
	for _, tc := range []struct {
		harness string
		name    string
		tail    []string
		want    string
	}{
		{"devin", "working footer", []string{
			"Running tools   Esc to interrupt",
		}, "working"},
		{"grok", "working status line", []string{
			"⠧ Waiting on subagent… 2.8s   13s ⇣29.7k [stop]",
		}, "working"},
		{"grok", "idle footer", []string{
			"Ctrl+.:shortcuts",
		}, "idle"},
		{"qwen", "working cancel hint", []string{
			"⠹ Reading files (12s · esc to cancel)",
		}, "working"},
		{"kimi", "moon spinner", []string{
			"🌕",
		}, "working"},
		{"cline", "resting prompt without the composer's hints", []string{
			"cline is ready",
			"> ",
		}, "none"},
		{"amp", "streaming footer", []string{
			"╰ ⠧ streaming ─ esc to cancel",
		}, "working"},
	} {
		t.Run(tc.harness+" "+tc.name, func(t *testing.T) {
			got := "none"
			if state, _, ok := r.Classify(tc.harness, tc.tail); ok {
				got = state
			}
			if got != tc.want {
				t.Errorf("classified %s as %s, want %s", tc.name, got, tc.want)
			}
		})
	}
}

// Every herdr-derived manifest resolves the process shapes its agent really
// runs as, including the node shims whose comm never says the agent's name.
func TestHerdrManifestsIdentifyTheirProcesses(t *testing.T) {
	r := testRegistry(t)
	for _, c := range []struct {
		name string
		p    ProcInfo
		want string
	}{
		{"amp native install", ProcInfo{Comm: "amp", Argv: []string{"amp"}, Exe: "/home/u/.amp/bin/amp"}, "amp"},
		{"amp moved elsewhere is not claimed", ProcInfo{Comm: "amp", Argv: []string{"amp"}, Exe: "/usr/local/bin/amp"}, ""},
		{"antigravity", ProcInfo{Comm: "agy", Argv: []string{"agy"}, Exe: "/home/u/.local/bin/agy"}, "antigravity"},
		{"antigravity renamed by its own update", ProcInfo{Comm: "agy", Argv: []string{"agy"}, Exe: "/home/u/.local/bin/agy.1798010452841788914.old"}, "antigravity"},
		{"antigravity renamed and then deleted", ProcInfo{Comm: "agy", Argv: []string{"/home/u/.local/bin/agy"}, Exe: "/home/u/.local/bin/agy.1798010452841788914.old (deleted)"}, "antigravity"},
		{"antigravity deleted", ProcInfo{Comm: "agy", Argv: []string{"agy"}, Exe: "/home/u/.local/bin/agy (deleted)"}, "antigravity"},
		{"antigravity renamed on Windows", ProcInfo{Comm: "agy.exe", Argv: []string{"agy.exe"}, Exe: `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy.exe.old`}, "antigravity"},
		{"maki renamed", ProcInfo{Comm: "maki", Argv: []string{"maki"}, Exe: "/home/u/.cargo/bin/maki.old"}, "maki"},
		{"omp renamed", ProcInfo{Comm: "omp", Argv: []string{"omp"}, Exe: "/home/u/.local/bin/omp.bak"}, "omp"},
		{"a renamed agy in another folder is not claimed", ProcInfo{Comm: "agy", Argv: []string{"agy"}, Exe: "/tmp/agy.1798010452841788914.old"}, ""},
		{"a program with another ending is not a rename", ProcInfo{Comm: "agy", Argv: []string{"agy"}, Exe: "/home/u/.local/bin/agy.sh.old"}, ""},
		{"a renamed file that another program runs", ProcInfo{Comm: "agy", Argv: []string{"other"}, Exe: "/home/u/.local/bin/agy.old"}, ""},
		{"a renamed file that says only argv0", ProcInfo{Comm: "bash", Argv: []string{"agy"}, Exe: "/home/u/.local/bin/agy.old"}, ""},
		{"pi the calculator, renamed", ProcInfo{Comm: "pi", Argv: []string{"pi"}, Exe: "/usr/local/bin/pi.old"}, ""},
		{"antigravity from winget on Windows", ProcInfo{Comm: "agy.exe", Argv: []string{`C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy.exe`}, Exe: `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\agy.exe`}, "antigravity"},
		{"an agy.exe outside winget is not claimed", ProcInfo{Comm: "agy.exe", Argv: []string{"agy.exe"}, Exe: `C:\tools\agy.exe`}, ""},
		{"cline native child", ProcInfo{Comm: "cline", Argv: []string{"cline"}, Exe: ""}, "cline"},
		{"cline npm shim", ProcInfo{Comm: "node", Argv: []string{"node", "/n/node_modules/cline/bin/cline"}, Exe: "/usr/bin/node"}, "cline"},
		{"devin", ProcInfo{Comm: "devin", Argv: []string{"devin"}, Exe: "/home/u/.local/bin/devin"}, "devin"},
		{"copilot node loader", ProcInfo{Comm: "node", Argv: []string{"node", "/n/node_modules/@github/copilot/npm-loader.js"}, Exe: "/usr/bin/node"}, "copilot"},
		{"copilot native child", ProcInfo{Comm: "copilot", Argv: []string{"copilot"}, Exe: ""}, "copilot"},
		{"grok native install", ProcInfo{Comm: "grok", Argv: []string{"grok"}, Exe: "/home/u/.grok/bin/grok"}, "grok"},
		{"grok elsewhere is not claimed", ProcInfo{Comm: "grok", Argv: []string{"grok"}, Exe: "/usr/bin/grok"}, ""},
		{"hermes python launcher", ProcInfo{Comm: "hermes", Argv: []string{"python3", "/home/u/.hermes/hermes-agent/main.py"}, Exe: "/usr/bin/python3.12"}, "hermes"},
		{"kilo npm shim", ProcInfo{Comm: "node", Argv: []string{"node", "/n/node_modules/@kilocode/cli/bin/kilo"}, Exe: "/usr/bin/node"}, "kilo"},
		{"kilo native child", ProcInfo{Comm: "kilo", Argv: []string{"kilo"}, Exe: "/n/node_modules/@kilocode/cli-linux-x64/bin/kilo"}, "kilo"},
		{"kilo the text editor is not claimed", ProcInfo{Comm: "kilo", Argv: []string{"kilo", "notes.txt"}, Exe: "/usr/local/bin/kilo"}, ""},
		{"kimi native install", ProcInfo{Comm: "kimi", Argv: []string{"kimi"}, Exe: "/home/u/.kimi-code/bin/kimi"}, "kimi"},
		{"kimi python cli", ProcInfo{Comm: "kimi", Argv: []string{"kimi"}, Exe: "/home/u/.local/share/uv/tools/kimi-cli/bin/python3.13"}, "kimi"},
		{"kiro", ProcInfo{Comm: "kiro-cli", Argv: []string{"kiro-cli"}, Exe: "/home/u/.local/bin/kiro-cli"}, "kiro"},
		{"letta npm launcher", ProcInfo{Comm: "letta", Argv: []string{"node", "/n/node_modules/@letta-ai/letta-code/letta.js"}, Exe: "/usr/bin/node"}, "letta"},
		{"letta bun launcher", ProcInfo{Comm: "letta", Argv: []string{"letta"}, Exe: "/home/u/.bun/bin/bun"}, "letta"},
		{"a static binary named letta is not claimed", ProcInfo{Comm: "letta", Argv: []string{"letta"}, Exe: "/usr/local/bin/letta"}, ""},
		{"maki", ProcInfo{Comm: "maki", Argv: []string{"maki"}, Exe: "/home/u/.cargo/bin/maki"}, "maki"},
		{"qoder", ProcInfo{Comm: "node", Argv: []string{"node", "/n/node_modules/@qoder-ai/qodercli/bundle/qodercli.js"}, Exe: "/usr/bin/node"}, "qoder"},
		{"qwen from npm", ProcInfo{Comm: "node", Argv: []string{"node", "/n/node_modules/@qwen-code/qwen-code/cli-entry.js"}, Exe: "/usr/bin/node"}, "qwen"},
		{"a static binary named qwen is not claimed", ProcInfo{Comm: "qwen", Argv: []string{"qwen"}, Exe: "/usr/local/bin/qwen"}, ""},
		{"vibe 3.x rust binary", ProcInfo{Comm: "vibe-rs", Argv: []string{"/home/u/.local/share/uv/tools/mistral-vibe/lib/python3.15/site-packages/vibe/_bin/vibe-rs"}, Exe: "/home/u/.local/share/uv/tools/mistral-vibe/lib/python3.15/site-packages/vibe/_bin/vibe-rs"}, "vibe"},
		{"vibe python cli", ProcInfo{Comm: "vibe", Argv: []string{"/home/u/.local/share/uv/tools/mistral-vibe/bin/python", "/home/u/.local/bin/vibe"}, Exe: "/home/u/.local/share/uv/tools/mistral-vibe/bin/python3.15"}, "vibe"},
		{"vibe homebrew rust binary", ProcInfo{Comm: "vibe-rs", Argv: []string{"/home/linuxbrew/.linuxbrew/Cellar/mistral-vibe/3.1.2/libexec/lib/python3.15/site-packages/vibe/_bin/vibe-rs"}, Exe: "/home/linuxbrew/.linuxbrew/Cellar/mistral-vibe/3.1.2/libexec/lib/python3.15/site-packages/vibe/_bin/vibe-rs"}, "vibe"},
		{"vibe homebrew launcher", ProcInfo{Comm: "vibe", Argv: []string{"/home/linuxbrew/.linuxbrew/Cellar/mistral-vibe/3.1.2/libexec/bin/python", "/home/linuxbrew/.linuxbrew/bin/vibe"}, Exe: "/home/linuxbrew/.linuxbrew/Cellar/mistral-vibe/3.1.2/libexec/bin/python"}, "vibe"},
		{"a static binary named vibe is not claimed", ProcInfo{Comm: "vibe", Argv: []string{"vibe"}, Exe: "/usr/local/bin/vibe"}, ""},
		{"a python script under a folder named vibe is not claimed", ProcInfo{Comm: "python3", Argv: []string{"python3", "/home/u/code/vibe/app.py"}, Exe: "/usr/bin/python3"}, ""},
		{"a script named vibe outside mistral-vibe is not claimed", ProcInfo{Comm: "vibe", Argv: []string{"/usr/bin/python3", "/home/u/code/vibe/vibe"}, Exe: "/usr/bin/python3"}, ""},
		{"rovo cli on macOS", ProcInfo{Comm: "atlassian_cli_ro", Argv: []string{"/Users/u/.local/share/rovo/generations/rovo-202612.18.1-4229ea141563/atlassian_cli_rovodev", "run"}, Exe: "/Users/u/.local/share/rovo/generations/rovo-202612.18.1-4229ea141563/atlassian_cli_rovodev"}, "rovo"},
		{"rovo cli on linux", ProcInfo{Comm: "atlassian_cli_r", Argv: []string{"/home/u/.local/share/rovo/generations/rovo-202612.18.1-4229ea141563/atlassian_cli_rovodev", "run"}, Exe: "/home/u/.local/share/rovo/generations/rovo-202612.18.1-4229ea141563/atlassian_cli_rovodev"}, "rovo"},
		{"rovo cli in an older install", ProcInfo{Comm: "atlassian_cli_r", Argv: []string{"/home/u/.local/share/rovo/current/atlassian_cli_rovodev", "run"}, Exe: "/home/u/.local/share/rovo/current/atlassian_cli_rovodev"}, "rovo"},
		{"the rovo binary outside the rovo install is not claimed", ProcInfo{Comm: "atlassian_cli_r", Argv: []string{"/opt/acli/plugins/rovodev/atlassian_cli_rovodev", "run"}, Exe: "/opt/acli/plugins/rovodev/atlassian_cli_rovodev"}, ""},
	} {
		got, _, ok := r.IdentifyDetail(c.p)
		if c.want == "" {
			if ok {
				t.Errorf("%s: identified as %q, want no harness", c.name, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("%s: identified as %q (ok=%v), want %q", c.name, got, ok, c.want)
		}
	}
}

// TestACredentialPromptIsALogin: a pane that asks for a credential cannot move
// until a person acts, and the answer is typed in the pane. So the rule says auth,
// which reaches the person from a quiet pane and is not answered from the Inbox.
func TestACredentialPromptIsALogin(t *testing.T) {
	r := testRegistry(t)
	for _, tc := range []struct {
		harness string
		tail    []string
	}{
		{"hermes", []string{"sudo password for gaurav:"}},
		{"amp", []string{"Would you like to log in to Amp? [(y)es, (n)o]:"}},
	} {
		state, rule, ok := r.Classify(tc.harness, tc.tail)
		if !ok || state != "needs_input" {
			t.Errorf("%s: %q read as %q", tc.harness, tc.tail, state)
			continue
		}
		if kind := r.RuleKind(tc.harness, rule); kind != PromptKindAuth {
			t.Errorf("%s: the credential prompt has kind %q, want auth", tc.harness, kind)
		}
	}
}
