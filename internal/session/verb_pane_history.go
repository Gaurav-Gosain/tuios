package session

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"

	"tuios.dev/vt/snapshot"
)

const (
	paneFrameHistory   = 'H'
	paneHistoryDefault = 500
	paneHistoryMax     = 2000
)

// ErrVerbNoRowIDs refuses pane-history on a pane whose emulator gives its
// history rows no ids.
const ErrVerbNoRowIDs = "no_row_ids"

type historyCounter interface{ HistoryDropped() int64 }

func snapshotScrollbackFirst(sbLen, maxScrollback int) int {
	if maxScrollback == 0 {
		maxScrollback = DefaultStateScrollback
	}
	if maxScrollback < 0 {
		return sbLen
	}
	if sbLen > maxScrollback {
		return sbLen - maxScrollback
	}
	return 0
}

// GetTerminalStateIDs is GetTerminalState for a stream: it also returns the
// id of the first history row the state carries, and false when the pane's
// emulator gives no ids.
func (p *PTY) GetTerminalStateIDs(maxScrollback int) (*TerminalState, int64, bool) {
	p.terminalMu.RLock()
	if p.terminal == nil {
		p.terminalMu.RUnlock()
		return nil, 0, false
	}
	state, finish := snapshot.CapturePacked(p.terminal, p.terminal.Width(), p.terminal.Height(), maxScrollback, 0)
	state.Seq = p.vtSeq
	hc, ok := p.terminal.(historyCounter)
	var first int64
	if ok {
		first = hc.HistoryDropped() + int64(snapshotScrollbackFirst(state.ScrollbackLen, maxScrollback))
	}
	p.terminalMu.RUnlock()
	finish()
	return state, first, ok
}

func (ps *paneStream) writeHistoryID() error {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(ps.snapFirst))
	return ps.writeFrame(paneFrameHistory, b[:])
}

func (d *Daemon) verbPaneHistory(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Before  *int64 `json:"before"`
		Count   int    `json:"count"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Before == nil {
		return nil, invalidParam("before", "pane-history needs before: the id of the oldest history row the caller holds, from the H frame or the last reply's first.")
	}
	if p.Count < 0 || p.Count > paneHistoryMax {
		return nil, invalidParam("count", "count is how many rows to return, 1 to 2000.")
	}
	if p.Count == 0 {
		p.Count = paneHistoryDefault
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	_, pty, verr := d.resolveWindowPTY(sess, p.Window)
	if verr != nil {
		return nil, verr
	}
	rows, first, oldest, ok := pty.historyRows(*p.Before, p.Count)
	if !ok {
		return nil, newVerbError(ErrVerbNoRowIDs, "this pane's emulator gives its history rows no ids. Read the history with capture-pane instead")
	}
	return map[string]any{
		"rows":   rows,
		"first":  first,
		"count":  int64(*p.Before) - first,
		"oldest": oldest,
	}, nil
}

func (p *PTY) historyRows(before int64, count int) (rows string, first, oldest int64, ok bool) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	t := p.terminal
	if t == nil {
		return "", 0, 0, false
	}
	hc, ok := t.(historyCounter)
	if !ok {
		return "", 0, 0, false
	}
	base, n := hc.HistoryDropped(), t.ScrollbackLen()
	end := int(min(max(before-base, 0), int64(n)))
	start := max(end-count, 0)
	wrapped := make([]bool, end-start)
	for i := range wrapped {
		wrapped[i], _ = t.ScrollbackSoftWrapped(start + i)
	}
	var b strings.Builder
	styledHistory(t, start, end, func(i int, row []byte) bool {
		if wrapped[i-start] && i+1 < n {
			b.Write(row)
			return true
		}
		b.Write(bytes.TrimRight(row, " "))
		b.WriteString("\r\n")
		return true
	})
	return b.String(), base + int64(start), base, true
}
