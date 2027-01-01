package session

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const uncertainPrompt = "The previous version may have sent a Codex prompt. Check the conversation before you send it again."

func (it *AttentionItem) uncertainPrompt() bool {
	if it.Kind != AttentionNotice || it.Window == "" || it.Host != "" {
		return false
	}
	if it.Queued == "" {
		return it.Summary == uncertainPrompt
	}
	return it.Summary == legacyDraft || it.Summary == legacyUnconfirmed
}

func uncertainLabel(name, window string) string {
	id := "[" + shortWindowID(window) + "]"
	if name == "" || name == id {
		return id
	}
	if strings.HasSuffix(name, " "+id) {
		return name
	}
	return name + " " + id
}

func uncertainKey(session, window string) string {
	return attentionKey("uncertain-prompt", session, window, 0)
}

func (a *attentionStore) deferWarningLocked(it AttentionItem) {
	for _, w := range a.pendingWarnings {
		if it.Session == w.Session && it.Window == w.Window && it.Queued == w.Queued {
			return
		}
	}
	it.ID = ""
	a.pendingWarnings = append(a.pendingWarnings, it)
	a.changedLocked()
}

func (a *attentionStore) fillWarningsLocked() {
	for len(a.pendingWarnings) > 0 && len(a.items) < attentionMaxItems {
		it := a.pendingWarnings[0]
		a.pendingWarnings = slices.Delete(a.pendingWarnings, 0, 1)
		a.upsertLocked(it)
	}
}

func (a *attentionStore) forgetWarningsLocked(session, window string) {
	n := len(a.pendingWarnings)
	a.pendingWarnings = sortx.DeleteFunc(a.pendingWarnings, func(it AttentionItem) bool {
		return it.Session == session && (window == "" || it.Window == window)
	})
	if n != len(a.pendingWarnings) {
		a.changedLocked()
	}
	if window != "" {
		a.closeKeyLocked(uncertainKey(session, window), AttentionClosedWindow)
		for _, store := range []map[string]*AttentionItem{a.items, a.snoozed} {
			for _, it := range store {
				if it.Session == session && it.Window == window && it.Queued != "" && it.uncertainPrompt() {
					a.closeKeyLocked(attentionItemKey(it), AttentionClosedWindow)
				}
			}
		}
	}
}

func (a *attentionStore) queueWarnings(session, window string) []AttentionItem {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.queueWarningsLocked(session, window)
}

func (a *attentionStore) queueWarningsLocked(session, window string) []AttentionItem {
	var out []AttentionItem
	for _, it := range a.pendingWarnings {
		if (session == "" || it.Session == session) && (window == "" || it.Window == window) {
			out = append(out, it)
		}
	}
	return out
}

func (a *attentionStore) needsQueueWarnings() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.pendingWarnings) > 0 {
		return true
	}
	for _, store := range []map[string]*AttentionItem{a.items, a.snoozed} {
		for _, it := range store {
			if it.uncertainPrompt() {
				return true
			}
		}
	}
	return false
}

func (a *attentionStore) deferOnWakeLocked(next AttentionItem) bool {
	if len(a.items) < attentionMaxItems {
		return false
	}
	if next.uncertainPrompt() {
		a.deferWarningLocked(next)
		return true
	}
	for id, it := range a.items {
		if it.uncertainPrompt() {
			a.closeLocked(id, AttentionClosedEvicted)
			break
		}
	}
	return false
}
