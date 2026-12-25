package harness

import (
	"slices"
	"strings"
	"testing"
)

// TestLaunchOptionsAreWholeOrNamed: a resume passes each option of the first
// start as it was written. A list is whole, a prompt and the flags of one run
// stay behind, and an option the manifest does not know is named.
func TestLaunchOptionsAreWholeOrNamed(t *testing.T) {
	m, err := parseManifest("x", []byte(`schema_version = 1
id = "claude-code"
[detect]
comm = ["xagent"]
[launch]
model_flag = "--model"
[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["--verbose"]
keep_options = ["--settings"]
keep_lists = ["--deny"]
leave = ["--print"]
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name             string
		argv, kept, left []string
	}{
		{"a value with a space", []string{"--settings", "{\"a\": 1}", "do it"}, nil, []string{"--settings"}},
		{"written with =", []string{"--settings=a b.json"}, []string{"--settings=a b.json"}, nil},
		{"a flag of the launch block", []string{"--model", "opus"}, []string{"--model", "opus"}, nil},
		{"a whole list", []string{"--deny", "Agent", "Task", "--verbose"}, []string{"--verbose"}, []string{"--deny"}},
		{"one run", []string{"--print", "--resume", "old", "--verbose"}, []string{"--verbose"}, nil},
		{"unknown", []string{"--sandbox-off", "yes", "do it"}, nil, []string{"--sandbox-off"}},
		{"each option after an unknown one", []string{"--verbose", "--sandbox-off", "yes", "--deny", "Agent", "--print", "--settings=a", "--", "--not"}, []string{"--verbose"}, []string{"--sandbox-off", "--deny", "--settings"}},
		{"after --", []string{"--verbose", "--", "--settings", "x"}, []string{"--verbose"}, nil},
		{"no value", []string{"--settings"}, nil, []string{"--settings"}},
		{"a list that is too long", append([]string{"--deny"}, slices.Repeat([]string{"t"}, maxLaunchTokens)...), nil, []string{"--deny"}},
	} {
		if kept, left := m.LaunchOptions(tc.argv); !slices.Equal(kept, tc.kept) || !slices.Equal(left, tc.left) {
			t.Errorf("%s: kept %q and left %q, want %q and %q", tc.name, kept, left, tc.kept, tc.left)
		}
	}
	if got := m.Resume.Keep([]string{"--deny", "Agent", "a b", "--verbose"}); !slices.Equal(got, []string{"--verbose"}) {
		t.Errorf("Keep gave %q, want no part of the list", got)
	}
}

// TestResumeBlockIsChecked holds a manifest's [resume] to tokens every shell
// reads unquoted, with the placeholder somewhere past the program.
func TestResumeBlockIsChecked(t *testing.T) {
	head := "schema_version = 1\nid = \"x\"\n[detect]\ncomm = [\"xagent\"]\n"
	for _, tc := range []struct {
		name, body, wantErr string
	}{
		{"valid", `[resume]
argv = ["xagent", "--resume", "{session_id}"]`, ""},
		{"part of a token", `[resume]
argv = ["xagent", "--resume={session_id}"]`, ""},
		{"empty block", `[resume]
source = "none"`, ""},
		{"no placeholder", `[resume]
argv = ["xagent", "--continue"]`, "does not hold"},
		{"program is the placeholder", `[resume]
argv = ["{session_id}"]`, "argv[0]"},
		{"shell metacharacter", `[resume]
argv = ["xagent", "--resume", "{session_id}", ";", "rm"]`, "token 3"},
		{"space", `[resume]
argv = ["xagent --resume", "{session_id}"]`, "token 0"},
		{"empty token", `[resume]
argv = ["xagent", "", "{session_id}"]`, "token 1"},
		{"another placeholder", `[resume]
argv = ["xagent", "{cwd}", "{session_id}"]`, "token 1"},
		{"kept flags", `[resume]
argv = ["xagent", "--resume={session_id}"]
keep_flags = ["--yolo"]
keep_options = ["--model", "-m"]`, ""},
		{"kept resume flag", `[resume]
argv = ["xagent", "--resume={session_id}"]
keep_options = ["--resume"]`, "own flag"},
		{"kept flag with a value", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_options = ["--model=opus"]`, "--model=opus"},
		{"kept flag is not a flag", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["model"]`, "model"},
		{"kept flag with a metacharacter", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["--a;b"]`, "--a;b"},
		{"risky marks", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["--yolo"]
keep_options = ["--sandbox"]
keep_risky = ["--yolo", "--sandbox=off"]`, ""},
		{"risky flag not kept", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["--yolo"]
keep_risky = ["--bypass"]`, "--bypass"},
		{"risky value of a flag", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["--yolo"]
keep_risky = ["--yolo=1"]`, "--yolo=1"},
		{"kept flag twice", `[resume]
argv = ["xagent", "--resume", "{session_id}"]
keep_flags = ["--yolo"]
keep_options = ["--yolo"]`, "twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseManifest(tc.name+".toml", []byte(head+tc.body))
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("parse: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("parse error = %v, want one naming %q", err, tc.wantErr)
			}
		})
	}
}

func TestResumeNeverReadsValuesAsFlags(t *testing.T) {
	reg := testRegistry(t)
	for _, tc := range []struct {
		id   string
		args []string
		left []string
	}{
		{"claude-code", []string{"-p", "--dangerously-skip-permissions"}, nil},
		{"claude-code", []string{"--resume", "--dangerously-skip-permissions"}, nil},
		{"antigravity", []string{"--prompt", "--dangerously-skip-permissions"}, nil},
		{"codex", []string{"--image", "--yolo"}, nil},
		{"codex", []string{"--model", "--yolo"}, []string{"--model"}},
		{"codex", []string{"--unknown", "x", "--yolo"}, []string{"--unknown", "--yolo"}},
		{"copilot", []string{"--prompt", "--yolo"}, nil},
		{"claude-code", []string{"--add-dir", "/work", "delete old backups"}, []string{"--add-dir"}},
		{"claude-code", []string{"--add-dir", "--dangerously-skip-permissions"}, []string{"--add-dir"}},
	} {
		m := reg.Lookup(tc.id)
		if got, left := m.LaunchOptions(tc.args); len(got) != 0 || !slices.Equal(left, tc.left) {
			t.Errorf("%s %q kept %q, left %q", tc.id, tc.args, got, left)
		}
		if got := m.Resume.Keep(tc.args); len(got) != 0 {
			t.Errorf("%s %q kept %q for the shell", tc.id, tc.args, got)
		}
	}
}

func TestResumeKeepsOnlyKnownValues(t *testing.T) {
	reg := testRegistry(t)
	for _, tc := range []struct {
		id, option, value string
	}{
		{"claude-code", "--permission-mode", "private"},
		{"claude-code", "--append-system-prompt", "private"},
		{"claude-code", "--allowedTools", "Bash(curl -H 'auth: private')"},
		{"claude-code", "--allowedTools", "Bash(deploy ghp0123456789abcdefghij)"},
		{"claude-code", "--disallowedTools", "WebFetch(https://private)"},
		{"claude-code", "--disallowedTools", "delete old backups"},
		{"claude-code", "--disallowedTools", "Bash(rm"},
		{"codex", "--disallowedTools", "Agent"},
		{"codex", "--sandbox", "private"},
		{"pi", "--thinking", "private"},
		{"claude-code", "--system-prompt", "auth=private"},
		{"claude-code", "--plugin-url", "https://private"},
		{"claude-code", "--settings", `{"key":"private"}`},
		{"antigravity", "--settings", "auth=private"},
		{"codex", "-c", "key=private"},
		{"codex", "--config", "model_reasoning_effort=low private"},
		{"opencode", "--server", "private"},
		{"pi", "--append-system-prompt", "private"},
		{"copilot", "--agent", "private"},
		{"vibe", "--workdir", "private"},
	} {
		m := reg.Lookup(tc.id)
		for _, args := range [][]string{{tc.option, tc.value}, {tc.option + "=" + tc.value}} {
			got, left := m.LaunchOptions(args)
			if len(got) != 0 || !slices.Equal(left, []string{tc.option}) || len(m.Resume.Keep(args)) != 0 {
				t.Errorf("%s %s kept %q, left %q", tc.id, tc.option, got, left)
			}
		}
	}
}

// TestAResumeKeepsToolLists: a list of tool rules comes back as it was
// written, however it was written. One value that is not a rule leaves the
// whole list out, and its name says so, since a part of a deny list would
// allow more than the agent was started with.
func TestAResumeKeepsToolLists(t *testing.T) {
	m := testRegistry(t).Lookup("claude-code")
	for _, args := range [][]string{
		{"--disallowedTools", "Agent", "Task"},
		{"--disallowedTools", "Agent,Task", "--model", "opus"},
		{"--disallowed-tools=Bash(git push:*),Bash(gh pr merge:*)"},
		{"--allowedTools", "Bash(git log:*) Edit", "Read(/home/me/src/**)", "--permission-mode", "plan"},
		{"--allowed-tools", "mcp__files__*", "WebFetch(domain:example.com)"},
	} {
		if kept, left := m.LaunchOptions(args); !slices.Equal(kept, args) || len(left) != 0 {
			t.Errorf("%q kept %q, left %q", args, kept, left)
		}
	}
	args := []string{"--disallowedTools", "Agent", "fix the bug", "--model", "opus"}
	if kept, left := m.LaunchOptions(args); !slices.Equal(kept, []string{"--model", "opus"}) || !slices.Equal(left, []string{"--disallowedTools"}) {
		t.Errorf("%q kept %q, left %q", args, kept, left)
	}
}
