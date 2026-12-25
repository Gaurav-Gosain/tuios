package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const crashingCodex = `#!/bin/sh
here=${0%/*}
echo "codex $*" >> "$here/starts"
(while kill -0 $$ 2>/dev/null; do
	if [ -f "$here/crash" ]; then rm "$here/crash"; kill -KILL $$; fi
	sleep .05
done) >/dev/null 2>&1 &
while IFS= read -r line; do
	id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\),.*/\1/p')
	case $line in
	*'"method":"initialize"'*) echo "{\"id\":$id,\"result\":{\"userAgent\":\"codex/0.99\"}}" ;;
	*'"method":"thread/start"'*) echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"th-77\"}}}" ;;
	*'"method":"thread/resume"'*)
		echo "$line" >> "$here/starts"
		echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"th-77\"}}}"
		;;
	*'"method":"turn/start"'*)
		echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"tu-1\"}}}"
		echo '{"method":"turn/completed","params":{"threadId":"th-77","turn":{"id":"tu-1","status":"completed"}}}'
		;;
	esac
done
`

// TestACodexThreadComesBack: a Codex agent that tuios runs over its app-server
// is killed. tuios knows its thread from the first prompt, and the resume opens
// the same thread with the same options in the same pane. The stand-in writes
// its command line and the request it got, so a new thread cannot pass.
func TestACodexThreadComesBack(t *testing.T) {
	c := newEndedCrew(t, "")
	if err := os.WriteFile(filepath.Join(c.bin, "codex"), []byte(crashingCodex), 0o755); err != nil { //nolint:gosec // a pane runs it
		t.Fatal(err)
	}
	const command = "codex app-server -c model_reasoning_effort=high"
	mustCLI(t, c.base, "start-agent", "codex", "--protocol", "codex", "-s", c.sess, "--name", "cx", "--parent", c.lead, "--cwd", c.base, "--prompt", "hello there", "--", "-c", "model_reasoning_effort=high")
	c.starts(t, "the first start", command)
	waitCapture(t, c.base, c.sess, "cx", "you  hello there", "turn finished")
	for range 2 {
		if err := os.WriteFile(filepath.Join(c.bin, "starts"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		c.crash(t)
		waitCapture(t, c.base, c.sess, "cx", "the agent exited", "Press Enter to close")
		mustCLI(t, c.base, "resume-agent", "-s", c.sess, "-w", "cx")
		c.starts(t, "the same options", command)
		c.starts(t, "the same thread", `"threadId":"th-77"`)
		waitTextOf(t, "the new transcript", uiTimeout, func() string { return mustCLI(t, c.base, "capture-pane", "-s", c.sess, "-w", "cx") }, func(out string) bool {
			return strings.Contains(out, "connected to codex") && !strings.Contains(out, "the agent exited")
		})
		if out, err := tuiosCLI(t, c.base, "resume-agent", "-s", c.sess, "-w", "cx"); err == nil {
			t.Fatalf("ASSERTION: a live Codex agent was resumed:\n%s", out)
		}
	}
	mustCLI(t, c.base, "send-text", "-s", c.sess, "-w", "cx", "and again\n")
	waitCapture(t, c.base, c.sess, "cx", "you  and again", "turn finished")
}
