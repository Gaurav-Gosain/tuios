package session

import "testing"

func TestArchiveIncludesPendingEvictionsOnce(t *testing.T) {
	a := mailArchive{on: true, dir: t.TempDir(), writing: true}
	a.add("work", []*AgentMessage{{Kind: agentMsgDirect, ID: 1}, {Kind: agentMsgDirect, ID: 2}})
	a.add("other", []*AgentMessage{{Kind: agentMsgDirect, ID: 3}})
	for i := 0; i < 2; i++ {
		msgs, n, err := a.read("work", 1, func(*AgentMessage) bool { return true })
		if err != nil || n != 2 || len(msgs) != 1 || msgs[0].ID != 2 {
			t.Errorf("read %d: got %v total %d error %v", i, msgs, n, err)
		}
		a.drain()
	}
}
