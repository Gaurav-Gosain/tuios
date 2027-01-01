package transcriptview

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func conversationLines(format string, r *rand.Rand, i int) string {
	id, pad := fmt.Sprintf("u%d", i), strings.Repeat("x", r.IntN(7000))
	var v rec
	switch format {
	case FormatCodex:
		v = []rec{
			codexSays("user", "", "ask "+id),
			codexSays("assistant", "commentary", "step "+id),
			codexSays("assistant", "final_answer", "answer "+id),
			codexItemRec("event_msg", rec{"type": "task_started", "turn_id": id}),
			codexItemRec("event_msg", rec{"type": "task_complete", "turn_id": id}),
			codexItemRec("response_item", rec{"type": "function_call", "name": "shell", "call_id": id, "arguments": "{}"}),
			codexItemRec("response_item", rec{"type": "function_call_output", "call_id": id, "output": pad}),
			codexItemRec("response_item", rec{"type": "reasoning", "summary": []any{rec{"text": pad}}}),
		}[r.IntN(8)]
	case FormatAntigravity:
		v = []rec{
			agyStep(i, "USER_INPUT", "ask "+id, false),
			agyStep(i, "PLANNER_RESPONSE", "step "+id, true),
			agyStep(i, "PLANNER_RESPONSE", "answer "+id, false),
			agyStep(i, "GENERIC", pad, false),
			agyStep(i, "SYSTEM_MESSAGE", "note", false),
		}[r.IntN(5)]
	default:
		result := rec{"type": "tool_result", "tool_use_id": "t" + id, "content": pad}
		user := func(content ...any) rec {
			return rec{"type": "user", "uuid": id, "timestamp": "2026-12-23T10:00:07Z", "message": rec{"role": "user", "content": content}, "toolUseResult": rec{"stdout": pad}}
		}
		side := ccSays(id, "end_turn", "side "+id)
		side["isSidechain"] = true
		v = []rec{
			ccUser(id, "ask "+id),
			ccUser(id, `the words "tool_result" and "tool_use" in a question `+id),
			ccSays(id, "tool_use", "step "+id),
			ccSays(id, "end_turn", "answer "+id),
			ccMeta(id, "Stop hook feedback: "+pad),
			ccTool(id),
			user(result),
			user(result),
			user(result, rec{"type": "text", "text": "ask beside a result " + id}),
			user(rec{"type": "tool_result", "tool_use_id": "t" + id, "content": []any{rec{"type": "text", "text": pad}}}),
			user(rec{"type": "text", "text": "[Request interrupted by user]"}),
			user(rec{"type": "image", "source": rec{"type": "base64", "media_type": "image/png", "data": pad}}),
			{"type": "assistant", "message": rec{"id": id, "stop_reason": "tool_use", "content": []any{rec{"type": "thinking", "thinking": pad}, rec{"type": "tool_use", "id": "t" + id, "name": "X", "input": rec{"kind": "tool_result"}}}}},
			{"type": "attachment", "uuid": id, "attachment": rec{"type": "queued_command", "prompt": "queued " + id}},
			{"type": "system", "subtype": "compact_boundary", "uuid": id},
			{"type": "system", "subtype": "turn_duration"},
			{"type": "progress", "data": pad},
			side,
		}[r.IntN(18)]
	}
	if r.IntN(40) == 0 {
		return `{"type":"us`
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func answeredAtLeast(n int) func([]Question) bool {
	return func(qs []Question) bool {
		for _, q := range qs {
			if q.End == EndAnswered {
				n--
			}
		}
		return n <= 0
	}
}

// TestAKeptConversationReadsLikeANewOne grows a file by random records, with a
// half written last line at times, and compares a conversation that is kept
// with a full read after each step. A full read can start inside a turn, so its
// first turn can be a part, and a turn that no person started takes its text
// from the one before. The kept one never has fewer turns.
func TestAKeptConversationReadsLikeANewOne(t *testing.T) {
	for _, format := range []string{FormatClaude, FormatCodex, FormatAntigravity} {
		t.Run(format, func(t *testing.T) {
			r := rand.New(rand.NewPCG(7, uint64(len(format))))
			path := filepath.Join(t.TempDir(), "s.jsonl")
			kept, text, half, most := new(Conversation), "", "", 0
			for i := range 1000 {
				line := conversationLines(format, r, i) + "\n"
				text += half + line
				half = ""
				if r.IntN(5) == 0 {
					line = conversationLines(format, r, i+100_000) + "\n"
					cut := r.IntN(len(line))
					text, half = text+line[:cut], line[cut:]
				}
				if r.IntN(25) != 0 {
					continue
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				enough := 1 + r.IntN(4)
				full, whole, err := ReadQuestions(path, Options{Format: format}, answeredAtLeast(enough))
				got, gotWhole, gotErr := kept.Read(path, Options{Format: format}, answeredAtLeast(enough))
				if err != nil || gotErr != nil {
					t.Fatalf("step %d: %v, %v", i, err, gotErr)
				}
				if whole && !gotWhole || len(got) < len(full) {
					t.Fatalf("step %d: the kept one has %d turns (whole %v), a full read has %d (whole %v)", i, len(got), gotWhole, len(full), whole)
				}
				most = max(most, len(full))
				if len(full) == 0 {
					continue
				}
				same := got[len(got)-len(full):]
				if !whole {
					for first := true; len(full) > 0 && (first || full[0].Started != "" || full[0].Unsure); first = false {
						same, full = same[1:], full[1:]
					}
				}
				for k := range full {
					if !reflect.DeepEqual(same[k], full[k]) {
						t.Fatalf("step %d: turn %d of %d of the kept conversation differs from a full read\n got %+v\nwant %+v", i, k, len(full), same[k], full[k])
					}
				}
			}
			if most < 5 {
				t.Errorf("a read had at most %d turns, so this shows little", most)
			}
		})
	}
}

// TestAKeptConversationDecodesTheNewLinesOnly counts the texts that a read
// cleans. One more line costs one more text, and a look at the same file none.
func TestAKeptConversationDecodesTheNewLinesOnly(t *testing.T) {
	recs := []rec{ccUser("a", "ask")}
	for i := range 500 {
		recs = append(recs, ccSays(fmt.Sprint(i), "tool_use", "step"))
	}
	path := recordFile(t, recs...)
	cleaned := 0
	opts := Options{Format: FormatClaude, Clean: func(s string) string { cleaned++; return s }}
	kept := new(Conversation)
	read := func() int {
		cleaned = 0
		if qs, _, err := kept.Read(path, opts, all); err != nil || len(qs) != 1 {
			t.Fatalf("read %d turns, %v", len(qs), err)
		}
		return cleaned
	}
	if n := read(); n < 500 {
		t.Fatalf("the first read cleaned %d texts of 501", n)
	}
	if n := read(); n != 0 {
		t.Errorf("a read of the same file cleaned %d texts", n)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	line, _ := json.Marshal(ccSays("z", "tool_use", "one more"))
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != 1 {
		t.Errorf("one new line cleaned %d texts", n)
	}
}

// TestAConversationThatWasRewrittenIsReadAgain covers a file that did not only
// grow: another text of the same size, a shorter file, a longer one with
// another start, and another file under the same name.
func TestAConversationThatWasRewrittenIsReadAgain(t *testing.T) {
	line := func(text string) string {
		b, _ := json.Marshal(ccUser("k", text))
		return string(b) + "\n"
	}
	old := line("the first text")
	for name, next := range map[string]string{
		"same size": line("another  text!"),
		"shorter":   line("short"),
		"longer":    line("another  text!") + line("more"),
	} {
		for _, replace := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s replace=%v", name, replace), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "s.jsonl")
				if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
					t.Fatal(err)
				}
				stamp := time.Now().Add(-time.Hour)
				_ = os.Chtimes(path, stamp, stamp)
				kept := new(Conversation)
				if _, _, err := kept.Read(path, Options{Format: FormatClaude}, all); err != nil {
					t.Fatal(err)
				}
				if replace {
					_ = os.Remove(path)
				}
				if err := os.WriteFile(path, []byte(next), 0o600); err != nil {
					t.Fatal(err)
				}
				if replace {
					_ = os.Chtimes(path, stamp, stamp)
				}
				want, _, _ := ReadQuestions(path, Options{Format: FormatClaude}, all)
				got, _, err := kept.Read(path, Options{Format: FormatClaude}, all)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("got %+v, %v, want %+v", got, err, want)
				}
			})
		}
	}
}

// TestMarksReadTheSameRecord compares the short decoder of a question search
// with the decoder of a page, for what a search uses of a record.
func TestMarksReadTheSameRecord(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	rd := &reader{opts: Options{marks: true, Format: FormatClaude}}
	for i := range 4000 {
		line := []byte(conversationLines(FormatClaude, r, i))
		var short, page ccRecord
		errShort, errPage := unmarshalMarks(line, &short), unmarshalRecord(line, &page)
		if (errShort == nil) != (errPage == nil) {
			t.Fatalf("%.200s: %v and %v", line, errShort, errPage)
		}
		marks := func(rec *ccRecord) []Entry {
			out := rd.recordEntries(rec, 0)
			kept := out[:0]
			for _, e := range out {
				if e.Role != RoleTool || e.Kind != KindText {
					rd.finish(&e)
					kept = append(kept, e.mark())
				}
			}
			return kept
		}
		if a, b := marks(&short), marks(&page); !reflect.DeepEqual(a, b) || short.Message.Content.text() != page.Message.Content.text() {
			t.Fatalf("%.300s\n got %+v\nwant %+v", line, a, b)
		}
	}
}
