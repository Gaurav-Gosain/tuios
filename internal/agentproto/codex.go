package agentproto

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/acp"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Codex is a Codex app-server.
type Codex struct {
	// Resume is the id of the thread to open again. Empty starts a new one.
	Resume  string
	conn    *acp.Conn
	output  codexOutput
	emit    func(Event)
	version string

	mu            sync.Mutex
	thread        string
	turn          string
	items         map[string]Tool
	completed     map[string]bool
	result        chan TurnResult
	early         []codexNotification
	cancelPending bool
}

type codexOutput struct {
	dst    io.Writer
	queued atomic.Pointer[queuedStart]
}

type queuedStart struct {
	ctx context.Context
}

func (w *codexOutput) Write(data []byte) (int, error) {
	if call := w.queued.Load(); call != nil {
		if err := call.ctx.Err(); err != nil {
			var header struct {
				Method string `json:"method"`
			}
			if jsonx.Unmarshal(data, &header) != nil || header.Method == "turn/start" {
				return 0, err
			}
		}
	}
	return w.dst.Write(data)
}

// NewCodex speaks the app-server protocol to a Codex whose stdout is r and
// whose stdin is w. emit is called as for NewACP.
func NewCodex(r io.Reader, w io.Writer, version string, emit func(Event)) *Codex {
	c := &Codex{
		emit:    emit,
		version: version,
		items:   make(map[string]Tool),
	}
	c.output.dst = w
	c.conn = acp.NewConn(r, &c.output, acp.ConnOptions{OmitVersion: true, OnNotify: c.onNotify, OnRequest: c.onRequest})
	return c
}

// Done is closed when the connection ends.
func (c *Codex) Done() <-chan struct{} { return c.conn.Done() }

// ReadCodexRateLimits asks a short-lived app-server for limits, then checks
// the local account without requesting a token refresh. Older servers can
// answer only the first request. The caller bounds the child lifetime.
func ReadCodexRateLimits(r io.ReadCloser, w io.Writer, limits, account any) error {
	const maxReply = 1 << 20
	lines := bufio.NewScanner(io.LimitReader(r, maxReply))
	lines.Buffer(nil, maxReply)
	call := func(id int, method string, params, out any) error {
		request := map[string]any{"method": method}
		if id != 0 {
			request["id"] = id
		}
		if params != nil {
			request["params"] = params
		}
		b, err := jsonx.Marshal(request)
		if err != nil {
			return err
		}
		if _, err = w.Write(append(b, '\n')); err != nil || id == 0 {
			return err
		}
		for lines.Scan() {
			var reply struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if jsonx.Unmarshal(lines.Bytes(), &reply) != nil || reply.ID != id {
				continue
			}
			if len(reply.Result) == 0 {
				return acp.ErrClosed
			}
			if out == nil {
				return nil
			}
			return jsonx.Unmarshal(reply.Result, out)
		}
		return acp.ErrClosed
	}
	if err := call(1, "initialize", codexClientInfo("0"), nil); err != nil {
		return err
	}
	if err := call(0, "initialized", nil, nil); err != nil {
		return err
	}
	err := call(2, "account/rateLimits/read", map[string]bool{"excludeResetCreditDetails": true}, limits)
	timer := time.AfterFunc(250*time.Millisecond, func() { _ = r.Close() })
	defer timer.Stop()
	_ = call(3, "account/read", map[string]bool{"refreshToken": false}, account)
	return err
}

func codexClientInfo(version string) map[string]any {
	return map[string]any{
		"clientInfo":   map[string]any{"name": "tuios", "title": "tuios", "version": version},
		"capabilities": map[string]any{"experimentalApi": false, "requestAttestation": false},
	}
}

func initializeCodex(ctx context.Context, conn *acp.Conn, version string) (Info, error) {
	var init struct {
		UserAgent string `json:"userAgent"`
	}
	err := conn.Call(ctx, "initialize", codexClientInfo(version), &init)
	if err != nil {
		return Info{}, errfmt.Errorf("initialize: %w", err)
	}
	if err := conn.Notify("initialized", nil); err != nil {
		return Info{}, errfmt.Errorf("initialized: %w", err)
	}
	return Info{Agent: init.UserAgent}, nil
}

// Start sends initialize, initialized and thread/start, or thread/resume when
// Resume is set.
func (c *Codex) Start(ctx context.Context, cwd string) (Info, error) {
	info, err := initializeCodex(ctx, c.conn, c.version)
	if err != nil {
		return Info{}, err
	}
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		Model string `json:"model"`
	}
	params := map[string]any{}
	if cwd != "" {
		params["cwd"] = cwd
	}
	method := "thread/start"
	if c.Resume != "" {
		method = "thread/resume"
		params["threadId"] = c.Resume
	}
	if err := c.conn.Call(ctx, method, params, &started); err != nil {
		return info, errfmt.Errorf("%s: %w", method, err)
	}
	if started.Thread.ID == "" {
		return info, errfmt.Errorf("%s: codex returned no thread id", method)
	}
	if c.Resume != "" && started.Thread.ID != c.Resume {
		return info, errfmt.Errorf("%s: codex opened the thread %s, not %s", method, started.Thread.ID, c.Resume)
	}
	c.mu.Lock()
	c.thread = started.Thread.ID
	c.mu.Unlock()
	info.Session, info.Keeps, info.Model = started.Thread.ID, true, started.Model
	return info, nil
}

// Prompt sends turn/start and waits for turn/completed.
func (c *Codex) Prompt(ctx context.Context, text string) (TurnResult, error) {
	c.preparePrompt()
	return c.prompt(ctx, text, nil)
}

func (c *Codex) preparePrompt() {
	c.mu.Lock()
	c.early = []codexNotification{}
	c.mu.Unlock()
}

func (c *Codex) prompt(ctx context.Context, text string, accepted func()) (TurnResult, error) {
	c.mu.Lock()
	thread := c.thread
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.turn, c.result, c.early = "", nil, nil
		c.cancelPending = false
		c.mu.Unlock()
	}()
	var res struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if accepted != nil {
		c.output.queued.Store(&queuedStart{ctx: ctx})
	}
	err := c.conn.Call(ctx, "turn/start", map[string]any{
		"threadId": thread,
		"input":    []any{map[string]any{"type": "text", "text": text, "text_elements": []any{}}},
	}, &res)
	if accepted != nil {
		c.output.queued.Store(nil)
	}
	if err != nil {
		return TurnResult{Stop: StopFailed, Detail: err.Error()}, err
	}
	if res.Turn.ID == "" {
		err := errfmt.Errorf("turn/start: codex returned no turn id")
		return TurnResult{Stop: StopFailed, Detail: err.Error()}, err
	}
	if accepted != nil {
		accepted()
	}
	ch := make(chan TurnResult, 1)
	c.mu.Lock()
	c.turn, c.result = res.Turn.ID, ch
	c.completed = make(map[string]bool)
	for len(c.early) > 0 {
		early := c.early
		c.early = []codexNotification{}
		c.mu.Unlock()
		for _, n := range early {
			c.handleNotify(n.method, n.params)
		}
		c.mu.Lock()
	}
	c.early = nil
	cancel := c.cancelPending
	c.mu.Unlock()
	if cancel {
		c.Cancel()
	}
	select {
	case r := <-ch:
		return r, nil
	case <-c.conn.Done():
		return TurnResult{Stop: StopFailed, Detail: "codex exited during the turn"}, acp.ErrClosed
	case <-ctx.Done():
		return TurnResult{Stop: StopFailed, Detail: ctx.Err().Error()}, ctx.Err()
	}
}

// Steer adds text only to the current turn.
func (c *Codex) Steer(ctx context.Context, text string) error {
	c.mu.Lock()
	thread, turn := c.thread, c.turn
	c.mu.Unlock()
	if turn == "" {
		return errfmt.Errorf("the agent has no active turn")
	}
	return c.conn.Call(ctx, "turn/steer", map[string]any{
		"threadId":       thread,
		"expectedTurnId": turn,
		"input":          []any{map[string]any{"type": "text", "text": text, "text_elements": []any{}}},
	}, nil)
}

// Cancel sends turn/interrupt for the running turn.
func (c *Codex) Cancel() {
	c.mu.Lock()
	thread, turn := c.thread, c.turn
	if turn == "" && c.early != nil {
		c.cancelPending = true
	}
	c.mu.Unlock()
	if turn == "" {
		return
	}
	go func() {
		_ = c.conn.Call(context.Background(), "turn/interrupt", map[string]string{"threadId": thread, "turnId": turn}, nil)
	}()
}

type codexItem struct {
	Type             string `json:"type"`
	ID               string `json:"id"`
	Text             string `json:"text"`
	Phase            string `json:"phase"`
	Command          string `json:"command"`
	Cwd              string `json:"cwd"`
	Status           string `json:"status"`
	ExitCode         *int   `json:"exitCode"`
	AggregatedOutput string `json:"aggregatedOutput"`
	Server           string `json:"server"`
	Tool             string `json:"tool"`
	Changes          []struct {
		Path string `json:"path"`
		Diff string `json:"diff"`
	} `json:"changes"`
}

type codexNotification struct {
	method string
	params json.RawMessage
}

func (c *Codex) onNotify(method string, params json.RawMessage) {
	c.mu.Lock()
	if c.early != nil {
		c.early = append(c.early, codexNotification{method, params})
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.handleNotify(method, params)
}

func (c *Codex) acceptItem(turn, id string, completed bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if turn == "" || turn != c.turn || c.completed[id] {
		return false
	}
	if completed {
		c.completed[id] = true
	}
	return true
}

func (c *Codex) handleNotify(method string, params json.RawMessage) {
	switch method {
	case "item/agentMessage/delta", "item/reasoning/summaryTextDelta":
		var p struct {
			TurnID string `json:"turnId"`
			ItemID string `json:"itemId"`
			Delta  string `json:"delta"`
		}
		if jsonx.Unmarshal(params, &p) != nil || p.Delta == "" || !c.acceptItem(p.TurnID, p.ItemID, false) {
			return
		}
		c.emit(Text{Text: p.Delta, MessageID: p.ItemID, Progress: true, Thought: method != "item/agentMessage/delta"})
	case "item/started", "item/completed":
		var p struct {
			TurnID string    `json:"turnId"`
			Item   codexItem `json:"item"`
		}
		completed := method == "item/completed"
		if jsonx.Unmarshal(params, &p) != nil || !c.acceptItem(p.TurnID, p.Item.ID, completed) {
			return
		}
		c.onItem(p.Item, completed)
	case "turn/completed":
		var p struct {
			Turn struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
		}
		if jsonx.Unmarshal(params, &p) != nil {
			return
		}
		r := TurnResult{Stop: StopFinished}
		switch p.Turn.Status {
		case "interrupted":
			r.Stop = StopCancelled
		case "failed":
			r.Stop = StopFailed
			if p.Turn.Error != nil {
				r.Detail = p.Turn.Error.Message
			}
		}
		c.mu.Lock()
		if c.turn != "" && p.Turn.ID == c.turn {
			c.turn = ""
			c.result <- r
		}
		c.mu.Unlock()
	case "thread/tokenUsage/updated":
		var p struct {
			TokenUsage struct {
				Last struct {
					TotalTokens *int64 `json:"totalTokens"`
				} `json:"last"`
				ModelContextWindow *int64 `json:"modelContextWindow"`
			} `json:"tokenUsage"`
		}
		if jsonx.Unmarshal(params, &p) != nil {
			return
		}
		u := p.TokenUsage
		if u.Last.TotalTokens == nil || u.ModelContextWindow == nil || *u.ModelContextWindow <= 0 {
			return
		}
		c.emit(Usage{ContextUsed: *u.Last.TotalTokens, ContextSize: *u.ModelContextWindow})
	case "turn/plan/updated":
		var p struct {
			Plan []struct {
				Step   string `json:"step"`
				Status string `json:"status"`
			} `json:"plan"`
		}
		if jsonx.Unmarshal(params, &p) != nil {
			return
		}
		plan := Plan{Entries: []PlanEntry{}}
		for _, e := range p.Plan {
			status := e.Status
			if status == "inProgress" {
				status = "in_progress"
			}
			plan.Entries = append(plan.Entries, PlanEntry{Content: e.Step, Status: status})
		}
		c.emit(plan)
	case "model/rerouted":
		var p struct {
			ToModel string `json:"toModel"`
		}
		if jsonx.Unmarshal(params, &p) == nil && p.ToModel != "" {
			c.emit(Usage{Model: p.ToModel})
		}
	case "error":
		var p struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			WillRetry bool `json:"willRetry"`
		}
		if jsonx.Unmarshal(params, &p) != nil || p.Error.Message == "" {
			return
		}
		msg := p.Error.Message
		if p.WillRetry {
			msg += " (retrying)"
		}
		c.emit(Notice{Text: msg, Error: !p.WillRetry})
	}
}

func (c *Codex) onItem(it codexItem, completed bool) {
	switch it.Type {
	case "agentMessage":
		if completed {
			c.emit(Text{Text: it.Text, MessageID: it.ID, Replace: true, Progress: it.Phase == "commentary"})
		}
	case "commandExecution":
		t := Tool{ID: it.ID, Kind: "execute", Title: it.Command, Status: codexStatus(it.Status, completed), Input: map[string]string{"command": it.Command}}
		if completed && it.ExitCode != nil {
			t.Text = "exit code " + strconv.Itoa(*it.ExitCode)
		}
		c.storeItem(t)
		c.emit(t)
	case "fileChange":
		t := Tool{ID: it.ID, Kind: "edit", Status: codexStatus(it.Status, completed)}
		paths := make([]string, 0, len(it.Changes))
		for _, ch := range it.Changes {
			t.Diffs = append(t.Diffs, Diff{Path: ch.Path, Unified: ch.Diff})
			paths = append(paths, ch.Path)
		}
		t.Title = "edit " + strings.Join(paths, ", ")
		c.storeItem(t)
		c.emit(t)
	case "mcpToolCall":
		t := Tool{ID: it.ID, Kind: "other", Title: it.Server + "." + it.Tool, Status: codexStatus(it.Status, completed)}
		c.storeItem(t)
		c.emit(t)
	}
}

func (c *Codex) storeItem(t Tool) {
	c.mu.Lock()
	c.items[t.ID] = t
	c.mu.Unlock()
}

func codexStatus(s string, completed bool) string {
	switch s {
	case "completed":
		return ToolDone
	case "failed", "declined":
		return ToolFailed
	case "inProgress":
		return ToolRunning
	}
	if completed {
		return ToolDone
	}
	return ToolRunning
}

func (c *Codex) onRequest(r *acp.Request) {
	switch r.Method {
	case "item/commandExecution/requestApproval":
		var p struct {
			ItemID                 string          `json:"itemId"`
			Kind                   string          `json:"kind"`
			Command                *string         `json:"command"`
			Cwd                    *string         `json:"cwd"`
			Reason                 *string         `json:"reason"`
			NetworkApprovalContext json.RawMessage `json:"networkApprovalContext"`
		}
		if jsonx.Unmarshal(r.Params, &p) != nil {
			r.ReplyError(acp.CodeInvalidParams, "could not read the approval request")
			return
		}
		c.mu.Lock()
		t, ok := c.items[p.ItemID]
		c.mu.Unlock()
		if !ok {
			t = Tool{ID: p.ItemID, Kind: "execute"}
		}
		if p.Command != nil {
			t.Title, t.Input = *p.Command, map[string]string{"command": *p.Command}
		}
		t.Status = ToolPending
		perm := codexPermission(r, t, []codexOption{
			{"allow once", DecisionOnce, "accept"},
			{"allow for this session", "", "acceptForSession"},
			{"deny", DecisionDeny, "decline"},
		})
		if p.Reason != nil {
			perm.Reason = *p.Reason
		}
		if p.Cwd != nil && *p.Cwd != "" {
			perm.Detail = "in " + *p.Cwd
		}
		if (p.Kind != "" && p.Kind != "command") || (len(p.NetworkApprovalContext) > 0 && string(p.NetworkApprovalContext) != "null") || t.Title == "" {
			perm.Tool.OtherInput = true
			if p.Kind == "writeStdin" {
				perm.Detail = strings.TrimSpace("input to a running command " + perm.Detail)
			}
		}
		c.emit(perm)
	case "item/fileChange/requestApproval":
		var p struct {
			ItemID    string  `json:"itemId"`
			Reason    *string `json:"reason"`
			GrantRoot *string `json:"grantRoot"`
		}
		if jsonx.Unmarshal(r.Params, &p) != nil {
			r.ReplyError(acp.CodeInvalidParams, "could not read the approval request")
			return
		}
		c.mu.Lock()
		t, ok := c.items[p.ItemID]
		c.mu.Unlock()
		if !ok {
			t = Tool{ID: p.ItemID, Kind: "edit", Title: "edit files"}
		}
		t.Status = ToolPending
		if len(t.Diffs) == 0 {
			t.OtherInput = true
		}
		grantRoot := ""
		if p.GrantRoot != nil {
			grantRoot = strings.TrimSpace(*p.GrantRoot)
		}
		if grantRoot != "" {
			t.OtherInput = true
		}
		perm := codexPermission(r, t, []codexOption{
			{"allow once", DecisionOnce, "accept"},
			{"allow for this session", "", "acceptForSession"},
			{"deny", DecisionDeny, "decline"},
		})
		if p.Reason != nil {
			perm.Reason = *p.Reason
		}
		if grantRoot != "" {
			perm.Detail = "asks to allow writes under " + grantRoot + " for the session"
		}
		c.emit(perm)
	default:
		r.ReplyError(acp.CodeMethodNotFound, "tuios does not offer "+r.Method)
	}
}

type codexOption struct {
	label, decision, wire string
}

func codexPermission(r *acp.Request, t Tool, opts []codexOption) *Permission {
	options := make([]Option, len(opts))
	for i, o := range opts {
		options[i] = Option{Label: o.label, Decision: o.decision}
	}
	return NewPermission(t, options, func(i int) {
		r.Reply(map[string]string{"decision": opts[i].wire})
	}, func() {
		r.Reply(map[string]string{"decision": "cancel"})
	})
}
