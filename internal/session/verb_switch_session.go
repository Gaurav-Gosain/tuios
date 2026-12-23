package session

import (
	"encoding/json"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/google/uuid"
)

type switchSessionParams struct {
	Name    string `json:"name"`
	Host    string `json:"host"`
	Create  bool   `json:"create"`
	Cwd     string `json:"cwd"`
	Session string `json:"session"`
	Client  string `json:"client"`
	Window  string `json:"window"`
}

func (d *Daemon) verbSwitchSession(cs *connState, params json.RawMessage) (any, *verbError) {
	var p switchSessionParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	p.Name = strings.TrimSpace(p.Name)
	p.Host = strings.TrimSpace(p.Host)
	if p.Name == "" {
		return nil, invalidParam("name", "name is the session to switch to and cannot be empty")
	}
	if p.Cwd != "" && !p.Create {
		return nil, invalidParam("cwd", "cwd is the directory of a session create makes, so it needs create")
	}
	if p.Window != "" && p.Create {
		return nil, invalidParam("window", "window is a pane of a session that exists, so it does not go with create")
	}

	tui, verr := d.switchTarget(cs, p)
	if verr != nil {
		return nil, verr
	}
	clientID := tui.clientID
	p.Host = switchHost(tui, p.Host)

	if p.Host != "" {
		return d.switchToHost(tui, p)
	}

	created := false
	sess, _ := d.manager.ResolveSession(p.Name)
	if sess == nil {
		if !p.Create {
			available := d.sessionNames()
			return nil, hintedVerbError(ErrVerbSessionNotFound, "session "+echoName(p.Name)+" not found", &VerbHint{
				Param:      "name",
				Command:    "tuios switch-session --create " + p.Name,
				DidYouMean: closestMatch(p.Name, available),
				Available:  available,
				Detail:     "the name matches no live session. Pass create to make it, with cwd for the directory it starts in.",
			})
		}
		args := map[string]any{"name": p.Name}
		if p.Cwd != "" {
			args["cwd"] = p.Cwd
		}
		raw, _ := jsonx.Marshal(args)
		if _, verr := d.verbNewSession(cs, raw); verr != nil {
			if verr.Code != ErrVerbSessionExists {
				return nil, verr
			}
		} else {
			created = true
		}
		if sess, _ = d.manager.ResolveSession(p.Name); sess == nil {
			return nil, newVerbError(ErrVerbInternal, "session "+echoName(p.Name)+" was created and is gone")
		}
	}

	pane := ""
	if p.Window != "" {
		state := sess.GetState()
		idx, err := findWindowStateIndex(state.Windows, p.Window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		pane = state.Windows[idx].ID
	}

	out := map[string]any{
		"type":      "session_switched",
		"session":   sess.Name(),
		"client_id": clientID,
		"created":   created,
	}
	if connSessionID(tui) == sess.ID && pane == "" {
		out["already"] = true
		return out, nil
	}

	res, err := d.routeToTUISync(tui, uuid.New().String(), &RemoteCommandPayload{
		CommandType: "switch_session",
		TapeArgs:    switchArgs(sess.Name(), "", false, "", pane),
	}, routedVerbTimeout)
	if err != nil {
		return nil, newVerbError(ErrVerbCommandFailed, err.Error())
	}
	if !res.Success {
		return nil, newVerbError(ErrVerbCommandFailed, nonEmpty(res.Message, "the client refused the switch"))
	}
	if asked, _ := res.Data["asked"].(bool); asked {
		return switchAsked(tui, p), nil
	}
	if !sess.waitChange(routedVerbTimeout, func() bool { return connSessionID(tui) == sess.ID }) {
		return nil, newVerbError(ErrVerbCommandFailed, "the client did not switch to "+sess.Name()+". Its screen says why")
	}
	return out, nil
}

func (d *Daemon) switchToHost(tui *connState, p switchSessionParams) (any, *verbError) {
	res, err := d.routeToTUISync(tui, uuid.New().String(), &RemoteCommandPayload{
		CommandType: "switch_session",
		TapeArgs:    switchArgs(p.Name, p.Host, p.Create, p.Cwd, p.Window),
	}, routedVerbTimeout)
	if err != nil {
		return nil, newVerbError(ErrVerbCommandFailed, err.Error())
	}
	if !res.Success {
		return nil, newVerbError(ErrVerbCommandFailed, nonEmpty(res.Message, "the client refused the switch"))
	}
	if asked, _ := res.Data["asked"].(bool); asked {
		return switchAsked(tui, p), nil
	}
	return map[string]any{
		"type":      "session_switched",
		"session":   p.Name,
		"host":      p.Host,
		"client_id": tui.clientID,
	}, nil
}

const switchArgCount = 5

func switchHost(tui *connState, host string) string {
	if host == federation.LocalHostName && !tui.viaLink {
		return ""
	}
	return host
}

func switchArgs(name, host string, create bool, cwd, pane string) []string {
	args := [switchArgCount]string{name, host, "", cwd, pane}
	if create {
		args[2] = "create"
	}
	return args[:]
}

func switchAsked(tui *connState, p switchSessionParams) map[string]any {
	out := map[string]any{"type": "switch_asked", "asked": true, "session": p.Name, "client_id": tui.clientID}
	if p.Host != "" {
		out["host"] = p.Host
	}
	return out
}

func (d *Daemon) switchTarget(cs *connState, p switchSessionParams) (*connState, *verbError) {
	if p.Client != "" {
		tui, verr := d.attachedClientByID(p.Client)
		if verr == nil && !canSwitch(tui) {
			return nil, hintedVerbError(ErrVerbNeedsClient, "client "+echoName(p.Client)+" shows a preview or lost its link, so it cannot switch", &VerbHint{
				Param:   "client",
				Command: "tuios list-clients",
			})
		}
		return tui, verr
	}
	if p.Session != "" {
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		if tui := d.findTUIClient(sess.ID); tui != nil {
			return tui, nil
		}
		return nil, hintedVerbError(ErrVerbNeedsClient, "no client is attached to session "+sess.Name(), &VerbHint{
			Command: "tuios list-clients",
			Detail:  "switch-session moves a client that shows a session. Name a session a client shows, or a client by its id.",
		})
	}
	if fromPane, window := d.peerPane(cs); fromPane && window != "" {
		if from := d.sessionHoldingWindow(window); from != nil {
			if tui := d.findTUIClient(from.ID); tui != nil {
				return tui, nil
			}
			return nil, hintedVerbError(ErrVerbNeedsClient, "no client is attached to this pane's session, "+from.Name(), &VerbHint{
				Command: "tuios list-clients",
				Detail:  "switch-session moves the client that shows the pane's session, and none does. Name another session with -s, or a client with --client.",
			})
		}
	}
	var people, watchers []*connState
	d.clientsMu.RLock()
	for _, c := range d.clients {
		c.mu.Lock()
		watches := c.viewOnly
		c.mu.Unlock()
		switch {
		case !canSwitch(c):
		case watches:
			watchers = append(watchers, c)
		default:
			people = append(people, c)
		}
	}
	d.clientsMu.RUnlock()
	if len(people) == 0 {
		people = watchers
	}
	switch len(people) {
	case 1:
		return people[0], nil
	case 0:
		return nil, hintedVerbError(ErrVerbNeedsClient, "no client is attached to switch", &VerbHint{
			Command: "tuios attach",
			Detail:  "switch-session moves a client that is attached. Attach one, or use tuios attach to open the session here.",
		})
	}
	return nil, hintedVerbError(ErrVerbInvalidParams, "several clients are attached, so the one to switch must be named", &VerbHint{
		Param:   "session",
		Command: "tuios list-clients",
		Detail:  "Name the session the client shows with -s, or the client with --client.",
	})
}

func canSwitch(c *connState) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.isTUIClient && c.attached && !c.passive && !c.away
}

func connSessionID(c *connState) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.attached {
		return ""
	}
	return c.sessionID
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
