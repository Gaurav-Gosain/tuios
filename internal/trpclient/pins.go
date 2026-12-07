package trpclient

import (
	"bufio"
	"errors"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

// DefaultPort is the port of a tuios:// URI that names none.
const DefaultPort = 7878

// Target is a parsed tuios:// URI.
type Target struct {
	// Host and Port name the server.
	Host string
	Port int
	// Session is the session to attach, or empty for the default.
	Session string
	// Path is the rest of the URI after the session, for tuios cp.
	Path string
	// Pin is the pin the URI gives with ?pin=, or zero when it gives none.
	Pin transport.Pin
}

// Addr is the host:port of the server.
func (t Target) Addr() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

// IsURI reports whether s is a tuios:// URI.
func IsURI(s string) bool { return strings.HasPrefix(s, "tuios://") }

// ParseURI reads tuios://host[:port]/session[?pin=SHA256:...]. For tuios cp, the part after
// the host is a path: tuios://host/PATH names PATH in the home folder of the
// server user, and tuios://host//PATH the absolute path /PATH.
func ParseURI(s string) (Target, error) {
	if !IsURI(s) {
		return Target{}, errfmt.Errorf("%q is not a tuios:// URI", s)
	}
	u, err := url.Parse(s)
	if err != nil {
		return Target{}, errfmt.Errorf("%q is not a valid tuios:// URI: %w", s, err)
	}
	if u.User != nil || u.Fragment != "" {
		return Target{}, errfmt.Errorf("a tuios:// URI has only a host, a port, a session and a pin: %q", s)
	}
	t := Target{Host: u.Hostname(), Port: DefaultPort}
	if u.RawQuery != "" {
		q, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, "+", "%2B"))
		if err != nil || len(q) != 1 || len(q["pin"]) != 1 {
			return Target{}, errfmt.Errorf("a tuios:// URI takes only ?pin=SHA256:... after the session: %q", s)
		}
		pin, err := transport.ParsePin(q.Get("pin"))
		if err != nil {
			return Target{}, errfmt.Errorf("the pin in %q is not valid. A pin is SHA256: and 43 base64 characters, as 'tuios server pin' prints it", s)
		}
		t.Pin = pin
	}
	if t.Host == "" {
		return Target{}, errfmt.Errorf("%q names no host", s)
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return Target{}, errfmt.Errorf("%q has a port that is not valid", s)
		}
		t.Port = n
	}
	rest := strings.TrimPrefix(u.Path, "/")
	t.Path = rest
	if strings.HasPrefix(rest, "/") {
		t.Path = rest
	}
	t.Session = rest
	if strings.Contains(rest, "/") {
		t.Session = ""
	}
	return t, nil
}

const pinsName = "known_pins"

func pinsPath() string { return filepath.Join(trpinfo.Dir(), pinsName) }

// LookupPin returns the pin kept for addr.
func LookupPin(addr string) (transport.Pin, bool, error) {
	pins, err := readPins()
	if err != nil {
		return transport.Pin{}, false, err
	}
	p, ok := pins[addr]
	return p, ok, nil
}

// ErrPinChanged reports a pin for an address that already has another pin.
var ErrPinChanged = errors.New("the server has another key than the one kept for it")

// CheckPin refuses a pin for addr that is not the pin kept for it. A client
// calls it before it dials, so a pin in a link or on the command line never
// replaces a kept pin and never sends the client to another server.
func CheckPin(addr string, pin transport.Pin) error {
	old, ok, err := LookupPin(addr)
	if err != nil {
		return err
	}
	if ok && old != pin {
		return errfmt.Errorf("%w: %s keeps %s, and the address gives %s. Run 'tuios connect --forget %s' when you trust the new key", ErrPinChanged, addr, old, pin, addr)
	}
	return nil
}

// SavePin keeps pin for addr. It refuses to replace another pin: forget the
// old one first, after you check the new key.
func SavePin(addr string, pin transport.Pin) error {
	pins, err := readPins()
	if err != nil {
		return err
	}
	if old, ok := pins[addr]; ok {
		if old == pin {
			return nil
		}
		return errfmt.Errorf("%w: %s keeps %s, and the server now gives %s. Run 'tuios connect --forget %s' when you trust the new key", ErrPinChanged, addr, old, pin, addr)
	}
	pins[addr] = pin
	return writePins(pins)
}

// ForgetPin drops the pin kept for addr.
func ForgetPin(addr string) (bool, error) {
	pins, err := readPins()
	if err != nil {
		return false, err
	}
	if _, ok := pins[addr]; !ok {
		return false, nil
	}
	delete(pins, addr)
	return true, writePins(pins)
}

func readPins() (map[string]transport.Pin, error) {
	pins := map[string]transport.Pin{}
	f, err := os.Open(pinsPath())
	if errors.Is(err, os.ErrNotExist) {
		return pins, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		p, err := transport.ParsePin(fields[1])
		if err != nil {
			continue
		}
		pins[fields[0]] = p
	}
	return pins, sc.Err()
}

func writePins(pins map[string]transport.Pin) error {
	var b strings.Builder
	b.WriteString("# Pins of TRP servers: an address and the SHA-256 of the server key.\n")
	for _, addr := range slices.Sorted(maps.Keys(pins)) {
		b.WriteString(addr)
		b.WriteByte(' ')
		b.WriteString(pins[addr].String())
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(trpinfo.Dir(), 0o700); err != nil {
		return err
	}
	return atomicfile.WritePrivate(pinsPath(), []byte(b.String()), true)
}
