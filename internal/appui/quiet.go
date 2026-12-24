package appui

import (
	"slices"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// QuietMost is how long an agent without news still counts as at work.
const QuietMost = time.Hour

func keepWork(ag *dc.Agent, was *dc.Agent, now time.Time) {
	if ag.State != dc.AgentUnknown {
		ag.QuietSince = 0
		return
	}
	worked := was != nil && was.State == dc.AgentWorking
	if !worked && ag.Reason != "silent" && ag.Reason != "no_output" {
		return
	}
	since := ag.LastHeard
	if since == 0 && worked {
		since = was.QuietSince
	}
	if since == 0 {
		since = now.UnixNano()
	}
	ag.QuietSince = since
	if now.Sub(time.Unix(0, since)) >= QuietMost {
		return
	}
	ag.State = dc.AgentWorking
	if worked {
		ag.StateAt = was.StateAt
	}
}

func keepWorks(list, was []dc.Agent, now time.Time) {
	for i := range list {
		if list[i].State != dc.AgentUnknown {
			continue
		}
		var old *dc.Agent
		if j := slices.IndexFunc(was, func(x dc.Agent) bool { return x.Key() == list[i].Key() }); j >= 0 {
			old = &was[j]
		}
		keepWork(&list[i], old, now)
	}
}
