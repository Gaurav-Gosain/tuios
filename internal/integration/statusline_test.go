package integration

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

// TestParseStatusLine reads Claude Code's and the opencode plugin's payloads,
// with every field optional: a missing, null or mistyped field is left out.
func TestParseStatusLine(t *testing.T) {
	cases := []struct {
		name    string
		harness string
		payload string
		want    StatusLineValues
	}{
		{
			name:    "claude, every field",
			harness: "claude-code",
			payload: `{"session_id":"s1","model":{"id":"claude-opus-4-7","display_name":"Opus 4.7"},"context_window":{"used_percentage":41.6,"context_window_size":200000},"cost":{"total_cost_usd":1.2049,"total_duration_ms":5000}}`,
			want:    StatusLineValues{Model: "Opus 4.7", Context: "42%", Cost: "$1.20", ContextWindow: "200000", Session: "s1"},
		},
		{
			name:    "claude, the context's tokens are the input side of current_usage",
			harness: "claude-code",
			payload: `{"context_window":{"used_percentage":61,"context_window_size":1000000,"current_usage":{"input_tokens":12,"output_tokens":900,"cache_creation_input_tokens":4000,"cache_read_input_tokens":608000}}}`,
			want:    StatusLineValues{Context: "61%", ContextTokens: "612012", ContextWindow: "1000000"},
		},
		{
			name:    "claude, current_usage null after /compact",
			harness: "claude-code",
			payload: `{"context_window":{"context_window_size":200000,"current_usage":null}}`,
			want:    StatusLineValues{ContextWindow: "200000"},
		},
		{
			name:    "claude, a window that is not a count",
			harness: "claude-code",
			payload: `{"context_window":{"context_window_size":-5,"current_usage":{"input_tokens":"many"}}}`,
			want:    StatusLineValues{},
		},
		{
			name:    "claude, model id when there is no display name",
			harness: "claude",
			payload: `{"model":{"id":"claude-sonnet-4-6"}}`,
			want:    StatusLineValues{Model: "claude-sonnet-4-6"},
		},
		{
			name:    "claude, nothing the rail shows",
			harness: "claude-code",
			payload: `{"session_id":"s1","cwd":"/src","workspace":{"current_dir":"/src"}}`,
			want:    StatusLineValues{Session: "s1"},
		},
		{
			name:    "claude, mistyped and null fields",
			harness: "claude-code",
			payload: `{"model":"opus","context_window":{"used_percentage":null},"cost":{"total_cost_usd":"1.20"}}`,
			want:    StatusLineValues{},
		},
		{
			name:    "claude, context clamped",
			harness: "claude-code",
			payload: `{"context_window":{"used_percentage":130}}`,
			want:    StatusLineValues{Context: "100%"},
		},
		{
			name:    "claude, zero cost is a cost",
			harness: "claude-code",
			payload: `{"cost":{"total_cost_usd":0}}`,
			want:    StatusLineValues{Cost: "$0.00"},
		},
		{
			name:    "antigravity, full agy 1.6.2 payload",
			harness: "antigravity",
			payload: `{"session_id":"c4a8c626-00ea-4dd2-889c-e098fbe28257","conversation_id":"c4a8c626-00ea-4dd2-889c-e098fbe28257","model":{"id":"Gemini Helium (Medium)","display_name":"Gemini Helium (Medium)","effort":"medium"},"context_window":{"total_input_tokens":22397,"total_output_tokens":82,"context_window_size":1048576,"used_percentage":4.3744140625,"remaining_percentage":95.6255859375,"current_usage":{"input_tokens":16544,"output_tokens":82,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}},"product":"antigravity"}`,
			want:    StatusLineValues{Model: "Gemini Helium (Medium)", Context: "4%", ContextTokens: "16544", ContextWindow: "1048576", Session: "c4a8c626-00ea-4dd2-889c-e098fbe28257"},
		},
		{
			name:    "antigravity, conversation_id fallback and agy alias",
			harness: "agy",
			payload: `{"conversation_id":"conv-1","model":{"id":"Gemini Neon (High)"},"context_window":{"used_percentage":62.4,"context_window_size":1048576}}`,
			want:    StatusLineValues{Model: "Gemini Neon (High)", Context: "62%", ContextWindow: "1048576", Session: "conv-1"},
		},
		{
			name:    "Claude ignores unrelated conversation IDs",
			harness: "claude",
			payload: `{"conversation_id":"other"}`,
			want:    StatusLineValues{},
		},
		{
			name:    "opencode plugin",
			harness: "opencode",
			payload: `{"session_id":"ses_1","modelID":"claude-sonnet-4-6","providerID":"anthropic","cost":0.5}`,
			want:    StatusLineValues{Model: "claude-sonnet-4-6", Cost: "$0.50", Session: "ses_1"},
		},
		{
			name:    "kilo shares the plugin",
			harness: "kilo",
			payload: `{"modelID":"m"}`,
			want:    StatusLineValues{Model: "m"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseStatusLine(tc.harness, []byte(tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	for _, bad := range []struct{ harness, payload string }{
		{"codex", `{}`},
		{"claude-code", `not json`},
		{"claude-code", `[1]`},
	} {
		if _, err := ParseStatusLine(bad.harness, []byte(bad.payload)); err == nil {
			t.Errorf("ParseStatusLine(%s, %s) took it", bad.harness, bad.payload)
		}
	}
}

func settingsDoc(t *testing.T, data string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("settings do not parse: %v\n%s", err, data)
	}
	return m
}

const userStatusLineSettings = `{
  "theme": "dark",
  "statusLine": {"type": "command", "command": "~/.claude/statusline.sh", "padding": 0}
}
`

// TestStatusLineChainRoundTrip chains to the person's own command, keeps the
// entry's other keys, and puts their command back on uninstall.
func TestStatusLineChainRoundTrip(t *testing.T) {
	env := testEnv(t)
	tg := mustTarget(t, "claude-code")
	path := tg.Path(env)
	writeFile(t, path, userStatusLineSettings)
	before := settingsDoc(t, userStatusLineSettings)

	if _, err := tg.InstallStatusLine(env, "tuios", "~/.claude/statusline.sh"); err != nil {
		t.Fatal(err)
	}
	doc := settingsDoc(t, readFile(t, path))
	sl := doc["statusLine"].(map[string]any)
	want := tg.runner(env, "tuios").statusLineCommand("~/.claude/statusline.sh")
	if sl["command"] != want || sl["padding"] != float64(0) {
		t.Errorf("statusLine = %v, want %q", sl["command"], want)
	}
	st := tg.StatusLineState(env, "tuios")
	if !st.Installed || st.Then != "~/.claude/statusline.sh" {
		t.Errorf("state = %+v", st)
	}
	if res, err := tg.InstallStatusLine(env, "tuios", ""); err != nil || res.Changed {
		t.Errorf("reinstall: %+v %v", res, err)
	}
	if _, err := tg.UninstallStatusLine(env); err != nil {
		t.Fatal(err)
	}
	if after := settingsDoc(t, readFile(t, path)); !reflect.DeepEqual(after, before) {
		t.Errorf("uninstall did not put the status line back:\n got %v\nwant %v", after, before)
	}
}

// TestStatusLineRefusesUserSlot never replaces a status line the person
// wrote, and names their command so it can be chained.
func TestStatusLineRefusesUserSlot(t *testing.T) {
	env := testEnv(t)
	tg := mustTarget(t, "claude-code")
	path := tg.Path(env)
	writeFile(t, path, userStatusLineSettings)
	_, err := tg.InstallStatusLine(env, "tuios", "")
	var owned *StatusLineOwnedError
	if !errors.As(err, &owned) || owned.Command != "~/.claude/statusline.sh" {
		t.Fatalf("err = %v, want the user's command named", err)
	}
	if _, err := tg.InstallStatusLine(env, "tuios", "echo other"); !errors.As(err, &owned) {
		t.Fatalf("chaining another command: err = %v", err)
	}
	if got := readFile(t, path); got != userStatusLineSettings {
		t.Errorf("file changed:\n%s", got)
	}
	st := tg.StatusLineState(env, "tuios")
	if !st.Foreign || st.Installed || st.Command != "~/.claude/statusline.sh" {
		t.Errorf("state = %+v", st)
	}
	if res, err := tg.UninstallStatusLine(env); err != nil || res.Changed {
		t.Errorf("uninstall: %+v %v", res, err)
	}

	writeFile(t, path, `{"statusLine": "fancy"}`)
	if _, err := tg.InstallStatusLine(env, "tuios", ""); !errors.As(err, &owned) || owned.Command != "" {
		t.Errorf("non-command slot: err = %v", err)
	}
}

func TestAntigravityStatusLineRoundTrip(t *testing.T) {
	env := testEnv(t)
	tg := mustTarget(t, "antigravity")
	if !tg.SupportsStatusLine() {
		t.Fatal("antigravity should support statusLine")
	}
	settingsPath := tg.StatusLinePath(env)
	if settingsPath != filepath.Join(env.Home, ".gemini", "antigravity-cli", "settings.json") || settingsPath == tg.Path(env) {
		t.Fatalf("unexpected Antigravity settings path: %s", settingsPath)
	}
	writeFile(t, settingsPath, `{"agentMode": "auto"}`+"\n")

	res, err := tg.InstallStatusLine(env, "tuios", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.Path != settingsPath {
		t.Fatalf("install result = %+v, want changed at %s", res, settingsPath)
	}
	doc := settingsDoc(t, readFile(t, settingsPath))
	sl := doc["statusLine"].(map[string]any)
	want := tg.runner(env, "tuios").statusLineCommandFor(Antigravity, "")
	if sl["command"] != want {
		t.Errorf("command = %v, want %q", sl["command"], want)
	}
	if sl["stack_with_default"] != true {
		t.Errorf("stack_with_default = %v, want true", sl["stack_with_default"])
	}
	st := tg.StatusLineState(env, "tuios")
	if !st.Supported || !st.Installed || !st.Current || st.Then != "" {
		t.Errorf("state = %+v", st)
	}
	if _, err := tg.UninstallStatusLine(env); err != nil {
		t.Fatal(err)
	}
	after := settingsDoc(t, readFile(t, settingsPath))
	if _, ok := after["statusLine"]; ok {
		t.Errorf("uninstall left statusLine behind: %v", after)
	}

	const custom = "{\n  \"statusLine\": {\"type\": \"command\", \"command\": \"~/.gemini/sl.sh\", \"stack_with_default\": false}\n}\n"
	writeFile(t, settingsPath, custom)
	before := settingsDoc(t, custom)
	if _, err := tg.InstallStatusLine(env, "tuios", "~/.gemini/sl.sh"); err != nil {
		t.Fatal(err)
	}
	chained := settingsDoc(t, readFile(t, settingsPath))["statusLine"].(map[string]any)
	if chained["stack_with_default"] != false {
		t.Errorf("chaining clobbered user stack_with_default: %v", chained)
	}
	if _, err := tg.UninstallStatusLine(env); err != nil {
		t.Fatal(err)
	}
	if restored := settingsDoc(t, readFile(t, settingsPath)); !reflect.DeepEqual(restored, before) {
		t.Errorf("uninstall did not restore custom statusLine:\n got %v\nwant %v", restored, before)
	}

	var owned *StatusLineOwnedError
	if _, err := tg.InstallStatusLine(env, "tuios", ""); !errors.As(err, &owned) || owned.Command != "~/.gemini/sl.sh" {
		t.Errorf("foreign install err = %v, want StatusLineOwnedError naming ~/.gemini/sl.sh", err)
	}

	ncCmd := Runner{Program: "tuios", Socket: SocketNC}.statusLineCommandFor(Antigravity, "")
	if prog, ver, _, ok := managedStatusLine(Antigravity, ncCmd); !ok || prog != "tuios" || ver != StatusLineVersion {
		t.Errorf("managedStatusLine(antigravity, %q) = %q, %d, %v", ncCmd, prog, ver, ok)
	}
	if _, _, _, ok := managedStatusLine(ClaudeCode, ncCmd); ok {
		t.Errorf("managedStatusLine(claude-code, %q) unexpectedly matched antigravity command", ncCmd)
	}
}
