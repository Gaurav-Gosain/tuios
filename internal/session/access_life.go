package session

import (
	"cmp"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

func (d *Daemon) windowOf(window string) (WindowState, bool) {
	sess := d.sessionHoldingWindow(window)
	if sess == nil {
		return WindowState{}, false
	}
	return findWindowState(sess.GetState(), window)
}

func (d *Daemon) paneWho(w WindowState) string {
	pane := "pane " + shortWindowID(w.ID)
	if reg := d.agentMatcher.registry; reg != nil && w.AgentHarness != "" && slices.Contains(reg.IDs(), w.AgentHarness) {
		return w.AgentHarness + " in " + pane
	}
	return pane
}

func (d *Daemon) offeredAgents(r *accessRecord) []daemonclient.AccessPrompt {
	out := make([]daemonclient.AccessPrompt, 0, len(r.Prompts))
	for window, prompt := range r.Prompts {
		a := daemonclient.AccessPrompt{Window: window, Prompt: prompt, Who: "pane " + shortWindowID(window)}
		if sess := d.sessionHoldingWindow(window); sess != nil {
			a.Session = sess.Name()
			if w, ok := findWindowState(sess.GetState(), window); ok {
				a.Who, a.Name = d.paneWho(w), shownAccessName(windowLabelOf(w))
			}
		}
		out = append(out, a)
	}
	sortx.SortFunc(out, func(a, b daemonclient.AccessPrompt) int { return cmp.Compare(a.Window, b.Window) })
	return out
}

func (r *accessRecord) covers(prompts []string) bool {
	if len(prompts) != len(r.Prompts) {
		return false
	}
	seen := make(map[string]bool, len(prompts))
	for _, p := range prompts {
		window, id, _ := strings.Cut(p, ":")
		if got, ok := r.Prompts[window]; !ok || got != id || seen[window] {
			return false
		}
		seen[window] = true
	}
	return true
}

var lookalikeAlphabets = []*unicode.RangeTable{
	unicode.Latin, unicode.Cyrillic, unicode.Greek, unicode.Armenian, unicode.Cherokee, unicode.Coptic, unicode.Lisu, unicode.Deseret,
}

func alphabetOf(r rune) int {
	switch {
	case r >= 0x1D400 && r <= 0x1D7FF, r >= 0xFF21 && r <= 0xFF5A, r >= 0x2100 && r <= 0x214F:
		return len(lookalikeAlphabets)
	}
	return slices.IndexFunc(lookalikeAlphabets, func(t *unicode.RangeTable) bool { return unicode.Is(t, r) })
}

func mixedAlphabets(name string) bool {
	first := -1
	for _, r := range name {
		if !unicode.IsLetter(r) {
			continue
		}
		switch a := alphabetOf(r); {
		case a < 0 || a == first:
		case first < 0:
			first = a
		default:
			return true
		}
	}
	return false
}

func twinKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }

func (d *Daemon) refreshTwinsLocked() {
	count := map[string]int{}
	open := func(r *accessRecord) bool { return r.State == AccessOpen && r.request != "" && r.Window != "" }
	windows := map[string]bool{}
	for _, r := range d.access.records {
		if key := twinKey(r.Name); open(r) && key != "" && !windows[r.Window] {
			windows[r.Window] = true
			count[key]++
		}
	}
	for _, r := range d.access.records {
		if twin := count[twinKey(r.Name)] > 1; open(r) && twin != r.twin {
			r.twin = twin
			d.attention.updateAsk(r.request, d.accessItem(r))
		}
	}
}

func (s *accessStore) fullForLocked(r *accessRecord) bool {
	open, own, link, machines, unpinned := 0, 0, 0, 0, 0
	for _, o := range s.records {
		if o == r || o.State != AccessOpen {
			continue
		}
		open++
		if o.Window == r.Window && o.Unsure == r.Unsure && strings.EqualFold(o.Machine, r.Machine) {
			own++
		}
		if o.Kind != AccessMachine {
			continue
		}
		machines++
		if o.Unsure {
			unpinned++
		}
		if r.link != "" && o.link == r.link {
			link++
		}
	}
	if open >= accessMaxOpen || own >= accessMaxPerPane {
		return true
	}
	return r.Kind == AccessMachine && (link >= accessMaxPerLink || machines >= accessMaxMachines || (r.Unsure && unpinned >= accessMaxUnpinned))
}

func (d *Daemon) accessPlaceFreedLocked() {
	s := &d.access
	d.refreshTwinsLocked()
	for lead := range s.full {
		d.routeChildPromptsOf(lead)
	}
	s.full = nil
}

func (d *Daemon) markAccess(cs *connState, sess *Session, w WindowState, r *accessRecord) {
	r.Name, r.Harness, r.Tasks = shownAccessName(windowLabelOf(w)), w.AgentHarness, d.tasksHeldBy(w.ID)
	var proc harnessProc
	if pty := sess.GetPTY(w.PTYID); pty != nil && cs != nil {
		if pid := programAbove(cs.peerPID, pty.ShellPID()); pid > 0 {
			proc = readHarnessProc(pid)
		}
	}
	if !proc.timed {
		sess.stateMu.RLock()
		proc = sess.agentHarnessPIDs[w.ID]
		sess.stateMu.RUnlock()
	}
	if cs == nil && (!proc.timed || proc.exited()) {
		proc = sess.frontProgram(w)
	}
	r.PID, r.Start = 0, 0
	if proc.timed {
		r.PID, r.Start = proc.pid, proc.start
	}
}

func (s *Session) frontProgram(w WindowState) harnessProc {
	pty := s.GetPTY(w.PTYID)
	if pty == nil || pty.IsExited() {
		return harnessProc{}
	}
	info, ok := foregroundProcess(pty.ShellPID())
	direct := pty.keepOpen != nil && pty.keepOpen.direct != nil
	if !ok || info.pid <= 1 || info.pid == pty.ShellPID() && !direct && foregroundCommand(info, true, "") == "" {
		return harnessProc{}
	}
	return readHarnessProc(info.pid)
}

func programAbove(pid, root int) int {
	if pid <= 1 || root <= 1 {
		return 0
	}
	program := 0
	for cur, depth := pid, 0; cur > 1 && depth < paneOriginMaxDepth; depth++ {
		if cur != pid {
			info := readProcessInfo(cur)
			name := agentBaseName(info.comm)
			if len(info.argv) > 0 {
				name = agentBaseName(strings.TrimPrefix(info.argv[0], "-"))
			}
			if name != "" && !loginShells[name] {
				program = cur
			}
		}
		if cur == root {
			return program
		}
		parent, _, ok := readProcLineage(cur)
		if !ok {
			return 0
		}
		cur = parent
	}
	return 0
}

func (r *accessRecord) proc() harnessProc {
	return harnessProc{pid: r.PID, start: r.Start, timed: r.PID > 1 && r.Start != 0}
}

func (r *accessRecord) endsWithAgent() bool {
	return !r.Set && r.Window != "" && (r.State == AccessOpen || untilAgentEnds(r))
}

func (d *Daemon) accessStands(r *accessRecord) bool {
	if r.Window == "" {
		names := d.linkTableNames.Load()
		return r.Pair == "" || r.State == AccessRefused || names == nil || (*names)[strings.ToLower(r.Machine)] == r.Pair
	}
	w, ok := d.windowOf(r.Window)
	if !ok {
		return false
	}
	if !r.endsWithAgent() {
		return true
	}
	if r.proc().exited() || (r.Harness != "" && w.AgentHarness != r.Harness) {
		return false
	}
	if len(r.Tasks) == 0 {
		return true
	}
	held := d.tasksHeldBy(r.Window)
	return !slices.ContainsFunc(r.Tasks, func(t string) bool { return !slices.Contains(held, t) })
}

func accessTaskKey(sess *Session, id string) string { return sess.ID + "/" + id }

func (d *Daemon) tasksHeldBy(window string) []string {
	var out []string
	for _, sess := range d.manager.AllSessions() {
		for _, tk := range sess.GetState().Tasks {
			if tk.Holder == window {
				out = append(out, accessTaskKey(sess, tk.ID))
			}
		}
	}
	return out
}

func (d *Daemon) checkPaneAccess(w WindowState) {
	d.endPaneAccess(w.ID, func(r *accessRecord) bool {
		if r.Harness == "" && r.endsWithAgent() {
			r.Harness = w.AgentHarness
		}
		return !d.accessStands(r)
	})
}

func (d *Daemon) noteTaskAccess(sess *Session, action string, row TaskRow) {
	if d.access.held.Load() == 0 {
		return
	}
	key := accessTaskKey(sess, row.ID)
	ended := action == TaskActionFinished || action == TaskActionReleased || action == TaskActionRemoved
	go func() {
		s := &d.access
		s.mu.Lock()
		defer s.mu.Unlock()
		if action == TaskActionClaimed && row.Holder != nil {
			changed := false
			for _, r := range s.records {
				if r.Window == row.Holder.Window && r.endsWithAgent() && !r.Hand && !r.Offer && r.State != accessCounted && len(r.Tasks) == 0 {
					r.Tasks, changed = []string{key}, true
				}
			}
			if changed {
				s.saveLocked()
			}
		}
		d.endAccessLocked(func(r *accessRecord) bool {
			return r.endsWithAgent() && slices.Contains(r.Tasks, key) && (ended || !d.accessStands(r))
		})
	}()
}

func (d *Daemon) endPaneAccess(window string, which func(*accessRecord) bool) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	d.endAccessLocked(func(r *accessRecord) bool { return r.Window == window && which(r) })
}

func (d *Daemon) endAccessLocked(which func(*accessRecord) bool) {
	s := &d.access
	var ended []*accessRecord
	if !s.dropLocked(func(r *accessRecord) bool {
		if !which(r) {
			return false
		}
		ended = append(ended, r)
		return true
	}) {
		return
	}
	for _, r := range ended {
		if r.request != "" {
			d.attention.endAsk(r.request, AttentionClosedResolved)
		}
		if r.Window != "" {
			d.setExtraLocked(r.Window)
		}
	}
	d.accessPlaceFreedLocked()
	s.saveLocked()
}

func (d *Daemon) setExtraLocked(window string) {
	var parts []paneExtra
	if d.holdsWindow(window) {
		for _, r := range d.access.records {
			if r.Window != window || r.State != AccessAllowed || r.Scope == AccessOnce || r.Set {
				continue
			}
			x := paneExtra{}
			if r.Scope == AccessAgent {
				x.proc = r.proc()
			}
			switch r.Kind {
			case AccessPane:
				x.grants = grantByName[r.Access]
			case AccessLead:
				if r.Scope == AccessAgent {
					x.lead, _ = leadKindsFrom([]string{r.Access})
				}
			}
			parts = append(parts, x)
		}
	}
	d.manager.grants.setExtra(window, parts)
}

type askAnswer struct {
	out           askOutcome
	hold          askHold
	applied, mail bool
	err           error
}

func (d *Daemon) answerAccess(request, answer, shown, by string, prompts []string) (*askAnswer, *verbError) {
	s := &d.access
	s.mu.Lock()
	r := s.requestLocked(request)
	if r != nil && r.Kind == AccessMachine {
		asked := *r
		s.mu.Unlock()
		return d.answerMachine(request, answer, shown, by, asked.Machine, asked.Access, !asked.Unsure)
	}
	defer s.mu.Unlock()
	if r == nil {
		return nil, nil
	}
	return d.answerAccessLocked(r, answer, shown, by, prompts), nil
}

func (d *Daemon) answerMachine(request, answer, shown, by, machine, access string, withKey bool) (*askAnswer, *verbError) {
	d.configMu.Lock()
	defer d.configMu.Unlock()
	question, options, open := d.attention.askQuestion(request)
	yes := open && slices.Index(options, answer) > 0 && (shown == "" || shown == question)
	added := false
	var policies machinePolicies
	if yes {
		a := d.attention
		a.mu.Lock()
		h := a.asks[request]
		if h == nil {
			a.mu.Unlock()
			return nil, nil
		}
		a.savingMachine = h.itemID
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			a.savingMachine = ""
			a.mu.Unlock()
		}()
		added = !d.machineAllows(machine, access, withKey)
		var err error
		if policies, err = d.writeMachineAllow(machine, access, true, withKey); err != nil {
			return nil, configNotChanged(err)
		}
	}
	a := d.confirmMachine(request, answer, shown, by, yes, policies)
	if yes && a != nil && a.applied {
		d.noteMachineAnswers(machine, access, withKey)
		d.access.mu.Lock()
		d.endAccessLocked(func(r *accessRecord) bool {
			return r.State == AccessOpen && r.Kind == AccessMachine && r.Access == access && strings.EqualFold(r.Machine, machine) && !(withKey && r.Unsure)
		})
		d.access.mu.Unlock()
	}
	if !added || (a != nil && a.applied) {
		return a, nil
	}
	d.stopRevokedTransfers()
	if _, err := d.writeMachineAllow(machine, access, false, withKey); err != nil {
		list := "allow"
		if withKey {
			list = "allow_with_key"
		}
		return nil, hintedVerbError(ErrVerbCommandFailed, "the request had ended, but config.toml still allows it: "+err.Error(), &VerbHint{
			Detail: "Remove " + access + " from " + list + " of " + echoName(machine) + " in config.toml. If you do not, that machine gets the access when tuios restarts.",
		})
	}
	return a, nil
}

func (d *Daemon) confirmMachine(request, answer, shown, by string, yes bool, policies machinePolicies) *askAnswer {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requestLocked(request)
	if r == nil {
		return nil
	}
	table, names := d.linkPolicies.Load(), d.linkTableNames.Load()
	if yes {
		d.storeLinkPolicies(policies.table, policies.file)
	}
	a := d.answerAccessLocked(r, answer, shown, by, nil)
	if yes && !a.applied {
		d.linkPolicies.Store(table)
		d.linkTableNames.Store(names)
		d.rightsChanged()
	}
	return a
}

func (d *Daemon) answerAccessLocked(r *accessRecord, answer, shown, by string, prompts []string) *askAnswer {
	s := &d.access
	request := r.request
	settle := func() *askAnswer {
		a := &askAnswer{}
		a.out, a.hold, a.applied, a.mail, a.err = d.attention.answerAsk(request, answer, by, shown)
		return a
	}
	question, options, open := d.attention.askQuestion(request)
	n := slices.Index(options, answer)
	if !open || n < 0 || (shown != "" && shown != question) {
		return settle()
	}
	if !d.accessStands(r) {
		d.endAccessLocked(func(o *accessRecord) bool { return o == r })
		return settle()
	}
	if r.Offer && !r.covers(prompts) {
		return &askAnswer{out: askOutcome{Reason: approvalEndChanged}, hold: askHold{id: request, question: question}}
	}
	a := settle()
	if !a.applied {
		return a
	}
	who := cmp.Or(r.Machine, shortWindowID(r.Window))
	scope := r.scopeOf(n)
	r.request, r.At = "", time.Now().UnixNano()
	switch {
	case n == 0:
		r.State, r.Prompts = AccessRefused, nil
		LogBasic("Access %s for %s refused by %s", r.Access, who, by)
	case r.Kind == AccessLead && scope == AccessAlways && d.keepLeadKind(r.Window, r.Access, true) != nil:
		s.dropLocked(func(o *accessRecord) bool { return o == r })
		LogBasic("Access %s for %s not given: its pane has closed", r.Access, who)
	default:
		r.State, r.Scope = AccessAllowed, scope
		if scope != AccessOnce {
			r.Prompts = nil
		}
		LogBasic("Access %s for %s allowed (%s) by %s", r.Access, who, scope, by)
	}
	if r.Window != "" {
		d.setExtraLocked(r.Window)
	}
	d.accessPlaceFreedLocked()
	s.saveLocked()
	if r.Kind == AccessLead && r.State == AccessAllowed {
		d.routeChildPromptsOf(r.Window)
	}
	return a
}

func (d *Daemon) machineAllows(machine, word string, withKey bool) bool {
	p := d.linkPolicyOf(machine, false)
	if withKey {
		return slices.Contains(p.AllowWithKey, word)
	}
	return p.Allows(word)
}

func (d *Daemon) loadAccess(adopted bool) {
	d.readAccess(adopted)
	d.reopenAccess()
}

func (d *Daemon) readAccess(adopted bool) {
	s := &d.access
	s.file.wait()
	s.allowed.wait()
	path := accessPath()
	s.file.mu.Lock()
	s.file.lock = lockTakenAccess
	s.file.mu.Unlock()
	data, doubt, err := readSaved(path, true)
	var allowed map[string]bool
	guard, readErr := os.ReadFile(path + ".allowed")
	invalid := !errors.Is(readErr, os.ErrNotExist) && (readErr != nil || jsonx.Unmarshal(guard, &allowed) != nil || allowed == nil)
	if invalid {
		LogError("TUIOS cannot verify saved access. Check %s.allowed.", path)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
	if err != nil {
		return
	}
	var saved []*accessRecord
	if err := jsonx.Unmarshal(data, &saved); err != nil {
		LogError("Discarding the access list, it could not be read: %v", err)
		return
	}
	dropped := 0
	for _, r := range saved {
		if r != nil && r.State == AccessAllowed && !r.Set && doubt {
			dropped++
			continue
		}
		if r != nil && r.State == AccessAllowed && (invalid || r.Guarded && !allowed[r.ID]) {
			if invalid {
				dropped++
			} else {
				LogError("TUIOS cannot verify a grant in %s.allowed. Check the file and grant access again.", path)
			}
			continue
		}
		if r == nil || !d.recordMatchesPane(r) || !d.accessStands(r) || (!adopted && (r.Offer || untilAgentEnds(r))) {
			continue
		}
		if len(r.Prompts) > 0 {
			d.dropGonePrompts(r)
			if len(r.Prompts) == 0 {
				continue
			}
		}
		s.records = append(s.records, r)
		if r.Window != "" {
			d.setExtraLocked(r.Window)
		}
	}
	if dropped > 0 {
		logPrintf("%s", savedAccessDropped)
		d.attention.noteAccessDropped()
	}
	s.saveLocked()
}

func (d *Daemon) dropGonePrompts(r *accessRecord) {
	for child := range r.Prompts {
		if w, ok := d.windowOf(child); !ok || w.AgentState != AgentStateNeedsInput {
			delete(r.Prompts, child)
		}
	}
}

func (d *Daemon) reopenAccess() {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range slices.Clone(s.records) {
		if r.State == AccessOpen && r.request == "" && d.openAccessLocked(r) != nil {
			s.dropLocked(func(o *accessRecord) bool { return o == r })
		}
	}
	s.saveLocked()
}
