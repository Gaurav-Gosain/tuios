package transcriptview

import (
	"strings"
	"testing"
)

func TestHarnessDetails(t *testing.T) {
	for _, tc := range []struct {
		format, record string
		action         Action
		want           string
	}{
		{FormatClaude, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"WebFetch","id":"r","input":{"url":"https://docs.example.org/a/b"}}]}}`, ActionWeb, "Read docs.example.org/a/b"},
		{FormatCodex, `{"type":"response_item","payload":{"type":"web_search_call","status":"completed","action":{"type":"open_page","url":"https://example.org/guide"}}}`, ActionWeb, "Read example.org/guide"},
		{FormatCodex, `{"type":"response_item","payload":{"type":"function_call","name":"wait_agent","arguments":"{\"ids\":[\"p\",\"q\"]}","call_id":"c"}}`, ActionWait, "Waited for 2 helpers"},
		{FormatCopilot, `{"type":"assistant.message","data":{"toolRequests":[{"toolCallId":"p","name":"create","arguments":{"path":"a/b.go","file_text":"abc"}}]}}`, ActionEdit, "Created b.go"},
		{FormatGemini, `{"type":"gemini","id":"m","toolCalls":[{"name":"google_web_search","id":"s","args":{"query":"blue"}}]}`, ActionWeb, "Searched the web for blue"},
		{FormatQwen, `{"type":"assistant","message":{"parts":[{"functionCall":{"id":"w","name":"web_fetch","args":{"url":"https://example.org/blue"}}}]}}`, ActionWeb, "Read example.org/blue"},
		{FormatAntigravity, `{"type":"PLANNER_RESPONSE","step_index":2,"tool_calls":[{"name":"search_web","args":{"Query":"blue"}}]}`, ActionWeb, "Searched the web for blue"},
		{FormatAmp, `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"f","name":"read_web_page","input":{"url":"https://example.org/a/b"}}]}]}`, ActionWeb, "Read example.org/a/b"},
		{FormatCursor, `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"web_search","id":"s","input":{"search_term":"blue"}}]}}`, ActionWeb, "Searched the web for blue"},
		{FormatPi, piTestHeader + `{"id":"b","type":"message","message":{"role":"bashExecution","command":"git status","exitCode":0}}`, ActionCommand, "Checked Git status"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			es := readExample(t, tc.format, tc.record)
			if len(es) == 0 || ToolAction(es[0].Tool, false) != tc.action || StepWords(&es[0], StepDone) != tc.want {
				t.Fatalf("want %q, got %+v", tc.want, es)
			}
		})
	}
	m, _ := parseObj([]byte(`{"id":"m","type":"assistant","content":[{"type":"tool","id":"c","name":"bash","time":{"ran":1000,"completed":14000},"state":{"status":"completed","input":{"command":"make"},"metadata":{"exit":0}}}]}`))
	es := openCodeMessage(m)
	foldResults(es)
	r := reader{}
	for i := range es {
		r.finish(&es[i])
	}
	if len(es) != 2 || StepResult(&es[0], &es[1]) != "exit 0, 13s" {
		t.Fatalf("OpenCode: %+v", es)
	}
}

func TestHarnessEvents(t *testing.T) {
	for _, tc := range []struct{ format, record, want string }{
		{FormatClaude, `{"type":"system","subtype":"compact_boundary","compactMetadata":{"preTokens":92000,"postTokens":12000}}`, "Context compacted, 92000 to 12000 tokens"},
		{FormatPi, piTestHeader + `{"type":"compaction","id":"c","tokensBefore":1234,"summary":"PRIVATE"}`, "Context compacted, 1234 tokens\nmasked"},
		{FormatQwen, `{"type":"system","subtype":"chat_compression","systemPayload":{"info":{"originalTokenCount":800,"newTokenCount":120}}}`, "Context compacted, 800 to 120 tokens"},
		{FormatCodex, `{"type":"compacted","payload":{"message":"Summary"}}`, "Context compacted\nSummary"},
		{FormatClaude, `{"type":"system","subtype":"api_error","error":{"message":"Offline"},"retryInMs":3000}`, "Offline\nRetry in 3s."},
		{FormatCopilot, `{"type":"session.error","data":{"message":"Limit reached.","errorType":"rate_limit","resetsAt":"2026-08-08T14:04:00Z"}}`, "Limit reached.\nResumes at 14:04 UTC, 8 Aug."},
		{FormatCodex, `{"type":"event_msg","payload":{"type":"stream_error","message":"Disconnected","next_action":"Retry PRIVATE"}}`, "Disconnected\nRetry masked"},
		{FormatGemini, `{"id":"e","type":"error","content":"No connection"}`, "No connection"},
	} {
		es := readExample(t, tc.format, tc.record)
		if len(es) != 1 || EventWords(&es[0]) != tc.want {
			t.Fatalf("%s: want %q, got %+v", tc.format, tc.want, es)
		}
	}
}

func TestQuestionAndHelper(t *testing.T) {
	for _, tc := range []struct{ format, record string }{
		{FormatClaude, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"AskUserQuestion","id":"q","input":{"questions":[{"question":"Color?","options":[{"label":"Blue"}]}]}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"q","content":"Answered"}]},"toolUseResult":{"answers":{"Color?":"Blue"}}}`},
		{FormatCodex, `{"type":"response_item","payload":{"type":"function_call","name":"request_user_input","arguments":{"questions":[{"id":"c","question":"Color?","options":[{"label":"Blue"}]}]},"call_id":"q"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"q","output":"{\"answers\":{\"c\":{\"answers\":[\"Blue\"]}}}"}}`},
	} {
		es := readExample(t, tc.format, tc.record)
		if len(es) != 2 {
			t.Fatalf("%s: %+v", tc.format, es)
		}
		e := JoinResult(es[0], &es[1])
		if len(e.Questions) != 1 || e.Questions[0].Question != "Color?" || e.Questions[0].Answer != "Blue" || len(e.Questions[0].Options) != 1 {
			t.Fatal(e.Questions)
		}
	}
	es := readExample(t, FormatClaude, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t","name":"Agent","input":{"name":"docs","description":"Check notes"}}]}}
{"type":"progress","parentToolUseID":"t","data":{"type":"agent_progress","agentId":"h","message":{"message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"PRIVATE.md"}}]}}}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"Done"}]},"toolUseResult":{"agentId":"h","status":"completed","totalDurationMs":13210,"totalToolUseCount":2}}`)
	if len(es) != 3 {
		t.Fatal(es)
	}
	call := JoinResult(JoinResult(es[0], &es[1]), &es[2])
	h := call.Helper
	if h == nil || h.Name != "docs" || h.DurationMS != 13210 || h.State != "completed" || !strings.Contains(h.LastStep, "masked.md") || h.Steps != 2 {
		t.Fatalf("helper: %+v", h)
	}
}

func TestCodexWaitUpdatesSpawn(t *testing.T) {
	es := readExample(t, FormatCodex, `{"type":"response_item","timestamp":"2026-11-01T00:00:00Z","payload":{"type":"function_call","call_id":"spawn","name":"spawn_agent","arguments":{"message":"Read notes"}}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"spawn","output":"{\"agent_id\":\"abc\",\"nickname\":\"Pat\"}"}}
{"type":"response_item","payload":{"type":"function_call","call_id":"wait","name":"wait_agent","arguments":{"ids":["abc"]}}}
{"type":"response_item","timestamp":"2026-11-01T00:00:30Z","payload":{"type":"function_call_output","call_id":"wait","output":"{\"status\":{\"abc\":{\"completed\":\"Done\"}},\"timed_out\":false}"}}`)
	var log HelperLog
	for i := range es {
		log.Record(&es[i])
	}
	h := log.Apply(es[0]).Helper
	if h == nil || h.Name != "Pat" || h.State != "completed" || h.LastStep != "Done" || h.DurationMS != 30000 {
		t.Fatalf("helper %+v", h)
	}
}
