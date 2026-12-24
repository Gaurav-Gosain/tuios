package transcriptview

import (
	"strconv"
	"strings"
)

func agyLine(r *reader, line []byte, off int64) (decoded, bool) {
	rec, ok := parseObj(line)
	if !ok {
		return decoded{}, false
	}
	step, hasStep := rec["step_index"].(float64)
	stepID := func(n int) string {
		if !hasStep {
			return ""
		}
		return "step-" + strconv.Itoa(int(step)+n)
	}
	var out []Entry
	switch rec.str("type") {
	case "USER_INPUT":
		if e, ok := textEntry(RoleUser, KindText, agyRequest(rec.str("content"))); ok {
			e.Key = stepID(0)
			out = append(out, e)
		} else if r.opts.marks {
			out = append(out, Entry{Kind: kindHarness, Key: stepID(0), Text: bySystem})
		}
	case "SYSTEM_MESSAGE":
		if r.opts.marks {
			out = append(out, Entry{Kind: kindHarness, Key: stepID(0), Text: bySystem})
		}
	case "PLANNER_RESPONSE":
		if e, ok := textEntry(RoleAssistant, KindThinking, strings.TrimSpace(rec.str("thinking"))); ok {
			out = append(out, e)
		}
		if e, ok := textEntry(RoleAssistant, KindText, strings.TrimSpace(rec.str("content"))); ok {
			e.Stage = StageFinal
			if len(rec.list("tool_calls")) > 0 || rec.str("status") != "DONE" {
				e.Stage = StageProgress
			}
			out = append(out, e)
		}
		for i, c := range rec.list("tool_calls") {
			c := asObj(c)
			name := c.str("name")
			out = append(out, callEntry(name, stepID(i+1), agyClass(name), c.obj("args"))...)
		}
		if r.opts.marks && strings.HasPrefix(rec.str("status"), "CANCEL") {
			out = append(out, Entry{Role: RoleUser, Kind: KindInterrupt})
		}
	case "ERROR":
		if text := rec.str("error", "content"); text != "" {
			out = append(out, harnessError(text, rec))
		}
	case "GENERIC":
		text, failed := agyResult(rec.str("content"))
		if rec.str("status") == "ERROR" {
			failed = true
			if text == "" {
				text = rec.str("error")
			}
		}
		e := resultEntry(stepID(0), text, failed)
		e.commandResult(text)
		out = append(out, e)
	}
	at := parseAt(rec.str("created_at"))
	for i := range out {
		out[i].ID, out[i].At = offID(off, i), at
	}
	return decoded{entries: out}, true
}

func agyRequest(s string) string {
	if rest, ok := strings.CutPrefix(strings.TrimSpace(s), "<USER_REQUEST>"); ok {
		if end := strings.LastIndex(rest, "</USER_REQUEST>"); end >= 0 {
			rest = rest[:end]
		}
		return strings.TrimSpace(rest)
	}
	upper := func(r rune) bool { return r >= 'A' && r <= 'Z' || r == '_' }
	if oneTag(strings.TrimSpace(s), upper) {
		return ""
	}
	return s
}

const (
	agyCut     = "The tool's output was truncated due to being too long."
	agyPreview = "Here is a preview with the middle of the output truncated:\n"
)

func agyResult(s string) (string, bool) {
	s = agyDropTimes(s)
	note := ""
	if strings.HasPrefix(s, agyCut) {
		if head, preview, ok := strings.Cut(s, agyPreview); ok {
			note, s = head+agyPreview, agyDropTimes(preview)
		}
	}
	if rest, ok := strings.CutPrefix(s, "Command exited with code "); ok {
		code, _, _ := strings.Cut(rest, ".")
		if n, err := strconv.Atoi(code); err == nil {
			return note + s, n != 0
		}
	}
	return note + s, false
}

func agyDropTimes(s string) string {
	for {
		line, rest, _ := strings.Cut(s, "\n")
		if !strings.HasPrefix(line, "Created At: ") && !strings.HasPrefix(line, "Completed At: ") {
			return s
		}
		s = rest
	}
}

func agyClass(name string) toolClass {
	switch name {
	case "edit_file":
		return classEdit
	case "write_file":
		return classWrite
	}
	return classOther
}
