package session

import (
	"cmp"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// AccessAsk is what the access dialog shows. See daemonclient.AccessAsk.
type AccessAsk = daemonclient.AccessAsk

// AccessGiven is an access that the person gave to another machine. See
// daemonclient.AccessGiven.
type AccessGiven = daemonclient.AccessGiven

// AccessPrompt is one agent that a request for access covers. See
// daemonclient.AccessPrompt.
type AccessPrompt = daemonclient.AccessPrompt

// Who asks for access, the kind of an AccessAsk and an AccessEntry.
const (
	// AccessLead is an agent that wants to answer prompts of the agents it
	// started. Access is a kind of LeadAnswerNames.
	AccessLead = "lead"
	// AccessPane is an agent that wants a pane grant.
	AccessPane = "pane"
	// AccessMachine is another machine that wants a link capability here.
	AccessMachine = "machine"
	// AccessRestore is tuios itself. It offers a pane the access that it lost
	// in a save that failed.
	AccessRestore = "restore"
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

const accessCounted = "counted"

const leadHandedToAsk = 3

const (
	accessMaxOpen     = 64
	accessMaxPerPane  = 3
	accessMaxPerLink  = 3
	accessMaxMachines = 16
	accessMaxUnpinned = 8
	accessMaxRecords  = 512
	accessMaxName     = 40
)

// AccessEntry is one row of the access list: what the person allowed or
// refused, or what still waits for an answer. Who is written by tuios. Name is
// what the pane calls itself.
type AccessEntry struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Kind    string `json:"kind"`
	Access  string `json:"access"`
	Who     string `json:"who"`
	Name    string `json:"name,omitempty"`
	What    string `json:"what"`
	Scope   string `json:"scope,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Session string `json:"session,omitempty"`
	Window  string `json:"window,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// WithKey says that the entry is only for a machine that proves its paired
	// key. Another machine of the same name does not have it.
	WithKey bool `json:"with_key,omitempty"`
}

type accessRecord struct {
	Guarded bool              `json:"guarded,omitempty"`
	ID      string            `json:"id"`
	State   string            `json:"state"`
	Kind    string            `json:"kind"`
	Access  string            `json:"access"`
	Scope   string            `json:"scope,omitempty"`
	Window  string            `json:"window,omitempty"`
	Machine string            `json:"machine,omitempty"`
	Listed  string            `json:"listed,omitempty"`
	Reason  string            `json:"reason,omitempty"`
	Name    string            `json:"name,omitempty"`
	Harness string            `json:"harness,omitempty"`
	PID     int               `json:"pid,omitempty"`
	Start   uint64            `json:"start,omitempty"`
	Tasks   []string          `json:"tasks,omitempty"`
	Offer   bool              `json:"offer,omitempty"`
	Unsure  bool              `json:"unsure,omitempty"`
	Pair    string            `json:"pair,omitempty"`
	Set     bool              `json:"set,omitempty"`
	Hand    bool              `json:"hand,omitempty"`
	Count   int               `json:"count,omitempty"`
	Asked   bool              `json:"asked,omitempty"`
	Key     string            `json:"key,omitempty"`
	Changed bool              `json:"changed,omitempty"`
	Prompts map[string]string `json:"prompts,omitempty"`
	At      int64             `json:"at"`

	request string
	link    string
	twin    bool
	show    accessShow
}

type accessStore struct {
	mu      sync.Mutex
	path    string
	file    fileSaver
	allowed fileSaver
	records []*accessRecord
	held    atomic.Int32
	full    map[string]bool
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
	config.LinkAllowPreview:     {"open the web pages of panes", "open the web pages that programs in panes serve on"},
	config.LinkAllowWrite:       {"type in panes", "type in the panes of"},
	config.LinkAllowRespond:     {"answer agents", "approve commands and answer questions on"},
	config.LinkAllowFiles:       {"copy files", "read and write files on"},
	config.LinkAllowTranscripts: {"read agent conversations", "read the conversations of the agents on"},
	config.LinkAllowX11:         {"show programs on its screen", "show programs on its own screen that run on"},
}

// MachineAccessWords says what a link capability lets a machine do, as the
// end of "HOST does not let this machine ...".
func MachineAccessWords(access string) string { return machineAccessDoes[access][0] }

func machineAccessWords(access, machine, here, at string) accessWords {
	does := machineAccessDoes[access]
	if strings.EqualFold(machine, here) {
		here = "this machine"
	}
	who := "You, and the agents on " + machine + ", can then "
	w := accessWords{
		wants:   does[0] + " " + at,
		title:   "Let " + machine + " " + does[0] + " " + at + "?",
		meaning: []string{who + does[1] + " " + here + "."},
	}
	if access == config.LinkAllowRespond {
		w.meaning = []string{who + "do this on " + here + ":", "- Answer questions.", "- Approve commands.", "- Read what the agents wrote.", "This stays until you take it back."}
	}
	switch access {
	case config.LinkAllowRespond, config.LinkAllowWrite, config.LinkAllowOpen:
		w.warning = "What runs " + at + " runs with your rights."
	}
	return w
}

func (r *accessRecord) words(here, at string) accessWords {
	if r.Hand {
		return accessWords{wants: "answer one prompt"}
	}
	switch r.Kind {
	case AccessLead:
		return leadAccessWords[r.Access]
	case AccessMachine:
		return machineAccessWords(r.Access, r.Machine, here, at)
	case AccessLinkLead:
		return linkLeadWords(r.Machine)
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
	case r.fromMachine():
		return []string{"No", "Yes"}
	case r.Offer && !r.proc().timed:
		return []string{"Not now", "Always for this lead"}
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
	case r.fromMachine() || answer == len(r.answers())-1:
		return AccessAlways
	case r.Offer:
		return AccessOnce
	}
	return AccessAgent
}

func (r *accessRecord) fromMachine() bool {
	return r.Kind == AccessMachine || r.Kind == AccessLinkLead
}

func accessPath() string {
	return filepath.Join(getResurrectionDir(), "access", "access.json")
}

func (s *accessStore) saveLocked() {
	s.held.Store(int32(len(s.records))) //nolint:gosec // at most accessMaxRecords
	if s.path == "" {
		return
	}
	ids := make(map[string]bool)
	for _, r := range s.records {
		if r.State == AccessAllowed {
			r.Guarded = true
			ids[r.ID] = true
		}
	}
	data, err := jsonx.Marshal(s.records)
	if err != nil {
		LogError("Failed to save the access list: %v", err)
		return
	}
	s.allowed.save(s.path+".allowed", mustJSON(ids))
	s.file.save(s.path, data)
}

func (s *accessStore) findLocked(kind, access, window, machine string) *accessRecord {
	for _, r := range s.records {
		if r.Kind == kind && r.Access == access && r.Window == window && strings.EqualFold(r.Machine, machine) && r.Scope != AccessOnce && !r.Set && r.State != accessCounted {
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

//go:noinline
func (s *accessStore) dropLocked(match func(*accessRecord) bool) bool {
	n := len(s.records)
	s.records = sortx.DeleteFunc(s.records, match)
	return len(s.records) != n
}

var accessNameQuotes = strings.NewReplacer("“", "'", "”", "'", "„", "'", "‟", "'", "\"", "'")

func shownAccessName(s string) string {
	name, _ := CleanAgentMetaValue(s)
	name = accessNameQuotes.Replace(name)
	if r := []rune(name); len(r) > accessMaxName {
		name = strings.TrimSpace(string(r[:accessMaxName-1])) + "…"
	}
	return name
}

func (d *Daemon) hereName() string { return cmp.Or(d.hostedPaneHostName(), "this machine") }

func (d *Daemon) accessItem(r *accessRecord) AttentionItem {
	return d.accessItemAt(r, d.hereName(), "here")
}

func (d *Daemon) accessItemAt(r *accessRecord, here, at string) AttentionItem {
	w := r.words(here, at)
	item := AttentionItem{
		Summary: w.title,
		Options: r.answers(),
		Name:    r.Machine,
		Access: &AccessAsk{
			Kind: r.Kind, Access: r.Access, Wants: w.wants, Machine: r.Machine,
			Reason: r.Reason, Meaning: slices.Clone(w.meaning), Warning: w.warning, Listed: r.Listed,
		},
	}
	if r.Unsure {
		used := "used "
		if r.Access == config.LinkAllowRespond {
			used = "pressed an answer on "
		}
		item.Access.NameWarnings = []string{"Each machine that calls itself " + r.Machine + " gets this."}
		item.Access.Warning = "Say Yes only if you just " + used + "that machine."
	}
	if r.Changed {
		item.Access.Warning = "Another key had this name before. Say Yes only if you moved or set up " + r.Machine + " again. The old key then loses this access."
	}
	if r.Window == "" {
		return item
	}
	pane, ok := d.placeOnPane(r.Window, &item)
	item.Name = r.Name
	item.Access.Who = "pane " + shortWindowID(r.Window)
	if ok {
		item.Access.Who = d.paneWho(&pane)
	}
	mixed := mixedAlphabets(r.Name)
	if r.Offer {
		item.Access.Agents = d.offeredAgents(r)
		for _, a := range item.Access.Agents {
			mixed = mixed || mixedAlphabets(a.Name)
		}
		item.Access.Meaning = append([]string{d.leadWaitWords(r.Window, len(r.Prompts))}, item.Access.Meaning...)
	}
	if r.twin {
		item.Access.NameWarnings = append(item.Access.NameWarnings, "Another request has the same name. Check the pane before you answer.")
	}
	if mixed {
		item.Access.NameWarnings = append(item.Access.NameWarnings, "A name here mixes alphabets, so it can look like another name.")
	}
	if r.Count > 0 {
		item.Access.Meaning = append([]string{"This agent answered " + strconv.Itoa(r.Count) + " of these when you handed them over."}, item.Access.Meaning...)
	}
	return item
}

func (d *Daemon) leadWaitWords(lead string, waiting int) string {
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
		return "This agent started another agent. It waits on" + what
	}
	wait := strconv.Itoa(waiting) + " " + plural.Word(waiting, "waits", "wait")
	switch {
	case waiting == started && started == 2:
		wait = "Both wait"
	case waiting == started:
		wait = "All wait"
	}
	return "This agent started " + strconv.Itoa(started) + " agents. " + wait + " on" + what
}

func (d *Daemon) openAccessLocked(r *accessRecord) *verbError {
	s := &d.access
	if s.fullForLocked(r) {
		return verbErrDetail(ErrVerbRateLimited, "too many requests for access wait for the person", "Nothing was asked. Wait until the person answers one, then ask again.")
	}
	hold, err := d.attention.openAskEnding(d.accessItem(r), false, d.accessAskEnded)
	if err != nil {
		return newVerbError(ErrVerbRateLimited, "the Inbox is full, so nothing was asked. Try again later")
	}
	r.request, r.State = hold.id, AccessOpen
	if !slices.Contains(s.records, r) {
		s.records = append(s.records, r)
	}
	d.refreshTwinsLocked()
	for len(s.records) > accessMaxRecords {
		old := -1
		for i, o := range s.records {
			if o.State == AccessRefused {
				old = i
				break
			}
		}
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
	d.accessPlaceFreedLocked()
	s.saveLocked()
}

func (d *Daemon) leadMayHold(w *WindowState, kind leadKinds, g Grants) string {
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

func (d *Daemon) offerLeadAccess(lead WindowState, child, promptID string) *verbError {
	if d.leadMayHold(&lead, leadStartup, 0) != "" {
		return nil
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(AccessLead, LeadAnswerStartup, lead.ID, "")
	if r != nil && r.Offer && !d.accessStands(r) {
		d.endAccessLocked(func(o *accessRecord) bool { return o == r })
		r = nil
	}
	mark := accessRecord{}
	if sess := d.sessionHoldingWindow(lead.ID); sess != nil && (r == nil || r.State == AccessOpen && r.Offer && !r.proc().timed) {
		d.markAccess(nil, sess, &lead, &mark)
	}
	switch {
	case r == nil:
		verr := d.openAccessLocked(&accessRecord{
			ID: newApprovalID(), Kind: AccessLead, Access: LeadAnswerStartup, Window: lead.ID, Name: shownAccessName(windowLabelOf(&lead)),
			Harness: mark.Harness, PID: mark.PID, Start: mark.Start,
			Offer: true, Prompts: map[string]string{child: promptID}, At: time.Now().UnixNano(),
		})
		if verr != nil {
			if s.full == nil {
				s.full = map[string]bool{}
			}
			s.full[lead.ID] = true
			return verr
		}
	case r.State == AccessOpen && r.Offer && (r.Prompts[child] != promptID || mark.PID != 0):
		if mark.PID != 0 {
			r.PID, r.Start = mark.PID, mark.Start
		}
		r.Prompts[child] = promptID
		d.refreshAccessLocked(r)
	}
	return nil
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

func (a *attentionStore) askIsOwnLocked(h *askHold) bool {
	it := a.items[h.itemID]
	return it != nil && (it.Queued != "" || it.Access != nil && it.Access.Kind == AccessLead && it.Access.Reason == "")
}

func (s *accessStore) mayAnswerOnce(lead, child, promptID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.records {
		id, ok := r.Prompts[child]
		if ok && r.State == AccessAllowed && r.Scope == AccessOnce && r.Window == lead && (promptID == "" || id == promptID) && r.proc().timed && !r.proc().exited() {
			return true
		}
	}
	return false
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
		d.accessPlaceFreedLocked()
		s.saveLocked()
	}
}

func (d *Daemon) noteAccessEvent(ev SessionEvent) {
	if ev.Window == "" || d.ctx.Err() != nil {
		return
	}
	switch ev.Type {
	case EventWindowClosed, EventWindowExit, EventWindowForeground, EventAgentState, eventAgentHarness:
	default:
		return
	}
	if d.access.held.Load() == 0 {
		return
	}
	go func() {
		var w *WindowState
		live := false
		if sess := d.sessionHoldingWindow(ev.Window); sess != nil {
			w, live = findWindowStatePtr(sess.GetState(), ev.Window)
		}
		if d.ctx.Err() != nil {
			return
		}
		exited := ev.Type == EventWindowExit
		if !live || exited || w.AgentState != AgentStateNeedsInput {
			d.accessPromptGone(ev.Window)
		}
		switch {
		case !live:
			d.endPaneAccess(ev.Window, func(*accessRecord) bool { return true })
		case exited, w.AgentState == AgentStateNone && ev.Type == EventAgentState:
			d.endPaneAccess(ev.Window, untilAgentEnds)
		}
		if live && !exited {
			d.checkPaneAccess(w)
		}
	}()
}

func untilAgentEnds(r *accessRecord) bool {
	return r.State == accessCounted || (r.State == AccessAllowed && (r.Scope != AccessAlways || r.Hand))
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

type machinePolicies struct {
	table linkPolicyTable
	file  map[string]config.HostConfig
}

func (d *Daemon) writeMachineAllow(machine, word string, on, withKey bool) (machinePolicies, error) {
	if d.configPath == "" {
		return machinePolicies{}, errors.New("this daemon reads no config file")
	}
	write := d.setLinkAllow
	if write == nil {
		write = config.SetLinkAllowInFile
	}
	file, _, err := write(d.configPath, machine, word, on, withKey)
	if err != nil {
		return machinePolicies{}, err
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
	policy, h := config.LinkPolicyFor(cur, peer), next[key]
	list, have := &h.Allow, policy.Allow
	if withKey {
		list, have = &h.AllowWithKey, policy.AllowWithKey
	}
	*list = sortx.DeleteFunc(slices.Clone(have), func(c string) bool { return c == word })
	if on {
		*list = append(*list, word)
	}
	next[key] = h
	return machinePolicies{table: next, file: file}, nil
}

func configNotChanged(err error) *verbError {
	return verbErrDetail(ErrVerbCommandFailed, "the config file was not changed, so nothing was changed: "+err.Error(), "Check that tuios can write the config file, then answer again.")
}

func (d *Daemon) stopRevokedTransfers() {
	if d.transfers != nil {
		d.transfers.failRevoked()
	}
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
	if sess := d.sessionHoldingWindow(window); sess != nil {
		d.birthMu.Lock()
		defer d.birthMu.Unlock()
		d.setGrantsLocked(sess, window, nil, "")
	}
}

func (d *Daemon) setGrantsLocked(sess *Session, window string, g *Grants, by string) bool {
	if !d.manager.grants.set(window, g) {
		return false
	}
	follows := false
	if w, ok := findWindowState(sess.GetState(), window); ok && by == grantsByPerson {
		now, _ := d.manager.grants.base(window)
		follows = true
		for _, most := range d.capsOver(d.windowStanding(sess, &w)) {
			if !most.Covers(now) {
				follows = false
				break
			}
		}
	}
	sess.saveGrants(window, g, by, follows)
	d.settleLocked()
	return true
}

func (s *Session) saveGrants(window string, g *Grants, by string, follows bool) {
	_ = s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == window {
				st.Windows[i].Grants, st.Windows[i].LostGrants, st.Windows[i].GrantsBy = grantNamesPtr(g), nil, by
				under := st.Windows[i].Under.value()
				under.Follows = follows
				st.Windows[i].Under = under.saved()
			}
		}
		return nil
	})
}

func (d *Daemon) accessEntries() []AccessEntry {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	d.endAccessLocked(func(r *accessRecord) bool { return !d.accessStands(r) })
	here := d.hereName()
	out := []AccessEntry{}
	known := map[string]int64{}
	key := func(kind, access, owner string) string {
		return kind + "\x00" + access + "\x00" + strings.ToLower(owner)
	}
	add := func(id string, r accessRecord, sess *Session, who string) {
		e := AccessEntry{
			ID: id, State: r.State, Kind: r.Kind, Access: r.Access, Who: who, What: r.words(here, "here").wants,
			Scope: r.Scope, Since: r.At, Window: r.Window, Reason: r.Reason,
			WithKey: r.Kind == AccessMachine && (r.State == AccessAllowed && !r.Unsure || r.Pair != ""),
		}
		if w, ok := d.windowOf(r.Window); ok {
			e.Name = shownAccessName(windowLabelOf(w))
		}
		if sess != nil {
			e.Session = sess.Name()
		}
		out = append(out, e)
	}
	for _, r := range s.records {
		if r.State == accessCounted {
			continue
		}
		if r.Kind == AccessLinkLead {
			add(r.ID, *r, nil, r.Machine)
			continue
		}
		if r.Kind == AccessMachine {
			known[key(machineKind(!r.Unsure), r.Access, r.Machine)] = r.At
			if r.State != AccessAllowed {
				add(r.ID, *r, nil, r.Machine)
			}
			continue
		}
		sess := d.sessionHoldingWindow(r.Window)
		if sess == nil {
			continue
		}
		w, ok := findWindowStatePtr(sess.GetState(), r.Window)
		if !ok {
			continue
		}
		if r.Scope != AccessOnce && !r.Set {
			known[key(r.Kind, r.Access, r.Window)] = r.At
		}
		add(r.ID, *r, sess, d.paneWho(w))
	}
	for _, sess := range d.manager.AllSessions() {
		st := sess.GetState()
		for i := range st.Windows {
			w := &st.Windows[i]
			for _, access := range savedLeadKinds(w.LeadAnswers).names() {
				if _, ok := known[key(AccessLead, access, w.ID)]; !ok {
					add(AccessLead+":"+access+":"+w.ID, accessRecord{State: AccessAllowed, Kind: AccessLead, Access: access, Scope: AccessAlways, Window: w.ID},
						sess, d.paneWho(w))
				}
			}
		}
	}
	if t := d.linkPolicies.Load(); t != nil {
		nameKeys := make([]string, 0, len(*t))
		for k := range *t {
			nameKeys = append(nameKeys, k)
		}
		slices.Sort(nameKeys)
		for _, name := range nameKeys {
			who := name
			if name == config.LinkPolicyDefaultName {
				who = "every other machine"
			}
			h := (*t)[name]
			if name == config.LinkPolicyDefaultName {
				h.AllowWithKey = nil
			}
			for i, access := range slices.Concat(h.Allow, h.AllowWithKey) {
				withKey := i >= len(h.Allow)
				at, asked := known[key(machineKind(withKey), access, name)]
				if !asked && !slices.Contains(h.AllowWithKey, access) {
					at, asked = known[key(machineKind(true), access, name)]
				}
				if !slices.Contains(config.LinkCapabilities, access) || (!asked && !withKey && slices.Contains(config.DefaultLinkAllow, access)) {
					continue
				}
				add(machineAccessID(access, name, withKey), accessRecord{State: AccessAllowed, Kind: AccessMachine, Access: access, Scope: AccessAlways, Machine: who, At: at, Unsure: !withKey}, nil, who)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return cmp.Or(cmp.Compare(accessStateRank(a.State), accessStateRank(b.State)), cmp.Compare(b.Since, a.Since)) < 0
	})
	return out
}

func machineKind(withKey bool) string {
	if withKey {
		return AccessMachine + "+key"
	}
	return AccessMachine
}

func machineAccessID(access, machine string, withKey bool) string {
	return machineKind(withKey) + ":" + access + ":" + machine
}

func accessStateRank(state string) int {
	return slices.Index([]string{AccessOpen, AccessAllowed, AccessRefused}, state)
}

func (d *Daemon) removeAccess(id string) (AccessEntry, *verbError) {
	entries := d.accessEntries()
	i := -1
	for idx, e := range entries {
		if strings.EqualFold(e.ID, id) {
			i = idx
			break
		}
	}
	if i < 0 {
		return AccessEntry{}, invalidParam("id", "no access has the id "+echoName(id)+". list-access gives the ids")
	}
	e := entries[i]
	id = e.ID
	s := &d.access
	var machine string
	var policies machinePolicies
	if e.State == AccessAllowed && e.Scope == AccessAlways && e.Kind == AccessMachine {
		machine = strings.SplitN(id, ":", 3)[2]
		d.configMu.Lock()
		defer d.configMu.Unlock()
		var err error
		if policies, err = d.writeMachineAllow(machine, e.Access, false, e.WithKey); err != nil {
			return e, configNotChanged(err)
		}
		defer d.stopRevokedTransfers()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.State == AccessAllowed && e.Scope == AccessAlways {
		switch e.Kind {
		case AccessPane:
			found := false
			for _, r := range s.records {
				if r.ID == id && r.Set {
					found = true
					break
				}
			}
			if found {
				d.resetGrants(e.Window)
			}
		case AccessMachine:
			d.storeLinkPolicies(policies.table, policies.file)
			s.dropLocked(func(r *accessRecord) bool {
				return r.Kind == AccessMachine && r.Access == e.Access && strings.EqualFold(r.Machine, machine) && r.Unsure == !e.WithKey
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
	if request != "" {
		d.attention.endAsk(request, AttentionClosedResolved)
	}
	d.accessPlaceFreedLocked()
	s.saveLocked()
	LogBasic("Access %s (%s) for %s removed by the person", e.Access, e.State, cmp.Or(shortWindowID(e.Window), e.Who))
	return e, nil
}
