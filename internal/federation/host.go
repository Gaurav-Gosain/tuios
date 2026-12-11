package federation

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

// LocalHostName is the reserved name for the daemon a caller is already talking
// to. Section 3 of the design: unqualified always means local, and `local` is
// the alias that lets a script spell the unqualified case. It can never be
// configured as a remote host.
const LocalHostName = "local"

// DefaultConnectTimeout bounds one dial attempt. A machine that is powered off
// must be reported, not waited on, and this is the number that makes `tuios
// hosts` return promptly against a dead box. It is also passed to ssh as
// ConnectTimeout so the child process gives up on its own.
const DefaultConnectTimeout = 10 * time.Second

// DefaultCallTimeout bounds one control-plane call over a live link. It is
// short because every control-plane call is a listing: a link that has been
// dialed and handshaken and still cannot answer a listing in this long is hung,
// and the supervisor tears it down and redials.
const DefaultCallTimeout = 8 * time.Second

// DefaultRemoteCommand is the name the link looks for on the far side. What
// it runs is the path it finds; see remote.go.
const DefaultRemoteCommand = RemoteBinary

// Host is one configured peer.
type Host struct {
	// Name is the qualifier the user types. It is matched exactly.
	Name string
	// Addr is anything ssh understands, ssh_config aliases included.
	Addr string
	// ConnectTimeout bounds one dial. Zero means DefaultConnectTimeout.
	ConnectTimeout time.Duration
	// Command is the remote tuios binary. Empty means the link finds one
	// itself: on the PATH, at the known install paths, or through the login
	// shell (see remote.go). Set, it is run as written and nothing is looked
	// for. It is the override for a machine where the search is wrong.
	Command string
	// SSHOptions are extra arguments placed before the address. They are the
	// escape hatch for a host that needs a flag ssh_config cannot carry.
	SSHOptions []string
	// TailscaleLogin is a sign-in origin allowed besides Tailscale's own,
	// such as a Headscale server ("https://headscale.example"). See
	// SignInURLAllowed.
	TailscaleLogin string
	// ControlPath, when set, makes every ssh to the host share one
	// connection through a master socket at this path. It is never read from
	// the config file: a command that runs several ssh calls against a host
	// sets it for its own run, so one Tailscale SSH approval covers them all.
	// The caller owns the path and stops the master with StopSharingArgs.
	ControlPath string
	// ForwardX11 offers X11 forwarding to the host once the link is up, so a
	// program in a pane there shows on this machine's display. Off by
	// default. See internal/x11fwd.
	ForwardX11 bool
	// ForwardX11Trusted forwards with the person's own X cookie, like
	// ssh -Y. Without it the link asks the X server for an untrusted cookie,
	// like ssh -X.
	ForwardX11Trusted bool
	// X11Display is the display to forward to. Empty uses DISPLAY of the
	// daemon.
	X11Display string
	// Transport is how the link reaches the host: TransportSSH, the
	// default, or TransportTRP.
	Transport string
	// TRPAddr is the TRP server of the host, as host or host:port. Empty
	// takes the machine of Addr. The port defaults to the TRP port.
	TRPAddr string

	fresh bool
}

// The transports of a host link.
const (
	TransportSSH = "ssh"
	TransportTRP = "trp"
)

func (h Host) connectTimeout() time.Duration {
	if h.ConnectTimeout > 0 {
		return h.ConnectTimeout
	}
	return DefaultConnectTimeout
}

func (h Host) command() string {
	if h.Command != "" {
		return h.Command
	}
	return DefaultRemoteCommand
}

var hostNamePattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ErrUnknownHost reports a name that is not in the configured table. It is
// final: section 3 refuses fuzzy matching across hosts, because silently
// talking to the wrong machine is the worst failure this design can have.
var ErrUnknownHost = errors.New("unknown host")

// Table is the configured host set, keyed by name.
type Table struct {
	hosts map[string]Host
	names []string
}

// NewTable validates and freezes a host set. A host that does not validate is
// dropped with its reason returned, so one bad entry never costs the user the
// rest of the table.
func NewTable(hosts []Host) (*Table, []error) {
	t := &Table{hosts: make(map[string]Host, len(hosts))}
	var problems []error
	for _, h := range hosts {
		name := strings.TrimSpace(h.Name)
		switch {
		case name == "":
			problems = append(problems, errors.New("a host with no name was ignored"))
			continue
		case name == LocalHostName:
			problems = append(problems, errfmt.Errorf("host %q was ignored, because %q is the reserved name for this machine", name, LocalHostName))
			continue
		case !hostNamePattern().MatchString(name):
			problems = append(problems, errfmt.Errorf("host %q was ignored, because a host name accepts only letters, digits, dot, dash and underscore", name))
			continue
		case strings.TrimSpace(h.Addr) == "":
			problems = append(problems, errfmt.Errorf("host %q was ignored, because it has no addr", name))
			continue
		case strings.HasPrefix(strings.TrimSpace(h.Addr), "-"):
			problems = append(problems, errfmt.Errorf("host %q was ignored, because its addr starts with a dash", name))
			continue
		case strings.HasPrefix(strings.TrimSpace(h.Command), "-"):
			problems = append(problems, errfmt.Errorf("host %q was ignored, because its command starts with a dash", name))
			continue
		}
		switch t := strings.ToLower(strings.TrimSpace(h.Transport)); t {
		case "", TransportSSH:
			h.Transport = TransportSSH
		case TransportTRP:
			h.Transport = TransportTRP
		default:
			problems = append(problems, errfmt.Errorf("host %q was ignored, because its transport %q is not ssh or trp", name, h.Transport))
			continue
		}
		if err := CheckSSHOptions(h.SSHOptions); err != nil {
			problems = append(problems, errfmt.Errorf("host %q was ignored: %w", name, err))
			continue
		}
		if _, dup := t.hosts[name]; dup {
			problems = append(problems, errfmt.Errorf("host %q was ignored, because the name is already used", name))
			continue
		}
		h.Name = name
		h.Addr = strings.TrimSpace(h.Addr)
		t.hosts[name] = h
		t.names = append(t.names, name)
	}
	sort.Strings(t.names)
	return t, problems
}

// Names returns the configured host names in sorted order.
func (t *Table) Names() []string {
	if t == nil {
		return nil
	}
	out := make([]string, len(t.names))
	copy(out, t.names)
	return out
}

// Len reports how many hosts are configured.
func (t *Table) Len() int {
	if t == nil {
		return 0
	}
	return len(t.names)
}

// Lookup resolves a host name exactly. The error names every configured host,
// so a caller that guessed a name is told the real set instead of being given a
// near miss.
func (t *Table) Lookup(name string) (Host, error) {
	if t == nil || len(t.hosts) == 0 {
		return Host{}, errfmt.Errorf("%w %q: no hosts are configured. Add a [hosts.%s] table to the config file", ErrUnknownHost, name, name)
	}
	h, ok := t.hosts[name]
	if !ok {
		return Host{}, errfmt.Errorf("%w %q. Configured hosts: %s", ErrUnknownHost, name, strings.Join(t.names, ", "))
	}
	return h, nil
}
