package tuie2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const answerBoxScript = `H=@HARNESS@ D=@DIR@ T=@RECORD@ S=@SID@ N=0
stty -icanon -echo min 1 2>/dev/null
draft=""
sent=""
view=rest
rule=$(printf '\342\224\200%.0s' $(seq 1 40))
now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
say() { printf '%s\n' "$1" >>"$T"; }
hook() { printf '{"hook_event_name":"%s","session_id":"%s","conversationId":"%s","transcript_path":"%s"%s}' "$1" "$S" "$S" "$T" "$2" | tuios agent-hook "$H" >/dev/null; }
draw() {
	printf '\033[H\033[2J%s\n' "$sent"
	case "$H:$view" in
	claude-code:rest) printf '\n%s\n\342\235\257 %s\n%s\n  ? for shortcuts\n' "$rule" "$draft" "$rule" ;;
	claude-code:work) printf '✻ Brewing… (1s · ↑ 1.2k tokens)\n%s\n\342\235\257 %s\n%s\n  esc to interrupt\n' "$rule" "$draft" "$rule" ;;
	codex:cancel) printf '• Cancelling the turn\n\n› \n\n  ? for shortcuts\n' ;;
	codex:rest) printf '\n\342\200\272 %s\n\n  ? for shortcuts\n' "$draft" ;;
	codex:work) printf '• Working (1s • esc to interrupt)\n\n\342\200\272 %s\n\n  ? for shortcuts\n' "$draft" ;;
	antigravity:rest) printf '%s\n> %s\n%s\n? for shortcuts\n' "$rule" "$draft" "$rule" ;;
	antigravity:work) printf '⢿ Generating...\n%s\n> %s\n%s\nesc to cancel\n' "$rule" "$draft" "$rule" ;;
	antigravity:ask) printf 'Requesting permission for:\n   git push\n\nRun this command?\n> 1. Yes, run command\n  2. No, cancel\n\n  ↑/↓ Navigate · tab Amend · ctrl+g edit/expand command\nesc to cancel\n' ;;
	*) printf 'Do you want to proceed?\n' ;;
	esac
}
asked() {
	N=$((N + 1))
	case "$H" in
	claude-code) say '{"type":"user","uuid":"u'$N'","timestamp":"'$(now)'","message":{"role":"user","content":"'"$1"'"}}' ;;
	codex)
		say '{"timestamp":"'$(now)'","type":"event_msg","payload":{"type":"task_started","turn_id":"t'$N'"}}'
		say '{"timestamp":"'$(now)'","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"'"$1"'"}]}}'
		;;
	antigravity) say '{"step_index":'$((N * 2))',"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"'$(now)'","content":"<USER_REQUEST>\n'"$1"'\n</USER_REQUEST>"}' ;;
	esac
}
answered() {
	case "$H" in
	claude-code) say '{"type":"assistant","timestamp":"'$(now)'","message":{"id":"m'$N'","stop_reason":"end_turn","content":[{"type":"text","text":"'"$1"'"}]}}' ;;
	codex)
		say '{"timestamp":"'$(now)'","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"'"$1"'"}]}}'
		say '{"timestamp":"'$(now)'","type":"event_msg","payload":{"type":"task_complete","turn_id":"t'$N'","last_agent_message":"'"$1"'"}}'
		;;
	antigravity) say '{"step_index":'$((N * 2 + 1))',"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"'$(now)'","content":"'"$1"'"}' ;;
	esac
}
stopped() {
	case "$H" in
	claude-code) say '{"type":"user","uuid":"s'$N'","timestamp":"'$(now)'","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}' ;;
	codex) say '{"timestamp":"'$(now)'","type":"event_msg","payload":{"type":"turn_aborted","turn_id":"t'$N'","reason":"interrupted"}}' ;;
	esac
}
[ "$H" = codex ] && say '{"timestamp":"'$(now)'","type":"session_meta","payload":{"id":"'$S'","timestamp":"'$(now)'","cwd":"'"$PWD"'","originator":"codex_cli_rs","source":"cli"}}'
case "$H" in antigravity) hook PreInvocation ;; *) hook SessionStart ',"source":"startup"' ;; esac
draw
while IFS= read -r -n1 -d '' c; do
	case "$c" in
	$'\r' | $'\n')
		if [ "$view" = cancel ]; then
			printf '%s\n' "$draft" >>"$D/lost"
			draft=""
		elif [ -n "$draft" ] && [ -e "$D/drop" ]; then
			rm "$D/drop"
			printf '%s\n' "$draft" >>"$D/lost"
			draft="" view=cancel
			draw
			read -r release <"$D/resume"
			sent="■ Conversation interrupted - use /feedback if something went wrong" view=rest
			printf '\033]7501;state=idle:app=codex\033\\'
		elif [ -n "$draft" ] && [ ! -e "$D/leave" ]; then
			sent="> $draft" view=work
			asked "$draft"
			case "$H" in antigravity) hook PreInvocation ;; *) hook UserPromptSubmit ',"prompt":"x"' ;; esac
			draft=""
		fi
		;;
	$'\x01')
		[ ! -e "$D/slow" ] || sleep 1
		answered "$(cat "$D/answer")"
		view=rest
		[ "$H" = antigravity ] || hook Stop ',"last_assistant_message":"done"'
		;;
	$'\x02')
		view=ask
		case "$H" in
		claude-code) hook Notification ',"notification_type":"permission_prompt","message":"Claude needs your permission"' ;;
		codex) hook PermissionRequest ',"tool_name":"shell","tool_input":{"command":"git push"}' ;;
		esac
		;;
	$'\x1b')
		stopped
		view=cancel
		draw
		hook Stop ',"last_assistant_message":""'
		;;
	$'\x07')
		sent="■ Conversation interrupted - use /feedback if something went wrong" view=rest
		printf '\033]7501;state=idle:app=codex\033\\'
		;;
	$'\x18')
		stopped
		view=rest
		hook Stop ',"last_assistant_message":""'
		;;
	$'\x15') draft="" ;;
	$'\x04') exit 0 ;;
	*) draft="$draft$c" ;;
	esac
	draw
done
`

type answerStage struct {
	t                         *testing.T
	base, sess, dir, win, bin string
}

type toldAgent struct {
	Name   string `json:"name"`
	Note   string `json:"note"`
	Prompt struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Taken  bool   `json:"taken"`
		Proof  string `json:"proof"`
	} `json:"prompt"`
	Turns []struct {
		Question string `json:"question"`
		Answer   string `json:"answer"`
	} `json:"turns"`
}

func newAnswerStage(t *testing.T, harness string) *answerStage {
	t.Helper()
	s := &answerStage{t: t, base: t.TempDir(), sess: "crew", dir: t.TempDir()}
	const sid = "aaaaaaaa-1111-4222-8333-444444444444"
	program := map[string]string{"claude-code": "claude", "codex": "codex", "antigravity": "agy"}[harness]
	record := map[string]string{
		"claude-code": filepath.Join(atProjects(s.base), "demo", sid+".jsonl"),
		"codex":       filepath.Join(xdgDir(s.base, "HOME"), ".codex", "sessions", "2026", "12", "24", "rollout-2026-12-24T10-00-00-"+sid+".jsonl"),
		"antigravity": filepath.Join(xdgDir(s.base, "HOME"), ".gemini", "antigravity-cli", "brain", sid, ".system_generated", "logs", "transcript_full.jsonl"),
	}[harness]
	s.bin = filepath.Join(s.base, "bin")
	for _, dir := range []string{s.bin, filepath.Dir(record)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	standIn, err := makeVariant("testdata/fakeclaude", func(dst string) error {
		if out, err := exec.Command("go", "build", "-o", dst, "./testdata/fakeclaude").CombinedOutput(); err != nil {
			return fmt.Errorf("build the stand-in: %w\n%s", err, out)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	copyExecutable(t, standIn, filepath.Join(s.bin, program))
	box := filepath.Join(s.dir, "box.sh")
	script := strings.NewReplacer("@HARNESS@", harness, "@DIR@", s.dir, "@RECORD@", record, "@SID@", sid).Replace(answerBoxScript)
	s.write("box.sh", script)
	s.write("start.sh", "exec bash "+box+"\n")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("PATH", s.bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeConfig(t, s.base, "[daemon]\nagent_detect_seconds = 1\n")
	killDaemon(t, s.base)
	mustCLI(t, s.base, "new", s.sess, "--detach")
	s.win = strings.TrimSpace(mustCLI(t, s.base, "new-window", "-s", s.sess, "worker", "--no-focus", "--print-id"))
	mustCLI(t, s.base, "send-text", "-s", s.sess, "-w", s.win, filepath.Join(s.bin, program)+" "+filepath.Join(s.dir, "start.sh")+"\n")
	s.waitState("idle", "done")
	return s
}

func (s *answerStage) write(name, body string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(body), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *answerStage) waitState(want ...string) {
	s.t.Helper()
	defer func() {
		if s.t.Failed() {
			screen, _ := tuiosCLI(s.t, s.base, "capture-pane", "-s", s.sess, "-w", s.win)
			s.t.Log(screen)
		}
	}()
	waitUntil(s.t, "the agent is "+strings.Join(want, " or "), 30*time.Second, func() (bool, string) {
		out, _ := tuiosCLI(s.t, s.base, "get-agent-state", "-s", s.sess, "-w", s.win)
		return slices.ContainsFunc(want, func(state string) bool { return strings.HasPrefix(out, state) }), out
	})
}

func (s *answerStage) press(keys string) {
	s.t.Helper()
	mustCLI(s.t, s.base, "send-keys", "-s", s.sess, "-w", s.win, keys)
}

func (s *answerStage) finish(answer string) {
	s.t.Helper()
	s.waitState("working", "needs_input")
	s.write("answer", answer)
	s.press("C-a")
}

func (s *answerStage) call(want int, args ...string) toldAgent {
	s.t.Helper()
	out, err := tuiosCLI(s.t, s.base, append(args, "-s", s.sess, "--json")...)
	code := 0
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	var got toldAgent
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != want {
		s.t.Fatalf("ASSERTION: %v ends with status %d (%v), want %d:\n%s\nscreen:\n%s", args, code, err, want, out, mustCLI(s.t, s.base, "capture-pane", "-s", s.sess, "-w", s.win))
	}
	return got
}

func (s *answerStage) tell(text string) string {
	s.t.Helper()
	got := s.call(0, "tell-agent", s.win, text)
	if !got.Prompt.Taken || got.Prompt.Proof != "conversation" {
		s.t.Fatalf("ASSERTION: tell-agent says success with no proof: %+v", got)
	}
	return got.Prompt.ID
}

func (s *answerStage) expect(id, status string, exit int, question, answer string, wait bool) {
	s.t.Helper()
	args := []string{"read-agent", "-w", s.win, "--answer-to", id}
	if wait {
		args = append(args, "--wait", "--timeout", "30000")
	}
	got := s.call(exit, args...)
	if got.Prompt.ID != id || got.Prompt.Status != status {
		s.t.Fatalf("ASSERTION: %s is %+v (%s), want %s", id, got.Prompt, got.Note, status)
	}
	switch {
	case answer == "" && len(got.Turns) > 0 && got.Turns[0].Answer != "":
		s.t.Fatalf("ASSERTION: %s has no answer, and read-agent gives %+v", id, got.Turns)
	case answer != "" && (len(got.Turns) != 1 || got.Turns[0].Question != question || got.Turns[0].Answer != answer):
		s.t.Fatalf("ASSERTION: the answer to %s is %+v, want %q to %q", id, got.Turns, answer, question)
	}
}

// TestALeadGetsTheAnswerToItsOwnPrompt: with a stand-in for each program that
// tuios reads, a lead sends the same text twice and gets each answer by its ID.
// A text behind them waits in the queue. Then the agent asks something, is
// stopped, and leaves, and read-agent says each.
//
// How it could pass wrongly, written down first:
//   - the old answer could stand in for the new one: the second text is the same
//     as the first and is read while it is open;
//   - the state of the pane could count as proof: tell-agent must say that the
//     conversation has the text;
//   - the agent could go on before the lead reads: after the question is
//     answered it works for a second first, and the pane still says that it
//     asks.
//
// Negative control: with the time left out of sentPrompt.asked, the open second
// prompt gets the first answer.
func TestALeadGetsTheAnswerToItsOwnPrompt(t *testing.T) {
	for _, harness := range []string{"claude-code", "codex", "antigravity"} {
		t.Run(harness, func(t *testing.T) {
			s := newAnswerStage(t, harness)
			first := s.tell("count the files")
			s.expect(first, "working", 2, "", "", false)
			s.finish("There are 42 files.")
			s.expect(first, "answered", 0, "count the files", "There are 42 files.", true)
			s.waitState("idle", "done")

			second := s.tell("count the files")
			s.expect(second, "working", 2, "", "", false)
			var queued struct{ ID string }
			out := mustCLI(t, s.base, "queue", "-s", s.sess, "-w", s.win, "--json", "now sort them")
			if err := json.Unmarshal([]byte(out), &queued); err != nil || queued.ID == "" {
				t.Fatalf("queue gives no ID: %v\n%s", err, out)
			}
			s.expect(queued.ID, "queued", 2, "", "", false)
			s.finish("There are 43 files.")
			s.expect(second, "answered", 0, "count the files", "There are 43 files.", true)
			s.expect(first, "answered", 0, "count the files", "There are 42 files.", false)
			waitUntil(t, "the queued text is typed and taken", 30*time.Second, func() (bool, string) {
				out, _ := tuiosCLI(t, s.base, "read-agent", "-s", s.sess, "-w", s.win, "--answer-to", queued.ID, "--json")
				return strings.Contains(out, "\"working\"") && strings.Contains(out, "\"conversation\""), out
			})
			s.press("C-b")
			s.waitState("needs_input")
			s.expect(queued.ID, "asks", 3, "", "", true)
			s.write("slow", "")
			s.finish("They are sorted.")
			s.expect(queued.ID, "answered", 0, "now sort them", "They are sorted.", true)
			s.waitState("idle", "done")

			if harness != "antigravity" {
				broken := s.tell("delete the empty files")
				s.press("C-x")
				s.expect(broken, "stopped", 4, "", "", true)
				s.waitState("idle", "done")
			}
			last := s.tell("write a summary")
			s.press("C-d")
			s.expect(last, "gone", 4, "", "", true)
			mustCLI(t, s.base, "close-window", s.win, "-s", s.sess)
			got := s.call(4, "read-agent", "--answer-to", last)
			if got.Prompt.Status != "gone" {
				t.Errorf("ASSERTION: with the pane closed the prompt is %+v", got.Prompt)
			}
		})
	}
}

// TestATextLeftInTheBoxIsNotAnAnswer: the agent does not take the Enter key.
// tell-agent says so and does not give the answer before it. When a person
// presses Enter, the same ID gives the answer.
//
// Negative control: with the look at the input box taken out of promptAnswer,
// Antigravity gives unclear, because its state changed after the Enter key.
func TestATextLeftInTheBoxIsNotAnAnswer(t *testing.T) {
	for _, harness := range []string{"claude-code", "codex", "antigravity"} {
		t.Run(harness, func(t *testing.T) {
			s := newAnswerStage(t, harness)
			old := s.tell("count the files")
			s.finish("There are 42 files.")
			s.expect(old, "answered", 0, "count the files", "There are 42 files.", true)
			s.waitState("idle", "done")

			s.write("leave", "")
			got := s.call(3, "tell-agent", s.win, "count the files")
			if got.Prompt.Status != "not-taken" || got.Prompt.Taken || len(got.Turns) > 0 {
				t.Fatalf("ASSERTION: a text left in the box gives %+v", got)
			}
			if screen := mustCLI(t, s.base, "capture-pane", "-s", s.sess, "-w", s.win); !strings.Contains(screen, "count the files") {
				t.Fatalf("the test lost its point: the box is empty\n%s", screen)
			}
			if err := os.Remove(filepath.Join(s.dir, "leave")); err != nil {
				t.Fatal(err)
			}
			s.press("Enter")
			waitUntil(t, "the conversation has the text", 30*time.Second, func() (bool, string) {
				out, _ := tuiosCLI(t, s.base, "read-agent", "-s", s.sess, "--answer-to", got.Prompt.ID, "--json")
				return strings.Contains(out, "\"conversation\""), out
			})
			s.finish("There are 43 files.")
			s.expect(got.Prompt.ID, "answered", 0, "count the files", "There are 43 files.", true)
		})
	}
}

// TestTellAgentTypesNothingWithoutProof: a pane with no agent and one that an
// agent left get no text, and the error says why. An ID from
// before a restart of the daemon names no prompt, so it cannot give the answer
// to another one.
func TestTellAgentTypesNothingWithoutProof(t *testing.T) {
	s := newAnswerStage(t, "claude-code")
	other := strings.TrimSpace(mustCLI(t, s.base, "new-window", "-s", s.sess, "other", "--no-focus", "--print-id"))
	refused := func(what, want string, args ...string) {
		t.Helper()
		out, err := tuiosCLI(t, s.base, args...)
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("ASSERTION: %s: want an error with %q, got %v:\n%s", what, want, err, out)
		}
	}
	refused("a shell", "agent", "tell-agent", other, "marker-one", "-s", s.sess)
	mustCLI(t, s.base, "set-agent-state", "-s", s.sess, "-w", other, "idle", "--harness", "aider")
	refused("the shell of an agent that left", "not in front", "tell-agent", other, "marker-two", "-s", s.sess)
	if screen := mustCLI(t, s.base, "capture-pane", "-s", s.sess, "-w", other); strings.Contains(screen, "marker") {
		t.Errorf("ASSERTION: a refused text was typed:\n%s", screen)
	}
	if out := mustCLI(t, s.base, "queue", "ls", "-s", s.sess, "-w", other); strings.Contains(out, "marker") {
		t.Errorf("ASSERTION: a refused text is in the queue:\n%s", out)
	}
	id := s.tell("count the files")
	refused("the pane of another agent", "went to window", "read-agent", "-s", s.sess, "-w", other, "--answer-to", id)
	mustCLI(t, s.base, "kill-server")
	mustCLI(t, s.base, "new", "later", "--detach")
	refused("an ID from the daemon before", "knows no prompt", "read-agent", "-s", "later", "--answer-to", id)
}
