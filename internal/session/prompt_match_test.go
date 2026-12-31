package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestPromptRecordBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, key, text      string
		offset, stamp        int64
		positioned, protocol bool
		want                 int
	}{
		{"before", "other", "run tests", 9, 1100, true, false, -1},
		{"collision", "q1", "run tests", 9, 1100, true, false, -1},
		{"stale append", "other", "run tests", 10, 999, true, false, -1},
		{"stale ID", "q1", "run tests", 10, 999, true, false, -1},
		{"after", "other", "run tests", 10, 1100, true, false, 0},
		{"no key", "", "run tests", 10, 1100, true, false, 0},
		{"no time", "", "run tests", 10, 0, true, false, 0},
		{"single", "other", "run tests", 0, 1100, false, false, 0},
		{"no time or position", "", "run tests", 0, 0, false, false, -1},
		{"single stale", "", "run tests", 0, 999, false, false, -1},
		{"short file", "q1", "run", 10, 1100, true, false, -1},
		{"short protocol", "other", "run", 0, 1100, false, true, -1},
		{"ellipsis", "other", "run...", 0, 1100, false, true, -1},
		{"protocol", "other", "run tests", 0, 1100, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sentPrompt{ID: "q1", Words: "run tests", First: "run tests", At: time.UnixMilli(1200).UnixNano()}
			if tc.positioned {
				p.Position = promptPosition{Path: "log", Offset: 10}
			}
			a := transcriptview.Ask{Key: tc.key, Text: tc.text, Offset: tc.offset, At: tc.stamp}
			turns := []ReadAgentTurn{{path: "log", asks: []transcriptview.Ask{a}}}
			if got := answeringTurn([]sentPrompt{p}, p.ID, turns, tc.protocol); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestPromptRecordedQuestions(t *testing.T) {
	for _, tc := range []struct {
		dir, file, harness, format string
		count                      int
	}{
		{"../../e2e/tui/testdata/transcript", "claude-session", "claude-code", transcriptview.FormatClaude, 1},
		{"../../e2e/tui/testdata/transcript", "claude-stops", "claude-code", transcriptview.FormatClaude, 2},
		{"../../e2e/tui/testdata/transcript", "cockpit-auth", "claude-code", transcriptview.FormatClaude, 1},
		{"../../e2e/tui/testdata/transcript", "cockpit-frame-a", "claude-code", transcriptview.FormatClaude, 1},
		{"../transcriptview/testdata", "codex-legacy", "codex", transcriptview.FormatCodex, 1},
		{"../transcriptview/testdata", "codex-long-meta", "codex", transcriptview.FormatCodex, 1},
		{"../transcriptview/testdata", "codex-rollout", "codex", transcriptview.FormatCodex, 1},
		{"../transcriptview/testdata", "antigravity", "antigravity", transcriptview.FormatAntigravity, 2},
	} {
		t.Run(tc.file, func(t *testing.T) {
			file := conversationFile{path: filepath.Join(tc.dir, tc.file+".jsonl"), harness: tc.harness, format: tc.format}
			turns, _, err := file.read(func([]ReadAgentTurn) bool { return false })
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for i, tr := range turns {
				if len(tr.asks) != 1 {
					continue
				}
				n++
				a := tr.asks[0]
				p := sentPrompt{ID: "q1", At: max(1, time.UnixMilli(a.At-1).UnixNano()), Words: promptWords(a.Text)}
				for _, pos := range []promptPosition{{}, {Path: file.path, Offset: a.Offset}} {
					p.Position = pos
					if got := answeringTurn([]sentPrompt{p}, p.ID, turns, false); got != i {
						t.Errorf("position %+v: got %d, want %d", pos, got, i)
					}
				}
			}
			if n != tc.count {
				t.Errorf("checked %d questions, want %d", n, tc.count)
			}
		})
	}
}

func TestPromptAnswerCandidates(t *testing.T) {
	for _, mode := range []string{"no-id", "stale", "prefix", "pre-existing-key", "no-position", "two-candidates", "two-without-position"} {
		t.Run(mode, func(t *testing.T) {
			d, _, s, _, _, w := queueFixture(t)
			reportAs(t, s, w, AgentStateWorking, "claude-code")
			if mode == "prefix" {
				d.markProtocolPane(w, "acp")
				id := d.notePrompt(s, w, "run tests")
				tr := ReadAgentTurn{Key: "different", Question: "run", Answer: "wrong", End: "answered", AskedAt: time.Now().UnixMilli()}
				tr.joinSelf()
				d.protoTurns.add(w, tr)
				got := d.promptAnswer(s, id, waitForAnswer)
				if len(got.Turns) > 0 {
					t.Errorf("shorter question returned %q", got.Turns[0].Answer)
				}
				return
			}
			path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", "")
			join := func() {
				if err := s.JoinAgentTranscriptAs(w, "claude-code", "claude-code-jsonl", path, true); err != nil {
					t.Fatal(err)
				}
			}
			add := func(key, answer string, at time.Time) {
				body := ccRecord(t, key, "same", answer)
				body = strings.ReplaceAll(body, "2026-12-23T10:00:00Z", at.UTC().Format(time.RFC3339Nano))
				body = strings.ReplaceAll(body, "2026-12-23T10:00:05Z", at.Add(time.Second).UTC().Format(time.RFC3339Nano))
				f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.WriteString(body); err != nil {
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "pre-existing-key" {
				add("q1-collision", "wrong", time.Now().Add(-time.Hour))
			}
			unpositioned := mode == "no-position" || mode == "two-without-position"
			if !unpositioned {
				join()
			}
			id := d.notePrompt(s, w, "same")
			if mode == "pre-existing-key" {
				d.queue.sent.update(id, func(p *sentPrompt) { p.ID = "q1-collision" })
				id = "q1-collision"
			}
			if unpositioned {
				join()
			}
			if mode == "stale" {
				add("old", "wrong", time.Now().Add(-time.Hour))
			}
			if mode == "two-candidates" || mode == "two-without-position" {
				add("other", "wrong", time.Now())
			}
			key := "new"
			if mode == "no-id" {
				key = ""
			}
			add(key, "right", time.Now())
			got := d.promptAnswer(s, id, waitForAnswer)
			if mode == "two-candidates" || mode == "two-without-position" {
				if got.Prompt.Status != PromptAnswerUnknown || len(got.Turns) != 0 || got.Open != nil {
					t.Errorf("ambiguous answer: %+v", got)
				}
			} else if len(got.Turns) != 1 || got.Turns[0].Answer != "right" {
				t.Errorf("missing or wrong answer: %+v", got)
			}
		})
	}
}

func TestLinkedQueueSavesPositionAtSubmission(t *testing.T) {
	d, s, _, w, _, out := startQueueClaudeStandIn(t, "stty raw -echo\n"+proofClaudeBox+"cat > \"$out\"\n")
	reportAs(t, s, w, AgentStateWorking, "claude-code")
	link := dialLink(t, d.manager.SocketPath())
	id := result(t, callP(link, t, "queue-prompt", map[string]any{"session": "work", "window": w, "text": "same"}))["id"].(string)
	old := strings.ReplaceAll(ccRecord(t, id, "same", "old"), "2026-12-23T10:00:00Z", time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano))
	joinRecord(t, s, w, "claude-code", "claude-code-jsonl", convA, old)
	reportAs(t, s, w, AgentStateDone, "claude-code")
	eventually(t, "linked submission", 5*time.Second, func() bool {
		b, _ := os.ReadFile(out)
		return strings.HasSuffix(string(b), "\r")
	})
	p, _ := d.queue.sent.get(id)
	if p.Position.Path == "" || p.Position.Offset != int64(len(old)) {
		t.Fatalf("wrong position %+v", p.Position)
	}
	read := func() []map[string]any {
		return readTurns(t, callP(link, t, "read-agent", map[string]any{"session": "work", "answer_to": id}))
	}
	if rows := read(); len(rows) != 0 {
		t.Fatalf("returned old turn %v", rows)
	}
	f, err := os.OpenFile(p.Position.Path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(strings.ReplaceAll(ccRecord(t, "fresh", "same", "new"), "2026-12-23T10:00:00Z", time.Now().UTC().Format(time.RFC3339Nano)))
	if e := f.Close(); err != nil || e != nil {
		t.Fatal(err, e)
	}
	if rows := read(); len(rows) != 1 || rows[0]["answer"] != "new" {
		t.Fatalf("missing fresh turn %v", rows)
	}
}

func TestPromptLongQuestion(t *testing.T) {
	prefix := strings.Repeat("a", sentWordsMax)
	var sent sentPrompts
	sent.add(sentPrompt{ID: "q1"})
	sent.typingAt("q1", prefix+"b", time.UnixMilli(1), promptPosition{})
	for _, tc := range []struct {
		text string
		cut  bool
		want int
	}{
		{prefix, false, -1}, {prefix, true, -1}, {prefix + "c", false, -1}, {prefix + "b", false, 0},
	} {
		turns := []ReadAgentTurn{{asks: []transcriptview.Ask{{Text: tc.text, Cut: tc.cut}}}}
		if got := answeringTurn(sent.snapshot(), "q1", turns, false); got != tc.want {
			t.Errorf("length %d, cut %t: got %d, want %d", len(tc.text), tc.cut, got, tc.want)
		}
	}
}

func TestPromptProtocolTruncation(t *testing.T) {
	var sent sentPrompts
	prefix := strings.Repeat("a", 117)
	sent.add(sentPrompt{ID: "one"})
	sent.typingAt("one", prefix+" first", time.UnixMilli(1000), promptPosition{Protocol: true})
	turn := ReadAgentTurn{Key: "turn", Question: prefix + "...", AskedAt: 1001}
	turn.joinSelf()
	if got := answeringTurn(sent.snapshot(), "one", []ReadAgentTurn{turn}, true); got != 0 {
		t.Fatalf("lost the answer to a truncated question: %d", got)
	}
	sent.add(sentPrompt{ID: "two"})
	sent.typingAt("two", prefix+" second", time.UnixMilli(1000), promptPosition{Protocol: true})
	for _, id := range []string{"one", "two"} {
		if got := answeringTurn(sent.snapshot(), id, []ReadAgentTurn{turn}, true); got != ambiguousTurn {
			t.Errorf("matched indistinguishable prompt %s to turn %d", id, got)
		}
	}
}

func TestPromptAnswerFromLongRecordedQuestion(t *testing.T) {
	for _, question := range []string{
		strings.Repeat("word ", 2000) + "end",
		strings.Repeat("word ", 3276) + "abc界 end",
	} {
		path := filepath.Join(t.TempDir(), "turns.jsonl")
		if err := os.WriteFile(path, []byte(ccRecord(t, "turn", question, "done")), 0600); err != nil {
			t.Fatal(err)
		}
		file := conversationFile{path: path, harness: "claude-code", format: transcriptview.FormatClaude}
		turns, _, err := file.read(func([]ReadAgentTurn) bool { return false })
		if err != nil || len(turns) != 1 {
			t.Fatalf("Read %d turns with error %v", len(turns), err)
		}
		var sent sentPrompts
		sent.add(sentPrompt{ID: "q1"})
		sent.typingAt("q1", question, time.UnixMilli(1), promptPosition{Path: path})
		var restored []sentPrompt
		roundTripJSON(t, sent.handoff(), &restored)
		if answeringTurn(restored, "q1", turns, false) != 0 {
			t.Errorf("No match for a recorded question of %d bytes", len(question))
		}
	}
}
