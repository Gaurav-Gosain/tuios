package session

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const reportedUnsaved = "tuios cannot confirm the save. A crash can lose this. Check the disk."

func (s *Session) saveSoonWith(window string) {
	saved := s.savedWindows.Load()
	if saved == nil || window != "" && window != AgentInboxHuman && !slices.Contains(*saved, window) {
		s.mustSave.Add(1)
	}
}

func (s *Session) saveReported() bool {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	want := s.mustSave.Load()
	if s.didSave.Load() >= want {
		return true
	}
	state := s.ResurrectionState()
	if state.Name != s.Name() || s.discardHistory.Load() || s.holdingCheckpoint() || s.writeStateLocked(state, false) != nil {
		return false
	}
	s.didSave.Store(want)
	return true
}

func (d *Daemon) saveReportedBy(deadline time.Time) bool {
	done := make(chan bool, 1)
	go func() {
		ok := true
		for _, sess := range d.manager.AllSessions() {
			if sess.didSave.Load() < sess.mustSave.Load() {
				ok = sess.saveReported() && ok
			}
		}
		done <- ok
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(time.Until(deadline)):
		return false
	}
}

func (d *Daemon) confirmReported(verb string, result any) any {
	if on, _ := d.log.state(); !on || !verbHas(verb, ruleSaves) {
		return result
	}
	deadline := time.Now().Add(saveReplyWait)
	saved := d.saveReportedBy(deadline)
	if d.log.writtenBy(deadline) && saved {
		return result
	}
	LogError("%s answered before its change was saved", verb)
	var out map[string]any
	if data, err := jsonx.Marshal(result); err != nil || jsonx.Unmarshal(data, &out) != nil || out == nil {
		return result
	}
	out["saved"], out["warning"] = false, reportedUnsaved
	return out
}
