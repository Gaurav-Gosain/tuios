// Package remote reads a host's address, as the settings file keeps one,
// and the network listeners the settings name: ssh://[user@]host[:port] or
// [user@]host, wsl://[distro], and http(s)://host[:port].
package remote

import (
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// DefaultPort is the port kerod's tailnet listener takes when it names
// none, as a development build's does not (ListenPort), and an http://
// address without one.
const DefaultPort = "7373"

// Addr is how to reach a host.
type Addr struct {
	Scheme string // "ssh", "wsl", "http" or "https"
	User   string // ssh's
	Host   string // the host, or for wsl the distribution, "" its default
	Port   string
	// Kero is the kero executable on the host, for ssh and wsl, when it is
	// not where the bridge looks (BridgeLocations).
	Kero string
}

// ParseAddr reads an address: a URL of a scheme above, or an SSH
// destination, [user@]host[:port], as ssh(1) takes it, an alias of
// ~/.ssh/config too.
func ParseAddr(s string) (Addr, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Addr{}, errors.New("no address")
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return Addr{}, errfmt.Errorf("%q: an address has no spaces", s)
	}
	raw := s
	if !strings.Contains(s, "://") {
		s = "ssh://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return Addr{}, errfmt.Errorf("%q is not an address: %v", raw, err)
	}
	a := Addr{Scheme: strings.ToLower(u.Scheme), Host: u.Hostname(), Port: u.Port()}
	if u.User != nil {
		a.User = u.User.Username()
		if _, has := u.User.Password(); has {
			return Addr{}, errfmt.Errorf("%q: Kero takes no password in an address", raw)
		}
	}
	a.Kero = u.Query().Get("kero")
	switch a.Scheme {
	case "ssh":
		if a.Host == "" {
			return Addr{}, errfmt.Errorf("%q names no host", raw)
		}
	case "wsl":
		a.Port, a.User = "", ""
	case "http", "https":
		if a.Host == "" {
			return Addr{}, errfmt.Errorf("%q names no host", raw)
		}
		if a.Kero != "" {
			return Addr{}, errfmt.Errorf("%q: kero= is for ssh:// and wsl:// addresses", raw)
		}
	default:
		return Addr{}, errfmt.Errorf("%q: Kero reaches hosts over ssh://, wsl://, http:// or https://", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return Addr{}, errfmt.Errorf("%q: an address has no path", raw)
	}
	if a.Host != "" && net.ParseIP(a.Host) == nil && !plainName(a.Host, "._-") || strings.HasPrefix(a.Host, "-") {
		return Addr{}, errfmt.Errorf("%q: a host is a name of letters, digits, dots and dashes, or an IP address", raw)
	}
	if a.User != "" && (!plainName(a.User, "._+-") || strings.HasPrefix(a.User, "-")) {
		return Addr{}, errfmt.Errorf("%q: a user is a name of letters, digits, dots and dashes", raw)
	}
	if a.Kero != "" && !absPath(a.Kero) {
		return Addr{}, errfmt.Errorf("%q: kero= is an absolute path of letters, digits, dots, dashes and slashes, as /opt/kero/kero or C:/kero/kero.exe", raw)
	}
	if a.Port != "" {
		for _, r := range a.Port {
			if r < '0' || r > '9' {
				return Addr{}, errfmt.Errorf("%q: bad port", raw)
			}
		}
	}
	return a, nil
}

// String writes the address as ParseAddr reads it: an SSH destination
// without its scheme.
func (a Addr) String() string {
	var b strings.Builder
	if a.Scheme != "ssh" {
		b.WriteString(a.Scheme)
		b.WriteString("://")
	}
	if a.User != "" {
		b.WriteString(url.User(a.User).String())
		b.WriteString("@")
	}
	host := a.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	b.WriteString(host)
	if a.Port != "" {
		b.WriteString(":")
		b.WriteString(a.Port)
	}
	if a.Kero != "" {
		b.WriteString("?kero=")
		b.WriteString(url.QueryEscape(a.Kero))
	}
	return b.String()
}

// ValidName reports whether a name may name a saved host: letters,
// digits, dots, dashes and underscores, from a letter or digit; "local"
// stands for this machine.
func ValidName(name string) bool {
	if name == "" || len(name) > 64 || strings.EqualFold(name, "local") {
		return false
	}
	for i, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if i > 0 {
			ok = ok || r == '.' || r == '-' || r == '_'
		}
		if !ok {
			return false
		}
	}
	return true
}

func plainName(s, extra string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(extra, r)) {
			return false
		}
	}
	return true
}

func absPath(p string) bool {
	rest := p
	if len(p) > 3 && p[1] == ':' && p[2] == '/' && ('A' <= p[0] && p[0] <= 'Z' || 'a' <= p[0] && p[0] <= 'z') {
		rest = p[2:]
	}
	return strings.HasPrefix(rest, "/") && plainName(rest, "._+-/")
}

// DefaultName derives a machine name from the first host label or falls back to devbox.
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
