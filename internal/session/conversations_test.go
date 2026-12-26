package session

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStopWaitsForConversationWrite is a race regression. A pane whose agent
// leaves records its conversation as ended in conversations/ended.json. That
// write ran on a goroutine nothing waited for, so it could land after Stop
// returned, in the state folder of whichever test ran next, and race its
// removal (TestSessionFolderJoin failed in CI with "conversations: directory
// not empty"). A pending producer holds the write open: Stop must not return while it
// is held, and the file must exist once it does.
func TestStopWaitsForConversationWrite(t *testing.T) {
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	makeSessionWithWindow(t, d, "work")
	agentAtRest(t, c)
	path := conversationsPath()

	held, stopped := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(held) })
	defer release()
	log := &d.conversations
	log.writesMu.Lock()
	log.tail = held
	log.writesMu.Unlock()

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"none","harness":"claude-code","agent_session_id":"s1"}`)
	eventually(t, "the conversation joins the write queue", 10*time.Second, func() bool {
		log.writesMu.Lock()
		defer log.writesMu.Unlock()
		return log.tail != held
	})
	go func() {
		d.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a conversation write was still running")
	case <-time.After(time.Second):
	}
	release()
	<-stopped
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Stop returned before the conversation was written: %v", err)
	}
	if !strings.Contains(string(data), "s1") {
		t.Fatalf("ended.json does not hold the conversation: %s", data)
	}
}
