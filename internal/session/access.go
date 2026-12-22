package session

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

// AccessAsk is what the access dialog shows. See daemonclient.AccessAsk.
type AccessAsk = daemonclient.AccessAsk

// Who asks for access, the kind of an AccessAsk and an AccessEntry.
const (
	// AccessLead is an agent that wants to answer prompts of the agents it
	// started. Access is a kind of LeadAnswerNames.
	AccessLead = "lead"
	// AccessPane is an agent that wants a pane grant.
	AccessPane = "pane"
	// AccessMachine is another machine that wants a link capability here.
	AccessMachine = "machine"
)

// The states of an AccessEntry.
const (
	AccessOpen    = "open"
	AccessAllowed = "allowed"
	AccessRefused = "refused"
)

// How long an allowed access holds, the scope of an AccessEntry.
const (
	// AccessOnce holds for the prompts that waited when the person allowed it.
	AccessOnce = "once"
	// AccessAgent holds until the task or the agent ends.
	AccessAgent = "agent"
	// AccessAlways holds until the person removes it or the pane closes.
	AccessAlways = "always"
)

const (
	accessMaxOpen    = 64
	accessMaxPerPane = 3
	accessMaxRecords = 512
	accessMaxName    = 40
)

// AccessEntry is one row of the access list: what the person allowed or
// refused, or what still waits for an answer.
type AccessEntry struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Kind    string `json:"kind"`
	Access  string `json:"access"`
	Who     string `json:"who"`
	What    string `json:"what"`
	Scope   string `json:"scope,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Session string `json:"session,omitempty"`
	Window  string `json:"window,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type accessRecord struct {
	ID      string            `json:"id"`
	State   string            `json:"state"`
	Kind    string            `json:"kind"`
	Access  string            `json:"access"`
	Scope   string            `json:"scope,omitempty"`
	Window  string            `json:"window,omitempty"`
	Machine string            `json:"machine,omitempty"`
	Reason  string            `json:"reason,omitempty"`
	Offer   bool              `json:"offer,omitempty"`
	Unsure  bool              `json:"unsure,omitempty"`
	Set     bool              `json:"set,omitempty"`
	Prompts map[string]string `json:"prompts,omitempty"`
	At      int64             `json:"at"`

	request string
}

type accessStore struct {
	mu      sync.Mutex
	path    string
	records []*accessRecord
	held    atomic.Int32
	frozen  bool
}

type accessWords struct {
	wants   string
	title   string
	meaning []string
	warning string
}

var paneAccessWords = map[string]accessWords{
	config.PaneGrantRead: {
		wants: "read other panes", title: "Let this agent read other panes?",
		meaning: []string{"It can then read the text on the screen of every pane in its session."},
	},
	config.PaneGrantWrite: {
		wants: "type in other panes", title: "Let this agent type in other panes?",
		meaning: []string{"It can then type in the panes of its session, and move and close them."},
		warning: "What it types runs with your rights.",
	},
	config.PaneGrantMail: {
		wants: "send messages to agents in every session", title: "Let this agent send messages to every session?",
		meaning: []string{"It can then see the names of the agents in every session, and send messages to them."},
	},
	config.PaneGrantFan: {
		wants: "start more agents", title: "Let this agent start more agents?",
		meaning: []string{"It can then start agents on its own. They use your accounts and their limits."},
	},
	config.PaneGrantRespond: {
		wants: "answer questions for you in other panes", title: "Let this agent answer questions for you?",
		meaning: []string{"It can then answer what other agents ask you, and approve their commands."},
		warning: "An approved command runs with your rights. tuios does not check the command for you.",
	},
	config.PaneGrantFiles: {
		wants: "copy files", title: "Let this agent copy files?",
		meaning: []string{"It can then copy files between its own folder and your home folder on your other machines."},
	},
	config.PaneGrantTask: {
		wants: "change task cards", title: "Let this agent change task cards?",
		meaning: []string{"It can then add, change and finish the task cards of its session."},
	},
}

var leadAccessWords = map[string]accessWords{
	LeadAnswerStartup: {
		wants: "answer startup questions", title: "Let this agent answer startup questions?",
		meaning: []string{"It can then answer them for the agents it started. You see each answer in the Inbox."},
	},
	LeadAnswerTools: {
		wants: "approve commands", title: "Let this agent approve commands?",
		meaning: []string{"It can then approve commands of the agents it started, one at a time. You see each answer in the Inbox."},
		warning: "An approved command runs with your rights. tuios does not check the command for you.",
	},
}

var machineAccessDoes = map[string][2]string{
	config.LinkAllowList:        {"read panes and agents", "read the panes, the agents and the Inbox of"},
	config.LinkAllowMail:        {"send messages to agents", "send messages to the agents on"},
	config.LinkAllowOpen:        {"start programs", "start programs on"},
	config.LinkAllowWrite:       {"type in panes", "type in the panes of"},
	config.LinkAllowRespond:     {"answer agents", "approve commands and answer questions on"},
	config.LinkAllowFiles:       {"copy files", "read and write files on"},
	config.LinkAllowTranscripts: {"read agent conversations", "read the conversations of the agents on"},
	config.LinkAllowX11:         {"show programs on its screen", "show programs on its own screen that run on"},
}

// MachineAccessWords says what a link capability lets a machine do, as the
// end of "HOST does not let this machine ...".
func MachineAccessWords(access string) string { return machineAccessDoes[access][0] }

func machineAccessWords(access, machine, here string) accessWords {
	does := machineAccessDoes[access]
	if strings.EqualFold(machine, here) {
		here = "this machine"
	}
	w := accessWords{
		wants:   does[0] + " here",
		title:   "Let " + machine + " " + does[0] + " here?",
		meaning: []string{"You, and the agents on " + machine + ", can then " + does[1] + " " + here + "."},
	}
	switch access {
	case config.LinkAllowRespond, config.LinkAllowWrite, config.LinkAllowOpen:
		w.warning = "What runs here runs with your rights."
	}
	return w
}

func (r *accessRecord) words(here string) accessWords {
	switch r.Kind {
	case AccessLead:
		return leadAccessWords[r.Access]
	case AccessMachine:
		return machineAccessWords(r.Access, r.Machine, here)
	}
	if r.Set {
		return accessWords{wants: setGrantWords(r.Access)}
	}
	return paneAccessWords[r.Access]
}

func setGrantWords(names string) string {
	if slices.Contains(strings.Split(names, ","), config.PaneGrantAdmin) {
		return "do everything in tuios"
	}
	var does []string
	for _, n := range strings.Split(names, ",") {
		does = append(does, paneAccessWords[n].wants)
	}
	return strings.Join(does, ", ")
}

func (r *accessRecord) answers() []string {
	switch {
	case r.Kind == AccessMachine:
		return []string{"No", "Yes"}
	case r.Offer && len(r.Prompts) > 1:
		return []string{"Not now", "Only these " + strconv.Itoa(len(r.Prompts)), "Always for this lead"}
	case r.Offer:
		return []string{"Not now", "Only this one", "Always for this lead"}
	case r.Kind == AccessLead:
		return []string{"No", "For this task, until the agent ends", "Always for this lead"}
	}
	return []string{"No", "For this task, until the agent ends", "Always for this pane"}
}

func (r *accessRecord) scopeOf(answer int) string {
	switch {
	case r.Kind == AccessMachine || answer == 2:
		return AccessAlways
	case r.Offer:
		return AccessOnce
	}
	return AccessAgent
}

func accessPath() string {
	return filepath.Join(getResurrectionDir(), "access", "access.json")
}

func (s *accessStore) saveLocked() {
	s.held.Store(int32(len(s.records))) //nolint:gosec // at most accessMaxRecords
	if s.path == "" || s.frozen {
		return
	}
	data, err := jsonx.Marshal(s.records)
	if err == nil {
		err = atomicfile.WritePrivate(s.path, data, false)
	}
	if err != nil {
		LogError("Failed to save the access list: %v", err)
	}
}

func (s *accessStore) findLocked(kind, access, window, machine string) *accessRecord {
	for _, r := range s.records {
		if r.Kind == kind && r.Access == access && r.Window == window && strings.EqualFold(r.Machine, machine) && r.Scope != AccessOnce && !r.Set {
			return r
		}
	}
	return nil
}

func (s *accessStore) requestLocked(request string) *accessRecord {
	for _, r := range s.records {
		if request != "" && r.request == request {
			return r
		}
	}
	return nil
}

func (s *accessStore) dropLocked(match func(*accessRecord) bool) bool {
	n := len(s.records)
	s.records = slices.DeleteFunc(s.records, match)
	return len(s.records) != n
}

func shownAccessName(s string) string {
	name, _ := CleanAgentMetaValue(s)
	if r := []rune(name); len(r) > accessMaxName {
		name = strings.TrimSpace(string(r[:accessMaxName-1])) + "…"
	}
	return name
}

func (d *Daemon) hereName() string { return cmp.Or(d.hostedPaneHostName(), "this machine") }

func (d *Daemon) accessItem(r *accessRecord) AttentionItem {
	w := r.words(d.hereName())
	item := AttentionItem{
		Summary: w.title,
		Options: r.answers(),
		Name:    r.Machine,
		Access: &AccessAsk{
			Kind: r.Kind, Access: r.Access, Wants: w.wants, Machine: r.Machine,
			Reason: r.Reason, Meaning: slices.Clone(w.meaning), Warning: w.warning,
		},
	}
	if r.Unsure {
		item.Access.Warning = "A machine gives its own name here. Say Yes only if you just used " + r.Machine + "."
	}
	if r.Window == "" {
		return item
	}
	lead, ok := d.placeOnPane(r.Window, &item)
	item.Name = shownAccessName(item.Name)
	if item.Name == "" {
		item.Name = shortWindowID(r.Window)
	}
	if ok && r.Offer {
		item.Access.Meaning = append([]string{d.leadWaitWords(lead.ID, item.Name, len(r.Prompts))}, item.Access.Meaning...)
	}
	return item
}

func (d *Daemon) leadWaitWords(lead, name string, waiting int) string {
	started := 0
	for _, sess := range d.manager.AllSessions() {
		for _, w := range sess.GetState().Windows {
			if isOwnChild(lead, w) {
				started++
			}
		}
	}
	started = max(started, waiting)
	what := " a startup question, such as whether to trust a folder."
	if started == 1 {
		return name + " started an agent. It waits on" + what
	}
	wait := strconv.Itoa(waiting) + " " + plural.Word(waiting, "waits", "wait")
	switch {
	case waiting == started && started == 2:
		wait = "Both wait"
	case waiting == started:
		wait = "All wait"
	}
	return name + " started " + strconv.Itoa(started) + " agents. " + wait + " on" + what
}

func (d *Daemon) openAccessLocked(r *accessRecord) *verbError {
	s := &d.access
	open, own := 0, 0
	for _, o := range s.records {
		if o.State != AccessOpen {
			continue
		}
		open++
		if o.Window == r.Window && strings.EqualFold(o.Machine, r.Machine) {
			own++
		}
	}
	if open >= accessMaxOpen || own >= accessMaxPerPane {
		return hintedVerbError(ErrVerbRateLimited, "too many requests for access wait for the person", &VerbHint{
			Detail: "Nothing was asked. Wait until the person answers one, then ask again.",
		})
	}
	hold, err := d.attention.openAskEnding(d.accessItem(r), false, d.accessAskEnded)
	if err != nil {
		return newVerbError(ErrVerbRateLimited, "the Inbox is full, so nothing was asked. Try again later")
	}
	r.request, r.State = hold.id, AccessOpen
	if !slices.Contains(s.records, r) {
		s.records = append(s.records, r)
	}
	for len(s.records) > accessMaxRecords {
		old := slices.IndexFunc(s.records, func(o *accessRecord) bool { return o.State == AccessRefused })
		if old < 0 {
			break
		}
		s.records = slices.Delete(s.records, old, old+1)
	}
	s.saveLocked()
	return nil
}

func (d *Daemon) accessAskEnded(request string, out askOutcome) {
	if out.Reason == AskAnswered || out.Reason == askEndShutdown || d.ctx.Err() != nil {
		return
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requestLocked(request)
	if r == nil {
		return
	}
	r.request = ""
	if out.Reason == AttentionClosedDismissed {
		r.State, r.At, r.Prompts = AccessRefused, time.Now().UnixNano(), nil
	} else {
		s.dropLocked(func(o *accessRecord) bool { return o == r })
	}
	s.saveLocked()
}

func (d *Daemon) leadMayHold(w WindowState, kind leadKinds, g Grants) string {
	if w.StartedBy == nil {
		return ""
	}
	lead := w.StartedBy.Window
	if !d.holdsWindow(lead) {
		return "the agent that started this pane has ended, so nobody can say what this pane may hold"
	}
	base, _ := d.manager.grants.base(lead)
	if !base.Covers(g) || kind&^d.manager.grants.baseLead(lead) != 0 {
		return "the agent that started this pane does not have this access, and a pane asks for no more than that agent has"
	}
	return ""
}

func (d *Daemon) offerLeadAccess(lead WindowState, child, promptID string) {
	if d.leadMayHold(lead, leadStartup, 0) != "" {
		return
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(AccessLead, LeadAnswerStartup, lead.ID, "")
	switch {
	case r == nil:
		_ = d.openAccessLocked(&accessRecord{
			ID: newApprovalID(), Kind: AccessLead, Access: LeadAnswerStartup, Window: lead.ID,
			Offer: true, Prompts: map[string]string{child: promptID}, At: time.Now().UnixNano(),
		})
	case r.State == AccessOpen && r.Offer && r.Prompts[child] != promptID:
		r.Prompts[child] = promptID
		d.refreshAccessLocked(r)
	}
}

func (d *Daemon) refreshAccessLocked(r *accessRecord) {
	d.attention.updateAsk(r.request, d.accessItem(r))
	d.access.saveLocked()
}

func (a *attentionStore) updateAsk(request string, next AttentionItem) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h, ok := a.asks[request]
	if !ok {
		return
	}
	it := a.items[h.itemID]
	if it == nil {
		return
	}
	a.rev++
	h.question, h.options = next.Summary, slices.Clone(next.Options)
	it.Summary, it.Options, it.Access, it.Name, it.Seq = next.Summary, next.Options, next.Access, next.Name, a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
}

func (a *attentionStore) endAsk(request, reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if h, ok := a.asks[request]; ok {
		a.closeLocked(h.itemID, reason)
	}
}

func (a *attentionStore) askQuestion(request string) (question string, options []string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h, ok := a.asks[request]
	if !ok {
		return "", nil, false
	}
	return h.question, slices.Clone(h.options), true
}

func (a *attentionStore) askIsLeadOfferLocked(h *askHold) bool {
	it := a.items[h.itemID]
	return it != nil && it.Access != nil && it.Access.Kind == AccessLead && it.Access.Reason == ""
}

func (s *accessStore) mayAnswerOnce(lead, child, promptID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.records, func(r *accessRecord) bool {
		id, ok := r.Prompts[child]
		return ok && r.State == AccessAllowed && r.Scope == AccessOnce && r.Window == lead && (promptID == "" || id == promptID)
	})
}

func (d *Daemon) accessPromptGone(child string) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, r := range slices.Clone(s.records) {
		if _, ok := r.Prompts[child]; !ok {
			continue
		}
		changed = true
		delete(r.Prompts, child)
		switch {
		case len(r.Prompts) == 0:
			request := r.request
			s.dropLocked(func(o *accessRecord) bool { return o == r })
			d.attention.endAsk(request, AttentionClosedResolved)
		case r.State == AccessOpen:
			d.refreshAccessLocked(r)
		}
	}
	if changed {
		s.saveLocked()
	}
}

func (d *Daemon) noteAccessEvent(ev SessionEvent) {
	if ev.Window == "" || d.ctx.Err() != nil {
		return
	}
	switch ev.Type {
	case EventWindowClosed, EventWindowExit, EventAgentState:
	default:
		return
	}
	if d.access.held.Load() == 0 {
		return
	}
	go func() {
		if d.ctx.Err() != nil {
			return
		}
		var w WindowState
		live := false
		if sess := d.sessionHoldingWindow(ev.Window); sess != nil {
			w, live = findWindowState(sess.GetState(), ev.Window)
		}
		exited := ev.Type == EventWindowExit
		if !live || exited || w.AgentState != AgentStateNeedsInput {
			d.accessPromptGone(ev.Window)
		}
		switch {
		case !live:
			d.endPaneAccess(ev.Window, func(*accessRecord) bool { return true })
		case exited, w.AgentState == AgentStateNone:
			d.endPaneAccess(ev.Window, untilAgentEnds)
		}
	}()
}

func untilAgentEnds(r *accessRecord) bool { return r.State == AccessAllowed && r.Scope == AccessAgent }

func (d *Daemon) endPaneAccess(window string, which func(*accessRecord) bool) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dropLocked(func(r *accessRecord) bool { return r.Window == window && which(r) }) {
		d.setExtraLocked(window)
		s.saveLocked()
	}
}

func (d *Daemon) setExtraLocked(window string) {
	var x paneExtra
	for _, r := range d.access.records {
		if r.Window != window || r.State != AccessAllowed || r.Scope == AccessOnce || r.Set {
			continue
		}
		switch r.Kind {
		case AccessPane:
			x.grants |= grantByName[r.Access]
		case AccessLead:
			if r.Scope == AccessAgent {
				k, _ := leadKindsFrom([]string{r.Access})
				x.lead |= k
			}
		}
	}
	d.manager.grants.setExtra(window, x)
}

func (d *Daemon) applyAccessAnswer(request, answer, shown, by string) *verbError {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requestLocked(request)
	if r == nil {
		return nil
	}
	question, options, open := d.attention.askQuestion(request)
	n := slices.Index(options, answer)
	if !open || n < 0 || (shown != "" && shown != question) {
		return nil
	}
	if n == 0 {
		r.State, r.request, r.Prompts, r.At = AccessRefused, "", nil, time.Now().UnixNano()
		LogBasic("Access %s for %s refused by %s", r.Access, cmp.Or(r.Machine, shortWindowID(r.Window)), by)
		s.saveLocked()
		return nil
	}
	scope := r.scopeOf(n)
	if r.Kind == AccessMachine {
		if verr := d.allowMachine(r.Machine, r.Access, true); verr != nil {
			return verr
		}
	}
	if r.Kind == AccessLead && scope == AccessAlways {
		if verr := d.keepLeadKind(r.Window, r.Access, true); verr != nil {
			return verr
		}
	}
	r.State, r.Scope, r.request, r.At = AccessAllowed, scope, "", time.Now().UnixNano()
	if scope != AccessOnce {
		r.Prompts = nil
	}
	if r.Window != "" {
		d.setExtraLocked(r.Window)
	}
	LogBasic("Access %s for %s allowed (%s) by %s", r.Access, cmp.Or(r.Machine, shortWindowID(r.Window)), scope, by)
	s.saveLocked()
	if r.Kind == AccessLead {
		d.routeChildPromptsOf(r.Window)
	}
	return nil
}

func (d *Daemon) keepLeadKind(window, access string, on bool) *verbError {
	sess := d.sessionHoldingWindow(window)
	k, _ := leadKindsFrom([]string{access})
	next := d.manager.grants.baseLead(window) | k
	if !on {
		next &^= k
	}
	if sess == nil || !d.manager.grants.setLead(window, next) {
		return newVerbError(ErrVerbPTYNotFound, "the pane has no process of this daemon now. Nothing was changed")
	}
	sess.saveLeadAnswers(window, next)
	return nil
}

func (d *Daemon) allowMachine(machine, word string, on bool) *verbError {
	fail := func(why string) *verbError {
		return hintedVerbError(ErrVerbCommandFailed, "the config file was not changed, so nothing was changed: "+why, &VerbHint{
			Detail: "Check that tuios can write the config file, then answer again.",
		})
	}
	if d.configPath == "" {
		return fail("this daemon reads no config file")
	}
	d.configMu.Lock()
	defer d.configMu.Unlock()
	file, _, err := config.SetLinkAllowInFile(d.configPath, machine, word, on)
	if err != nil {
		return fail(err.Error())
	}
	var cur linkPolicyTable
	if t := d.linkPolicies.Load(); t != nil {
		cur = *t
	}
	next := maps.Clone(cur)
	if next == nil {
		next = linkPolicyTable{}
	}
	key := machine
	for k := range file {
		if strings.EqualFold(k, machine) {
			key = k
		}
	}
	peer := key
	if key == config.LinkPolicyDefaultName {
		peer = ""
	}
	allow := slices.DeleteFunc(slices.Clone(config.LinkPolicyFor(cur, peer).Allow), func(c string) bool { return c == word })
	if on {
		allow = append(allow, word)
	}
	h := next[key]
	h.Allow = allow
	next[key] = h
	d.storeLinkPolicies(next, file)
	if !on && d.transfers != nil {
		d.transfers.failRevoked()
	}
	return nil
}

func (d *Daemon) noteLeadSet(window string, kinds leadKinds) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, access := range LeadAnswerNames {
		k, _ := leadKindsFrom([]string{access})
		r := s.findLocked(AccessLead, access, window, "")
		if kinds&k == 0 {
			if r != nil && r.State == AccessAllowed {
				s.dropLocked(func(o *accessRecord) bool { return o == r })
			}
			continue
		}
		if r == nil {
			r = &accessRecord{ID: newApprovalID(), Kind: AccessLead, Access: access, Window: window}
			s.records = append(s.records, r)
		}
		if r.State == AccessAllowed && r.Scope == AccessAlways {
			continue
		}
		request := r.request
		r.State, r.Scope, r.request, r.Prompts, r.At = AccessAllowed, AccessAlways, "", nil, time.Now().UnixNano()
		if request != "" {
			d.attention.endAsk(request, AttentionClosedResolved)
		}
	}
	d.setExtraLocked(window)
	s.saveLocked()
}

func (d *Daemon) noteGrantsSet(window string, want *Grants, byPerson bool) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.dropLocked(func(r *accessRecord) bool {
		return r.Window == window && r.Kind == AccessPane && (r.Set || r.State == AccessAllowed)
	})
	if byPerson && want != nil && !d.manager.grants.defaults().Covers(*want) {
		changed = true
		s.records = append(s.records, &accessRecord{
			ID: newApprovalID(), State: AccessAllowed, Kind: AccessPane, Access: want.String(), Scope: AccessAlways,
			Window: window, Set: true, At: time.Now().UnixNano(),
		})
	}
	if changed {
		d.setExtraLocked(window)
		s.saveLocked()
	}
}

func (d *Daemon) resetGrants(window string) {
	sess := d.sessionHoldingWindow(window)
	if sess == nil || !d.manager.grants.set(window, nil) {
		return
	}
	sess.saveGrants(window, nil)
}

func (s *Session) saveGrants(window string, g *Grants) {
	_ = s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == window {
				st.Windows[i].Grants = grantNamesPtr(g)
			}
		}
		return nil
	})
}

func (d *Daemon) loadAccess(adopted bool) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = accessPath()
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var saved []*accessRecord
	if err := jsonx.Unmarshal(data, &saved); err != nil {
		LogError("Discarding the access list, it could not be read: %v", err)
		return
	}
	for _, r := range saved {
		if r == nil {
			continue
		}
		live := r.Window == "" || d.holdsWindow(r.Window)
		lasts := adopted || (!r.Offer && r.Scope != AccessAgent)
		switch {
		case r.State == AccessOpen && live && lasts:
			_ = d.openAccessLocked(r)
		case r.State == AccessRefused, r.State == AccessAllowed && r.Scope == AccessAlways, r.State == AccessAllowed && live && lasts:
			s.records = append(s.records, r)
			if r.Window != "" {
				d.setExtraLocked(r.Window)
			}
		}
	}
	s.saveLocked()
}

func (d *Daemon) accessEntries() []AccessEntry {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	here := d.hereName()
	out := []AccessEntry{}
	known := map[string]int64{}
	key := func(kind, access, owner string) string {
		return kind + "\x00" + access + "\x00" + strings.ToLower(owner)
	}
	add := func(id string, r accessRecord, sess *Session, who string) {
		e := AccessEntry{
			ID: id, State: r.State, Kind: r.Kind, Access: r.Access, Who: who, What: r.words(here).wants,
			Scope: r.Scope, Since: r.At, Window: r.Window, Reason: r.Reason,
		}
		if sess != nil {
			e.Session = sess.Name()
		}
		out = append(out, e)
	}
	for _, r := range s.records {
		if r.Kind == AccessMachine {
			known[key(r.Kind, r.Access, r.Machine)] = r.At
			if r.State != AccessAllowed {
				add(r.ID, *r, nil, r.Machine)
			}
			continue
		}
		sess := d.sessionHoldingWindow(r.Window)
		if sess == nil {
			continue
		}
		w, ok := findWindowState(sess.GetState(), r.Window)
		if !ok {
			continue
		}
		if r.Scope != AccessOnce && !r.Set {
			known[key(r.Kind, r.Access, r.Window)] = r.At
		}
		add(r.ID, *r, sess, cmp.Or(shownAccessName(windowLabelOf(w)), shortWindowID(w.ID)))
	}
	for _, sess := range d.manager.AllSessions() {
		for _, w := range sess.GetState().Windows {
			for _, access := range savedLeadKinds(w.LeadAnswers).names() {
				if _, ok := known[key(AccessLead, access, w.ID)]; !ok {
					add(AccessLead+":"+access+":"+w.ID, accessRecord{State: AccessAllowed, Kind: AccessLead, Access: access, Scope: AccessAlways, Window: w.ID},
						sess, cmp.Or(shownAccessName(windowLabelOf(w)), shortWindowID(w.ID)))
				}
			}
		}
	}
	if t := d.linkPolicies.Load(); t != nil {
		for _, name := range slices.Sorted(maps.Keys(*t)) {
			who := name
			if name == config.LinkPolicyDefaultName {
				who = "every other machine"
			}
			for _, access := range (*t)[name].Allow {
				at, asked := known[key(AccessMachine, access, name)]
				if !slices.Contains(config.LinkCapabilities, access) || (!asked && slices.Contains(config.DefaultLinkAllow, access)) {
					continue
				}
				add(AccessMachine+":"+access+":"+name, accessRecord{State: AccessAllowed, Kind: AccessMachine, Access: access, Scope: AccessAlways, Machine: who, At: at}, nil, who)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b AccessEntry) int {
		return cmp.Or(cmp.Compare(accessStateRank(a.State), accessStateRank(b.State)), cmp.Compare(b.Since, a.Since))
	})
	return out
}

func accessStateRank(state string) int {
	return slices.Index([]string{AccessOpen, AccessAllowed, AccessRefused}, state)
}

func (d *Daemon) removeAccess(id string) (AccessEntry, *verbError) {
	entries := d.accessEntries()
	i := slices.IndexFunc(entries, func(e AccessEntry) bool { return e.ID == id })
	if i < 0 {
		return AccessEntry{}, invalidParam("id", "no access has the id "+echoName(id)+". list-access gives the ids")
	}
	e := entries[i]
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.State == AccessAllowed && e.Scope == AccessAlways {
		switch e.Kind {
		case AccessPane:
			if slices.ContainsFunc(s.records, func(r *accessRecord) bool { return r.ID == id && r.Set }) {
				d.resetGrants(e.Window)
			}
		case AccessMachine:
			_, name, _ := strings.Cut(strings.TrimPrefix(id, AccessMachine+":"), ":")
			if verr := d.allowMachine(name, e.Access, false); verr != nil {
				return e, verr
			}
			s.dropLocked(func(r *accessRecord) bool {
				return r.Kind == AccessMachine && r.Access == e.Access && strings.EqualFold(r.Machine, name)
			})
		case AccessLead:
			if verr := d.keepLeadKind(e.Window, e.Access, false); verr != nil {
				return e, verr
			}
		}
	}
	request := ""
	s.dropLocked(func(r *accessRecord) bool {
		if r.ID == id {
			request = r.request
		}
		return r.ID == id
	})
	if e.Window != "" {
		d.setExtraLocked(e.Window)
	}
	s.saveLocked()
	if request != "" {
		d.attention.endAsk(request, AttentionClosedResolved)
	}
	LogBasic("Access %s (%s) for %s removed by the person", e.Access, e.State, cmp.Or(shortWindowID(e.Window), e.Who))
	return e, nil
}
