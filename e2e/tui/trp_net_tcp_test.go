package tuie2e

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var tcpPeer = regexp.MustCompile("resumed session from " + regexp.QuoteMeta(netNear) + ":([0-9]+),.*over tcp")

// TestTRPSilentTCPLinkOpensAgain drops the packets of the direct TCP connection
// alone, as a router that forgot it does, while no relay runs. The client must
// open a new direct connection within seconds, and each line typed into the
// silence must run once.
func TestTRPSilentTCPLinkOpensAgain(t *testing.T) {
	testTRPSilentTCP(t, false)
}

// TestTRPRelayTakesOverASilentTCPLink is the end of
// TestTRPRelayBetweenTwoNetworks on a network that blocks UDP. The direct link
// must then use TCP. The route closes with no reset, so nothing tells the client
// that the link is dead. The relay must carry the link again within seconds, and
// each line typed into the silence must run once.
func TestTRPRelayTakesOverASilentTCPLink(t *testing.T) {
	testTRPSilentTCP(t, true)
}

func testTRPSilentTCP(t *testing.T, relayed bool) {
	t.Helper()
	r := newTRPNetRig(t, false)
	r.route(false)
	r.weather("delay 20ms loss 1%")
	r.startNear()
	viaRelay := "far: the link goes through the relay " + netRelay + ":" + strconv.Itoa(r.relayPort)
	r.waitHosts("the link never came up through the relay", viaRelay, 60*time.Second)
	term := r.attach()
	r.types(term, "FIRST")
	drops := func() int { h, _ := farHost(t, r.nearBase, r.env); return h.Drops }
	before := drops()

	r.route(true)
	r.sh(r.hub, "nft insert rule ip fw through ip saddr 10.9.1.0/24 ip daddr 10.9.2.0/24 meta l4proto udp drop")
	r.step("the route opens for TCP only")
	r.waitHosts("the link never moved to a direct connection", "far: the link is direct.", 90*time.Second)
	peer := tcpPeer.FindStringSubmatch(trpReadLog(r.serverLog))
	if peer == nil {
		t.Fatalf("the direct link does not use TCP, so the test proves nothing:\n%s", trpReadLog(r.serverLog))
	}
	r.types(term, "DIRECT")

	typed := filepath.Join(r.farBase, "typed")
	back := viaRelay
	if relayed {
		r.route(false)
		r.step("the route closes")
	} else {
		back = "far: the link is direct."
		r.stopRelay(syscall.SIGKILL)
		r.sh(r.hub, "nft insert rule ip fw through tcp sport "+peer[1]+" drop; nft insert rule ip fw through tcp dport "+peer[1]+" drop")
		r.step("the relay is killed, and the packets of the TCP connection from port %s are dropped", peer[1])
	}
	start := time.Now()
	for _, line := range []string{"1", "2", "3"} {
		if err := term.SendKeys("echo " + line + " >>" + typed + "\r"); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "the lines typed into the silence did not all run once and in order", scaled(30*time.Second), func() (bool, string) {
		got := strings.Join(numberedLine.FindAllString(trpReadLog(typed), -1), " ")
		return got == "1 2 3", got
	})
	took := time.Since(start)
	r.step("the typed lines ran after %s", took.Round(10*time.Millisecond))
	if took > scaled(8*time.Second) {
		t.Errorf("ASSERTION: the shell stood still for %s when the TCP link went silent, want at most 8s", took)
	}
	r.waitHosts("the link never came back", back, 90*time.Second)
	if got := drops(); got != before {
		t.Errorf("ASSERTION: the link dropped %d times, want a move without a break", got-before)
	}
	alive(t, term, "after the TCP link went silent")
}
