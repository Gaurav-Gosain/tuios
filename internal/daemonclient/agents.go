package daemonclient

import (
	"errors"
	"slices"
)

// AgentParent is the direct parent as resolved by list-agents.
type AgentParent struct {
	PaneRef
	Gone bool `json:"gone"`
}

// LinkLead names the pane that started a worker over a machine link.
// An unpinned machine name is a claim. No field grants any rights.
type LinkLead struct {
	Run     string `json:"run,omitempty"`
	Machine string `json:"machine"`
	Window  string `json:"window"`
	Pinned  bool   `json:"pinned"`
	// Session holds the pane on that machine, As is that machine's name for
	// this one, and News is the --news of the start. list-agents leaves them
	// out.
	Session string `json:"session,omitempty"`
	As      string `json:"as,omitempty"`
	News    string `json:"news,omitempty"`
	// Stated says that the daemon of that machine found the pane itself. Without
	// it the caller named the pane, and mail from there is not marked. Pair is a
	// digest of the pairing of the machine, so a machine paired later under the
	// same name is not the lead. Key is a digest of the key that a link with no
	// pin stated. list-agents leaves these out too.
	Stated bool   `json:"stated,omitempty"`
	Pair   string `json:"pair,omitempty"`
	Key    string `json:"key,omitempty"`
}

// Agent is one row of list-agents.
type Agent struct {
	Parent    *AgentParent `json:"parent,omitempty"`
	StartedBy *PaneRef     `json:"started_by,omitempty"`
	LinkLead  *LinkLead    `json:"link_lead,omitempty"`
	Window    string       `json:"window_id"`
	Session   string       `json:"session"`
	Name      string       `json:"name"`
	Harness   string       `json:"harness_id"`
	// AgentSessionID is the conversation of the agent, or empty when the
	// harness does not tell it.
	AgentSessionID string `json:"agent_session_id"`
	State          string `json:"state"`
	StateAt        int64  `json:"agent_state_at"` // unix nanoseconds
	Message        string `json:"message"`
	Reason         string `json:"reason"`
	LastHeard      int64  `json:"last_heard_at"` // unix nanoseconds
	// QuietSince is when a working agent said something last, when it has been
	// quiet for so long that the daemon does not know its state. It is 0 for
	// every other agent. appui sets it.
	QuietSince     int64          `json:"quiet_since,omitempty"`
	Cwd            string         `json:"cwd"`
	Source         string         `json:"source"`
	Confidence     string         `json:"confidence"`
	NeedsYou       bool           `json:"needs_you"`
	FinishedUnread bool           `json:"finished_unread"`
	Settled        bool           `json:"settled"`
	Unread         int            `json:"unread"`
	Queued         int            `json:"queued"`
	Subagents      int            `json:"subagents"`
	Workspace      int            `json:"workspace"`
	Group          string         `json:"group"`
	Host           string         `json:"host"`
	Meta           map[string]any `json:"meta"`
	SubagentList   []SubagentInfo `json:"subagent_list"`
	// Program is the pane's OSC 7501 records, as list-agents sends them.
	Program []map[string]any `json:"program_status"`
	// Context says how full the context of the agent is, nil when the harness
	// does not say it.
	Context *AgentContext `json:"context"`
}

// AgentContext is how much of its context an agent used.
type AgentContext struct {
	Tokens  int64 `json:"tokens"`
	Window  int64 `json:"window"`
	Percent *int  `json:"percent"`
}

// SubagentInfo is one subagent of an agent's pane, as list-agents reports it
// in subagent_list. It mirrors session.SubagentInfo.
type SubagentInfo struct {
	ID          string `json:"id"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"`
	StartedAt   int64  `json:"started_at"`
	EndedAt     int64  `json:"ended_at,omitempty"`
	Now         string `json:"now,omitempty"`
	Last        string `json:"last,omitempty"`
	Tools       int    `json:"tools,omitempty"`
	Result      string `json:"result,omitempty"`
}

// Key names the agent across the daemon and its hosts.
func (a Agent) Key() string { return a.Host + "\x00" + a.Session + "\x00" + a.Window }

// Agent states, as list-agents says them.
const (
	AgentWorking    = "working"
	AgentNeedsInput = "needs_input"
	AgentErrored    = "errored"
	AgentIdle       = "idle"
	AgentUnknown    = "unknown"
)

// HostReport is a linked machine as list-hosts reports it. Every field but
// Host and Status may be empty: a link that never came up knows no version
// and no load.
type HostReport struct {
	Host            string  `json:"host"`
	Addr            string  `json:"addr"`
	Status          string  `json:"status"`
	Reason          string  `json:"reason"`
	Detail          string  `json:"detail"`
	ApprovalURL     string  `json:"approval_url"`
	ApprovalRefused bool    `json:"approval_refused"`
	DaemonVersion   string  `json:"daemon_version"`
	Protocol        int     `json:"protocol"`
	Instance        string  `json:"instance"`
	Command         string  `json:"command"`
	Sessions        int     `json:"sessions"`
	LastOK          int64   `json:"last_ok"`
	LastTry         int64   `json:"last_try"`
	Drops           int     `json:"drops"`
	DropReason      string  `json:"drop_reason"`
	Cores           int     `json:"cores"`
	Load1           float64 `json:"load1"`
	MemPct          float64 `json:"mem_pct"`
	AgentsWorking   int     `json:"agents_working"`
	LoadOK          *bool   `json:"load_ok"`
	LoadAt          int64   `json:"load_at"`
	RTTMillis       int64   `json:"rtt_ms"`
	Queued          int     `json:"queued"`
	Events          string  `json:"events"`
	Muted           bool    `json:"muted"`
}

// Link states, as list-hosts says them.
const (
	HostUp           = "up"
	HostConnecting   = "connecting"
	HostReconnecting = "reconnecting"
	HostUnreachable  = "unreachable"
	HostNoDaemon     = "no_daemon"
	HostNoTuios      = "no_tuios"
	HostIncompatible = "incompatible"
	HostSignIn       = "tailscale_check"
)

// LoadKnown reports whether the report carries the far machine's load.
func (r HostReport) LoadKnown() bool {
	return r.Cores > 0 && (r.LoadOK == nil || *r.LoadOK)
}

// Message is one agent message as read-agent-messages gives it.
type Message struct {
	OriginLink string `json:"origin_link,omitempty"`
	OriginPane string `json:"origin_pane,omitempty"`
	ReadAt     int64  `json:"read_at,omitempty"`
	ID         int64  `json:"id"`
	From       string `json:"from"`
	FromName   string `json:"from_label"`
	To         string `json:"to"`
	ToName     string `json:"to_label"`
	Subject    string `json:"subject"`
	Text       string `json:"text"`
	Thread     int64  `json:"thread_id"`
	SentAt     int64  `json:"sent_at"`
	Unread     bool   `json:"was_unread"`
	Session    string `json:"session"`
	Held       bool   `json:"held"`
}

// Agents lists the agent panes of every session.
func (r *Remote) Agents() ([]Agent, error) {
	var out struct {
		Agents []Agent `json:"agents"`
	}
	err := r.Call("list-agents", map[string]any{"all": true, "all_sessions": true}, &out)
	return out.Agents, err
}

// Hosts lists the machines the daemon links, in its order, and this
// machine's own load.
func (r *Remote) Hosts() ([]HostReport, HostReport, error) {
	var res struct {
		Hosts []HostReport `json:"hosts"`
		Load  *HostReport  `json:"load"`
	}
	if err := r.Call("list-hosts", nil, &res); err != nil {
		return nil, HostReport{}, err
	}
	var local HostReport
	if res.Load != nil {
		local = *res.Load
	}
	return res.Hosts, local, nil
}

// Messages reads up to limit messages of a session without marking them
// read. A thread of zero reads every thread.
func (r *Remote) Messages(session string, thread uint64, limit int) ([]Message, error) {
	p := map[string]any{"session": session, "peek": true, "limit": limit}
	if thread != 0 {
		p["thread"] = thread
	}
	var out struct {
		Messages []Message `json:"messages"`
	}
	if err := r.Call("read-agent-messages", p, &out); err != nil {
		return nil, err
	}
	for i := range out.Messages {
		if out.Messages[i].Session == "" {
			out.Messages[i].Session = session
		}
	}
	return out.Messages, nil
}

// Prompt is what peek-prompt reads of the prompt a pane is blocked on.
type Prompt struct {
	Window     string   `json:"window"`
	Name       string   `json:"name"`
	Harness    string   `json:"harness"`
	State      string   `json:"state"`
	Found      bool     `json:"found"`
	Answerable bool     `json:"answerable"`
	Kind       string   `json:"kind"`
	Message    string   `json:"message"`
	PromptID   string   `json:"prompt_id"`
	Lines      []string `json:"lines"`
	Actions    []string `json:"actions"`
	// Detail is the request itself without the menu, for a harness whose
	// prompts tuios reads in parts.
	Detail  []string       `json:"detail"`
	Options []PromptOption `json:"options"`
	Blocked bool           `json:"blocked"`
}

// PromptOption is a numbered option of a prompt.
type PromptOption struct {
	N     int    `json:"n"`
	Label string `json:"label"`
}

// Offers reports whether the prompt takes the action now.
func (p Prompt) Offers(action string) bool { return slices.Contains(p.Actions, action) }

// Peek reads the prompt a pane is blocked on, without answering it.
func (r *Remote) Peek(session, window string) (Prompt, error) {
	var p Prompt
	err := r.Call("peek-prompt", map[string]any{"session": session, "window": window}, &p)
	return p, err
}

// Approval decisions reply-approval takes.
const (
	DecideOnce   = "once"
	DecideAlways = "always"
	DecideDeny   = "deny"
)

// Approval is a held approval, plan or edit whole, as get-approval gives it.
type Approval struct {
	RequestID   string       `json:"request_id"`
	Kind        string       `json:"kind"`
	Summary     string       `json:"summary"`
	Tool        string       `json:"tool"`
	Target      string       `json:"target"`
	Options     []string     `json:"options"`
	AlwaysScope []string     `json:"always_scope"`
	Plan        string       `json:"plan"`
	PlanSHA     string       `json:"plan_sha"`
	Edit        *HeldEdit    `json:"edit"`
	EditSHA     string       `json:"edit_sha"`
	Risk        []RiskReason `json:"risk"`
	DenyMessage bool         `json:"deny_message"`
}

// RiskReason is a risk rule a call matched, and why.
type RiskReason struct {
	Rule string `json:"rule"`
	Why  string `json:"why"`
}

// HeldEdit is the body of a held Edit, MultiEdit or Write.
type HeldEdit struct {
	Tool  string     `json:"tool"`
	Path  string     `json:"path"`
	Hunks []EditHunk `json:"hunks"`
}

// EditHunk is one replacement of a held edit.
type EditHunk struct {
	Old        string `json:"old"`
	New        string `json:"new"`
	ReplaceAll bool   `json:"replace_all"`
}

// Approval reads what a held approval asks for, whole.
func (r *Remote) Approval(requestID string) (Approval, error) {
	var a Approval
	err := r.Call("get-approval", map[string]any{"request_id": requestID}, &a)
	return a, err
}

// ErrAnswerChanged says that a hold is on another request than the one the
// person read. Nothing was answered.
var ErrAnswerChanged = errors.New("the request changed before the answer")

// AnsweredError says that another answer reached a hold first. That answer
// stands.
type AnsweredError struct{ Answer string }

func (e *AnsweredError) Error() string { return "it was already answered: " + e.Answer }

// ApprovalReply answers a held approval.
type ApprovalReply struct {
	// Decision is one of the Decide constants.
	Decision string
	// Message is a reason for a deny.
	Message string
	// PlanSHA and EditSHA are the digests of the plan or the edit the
	// person read, as Approval gave them. An allow of either needs its own.
	PlanSHA, EditSHA string
	// Instance, when set, is the only run of the daemon the answer may go to.
	// Another run gives ErrOtherDaemon, and nothing is sent.
	Instance string
}

// ReplyApproval answers a held approval as the person. An allow names the
// item's risk rules, which the person saw. A deny may carry a message for
// the agent.
func (r *Remote) ReplyApproval(it AttentionItem, decision, message string) error {
	return r.Decide(it, ApprovalReply{Decision: decision, Message: message})
}

// Decide answers a held approval as the person. It gives ErrAnswerChanged when
// the hold is on another request now, and an AnsweredError when another answer
// stands. The same answer again is no error: the daemon applies the first.
func (r *Remote) Decide(it AttentionItem, a ApprovalReply) error {
	p := map[string]any{"request_id": it.RequestID, "decision": a.Decision, "summary": it.Summary}
	if a.Decision != DecideDeny && len(it.Risk) > 0 {
		p["risk_ack"] = it.Risk
	}
	if a.Message != "" {
		p["message"] = a.Message
	}
	if a.PlanSHA != "" {
		p["plan_sha"] = a.PlanSHA
	}
	if a.EditSHA != "" {
		p["edit_sha"] = a.EditSHA
	}
	var out struct {
		Applied  *bool  `json:"applied"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := r.CallHumanAs(a.Instance, "reply-approval", p, &out); err != nil {
		return err
	}
	if out.Applied != nil && !*out.Applied && out.Decision == a.Decision && a.Message != "" {
		return ErrMessageLate
	}
	return answerStands(out.Applied, out.Decision, out.Reason, a.Decision)
}

// AnswerAsk answers a question an agent put to the person with one of the
// item's Options.
func (r *Remote) AnswerAsk(it AttentionItem, answer string) error {
	var out struct {
		Applied *bool  `json:"applied"`
		Answer  string `json:"answer"`
		Reason  string `json:"reason"`
	}
	err := r.CallHuman("answer-ask", map[string]any{"request_id": it.RequestID, "answer": answer, "question": it.Summary}, &out)
	if err != nil {
		return err
	}
	return answerStands(out.Applied, out.Answer, out.Reason, answer)
}

// ErrMessageLate says that another device gave the same answer first, so the
// words that came with this one go nowhere.
var ErrMessageLate = errors.New("Someone already answered. The daemon did not send your message.") //nolint:staticcheck // ST1005: the screen shows these sentences as they are

func answerStands(applied *bool, stands, reason, want string) error {
	switch {
	case applied == nil || *applied || stands == want:
		return nil
	case reason == "changed" || stands == "":
		return ErrAnswerChanged
	}
	return &AnsweredError{Answer: stands}
}
