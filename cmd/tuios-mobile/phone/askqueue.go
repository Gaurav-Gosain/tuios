package phone

import "slices"

// AskQueue decides which question of an agent shows over the pane or the
// conversation, and in what form. The question that shows stays until it
// closes, or until the person answers it or puts it off. A newer question
// never takes its place under the finger.
//
// It has no lock. Use it on the goroutine of the view.
type AskQueue struct {
	shown string
	full  bool
	next  bool
	later map[string]bool
	gone  map[string]string
}

// AskPlace is what the person does when AskQueue chooses.
type AskPlace struct {
	// Here is the agent whose pane or conversation is on the screen. It is
	// empty on another screen.
	Here AgentKey
	// Shown says whether the pane of an agent is on the screen beside the one
	// of Here. It can be nil.
	Shown func(AgentKey) bool
	// Typing says that the person writes text now. A question is one line then,
	// so that it does not move the text or take a key.
	Typing bool
}

// Ask is the question to show.
type Ask struct {
	Row Row
	// Full shows the question with its answers. Otherwise it is one line that
	// opens the question at a touch.
	Full bool
	// More is how many other questions wait.
	More int
}

// Next returns the question to show from the rows that wait, or false when
// there is none. The rows must not have the requests of this device itself.
//
// The question of an agent on the screen comes first, in full. The others
// come from the oldest to the newest, each as one line. After an answer the
// next question is full, because the person answers questions now.
func (q *AskQueue) Next(rows []Row, at AskPlace) (Ask, bool) {
	q.forget(rows)
	var open []Row
	for _, r := range rows {
		if waitsForAnswer(r.Item) && q.gone[askID(r)] != askSig(r) && !q.later[askID(r)] {
			open = append(open, r)
		}
	}
	if len(open) == 0 {
		q.shown, q.full, q.next = "", false, false
		return Ask{}, false
	}
	slices.SortStableFunc(open, func(x, y Row) int {
		for _, on := range []func(Row, AskPlace) bool{askHere, askShown} {
			if hx, hy := on(x, at), on(y, at); hx != hy {
				if hx {
					return -1
				}
				return 1
			}
		}
		return cmp64(x.Item.Since, y.Item.Since)
	})
	i := slices.IndexFunc(open, func(r Row) bool { return askID(r) == q.shown })
	if i < 0 || !q.full && askShown(open[0], at) {
		i = 0
	}
	r := open[i]
	if id := askID(r); id != q.shown {
		q.shown, q.full = id, q.next
	}
	q.full = q.full || askShown(r, at)
	q.next = false
	return Ask{Row: r, Full: q.full && !at.Typing, More: len(open) - 1}, true
}

// Open shows the question of r in full, after a touch on its line.
func (q *AskQueue) Open(r Row) {
	q.shown, q.full = askID(r), true
	delete(q.later, q.shown)
}

// Answered takes r away at once, before the machine confirms it. The next
// question shows in full.
func (q *AskQueue) Answered(r Row) {
	if q.gone == nil {
		q.gone = map[string]string{}
	}
	q.gone[askID(r)] = askSig(r)
	q.shown, q.full, q.next = "", false, true
}

// Failed brings r back, because its answer did not arrive.
func (q *AskQueue) Failed(r Row) {
	delete(q.gone, askID(r))
	q.Open(r)
}

// Later hides r. It stays in the Inbox, and it shows again after Visit.
func (q *AskQueue) Later(r Row) {
	if q.later == nil {
		q.later = map[string]bool{}
	}
	q.later[askID(r)] = true
	q.shown, q.full, q.next = "", false, false
}

// Visit starts again with the questions that the person put off. Call it when
// the app comes back to the screen.
func (q *AskQueue) Visit() { q.later = nil }

func (q *AskQueue) forget(rows []Row) {
	live := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.Item != nil {
			live[askID(r)] = true
		}
	}
	for id := range q.later {
		if !live[id] {
			delete(q.later, id)
		}
	}
	for id := range q.gone {
		if !live[id] {
			delete(q.gone, id)
		}
	}
}

func askID(r Row) string {
	if r.Item == nil {
		return ""
	}
	return r.Machine + "\x00" + r.Item.ID
}

func askHere(r Row, at AskPlace) bool {
	return at.Here.Window != "" && at.Here == agentKey(r)
}

func askShown(r Row, at AskPlace) bool {
	return askHere(r, at) || r.Window() != "" && at.Shown != nil && at.Shown(agentKey(r))
}

func agentKey(r Row) AgentKey { return AgentKey{r.Machine, r.Session(), r.Window()} }
