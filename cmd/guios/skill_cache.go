package main

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

type skillCache struct {
	states  []cli.SkillState
	at      time.Time
	reading bool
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
