package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestSettingsTestsATRPHost: the test in Settings tries the address of a TRP
// host. Nothing answers there, so the report gives that reason.
func TestSettingsTestsATRPHost(t *testing.T) {
	msg := hostTestCmd([]federation.Host{{Name: "far", Addr: "me@127.0.0.1", Transport: federation.TransportTRP, ConnectTimeout: 300 * time.Millisecond}})()
	r := msg.(HostTestDoneMsg).Reports
	if len(r) != 1 || r[0].Reason == "" || strings.Contains(r[0].Reason, "This build") {
		t.Fatalf("the report is %+v", r)
	}
}
