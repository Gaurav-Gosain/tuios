package transcriptview

import (
	"hash/fnv"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/shquote"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Format names. Each is the reader a harness manifest names in its
// [transcript] block, so a manifest picks its decoder by name and never
// describes a format itself.
const (
	// FormatClaude is Claude Code's JSONL (claude.go).
	FormatClaude = "claude-code-jsonl"
	// FormatCodex is a Codex rollout, ~/.codex/sessions/YYYY/MM/DD/
	// rollout-*.jsonl (codex.go).
	FormatCodex = "codex-rollout"
	// FormatGemini is a Gemini CLI chat: JSONL under ~/.gemini/tmp/<project>/
	// chats, or the one JSON document older versions rewrote (gemini.go).
	FormatGemini = "gemini-chat"
	// FormatQwen is a Qwen Code chat, ~/.qwen/projects/<cwd>/chats/<session>.
	// jsonl (qwen.go).
	FormatQwen = "qwen-chat"
	// FormatCopilot is a GitHub Copilot CLI session's events.jsonl
	// (copilot.go).
	FormatCopilot = "copilot-events"
	// FormatAmp is an Amp thread, one JSON document Amp rewrites whole
	// (amp.go).
	FormatAmp = "amp-thread"
	// FormatAntigravity is an Antigravity CLI conversation, ~/.gemini/
	// antigravity-cli/brain/<conversation>/.system_generated/logs/
	// transcript_full.jsonl (antigravity.go).
	FormatAntigravity = "antigravity-jsonl"
)

type decoded struct {
	entries []Entry
	key     string
	rewind  string
}

type format struct {
	line     func(r *reader, line []byte, off int64) (decoded, bool)
	doc      func(data []byte) []byte
	docExt   string
	tree     bool
	identity func(r io.Reader, name string) Identity
}

func (f format) isDoc(path string) bool {
	return f.doc != nil && (f.docExt == "" || strings.HasSuffix(path, f.docExt))
}

func lookupFormat(name string) (format, bool) {
	if name == "" {
		name = FormatClaude
	}
	switch name {
	case FormatClaude:
		return format{line: claudeLine}, true
	case FormatCodex:
		return format{line: codexLine, identity: codexIdentity}, true
	case FormatGemini:
		return format{line: geminiLine, doc: geminiDoc, docExt: ".json", identity: geminiIdentity}, true
	case FormatQwen:
		return format{line: qwenLine, identity: qwenIdentity}, true
	case FormatCopilot:
		return format{line: copilotLine, identity: copilotIdentity}, true
	case FormatAmp:
		return format{line: ampLine, doc: ampDoc}, true
	case FormatCursor:
		return format{line: cursorLine}, true
	case FormatPi:
		return format{line: piLine, tree: true}, true
	case FormatAntigravity:
		return format{line: agyLine}, true
	default:
		return format{}, false
	}
}

// IsTree reports whether the named format is a tree of entries, read whole
// with one branch followed, so the daemon tells its growth by size and time.
func IsTree(name string) bool {
	f, ok := lookupFormat(name)
	return ok && f.tree
}

// Known reports whether this build decodes the format a manifest names.
func Known(name string) bool {
	if name == FormatOpenCode {
		return true
	}
	if name == "" {
		return false
	}
	_, ok := lookupFormat(name)
	return ok
}

// IsDocument reports whether the file at path, in the named format, is one
// JSON document the harness rewrites whole rather than lines it appends. The
// daemon tells such a file grew by its size and time, since an offset into
// it means nothing.
func IsDocument(name, path string) bool {
	f, ok := lookupFormat(name)
	return ok && f.isDoc(path)
}

func dropRewound(out []Entry, rewind string) []Entry {
	for i := range out {
		if out[i].key == rewind {
			clear(out[i:])
			return out[:i]
		}
	}
	return out
}

func dropKey(out []Entry, key string) ([]Entry, int, cursorPos) {
	at, place := len(out), cursorPos{off: -1}
	if key == "" {
		return out, at, place
	}
	n := 0
	for i := range out {
		if out[i].key == key {
			if place.off < 0 {
				at, place = n, out[i].pos()
			}
			continue
		}
		out[n] = out[i]
		n++
	}
	clear(out[n:])
	return out[:n], at, place
}

//go:noinline
func offID(off int64, i int) string {
	return strconv.FormatInt(off, 36) + "-" + strconv.Itoa(i)
}

//go:noinline
func keyID(key, part string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(part))
	return "k" + strconv.FormatUint(h.Sum64(), 36)
}

const toolIDMax = 96

//go:noinline
func cleanToolID(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= toolIDMax && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == ':')
	}) < 0 {
		return s
	}
	return keyID("tool", s)
}

//go:noinline
func parseAt(s string) int64 {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

//go:noinline
func textEntry(role, kind, s string) (Entry, bool) {
	if strings.TrimSpace(s) == "" {
		return Entry{}, false
	}
	return Entry{Role: role, Kind: kind, raw: rawText(s)}, true
}

//go:noinline
func resultEntry(toolID, text string, failed bool) Entry {
	e := Entry{Role: RoleTool, Kind: KindToolResult, ToolID: cleanToolID(toolID), Status: StatusOK}
	if failed {
		e.Status = StatusError
	}
	e.Report = testReport(text)
	original := len(text)
	body := text
	if head, cut := headLines(text, ResultLines); failed && (cut || len(head) > TextMax) {
		body = FailureOutput(text)
	}
	text, cutLines := headLines(body, ResultLines)
	cutLines = cutLines || len(body) != original
	text, cutBytes := cutString(text, rawTextMax)
	if !failed && (cutLines || cutBytes || len(text) > TextMax) {
		e.OutputLines = new(lineCount(body))
	}
	e.raw = &rawEntry{text: text, textCut: cutLines || cutBytes}
	return e
}

type toolClass int

const (
	classOther toolClass = iota
	classEdit
	classWrite
	classTodos
	classPlan
	classPatch
)

type jobj map[string]any

//go:noinline
func parseObj(b []byte) (jobj, bool) {
	var v any
	if jsonx.Unmarshal(b, &v) != nil {
		return nil, false
	}
	return asObj(v), true
}

//go:noinline
func asObj(v any) jobj {
	m, _ := v.(map[string]any)
	return m
}

//go:noinline
func (o jobj) str(keys ...string) string {
	for _, k := range keys {
		if s, ok := o[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

//go:noinline
func (o jobj) obj(key string) jobj { return asObj(o[key]) }

//go:noinline
func (o jobj) list(key string) []any {
	l, _ := o[key].([]any)
	return l
}

//go:noinline
func args(v any) jobj {
	if s, ok := v.(string); ok {
		o, _ := parseObj([]byte(s))
		return o
	}
	return asObj(v)
}

//go:noinline
func command(a jobj) string {
	for _, k := range []string{"command", "cmd", "CommandLine"} {
		switch v := a[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case []any:
			argv := make([]string, 0, len(v))
			for _, x := range v {
				if s, ok := x.(string); ok {
					argv = append(argv, s)
				}
			}
			if len(argv) == 3 && (argv[1] == "-lc" || argv[1] == "-c") {
				return argv[2]
			}
			if len(argv) > 0 {
				return strings.Join(argv, " ")
			}
		}
	}
	return ""
}

//go:noinline
func commandLine(a jobj) string { return shellLine(a, true) }

func shellLine(a jobj, script bool) string {
	for _, k := range []string{"command", "cmd"} {
		v, ok := a[k].([]any)
		if !ok {
			continue
		}
		argv := make([]string, 0, len(v))
		for _, x := range v {
			if s, ok := x.(string); ok {
				argv = append(argv, s)
			}
		}
		if script && len(argv) == 3 && (argv[1] == "-lc" || argv[1] == "-c") || len(argv) == 0 {
			break
		}
		for i, w := range argv {
			argv[i] = shquote.Word(w)
		}
		return strings.Join(argv, " ")
	}
	return command(a)
}

//go:noinline
func fileOf(a jobj) string {
	return a.str("file_path", "absolute_path", "filePath", "path", "dir_path", "target_file", "relative_workspace_path", "Path")
}

//go:noinline
func targetOf(a jobj) string {
	if s := fileOf(a); s != "" {
		return s
	}
	if s := commandLine(a); s != "" {
		return s
	}
	return a.str("pattern", "url", "query", "search_term", "skill", "description", "objective", "prompt")
}

func callEntry(name, id string, class toolClass, a jobj) []Entry {
	raw := &rawEntry{}
	raw.tool, _ = cutString(oneLine(name), 4*toolMax)
	e := Entry{Role: RoleAssistant, Kind: KindToolCall, ToolID: cleanToolID(id), raw: raw}
	switch class {
	case classTodos:
		e.Kind = KindTodos
		raw.todos = todoItems(a["todos"])
		if raw.todos == nil {
			raw.todos = todoItems(a["plan"])
		}
		return []Entry{e}
	case classPlan:
		plan := planText(a["plan"])
		if plan == "" {
			break
		}
		e.Kind = KindPlan
		raw.plan, raw.textCut = cutString(plan, rawTextMax)
		return []Entry{e}
	case classEdit:
		old, nw := a.str("old_string", "old_str", "oldString", "Target"), a.str("new_string", "new_str", "newString", "Replacement")
		raw.diff = &diffSrc{file: fileOf(a), pairs: [][2]string{{old, nw}}}
	case classWrite:
		raw.diff = &diffSrc{file: fileOf(a), pairs: [][2]string{{"", a.str("content", "file_text", "Content")}}}
	case classPatch:
		patch := a.str("input")
		if patch == "" {
			patch = command(a)
		}
		if out := patchEntries(name, e.ToolID, patch); len(out) > 0 {
			return out
		}
	}
	raw.target, _ = cutString(oneLine(targetOf(a)), 4*targetMax)
	if ShellTool(name) {
		cmd := commandLine(a)
		raw.target, _ = cutString(oneLine(cmd), 4*targetMax)
		raw.command, raw.textCut = cutString(shellLine(a, false), longRawMax)
		raw.description = a.str("description")
	}
	e.Created = name == "create" || name == "create_file" || name == "str_replace_editor" && command(a) == "create"
	toolDetails(&e, name, a)
	raw.calls = AgentCallsOf(name, commandLine(a), a)
	return []Entry{e}
}

func patchEntries(name, id, patch string) []Entry {
	files := parseApplyPatch(patch)
	out := make([]Entry, 0, len(files))
	for _, f := range files {
		raw := &rawEntry{}
		raw.tool, _ = cutString(oneLine(name), 4*toolMax)
		raw.target, _ = cutString(oneLine(f.file), 4*targetMax)
		if len(f.pairs) > 0 {
			raw.diff = &diffSrc{file: f.file, pairs: f.pairs}
		}
		out = append(out, Entry{Role: RoleAssistant, Kind: KindToolCall, ToolID: id, Created: f.created, raw: raw})
	}
	return out
}

func planText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	var b strings.Builder
	for _, t := range todoItems(v) {
		b.WriteString("- ")
		b.WriteString(t.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

func todoItems(v any) []Todo {
	if s, ok := v.(string); ok {
		return markdownTodos(s)
	}
	items, _ := v.([]any)
	var out []Todo
	for _, it := range items[:min(len(items), todosMax)] {
		o := asObj(it)
		text, _ := cutString(oneLine(o.str("content", "description", "step", "title", "text")), 4*targetMax)
		status, _ := cutString(oneLine(o.str("status")), 4*toolMax)
		out = append(out, Todo{Text: text, Status: status})
	}
	return out
}

func markdownTodos(s string) []Todo {
	var out []Todo
	for rest := s; rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "-*0123456789. ")
		if len(line) < 4 || line[0] != '[' || line[2] != ']' {
			continue
		}
		status := "pending"
		switch line[1] {
		case 'x', 'X':
			status = "completed"
		case '~', '-', '>':
			status = "in_progress"
		}
		text, _ := cutString(strings.TrimSpace(line[3:]), 4*targetMax)
		out = append(out, Todo{Text: text, Status: status})
		if len(out) == todosMax {
			break
		}
	}
	return out
}

type filePatch struct {
	file    string
	created bool
	hunks   []ccPatch
	pairs   [][2]string
}

const patchFilesMax = 32

func parseUnified(s, fallback string) []filePatch {
	var out []filePatch
	var hunk *ccPatch
	oldLeft, newLeft := 0, 0
	for rest := s; rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		line = strings.TrimSuffix(line, "\r")
		if hunk != nil && (oldLeft > 0 || newLeft > 0) {
			op := byte(' ')
			if line != "" {
				op = line[0]
			}
			switch op {
			case '+':
				newLeft--
			case '-':
				oldLeft--
			case ' ':
				oldLeft--
				newLeft--
			default:
				if line == "" || line[0] != '\\' {
					hunk, oldLeft, newLeft = nil, 0, 0
				}
				continue
			}
			if len(hunk.Lines) < 4*DiffLinesMax {
				if line == "" {
					line = " "
				}
				hunk.Lines = append(hunk.Lines, line)
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "+++ "):
			if len(out) == patchFilesMax {
				return compactPatches(out)
			}
			out = append(out, filePatch{file: diffName(line[4:])})
			hunk = nil
		case strings.HasPrefix(line, "@@"):
			old, nw, ol, nl, ok := hunkHeader(line)
			if !ok {
				hunk = nil
				continue
			}
			if len(out) == 0 {
				out = append(out, filePatch{file: fallback})
			}
			cur := &out[len(out)-1]
			cur.hunks = append(cur.hunks, ccPatch{OldStart: old, NewStart: nw})
			hunk, oldLeft, newLeft = &cur.hunks[len(cur.hunks)-1], ol, nl
		}
	}
	return compactPatches(out)
}

func compactPatches(out []filePatch) []filePatch {
	n := 0
	for _, f := range out {
		if len(f.hunks) > 0 {
			out[n] = f
			n++
		}
	}
	return out[:n]
}

func diffName(s string) string {
	if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "a/") || strings.HasPrefix(s, "b/") {
		s = s[2:]
	}
	return s
}

func hunkHeader(line string) (old, nw, oldN, newN int, ok bool) {
	f := strings.Fields(line)
	if len(f) < 3 || len(f[1]) < 2 || len(f[2]) < 2 || f[1][0] != '-' || f[2][0] != '+' {
		return 0, 0, 0, 0, false
	}
	side := func(s string) (int, int, bool) {
		start, count, has := strings.Cut(s[1:], ",")
		a, err := strconv.Atoi(start)
		if err != nil || a < 0 {
			return 0, 0, false
		}
		if !has {
			return a, 1, true
		}
		n, err := strconv.Atoi(count)
		return a, n, err == nil && n >= 0 && n <= 1<<20
	}
	old, oldN, ok1 := side(f[1])
	nw, newN, ok2 := side(f[2])
	return old, nw, oldN, newN, ok1 && ok2
}

func parseApplyPatch(s string) []filePatch {
	var out []filePatch
	var cur *filePatch
	var old, nw strings.Builder
	var adding, inChunk bool
	flush := func() {
		if cur != nil && inChunk {
			cur.pairs = append(cur.pairs, [2]string{old.String(), nw.String()})
		}
		old.Reset()
		nw.Reset()
		inChunk = false
	}
	start := func(name string, add bool) {
		flush()
		if len(out) == patchFilesMax {
			cur = nil
			return
		}
		out = append(out, filePatch{file: strings.TrimSpace(name), created: add})
		cur, adding = &out[len(out)-1], add
		inChunk = add
	}
	for rest := s; rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, "*** Update File: "):
			start(line[len("*** Update File: "):], false)
		case strings.HasPrefix(line, "*** Add File: "):
			start(line[len("*** Add File: "):], true)
		case strings.HasPrefix(line, "*** Delete File: "):
			start(line[len("*** Delete File: "):], false)
		case strings.HasPrefix(line, "*** Move to: "):
			if cur != nil {
				cur.file = strings.TrimSpace(line[len("*** Move to: "):])
			}
		case strings.HasPrefix(line, "***"):
		case cur == nil:
		case strings.HasPrefix(line, "@@"):
			if !adding {
				flush()
				inChunk = true
			}
		case line == "":
		default:
			if old.Len()+nw.Len() > rawTextMax*4 {
				continue
			}
			inChunk = true
			text := line[1:] + "\n"
			switch line[0] {
			case '+':
				nw.WriteString(text)
			case '-':
				old.WriteString(text)
			case ' ':
				old.WriteString(text)
				nw.WriteString(text)
			}
		}
	}
	flush()
	return out
}

func itoa(i int) string { return strconv.Itoa(i) }
