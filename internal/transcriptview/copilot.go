package transcriptview

import (
	"io"
	"strings"
)

func copilotLine(r *reader, line []byte, off int64) (decoded, bool) {
	ev, ok := parseObj(line)
	if !ok {
		return decoded{}, false
	}
	d := ev.obj("data")
	if parent := d.str("parentToolCallId"); parent != "" {
		if ev.str("type") == "tool.execution_start" && d.str("toolName") != "" {
			h := &Helper{LastStep: d.str("toolName") + " " + targetOf(args(d["arguments"]))}
			return decoded{entries: []Entry{{ID: offID(off, 0), At: parseAt(ev.str("timestamp")), Kind: KindHelper, Role: RoleTool, ToolID: cleanToolID(parent), Helper: h}}}, true
		}
		return decoded{}, true
	}
	var out []Entry
	switch ev.str("type") {
	case "user.message":
		if e, ok := textEntry(RoleUser, KindText, d.str("content")); ok {
			out = append(out, e)
		}
	case "assistant.reasoning":
		if e, ok := textEntry(RoleAssistant, KindThinking, d.str("content")); ok {
			out = append(out, e)
		}
	case "assistant.message":
		if e, ok := textEntry(RoleAssistant, KindText, d.str("content")); ok {
			out = append(out, e)
		}
		for _, tr := range d.list("toolRequests") {
			tr := asObj(tr)
			name, a := tr.str("name"), args(tr["arguments"])
			out = append(out, callEntry(name, tr.str("toolCallId"), copilotClass(name, a), a)...)
		}
	case "tool.execution_complete":
		ok, _ := d["success"].(bool)
		res := d.obj("result")
		text := res.str("content")
		if msg := d.obj("error").str("message"); !ok && msg != "" {
			text = msg
		}
		e := resultEntry(d.str("toolCallId"), text, !ok)
		e.commandResult(d.obj("error").str("message"))
		if detail := res.str("detailedContent"); strings.Contains(detail, "\n@@ ") {
			if files := parseUnified(detail, ""); len(files) > 0 {
				e.raw.diff = &diffSrc{file: files[0].file, patch: files[0].hunks}
			}
		}
		out = append(out, e)
	case "session.error":
		if msg := d.str("message"); msg != "" {
			out = append(out, harnessError(msg, d))
		}
	case "session.compaction_complete":
		if d["success"] != false {
			out = append(out, compact(d.str("summary"), d))
		}
	case "subagent.started", "subagent.completed", "subagent.failed":
		h := &Helper{Name: d.str("agentDisplayName", "agentName"), State: strings.TrimPrefix(ev.str("type"), "subagent.")}
		out = append(out, Entry{Kind: KindHelper, Role: RoleTool, ToolID: cleanToolID(d.str("toolCallId")), Helper: h})
	}
	at := parseAt(ev.str("timestamp"))
	for i := range out {
		out[i].ID, out[i].At = offID(off, i), at
	}
	return decoded{entries: out}, true
}

func copilotClass(name string, a jobj) toolClass {
	switch name {
	case "edit":
		return classEdit
	case "create":
		return classWrite
	case "str_replace_editor":
		switch command(a) {
		case "create":
			return classWrite
		case "str_replace":
			return classEdit
		}
	case "update_todo":
		return classTodos
	case "apply_patch":
		return classPatch
	}
	return classOther
}

func copilotIdentity(r io.Reader, _ string) Identity {
	f := scanFields(r, "type", "timestamp", "data.startTime", "data.context.cwd")
	if f["type"] != "session.start" {
		return Identity{}
	}
	id := Identity{CWD: f["data.context.cwd"], Start: parseTime(f["data.startTime"])}
	if id.Start.IsZero() {
		id.Start = parseTime(f["timestamp"])
	}
	return id
}
