package session

import (
	"encoding/json"

	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

func trpVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "trp-pin", scope: scopeOpen, link: needList, returns: "running:bool;pin;addr;port:int", handler: (*Daemon).verbTRPPin},
	})
}

func (d *Daemon) verbTRPPin(_ *connState, _ json.RawMessage) (any, *verbError) {
	in, err := trpinfo.ReadInfo()
	if err != nil {
		return map[string]any{"type": "trp_pin", "running": false}, nil
	}
	return map[string]any{"type": "trp_pin", "running": true, "pin": in.Pin, "addr": in.Addr, "port": in.Port}, nil
}
