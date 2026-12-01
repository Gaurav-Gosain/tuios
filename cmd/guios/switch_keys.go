package main

import "time"

type switchState struct {
	sid    string
	since  time.Time
	landed bool
}

func (a *App) switchStarted(sid string) {
	a.sw = switchState{sid: sid, since: time.Now()}
	a.holdKeys("switch", switchWait+holdMax, func() bool { return !a.switching() })
}

func (a *App) switchLanded(sid string) {
	if a.sw.sid == sid {
		a.sw.landed = true
	}
}

func (a *App) switching() bool {
	sw := &a.sw
	if sw.sid == "" || sw.sid != a.selected || a.quick.drop {
		return false
	}
	if a.holds[sw.sid] != nil {
		return true
	}
	return !sw.landed && time.Since(sw.since) < switchWait
}
