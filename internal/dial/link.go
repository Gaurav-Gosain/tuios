package dial

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

const linkHostName = "computer"

const redialMax = 5 * time.Second

type hostLink struct {
	addr string
	mgr  *federation.Manager
	way  *way
}

func (t *hostLink) open(ctx context.Context, opts daemonclient.OpenOptions) (net.Conn, error) {
	rw, err := t.mgr.OpenConnectionAs(ctx, linkHostName, federation.StreamOpen{Human: opts.Human, Bulk: opts.Bulk, Window: !opts.Bulk})
	if err != nil {
		return nil, err
	}
	if c, ok := rw.(net.Conn); ok {
		return c, nil
	}
	return pipeConn(rw), nil
}

func (t *hostLink) status() daemonclient.TransportStatus {
	r, ok := t.mgr.Report(linkHostName)
	if !ok {
		return daemonclient.TransportStatus{Name: t.addr, State: daemonclient.TransportClosed, Text: "Closed"}
	}
	return statusOf(t.addr, r)
}

// statusOf is the state of the link to addr. A link that dropped is connecting
// until its next attempt fails.
func statusOf(addr string, r federation.HostReport) daemonclient.TransportStatus {
	st := daemonclient.TransportStatus{Name: addr, State: daemonclient.TransportConnecting, Text: "Connecting", Detail: r.Detail}
	switch {
	case r.Up():
		st.State = daemonclient.TransportUp
		st.DaemonVersion, st.RTTMillis = r.DaemonVersion, int(r.RTTMillis)
		st.Text = fmt.Sprintf("Connected, tuios %s, %d ms", r.DaemonVersion, r.RTTMillis)
	case r.Status == federation.StatusConnecting:
	case r.Status == federation.StatusReconnecting:
		st.Text = cmp.Or(r.Reason, st.Text)
	default:
		st.State = daemonclient.TransportDown
		st.Text = cmp.Or(r.Reason, string(r.Status))
	}
	return st
}

func (t *hostLink) stop() error {
	t.mgr.Stop()
	return nil
}

func startLink(h federation.Host, w *way, opts federation.Options) (hostLink, error) {
	h.Name = linkHostName
	table, problems := federation.NewTable([]federation.Host{h})
	if len(problems) > 0 {
		return hostLink{}, problems[0]
	}
	opts.ClientName = "tuios-app"
	opts.VerbProtocol = daemonclient.VerbProtocolVersion
	opts.MinVerbProtocol = daemonclient.MinVerbProtocolVersion
	opts.MaxBackoff = redialMax
	m := federation.New(table, opts)
	m.Start(context.Background())
	return hostLink{addr: h.Addr, mgr: m, way: w}, nil
}

type way struct {
	tailnet Tailnet

	mu    sync.Mutex
	addrs []string
	good  string
	used  string
	err   error
}

func (w *way) order() []string {
	w.mu.Lock()
	addrs, good := slices.Clone(w.addrs), w.good
	w.mu.Unlock()
	ways := Ways(addrs, w.tailnet)
	if slices.Contains(ways, good) {
		return First(good, ways)
	}
	return ways
}

func (w *way) direct() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.used == "" || !OnTailnet(strings.TrimPrefix(w.used, inside)) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(w.addrs), OnTailnet)
}

func (w *way) note(used string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.used, w.err = used, err
	if err == nil {
		addr, _ := Inside(used)
		w.good, w.addrs = used, First(addr, w.addrs)
	}
}

func (w *way) last() (addr string, in bool, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	addr, in = Inside(w.used)
	return addr, in, w.err
}

func (t *hostLink) Addr() string {
	addr, _, _ := t.way.last()
	return addr
}

// Answered is when the computer last answered on this link, or zero when it did
// not answer yet.
func (t *hostLink) Answered() time.Time {
	r, _ := t.mgr.Report(linkHostName)
	at := max(r.LastOK, r.LoadAt)
	if at == 0 {
		return time.Time{}
	}
	return time.Unix(at, 0)
}

func (t *hostLink) Inside() bool {
	_, in, _ := t.way.last()
	return in
}
