package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type savedLimits struct {
	Strict   bool     `json:"strict"`
	Grants   []string `json:"grants"`
	Agents   []string `json:"agent_grants"`
	Unplaced []string `json:"unplaced_grants"`
	MaxDepth int      `json:"max_depth"`
	Worktree *string  `json:"worktree_path,omitempty"`
}

func (l paneLimits) saved() *savedLimits {
	s := &savedLimits{Strict: l.strict, Grants: l.pane.Names(), Agents: l.child.Names(), Unplaced: l.unplaced.Names(), MaxDepth: l.depth, Worktree: &l.worktree}
	if !l.strict {
		s.Grants = s.Unplaced
	}
	return s
}

func (s *savedLimits) limits() paneLimits {
	l := paneLimits{paneRules{strict: s.Strict, pane: GrantAdmin, child: GrantAdmin, unplaced: grantsFromNames(s.Grants)}, s.MaxDepth, ""}
	if s.Strict {
		l.pane = l.unplaced
	}
	if s.Agents != nil {
		l.child, l.unplaced = grantsFromNames(s.Agents), grantsFromNames(s.Unplaced)
	}
	if s.Worktree != nil {
		l.worktree = *s.Worktree
	}
	return l
}

func appliedGrantsPath() string {
	return filepath.Join(getResurrectionDir(), "grants", "applied.json")
}

func (d *Daemon) recordLimits() {
	if data, err := jsonx.Marshal(d.limitsInForce().saved()); err == nil {
		_ = atomicfile.WritePrivate(appliedGrantsPath(), data, false)
	}
}

const grantsWidenedNote = "Panes or agents hold more than when tuios last ran, because config.toml changed. Check [agents.permissions], agents.max_depth and [worktree] path if you did not do this."

func (d *Daemon) checkGrantsSinceLastRun() {
	var prev savedLimits
	if data, err := os.ReadFile(appliedGrantsPath()); err == nil && jsonx.Unmarshal(data, &prev) == nil {
		now := d.limitsInForce()
		if prev.Worktree == nil {
			prev.Worktree = &now.worktree
		}
		if d.configUnread.Load() {
			d.setLimits(prev.limits())
			return
		}
		if _, wider := prev.limits().narrow(now); wider {
			d.grantsWidenedAtStart.Store(true)
			logPrintf("%s Panes on the default hold %s.", grantsWidenedNote, now.pane.String())
			d.attention.noteConfigNotice(configWidenedNotice, grantsWidenedNote)
		}
	}
	d.recordLimits()
}

func (d *Daemon) keepLimits(was *savedLimits) {
	if was == nil {
		d.checkGrantsSinceLastRun()
		return
	}
	file := d.limitsInForce()
	d.setLimits(was.limits())
	if !d.configUnread.Load() {
		d.proposeLimits(file, false)
	}
	d.noteConfigWaiting()
}

const (
	configWidenedNotice = "config.toml"
	configWaitsNotice   = "config.toml change waits"
	configUnreadNotice  = "config.toml does not load"
)

const configUnreadNote = "config.toml has an error, so tuios started without it. Panes and agents keep their grants. Repair the file, then run tuios config apply in a terminal outside tuios."

func (d *Daemon) noteConfigUnread() {
	if d.configUnread.Load() {
		d.attention.noteConfigNotice(configUnreadNotice, configUnreadNote)
		return
	}
	d.attention.closeConfigNotice(configUnreadNotice)
}

const configWaitsNote = "Run tuios config apply in a terminal outside tuios. The change gives panes, other machines or a notification address more, or adds a command to run. So it waits for you."

func (a *attentionStore) closeConfigNotice(name string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionItemKey(&AttentionItem{Kind: AttentionErrored, Name: name}), AttentionClosedResolved)
}

func (a *attentionStore) noteConfigNotice(name, summary string) {
	a.noteOwnNotice(AttentionItem{Kind: AttentionErrored, Name: name, Summary: summary})
}

func (a *attentionStore) noteOwnNotice(it AttentionItem) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	it.Summary = attentionText(it.Summary, attentionMaxSummary)
	a.upsertLocked(it)
}

func (d *Daemon) verbApplyConfig(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Host string `json:"host"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if !d.mayActAsHuman(cs) {
		return nil, verbErrDetail(ErrVerbForbidden, "apply-config is for the person: the caller runs inside a pane of this daemon or over a link", "Nothing was applied. Run tuios config apply from a terminal outside tuios, or restart the daemon.")
	}
	if d.configPath == "" {
		return nil, newVerbError(ErrVerbCommandFailed, "this daemon reads no config file")
	}
	d.configMu.Lock()
	defer d.configMu.Unlock()
	lc, cfg, verr := d.readConfigToApply()
	if verr != nil {
		return nil, verr
	}
	dropped := append(config.UnknownKeybindTables(lc), config.UnknownKeybindActions(lc, cfg)...)
	dropped = append(dropped, config.DroppedWarnings(config.DropUnreadableKeys(cfg, lc))...)
	notices := config.StartupLayoutWarnings(lc, cfg)

	before := d.configSnapshot()
	if p.Host != "" {
		if verr := d.applyOneHost(cfg, p.Host); verr != nil {
			return nil, verr
		}
	} else {
		d.applyUserConfig(cfg, true)
		logPrintf("config.toml was applied in full by the person")
	}
	after := d.configSnapshot()
	changes := describeConfigChanges(before, after)
	if cut := d.takeLinkCuts(); cut != "" {
		changes = append(changes, cut)
	}
	out := map[string]any{
		"type":           "config_applied",
		"mode":           after.mode,
		"default_grants": after.grants,
		"changes":        changes,
		"still_waiting":  d.configWaiting(),
		"dropped_keys":   dropped,
		"notices":        notices,
	}
	if p.Host != "" {
		out["host"] = p.Host
	}
	return out, nil
}

func (d *Daemon) readConfigToApply() (*config.LayeredConfig, *config.UserConfig, *verbError) {
	var data []byte
	lc, err := config.LoadLayered(d.configPath)
	switch {
	case err == nil:
		if data, err = lc.Bytes(); err != nil {
			return nil, nil, newVerbError(ErrVerbCommandFailed, "config.toml could not be read: "+err.Error())
		}
	case errors.Is(err, fs.ErrNotExist):
		lc = nil
	default:
		return nil, nil, newVerbError(ErrVerbCommandFailed, "config.toml could not be read: "+err.Error())
	}
	cfg, err := config.ParseUserConfig(data)
	if err != nil {
		return nil, nil, newVerbError(ErrVerbCommandFailed, "config.toml has an error, so nothing was applied: "+err.Error())
	}
	return lc, cfg, nil
}

func (d *Daemon) applyOneHost(cfg *config.UserConfig, name string) *verbError {
	if d.federation == nil {
		return newVerbError(ErrVerbCommandFailed, "this daemon dials no hosts")
	}
	fileHosts := HostsFromConfig(cfg)
	var want *federation.Host
	for _, h := range fileHosts {
		if strings.TrimSpace(h.Name) == name {
			h := h
			want = &h
		}
	}
	cur := d.federation.Table()
	hosts := make([]federation.Host, 0, cur.Len()+1)
	for _, n := range cur.Names() {
		if n == name {
			continue
		}
		if h, err := cur.Lookup(n); err == nil {
			hosts = append(hosts, h)
		}
	}
	if want != nil {
		hosts = append(hosts, *want)
	}
	d.ApplyHosts(hosts)
	if d.hostsWaiting.Load() {
		_, policies := narrowedLinkPolicies(d.linkPoliciesInForce(), cfg.Hosts)
		table := d.federation.Table()
		waiting := slices.ContainsFunc(fileHosts, func(h federation.Host) bool {
			active, err := table.Lookup(strings.TrimSpace(h.Name))
			return err != nil || !federation.SameHost(active, h)
		})
		d.hostsWaiting.Store(len(policies) > 0 || waiting)
		d.noteConfigWaiting()
	}
	logPrintf("[FEDERATION] Host %s was applied by the person", name)
	return nil
}

type configSnapshot struct {
	mode   string
	grants []string
	hosts  map[string]federation.Host
	links  map[string]config.HostConfig
	hooks  []string
	limits paneLimits
}

func (d *Daemon) configSnapshot() configSnapshot {
	s := configSnapshot{limits: d.limitsInForce(), mode: d.permissionMode(), grants: d.manager.grants.defaults().Names(), hosts: map[string]federation.Host{}}
	if d.federation != nil {
		t := d.federation.Table()
		for _, n := range t.Names() {
			if h, err := t.Lookup(n); err == nil {
				s.hosts[n] = h
			}
		}
	}
	if t := d.linkPolicies.Load(); t != nil {
		s.links = *t
	}
	s.hooks = d.hooks.Commands()
	return s
}

func describeConfigChanges(before, after configSnapshot) []string {
	var out []string
	if before.mode != after.mode || !slices.Equal(before.grants, after.grants) {
		out = append(out, fmt.Sprintf("Panes on the default: mode %s, grants %s. Before: mode %s, grants %s.",
			after.mode, grantWords(after.grants), before.mode, grantWords(before.grants)))
	}
	if a, b := after.limits, before.limits; a != b {
		if a.child != b.child && (len(out) == 0 || a.child != a.pane) {
			out = append(out, "Agents that an agent starts: grants "+grantWords(a.child.Names())+". Before: "+grantWords(b.child.Names())+".")
		}
		if a.depth != b.depth {
			out = append(out, fmt.Sprintf("agents.max_depth is %d. Before: %d.", a.depth, b.depth))
		}
		if a.worktree != b.worktree {
			out = append(out, fmt.Sprintf("[worktree] path is %q. Before: %q.", a.worktree, b.worktree))
		}
		if len(out) == 0 {
			out = append(out, "Programs in a pane that tuios cannot name: grants "+grantWords(a.unplaced.Names())+". Before: "+grantWords(b.unplaced.Names())+".")
		}
	}
	nKeys := make([]string, 0, len(after.hosts))
	for k := range after.hosts {
		nKeys = append(nKeys, k)
	}
	slices.Sort(nKeys)
	for _, n := range nKeys {
		old, had := before.hosts[n]
		switch {
		case !had:
			out = append(out, "Host "+n+" is added.")
		case !federation.SameHost(old, after.hosts[n]):
			out = append(out, "Host "+n+" dials another way now.")
		}
	}
	nKeys = make([]string, 0, len(before.hosts))
	for k := range before.hosts {
		nKeys = append(nKeys, k)
	}
	slices.Sort(nKeys)
	for _, n := range nKeys {
		if _, ok := after.hosts[n]; !ok {
			out = append(out, "Host "+n+" is removed.")
		}
	}
	peers := map[string]bool{config.LinkPolicyDefaultName: true}
	for k := range before.links {
		peers[k] = true
	}
	for k := range after.links {
		peers[k] = true
	}
	kKeys := make([]string, 0, len(peers))
	for k := range peers {
		kKeys = append(kKeys, k)
	}
	slices.Sort(kKeys)
	for _, k := range kKeys {
		peer := k
		if k == config.LinkPolicyDefaultName {
			peer = ""
		}
		was, now := config.LinkPolicyFor(before.links, peer), config.LinkPolicyFor(after.links, peer)
		sameRoots := slices.Equal(linkRootPaths(was), linkRootPaths(now))
		if slices.Equal(was.Allow, now.Allow) && was.HoldMail == now.HoldMail && was.HostedGrace == now.HostedGrace && sameRoots && slices.Equal(was.AllowWithKey, now.AllowWithKey) {
			continue
		}
		who := "Machine " + k
		if peer == "" {
			who = "A machine with no table of its own"
		}
		if !slices.Equal(was.Allow, now.Allow) || was.HoldMail != now.HoldMail || was.HostedGrace != now.HostedGrace {
			out = append(out, fmt.Sprintf("%s may now do %s here. Before: %s.", who, grantWords(now.Allow), grantWords(was.Allow)))
		}
		if !slices.Equal(was.AllowWithKey, now.AllowWithKey) {
			out = append(out, fmt.Sprintf("%s may now do %s here only with its paired key. Before: %s.", who, grantWords(now.AllowWithKey), grantWords(was.AllowWithKey)))
		}
		if !sameRoots {
			out = append(out, fmt.Sprintf("%s may now write files in %s here. Before: %s.", who, grantWords(linkRootPaths(now)), grantWords(linkRootPaths(was))))
		}
	}
	for _, h := range after.hooks {
		if !slices.Contains(before.hooks, h) {
			out = append(out, "Hook "+h+" runs now.")
		}
	}
	for _, h := range before.hooks {
		if !slices.Contains(after.hooks, h) {
			out = append(out, "Hook "+h+" no longer runs.")
		}
	}
	return out
}

func grantWords(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
