package main

import (
	"maps"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

const (
	noSuch    = "tuios-rights-check"
	rightsAge = 3 * time.Second
)

var linkRights = []string{"list", "mail", "open", "write", "respond", "files", "preview", "transcripts"}

var rightProbes = map[string]struct {
	verb   string
	params map[string]any
}{
	"mail":        {"stash-list", map[string]any{"session": noSuch}},
	"open":        {"pane-cwd", map[string]any{"pane": noSuch}},
	"write":       {"send-text", map[string]any{"session": noSuch, "window": noSuch, "text": ""}},
	"respond":     {"list-push", map[string]any{"human_nonce": ""}},
	"files":       {"file-read", map[string]any{"path": ""}},
	"preview":     {"port-connect", map[string]any{"port": 0}},
	"transcripts": {"agent-transcript", map[string]any{"session": noSuch, "window": noSuch, "human_nonce": ""}},
}

func byLink(t dc.Transport) bool {
	switch t.(type) {
	case *dial.SSHLink, *dial.TRPLink:
		return true
	}
	return false
}

func toldRights(r *dc.Remote) (phone.Rights, bool) {
	var out dc.DaemonHandshake
	if err := r.Call("hello", map[string]any{"client": "tuios-mobile", "version": appVersion}, &out); err != nil {
		return phone.Rights{}, false
	}
	return rightsIn(&out)
}

func rightsIn(d *dc.DaemonHandshake) (phone.Rights, bool) {
	if d == nil || d.LinkAllow == nil {
		return phone.Rights{}, false
	}
	may := map[string]bool{}
	for _, name := range linkRights {
		may[name] = slices.Contains(*d.LinkAllow, name)
	}
	return phone.Rights{May: may, Table: d.LinkTable}, true
}

func probeRights(r *dc.Remote, old phone.Rights, names ...string) phone.Rights {
	got := phone.Rights{May: maps.Clone(old.May), Table: old.Table}
	if got.May == nil {
		got.May = map[string]bool{"list": true}
	}
	for _, name := range names {
		p, ok := rightProbes[name]
		if !ok {
			continue
		}
		err := r.Call(p.verb, p.params, nil)
		if g := appui.MissingGrant(err); slices.Contains(g.Missing, name) {
			got.May[name] = false
			if g.Table != "" {
				got.Table = g.Table
			}
		} else if err == nil || dc.VerbErrCode(err) != "" && dc.VerbErrCode(err) != "forbidden" {
			got.May[name] = true
		}
	}
	return got
}

func (c *conn) firstRights(o *opened) (rest bool) {
	if !byLink(o.t) {
		return false
	}
	var told bool
	if o.rights, told = rightsIn(o.r.Daemon()); told {
		return false
	}
	o.rights = probeRights(o.r, phone.Rights{}, "write")
	return true
}

func (c *conn) linkRights() []string {
	if _, m := c.live(); c.b.onlyTerminals.Load() || m != nil && m.AgentsDisabled() {
		return []string{"list", "open", "write", "files", "preview"}
	}
	return linkRights
}

func (c *conn) otherRights(r *dc.Remote) {
	c.askMu.Lock()
	defer c.askMu.Unlock()
	names := slices.DeleteFunc(slices.Clone(c.linkRights()), func(n string) bool { return n == "list" || n == "write" })
	c.setRights(r, probeRights(r, c.rightsNow(), names...))
}

func (c *conn) rightsNow() phone.Rights {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rights
}

func (c *conn) setRights(r *dc.Remote, got phone.Rights) {
	c.mu.Lock()
	if c.r != r {
		c.mu.Unlock()
		return
	}
	same := got.Table == c.rights.Table && maps.Equal(got.May, c.rights.May)
	c.rights, c.rightsAt = got, time.Now()
	name := c.m.Name
	c.mu.Unlock()
	if same {
		return
	}
	c.b.mu.Lock()
	panes := slices.Collect(maps.Keys(c.b.panes))
	c.b.mu.Unlock()
	for _, p := range panes {
		if p.machine == name {
			p.rightsChanged()
		}
	}
	c.b.changed()
}

func (c *conn) askRights() phone.Rights {
	c.askMu.Lock()
	defer c.askMu.Unlock()
	c.mu.Lock()
	r, t, now, at := c.r, c.t, c.rights, c.rightsAt
	c.mu.Unlock()
	if r == nil || !byLink(t) || time.Since(at) < rightsAge {
		return now
	}
	got, told := toldRights(r)
	if !told {
		var names []string
		for _, name := range c.linkRights() {
			if may, known := now.May[name]; !known || !may {
				names = append(names, name)
			}
		}
		got = probeRights(r, now, names...)
	}
	c.setRights(r, got)
	return got
}

func (b *backend) AskRights(machine string) phone.Rights {
	c, err := b.conn(machine)
	if err != nil {
		return phone.Rights{}
	}
	return c.askRights()
}

func (b *backend) mayNotWrite(machine string) error {
	c, err := b.conn(machine)
	if err != nil {
		return nil
	}
	rights := c.rightsNow()
	missing := rights.Missing("write")
	if len(missing) == 0 {
		return nil
	}
	return &dc.VerbCallError{Code: "forbidden", Message: "this device may not type in panes", Hint: &dc.VerbHint{Missing: missing, Table: rights.Table}}
}

func (p *livePane) deniedNow() error {
	if p.may == nil {
		return nil
	}
	return p.may()
}

func (p *livePane) rightsChanged() {
	denied := p.deniedNow()
	p.mu.Lock()
	was := p.denied != nil
	p.denied = denied
	if denied == nil && was {
		p.refusal, p.sent = nil, [2]int{}
	}
	p.mu.Unlock()
	if denied == nil && was {
		p.sendFit(false)
	}
	p.changed()
}

func (p *livePane) askAgain() {
	if p.b != nil {
		p.b.AskRights(p.machine)
	}
}

func (p *livePane) refused(msg string) {
	p.mu.Lock()
	known := p.denied
	if known == nil {
		known = &dc.VerbCallError{Code: "forbidden", Message: msg}
	}
	p.denied = known
	if time.Since(p.typedAt) < holdInput {
		p.refusal = known
	}
	p.mu.Unlock()
	p.changed()
	c, err := p.b.conn(p.machine)
	if err != nil {
		return
	}
	c.mu.Lock()
	may := maps.Clone(c.rights.May)
	delete(may, "write")
	c.rights.May, c.rightsAt = may, time.Time{}
	c.mu.Unlock()
	c.askRights()
	if denied := p.deniedNow(); denied != nil {
		p.mu.Lock()
		p.denied = denied
		if p.refusal != nil {
			p.refusal = denied
		}
		p.mu.Unlock()
		p.changed()
	}
}
