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
// not empty"). The hook holds the write open: Stop must not return while it
// is held, and the file must exist once it does.
func TestStopWaitsForConversationWrite(t *testing.T) {
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	makeSessionWithWindow(t, d, "work")
	agentAtRest(t, c)
	path := conversationsPath()

	entered, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	conversationAddHook = func() {
		once.Do(func() { close(entered) })
		<-release
	}
	t.Cleanup(func() { conversationAddHook = nil })

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"none","harness":"claude-code","agent_session_id":"s1"}`)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("the end of the conversation was not recorded")
	}
	go func() {
		d.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		close(release)
		t.Fatal("Stop returned while a conversation write was still running")
	case <-time.After(time.Second):
	}
	close(release)
	<-stopped
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Stop returned before the conversation was written: %v", err)
	}
	if !strings.Contains(string(data), "s1") {
		t.Fatalf("ended.json does not hold the conversation: %s", data)
	}
}
