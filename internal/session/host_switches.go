package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/adrg/xdg"
)

const hostSwitchesFile = "tuios/hosts-state.json"

type hostSwitches struct {
	Disconnected []string `json:"disconnected,omitempty"`
	Muted        []string `json:"muted,omitempty"`
}

var hostSwitchesPath = func() string {
	return filepath.Join(xdg.StateHome, hostSwitchesFile)
}

func (d *Daemon) loadHostSwitches() {
	if d.federation == nil {
		return
	}
	data, err := os.ReadFile(hostSwitchesPath())
	if err != nil {
		return
	}
	var sw hostSwitches
	if jsonx.Unmarshal(data, &sw) != nil {
		return
	}
	d.federation.SetDisconnected(sw.Disconnected)
	for _, h := range sw.Muted {
		d.attention.setHostMuted(h, true)
	}
}

func (d *Daemon) saveHostSwitches() {
	d.hostSwitchesMu.Lock()
	defer d.hostSwitchesMu.Unlock()
	var sw hostSwitches
	for _, h := range d.federation.Table().Names() {
		if d.federation.Disconnected(h) {
			sw.Disconnected = append(sw.Disconnected, h)
		}
		if d.attention.hostMuted(h) {
			sw.Muted = append(sw.Muted, h)
		}
	}
	path := hostSwitchesPath()
	if len(sw.Disconnected) == 0 && len(sw.Muted) == 0 {
		_ = os.Remove(path)
		return
	}
	data, err := jsonx.Marshal(sw)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func hostSwitchVerbs() map[string]verbEntry {
	host := verbParam{Name: "host", Type: "string", Required: true}
	row := []verbParam{
		{Name: "host", Type: "string"},
		{Name: "status", Type: "string"},
		{Name: "muted", Type: "bool"},
	}
	return map[string]verbEntry{
		"disconnect-host": {
			scope:   scopeDeny,
			link:    needRelay,
			params:  []verbParam{host},
			returns: row,
			handler: (*Daemon).verbDisconnectHost,
		},
		"connect-host": {
			scope:   scopeDeny,
			link:    needRelay,
			params:  []verbParam{host},
			returns: row,
			handler: (*Daemon).verbConnectHost,
		},
		"mute-host": {
			scope: scopeDeny,
			link:  needRelay,
			params: []verbParam{
				host,
				{Name: "muted", Type: "bool", Default: "true"},
			},
			returns: row,
			handler: (*Daemon).verbMuteHost,
		},
	}
}

func (d *Daemon) hostSwitchParams(params json.RawMessage, p any, host *string) *verbError {
	if verr := decodeParams(params, p); verr != nil {
		return verr
	}
	if *host == "" || *host == federation.LocalHostName {
		return newVerbError(ErrVerbInvalidParams, "name a host from the [hosts] table. This machine has no link.")
	}
	return d.checkHostParam(*host)
}

func (d *Daemon) hostSwitchRow(host string) map[string]any {
	out := map[string]any{"host": host, "muted": d.attention.hostMuted(host)}
	if r, ok := d.federation.Report(host); ok {
		out["status"] = r.Status
	}
	return out
}

func (d *Daemon) verbDisconnectHost(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Host string `json:"host"`
	}
	if verr := d.hostSwitchParams(params, &p, &p.Host); verr != nil {
		return nil, verr
	}
	d.federation.Disconnect(p.Host)
	d.saveHostSwitches()
	return d.hostSwitchRow(p.Host), nil
}

func (d *Daemon) verbConnectHost(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Host string `json:"host"`
	}
	if verr := d.hostSwitchParams(params, &p, &p.Host); verr != nil {
		return nil, verr
	}
	d.federation.Connect(p.Host)
	d.saveHostSwitches()
	d.fleet.publishChanged(p.Host, "")
	return d.hostSwitchRow(p.Host), nil
}

func (d *Daemon) verbMuteHost(_ *connState, params json.RawMessage) (any, *verbError) {
	p := struct {
		Host  string `json:"host"`
		Muted *bool  `json:"muted"`
	}{}
	if verr := d.hostSwitchParams(params, &p, &p.Host); verr != nil {
		return nil, verr
	}
	on := p.Muted == nil || *p.Muted
	d.attention.setHostMuted(p.Host, on)
	d.saveHostSwitches()
	d.fleet.publishChanged(p.Host, "")
	return d.hostSwitchRow(p.Host), nil
}

func hostMutedKind(kind string) bool {
	return slices.Contains([]string{AttentionFinished, AttentionErrored, AttentionResume, AttentionMail, AttentionCommand}, kind)
}

func (a *attentionStore) hostMuted(host string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.muted[host]
}

func (a *attentionStore) setHostMuted(host string, on bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if on == a.muted[host] {
		return
	}
	if !on {
		delete(a.muted, host)
		for id, it := range a.hostMutedItems {
			if it.Host == host {
				delete(a.hostMutedItems, id)
				a.upsertHostLocked(it, true)
			}
		}
		return
	}
	a.muted[host] = true
	for _, id := range a.hostIDsLocked(host) {
		if it := a.hostItems[id]; hostMutedKind(it.Kind) {
			a.hostMutedItems[id] = *it
			a.closeHostLocked(id, AttentionClosedDismissed)
		}
	}
}

func (a *attentionStore) muteHostItemLocked(it AttentionItem) bool {
	if !a.muted[it.Host] || !hostMutedKind(it.Kind) {
		delete(a.hostMutedItems, it.ID)
		return false
	}
	a.hostMutedItems[it.ID] = it
	a.closeHostLocked(it.ID, AttentionClosedDismissed)
	return true
}
