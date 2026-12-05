package main

import (
	"context"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type (
	Remote     = dc.Remote
	SessionRow = dc.SessionRow
	Agent      = dc.Agent
	Prompt     = dc.Prompt
	Event      = dc.Event
)

func newRemote(t dc.Transport) *Remote { return dc.NewRemote(t, appVersion) }

func watchAgents(ctx context.Context, r *Remote, fn func(Event)) {
	r.Watch(ctx, []string{dc.EventAgentState}, fn)
}
