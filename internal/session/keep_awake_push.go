package session

import (
	"runtime"
	"time"
)

// KeepAwakePayload is the body of MsgKeepAwake: what the dock's keep-awake
// cell shows.
type KeepAwakePayload struct {
	// Mode is daemon.keep_awake: off, busy, agents or on.
	Mode string
	// Held says the daemon holds the machine awake now.
	Held bool
	// Working is how many agent panes work, and Busy how many panes keep the
	// machine awake in the busy mode.
	Working int
	Busy    int
	// Method is the program or call that holds the machine awake.
	Method string
	// Error says why the machine could not be held awake.
	Error string
	// Power is "ac", "battery" or empty when the daemon cannot tell.
	Power string
	// OS is the daemon's GOOS. What a closed lid does depends on it.
	OS string
	// Since is when the current hold started.
	Since time.Time
}

func keepAwakePayload(st awakeStatus) *KeepAwakePayload {
	return &KeepAwakePayload{
		Mode: st.Mode, Held: st.Held, Working: st.Working, Busy: st.Busy,
		Method: st.Method, Error: st.Error, Power: st.Power, OS: runtime.GOOS, Since: st.Since,
	}
}

func (d *Daemon) broadcastKeepAwake(st awakeStatus) {
	msg, err := NewMessage(MsgKeepAwake, keepAwakePayload(st))
	if err != nil {
		return
	}
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	for _, cs := range d.clients {
		if pluginAsksReader(cs) {
			d.queueBroadcast(cs, msg, "broadcastKeepAwake")
		}
	}
}

func (d *Daemon) sendKeepAwake(cs *connState) {
	if d.awake == nil || !pluginAsksReader(cs) {
		return
	}
	_ = d.sendMessage(cs, MsgKeepAwake, keepAwakePayload(d.awake.status()))
}
