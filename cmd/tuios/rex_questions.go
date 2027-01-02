package main

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type rexAnswer struct{ label, action, value, keys string }
type rexQuestion struct {
	remote                                  bool
	id, name, source, kind, message, detail string
	agent, state, folder, branch            string
	since                                   time.Time
	answers                                 []rexAnswer
	rx                                      *rexclient.Control
	block                                   rexclient.Block
	record                                  rexclient.StatusRecord
	screen                                  string
	pane                                    *session.AttentionItem
	promptID                                string
}

func (q *rexQuestion) clean() *rexQuestion {
	q.name = plainLine(q.name)
	q.agent = plainLine(q.agent)
	q.folder = plainLine(q.folder)
	q.branch = plainLine(q.branch)
	q.message = plainLine(q.message)
	q.source = plainLine(q.source)
	q.detail = plainText(q.detail)
	for i, a := range q.answers {
		q.answers[i].label = plainLine(a.label)
	}
	return q
}

type rexSources struct {
	*rexPlugin
	stop, refreshRex, refreshPanes chan struct{}
}

func (p *rexPlugin) refresh() {
	if len(p.views) == 0 {
		return
	}
	if p.sources == nil {
		s := &rexSources{rexPlugin: p, stop: make(chan struct{}), refreshRex: make(chan struct{}, 1), refreshPanes: make(chan struct{}, 1)}
		p.sources = s
		go s.followRex()
		go s.followPanes()
	}
	for _, ch := range []chan struct{}{p.sources.refreshRex, p.sources.refreshPanes} {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (v *rexBlockView) reconcile() {
	if len(v.items) == 0 {
		return
	}
	for i, q := range v.items {
		if q.id == v.selected {
			v.index = i
			return
		}
	}
	v.selectItem(min(v.index, len(v.items)-1))
}

func (p *rexSources) publish(items []*rexQuestion, native bool, problem string) {
	p.feed <- func() {
		if p.sources != p {
			return
		}
		if native {
			p.rexItems = items
			p.problem = problem
		} else {
			p.panes = items
		}
		p.agents = append(p.agents[:0], p.rexItems...)
		p.agents = append(p.agents, p.panes...)
		p.items = p.items[:0]
		for _, q := range p.agents {
			if q.state == "blocked" {
				p.items = append(p.items, q)
			}
		}
		p.waiting = len(p.items)
		if p.waiting == 0 {
			p.items = append(p.items, p.agents...)
		}
		slices.SortStableFunc(p.items, func(a, b *rexQuestion) int { return a.since.Compare(b.since) })
		for _, v := range p.views {
			if v.doc != nil {
				if v.doc.panel != nil {
					v.doc.panel.changed(v)
				} else if v.doc.Agent != "" {
					v.draw()
				}
				continue
			}
			v.reconcile()
			v.draw()
		}
	}
}

func (p *rexSources) followRex() {
	reg, _ := harness.Load(harness.UserDir())
	for {
		select {
		case <-p.stop:
			return
		case <-p.refreshRex:
		}
		ep, err := rexclient.ParseEndpoint(os.Getenv("REX_SERVER"), "", "", 0)
		if err == nil && ep.Network == "unix" && os.Getenv("REX_SERVER") != "" {
			if c, err := rexclient.DialEventsNamed(ep, "tuios Inbox", 1); err == nil {
				p.listenRex(c, reg)
				_ = c.Close()
			}
		}
		p.publish(nil, true, "Rex disconnected. Press r to reconnect.")
	}
}

func (p *rexSources) listenRex(c *rexclient.Control, reg *harness.Registry) {
	var rows []*rexQuestion
	var target rexclient.Block
	for {
		if target.BlockID == "" {
			sessions, err := c.AttachAllScope("all", 0)
			if err != nil {
				return
			}
			rows = nil
			for _, s := range sessions {
				blocks, _ := c.ListBlocks(s.SessionID, 0)
				for _, b := range blocks {
					if b.Flavor == rexclient.ShellFlavor {
						rows = appendRexQuestions(rows, c, reg, rexclient.Block{SessionID: s.SessionID, BlockID: b.BlockID}, s.Label, b.Label, b.Host)
					}
				}
			}
		} else {
			kept := rows[:0]
			for _, q := range rows {
				if q.block != target {
					kept = append(kept, q)
				}
			}
			rows = kept
			rows = appendRexQuestions(rows, c, reg, target, "", "", "")
		}
		p.publish(append([]*rexQuestion(nil), rows...), true, "")
		target = rexclient.Block{}
	wait:
		for {
			select {
			case <-p.stop:
				return
			case <-c.Done():
				return
			case <-p.refreshRex:
				break wait
			case ev := <-c.Events():
				if c.Lost() {
					break wait
				}
				switch ev.Type {
				case "session_created", "session_destroyed", "block_closed", "block_created", "session_label_changed", "block_label_changed":
					break wait
				case "block_event":
					var b struct {
						Name string
						ID   string `json:"block_id"`
					}
					if jsonx.Unmarshal(ev.Payload, &b) == nil && (b.Name == "program_status_changed" || b.Name == "program_status_removed") {
						target = rexclient.Block{SessionID: ev.SessionID, BlockID: b.ID}
						break wait
					}
				}
			}
		}
	}
}

func appendRexQuestions(rows []*rexQuestion, c *rexclient.Control, reg *harness.Registry, b rexclient.Block, label, name, host string) []*rexQuestion {
	records, _ := c.ProgramStatus(b, 0)
	count := 0
	for _, r := range records {
		if r.State == "blocked" {
			count++
		}
	}
	if len(records) == 0 {
		return rows
	}
	if label == "" {
		if view, err := c.SessionView(b.SessionID, 0); err == nil {
			label = view.Label
		}
		blocks, _ := c.ListBlocks(b.SessionID, 0)
		for _, block := range blocks {
			if block.BlockID == b.BlockID {
				name, host = block.Label, block.Host
			}
		}
	}
	for _, r := range records {
		if r.State == "" || r.State == "clear" {
			continue
		}
		agent := cmp.Or(r.Effective, r.App, r.Owner.Name, "Agent")
		if name == "shell" {
			name = ""
		}
		source := cmp.Or(label, "Rex")
		if name != "" && name != r.Title && name != agent {
			source += " / " + name
		}
		q := &rexQuestion{remote: host != "", id: b.BlockID + "/" + r.ID, name: cmp.Or(r.Title, name, agent), agent: agent, kind: r.Kind, source: source, message: cmp.Or(r.Msg, r.State), rx: c, block: b, record: r, state: r.State, since: r.UpdatedAt}
		if r.State == "blocked" {
			fg, screen, ok := q.readScreen()
			q.folder = fg.Cwd
			if host == "" && filepath.IsAbs(fg.Cwd) {
				q.branch = gitstate.Branch(fg.Cwd)
			}
			if ok {
				q.screen = screen
				q.detail = screen
			}
			if count == 1 && r.Owner.Name != "tuios" && (r.Kind == "permission" || r.Kind == "question") {
				if ok {
					id, _ := reg.Identify(fg.Name, []string{cmp.Or(fg.Script, fg.Argv0)}, fg.Path)
					if prompt, found := reg.PanePrompt(id, strings.Split(screen, "\n")); found && prompt.Kind != "auth" {
						if len(prompt.Detail) > 0 {
							q.detail = strings.Join(prompt.Detail, "\n")
						}
						q.options(prompt.Actions(), prompt.Options, &prompt)
					} else if !found && r.Kind == "question" {
						q.options([]string{"text"}, nil, nil)
					}
				}
			}
		}
		rows = append(rows, q.clean())
	}
	return rows
}

type rexProcess struct {
	PID                            int
	Name, Script, Argv0, Path, Cwd string
}

func (q *rexQuestion) readScreen() (rexProcess, string, bool) {
	var f struct{ Foreground rexProcess }
	var s struct{ Content string }
	raw, err := q.rx.BlockCall(q.block, "com.superlogical.terminal.format", map[string]any{"area": map[string]any{"from": map[string]any{"tag": "active", "x": 0, "y": 0}}, "trim": true})
	if err != nil || jsonx.Unmarshal(raw, &s) != nil {
		return rexProcess{}, "", false
	}
	raw, err = q.rx.BlockCall(q.block, "com.superlogical.terminal.process", map[string]any{})
	owner := q.record.Owner
	ok := err == nil && jsonx.Unmarshal(raw, &f) == nil && owner.PID > 0 && owner.PID == f.Foreground.PID && owner.Name == f.Foreground.Name
	return f.Foreground, s.Content, ok
}

func (q *rexQuestion) options(actions []string, opts []harness.Option, prompt *harness.Prompt) {
	add := func(label, action, value string) {
		a := rexAnswer{label: label, action: action, value: value}
		if prompt != nil {
			if action == "text" {
				value = "x"
			}
			r, err := prompt.Resolve(action, value)
			if err != nil || !prompt.Ready(r) || len(r.BeforeText) != 0 {
				return
			}
			a.keys = string(r.Keys)
		}
		q.answers = append(q.answers, a)
	}
	choose := slices.Contains(actions, "choose") && len(opts) > 0
	for _, act := range actions {
		switch act {
		case "choose":
			for _, opt := range opts {
				add(opt.Label, act, strconv.Itoa(opt.N))
			}
		case "text":
			add("Type a reply", act, "")
		case "approve", "approve_always", "deny", "skip":
			if !choose {
				add(map[string]string{"approve": "Allow once", "approve_always": "Always allow", "deny": "Deny", "skip": "Skip"}[act], act, "")
			}
		}
	}
}

func (p *rexSources) followPanes() {
	for {
		select {
		case <-p.stop:
			return
		case <-p.refreshPanes:
		}
		sub, err := session.DialVerbClientAs(version)
		if err != nil {
			p.publish(nil, false, "")
			continue
		}
		_, err = sub.Call("subscribe", map[string]any{"types": []string{"attention", session.EventAgentState}})
		done := make(chan struct{})
		if err == nil {
			go func() {
				defer close(done)
				for {
					if _, err := sub.ReadEventLine(0); err != nil {
						break
					}
					select {
					case p.refreshPanes <- struct{}{}:
					default:
					}
				}
				_ = sub.Close()
			}()
		} else {
			_ = sub.Close()
		}
	reading:
		for {
			p.publish(rexPanes(), false, "")
			if err != nil {
				break
			}
			select {
			case <-p.refreshPanes:
			case <-p.stop:
				_ = sub.Close()
				return
			case <-done:
				p.publish(nil, false, "")
				break reading
			}
		}
	}
}

func rexPaneClient(host string) (*session.VerbClient, error) {
	if host == "" {
		return session.DialVerbClientAs(version)
	}
	c, _, err := session.DialVerbClientThroughHost(host, version)
	return c, err
}

func rexPanes() []*rexQuestion {
	c, err := session.DialVerbClientAs(version)
	if err != nil {
		return nil
	}
	defer c.Close()
	raw, err := c.Call("list-attention", map[string]any{"kinds": []string{"approval", "ask", "question", "plan"}})
	var list struct{ Items []session.AttentionItem }
	if err != nil || jsonx.Unmarshal(raw, &list) != nil {
		return nil
	}
	var rows []*rexQuestion
	var agents struct {
		Agents []struct {
			Name, Session, Cwd, Message, State string
			Window                             string `json:"window_id"`
			Harness                            string `json:"harness_id"`
			Since                              int64  `json:"agent_state_at"`
		}
	}
	if raw, err := c.Call("list-agents", map[string]any{"all_sessions": true}); err == nil {
		_ = jsonx.Unmarshal(raw, &agents)
	}
	asks := map[string][]session.AttentionItem{}
	for _, it := range list.Items {
		if it.Host != "" && it.Kind == "ask" && it.RequestID == "" && !it.Stale {
			if _, read := asks[it.Host]; !read {
				var direct struct{ Items []session.AttentionItem }
				(rexFileOptions{Host: it.Host}).call("list-attention", map[string]any{"kinds": []string{"ask"}, "host": "local"}, &direct)
				asks[it.Host] = direct.Items
			}
			for _, q := range asks[it.Host] {
				if q.Host == "" && it.ID == it.Host+":"+q.ID && q.Session == it.Session && q.Summary == it.Summary && q.Since == it.Since && slices.Equal(it.Options, q.Options) {
					q.Host = it.Host
					q.ID = it.ID
					it = q
					break
				}
			}
		}
		if it.Upgrade != nil || it.Plugin != nil || it.Access != nil || it.Secret != nil {
			continue
		}
		q := &rexQuestion{id: it.Host + "/" + it.ID, name: cmp.Or(it.Name, it.Harness, "Agent"), source: cmp.Or(it.Host, "tuios") + " / " + it.Session, message: it.Summary, kind: it.Kind, agent: cmp.Or(it.Harness, "tuios"), state: "blocked", since: time.Unix(0, it.Since), pane: &it}
		if it.Host == "" {
			for _, a := range agents.Agents {
				if a.Window == it.Window && a.Session == it.Session {
					q.folder = a.Cwd
					if filepath.IsAbs(a.Cwd) {
						q.branch = gitstate.Branch(a.Cwd)
					}
					break
				}
			}
		}
		if it.Kind == "ask" && it.RequestID != "" {
			for _, o := range it.Options {
				q.answers = append(q.answers, rexAnswer{label: o, action: "ask", value: o})
			}
		} else if it.RequestID == "" && it.Window != "" {
			vc := c
			if it.Host != "" {
				vc, _ = rexPaneClient(it.Host)
			}
			if vc != nil {
				raw, err = vc.Call("peek-prompt", map[string]any{"window": it.Window, "session": it.Session})
				if vc != c {
					_ = vc.Close()
				}
				var info session.PromptPeek
				if err == nil && jsonx.Unmarshal(raw, &info) == nil && info.Blocked && info.Answerable && info.PromptID != "" {
					q.promptID = info.PromptID
					q.detail = strings.Join(info.Detail, "\n")
					q.screen = strings.Join(info.Lines, "\n")
					if q.detail == "" {
						q.detail = q.screen
					}
					q.options(info.Actions, info.Options, nil)
				}
			}
		}
		rows = append(rows, q.clean())
	}
	if len(rows) == 0 {
		for _, a := range agents.Agents {
			if a.State == "ended" {
				continue
			}
			q := &rexQuestion{id: a.Session + "/" + a.Window, name: a.Name, agent: a.Harness, source: "tuios / " + a.Session, folder: a.Cwd, state: a.State, since: time.Unix(0, a.Since), message: cmp.Or(a.Message, a.State)}
			rows = append(rows, q.clean())
		}
	}
	return rows
}

func (v *rexBlockView) ask(from rexCaller) {
	if v.sending || v.pending != nil || from.Client == "" || v.frame == nil || v.frame.Buf.W < 28 || v.frame.Buf.H < 14 {
		return
	}
	q := v.items[v.index]
	if v.choice >= len(q.answers) {
		return
	}
	a := q.answers[v.choice]
	if q.pane == nil && a.action != "text" {
		v.sendAnswer(q, a)
		return
	}
	title := q.source + "   " + q.name + "   " + q.message
	prompt := map[string]any{"kind": "input", "title": title, "confirm": "Send"}
	if a.action != "text" {
		prompt["kind"] = "pick"
		prompt["items"] = []map[string]any{{"id": "send", "title": a.label}}
	}
	if v.prompt(from, prompt) {
		v.pending = q
		v.answer = a
	}
}

func (v *rexBlockView) prompt(from rexCaller, prompt map[string]any) bool {
	if from.Client == "" {
		return false
	}
	v.seq++
	args := map[string]any{"client_id": from.Client, "prompt": prompt}
	payload := map[string]any{"target": nil, "method": "session.prompt", "args": args, "id": v.seq}
	msg := map[string]any{"type": "block.action", "block_id": v.id, "seq": v.seq, "action": map[string]any{"type": "api", "payload": payload}}
	return v.send(msg) == nil
}

func (v *rexBlockView) confirm(m rexMessage) {
	payload := m.Event.Payload
	if v.doc != nil {
		v.documentReply(m)
		return
	}
	if v.pending == nil || v.seq != payload.ID {
		return
	}
	q, a := v.pending, v.answer
	v.pending = nil
	v.note = ""
	r := payload.Result
	switch {
	case r.Reason == "cancelled":
		v.note = "Canceled."
	case r.Reason != "":
		v.note = "Confirm in the Rex app."
	case a.action == "text" && strings.TrimSpace(r.Text) != "" && plainLine(r.Text) == r.Text:
		a.value = r.Text
	case a.action != "text" && len(r.IDs) == 1 && r.IDs[0] == "send":
	default:
		v.note = "No reply. Try again in the app."
	}
	if v.note != "" {
		v.draw()
		return
	}
	v.sendAnswer(q, a)
}

func (v *rexBlockView) sendAnswer(q *rexQuestion, a rexAnswer) {
	v.sending = true
	v.note = "Sending…"
	v.draw()
	go func() {
		ok := q.reply(a)
		v.feed <- func() {
			v.sending = false
			if ok {
				v.note = ""
				v.showReceipt(q, a)
			} else {
				v.note = "Question changed. Check the block."
				if q.pane != nil {
					v.note = "Reply refused. Check respond_from_shell."
				}
			}
			v.draw()
			if q.pane != nil {
				v.refresh()
			}
		}
	}()
}

func (q *rexQuestion) reply(a rexAnswer) bool {
	if q.pane != nil {
		it := q.pane
		c, err := rexPaneClient(it.Host)
		if err != nil {
			return false
		}
		defer c.Close()
		if a.action == "ask" {
			raw, err := c.Call("answer-ask", map[string]any{"request_id": it.RequestID, "answer": a.value, "question": it.Summary})
			var result struct{ Applied bool }
			return err == nil && jsonx.Unmarshal(raw, &result) == nil && result.Applied
		}
		_, err = c.Call("respond", map[string]any{"window": it.Window, "session": it.Session, "prompt_id": q.promptID, "action": a.action, "value": a.value})
		return err == nil
	}
	_, screen, ok := q.readScreen()
	if !ok || screen != q.screen {
		return false
	}
	recs, err := q.rx.ProgramStatus(q.block, 0)
	if err != nil {
		return false
	}
	found := false
	for _, r := range recs {
		if r.State != "blocked" {
			continue
		}
		if found || r.ID != q.record.ID || r.Owner != q.record.Owner || !r.UpdatedAt.Equal(q.record.UpdatedAt) || r.Msg != q.record.Msg || r.Kind != q.kind {
			return false
		}
		found = true
	}
	if !found {
		return false
	}
	parts := []map[string]any{{"text": a.keys}}
	if a.action == "text" {
		parts = []map[string]any{{"paste": a.value}, {"key": "enter"}}
	}
	_, err = q.rx.BlockCall(q.block, "com.superlogical.terminal.input", map[string]any{"parts": parts})
	return err == nil
}
