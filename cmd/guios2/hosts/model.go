// Package hosts is the machines part of the guios2 sidebar: the linked
// machines the daemon reports, a row for each with its state and load, the
// fixes a broken link offers, and the dialog that adds a machine.
package hosts

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// Source is the daemon connection the model reads the machines from.
type Source interface {
	Hosts() ([]client.HostReport, client.HostReport, error)
	RetryHost(name string) error
}

// Every is how often the model asks again for the load of linked
// machines. A load moves without an event.
const Every = 60 * time.Second

// Model holds the linked machines. Its signals change on the UI thread.
type Model struct {
	// Reports are the linked machines in the daemon's order.
	Reports *ui.Signal[[]client.HostReport]
	// Load is this machine's own load.
	Load *ui.Signal[client.HostReport]
	// Busy names the job running on a machine: "start", "install" or
	// "update", by machine name.
	Busy *ui.Signal[map[string]string]
	// Run runs the tuios command line. Nil runs cli.Output.
	Run func(args ...string) ([]byte, error)
	// Notify shows a short message.
	Notify func(text string)

	mu   sync.Mutex
	src  Source
	c    *ui.Context
	last map[string]client.HostReport
	tick func()
}

// NewModel makes an empty model. Call it inside a view.
func NewModel() *Model {
	return &Model{
		Reports: ui.NewSignalFunc[[]client.HostReport](nil, func(a, b []client.HostReport) bool { return shown(a) == shown(b) }),
		Load: ui.NewSignalFunc(client.HostReport{}, func(a, b client.HostReport) bool {
			return shown([]client.HostReport{a}) == shown([]client.HostReport{b})
		}),
		Busy: ui.NewSignalFunc[map[string]string](nil, nil),
	}
}

// Attach reads the machines from src now and on each Refresh. Call it on
// the UI thread.
func (m *Model) Attach(c *ui.Context, src Source) {
	m.mu.Lock()
	m.src, m.c = src, c
	m.mu.Unlock()
	m.Refresh()
}

// Detach stops the reads until the next Attach. The rows keep their last
// state.
func (m *Model) Detach() {
	m.mu.Lock()
	m.src = nil
	tick := m.tick
	m.tick = nil
	m.mu.Unlock()
	if tick != nil {
		tick()
	}
}

// Refresh asks the daemon for the machines again. It is safe from any
// goroutine.
func (m *Model) Refresh() {
	m.mu.Lock()
	src, c := m.src, m.c
	m.mu.Unlock()
	if src == nil || c == nil {
		return
	}
	go func() {
		reps, load, err := src.Hosts()
		if err != nil {
			return
		}
		c.Post(func() { m.apply(src, reps, load) })
	}()
}

func (m *Model) apply(src Source, reps []client.HostReport, load client.HostReport) {
	m.mu.Lock()
	if m.src != src {
		m.mu.Unlock()
		return
	}
	for i, r := range reps {
		if last, ok := m.last[r.Host]; ok && r.Status == client.HostConnecting && failedLink(last.Status) {
			reps[i].Status, reps[i].Reason, reps[i].Detail = last.Status, last.Reason, last.Detail
		}
	}
	m.last = make(map[string]client.HostReport, len(reps))
	for _, r := range reps {
		m.last[r.Host] = r
	}
	ticking := m.tick != nil
	m.mu.Unlock()
	m.Reports.Set(reps)
	m.Load.Set(load)
	if len(reps) > 0 && !ticking {
		cancel := m.c.After(Every, func() {
			m.mu.Lock()
			m.tick = nil
			m.mu.Unlock()
			m.Refresh()
		})
		m.mu.Lock()
		m.tick = cancel
		m.mu.Unlock()
	}
}

func failedLink(status string) bool {
	switch status {
	case client.HostUnreachable, client.HostNoDaemon, client.HostNoTuios, client.HostIncompatible, client.HostSignIn:
		return true
	}
	return false
}

func shown(reps []client.HostReport) string {
	var b strings.Builder
	for _, r := range reps {
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%s|%s|%d|%.1f|%d|%d|%d|%s|%d|%v\n", r.Host, r.Addr, r.Status, r.Reason, r.Detail,
			r.ApprovalURL, r.DaemonVersion, r.Cores, r.Load1, r.RTTMillis, r.Drops, r.Queued, r.Command, r.Sessions, r.LoadKnown())
	}
	return b.String()
}

// Report returns the report of the machine name.
func (m *Model) Report(name string) (client.HostReport, bool) {
	i := slices.IndexFunc(m.Reports.Peek(), func(r client.HostReport) bool { return r.Host == name })
	if i < 0 {
		return client.HostReport{}, false
	}
	return m.Reports.Peek()[i], true
}

func (m *Model) setBusy(name, job string) {
	busy := make(map[string]string, len(m.Busy.Peek())+1)
	maps.Copy(busy, m.Busy.Peek())
	if job == "" {
		delete(busy, name)
	} else {
		busy[name] = job
	}
	m.Busy.Set(busy)
}

func (m *Model) notify(text string) {
	if m.Notify != nil {
		m.Notify(text)
	}
}

func (m *Model) cli(done func(error), args ...string) {
	run := m.Run
	if run == nil {
		run = cli.Output
	}
	c := m.context()
	if c == nil {
		return
	}
	go func() {
		out, err := run(args...)
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			err = errors.New(lastLines(msg, 3))
		}
		c.Post(func() {
			if done != nil {
				done(err)
			}
			m.Refresh()
		})
	}()
}

func (m *Model) context() *ui.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.c
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Reconnect has the daemon dial the machine again now.
func (m *Model) Reconnect(name string) {
	m.mu.Lock()
	src := m.src
	m.mu.Unlock()
	if src == nil {
		return
	}
	c := m.context()
	go func() {
		err := src.RetryHost(name)
		c.Post(func() {
			if err != nil {
				m.notify(err.Error())
			}
			m.Refresh()
		})
	}()
}

// Remove unlinks the machine.
func (m *Model) Remove(name string) {
	m.cli(func(err error) {
		if err != nil {
			m.notify(err.Error())
		}
	}, "hosts", "remove", name)
}

// StartDaemon starts the tuios daemon on the machine, then dials it.
func (m *Model) StartDaemon(name string) {
	m.setBusy(name, "start")
	m.cli(func(err error) {
		m.setBusy(name, "")
		if err != nil {
			m.notify(locales.HostStartFailed(name, err.Error()))
			return
		}
		m.Reconnect(name)
	}, "hosts", "test", name, "--start")
}

// Install copies tuios to the machine and starts its daemon.
func (m *Model) Install(name string) {
	m.setBusy(name, "install")
	m.cli(func(err error) {
		m.setBusy(name, "")
		if err != nil {
			m.notify(locales.HostInstallFailed(name, err.Error()))
			return
		}
		m.notify(locales.HostInstalled(name))
	}, "hosts", "sync", name, "--start", "--yes")
}

// Update puts this tuios version on the machine and restarts its daemon.
func (m *Model) Update(name string) {
	m.setBusy(name, "update")
	m.cli(func(err error) {
		m.setBusy(name, "")
		if err != nil {
			m.notify(name + ": " + err.Error())
			return
		}
		m.notify(locales.HostUpdated(name, client.Version))
	}, "hosts", "sync", name, "--restart", "--yes")
}

// Add links a machine at addr under name. An empty name takes one from
// the address. done gets the error to show, nil when the machine is
// linked.
func (m *Model) Add(name, addr string, done func(error)) {
	addr = strings.TrimSpace(addr)
	name = strings.TrimSpace(name)
	if addr == "" {
		done(errors.New(locales.SetHostNeedsAddress()))
		return
	}
	if name == "" {
		name = DefaultName(addr)
	}
	if _, taken := m.Report(name); taken {
		done(errors.New(locales.SetHostNameTaken(name)))
		return
	}
	m.cli(func(err error) {
		if err == nil {
			m.notify(locales.HostAdded(name))
		}
		done(err)
	}, "hosts", "add", name, addr)
}

// DefaultName is the machine name an address gives: its host part up to
// the first dot, in lower case.
func DefaultName(addr string) string {
	addr = strings.TrimSpace(addr)
	if i := strings.Index(addr, "://"); i >= 0 {
		addr = addr[i+3:]
	}
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		addr = addr[i+1:]
	}
	addr, _, _ = strings.Cut(addr, ":")
	addr, _, _ = strings.Cut(addr, "/")
	addr, _, _ = strings.Cut(addr, ".")
	var b strings.Builder
	for _, r := range strings.ToLower(addr) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "devbox"
	}
	return b.String()
}
