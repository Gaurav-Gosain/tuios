package transcriptview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rec = map[string]any

func recordFile(t *testing.T, recs ...rec) string {
	t.Helper()
	var b strings.Builder
	for _, r := range recs {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(line, '\n'))
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func ccUser(id, text string) rec {
	return rec{"type": "user", "uuid": id, "timestamp": "2026-12-23T10:00:00Z", "message": rec{"role": "user", "content": text}}
}

func ccSays(id, stop, text string) rec {
	return rec{"type": "assistant", "timestamp": "2026-12-23T10:00:05Z", "message": rec{"id": id, "stop_reason": stop, "content": []any{rec{"type": "text", "text": text}}}}
}

func ccTool(id string) rec {
	return rec{"type": "assistant", "message": rec{"id": id, "stop_reason": "tool_use", "content": []any{rec{"type": "tool_use", "id": "t" + id, "name": "Bash", "input": rec{"command": "make"}}}}}
}

func codexItemRec(typ string, payload rec) rec {
	return rec{"timestamp": "2026-12-23T10:00:00Z", "type": typ, "payload": payload}
}

func codexSays(role, phase, text string) rec {
	p := rec{"type": "message", "role": role, "id": "id-" + text, "content": []any{rec{"type": "output_text", "text": text}}}
	if phase != "" {
		p["phase"] = phase
	}
	return codexItemRec("response_item", p)
}

func agyStep(n int, typ, content string, tools bool) rec {
	r := rec{"step_index": n, "type": typ, "status": "DONE", "created_at": "2026-12-23T10:00:00Z", "content": content}
	if tools {
		r["tool_calls"] = []any{rec{"name": "run_command", "args": rec{"CommandLine": "make"}}}
	}
	return r
}

func all([]Question) bool { return false }

// TestTheRecordJoinsQuestionAndAnswer: only the order of the record says which
// answer belongs to which question, and how each turn ended.
//
// Negative control: with answered reduced to "has text", the open turns with a
// progress message are given as answers.
func TestTheRecordJoinsQuestionAndAnswer(t *testing.T) {
	stop := rec{"type": "user", "uuid": "x", "message": rec{"content": []any{rec{"type": "text", "text": "[Request interrupted by user]"}}}}
	compact := rec{"type": "system", "subtype": "compact_boundary", "uuid": "c1", "timestamp": "2026-12-23T10:00:09Z"}
	summary := rec{"type": "user", "uuid": "c2", "isCompactSummary": true, "message": rec{"content": "This session is being continued"}}
	noStop := rec{"type": "assistant", "message": rec{"id": "m", "content": []any{rec{"type": "text", "text": "maybe"}}}}
	apiError := ccSays("m", "stop_sequence", "API Error: 500")
	apiError["isApiErrorMessage"] = true
	for name, c := range map[string]struct {
		format string
		recs   []rec
		want   string
	}{
		"claude: two answers":                       {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "end_turn", "yes"), ccUser("b", "B"), ccSays("2", "end_turn", "no")}, "a A answered yes; b B answered no"},
		"claude: progress, a tool, then the answer": {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "tool_use", "Checking."), ccTool("1"), ccSays("2", "end_turn", "done")}, "a A answered done"},
		"claude: progress is open":                  {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "tool_use", "Checking.")}, "a A open "},
		"claude: an old build has no stop reason":   {FormatClaude, []rec{ccUser("a", "A"), noStop}, "a A open "},
		"claude: and says when the turn ended":      {FormatClaude, []rec{ccUser("a", "A"), noStop, {"type": "system", "subtype": "turn_duration"}}, "a A answered maybe"},
		"claude: work after an answer opens it":     {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "end_turn", "done"), ccTool("2")}, "a A open "},
		"claude: a person stopped it":               {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "tool_use", "Checking."), stop, ccUser("b", "B"), ccSays("2", "end_turn", "ok")}, "a A stopped ; b B answered ok"},
		"claude: a compaction broke it off":         {FormatClaude, []rec{ccUser("a", "A"), ccTool("1"), compact, summary, ccSays("2", "end_turn", "done")}, "a A compacted ; c1 A answered done"},
		"claude: a compaction at rest":              {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "end_turn", "done"), compact, summary, ccUser("b", "B")}, "a A answered done; b B open "},
		"claude: a failed request":                  {FormatClaude, []rec{ccUser("a", "A"), apiError, ccUser("b", "B")}, "a A failed ; b B open "},
		"claude: two questions in one turn":         {FormatClaude, []rec{ccUser("a", "A"), ccUser("b", "B"), ccSays("1", "end_turn", "both")}, "a,b A / B answered both"},
		"claude: a command of the client":           {FormatClaude, []rec{ccUser("a", "A"), ccSays("1", "end_turn", "done"), ccUser("m", "<command-name>/model</command-name>"), ccUser("n", "<local-command-stdout>ok</local-command-stdout>")}, "a A answered done"},
		"claude: a command that asks":               {FormatClaude, []rec{ccUser("m", "<command-message>fix</command-message>\n<command-name>/fix</command-name>\n<command-args>it</command-args>"), ccSays("1", "end_turn", "done")}, "m /fix it answered done"},
		"codex: commentary, then the answer":        {FormatCodex, []rec{codexSays("user", "", "A"), codexSays("assistant", "commentary", "Checking."), codexSays("assistant", "final_answer", "done")}, "id-A A answered done"},
		"codex: commentary only":                    {FormatCodex, []rec{codexSays("user", "", "A"), codexSays("assistant", "commentary", "Checking."), codexItemRec("event_msg", rec{"type": "task_complete"})}, "id-A A no-message "},
		"codex: no phase":                           {FormatCodex, []rec{codexSays("user", "", "A"), codexSays("assistant", "", "one"), codexSays("assistant", "", "two"), codexItemRec("event_msg", rec{"type": "task_complete"})}, "id-A A answered two"},
		"codex: a person stopped it":                {FormatCodex, []rec{codexSays("user", "", "A"), codexItemRec("event_msg", rec{"type": "turn_aborted", "reason": "interrupted"})}, "id-A A stopped "},
		"codex: a compaction":                       {FormatCodex, []rec{codexSays("user", "", "A"), codexSays("assistant", "commentary", "Checking."), codexItemRec("compacted", rec{}), codexSays("assistant", "final_answer", "done")}, "id-A A compacted ; * A answered done"},
		"antigravity: a tool, then the answer":      {FormatAntigravity, []rec{agyStep(0, "USER_INPUT", "<USER_REQUEST>\nA\n</USER_REQUEST>", false), agyStep(1, "PLANNER_RESPONSE", "I will run it.", true), agyStep(2, "GENERIC", "ok", false), agyStep(3, "PLANNER_RESPONSE", "done", false)}, "step-0 A answered done"},
		"antigravity: open":                         {FormatAntigravity, []rec{agyStep(0, "USER_INPUT", "A", false), agyStep(1, "PLANNER_RESPONSE", "I will run it.", true)}, "step-0 A open "},
	} {
		t.Run(name, func(t *testing.T) {
			qs, whole, err := ReadQuestions(recordFile(t, c.recs...), Options{Format: c.format}, all)
			if err != nil || !whole {
				t.Fatalf("whole %v, %v", whole, err)
			}
			var got []string
			for i, q := range qs {
				keys := strings.Join(q.Keys, ",")
				if want := strings.Split(c.want, "; "); i < len(want) && strings.HasPrefix(want[i], "* ") {
					keys = "*"
				}
				end := q.End
				if end == "" {
					end = "open"
				}
				got = append(got, keys+" "+q.Text+" "+end+" "+q.Answer)
			}
			if g := strings.Join(got, "; "); g != c.want {
				t.Errorf("got  %q\nwant %q", g, c.want)
			}
		})
	}
}

// TestALongAnswerIsWhole: a long answer is whole, and one past the bound keeps
// its end and says how much is left out. A long question keeps its start.
func TestALongAnswerIsWhole(t *testing.T) {
	read := func(q, a string) Question {
		qs, _, err := ReadQuestions(recordFile(t, ccUser("a", q), ccSays("1", "end_turn", a)), Options{Format: FormatClaude}, all)
		if err != nil || len(qs) != 1 {
			t.Fatalf("%d questions, %v", len(qs), err)
		}
		return qs[0]
	}
	long := "BEGIN" + strings.Repeat("a", 100_000) + "END"
	if q := read("START"+strings.Repeat("q", 50_000), long); q.Answer != long || q.CutFront != 0 || !strings.HasPrefix(q.Text, "START") || len(q.Text) > 300 {
		t.Errorf("the answer has %d bytes and %d cut, the question %d", len(q.Answer), q.CutFront, len(q.Text))
	}
	huge := "BEGIN" + strings.Repeat("a", LongTextMax) + "END"
	if q := read("A", huge); !strings.HasSuffix(q.Answer, "END") || len(q.Answer)+q.CutFront != len(huge) {
		t.Errorf("the answer has %d bytes and %d cut", len(q.Answer), q.CutFront)
	}
}

// TestTheSearchStopsWhenItHasEnough: the last answer of a large file is found
// in the first part that is read.
func TestTheSearchStopsWhenItHasEnough(t *testing.T) {
	var recs []rec
	for range 40 {
		recs = append(recs, ccUser("old", "old"), ccSays("1", "end_turn", strings.Repeat("a", 100_000)))
	}
	recs = append(recs, ccUser("a", "A"), ccSays("2", "end_turn", "last"))
	calls := 0
	qs, whole, err := ReadQuestions(recordFile(t, recs...), Options{Format: FormatClaude}, func(qs []Question) bool {
		calls++
		return len(qs) > 0 && qs[len(qs)-1].End == EndAnswered
	})
	if err != nil || whole || calls != 1 || qs[len(qs)-1].Answer != "last" {
		t.Errorf("%d calls, whole %v, %v", calls, whole, err)
	}
}
