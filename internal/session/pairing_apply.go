package session

import (
	"crypto/subtle"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func (d *Daemon) verbApplyPairing(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Device string   `json:"device"`
		Pair   string   `json:"pair"`
		Allow  []string `json:"allow"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if !d.mayActAsHuman(cs) || (cs != nil && cs.viaLink) {
		return nil, hintedVerbError(ErrVerbForbidden, "apply-pairing is for the person: the caller runs inside a pane of this daemon or over a link", &VerbHint{
			Detail: "Nothing was applied. Run tuios config apply from a terminal outside tuios, or restart the daemon.",
		})
	}
	if p.Device == "" || p.Device == config.LinkPolicyDefaultName || p.Pair == "" {
		return nil, newVerbError(ErrVerbInvalidParams, "apply-pairing needs the name of the device and the id of its pairing")
	}
	if d.configPath == "" {
		return nil, newVerbError(ErrVerbCommandFailed, "this daemon reads no config file")
	}
	d.configMu.Lock()
	defer d.configMu.Unlock()
	_, cfg, verr := d.readConfigToApply()
	if verr != nil {
		return nil, verr
	}
	if !pairedTable(cfg.Hosts[p.Device], p.Pair, p.Allow) {
		return nil, hintedVerbError(ErrVerbCommandFailed, "[hosts."+p.Device+"] in config.toml is not the table of this pairing, so nothing was applied", &VerbHint{
			Detail: "Look at the table. Then run tuios config apply from a terminal outside tuios.",
		})
	}

	table := linkPolicyTable{}
	if t := d.linkPolicies.Load(); t != nil {
		maps.Copy(table, *t)
	}
	table[p.Device] = config.HostConfig{Allow: slices.Clone(p.Allow), Pair: p.Pair}
	d.linkPolicies.Store(&table)
	policyWaits := d.reloadLinkPolicies(cfg.Hosts)
	hostsWait := d.reloadHosts(HostsFromConfig(cfg))
	d.hostsWaiting.Store(policyWaits || hostsWait)
	d.noteConfigWaiting()
	logPrintf("[FEDERATION] The pairing of %s was applied by the person", p.Device)

	return map[string]any{
		"type":          "pairing_applied",
		"device":        p.Device,
		"allow":         config.LinkPolicyFor(*d.linkPolicies.Load(), p.Device).Allow,
		"still_waiting": d.configWaiting(),
	}, nil
}

func pairedTable(h config.HostConfig, pair string, allow []string) bool {
	if subtle.ConstantTimeCompare([]byte(h.Pair), []byte(pair)) != 1 || !sameWords(h.Allow, allow) {
		return false
	}
	h.Pair, h.Allow = "", nil
	return reflect.DeepEqual(h, config.HostConfig{})
}

func sameWords(a, b []string) bool {
	sorted := func(in []string) []string {
		out := make([]string, 0, len(in))
		for _, s := range in {
			out = append(out, strings.TrimSpace(s))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(sorted(a), sorted(b))
}
