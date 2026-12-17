package main

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

type skillCache struct {
	states  []cli.SkillState
	at      time.Time
	reading bool
	running map[string]bool
}

const skillCacheAge = 30 * time.Second

func (a *App) skillStates(now time.Time) []cli.SkillState {
	sc := &a.skills
	if !sc.reading && now.Sub(sc.at) > skillCacheAge {
		sc.at, sc.reading = now, true
		go func() {
			states := cli.SkillStates()
			a.update(func() {
				sc.states, sc.reading = states, false
				if a.setWin != nil {
					a.setWin.Invalidate()
				}
			})
		}()
	}
	return sc.states
}

func (a *App) staleSkills() { a.skills.at = time.Time{} }

func (a *App) runSkill(agent string, run func(string) error, done func(error)) {
	sc := &a.skills
	if sc.running[agent] {
		return
	}
	if sc.running == nil {
		sc.running = map[string]bool{}
	}
	sc.running[agent] = true
	go func() {
		err := run(agent)
		a.update(func() {
			delete(sc.running, agent)
			a.staleSkills()
			done(err)
			if a.setWin != nil {
				a.setWin.Invalidate()
			}
		})
	}()
}

func (a *App) settingsError(err error) {
	switch {
	case err == nil:
	case a.setWin != nil:
		a.ss.toast = err.Error()
	default:
		a.toast(err.Error())
	}
}
