package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Remote is the phone's view of one computer's daemon: its calls, its
// events, its panes, and the person's answers, each over connections that
// the transport opens.
type Remote struct {
	t Transport

	mu sync.Mutex
	vc *session.VerbClient

	hmu   sync.Mutex
	human *session.VerbClient
	nonce string
}

func newRemote(t Transport) *Remote { return &Remote{t: t} }

func (r *Remote) dial(ctx context.Context, human bool) (*session.VerbClient, error) {
	conn, err := r.t.Open(ctx, human)
	if err != nil {
		return nil, err
	}
	vc, err := session.NewVerbClientConn(conn, appVersion)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return vc, nil
}

// call runs one verb on the shared connection, and dials again once when
// the connection broke.
func (r *Remote) call(verb string, params, out any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for attempt := 0; ; attempt++ {
		if r.vc == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			vc, err := r.dial(ctx, false)
			cancel()
			if err != nil {
				return err
			}
			r.vc = vc
		}
		raw, err := r.vc.Call(verb, params)
		if err != nil {
			if _, ok := errors.AsType[*session.VerbCallError](err); !ok && attempt == 0 {
				_ = r.vc.Close()
				r.vc = nil
				continue
			}
			return err
		}
		if out == nil {
			return nil
		}
		return jsonx.Unmarshal(raw, out)
	}
}

// SessionRow is one row of list-sessions.
type SessionRow struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Dir        string `json:"dir"`
	LastActive int64  `json:"last_active"`
}

// Agent is one row of list-agents.
type Agent struct {
	Window   string `json:"window_id"`
	Session  string `json:"session"`
	Name     string `json:"name"`
	Harness  string `json:"harness_id"`
	State    string `json:"state"`
	Message  string `json:"message"`
	NeedsYou bool   `json:"needs_you"`
	Unread   int    `json:"unread"`
}

func (r *Remote) Sessions() ([]SessionRow, error) {
	var out struct {
		Sessions []SessionRow `json:"sessions"`
	}
	err := r.call("list-sessions", nil, &out)
	return out.Sessions, err
}

func (r *Remote) Windows(sess string) ([]session.WindowRow, error) {
	var out struct {
		Windows []session.WindowRow `json:"windows"`
	}
	err := r.call("list-windows", map[string]any{"session": sess}, &out)
	return out.Windows, err
}

func (r *Remote) Agents() ([]Agent, error) {
	var out struct {
		Agents []Agent `json:"agents"`
	}
	err := r.call("list-agents", map[string]any{"all": true}, &out)
	return out.Agents, err
}

// Prompt is what peek-prompt reads on a blocked pane.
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

func (r *Remote) Peek(sess, window string) (Prompt, error) {
	var p Prompt
	err := r.call("peek-prompt", map[string]any{"session": sess, "window": window}, &p)
	return p, err
}

// Respond answers the prompt a pane is blocked on, as the person: action is
// approve, deny or text (with value). promptID, when set, refuses a prompt
// that changed since the peek.
func (r *Remote) Respond(sess, window, action, value, promptID string) (string, error) {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	for attempt := 0; ; attempt++ {
		if r.human == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			vc, err := r.dial(ctx, true)
			cancel()
			if err != nil {
				return "", err
			}
			raw, err := vc.Call("attach-presence", map[string]any{})
			if err != nil {
				_ = vc.Close()
				return "", err
			}
			var pr struct {
				Nonce string `json:"human_nonce"`
			}
			if err := jsonx.Unmarshal(raw, &pr); err != nil || pr.Nonce == "" {
				_ = vc.Close()
				return "", errors.New("the computer did not take this phone as the person")
			}
			r.human, r.nonce = vc, pr.Nonce
		}
		params := map[string]any{"session": sess, "window": window, "action": action, "human_nonce": r.nonce}
		if value != "" {
			params["value"] = value
		}
		if promptID != "" {
			params["prompt_id"] = promptID
		}
		raw, err := r.human.Call("respond", params)
		if err != nil {
			if _, ok := errors.AsType[*session.VerbCallError](err); !ok && attempt == 0 {
				_ = r.human.Close()
				r.human = nil
				continue
			}
			return "", err
		}
		var res struct {
			State     string `json:"state"`
			SettledBy string `json:"settled_by"`
		}
		_ = jsonx.Unmarshal(raw, &res)
		return res.State, nil
	}
}

// Event is one event of the daemon's stream, as much of it as the phone reads.
type Event struct {
	Type    string          `json:"type"`
	Session string          `json:"session"`
	Window  string          `json:"window"`
	State   string          `json:"state"`
	Raw     json.RawMessage `json:"-"`
}

// Watch follows the daemon's agent events until ctx ends, dialing again
// after a lost connection. It calls fn on its own goroutine.
func (r *Remote) Watch(ctx context.Context, fn func(Event)) {
	wait := time.Second
	for ctx.Err() == nil {
		err := r.watchOnce(ctx, fn)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			fn(Event{Type: "watch-error", State: err.Error()})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 15*time.Second)
	}
}

func (r *Remote) watchOnce(ctx context.Context, fn func(Event)) error {
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	vc, err := r.dial(dctx, false)
	cancel()
	if err != nil {
		return err
	}
	defer vc.Close()
	go func() {
		<-ctx.Done()
		_ = vc.Close()
	}()
	if _, err := vc.Call("subscribe", map[string]any{"types": []string{session.EventAgentState}}); err != nil {
		return err
	}
	fn(Event{Type: "watching"})
	for {
		line, err := vc.ReadEventLine(0)
		if err != nil {
			return err
		}
		var ev Event
		if jsonx.Unmarshal(line, &ev) != nil {
			continue
		}
		ev.Raw = append(json.RawMessage(nil), line...)
		fn(ev)
	}
}

// OpenPane opens a stream of one pane: its screen as it is, then its output.
func (r *Remote) OpenPane(sess, window string) (*session.PaneStream, session.PaneStreamReply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	vc, err := r.dial(ctx, true)
	if err != nil {
		return nil, session.PaneStreamReply{}, err
	}
	ps, reply, err := vc.OpenPaneStream(map[string]any{"session": sess, "window": window})
	if err != nil {
		_ = vc.Close()
	}
	return ps, reply, err
}

func (r *Remote) Close() {
	r.mu.Lock()
	if r.vc != nil {
		_ = r.vc.Close()
		r.vc = nil
	}
	r.mu.Unlock()
	r.hmu.Lock()
	if r.human != nil {
		_ = r.human.Close()
		r.human = nil
	}
	r.hmu.Unlock()
	_ = r.t.Close()
}
