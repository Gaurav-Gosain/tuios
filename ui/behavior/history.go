package behavior

import "strings"

// DefaultHistory is how many entries a History keeps when Max is zero.
const DefaultHistory = 100

// History is the list of what a field sent before, oldest first, and a walk
// through it with up and down. The draft being written when the walk starts
// is kept and comes back when the walk goes past the newest entry.
//
// The zero value is an empty history.
type History struct {
	// Max bounds the entries. Zero is DefaultHistory.
	Max int

	entries []Draft
	at      int
	walking bool
	draft   Draft
}

// Add appends d as the newest entry. An empty draft, or one equal to the
// newest entry, is not added. Add ends a walk.
func (h *History) Add(d Draft) {
	h.End()
	if d.Empty() || strings.TrimSpace(d.String()) == "" {
		return
	}
	if n := len(h.entries); n > 0 && h.entries[n-1].equal(d) {
		return
	}
	h.entries = append(h.entries, d)
	if limit := h.max(); len(h.entries) > limit {
		h.entries = append(h.entries[:0], h.entries[len(h.entries)-limit:]...)
	}
}

// AddText adds plain text, for a history loaded from disk.
func (h *History) AddText(s string) { h.Add(DraftOf(s)) }

// Len is how many entries the history holds.
func (h *History) Len() int { return len(h.entries) }

// Entry is entry i, 0 the oldest.
func (h *History) Entry(i int) Draft { return h.entries[i] }

// Walking reports whether a walk is under way.
func (h *History) Walking() bool { return h.walking }

// At is the entry the walk stands on, -1 when not walking.
func (h *History) At() int {
	if !h.walking {
		return -1
	}
	return h.at
}

// Prev steps one entry back. current is the field's draft: the first step
// keeps it. ok is false when there is nothing older.
func (h *History) Prev(current Draft) (Draft, bool) {
	if len(h.entries) == 0 {
		return Draft{}, false
	}
	if !h.walking {
		h.draft, h.walking, h.at = current, true, len(h.entries)
	}
	if h.at == 0 {
		return Draft{}, false
	}
	h.at--
	return h.entries[h.at], true
}

// Next steps one entry forward. Past the newest entry it gives back the
// draft kept by the first Prev and ends the walk. ok is false when not
// walking.
func (h *History) Next() (Draft, bool) {
	if !h.walking {
		return Draft{}, false
	}
	h.at++
	if h.at >= len(h.entries) {
		d := h.draft
		h.End()
		return d, true
	}
	return h.entries[h.at], true
}

// End ends a walk and forgets the kept draft.
func (h *History) End() {
	h.walking, h.at, h.draft = false, -1, Draft{}
}

// Search finds the newest entry older than from that holds q, ignoring case.
// from is Len for a fresh search. It returns -1 when none does.
func (h *History) Search(q string, from int) int {
	q = strings.ToLower(q)
	for i := min(from, len(h.entries)) - 1; i >= 0; i-- {
		if q == "" || strings.Contains(strings.ToLower(h.entries[i].String()), q) {
			return i
		}
	}
	return -1
}

func (h *History) max() int {
	if h.Max > 0 {
		return h.Max
	}
	return DefaultHistory
}

// StepHistory moves e through h for an edge intent from Key: IntentEdgeUp
// loads the older entry, IntentEdgeDown the newer one or the kept draft. It
// reports whether the text changed. A component calls it with the intent
// Key returned.
func StepHistory(e *TextEdit, h *History, in Intent) bool {
	var d Draft
	var ok bool
	switch in {
	case IntentEdgeUp:
		d, ok = h.Prev(e.Draft())
	case IntentEdgeDown:
		d, ok = h.Next()
	}
	if !ok {
		return false
	}
	e.SetDraft(d)
	return true
}
