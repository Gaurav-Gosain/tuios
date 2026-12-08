package daemonclient

// Agent is one row of list-agents.
type Agent struct {
	Window         string         `json:"window_id"`
	Session        string         `json:"session"`
	Name           string         `json:"name"`
	Harness        string         `json:"harness_id"`
	State          string         `json:"state"`
	StateAt        int64          `json:"agent_state_at"` // unix nanoseconds
	Message        string         `json:"message"`
	Reason         string         `json:"reason"`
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
	ID       int64  `json:"id"`
	From     string `json:"from"`
	FromName string `json:"from_label"`
	To       string `json:"to"`
	ToName   string `json:"to_label"`
	Subject  string `json:"subject"`
	Text     string `json:"text"`
	Thread   int64  `json:"thread_id"`
	SentAt   int64  `json:"sent_at"`
	Unread   bool   `json:"was_unread"`
	Session  string `json:"session"`
	Held     bool   `json:"held"`
}

// Agents lists the agent panes of every session.
func (r *Remote) Agents() ([]Agent, error) {
	var out struct {
		Agents []Agent `json:"agents"`
	}
	err := r.Call("list-agents", map[string]any{"all": true}, &out)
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
}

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

// ReplyApproval answers a held approval as the person. An allow names the
// item's risk rules, which the person saw. A deny may carry a message for
// the agent.
func (r *Remote) ReplyApproval(it AttentionItem, decision, message string) error {
	p := map[string]any{"request_id": it.RequestID, "decision": decision, "summary": it.Summary}
	if decision != DecideDeny && len(it.Risk) > 0 {
		p["risk_ack"] = it.Risk
	}
	if message != "" {
		p["message"] = message
	}
	return r.CallHuman("reply-approval", p, nil)
}
