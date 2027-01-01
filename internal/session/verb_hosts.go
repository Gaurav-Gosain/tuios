package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

// ErrVerbHostUnreachable reports a host that is configured and not answering.
// It is final: the caller reports it, and it does not retry into another name.
const ErrVerbHostUnreachable = "host_unreachable"

// ErrVerbPaneEnded is a pane on another machine that cannot come back: the
// daemon there no longer has it, or the link stayed down past its grace.
const ErrVerbPaneEnded = "pane_ended"

// ErrVerbUnknownHost reports a host name that is not in the configured table.
// Also final, and its message names every configured host.
const ErrVerbUnknownHost = "unknown_host"

const federationVerbBudget = 15 * time.Second

const hostAskBudget = 2 * time.Second

const noHostAnswer = "The host has not answered yet."

func (d *Daemon) hostAnswersBy(waitMS *int) (context.Context, context.CancelFunc) {
	wait := federationVerbBudget
	if waitMS != nil {
		wait = min(time.Duration(max(*waitMS, 0))*time.Millisecond, wait)
	}
	return context.WithTimeout(d.ctx, wait)
}

func askHosts[E any](d *Daemon, wait context.Context, host string, live func(federation.HostReport) (E, bool), ask func(context.Context, federation.HostReport) E, late func(federation.HostReport) E) []E {
	by := time.Now().Add(federationVerbBudget)
	var out []E
	var names []string
	var answers []chan E
	for _, name := range d.federation.Table().Names() {
		if host != "" && name != host {
			continue
		}
		answer := make(chan E, 1)
		names, answers = append(names, name), append(answers, answer)
		if r, ok := d.federation.Report(name); ok {
			if e, ok := live(r); ok {
				answer <- e
				continue
			}
		}
		go func() {
			ctx, cancel := context.WithDeadline(d.ctx, by)
			defer cancel()
			r := d.federation.SettledReport(ctx, name)
			if r.Status == federation.StatusConnecting {
				answer <- late(r)
				return
			}
			answer <- ask(ctx, r)
		}()
	}
	for i, name := range names {
		select {
		case e := <-answers[i]:
			out = append(out, e)
			continue
		default:
		}
		select {
		case e := <-answers[i]:
			out = append(out, e)
		case <-wait.Done():
			r, _ := d.federation.Report(name)
			r.Host = name
			out = append(out, late(r))
		}
	}
	return out
}

type hostSessionsEntry struct {
	Host   string             `json:"host"`
	Status federation.Status  `json:"status"`
	Reason string             `json:"reason,omitempty"`
	Detail string             `json:"detail,omitempty"`
	Error  string             `json:"error,omitempty"`
	Code   string             `json:"code,omitempty"`
	Result []remoteSessionRow `json:"sessions,omitempty"`
	hostFreshness
}

type hostFreshness struct {
	Stale     bool   `json:"stale,omitempty"`
	FetchedAt int64  `json:"fetched_at,omitempty"`
	NoAnswer  bool   `json:"no_answer,omitempty"`
	Events    string `json:"events,omitempty"`
}

type remoteSessionRow struct {
	Name         string            `json:"name"`
	DisplayName  string            `json:"display_name,omitempty"`
	WindowCount  int               `json:"window_count"`
	ScratchCount int               `json:"scratch_count,omitempty"`
	RailCount    int               `json:"rail_count,omitempty"`
	Attached     bool              `json:"attached,omitempty"`
	Restored     bool              `json:"restored,omitempty"`
	Global       bool              `json:"global,omitempty"`
	Space        string            `json:"space,omitempty"`
	LastActive   int64             `json:"last_active,omitempty"`
	Created      int64             `json:"created,omitempty"`
	AgentState   string            `json:"agent_state,omitempty"`
	DoneSeen     bool              `json:"done_seen,omitempty"`
	Agents       []remoteAgentPane `json:"agents,omitempty"`
	Dir          string            `json:"dir,omitempty"`
	Branch       string            `json:"branch,omitempty"`
	AgentTitle   string            `json:"agent_title,omitempty"`
}

type remoteAgentPane struct {
	ID        string           `json:"id"`
	Title     string           `json:"title,omitempty"`
	State     string           `json:"state"`
	StateAt   int64            `json:"state_at,omitempty"`
	DoneSeen  bool             `json:"done_seen,omitempty"`
	Harness   string           `json:"harness,omitempty"`
	Message   string           `json:"message,omitempty"`
	Kind      string           `json:"kind,omitempty"`
	Meta      []AgentMetaToken `json:"meta,omitempty"`
	Subagents int              `json:"subagents,omitempty"`
	Settled   bool             `json:"settled,omitempty"`
	WaitsOn   string           `json:"waits_on,omitempty"`
}

const (
	remoteAgentPanesMax = 32
	remoteAgentHostMax  = 256
	remoteAgentMetaMax  = 8
	remoteAgentTextMax  = 160
	remoteAgentIDMax    = 64
)

func plausibleWindowID(id string) bool {
	if id == "" || len(id) > remoteAgentIDMax {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func clipRemoteText(s string) string {
	if len(s) <= remoteAgentTextMax {
		return s
	}
	return strings.ToValidUTF8(s[:remoteAgentTextMax], "")
}

func agentPanes(windows []WindowSummary) []remoteAgentPane {
	var out []remoteAgentPane
	clip := clipRemoteText
	for _, w := range windows {
		if w.AgentState == "" || !plausibleWindowID(w.ID) {
			continue
		}
		if len(out) == remoteAgentPanesMax {
			break
		}
		p := remoteAgentPane{ID: w.ID, Title: clip(w.Title), State: clip(railState(w)), StateAt: w.AgentStateAt, DoneSeen: w.DoneSeen,
			Harness: clip(w.AgentHarness), Message: clip(w.AgentMessage), Kind: clip(w.AgentKind), Subagents: max(w.Subagents, 0),
			Settled: w.AgentSettled, WaitsOn: clip(w.AgentWaitsOn)}
		for _, t := range w.AgentMeta {
			if len(p.Meta) == remoteAgentMetaMax {
				break
			}
			p.Meta = append(p.Meta, AgentMetaToken{Key: clip(t.Key), Value: clip(t.Value)})
		}
		out = append(out, p)
	}
	return out
}

type remoteSessionListRow struct {
	remoteSessionRow
	Windows []WindowSummary `json:"windows"`
}

func railState(w WindowSummary) string {
	if w.FinishedUnread {
		return string(AgentStateDone)
	}
	return w.AgentState
}

func rollUpAgentState(windows []WindowSummary) (state string, seen bool) {
	best := 0
	for _, w := range windows {
		shown := railState(w)
		if r := sessiontree.AgentRank(shown, w.DoneSeen); r > best {
			best, state, seen = r, shown, w.DoneSeen
		}
	}
	return state, seen
}

type hostAgentsEntry struct {
	Host    string            `json:"host"`
	Status  federation.Status `json:"status"`
	Reason  string            `json:"reason,omitempty"`
	Error   string            `json:"error,omitempty"`
	Code    string            `json:"code,omitempty"`
	Session string            `json:"session,omitempty"`
	Agents  []remoteAgentRow  `json:"agents,omitempty"`
	hostFreshness
}

type remoteAgentRow struct {
	Session        string `json:"session,omitempty"`
	WindowID       string `json:"window_id"`
	Name           string `json:"name"`
	State          string `json:"state"`
	Message        string `json:"message,omitempty"`
	HarnessID      string `json:"harness_id,omitempty"`
	Unread         int    `json:"unread,omitempty"`
	Seen           int    `json:"seen,omitempty"`
	Ready          bool   `json:"ready,omitempty"`
	Since          int64  `json:"agent_state_at,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	BlockedBy      string `json:"blocked_by,omitempty"`
	CompletionSeq  uint64 `json:"completion_seq,omitempty"`
	FinishedUnread bool   `json:"finished_unread,omitempty"`
	Group          string `json:"group,omitempty"`
	Queued         int    `json:"queued,omitempty"`
}

func (r remoteAgentRow) selectorTarget(host string) SelectorTarget {
	state := AgentState(r.State)
	return SelectorTarget{
		Host:     host,
		Session:  r.Session,
		Name:     r.Name,
		State:    r.State,
		Harness:  r.HarnessID,
		Cwd:      r.Cwd,
		Group:    r.Group,
		NeedsYou: state.NeedsYou(),
	}
}

func filterHostAgents(entries []hostAgentsEntry, sel *Selector) {
	if sel == nil {
		return
	}
	for i := range entries {
		kept := entries[i].Agents[:0:0]
		for _, r := range entries[i].Agents {
			if sel.Match(r.selectorTarget(entries[i].Host)) {
				kept = append(kept, r)
			}
		}
		entries[i].Agents = kept
		entries[i].Session = soleSession(kept)
	}
}

func (d *Daemon) verbListHosts(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Route  bool `json:"route"`
		WaitMS *int `json:"wait_ms"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	far := cs != nil && cs.viaLink
	_, working := d.manager.HelloCounts()
	out := map[string]any{"type": "host_list", "events_push": true, "load": machineLoad(working)}
	if problems := d.configProblems(); len(problems) > 0 {
		out["config_problems"] = problems
	}
	if d.federation == nil {
		out["hosts"] = []federation.HostReport{}
		out["total"] = 0
		return out, nil
	}

	ctx, cancel := d.hostAnswersBy(p.WaitMS)
	defer cancel()
	askCtx, cancelAsk := context.WithTimeout(ctx, hostAskBudget)
	d.federation.AskWaiting(askCtx)
	cancelAsk()
	reports := d.federation.Reports(ctx)
	if p.Route && !far {
		routeCtx, cancelRoute := context.WithTimeout(d.ctx, routeAskBudget)
		d.federation.AskRoutes(routeCtx)
		cancelRoute()
	}
	for i := range reports {
		reports[i].Events, reports[i].EventsNote = d.fleet.mode(reports[i].Host)
		reports[i].Queued = d.outbox.count(reports[i].Host)
		reports[i].Muted = d.attention.hostMuted(reports[i].Host)
		if far {
			reports[i].ApprovalURL = ""
			reports[i].ApprovalRefused = false
			reports[i].Reason = linkSafeReason(reports[i].Status, reports[i].Reason)
		} else {
			reports[i].Path = d.federation.Path(reports[i].Host)
			if reports[i].Up() {
				reports[i].Route = d.federation.Route(reports[i].Host)
			}
		}
	}
	out["hosts"] = reports
	out["total"] = len(reports)
	return out, nil
}

func linkSafeReason(status federation.Status, reason string) string {
	if status == federation.StatusApproval {
		return federation.SignInSentence
	}
	return reason
}

func (d *Daemon) verbRetryHost(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Probe string `json:"probe"`
		Host  string `json:"host"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Probe != "" {
		if p.Host != "" {
			return nil, newVerbError(ErrVerbInvalidParams, "Specify either host or probe.")
		}
		p.Host = p.Probe
	}
	if p.Host == "" {
		return nil, newVerbError(ErrVerbInvalidParams, "retry-host needs a host")
	}
	if p.Host == federation.LocalHostName {
		return map[string]any{"type": "host_retry", "host": federation.LocalHostName, "status": federation.StatusUp}, nil
	}
	if verr := d.checkHostParam(p.Host); verr != nil {
		return nil, verr
	}
	if p.Probe != "" {
		d.federation.Probe(p.Host)
	} else {
		d.federation.Retry(p.Host)
	}
	out := map[string]any{"type": "host_retry", "host": p.Host}
	if r, ok := d.federation.Report(p.Host); ok {
		out["status"] = r.Status
		if r.ApprovalURL != "" {
			out["approval_url"] = r.ApprovalURL
		}
		if r.ApprovalRefused {
			out["approval_refused"] = true
		}
	}
	return out, nil
}

func (d *Daemon) verbListHostSessions(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Cached bool   `json:"cached"`
		Host   string `json:"host"`
		WaitMS *int   `json:"wait_ms"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}

	entries := make([]hostSessionsEntry, 0, 4)
	if p.Host == "" || p.Host == federation.LocalHostName {
		entries = append(entries, hostSessionsEntry{
			Host:   federation.LocalHostName,
			Status: federation.StatusUp,
			Result: localSessionRows(d.listSessions()),
		})
	}
	if p.Host == federation.LocalHostName {
		return map[string]any{"type": "host_session_list", "hosts": entries}, nil
	}

	if verr := d.checkHostParam(p.Host); verr != nil {
		return nil, verr
	}
	if d.federation == nil {
		return map[string]any{"type": "host_session_list", "hosts": entries}, nil
	}

	ctx, cancel := d.hostAnswersBy(p.WaitMS)
	defer cancel()
	if p.Cached {
		for _, name := range d.federation.Table().Names() {
			if p.Host != "" && p.Host != name {
				continue
			}
			r, ok := d.federation.Report(name)
			if !ok {
				continue
			}
			rows, at := d.fleet.cachedSessions(name)
			if !at.IsZero() {
				entries = append(entries, hostSessionsEntry{Host: name, Status: r.Status, Result: sessionRowsOut(rows), hostFreshness: hostFreshness{Stale: true, FetchedAt: at.Unix()}})
			}
		}
		return map[string]any{"type": "host_session_list", "hosts": entries}, nil
	}
	remote := askHosts(d, ctx, p.Host, func(r federation.HostReport) (hostSessionsEntry, bool) {
		if r.Status != federation.StatusUp {
			return hostSessionsEntry{}, false
		}
		cached, ok := d.fleet.liveSessions(r.Host)
		e := hostSessionsHead(cs, r)
		e.Result, e.Events = cached, fleetEventsLive
		return e, ok
	}, func(ctx context.Context, r federation.HostReport) hostSessionsEntry {
		return d.hostSessionsEntryFor(ctx, cs, r)
	}, func(r federation.HostReport) hostSessionsEntry {
		e := hostSessionsHead(cs, r)
		e.Events, _ = d.fleet.mode(r.Host)
		e.Error, e.Code, e.NoAnswer = noHostAnswer, ErrVerbHostUnreachable, true
		d.addKnownSessions(&e)
		return e
	})
	entries = append(entries, remote...)
	return map[string]any{"type": "host_session_list", "hosts": entries}, nil
}

func hostSessionsHead(cs *connState, r federation.HostReport) hostSessionsEntry {
	e := hostSessionsEntry{Host: r.Host, Status: r.Status, Reason: r.Reason, Detail: r.Detail}
	if cs != nil && cs.viaLink {
		e.Reason = linkSafeReason(e.Status, e.Reason)
	}
	return e
}

func (d *Daemon) addKnownSessions(e *hostSessionsEntry) {
	if cached, at := d.fleet.cachedSessions(e.Host); !at.IsZero() {
		e.Result, e.Stale, e.FetchedAt = sessionRowsOut(cached), true, at.Unix()
	}
}

func (d *Daemon) hostSessionsEntryFor(ctx context.Context, cs *connState, r federation.HostReport) hostSessionsEntry {
	e := hostSessionsHead(cs, r)
	e.Events, _ = d.fleet.mode(r.Host)
	var rows []remoteSessionListRow
	var err error
	if r.Status != federation.StatusUp {
		err = &federation.UnreachableError{Host: r.Host, Status: r.Status, Reason: r.Reason}
	} else {
		sessGen, _ := d.fleet.gens(r.Host)
		rows, err = d.fetchHostSessions(ctx, r.Host)
		if err == nil {
			d.fleet.storeSessionsIfGen(r.Host, rows, sessGen)
		}
	}
	if err != nil {
		e.Error, e.Code = hostListingErrorText(err, "session list")
		d.addKnownSessions(&e)
		return e
	}
	e.Result = sessionRowsOut(rows)
	return e
}

var errHostAnswerUnreadable = errors.New("the host sent a listing this build cannot read")

func decodeHostSessions(raw json.RawMessage) ([]remoteSessionListRow, error) {
	var decoded struct {
		Sessions []remoteSessionListRow `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &decoded); err != nil {
		return nil, errHostAnswerUnreadable
	}
	return decoded.Sessions, nil
}

func sessionRowsOut(in []remoteSessionListRow) []remoteSessionRow {
	rows := make([]remoteSessionRow, 0, len(in))
	left := remoteAgentHostMax
	for _, r := range in {
		r.AgentState, r.DoneSeen = rollUpAgentState(r.Windows)
		r.remoteSessionRow.ScratchCount = ScratchPanes(r.Windows)
		r.remoteSessionRow.RailCount = RailPanes(r.Windows)
		agents := agentPanes(r.Windows)
		if len(agents) > left {
			agents = agents[:left]
		}
		left -= len(agents)
		r.remoteSessionRow.Agents = agents
		r.remoteSessionRow.Dir = clipRemoteText(r.remoteSessionRow.Dir)
		r.remoteSessionRow.Branch = clipRemoteText(r.remoteSessionRow.Branch)
		r.remoteSessionRow.AgentTitle = clipRemoteText(SessionAgentTitle(r.Windows))
		rows = append(rows, r.remoteSessionRow)
	}
	return rows
}

func (d *Daemon) fetchHostSessions(ctx context.Context, host string) ([]remoteSessionListRow, error) {
	raw, err := d.federation.Call(ctx, host, "list-sessions", nil)
	if err != nil {
		return nil, err
	}
	return decodeHostSessions(raw)
}

func (d *Daemon) fetchHostAgents(ctx context.Context, host string, all bool) ([]remoteAgentRow, error) {
	raw, err := d.federation.Call(ctx, host, "list-agents", map[string]any{"all": all, "all_sessions": true})
	if err == nil {
		return decodeHostAgents(raw, "")
	}
	var rerr *federation.RemoteError
	if !errors.As(err, &rerr) || rerr.Code != ErrVerbInvalidParams {
		return nil, err
	}
	sessions, err := d.fetchHostSessions(ctx, host)
	if err != nil {
		return nil, err
	}
	var out []remoteAgentRow
	for _, s := range sessions {
		raw, err := d.federation.Call(ctx, host, "list-agents", map[string]any{"all": all, "session": s.Name})
		if err != nil {
			if errors.As(err, &rerr) && rerr.Code == ErrVerbSessionNotFound {
				continue
			}
			return nil, err
		}
		rows, err := decodeHostAgents(raw, s.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(out) >= fleetMaxAgents {
			break
		}
	}
	return out, nil
}

func decodeHostAgents(raw json.RawMessage, session string) ([]remoteAgentRow, error) {
	var decoded struct {
		Session string           `json:"session"`
		Agents  []remoteAgentRow `json:"agents"`
	}
	if err := jsonx.Unmarshal(raw, &decoded); err != nil {
		return nil, errHostAnswerUnreadable
	}
	fallback := firstNonEmpty(decoded.Session, session)
	for i := range decoded.Agents {
		if decoded.Agents[i].Session == "" {
			decoded.Agents[i].Session = fallback
		}
		decoded.Agents[i].Queued = min(max(decoded.Agents[i].Queued, 0), config.MaxQueueMax)
	}
	return decoded.Agents, nil
}

func soleSession(rows []remoteAgentRow) string {
	if len(rows) == 0 {
		return ""
	}
	s := rows[0].Session
	for _, r := range rows[1:] {
		if r.Session != s {
			return ""
		}
	}
	return s
}

func (d *Daemon) verbListHostAgents(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Host   string `json:"host"`
		All    bool   `json:"all"`
		Select string `json:"select"`
		WaitMS *int   `json:"wait_ms"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	var sel *Selector
	if p.Select != "" {
		var verr *verbError
		if sel, verr = d.parseVerbSelector(p.Select); verr != nil {
			return nil, verr
		}
	}
	answer := func(entries []hostAgentsEntry) (any, *verbError) {
		filterHostAgents(entries, sel)
		out := map[string]any{"type": "host_agent_list", "hosts": entries}
		if sel != nil {
			out["select"] = sel.String()
		}
		return out, nil
	}

	entries := make([]hostAgentsEntry, 0, 4)
	if p.Host == "" || p.Host == federation.LocalHostName {
		e := hostAgentsEntry{Host: federation.LocalHostName, Status: federation.StatusUp}
		localParams, _ := jsonx.Marshal(map[string]any{"all": p.All, "all_sessions": true})
		result, verr := d.verbListAgents(cs, localParams)
		switch {
		case verr != nil:
			e.Error, e.Code = verr.Message, verr.Code
		default:
			e.Agents = localAgentRows(result)
			e.Session = soleSession(e.Agents)
		}
		entries = append(entries, e)
	}
	if p.Host == federation.LocalHostName {
		return answer(entries)
	}

	if verr := d.checkHostParam(p.Host); verr != nil {
		return nil, verr
	}
	if d.federation == nil {
		return answer(entries)
	}

	ctx, cancel := d.hostAnswersBy(p.WaitMS)
	defer cancel()
	remote := askHosts(d, ctx, p.Host, func(r federation.HostReport) (hostAgentsEntry, bool) {
		if p.All || p.Host != "" && p.WaitMS == nil || r.Status != federation.StatusUp {
			return hostAgentsEntry{}, false
		}
		cached, ok := d.fleet.liveAgents(r.Host)
		e := hostAgentsEntry{Host: r.Host, Status: r.Status, Reason: r.Reason, Agents: cached, Session: soleSession(cached)}
		e.Events = fleetEventsLive
		return e, ok
	}, func(ctx context.Context, r federation.HostReport) hostAgentsEntry {
		return d.hostAgentsEntryFor(ctx, r, p.All)
	}, func(r federation.HostReport) hostAgentsEntry {
		e := hostAgentsEntry{Host: r.Host, Status: r.Status, Reason: r.Reason}
		e.Events, _ = d.fleet.mode(r.Host)
		e.Error, e.Code, e.NoAnswer = noHostAnswer, ErrVerbHostUnreachable, true
		d.addKnownAgents(&e)
		return e
	})
	entries = append(entries, remote...)
	return answer(entries)
}

func (d *Daemon) addKnownAgents(e *hostAgentsEntry) {
	if cached, at := d.fleet.cachedAgents(e.Host); !at.IsZero() {
		e.Agents, e.Stale, e.FetchedAt = cached, true, at.Unix()
	}
}

func (d *Daemon) hostAgentsEntryFor(ctx context.Context, r federation.HostReport, all bool) hostAgentsEntry {
	host := r.Host
	e := hostAgentsEntry{Host: host, Status: r.Status, Reason: r.Reason}
	e.Events, _ = d.fleet.mode(host)
	var err error
	var rows []remoteAgentRow
	var agGen uint64
	if r.Status != federation.StatusUp {
		err = &federation.UnreachableError{Host: host, Status: r.Status, Reason: r.Reason}
	} else {
		_, agGen = d.fleet.gens(host)
		rows, err = d.fetchHostAgents(ctx, host, all)
	}
	if err != nil {
		e.Error, e.Code = hostListingErrorText(err, "agent list")
		d.addKnownAgents(&e)
		return e
	}
	if !all {
		d.fleet.storeAgentsIfGen(host, rows, agGen)
	}
	e.Agents, e.Session = rows, soleSession(rows)
	return e
}

func hostListingErrorText(err error, what string) (string, string) {
	if errors.Is(err, errHostAnswerUnreadable) {
		return "The host sent a " + what + " this build cannot read.", ErrVerbInternal
	}
	return federationErrorText(err)
}

func (d *Daemon) checkHostParam(name string) *verbError {
	if name == "" {
		return nil
	}
	if !d.hasHosts() {
		return verbErrParamCmd(ErrVerbUnknownHost, "unknown host "+echoName(name)+". No hosts are configured.", "host", "tuios hosts add "+name+" user@machine", "Add the machine with 'tuios hosts add'. The daemon opens the link at once.")
	}
	if _, err := d.federation.Table().Lookup(name); err != nil {
		return hintedVerbError(ErrVerbUnknownHost, err.Error(), &VerbHint{
			Param:     "host",
			Command:   "tuios hosts",
			Available: d.federation.Table().Names(),
			Detail:    "A host name is matched exactly. Nothing is guessed, so a near miss cannot reach the wrong machine.",
		})
	}
	return nil
}

func federationErrorText(err error) (string, string) {
	if err == nil {
		return "", ""
	}
	if errors.Is(err, federation.ErrUnknownHost) {
		return err.Error(), ErrVerbUnknownHost
	}
	if _, ok := errors.AsType[*federation.LinkRefusal](err); ok {
		return err.Error(), ErrVerbForbidden
	}
	return err.Error(), ErrVerbHostUnreachable
}

func localSessionRows(infos []SessionInfo) []remoteSessionRow {
	out := make([]remoteSessionRow, 0, len(infos))
	left := remoteAgentHostMax
	for _, s := range infos {
		state, seen := rollUpAgentState(s.Windows)
		agents := agentPanes(s.Windows)
		if len(agents) > left {
			agents = agents[:left]
		}
		left -= len(agents)
		out = append(out, remoteSessionRow{
			Name:         s.Name,
			DisplayName:  s.DisplayName,
			WindowCount:  s.WindowCount,
			ScratchCount: ScratchPanes(s.Windows),
			RailCount:    RailPanes(s.Windows),
			Attached:     s.Attached,
			Restored:     s.Restored,
			Global:       s.Global,
			Space:        s.Space,
			LastActive:   s.LastActive,
			Created:      s.Created,
			AgentState:   state,
			DoneSeen:     seen,
			Agents:       agents,
			Dir:          s.Dir,
			Branch:       s.Branch,
			AgentTitle:   SessionAgentTitle(s.Windows),
		})
	}
	return out
}

func localAgentRows(result any) []remoteAgentRow {
	m, ok := result.(map[string]any)
	if !ok {
		return nil
	}
	fallback, _ := m["session"].(string)
	rawAgents, ok := m["agents"].([]map[string]any)
	if !ok {
		raw, err := jsonx.Marshal(result)
		if err != nil {
			return nil
		}
		rows, err := decodeHostAgents(raw, "")
		if err != nil {
			return nil
		}
		return rows
	}
	rows := make([]remoteAgentRow, 0, len(rawAgents))
	for _, a := range rawAgents {
		sess, _ := a["session"].(string)
		if sess == "" {
			sess = fallback
		}
		winID, _ := a["window_id"].(string)
		name, _ := a["name"].(string)
		state, _ := a["state"].(string)
		msg, _ := a["message"].(string)
		harness, _ := a["harness_id"].(string)
		unread, _ := a["unread"].(int)
		seen, _ := a["seen"].(int)
		ready, _ := a["ready"].(bool)
		since, _ := a["agent_state_at"].(int64)
		cwd, _ := a["cwd"].(string)
		blockedBy, _ := a["blocked_by"].(string)
		compSeq, _ := a["completion_seq"].(uint64)
		finUnread, _ := a["finished_unread"].(bool)
		group, _ := a["group"].(string)
		queued, _ := a["queued"].(int)
		rows = append(rows, remoteAgentRow{
			Session:        sess,
			WindowID:       winID,
			Name:           name,
			State:          state,
			Message:        msg,
			HarnessID:      harness,
			Unread:         unread,
			Seen:           seen,
			Ready:          ready,
			Since:          since,
			Cwd:            cwd,
			BlockedBy:      blockedBy,
			CompletionSeq:  compSeq,
			FinishedUnread: finUnread,
			Group:          group,
			Queued:         min(max(queued, 0), config.MaxQueueMax),
		})
	}
	return rows
}
