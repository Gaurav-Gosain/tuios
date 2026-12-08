package session

import (
	"encoding/json"

	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

// RexRunRef names the Rex block of a rex_run attention item: the server by
// the name list-rex gives, the Rex session and its label, and the block.
type RexRunRef struct {
	Server       string `json:"server"`
	Session      string `json:"session_id"`
	SessionLabel string `json:"session_label,omitempty"`
	Block        string `json:"block_id"`
	Command      string `json:"command,omitempty"`
}

func rexRunKey(server, block string) string { return "rex\x00" + server + "\x00" + block }

func (d *Daemon) syncRexRuns() {
	dir := &d.rexDir
	dir.mu.Lock()
	want := map[string]AttentionItem{}
	for _, w := range dir.watches {
		for _, s := range w.sessions {
			for _, b := range s.Blocks {
				if !b.Minimized {
					continue
				}
				ref := &RexRunRef{Server: w.name, Session: s.ID, SessionLabel: s.Label, Block: b.ID, Command: b.Command}
				want[rexRunKey(w.name, b.ID)] = AttentionItem{Kind: AttentionRexRun, Name: b.Name(), Summary: attentionText(b.Command, attentionMaxSummary), Rex: ref}
			}
		}
	}
	if dir.runs == nil {
		dir.runs = map[string]bool{}
	}
	var open, update []AttentionItem
	for key, it := range want {
		if dir.runs[key] {
			update = append(update, it)
			continue
		}
		dir.runs[key] = true
		open = append(open, it)
	}
	var gone []string
	for key := range dir.runs {
		if _, ok := want[key]; !ok {
			delete(dir.runs, key)
			gone = append(gone, key)
		}
	}
	dir.mu.Unlock()
	d.attention.noteRexRuns(open, update, gone)
}

func (a *attentionStore) noteRexRuns(open, update []AttentionItem, gone []string) {
	if a == nil || len(open)+len(update)+len(gone) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, it := range open {
		a.upsertLocked(it)
	}
	for _, it := range update {
		if _, ok := a.byKey[attentionItemKey(&it)]; ok {
			a.upsertLocked(it)
		}
	}
	for _, key := range gone {
		a.closeKeyLocked(key, AttentionClosedResolved)
	}
}

func (d *Daemon) verbRexShow(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Server string `json:"server"`
		Block  string `json:"block_id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	w, ctl := d.rexWatchNamed(p.Server)
	if w == nil {
		return nil, invalidParam("server", "tuios knows no Rex server "+echoName(p.Server)+". Run tuios rex ls to see the servers")
	}
	if ctl == nil {
		return nil, newVerbError(ErrVerbHostUnreachable, "The Rex server "+w.name+" is not connected. Try again when tuios rex ls shows it up.")
	}
	session, layer, minimized := d.rexBlockLayer(w, p.Block)
	if session == "" {
		return nil, invalidParam("block_id", "the Rex server "+w.name+" has no block "+echoName(p.Block))
	}
	if !minimized {
		return map[string]any{"type": "rex_shown", "shown": false}, nil
	}
	if err := ctl.ShowLayer(session, layer, rexCallWait); err != nil {
		if rexclient.ErrorCode(err) != "bad_request" {
			return nil, newVerbError(ErrVerbCommandFailed, "Rex did not show the block: "+err.Error())
		}
		if err := ctl.SetLayerState(session, layer, "normal", rexCallWait); err != nil {
			return nil, newVerbError(ErrVerbCommandFailed, "Rex did not show the block: "+err.Error())
		}
	}
	if err := ctl.FocusBlock(rexclient.Block{SessionID: session, BlockID: p.Block}, rexCallWait); err != nil {
		return nil, newVerbError(ErrVerbCommandFailed, "Rex did not focus the block: "+err.Error())
	}
	return map[string]any{"type": "rex_shown", "shown": true}, nil
}

func (d *Daemon) rexBlockLayer(w *rexWatch, block string) (session, layer string, minimized bool) {
	d.rexDir.mu.Lock()
	defer d.rexDir.mu.Unlock()
	for _, s := range w.sessions {
		for _, b := range s.Blocks {
			if b.ID == block {
				return s.ID, b.LayerID, b.Minimized
			}
		}
	}
	return "", "", false
}
