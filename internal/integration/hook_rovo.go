package integration

import (
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/oneline"
)

func translateRovo(in Input, p fields) Decision {
	event := eventName(in, p)
	attrs := p.obj("attributes")
	id := func(r Report) Report {
		r.SessionID = p.str("session_id")
		r.Cwd = p.str("cwd")
		return r
	}
	switch event {
	case "on_interactive_ready", "on_session_start":
		r := id(Report{State: "idle", SessionStart: true})
		r.Activity = &Activity{Event: ActivitySessionStart}
		return send(Rovo, event, r)
	case "on_user_prompt":
		r := id(Report{State: "working"})
		if text := activityText(attrs.str("user_prompt")); text != "" {
			r.Activity = &Activity{Event: ActivityPrompt, Text: text}
		}
		return send(Rovo, event, r)
	case "on_tool_start":
		calls := rovoList(attrs, "tool_calls")
		for _, c := range calls {
			switch c.str("tool_name") {
			case "ask_user_questions":
				msg := "a question"
				if qs := rovoList(rovoArgs(c, "tool_args"), "questions"); len(qs) > 0 {
					if q := oneline.Clip(qs[0].str("question")); q != "" {
						msg = q
					}
				}
				return send(Rovo, event, id(Report{State: "needs_input", Kind: "question", Message: msg}))
			case "exit_plan_mode":
				msg := PlanSummaryPrefix + PlanTitle(rovoArgs(c, "tool_args").str("plan"))
				return send(Rovo, event, id(Report{State: "needs_input", Kind: "approval", Message: msg}))
			}
		}
		r := id(Report{State: "working"})
		if len(calls) > 0 {
			if tool := calls[0].str("tool_name"); tool != "" {
				r.Activity = &Activity{Event: ActivityTool, Tool: tool, Target: rovoTarget(tool, rovoArgs(calls[0], "tool_args"))}
			}
		}
		return send(Rovo, event, r)
	case "on_tool_permission":
		call := attrs.obj("tool_input")
		msg := "approve " + ToolSummary(call.str("tool_name"), rovoArgs(call, "args"))
		return send(Rovo, event, id(Report{State: "needs_input", Kind: "approval", Message: msg}))
	case "on_tool_end":
		r := id(Report{State: "working", IfState: claudeClearsBlock})
		if calls := rovoList(attrs, "tool_results"); len(calls) > 0 {
			if tool := calls[0].str("tool_name"); tool != "" {
				r.Activity = &Activity{Event: ActivityToolDone, Tool: tool}
			}
		}
		return send(Rovo, event, r)
	case "on_complete":
		switch status := attrs.str("status"); status {
		case "completed":
			r := id(Report{State: "done"})
			r.Activity = &Activity{Event: ActivityTurnEnd}
			return send(Rovo, event, r)
		case "cancelled":
			return send(Rovo, event, id(Report{State: "idle"}))
		case "interrupted":
			return send(Rovo, event, id(Report{State: "errored", Message: "the reply was interrupted"}))
		default:
			return skip(Rovo, event, "completion status "+oneline.Clip(status)+" is not mapped")
		}
	case "on_error":
		msg := oneline.Clip(attrs.first("error", "message"))
		if msg == "" {
			msg = oneline.Clip(attrs.obj("error").str("message"))
		}
		if msg == "" {
			msg = "stopped on an error"
		}
		return send(Rovo, event, id(Report{State: "errored", Message: msg}))
	case "on_session_end":
		return send(Rovo, event, id(Report{State: "none"}))
	case "":
		return skip(Rovo, event, "the payload names no event")
	default:
		return skip(Rovo, event, "event not mapped")
	}
}

func rovoList(f fields, key string) []fields {
	items, _ := f[key].([]any)
	var out []fields
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, fields(m))
		}
	}
	return out
}

func rovoArgs(call fields, key string) fields {
	switch v := call[key].(type) {
	case map[string]any:
		return fields(v)
	case string:
		args := map[string]any{}
		if jsonx.Unmarshal([]byte(v), &args) == nil {
			return fields(args)
		}
	}
	return fields{}
}

func rovoTarget(tool string, args fields) string {
	if t := ToolTarget(tool, args); t != "" {
		return t
	}
	if v := args.first("content_pattern", "folder_path"); v != "" {
		return oneline.Clip(v)
	}
	if paths, ok := args["file_paths"].([]any); ok && len(paths) > 0 {
		if s, ok := paths[0].(string); ok {
			return oneline.Clip(s)
		}
	}
	return ""
}
