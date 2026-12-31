package session

import (
	"crypto/subtle"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func (d *Daemon) verbApplyPairing(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Device  string   `json:"device"`
		Pair    string   `json:"pair"`
		Allow   []string `json:"allow"`
		Check   bool     `json:"check"`
		Old     []string `json:"replaces"`
		Folders []string `json:"files_roots"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	link := cs != nil && (cs.viaLink || cs.pluginBound.Load() != nil || cs.tokenBound.Load() != nil)
	if link || (!p.Check && !d.mayActAsHuman(cs)) {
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
	if !pairedTable(cfg.Hosts, p.Device, p.Pair, p.Allow) {
		return nil, hintedVerbError(ErrVerbCommandFailed, "[hosts."+p.Device+"] in config.toml is not the table of this pairing, so nothing was applied", &VerbHint{
			Detail: "Look at the table. Then run tuios config apply from a terminal outside tuios.",
		})
	}

	cur, hosts := d.linkPoliciesInForce(), HostsFromConfig(cfg)
	if p.Check {
		waiting := d.narrowLinkPolicies(cur, cfg.Hosts)
		waits := waiting[p.Device] || d.hostWaits(p.Device, hosts)
		return pairingReply(p.Device, d.linkPoliciesInForce(), waits, waits || len(waiting) > 0 || d.configWaiting()), nil
	}
	accepted := withPairing(cur, cfg.Hosts, p.Device, p.Pair, p.Allow, p.Old)
	if p.Folders != nil {
		h := accepted[p.Device]
		file := cfg.Hosts[p.Device]
		if !slices.Equal(file.FilesRoots, p.Folders) || !slices.Equal(file.FilesReadRoots, p.Folders) {
			return nil, newVerbError(ErrVerbForbidden, "The folders changed. Pair the device again.")
		}
		h.FilesRoots, h.FilesReadRoots = p.Folders, p.Folders
		accepted[p.Device] = h
	}
	waiting := d.narrowLinkPolicies(accepted, cfg.Hosts)
	hostsWait := d.reloadHosts(hosts)
	d.hostsWaiting.Store(len(waiting) > 0 || hostsWait)
	d.noteConfigWaiting()
	logPrintf("[FEDERATION] The pairing of %s was applied by the person", p.Device)
	return pairingReply(p.Device, d.linkPoliciesInForce(), waiting[p.Device] || d.hostWaits(p.Device, hosts), d.configWaiting()), nil
}

func pairingReply(device string, inForce linkPolicyTable, waits, stillWaiting bool) map[string]any {
	return map[string]any{
		"type":          "pairing_applied",
		"device":        device,
		"allow":         config.LinkPolicyFor(inForce, device).Allow,
		"waits":         waits,
		"still_waiting": stillWaiting,
	}
}

func (d *Daemon) hostWaits(name string, hosts []federation.Host) bool {
	if d.federation == nil {
		return false
	}
	return slices.ContainsFunc(hosts, func(h federation.Host) bool {
		if !strings.EqualFold(strings.TrimSpace(h.Name), name) {
			return false
		}
		now, err := d.federation.Table().Lookup(strings.TrimSpace(h.Name))
		return err != nil || !federation.SameHost(now, h)
	})
}

func withPairing(cur linkPolicyTable, file map[string]config.HostConfig, device, pair string, allow, replaces []string) linkPolicyTable {
	out := make(linkPolicyTable, len(cur)+1)
	var before []config.HostConfig
	for _, key := range slices.Sorted(maps.Keys(cur)) {
		same := func(name string) bool { return strings.EqualFold(name, key) }
		replaced := key != config.LinkPolicyDefaultName && slices.ContainsFunc(replaces, same)
		if same(device) || replaced {
			before = append(before, cur[key])
		}
		gone := replaced && !slices.ContainsFunc(slices.Collect(maps.Keys(file)), same)
		if !same(device) && !gone {
			out[key] = cur[key]
		}
	}
	var h config.HostConfig
	for i, was := range before {
		if i == 0 {
			h = was
			continue
		}
		all := cur[config.LinkPolicyDefaultName]
		both, _ := narrowedLinkPolicies(linkPolicyTable{config.LinkPolicyDefaultName: all, device: h}, linkPolicyTable{config.LinkPolicyDefaultName: all, device: was})
		h = both[device]
	}
	h.Allow, h.AllowWithKey, h.Pair = append([]string{}, allow...), nil, pair
	out[device] = h
	return out
}

func pairedTable(hosts map[string]config.HostConfig, device, pair string, allow []string) bool {
	for key := range hosts {
		if key != device && strings.EqualFold(key, device) {
			return false
		}
	}
	h := hosts[device]
	return subtle.ConstantTimeCompare([]byte(h.Pair), []byte(pair)) == 1 && sameWords(h.Allow, allow)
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
