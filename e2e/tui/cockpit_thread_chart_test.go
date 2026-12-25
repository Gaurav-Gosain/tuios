package tuie2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type chartCall struct {
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
	Result string          `json:"result"`
}

func chartCalls(t *testing.T) map[string]chartCall {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "agentchart", "testdata", "calls.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []chartCall
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]chartCall, len(list))
	for _, c := range list {
		out[c.Name] = c
	}
	return out
}

func chartTranscript(t *testing.T, now time.Time, calls ...chartCall) []byte {
	t.Helper()
	var buf bytes.Buffer
	n := 0
	put := func(role string, content any) {
		n++
		b, err := json.Marshal(map[string]any{
			"type": role, "uuid": fmt.Sprintf("u%d", n), "isSidechain": false,
			"timestamp": now.Add(time.Duration(n)*time.Second - 5*time.Minute).UTC().Format("2006-01-02T15:04:05.000Z"),
			"message":   map[string]any{"role": role, "content": content},
		})
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	put("user", "How long does each part of CI take? Show me a chart.")
	put("assistant", []any{map[string]any{"type": "tool_use", "id": "toolu_b", "name": "Bash", "input": map[string]any{"command": "cat timings.csv"}}})
	put("user", []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_b", "content": "part,before,trial"}})
	for i, c := range calls {
		id := fmt.Sprintf("toolu_c%d", i)
		put("assistant", []any{map[string]any{"type": "tool_use", "id": id, "name": "mcp__easel__chart", "input": c.Input}})
		put("user", []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": []any{map[string]any{"type": "text", "text": c.Result}}}})
	}
	put("assistant", []any{map[string]any{"type": "text", "text": "The trial is faster in each part. One test hung, and without it the end-to-end run takes 9 minutes."}})
	return buf.Bytes()
}

func chartFleet(t *testing.T, theme string, calls ...chartCall) string {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	conf := "[agents]\nview_list = \"strip\"\n"
	if theme != "" {
		conf = "[appearance]\ntheme = \"" + theme + "\"\n" + conf
	}
	writeConfig(t, base, conf)
	for _, s := range []string{"home", "api"} {
		if out, err := tuiosCLI(t, base, "new", s, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", s, err, out)
		}
	}
	path := filepath.Join(atProjects(base), "work", "7d1e0b2a.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, chartTranscript(t, time.Now(), calls...), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "set-window", "-s", "api", "-w", "0", "--name", "ci-times"); err != nil {
		t.Fatalf("name the pane: %v\n%s", err, out)
	}
	hook := exec.Command(tuiosBin, "agent-hook", "claude-code", "--session", "api", "--window", "ci-times")
	hook.Dir = workDirIn(t, base)
	hook.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		hook.Env = append(hook.Env, key+"="+xdgDir(base, key))
	}
	hook.Stdin = bytes.NewReader(hookPayload(path, "7d1e0b2a"))
	if out, err := hook.CombinedOutput(); err != nil {
		t.Fatalf("agent-hook SessionStart: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "set-agent-state", "done", "-s", "api", "-w", "ci-times", "--harness", "claude-code"); err != nil {
		t.Fatalf("set-agent-state: %v\n%s", err, out)
	}
	return base
}

func chartView(t *testing.T, base string, cols, rows int) *tuitest.Terminal {
	t.Helper()
	term := startIn(t, base, startOpts{args: []string{"attach", "home"}, cols: cols, rows: rows, shippedLooks: true,
		env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatalf("open the agents view: %v", err)
	}
	if cols < 100 {
		waitText(t, term, "the list", "ci-times")
		ckPress(t, term, "l")
	}
	return term
}

// TestCockpitThreadShowsAChart opens a finished turn in which the agent asked
// for a chart. The bars, their names and their values are there while the
// steps of the turn are folded. A chart that the tool refused is not drawn.
func TestCockpitThreadShowsAChart(t *testing.T) {
	calls := chartCalls(t)
	refused := chartCall{Input: json.RawMessage(`{"title":"Refused chart","data":"a,b\nleft out,1"}`), Result: "The data has no table."}
	base := chartFleet(t, "", calls["ci-compare"], refused)
	term := chartView(t, base, 120, 45)
	waitText(t, term, "the answer", "The trial is faster")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return screenHas(s, "End-to-end without the one hung test", "17.33 min", "9.25 min", "ran 1 command")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the thread does not draw the chart of a finished turn: %v\n%s", err, term.Snapshot())
	}
	if s := term.Snapshot(); strings.Contains(s, "Refused chart") || strings.Contains(s, "left out") {
		t.Fatalf("ASSERTION: the thread draws a chart that the tool refused:\n%s", s)
	}
	alive(t, term, "after a chart in the thread")
}

// TestCockpitThreadChartFrames saves the frames of each form of chart, at
// five sizes on a dark and a light theme. It runs only with
// TUIOS_E2E_FRAMES set.
func TestCockpitThreadChartFrames(t *testing.T) {
	if os.Getenv("TUIOS_E2E_FRAMES") == "" {
		t.Skip("set TUIOS_E2E_FRAMES to save the frames")
	}
	calls := chartCalls(t)
	names := strings.Fields(os.Getenv("TUIOS_E2E_CHARTS"))
	if len(names) == 0 {
		for name := range calls {
			names = append(names, name)
		}
	}
	for _, look := range []struct{ name, theme string }{{"dark", "tokyonight"}, {"light", "catppuccin_latte"}} {
		for _, name := range names {
			t.Run(name+"-"+look.name, func(t *testing.T) {
				base := chartFleet(t, look.theme, calls[name])
				for _, size := range [][2]int{{200, 55}, {120, 48}, {100, 30}, {80, 48}, {60, 24}} {
					term := chartView(t, base, size[0], size[1])
					waitText(t, term, "the answer", "The trial is faster")
					if size[1] <= 30 {
						wheelAt(t, term, 20, 16, tuitest.MouseWheelUp, 3)
					}
					if err := term.WaitStable(uiTimeout); err != nil {
						t.Fatal(err)
					}
					saveCockpitFrames(t, term, fmt.Sprintf("%s-%s-%dx%d", name, look.name, size[0], size[1]))
					_ = term.Close()
				}
			})
		}
	}
}
