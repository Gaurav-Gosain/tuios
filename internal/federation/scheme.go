package federation

import (
	"context"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

var schemeDialers sync.Map

// RegisterSchemeDialer makes the links of every host whose address starts
// with SCHEME:// dial with d, in place of ssh. The tuios binary registers the
// tuios scheme for hosts that it reaches over TRP.
func RegisterSchemeDialer(scheme string, d Dialer) { schemeDialers.Store(scheme, d) }

// AddrScheme is the URI scheme of a host address, such as "tuios" for
// tuios://buildbox:7878, or "" for an address that ssh reads.
func AddrScheme(addr string) string {
	scheme, _, ok := strings.Cut(addr, "://")
	if !ok || scheme == "" || strings.ContainsAny(scheme, "@:/ ") {
		return ""
	}
	return scheme
}

// UsesSSH reports whether the links of h run over ssh. A host with a URI
// address, such as tuios://, does not, and a command that runs ssh against
// it refuses.
func (h Host) UsesSSH() bool { return AddrScheme(h.Addr) == "" }

// RequireSSH refuses h when its links do not run over ssh. what names the
// command that needs ssh, such as "tuios hosts sync".
func (h Host) RequireSSH(what string) error {
	if h.UsesSSH() {
		return nil
	}
	return errfmt.Errorf("%s needs ssh, and host %s is reached at %s, over TRP. Add the machine again with an ssh address for it", what, h.Name, h.Addr)
}

func schemeDial(ctx context.Context, h Host) (Transport, bool, error) {
	scheme := AddrScheme(h.Addr)
	if scheme == "" {
		return nil, false, nil
	}
	d, ok := schemeDialers.Load(scheme)
	if !ok {
		return nil, true, errfmt.Errorf("this build of tuios cannot reach a host at %s", h.Addr)
	}
	t, err := d.(Dialer)(ctx, h)
	return t, true, err
}
