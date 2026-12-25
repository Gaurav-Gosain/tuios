package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const personLinkIdle = 30 * time.Second

var errPersonLinkClosed = errors.New("the connection to the other machine is closed")

type personLink struct {
	host, build string
	up, closed  atomic.Bool

	mu     sync.Mutex
	client *session.VerbClient
	nonce  string
	dial   *personDial

	idle   *time.Timer
	events chan tea.Msg
	stop   context.CancelFunc
	items  map[string]session.AttentionItem
}

type personDial struct {
	done   chan struct{}
	client *session.VerbClient
	nonce  string
	err    error
}

type personItemsMsg struct {
	link *personLink
	msg  tea.Msg
}

func (l *personLink) conn() (*session.VerbClient, string, error) {
	l.mu.Lock()
	if l.closed.Load() {
		l.mu.Unlock()
		return nil, "", errPersonLinkClosed
	}
	if l.client != nil {
		defer l.mu.Unlock()
		return l.client, l.nonce, nil
	}
	if d := l.dial; d != nil {
		l.mu.Unlock()
		<-d.done
		return d.client, d.nonce, d.err
	}
	d := &personDial{done: make(chan struct{})}
	l.dial = d
	l.mu.Unlock()

	d.client, d.nonce, d.err = l.open()

	l.mu.Lock()
	l.dial = nil
	if d.err == nil && l.closed.Load() {
		_ = d.client.Close()
		d.client, d.nonce, d.err = nil, "", errPersonLinkClosed
	}
	if d.err == nil {
		l.client, l.nonce = d.client, d.nonce
		l.up.Store(true)
	}
	l.mu.Unlock()
	close(d.done)
	return d.client, d.nonce, d.err
}

func (l *personLink) open() (*session.VerbClient, string, error) {
	c, err := dialMachine(l.host, l.build)
	if err != nil {
		return nil, "", err
	}
	raw, err := c.CallWithTimeout("attach-presence", map[string]any{}, threadReadTimeout)
	var res struct {
		Nonce string `json:"human_nonce"`
	}
	if err == nil {
		err = jsonx.Unmarshal(raw, &res)
	}
	if err != nil {
		_ = c.Close()
		return nil, "", err
	}
	return c, res.Nonce, nil
}

func (l *personLink) call(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
	for try := 0; ; try++ {
		c, nonce, err := l.conn()
		if err != nil {
			return nil, daemonclient.BeforeRequest(err)
		}
		send := params
		if own, _ := params["human_nonce"].(string); own != "" {
			send = maps.Clone(params)
			send["human_nonce"] = nonce
		}
		raw, err := c.CallWithTimeout(verb, send, timeout)
		if err == nil {
			return raw, nil
		}
		if _, refused := errors.AsType[*session.VerbCallError](err); refused {
			return nil, err
		}
		l.forget(c)
		if try > 0 || !session.VerbNotSent(err) {
			return nil, err
		}
	}
}

func (l *personLink) forget(c *session.VerbClient) {
	l.mu.Lock()
	if l.client == c {
		l.client, l.nonce = nil, ""
		l.up.Store(false)
	}
	l.mu.Unlock()
	_ = c.Close()
}

func (l *personLink) close() {
	if l.closed.Swap(true) {
		return
	}
	l.stop()
	l.mu.Lock()
	c := l.client
	l.client, l.nonce = nil, ""
	l.up.Store(false)
	l.mu.Unlock()
	if c != nil {
		go func() { _ = c.Close() }()
	}
}

func (m *OS) personLinkTo(host string) *personLink {
	l := m.personLinks[host]
	if l == nil || l.closed.Load() {
		if m.personLinks == nil {
			m.personLinks = make(map[string]*personLink)
		}
		build := ""
		if m.DaemonClient != nil {
			build = m.DaemonClient.ClientVersion()
		}
		l = &personLink{host: host, build: build, stop: func() {}}
		l.idle = time.AfterFunc(personLinkIdle, l.close)
		m.personLinks[host] = l
	}
	if m.ShowInbox {
		l.idle.Stop()
	} else {
		l.idle.Reset(personLinkIdle)
	}
	return l
}

func (m *OS) personLinksIdle() {
	for _, l := range m.personLinks {
		l.idle.Reset(personLinkIdle)
	}
}

func (m *OS) closePersonLinks() {
	for _, l := range m.personLinks {
		l.idle.Stop()
		l.close()
	}
	m.personLinks = nil
}

func (m *OS) callerOn(host string) inboxVerbCall {
	if host == "" || m.Inbox.call != nil {
		return m.inboxActCaller()
	}
	return asksForAccess(m.personLinkTo(host).call)
}

func (m *OS) hostNotPerson(host string) string {
	if m.notThePersonsKey() {
		return m.noNonceText() + "."
	}
	return threadReadError(&session.VerbCallError{Code: session.ErrVerbNotHuman}, host)
}

func (m *OS) hostOr(host string) string { return cmp.Or(host, m.AttachedHost) }

func (m *OS) personConnecting(host string) bool {
	if host == "" || m.Inbox.call != nil {
		return false
	}
	l := m.personLinks[host]
	return l == nil || !l.up.Load()
}

func (m *OS) personWatch(host string) tea.Cmd {
	if m.Inbox.call != nil || m.DaemonClient == nil {
		return nil
	}
	l := m.personLinkTo(host)
	if l.events != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.events, l.stop = make(chan tea.Msg, inboxQueue), cancel
	go runInboxWatch(ctx, func() (*session.VerbClient, error) { return dialMachine(l.host, l.build) }, l.events)
	return l.listen()
}

func (l *personLink) listen() tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-l.events
		if !ok {
			return nil
		}
		return personItemsMsg{link: l, msg: msg}
	}
}

func (m *OS) applyPersonItems(msg personItemsMsg) tea.Cmd {
	l := msg.link
	if m.personLinks[l.host] != l {
		return nil
	}
	switch inner := msg.msg.(type) {
	case InboxSnapshotMsg:
		m.staleRights()
		l.items = make(map[string]session.AttentionItem, len(inner.Items))
		for _, it := range inner.Items {
			l.items[it.ID] = it
		}
	case InboxEventsMsg:
		if l.items == nil {
			l.items = make(map[string]session.AttentionItem)
		}
		for _, ev := range inner.Events {
			if ev.Item == nil {
				continue
			}
			if ev.Action == session.AttentionClosed {
				if ev.Item.Access != nil {
					m.staleRights()
				}
				delete(l.items, ev.Item.ID)
			} else {
				l.items[ev.Item.ID] = *ev.Item
			}
		}
	case InboxDownMsg:
		l.items = nil
	}
	m.mergePersonItems()
	return batchCmds(l.listen(), m.InboxApprovalFetch(), m.InboxQuestionFetch(), m.InboxRightsFetch())
}

func (m *OS) mergePersonItems() {
	if len(m.personLinks) == 0 {
		return
	}
	changed := false
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		l := m.personLinks[it.Host]
		if it.Host == "" || l == nil {
			continue
		}
		far, ok := l.items[strings.TrimPrefix(it.ID, it.Host+":")]
		if !ok || far.Kind != it.Kind || far.Host != "" {
			if it.RequestID != "" {
				it.RequestID, changed = "", true
			}
			continue
		}
		far.ID, far.Host, far.Seq, far.Stale, far.SeenAt = it.ID, it.Host, it.Seq, it.Stale, it.SeenAt
		*it, changed = far, true
	}
	if changed {
		m.inboxChanged()
	}
}
