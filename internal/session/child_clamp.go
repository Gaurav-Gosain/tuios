package session

import (
	"os"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func (d *Daemon) clampDefaultGrants(pa *paneAuth) *Grants {
	def := d.manager.grants.defaults()
	if pa == nil || pa.grants.Covers(def) {
		return nil
	}
	g := def.expand() & pa.grants.expand() &^ GrantUI
	return &g
}

func (d *Daemon) childDefaultGrants(cs *connState) *Grants {
	if cs == nil || cs.viaLink || cs.paneOnly {
		return nil
	}
	return d.clampDefaultGrants(d.paneAuthority(cs))
}

type callerAgentProc struct {
	harness string
	argv    []string
	pid     int
}

func (p callerAgentProc) env(name string) (string, bool) {
	return procinfo.EnvVar(p.pid, name)
}

type callerChain struct {
	agents, helpers []callerAgentProc
	wrappers        []int
}

func (d *Daemon) callerAgents(cs *connState) (c callerChain) {
	if cs == nil || cs.peerPID <= 1 || d.agentMatcher.registry == nil {
		return c
	}
	self, below := os.Getpid(), ""
	for cur, depth := cs.peerPID, 0; depth < paneOriginMaxDepth && cur > 1 && cur != self; depth++ {
		p, ok := d.agentProcess(cur)
		switch {
		case !ok:
		case harness.PermissionHelper(p.harness, p.argv):
			c.helpers = append(c.helpers, p)
		case p.harness == below && runsShellScript(p.argv):
			c.wrappers = append(c.wrappers, cur)
		default:
			c.agents = append(c.agents, p)
		}
		below = p.harness
		ppid, _, ok := readProcLineage(cur)
		if !ok {
			break
		}
		cur = ppid
	}
	return c
}

func runsShellScript(argv []string) bool {
	if len(argv) < 2 || !loginShells[harness.BaseName(argv[0])] {
		return false
	}
	for _, arg := range argv[1:] {
		if !strings.HasPrefix(arg, "-") {
			return true
		}
		if !strings.HasPrefix(arg, "--") && strings.Contains(arg, "c") {
			return false
		}
	}
	return false
}

func (d *Daemon) agentProcess(pid int) (callerAgentProc, bool) {
	info := readProcessInfo(pid)
	id, _, ok := d.agentMatcher.registry.IdentifyDetail(info.proc())
	return callerAgentProc{harness: id, argv: info.argv, pid: pid}, ok
}

func (d *Daemon) callerIsAgent(cs *connState) bool {
	c := d.callerAgents(cs)
	return len(c.agents)+len(c.helpers) > 0
}

// AgentStart is the permission mode in which tuios started the first agent of
// a pane. It stays for as long as the pane does.
type AgentStart struct {
	Harness string                  `json:"harness"`
	Mode    string                  `json:"mode,omitempty"`
	Level   harness.PermissionLevel `json:"level"`
	// Idle is true while a restored pane runs a new shell in the place of that
	// agent. The mode then holds nobody until the agent is resumed there.
	Idle bool `json:"idle,omitempty"`
}

func (s *AgentStart) idle(idle bool) *AgentStart {
	if s == nil || s.Idle == idle {
		return s
	}
	next := *s
	next.Idle = idle
	return &next
}

func startLeft(w *WindowState) bool {
	if w.AgentStart == nil || w.AgentStart.Idle || w.AgentFlags == nil || w.AgentFlags.PID <= 1 {
		return false
	}
	_, _, start, live := readProcLink(w.AgentFlags.PID)
	return !live || start != w.AgentFlags.Start
}

var protocolFlags = []string{"--protocol", "--harness", "--acp-version", "--resume", "--cwd"}

func (d *Daemon) agentArgv(argv []string) (agent []string, protocol, clear bool) {
	at := slices.Index(argv, protocolCommand)
	if at < 1 || harness.PermissionRanked(d.childHarness(argv)) {
		return argv, false, true
	}
	own := d.namesTool(argv[0])
	if at > 1 {
		return argv, false, !own
	}
	for i := 2; i < len(argv); i++ {
		if argv[i] == "--" {
			agent, _, clear = d.agentArgv(argv[i+1:])
			return agent, true, clear
		}
		name, _, inline := strings.Cut(argv[i], "=")
		if !slices.Contains(protocolFlags, name) {
			break
		}
		if !inline {
			i++
		}
	}
	return nil, true, !own
}

func (d *Daemon) namesTool(program string) bool {
	base := harness.BaseName(program)
	exe, err := d.toolBinary()
	return base == "tuios" || err == nil && base == harness.BaseName(exe)
}

func (d *Daemon) agentStartOf(argv, env []string) *AgentStart {
	argv, _, _ = d.agentArgv(argv)
	given := envLookup(env)
	l, ok := permissionLimit(d.childHarness(argv), argv, func(name string) (string, bool) {
		if v, ok := given(name); ok {
			return v, true
		}
		return os.LookupEnv(name)
	})
	if !ok {
		return nil
	}
	return &l
}

func permissionLimit(hid string, argv []string, env func(string) (string, bool)) (AgentStart, bool) {
	p, ok := harness.PermissionOf(hid, argv, env)
	if !p.Known {
		p.Floor = harness.PermissionReadOnly
	}
	return AgentStart{Harness: hid, Mode: p.Mode, Level: p.Floor}, ok
}

func (l AgentStart) words() string {
	mode := l.Mode
	if mode == "" {
		mode = "the default mode"
	}
	return l.Harness + " in " + mode + " (" + l.Level.String() + ")"
}

func (d *Daemon) callerLimit(cs *connState, pa *paneAuth) (limit AgentStart, from string, ok bool) {
	note := func(l AgentStart, ranked bool, says string) {
		if ranked && (!ok || l.Level < limit.Level) {
			limit, from, ok = l, says, true
		}
	}
	chain := d.callerAgents(cs)
	agents := chain.agents
	var pane WindowState
	sess := d.sessionHoldingWindow(pa.window)
	if sess != nil {
		pane, _ = findWindowState(sess.GetState(), pa.window)
	}
	if k := pane.AgentFlags; k != nil && k.PID > 1 && !slices.Contains(chain.wrappers, k.PID) && d.agentMatcher.registry != nil {
		if _, _, start, live := readProcLink(k.PID); live && start == k.Start {
			if p, found := d.agentProcess(k.PID); found && !harness.PermissionHelper(p.harness, p.argv) {
				agents = append(agents, p)
			}
		}
	}
	opened := pane.OpenerLimit
	if id, hosted := strings.CutPrefix(pa.window, "hosted:"); hosted && pa.hosted {
		if hp := d.lookupHostedPane(id); hp != nil {
			opened = hp.openerLimit
		}
	}
	start := pane.AgentStart
	if start != nil && (start.Idle || start.Mode == "" && slices.Contains(chain.wrappers, pane.ShellPID)) {
		start = nil
	}
	if len(agents) == 0 && start == nil && opened == nil {
		agents = chain.helpers
	}
	for _, p := range agents {
		l, ranked := permissionLimit(p.harness, p.argv, p.env)
		note(l, ranked, "the agent that starts it")
	}
	if start != nil {
		note(*start, true, "the agent that tuios started in this pane")
	}
	if opened != nil {
		note(*opened, true, "the agent that opened this pane")
	}
	if !ok || sess == nil {
		return limit, from, ok
	}
	if hid, path := sess.transcriptFile(pane.ID); path != "" {
		if mode := integration.TranscriptMode(hid, path); mode != nil {
			if p, ranked := harness.PermissionOf(hid, append([]string{hid}, mode...), nil); p.Known {
				note(AgentStart{Harness: hid, Mode: p.Mode, Level: p.Level}, ranked, "the mode that the agent is in now")
			}
		}
	}
	return limit, from, ok
}

func (d *Daemon) childHarness(argv []string) string {
	if len(argv) == 0 || d.agentMatcher.registry == nil {
		return ""
	}
	p := harness.ProcInfo{Comm: harness.BaseName(argv[0]), Argv: argv}
	if harness.IsInterpreter(p.CommBase()) && strings.ContainsAny(p.RunToken(), " \t\n") {
		return ""
	}
	id, _, _ := d.agentMatcher.registry.IdentifyDetail(p)
	return id
}

func (d *Daemon) clampChildMode(cs *connState, verb, hid string, argv, env []string, protocol bool) ([]string, *verbError) {
	if len(argv) == 0 {
		return argv, nil
	}
	pa := d.paneAuthority(cs)
	if pa == nil || !pa.inPane() {
		return argv, nil
	}
	if hid == "" {
		hid = d.childHarness(argv)
	}
	if !harness.PermissionRanked(hid) {
		return argv, nil
	}
	parent, from, ok := d.callerLimit(cs, pa)
	if !ok {
		return argv, nil
	}
	return clampMode(&childLimit{AgentStart: parent, from: from, window: pa.window}, verb, hid, argv, env, protocol)
}

type childLimit struct {
	AgentStart
	from, window string
}

func (d *Daemon) checkStart(o *paneOpener, verb, hid string, argv, env []string) ([]string, error) {
	if o == nil || o.holds == nil || len(argv) == 0 {
		return argv, nil
	}
	agent, protocol, clear := d.agentArgv(argv)
	if !clear {
		return nil, childModeRefusal(verb, "tuios cannot tell which agent "+protocolCommand+" starts here. Write the options of "+protocolCommand+" first, then --, then the agent")
	}
	if hid == "" {
		hid = d.childHarness(agent)
	}
	if !harness.PermissionRanked(hid) {
		return argv, nil
	}
	checked, verr := clampMode(o.holds, verb, hid, agent, env, protocol)
	if verr != nil {
		return nil, verr
	}
	if protocol {
		return argv, nil
	}
	return checked, nil
}

func (d *Daemon) checkPreset(o *paneOpener, verb string, p *DispatchPreset) *verbError {
	hid := p.Agent
	if !harness.PermissionRanked(hid) {
		hid = d.childHarness([]string{p.Agent})
	}
	launch := agentLaunch{harness: hid, argv: []string{p.Agent}}
	chosen, verr := d.withChoice(launch, launchChoice{PermissionMode: p.PermissionMode})
	if verr != nil {
		return verr
	}
	argv, err := d.checkStart(o, verb, hid, chosen.argv, nil)
	if err != nil {
		return mapResolveErr(err, nil)
	}
	if !slices.Equal(argv, chosen.argv) {
		return childModeRefusal(verb, "the board starts "+p.Agent+" in its default permission mode, which is wider than "+o.holds.from+": "+o.holds.words()+". Name a permission_mode as narrow as that")
	}
	return nil
}

func clampMode(parent *childLimit, verb, hid string, argv, env []string, protocol bool) ([]string, *verbError) {
	limit, from := parent.Level, parent.from
	cp, _ := harness.PermissionOf(hid, argv, envLookup(env))
	level := cp.Level
	if !cp.Known {
		level = harness.PermissionFull
	}
	if level <= limit || protocol && !cp.Named {
		return argv, nil
	}
	parentMode := parent.words()
	if cp.Named {
		LogBasic("Pane %s refused %s: child %s asks for %s, parent is %s", shortWindowID(parent.window), verb, hid, cp.Mode, parentMode)
		return nil, childModeRefusal(verb, "the new agent asks for permission mode "+cp.Mode+" ("+level.String()+"), which is wider than "+from+": "+parentMode)
	}
	args, got, ok := harness.PermissionArgs(hid, limit)
	if !ok || protocol {
		LogBasic("Pane %s refused %s: child %s has no permission mode as narrow as %s", shortWindowID(parent.window), verb, hid, parentMode)
		return nil, childModeRefusal(verb, "the new agent starts in the default permission mode of "+hid+" ("+level.String()+"), which is wider than "+from+": "+parentMode+". "+hid+" has no narrower mode that tuios can set")
	}
	at := modeArgsAt(argv)
	out := slices.Concat(argv[:at], args, argv[at:])
	LogBasic("Pane %s %s: child %s stepped down to %s (%s) to match %s", shortWindowID(parent.window), verb, hid, strings.Join(args, " "), got, parentMode)
	return out, nil
}

func modeArgsAt(argv []string) int {
	if !harness.IsInterpreter(harness.BaseName(argv[0])) {
		return 1
	}
	for i := 1; i < len(argv); i++ {
		if slices.Contains(interpreterValueFlags, argv[i]) {
			i++
			continue
		}
		if !strings.HasPrefix(argv[i], "-") {
			return i + 1
		}
	}
	return 1
}

var interpreterValueFlags = []string{
	"-r", "--require", "--import", "--loader", "--experimental-loader", "-C", "--conditions", "--env-file",
	"-W", "-X", "--preload", "--cwd", "-c", "--config",
}

func childModeRefusal(verb, why string) *verbError {
	return verbErrDetail(ErrVerbForbidden, verb+" is refused: "+why, "Nothing was started. A child agent never gets a wider permission mode than its parent. "+
		"Start the child in your mode or a narrower one. "+
		"If the work needs more, ask the person with tuios ask-human. The person can start the agent from outside every pane.")
}

func envLookup(env []string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && k == name {
				return v, true
			}
		}
		return "", false
	}
}
