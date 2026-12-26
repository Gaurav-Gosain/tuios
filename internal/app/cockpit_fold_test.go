package app

import "testing"

// TestCockpitListKeepsItsRows draws the agents list at many heights without a
// change of state. The list must have the same rows in each frame.
func TestCockpitListKeepsItsRows(t *testing.T) {
	for _, n := range []int{12, 24, 48} {
		for h := 20; h <= 90; h += 2 {
			m := crewMapOS(t, 200, h, crewStar(n))
			m.crewShow(false)
			for range 3 {
				m.renderInbox()
			}
			one, rows := m.Inbox.ck.oneLine, len(m.Inbox.ck.rows)
			for range 3 {
				m.renderInbox()
				if ck := &m.Inbox.ck; ck.oneLine != one || len(ck.rows) != rows {
					t.Fatalf("%d agents, %d lines: %d rows became %d without a change", n, h, rows, len(ck.rows))
				}
			}
		}
	}
}
