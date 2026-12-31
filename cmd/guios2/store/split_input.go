package store

import "github.com/Gaurav-Gosain/tuios/internal/guios/proto"

type splitInput struct {
	session, target string
	preview         *proto.CreateParams
	keys            []byte
}

func (st *Store) cancelInput(session string) {
	if st.opening != nil && st.opening.session == session {
		st.opening = nil
	}
}

// CancelSplit expires only the request that started the timer.
func (st *Store) CancelSplit(s *Session, p *proto.CreateParams) {
	if s.PendingSplit.Peek() == p {
		s.PendingSplit.Set(nil)
	}
	if st.opening != nil && st.opening.preview == p {
		st.opening = nil
	}
}

// BufferSplit holds input from the active session until the new stream is live.
func (st *Store) BufferSplit(source string, b []byte) bool {
	q := st.opening
	p := st.panes[source]
	if q == nil || p == nil || p.Session != q.session || st.Selected.Peek() != proto.BoxOwner(q.session) {
		return false
	}
	q.keys = append(q.keys, b...)
	return true
}

// FlushSplit runs on both the creation reply and the terminal's first live frame.
func (st *Store) FlushSplit(id string) {
	q := st.opening
	p := st.panes[id]
	if q == nil || id != q.target || p == nil || p.Session != q.session || st.Deliver == nil {
		return
	}
	if st.Deliver(id, q.keys) {
		st.opening = nil
	}
}
