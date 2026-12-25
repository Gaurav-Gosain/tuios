package transcriptview

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/agentchart"
)

// TestChartOfACall checks that a call for a chart and its result each carry
// the chart they can give, after the clean pass, and that a refused call, a
// call without a table and every other tool carry none that they cannot give.
func TestChartOfACall(t *testing.T) {
	const drawn = "bar chart \"Time\" · ms · from CSV\n- secret-one: 5ms\n- b: 7ms"
	call := func(id, tool string, input rec) rec {
		return rec{"type": "assistant", "message": rec{"id": "m" + id, "content": []any{rec{"type": "tool_use", "id": id, "name": tool, "input": input}}}}
	}
	result := func(id string, bad bool, text string) rec {
		return rec{"type": "user", "message": rec{"role": "user", "content": []any{rec{"type": "tool_result", "tool_use_id": id, "is_error": bad, "content": []any{rec{"type": "text", "text": text}}}}}}
	}
	table := rec{"title": "Time", "data": "part,ms\nsecret-one,5\nb,7"}
	path := recordFile(t,
		ccUser("u", "chart it"),
		call("whole", "mcp__easel__chart", table), result("whole", false, drawn),
		call("empty", "mcp__easel__chart", rec{"title": "Time"}), result("empty", false, drawn),
		call("refused", "mcp__easel__chart", table), result("refused", true, drawn),
		call("other", "mcp__db__query", table), result("other", false, "2 rows"),
	)
	page, err := Read(path, Options{Format: FormatClaude, Clean: func(s string) string { return strings.ReplaceAll(s, "secret", "[masked]") }})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*agentchart.Chart{}
	for _, e := range page.Entries {
		if e.ToolID != "" {
			got[e.ToolID+" "+e.Kind] = e.Chart
		}
	}
	for key, want := range map[string]bool{
		"whole tool_call": true, "whole tool_result": true,
		"empty tool_call": false, "empty tool_result": true,
		"refused tool_call": true, "refused tool_result": false,
		"other tool_call": false, "other tool_result": false,
	} {
		c, ok := got[key]
		if !ok {
			t.Errorf("%s: no entry", key)
			continue
		}
		if (c != nil) != want {
			t.Errorf("%s: chart %v, want one: %v", key, c, want)
		}
		if c != nil && (len(c.X) != 2 || c.X[0] != "[masked]-one" || *c.Series[0].Values[1] != 7) {
			t.Errorf("%s: read %q", key, c.Table())
		}
	}
	if agentchart.Pick(got["refused tool_call"], got["refused tool_result"]) != nil {
		t.Error("a refused call shows a chart")
	}
}

// TestAChartIsNoStep checks that a chart stays in the thread when its turn
// folds, and that the count of the work does not name it.
func TestAChartIsNoStep(t *testing.T) {
	steps := []Step{
		{Role: RoleUser, Kind: KindText, Text: "chart it"},
		{Role: RoleAssistant, Kind: KindToolCall, Tool: "Bash", Status: StatusOK},
		{Role: RoleAssistant, Kind: KindToolCall, Tool: "mcp__easel__chart", Status: StatusOK, Chart: true},
		{Role: RoleAssistant, Kind: KindText, Text: "here"},
	}
	turns := Turns(steps, true)
	if len(turns) != 1 || turns[0].Work() != 1 {
		t.Fatalf("turns %+v, want one turn with one step of work", turns)
	}
	if tn := &turns[0]; !tn.Hidden(steps, 1) || tn.Hidden(steps, 2) || tn.Hidden(steps, 3) {
		t.Error("the fold hides the chart, or shows the command")
	}
}
