package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestTheHomeKeepsAHoldWhileItsCommandRuns: a caller on another machine runs a
// command here under a hold on a file, then goes silent, as a laptop that
// sleeps does. The command still writes, so the next caller must wait until it
// ends. The command gets the pass of the hold. A command under a hold that
// ended, or under the hold of another pane, does not start.
//
// Negative control: with the renewal cut from keepHold, the next caller gets
// the file while the command runs.
func TestTheHomeKeepsAHoldWhileItsCommandRuns(t *testing.T) {
	d, sp := startTestDaemon(t)
	dir := t.TempDir()
	thing := "file:" + filepath.Join(dir, "out")
	pass, end := filepath.Join(dir, "pass"), filepath.Join(dir, "end")
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	take := map[string]any{"id": "request-01", "things": []string{thing}, "reason": "build", "ttl": ThingMinTTL.Milliseconds()}
	n := mustHave(t, callVerb(t, linkAs(t, sp, "laptop", "pane-one"), "hold-thing", take), "the first caller got no hold")

	run := func(pane, id, line string) *verbConn {
		c := linkAs(t, sp, "laptop", pane)
		c.send(t, `{"id":1,"verb":"exec","params":{"line":"`+line+`","timeout_ms":60000,"hold":"`+id+`"}}`)
		return c
	}
	line := "echo $TUIOS_HOLD > " + pass + "; until [ -e " + end + " ]; do sleep 0.1; done"
	mustRefuse(t, run("pane-two", "request-01", line).readResp(t), ErrVerbStaleHold, "a command ran under the hold of another pane")
	first := run("pane-one", "request-01", line)
	waitFor(t, "the command knows its hold", func() bool { got, _ := os.ReadFile(pass); return string(got) == "/request-01\n" })

	silent, stop := context.WithTimeout(t.Context(), ThingMinTTL+time.Second)
	defer stop()
	<-silent.Done()
	mustRefuse(t, two.hold("request-02", false, thing), ErrVerbHeld, "the hold ended while its command ran")
	result(t, one.renew("request-01", n))
	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	result(t, first.readResp(t))
	result(t, one.release("request-01", n))
	mustRefuse(t, run("pane-one", "request-01", "true").readResp(t), ErrVerbStaleHold, "a command ran under a hold that ended")
	if rows := d.thingRows(); len(rows) != 0 {
		t.Errorf("ASSERTION: a hold is left: %+v", rows)
	}
}
