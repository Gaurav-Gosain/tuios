package main

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

type skillCache struct {
	states  []cli.SkillState
	read    bool
	reading bool
	at      time.Time
	busy    map[string]bool
}

const skillCacheAge = 30 * time.Second

func (in *skillCache) get(now time.Time, read func() []cli.SkillState, post func(func())) ([]cli.SkillState, bool) {
	if !in.reading && (in.at.IsZero() || now.Sub(in.at) > skillCacheAge) {
		in.at, in.reading = now, true
		go func() {
			states := read()
			post(func() { in.states, in.read, in.reading = states, true, false })
		}()
	}
	return in.states, in.read
}

func (in *skillCache) stale() { in.at = time.Time{} }

func (a *App) skillStates(now time.Time) ([]cli.SkillState, bool) {
	return a.integ.get(now, cli.SkillStates, func(fn func()) {
		a.update(func() {
			fn()
			if a.setWin != nil {
				a.setWin.Invalidate()
			}
		})
	})
}

func (a *App) skillAction(run func(string) error, agent string) {
	in := &a.integ
	if in.busy[agent] {
		return
	}
	if in.busy == nil {
		in.busy = map[string]bool{}
	}
	in.busy[agent] = true
	go func() {
		err := run(agent)
		a.update(func() {
			delete(in.busy, agent)
			if err != nil && a.setWin != nil {
				a.ss.toast = err.Error()
			}
			in.stale()
			if a.setWin != nil {
				a.setWin.Invalidate()
			}
		})
	}()
}
