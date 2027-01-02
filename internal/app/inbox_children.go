package app

import (
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func inboxWithParent(it session.AttentionItem) bool {
	return it.WithParentUntil != 0
}

func (m *OS) paneWithParent(windowID string) bool {
	if windowID == "" {
		return false
	}
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if it.Host == "" && it.Window == windowID && inboxWithParent(*it) {
			return true
		}
	}
	return false
}

func (m *OS) childrenWaiting(e sidebarAgentEntry) int {
	n := 0
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if it.Root == nil || it.Root.Window != e.WindowID || it.Host != e.Host || it.Stale || inboxWithParent(*it) {
			continue
		}
		switch it.Kind {
		case session.AttentionApproval, session.AttentionPlan, session.AttentionQuestion, session.AttentionAsk:
			n++
		}
	}
	return n
}

func (m *OS) childrenWaitingCounts() map[string]int {
	var counts map[string]int
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if it.Root == nil || it.Stale || inboxWithParent(*it) {
			continue
		}
		switch it.Kind {
		case session.AttentionApproval, session.AttentionPlan, session.AttentionQuestion, session.AttentionAsk:
			if counts == nil {
				counts = make(map[string]int)
			}
			counts[it.Host+"\x00"+it.Root.Window]++
		}
	}
	return counts
}

func childrenWaitingWords(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n) + " waiting in children"
}

const ckWithParentVerb = "With the parent agent:"
