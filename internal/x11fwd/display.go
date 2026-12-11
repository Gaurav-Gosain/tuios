package x11fwd

import (
	"errors"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// Target is where a display string says the X server listens.
type Target struct {
	// Network is "unix" or "tcp".
	Network string
	// Addr is the socket path or host:port.
	Addr string
	// Number is the display number, as Xauthority entries name it.
	Number   string
	abstract string
}

// ParseDisplay reads a DISPLAY value: ":0", ":0.0", "unix:0", "host:10.0",
// "[::1]:10", or a socket path with a display number, as XQuartz sets on
// macOS ("/private/tmp/com.apple.launchd.x/org.xquartz:0").
func ParseDisplay(s string) (Target, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Target{}, errors.New("DISPLAY is empty")
	}
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return Target{}, errfmt.Errorf("DISPLAY %q has no display number", s)
	}
	host, rest := s[:i], s[i+1:]
	num, _, _ := strings.Cut(rest, ".")
	if _, err := strconv.ParseUint(num, 10, 16); err != nil {
		return Target{}, errfmt.Errorf("DISPLAY %q has no display number", s)
	}
	switch {
	case strings.HasPrefix(host, "/"):
		return Target{Network: "unix", Addr: host + ":" + num, Number: num}, nil
	case host == "" || host == "unix":
		path := "/tmp/.X11-unix/X" + num
		t := Target{Network: "unix", Addr: path, Number: num}
		if runtime.GOOS == "linux" {
			t.abstract = "@" + path
		}
		return t, nil
	default:
		n, _ := strconv.Atoi(num)
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		return Target{Network: "tcp", Addr: net.JoinHostPort(host, strconv.Itoa(6000+n)), Number: num}, nil
	}
}

const dialTimeout = 5 * time.Second

// Dial connects to the X server.
func (t Target) Dial() (net.Conn, error) {
	if t.abstract != "" {
		if c, err := net.DialTimeout("unix", t.abstract, dialTimeout); err == nil {
			return c, nil
		}
	}
	return net.DialTimeout(t.Network, t.Addr, dialTimeout)
}
