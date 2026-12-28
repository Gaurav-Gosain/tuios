package transcriptview

import (
	"cmp"
	"slices"
	"strings"
)

func codexLine(r *reader, line []byte, off int64) (decoded, bool) {
	rec, ok := parseObj(line)
	if !ok {
		return decoded{}, false
	}
	it := rec.obj("payload")
	switch typ := rec.str("type"); typ {
	case "response_item", "event_msg":
	case "compacted":
		if r.opts.marks {
			return decoded{entries: []Entry{{ID: offID(off, 0), Kind: kindCompact, At: parseAt(rec.str("timestamp"))}}}, true
		}
		e := compact(it.str("message", "summary"), it)
		e.ID, e.At = offID(off, 0), parseAt(rec.str("timestamp"))
		return decoded{entries: []Entry{e}}, true
	case "session_meta", "turn_context", "":
		return decoded{}, true
	default:
		it = rec
	}
	var out []Entry
	if rec.str("type") == "event_msg" {
		out = codexEvent(it)
		if r.opts.marks {
			out = codexMark(it, out)
		}
	} else {
		out = codexItem(it, r.opts.marks)
	}
	at := parseAt(rec.str("timestamp"))
	for i := range out {
		out[i].ID, out[i].At = offID(off, i), at
		if r.opts.marks {
			out[i].turnID = cmp.Or(it.str("turn_id"), rec.str("turn_id"))
		}
	}
	return decoded{entries: out}, true
}

func codexItem(it jobj, marks bool) []Entry {
	switch it.str("type") {
	case "message":
		role := RoleUser
		switch it.str("role") {
		case "assistant":
			role = RoleAssistant
		case "user":
		default:
			return nil
		}
		var out []Entry
		for _, c := range it.list("content") {
			c := asObj(c)
			switch c.str("type") {
			case "input_text", "output_text", "text":
				text := c.str("text")
				if role == RoleUser && codexInjected(text) && (!marks || codexOwnTag(text)) {
					continue
				}
				if e, ok := textEntry(role, KindText, text); ok {
					e.Stage, e.Key = codexStage(it.str("phase")), it.str("id")
					out = append(out, e)
				}
			case "input_image":
				e := picture(role, "", c)
				e.Key = it.str("id")
				out = append(out, e)
			}
		}
		return out
	case "reasoning":
		var parts []string
		for _, s := range it.list("summary") {
			parts = append(parts, asObj(s).str("text"))
		}
		if e, ok := textEntry(RoleAssistant, KindThinking, strings.Join(parts, "\n\n")); ok {
			return []Entry{e}
		}
	case "function_call":
		name := it.str("name")
		return callEntry(name, it.str("call_id"), codexClass(name), args(it["arguments"]))
	case "custom_tool_call":
		name := it.str("name")
		return callEntry(name, it.str("call_id"), codexClass(name), jobj{"input": it.str("input")})
	case "local_shell_call":
		return callEntry("shell", it.str("call_id"), classOther, it.obj("action"))
	case "web_search_call":
		action := it.obj("action")
		name := "web_search"
		if action.str("type") == "open_page" || action.str("type") == "find_in_page" {
			name = "open_page"
		}
		e := callEntry(name, "", classOther, action)
		switch it.str("status") {
		case "completed":
			e[0].Status = StatusOK
		case "failed":
			e[0].Status = StatusError
		case "in_progress", "searching":
			e[0].Status = StatusRunning
		}
		return e
	case "function_call_output", "custom_tool_call_output":
		id := it.str("call_id")
		result := codexOutput(id, it["output"])
		out := appendPictures([]Entry{result}, id, it.list("output"))
		if strings.Contains(result.raw.text, `"timed_out"`) {
			o, _ := parseObj([]byte(result.raw.text))
			if statuses := o.obj("status"); len(statuses) > 0 && o["timed_out"] != nil {
				out = append(out, codexHelpers(jobj{"call_id": id, "statuses": map[string]any(statuses)})...)
			}
		}
		return out
	}
	return nil
}

func codexMark(it jobj, out []Entry) []Entry {
	switch it.str("type") {
	case "task_started", "turn_started":
		return []Entry{{Kind: kindTaskStart, Key: it.str("turn_id")}}
	case "task_complete", "turn_complete":
		e, ok := textEntry(RoleAssistant, kindTaskEnd, cmp.Or(it.str("error"), it.obj("error").str("message")))
		if ok {
			e.Stage = StageFailed
		} else if e, ok = textEntry(RoleAssistant, kindTaskEnd, it.str("last_agent_message")); ok {
			e.Stage = StageFinal
		} else {
			e.Kind = kindTaskEnd
		}
		return []Entry{e}
	case "turn_aborted":
		return []Entry{{Role: RoleUser, Kind: KindInterrupt, Text: it.str("reason")}}
	}
	return out
}

func codexStage(phase string) string {
	switch phase {
	case "commentary":
		return StageProgress
	case "final_answer":
		return StageFinal
	}
	return ""
}

func codexEvent(it jobj) []Entry {
	switch it.str("type") {
	case "error", "stream_error":
		if msg := it.str("message"); msg != "" {
			return []Entry{harnessError(msg, it)}
		}
	case "task_complete", "turn_complete":
		if msg := cmp.Or(it.str("error"), it.obj("error").str("message")); msg != "" {
			return []Entry{harnessError(msg, it.obj("error"))}
		}
	case "collab_agent_spawn_end", "collab_waiting_end":
		return codexHelpers(it)
	case "turn_aborted":
		reason := it.str("reason")
		if reason == "" {
			reason = "aborted"
		}
		e, _ := textEntry(RoleAssistant, KindError, "The turn stopped: "+reason)
		return []Entry{e}
	}
	return nil
}

func codexClass(name string) toolClass {
	switch name {
	case "apply_patch":
		return classPatch
	case "update_plan":
		return classTodos
	}
	return classOther
}

func codexOutput(id string, v any) Entry {
	var text string
	switch v := v.(type) {
	case string:
		text = v
	case []any:
		var parts []string
		for _, it := range v {
			it := asObj(it)
			if it.str("type") == "input_image" {
				parts = append(parts, "[image]")
				continue
			}
			parts = append(parts, it.str("text"))
		}
		text = strings.Join(parts, "\n")
	case map[string]any:
		ok, isBool := v["success"].(bool)
		e := resultEntry(id, jobj(v).str("content"), isBool && !ok)
		e.Questions = answers(jobj(v).obj("answers"))
		return e
	}
	if t := strings.TrimSpace(text); strings.HasPrefix(t, "{") {
		if o, _ := parseObj([]byte(t)); o != nil {
			if o["answers"] != nil || o.str("agent_id") != "" {
				e := resultEntry(id, text, false)
				e.Questions = answers(o.obj("answers"))
				if o.str("agent_id") != "" {
					e.Helper = &Helper{ID: o.str("agent_id"), Name: o.str("nickname")}
				}
				return e
			}
			if code, ok := o.obj("metadata")["exit_code"].(float64); ok {
				e := resultEntry(id, o.str("output"), code != 0)
				e.ExitCode = number(code)
				if sec, ok := o.obj("metadata")["duration_seconds"].(float64); ok {
					e.DurationMS = int64(sec * 1000)
				}
				return e
			}
		}
	}
	var meta Entry
	meta.commandResult(text)
	e := resultEntry(id, text, meta.Status == StatusError)
	e.ExitCode, e.DurationMS = meta.ExitCode, meta.DurationMS
	return e
}

func codexInjected(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "# AGENTS.md instructions") {
		return true
	}
	return oneTag(s, func(r rune) bool {
		return r >= 'a' && r <= 'z' || r == '_' || r == '-' || r == ' '
	})
}

var codexTags = []string{
	"environment_context", "user_instructions", "permissions instructions", "skill", "skills_instructions", "apps_instructions", "plugins_instructions",
	"turn_aborted", "subagent_notification", "user_shell_command", "collaboration_mode", "model_switch", "personality_spec", "hook_prompt", "goal_context",
}

func codexOwnTag(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "# ") || slices.ContainsFunc(codexTags, func(tag string) bool { return strings.HasPrefix(s, "<"+tag) })
}

func oneTag(s string, inTag func(rune) bool) bool {
	if len(s) < 3 || s[0] != '<' {
		return false
	}
	end := strings.IndexByte(s, '>')
	if end < 2 {
		return false
	}
	tag := s[1:end]
	for _, r := range tag {
		if !inTag(r) {
			return false
		}
	}
	name, _, _ := strings.Cut(tag, " ")
	return strings.HasSuffix(s, "</"+name+">")
}

func codexHelpers(it jobj) []Entry {
	var out []Entry
	add := func(id, name string, v any) {
		state, _ := v.(string)
		d := asObj(v)
		if state == "" {
			for _, s := range []string{"completed", "errored", "running", "shutdown", "pending_init"} {
				if _, ok := d[s]; ok {
					state = s
					break
				}
			}
		}
		h := &Helper{ID: id, Name: name, State: state, LastStep: d.str("completed", "errored")}
		out = append(out, Entry{Kind: KindHelper, Role: RoleTool, ToolID: cleanToolID(it.str("call_id")), Helper: h})
	}
	if id := it.str("new_thread_id"); id != "" {
		add(id, it.str("new_agent_nickname"), it["status"])
	}
	statuses := it.obj("statuses")
	var ids []string
	for id := range statuses {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids[:min(len(ids), 32)] {
		add(id, "", statuses[id])
	}
	return out
}
