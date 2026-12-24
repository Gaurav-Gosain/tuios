package session

import (
	"encoding/json"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

func rexVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "list-rex", scope: scopeGlobal, link: needList, params: "all:bool=false", returns: "servers:[]object", handler: (*Daemon).verbListRex},
		{name: "rex-pane", scope: scopeOpen, link: needNothing, params: "target;*endpoint;*session_id;*block_id", returns: "window_id", handler: (*Daemon).verbRexPane},
		{name: "rex-show", scope: scopeDeny, link: needOpen, params: "*server;*block_id", returns: "shown:bool", handler: (*Daemon).verbRexShow},
		{name: "rex-close", scope: scopeDeny, link: needOpen, params: "*server;*block_id", returns: "closed:bool", handler: (*Daemon).verbRexClose},
	})
}

func (d *Daemon) verbListRex(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		All bool `json:"all"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	return map[string]any{"type": "rex_list", "servers": d.rexServers(p.All)}, nil
}

func (d *Daemon) verbRexPane(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Target   string `json:"target"`
		Endpoint string `json:"endpoint"`
		Session  string `json:"session_id"`
		Block    string `json:"block_id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	ref := d.callerPaneRef(cs)
	if ref == nil {
		return nil, invalidParam("block_id", "rex-pane reports the Rex block of the pane that calls it. Call it from a tuios pane")
	}
	if !strings.HasPrefix(p.Block, "block:") || !strings.HasPrefix(p.Session, "session:") {
		return nil, invalidParam("block_id", "block_id is a Rex block id, such as block:01a2..., and session_id a Rex session id")
	}
	d.noteRexPane(ref.Window, rexPaneLink{Endpoint: p.Endpoint, Target: p.Target, Session: p.Session, Block: p.Block})
	return map[string]any{"type": "rex_pane", "window_id": ref.Window}, nil
}

func (d *Daemon) verbRexClose(_ *connState, params json.RawMessage) (any, *verbError) {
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
	session := d.rexBlockSession(w, p.Block)
	if session == "" {
		return nil, invalidParam("block_id", "the Rex server "+w.name+" has no block "+echoName(p.Block))
	}
	if err := ctl.CloseBlock(rexclient.Block{SessionID: session, BlockID: p.Block}, rexCallWait); err != nil {
		return nil, newVerbError(ErrVerbCommandFailed, "Rex did not close the block: "+err.Error())
	}
	return map[string]any{"type": "rex_closed", "closed": true}, nil
}

func (d *Daemon) rexBlockSession(w *rexWatch, block string) string {
	d.rexDir.mu.Lock()
	defer d.rexDir.mu.Unlock()
	for _, s := range w.sessions {
		for _, b := range s.Blocks {
			if b.ID == block {
				return s.ID
			}
		}
	}
	return ""
}
