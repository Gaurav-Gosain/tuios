package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAgentQueueLabel(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Inbox.echoes.list = []*replyEcho{{n: 1, key: "a", id: "sent", text: "Add a closing line", state: echoQueued}}
	for _, w := range []int{32, 37, 80} {
		lines, hits := m.threadEchoLines("a", w, 0)
		last := len(lines) - 1
		label := ansi.Strip(lines[last])
		if !strings.Contains(label, "Queued") || !strings.Contains(label, "cancel") || hits[last] != "echo:cancel:1" {
			t.Errorf("%d columns: %q, hit %q", w, label, hits[last])
		}
	}
}
