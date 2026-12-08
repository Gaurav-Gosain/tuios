package session

import (
	"net"
	"net/netip"
	"strings"
	"time"
)

// KeyOptionError reports a key whose authorized_keys line has an option that
// refuses this connection, or an option TRP cannot apply. It matches
// ErrNotAuthorized with errors.Is.
type KeyOptionError struct {
	// Option is the name of the option, such as "from" or "environment".
	Option string
	// Reason says why the option refuses the key.
	Reason string
}

func (e *KeyOptionError) Error() string {
	return "trp: the authorized_keys line of this key has the option \"" + e.Option + "\". " + e.Reason
}

// Is makes errors.Is(err, ErrNotAuthorized) true.
func (e *KeyOptionError) Is(target error) bool { return target == ErrNotAuthorized }

type keyLimits struct {
	command string
	noPTY   bool
	noFwd   bool
	from    []fromEntry
	hasFrom bool
	expiry  time.Time
	refused *KeyOptionError
}

type fromEntry struct {
	negate bool
	prefix netip.Prefix
	glob   string
	cidr   bool
}

var keyOptionsNoEffect = map[string]bool{
	"no-agent-forwarding": true,
	"no-x11-forwarding":   true,
	"no-user-rc":          true,
	"agent-forwarding":    true,
	"x11-forwarding":      true,
	"user-rc":             true,
	"no-touch-required":   true,
}

func parseKeyOptions(opts []string) keyLimits {
	var l keyLimits
	refuse := func(name, why string) keyLimits {
		return keyLimits{refused: &KeyOptionError{Option: name, Reason: why}}
	}
	for _, raw := range opts {
		name, value, hasValue := strings.Cut(raw, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		if hasValue {
			v, ok := unquoteOption(value)
			if !ok {
				return refuse(name, "Its value is not a quoted string. TRP refuses the key.")
			}
			value = v
		}
		switch {
		case keyOptionsNoEffect[name] && !hasValue:
		case name == "restrict" && !hasValue:
			l.noPTY, l.noFwd = true, true
		case name == "no-port-forwarding" && !hasValue:
			l.noFwd = true
		case name == "port-forwarding" && !hasValue:
			l.noFwd = false
		case name == "no-pty" && !hasValue:
			l.noPTY = true
		case name == "pty" && !hasValue:
			l.noPTY = false
		case name == "command" && hasValue:
			if l.command != "" {
				return refuse("command", "The line gives command more than one time. TRP refuses the key.")
			}
			if value == "" {
				return refuse("command", "The command is empty. TRP refuses the key.")
			}
			l.command = value
		case name == "from" && hasValue:
			if l.hasFrom {
				return refuse("from", "The line gives from more than one time. TRP refuses the key.")
			}
			entries, ok := parseFrom(value)
			if !ok {
				return refuse("from", "An entry in it is not a valid address range, or it negates a host name or a wildcard. TRP refuses the key.")
			}
			l.from = entries
			l.hasFrom = true
		case name == "expiry-time" && hasValue:
			t, ok := parseExpiry(value)
			if !ok {
				return refuse("expiry-time", "Its time is not in the form YYYYMMDD[HHMM[SS]][Z]. TRP refuses the key.")
			}
			if l.expiry.IsZero() || t.Before(l.expiry) {
				l.expiry = t
			}
		default:
			return refuse(name, "TRP cannot apply this option, so it refuses the key. Use SSH for this key, or remove the option.")
		}
	}
	return l
}

func (l *keyLimits) check(remote net.Addr, now time.Time) *KeyOptionError {
	if l.refused != nil {
		return l.refused
	}
	if !l.expiry.IsZero() && !now.Before(l.expiry) {
		return &KeyOptionError{Option: "expiry-time", Reason: "The key expired. TRP refuses it."}
	}
	if l.hasFrom && !fromAllows(l.from, remote) {
		return &KeyOptionError{Option: "from", Reason: "The address of this connection is not in its list. TRP refuses the key."}
	}
	return nil
}

func unquoteOption(v string) (string, bool) {
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return "", false
	}
	v = v[1 : len(v)-1]
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) && v[i+1] == '"' {
			b.WriteByte('"')
			i++
			continue
		}
		if v[i] == '"' {
			return "", false
		}
		b.WriteByte(v[i])
	}
	return b.String(), true
}

func parseFrom(list string) ([]fromEntry, bool) {
	var out []fromEntry
	for item := range strings.SplitSeq(list, ",") {
		var e fromEntry
		item, e.negate = strings.CutPrefix(item, "!")
		if item == "" || strings.TrimSpace(item) != item {
			return nil, false
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil || p.Masked() != p {
				return nil, false
			}
			e.prefix, e.cidr = p, true
		} else if a, err := netip.ParseAddr(item); err == nil && a.Zone() == "" {
			e.prefix, e.cidr = netip.PrefixFrom(a, a.BitLen()), true
		} else if e.negate {
			return nil, false
		} else {
			e.glob = strings.ToLower(item)
		}
		out = append(out, e)
	}
	return out, len(out) > 0
}

func remoteIP(remote net.Addr) (netip.Addr, bool) {
	if remote == nil {
		return netip.Addr{}, false
	}
	var ip netip.Addr
	switch a := remote.(type) {
	case *net.UDPAddr:
		ip, _ = netip.AddrFromSlice(a.IP)
	case *net.TCPAddr:
		ip, _ = netip.AddrFromSlice(a.IP)
	default:
		ap, err := netip.ParseAddrPort(remote.String())
		if err != nil {
			return netip.Addr{}, false
		}
		ip = ap.Addr()
	}
	if !ip.IsValid() {
		return netip.Addr{}, false
	}
	return ip.Unmap().WithZone(""), true
}

func fromAllows(entries []fromEntry, remote net.Addr) bool {
	ip, ok := remoteIP(remote)
	if !ok {
		return false
	}
	text := ip.String()
	allowed := false
	for _, e := range entries {
		var hit bool
		if e.cidr {
			hit = e.prefix.Contains(ip)
		} else {
			hit = globMatch(e.glob, text)
		}
		if !hit {
			continue
		}
		if e.negate {
			return false
		}
		allowed = true
	}
	return allowed
}

func globMatch(pattern, s string) bool {
	px, sx := 0, 0
	star, mark := -1, 0
	for sx < len(s) {
		switch {
		case px < len(pattern) && (pattern[px] == '?' || pattern[px] == s[sx]):
			px++
			sx++
		case px < len(pattern) && pattern[px] == '*':
			star, mark = px, sx
			px++
		case star >= 0:
			px = star + 1
			mark++
			sx = mark
		default:
			return false
		}
	}
	for px < len(pattern) && pattern[px] == '*' {
		px++
	}
	return px == len(pattern)
}

func parseExpiry(v string) (time.Time, bool) {
	loc := time.Local
	if strings.HasSuffix(v, "Z") || strings.HasSuffix(v, "z") {
		loc, v = time.UTC, v[:len(v)-1]
	}
	var layout string
	switch len(v) {
	case 8:
		layout = "20060102"
	case 12:
		layout = "200601021504"
	case 14:
		layout = "20060102150405"
	default:
		return time.Time{}, false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return time.Time{}, false
		}
	}
	t, err := time.ParseInLocation(layout, v, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

const noCommandHook = "This server cannot run a forced command over TRP, so it refuses the key. Use SSH for this key."
