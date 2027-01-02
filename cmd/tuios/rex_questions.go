package main

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type rexAnswer struct{ label, action, value, keys string }
type rexQuestion struct {
	id, name, source, kind, message, detail string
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

func (v *rexInbox) reconcile() {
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
		p.items = append(p.items[:0], p.rexItems...)
		p.items = append(p.items, p.panes...)
		for _, v := range p.views {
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
						rows = appendRexQuestions(rows, c, reg, rexclient.Block{SessionID: s.SessionID, BlockID: b.BlockID}, s.Label, b.Label)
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
			rows = appendRexQuestions(rows, c, reg, target, "", "")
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

func appendRexQuestions(rows []*rexQuestion, c *rexclient.Control, reg *harness.Registry, b rexclient.Block, label, name string) []*rexQuestion {
	records, _ := c.ProgramStatus(b, 0)
	count := 0
	for _, r := range records {
		if r.State == "blocked" {
			count++
		}
	}
	if count == 0 {
		return rows
	}
	if label == "" {
		if view, err := c.SessionView(b.SessionID, 0); err == nil {
			label = view.Label
		}
		blocks, _ := c.ListBlocks(b.SessionID, 0)
		for _, block := range blocks {
			if block.BlockID == b.BlockID {
				name = block.Label
			}
		}
	}
	for _, r := range records {
		if r.State != "blocked" {
			continue
		}
		source := "Rex  /  " + label + "  /  " + b.BlockID[max(0, len(b.BlockID)-6):]
		if name != "" && name != "shell" {
			source += "  /  " + name
		}
		q := &rexQuestion{id: b.BlockID + "/" + r.ID, name: cmp.Or(r.Title, r.Effective, r.App, name, "Agent"), kind: r.Kind, source: source, message: cmp.Or(r.Msg, "Open the block to read the question."), rx: c, block: b, record: r}
		if count == 1 && r.Owner.Name != "tuios" && (r.Kind == "permission" || r.Kind == "question") {
			if fg, screen, ok := q.readScreen(); ok {
				q.screen = screen
				id, _ := reg.Identify(fg.Name, []string{cmp.Or(fg.Script, fg.Argv0)}, fg.Path)
				if prompt, found := reg.PanePrompt(id, strings.Split(screen, "\n")); found && prompt.Kind != "auth" {
					q.detail = strings.Join(prompt.Detail, "\n")
					q.options(prompt.Actions(), prompt.Options, &prompt)
				} else if !found && r.Kind == "question" {
					q.options([]string{"text"}, nil, nil)
				}
			}
		}
		rows = append(rows, q.clean())
	}
	return rows
}

type rexProcess struct {
	PID                       int
	Name, Script, Argv0, Path string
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
		_, err = sub.Call("subscribe", map[string]any{"types": []string{"attention"}})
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
	for _, it := range list.Items {
		if it.Upgrade != nil || it.Plugin != nil || it.Access != nil || it.Secret != nil {
			continue
		}
		q := &rexQuestion{id: it.Host + "/" + it.ID, name: cmp.Or(it.Name, it.Harness, "Agent"), source: cmp.Or(it.Host, "tuios") + "  /  " + it.Session, message: it.Summary, kind: it.Kind, pane: &it}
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
					q.options(info.Actions, info.Options, nil)
				}
			}
		}
		rows = append(rows, q.clean())
	}
	return rows
}

func (v *rexInbox) ask(from rexCaller) {
	if v.sending || v.pending != nil || from.Client == "" || v.frame == nil || v.frame.Buf.W < 28 || v.frame.Buf.H < 14 {
		return
	}
	q := v.items[v.index]
	if v.choice >= len(q.answers) {
		return
	}
	if q.pane != nil && from.Principal.Kind != "paired_device" {
		v.note = "Use a paired Rex app for tuios."
		return
	}
	a := q.answers[v.choice]
	title := q.source + "   " + q.name + "   " + q.message
	prompt := map[string]any{"kind": "input", "title": title, "confirm": "Send"}
	if a.action != "text" {
		prompt["kind"] = "pick"
		prompt["items"] = []map[string]any{{"id": "send", "title": a.label}}
	}
	v.seq++
	args := map[string]any{"client_id": from.Client, "prompt": prompt}
	payload := map[string]any{"target": nil, "method": "session.prompt", "args": args, "id": v.seq}
	msg := map[string]any{"type": "block.action", "block_id": v.id, "seq": v.seq, "action": map[string]any{"type": "api", "payload": payload}}
	if v.send(msg) == nil {
		v.pending = q
		v.answer = a
	}
}

func (v *rexInbox) confirm(m rexMessage) {
	payload := m.Event.Payload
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
	v.sending = true
	v.note = "Sending…"
	v.draw()
	go func() {
		ok := q.reply(a)
		v.feed <- func() {
			v.sending = false
			if ok {
				v.note = "Sent to " + q.name + "."
			} else {
				v.note = "No confirmation. Check the pane."
			}
			v.draw()
			v.refresh()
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
