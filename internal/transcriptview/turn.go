package transcriptview

import (
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

// Action is what a tool call did, as a turn's summary counts it. The order
// is the summary's: an edit is named first, then a command, a read, a search,
// and any other tool last.
type Action int

// Actions, in the summary's order.
const (
	ActionEdit Action = iota
	ActionCommand
	ActionRead
	ActionSearch
	ActionWeb
	ActionWait
	ActionQuestion
	ActionHelper
	ActionOther
	ActionPicture
	ActionMail
	ActionLimit
	ActionSummary
	ActionError
	ActionThinking
	ActionTodos
	ActionPlan
	ActionCreate
	// NumActions is how many actions there are.
	NumActions
)

// ToolAction is the action of a call to tool. edit says the call carries a
// diff, which makes it an edit whatever its name.
func ToolAction(tool string, edit bool) Action {
	return toolAction(tool, edit, false)
}

func toolAction(tool string, edit, cockpit bool) Action {
	if edit {
		return ActionEdit
	}
	if !cockpit && ShellTool(tool) {
		return ActionCommand
	}
	name := strings.ToLower(tool)
	switch name {
	case "edit", "multiedit", "write", "notebookedit",
		"apply_patch", "replace", "write_file", "edit_file", "search_replace", "create", "str_replace":
		return ActionEdit
	case "bash", "shell", "exec_command", "local_shell", "run_shell_command", "run_terminal_cmd", "powershell":
		return ActionCommand
	case "read", "ls", "notebookread",
		"read_file", "read_many_files", "list_directory", "view", "view_image":
		return ActionRead
	case "grep", "glob",
		"grep_search", "search_file_content":
		return ActionSearch
	}
	if cockpit {
		switch name {
		case "websearch", "web_search", "google_web_search":
			return ActionSearch
		}
		return ActionOther
	}
	switch name {
	case "create_file", "strreplace", "smart_edit":
		return ActionEdit
	case "file_search", "codebase_search":
		return ActionSearch
	case "websearch", "web_search", "google_web_search", "search_web", "webfetch", "web_fetch", "read_web_page", "read_url_content", "fetch", "open_page":
		return ActionWeb
	case "wait", "wait_agent", "wait_for_agent", "wait_for_agents", "wait_for_task", "taskoutput", "sleep":
		return ActionWait
	case "askuserquestion", "ask_user", "ask_user_question", "question", "request_user_input", "request_user_input_async":
		return ActionQuestion
	case "agent", "task", "spawn_agent", "subagent", "invoke_subagent":
		return ActionHelper
	}
	return ActionOther
}

// Step is what the turn fold reads of one entry. A client builds it from the
// entry it holds.
type Step struct {
	Role, Kind, Tool, Status string
	Target, Output           string
	TestRun                  bool
	Passed                   int
	Truncated                bool
	// Text is read only to tell a user entry that marks an interrupt from a
	// prompt.
	Text string
	// Edit says the call carries a diff.
	Edit bool
	// Image says the entry is an image. An image the person pasted is part
	// of the prompt it came with, not a prompt of its own.
	Image bool
	// Chart says the step is a chart that the client draws. It is a result
	// and not a step of the work, so it is not counted and never hides.
	Chart bool
	At    int64
}

func (s *Step) interrupted() bool {
	return Interrupt(s.Role, s.Kind, s.Text)
}

// Interrupt reports whether an entry marks where the person stopped the
// agent: an interrupt entry, or, from a daemon older than that kind, the text
// Claude Code writes for it as the person's words.
func Interrupt(role, kind, text string) bool {
	return kind == KindInterrupt || role == RoleUser && kind == KindText && InterruptText(text)
}

func (s *Step) prompt() bool {
	return s.Role == RoleUser && s.Kind == KindText && !s.Chart && !s.Image && !s.interrupted()
}

// Turn is a run of steps: a prompt and the work after it.
type Turn struct {
	cockpit bool
	// Start and End bound the turn's steps, steps[Start:End]. Start is the
	// prompt, or the first step for a thread that starts inside a turn.
	Start, End int
	// Answer is the final answer, the last assistant text, -1 for none.
	Answer int
	// Finished says the work is over: a later prompt exists, or the agent
	// rests and the turn ends on its answer.
	Finished bool
	// Failed counts the failed calls and the errors. Interrupted says the
	// person stopped the turn, and Declined counts the calls they declined.
	Failed      int
	Interrupted bool
	Declined    int
	// FixedBy links a failed step index to the first successful retry in this turn.
	FixedBy map[int]int
	// Counts are distinct targets. Calls includes repeated work.
	Calls    [NumActions]int
	Counts   [NumActions]int
	Thoughts int
	// ChangedFiles counts successful edits by path. Passed is the count
	// from the last test run, so a retry cannot inflate the total.
	ChangedFiles, Passed int
	// StartAt and EndAt are the times of the first and the last step, in
	// Unix milliseconds, 0 when a step has none.
	StartAt, EndAt int64
}

// Folds reports whether the turn folds when the person has not opened or
// closed it: it is finished, no failure remains, and it has work to fold.
func (t *Turn) Folds() bool {
	return t.Finished && t.Failed == len(t.FixedBy) && !t.Interrupted && t.Declined == 0 && t.Work() > 0
}

// Work is how many tool calls and thoughts the turn holds.
func (t *Turn) Work() int {
	n := t.Thoughts
	for a, c := range t.Counts {
		n += max(c, t.Calls[a])
	}
	return n
}

// Hidden reports whether a folded turn hides step i: its prompt, its final
// answer and a plan stay, every other step hides.
func (t *Turn) Hidden(steps []Step, i int) bool {
	s := &steps[i]
	if t.cockpit {
		return i != t.Answer && !(i == t.Start && s.prompt()) && s.Kind != KindPlan && !s.Chart && !(s.Role == RoleUser && s.Image)
	}
	switch s.Kind {
	case KindPlan, KindError, KindCompact, KindLimit, KindHelper:
		return false
	case KindToolCall:
		action := ToolAction(s.Tool, s.Edit)
		if action == ActionQuestion || action == ActionHelper && s.Status == StatusRunning {
			return false
		}
	}
	return i != t.Answer && !(i == t.Start && s.prompt()) && !s.Chart && !s.Image
}

// Turns splits steps into turns. resting says the agent is not working, so
// the last turn is finished once it ends on an answer.
func Turns(steps []Step, resting bool) []Turn {
	return turns(steps, resting, false)
}

// CockpitTurns groups calls and folds steps as the desktop thread displays them.
func CockpitTurns(steps []Step, resting bool) []Turn {
	return turns(steps, resting, true)
}

func turns(steps []Step, resting, cockpit bool) []Turn {
	var out []Turn
	for i := 0; i < len(steps); {
		t := Turn{Start: i, Answer: -1, cockpit: cockpit}
		type target struct {
			action Action
			name   string
		}
		seen := map[target]bool{}
		j := i
		for ; j < len(steps) && (j == i || !steps[j].prompt()); j++ {
			s := &steps[j]
			if s.At > 0 {
				if t.StartAt == 0 {
					t.StartAt = s.At
				}
				t.EndAt = s.At
			}
			switch {
			case s.interrupted():
				t.Interrupted = true
			case s.Kind == KindError || s.Kind == KindLimit:
				if cockpit && s.Kind == KindError || j+1 == len(steps) || steps[j+1].prompt() {
					t.Failed++
				}
			case s.Kind == KindThinking:
				t.Thoughts++
			case s.Chart:
			case s.Kind == KindToolCall:
				a := toolAction(s.Tool, s.Edit, cockpit)
				t.Calls[a]++
				key := target{a, s.Target}
				changed, known := seen[key]
				if s.Target == "" || s.Truncated || !known {
					t.Counts[a]++
					seen[key] = changed
				}
				if a == ActionEdit && s.Status == StatusOK && s.Target != "" && !s.Truncated && !changed {
					t.ChangedFiles++
					seen[key] = true
				}
				if a == ActionCommand && s.TestRun {
					t.Passed = 0
					if s.Status == StatusOK {
						t.Passed = s.Passed
					}
				}
				switch s.Status {
				case StatusError:
					t.Failed++
				case StatusDeclined:
					t.Declined++
				}
			case s.Kind == KindText && s.Role == RoleAssistant:
				t.Answer = j
			}
		}
		t.End = j
		if t.Failed > 0 {
			t.linkRetries(steps)
		}
		if j < len(steps) {
			t.Finished = true
		} else if resting {
			last := j - 1
			for last > i && steps[last].Kind == KindToolResult {
				last--
			}
			s := &steps[last]
			t.Finished = last > i && (t.Answer == last || s.interrupted() || s.Kind == KindToolCall && s.Status == StatusDeclined)
		}
		out = append(out, t)
		i = j
	}
	return out
}

// Summary is the sentence that stands for a folded turn's work, such as
// "Changed 3 files, ran 4 commands and read 6 files (1 failed)". Up to three
// actions are named, by the order of Action. With more, two are named and
// the rest are "N other actions". A turn of thinking alone says so.
func (t *Turn) Summary() string {
	type part struct {
		a Action
		n int
	}
	var parts []part
	for a, n := range t.Counts {
		if n > 0 {
			parts = append(parts, part{Action(a), n})
		}
	}
	var words []string
	if len(parts) > 3 {
		rest := 0
		for _, p := range parts[2:] {
			rest += p.n
		}
		for _, p := range parts[:2] {
			words = append(words, t.actionWords(p.a, p.n))
		}
		words = append(words, plural.CountAs(rest, "other action", "other actions"))
	} else {
		for _, p := range parts {
			words = append(words, t.actionWords(p.a, p.n))
		}
	}
	var s string
	switch len(words) {
	case 0:
		if t.Thoughts == 0 {
			s = "No actions"
		} else {
			s = "Thought " + times(t.Thoughts)
		}
	case 1:
		s = words[0]
	default:
		s = strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	switch {
	case t.Failed > 0:
		s += " (" + t.FailureWords() + ")"
	case t.Interrupted:
		s += " (stopped)"
	case t.Declined > 0:
		s += " (declined)"
	}
	return s
}

func (t *Turn) actionWords(a Action, n int) string {
	switch a {
	case ActionEdit:
		if t.cockpit {
			return "edited " + plural.CountAs(n, "file", "files")
		}
		words := "changed " + plural.CountAs(n, "file", "files")
		if t.Calls[a] > n {
			words += ", " + plural.CountAs(t.Calls[a], "edit", "edits")
		}
		return words
	case ActionCommand:
		words := "ran " + plural.CountAs(n, "command", "commands")
		if t.Calls[a] > n {
			words += ", " + plural.CountAs(t.Calls[a], "run", "runs")
		}
		return words
	case ActionRead:
		return "read " + plural.CountAs(n, "file", "files")
	case ActionSearch:
		return "searched " + times(n)
	case ActionWeb:
		return "used the web " + times(n)
	case ActionWait:
		return "waited " + times(n)
	case ActionQuestion:
		return "asked " + plural.CountAs(n, "question", "questions")
	case ActionHelper:
		return "started " + plural.CountAs(n, "helper", "helpers")
	}
	return "used " + plural.CountAs(n, "tool", "tools")
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return strconv.Itoa(n) + " times"
}

// Span is how long the turn took, as "42s", "3m 12s" or "1h 5m", "" when the
// steps carry no times.
func (t *Turn) Span() string {
	return Duration(t.StartAt, t.EndAt)
}

// ThoughtFor is how long the agent thought before thinking step i, as Span
// says it: from the step before it. It is "" when a time is missing, and for
// a thought right after another, which the first one's time covers.
func ThoughtFor(steps []Step, i int) string {
	if i <= 0 || i >= len(steps) || steps[i].Kind != KindThinking || steps[i-1].Kind == KindThinking {
		return ""
	}
	return Duration(steps[i-1].At, steps[i].At)
}

// Duration says the time from one Unix millisecond to another as Span does,
// "" when it is under a second or a time is missing.
func Duration(from, to int64) string {
	if from <= 0 || to-from < 1000 {
		return ""
	}
	sec := (to - from) / 1000
	switch {
	case sec < 60:
		return strconv.FormatInt(sec, 10) + "s"
	case sec < 3600:
		return strconv.FormatInt(sec/60, 10) + "m " + strconv.FormatInt(sec%60, 10) + "s"
	}
	return strconv.FormatInt(sec/3600, 10) + "h " + strconv.FormatInt(sec%3600/60, 10) + "m"
}

// FoldStep projects a call and its result onto the data needed by Turns.
func FoldStep(e, result *Entry) Step {
	s := Step{Role: e.Role, Kind: e.Kind, Tool: e.Tool, Target: e.Target, Text: e.Text, Status: e.Status, At: e.At, Image: e.Image != nil, Edit: e.Diff != nil, Truncated: e.Truncated}
	if e.Diff != nil && e.Diff.File != "" {
		s.Target = e.Diff.File
	}
	if ShellTool(e.Tool) {
		s.Target = e.ExactCommand()
	}
	if result != nil {
		s.Output = result.Text
		if result.Diff != nil && e.Diff == nil {
			s.Edit = true
			if result.Diff.File != "" {
				s.Target = result.Diff.File
			}
		}
		if ShellTool(e.Tool) {
			if runner := testRunner(s.Target); runner != "" {
				s.TestRun = true
				if report := commandReport(runner, result); report != nil && report.Failed == 0 {
					s.Passed = report.Passed
				}
			}
		}
		if result.Status != "" {
			s.Status = result.Status
		}
	}
	return s
}

func (t *Turn) linkRetries(steps []Step) {
	commands, tests := map[string]int{}, map[string]int{}
	for i := t.End - 1; i >= t.Start; i-- {
		s := &steps[i]
		if s.Kind != KindToolCall || ToolAction(s.Tool, s.Edit) != ActionCommand || s.Target == "" || s.Truncated {
			continue
		}
		switch s.Status {
		case StatusOK:
			commands[s.Target] = i
			for _, name := range reportedTests(s, false) {
				tests[name] = i
			}
		case StatusError:
			fix := commands[s.Target]
			names := reportedTests(s, true)
			if len(names) > 0 {
				last := 0
				for _, name := range names {
					if tests[name] == 0 {
						last = 0
						break
					}
					last = max(last, tests[name])
				}
				if last > 0 && (fix == 0 || last < fix) {
					fix = last
				}
			}
			if fix > 0 {
				if t.FixedBy == nil {
					t.FixedBy = map[int]int{}
				}
				t.FixedBy[i] = fix
			}
		}
	}
}

// FailureWords describes unresolved calls and successful retries.
func (t *Turn) FailureWords() string {
	if t.Failed == 0 {
		return ""
	}
	if len(t.FixedBy) == 0 {
		return itoa(t.Failed) + " failed"
	}
	s := itoa(len(t.FixedBy)) + " failed, then fixed"
	if n := t.Failed - len(t.FixedBy); n > 0 {
		s += ", " + itoa(n) + " still failed"
	}
	return s
}

// TurnParts returns the time label and the result. For an active turn now
// is Unix milliseconds, or zero to use the last recorded time.
func TurnParts(t *Turn, now int64) (label, result string) {
	label, end := "Working", max(now, t.EndAt)
	if t.Finished || t.Interrupted {
		label, end = "Worked", t.EndAt
	}
	if t.StartAt > 0 && end-t.StartAt >= 1000 {
		sec := (end - t.StartAt) / 1000
		switch {
		case sec < 60:
			label += " " + strconv.FormatInt(sec, 10) + " s"
		case sec < 3600:
			label += " " + strconv.FormatInt(sec/60, 10) + " min"
		default:
			label += " " + strconv.FormatInt(sec/3600, 10) + " h"
			if minutes := sec / 60 % 60; minutes > 0 {
				label += " " + strconv.FormatInt(minutes, 10) + " min"
			}
		}
	}
	var parts []string
	if t.Finished || t.Interrupted {
		if t.ChangedFiles > 0 {
			parts = append(parts, plural.Count(t.ChangedFiles, "file"))
		}
		if t.Passed > 0 {
			parts = append(parts, plural.Count(t.Passed, "test")+plural.Word(t.Passed, " passes", " pass"))
		}
	}
	if len(parts) == 0 && t.Work() > 0 {
		parts = append(parts, plural.Count(t.Work(), "step"))
	}
	if failed := t.FailureWords(); failed != "" {
		parts = append(parts, failed)
	}
	if t.Interrupted {
		parts = append(parts, "stopped")
	}
	if t.Declined > 0 {
		parts = append(parts, itoa(t.Declined)+" declined")
	}
	return label, strings.Join(parts, ", ")
}
