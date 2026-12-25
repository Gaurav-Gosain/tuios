package dial

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestADroppedLinkIsConnecting: a link that dropped connects again by itself, so
// it is not down before an attempt fails.
func TestADroppedLinkIsConnecting(t *testing.T) {
	for _, c := range []struct {
		status federation.Status
		reason string
		want   daemonclient.TransportState
		text   string
	}{
		{federation.StatusConnecting, "", daemonclient.TransportConnecting, "Connecting"},
		{federation.StatusReconnecting, "The link to the host closed.", daemonclient.TransportConnecting, "The link to the host closed."},
		{federation.StatusUnreachable, "The host did not answer.", daemonclient.TransportDown, "The host did not answer."},
		{federation.StatusNoDaemon, "", daemonclient.TransportDown, "no_daemon"},
	} {
		st := statusOf("studio", federation.HostReport{Status: c.status, Reason: c.reason})
		if st.State != c.want || st.Text != c.text {
			t.Errorf("%s: %+v", c.status, st)
		}
	}
}
