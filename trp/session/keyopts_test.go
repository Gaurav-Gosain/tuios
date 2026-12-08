package session

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// TestKeyOptionsBoundary is a security-boundary test of the authorized_keys
// options. Each row is a line for one key and a connection, and says whether
// TRP lets the key in and which option refuses it. A row that lets a key in
// that sshd would keep out, or that drops an option that limits the key, is
// the bug this test is for.
func TestKeyOptionsBoundary(t *testing.T) {
	key := newSigner(t)
	pub := keyLine(key, "phone")
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	v4 := &net.UDPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}
	v6 := &net.TCPAddr{IP: net.ParseIP("2001:db8::5"), Port: 4000}
	mapped := &net.UDPAddr{IP: net.ParseIP("::ffff:192.0.2.10"), Port: 4000}
	accept := func(cmd string) error {
		if cmd == "tuios stdio-proxy --as phone" {
			return nil
		}
		return errors.New("not the paired command")
	}
	type row struct {
		name    string
		line    string
		remote  net.Addr
		command func(string) error
		option  string
		noPTY   bool
		noFwd   bool
		cmd     string
	}
	rows := []row{
		{name: "no options", line: pub, remote: v4},
		{name: "forwarding options have no effect but no-port-forwarding", line: "no-agent-forwarding,no-port-forwarding,no-X11-forwarding,no-user-rc,no-touch-required " + pub, remote: v4, noFwd: true},
		{name: "forwarding options turned back on have no effect", line: "restrict,agent-forwarding,port-forwarding,x11-forwarding,user-rc " + pub, remote: v4, noPTY: true},
		{name: "a flag with a value", line: "port-forwarding=\"yes\" " + pub, remote: v4, option: "port-forwarding"},
		{name: "a negated flag with a value", line: "no-agent-forwarding=\"yes\" " + pub, remote: v4, option: "no-agent-forwarding"},
		{name: "restrict with a value", line: "restrict=\"x\" " + pub, remote: v4, option: "restrict"},
		{name: "permitopen", line: "permitopen=\"h:1\" " + pub, remote: v4, option: "permitopen"},
		{name: "permitopen with no value", line: "permitopen " + pub, remote: v4, option: "permitopen"},
		{name: "permitopen with a bad value", line: "permitopen=\"not a host:port\" " + pub, remote: v4, option: "permitopen"},
		{name: "permitlisten", line: "permitlisten=\"2\" " + pub, remote: v4, option: "permitlisten"},
		{name: "tunnel", line: "tunnel=\"0\" " + pub, remote: v4, option: "tunnel"},
		{name: "tunnel with no value", line: "tunnel " + pub, remote: v4, option: "tunnel"},
		{name: "restrict gives no pty and no forward", line: "restrict " + pub, remote: v4, noPTY: true, noFwd: true},
		{name: "no-port-forwarding", line: "no-port-forwarding " + pub, remote: v4, noFwd: true},
		{name: "port-forwarding after restrict", line: "restrict,port-forwarding " + pub, remote: v4, noPTY: true},
		{name: "no-pty", line: "no-pty " + pub, remote: v4, noPTY: true},
		{name: "pty after restrict", line: "restrict,pty " + pub, remote: v4, noFwd: true},
		{name: "no-pty after pty", line: "pty,no-pty " + pub, remote: v4, noPTY: true},
		{name: "option names in any case", line: "NO-PTY " + pub, remote: v4, noPTY: true},
		{name: "unknown option", line: "frobnicate " + pub, remote: v4, option: "frobnicate"},
		{name: "environment", line: "environment=\"A=b\" " + pub, remote: v4, option: "environment"},
		{name: "principals", line: "principals=\"a\" " + pub, remote: v4, option: "principals"},
		{name: "cert-authority", line: "cert-authority " + pub, remote: v4, option: "cert-authority"},
		{name: "verify-required", line: "verify-required " + pub, remote: v4, option: "verify-required"},
		{name: "no-pty with a value", line: "no-pty=\"x\" " + pub, remote: v4, option: "no-pty"},
		{name: "command without a hook", line: "command=\"tuios stdio-proxy --as phone\" " + pub, remote: v4, option: "command"},
		{name: "command the hook accepts", line: "command=\"tuios stdio-proxy --as phone\",restrict " + pub, remote: v4, command: accept, noPTY: true, noFwd: true, cmd: "tuios stdio-proxy --as phone"},
		{name: "command in upper case", line: "COMMAND=\"tuios stdio-proxy --as phone\" " + pub, remote: v4, command: accept, cmd: "tuios stdio-proxy --as phone"},
		{name: "command the hook refuses", line: "command=\"/bin/sh\" " + pub, remote: v4, command: accept, option: "command"},
		{name: "escaped quote reaches the hook", line: "command=\"tuios stdio-proxy --as phone\\\";sh\" " + pub, remote: v4, command: accept, option: "command"},
		{name: "two commands", line: "command=\"tuios stdio-proxy --as phone\",command=\"sh\" " + pub, remote: v4, command: accept, option: "command"},
		{name: "empty command", line: "command=\"\" " + pub, remote: v4, command: accept, option: "command"},
		{name: "from an address in the list", line: "from=\"192.0.2.10\" " + pub, remote: v4},
		{name: "from a wildcard", line: "from=\"192.0.2.*\" " + pub, remote: v4},
		{name: "from a ? wildcard", line: "from=\"192.0.2.1?\" " + pub, remote: v4},
		{name: "from a CIDR", line: "from=\"192.0.2.0/24\" " + pub, remote: v4},
		{name: "from a v6 CIDR", line: "from=\"2001:db8::/32\" " + pub, remote: v6},
		{name: "from a v4 list on a mapped address", line: "from=\"192.0.2.0/24\" " + pub, remote: mapped},
		{name: "from an address not in the list", line: "from=\"198.51.100.1\" " + pub, remote: v4, option: "from"},
		{name: "from a negated match", line: "from=\"192.0.2.0/24,!192.0.2.10\" " + pub, remote: v4, option: "from"},
		{name: "from a negated match first", line: "from=\"!192.0.2.*,*\" " + pub, remote: v4, option: "from"},
		{name: "from a host name", line: "from=\"phone.example.com\" " + pub, remote: v4, option: "from"},
		{name: "from a CIDR with host bits", line: "from=\"192.0.2.10/24\" " + pub, remote: v4, option: "from"},
		{name: "from a bad CIDR", line: "from=\"192.0.2.0/99\" " + pub, remote: v4, option: "from"},
		{name: "from an empty entry", line: "from=\"192.0.2.10,\" " + pub, remote: v4, option: "from"},
		{name: "from with no address", line: "from=\"*\" " + pub, remote: nil, option: "from"},
		{name: "from twice", line: "from=\"198.51.100.0/24\",from=\"192.0.2.10\" " + pub, remote: v4, option: "from"},
		{name: "from with a space after a comma", line: "from=\"198.51.100.0/24, 192.0.2.10\" " + pub, remote: v4, option: "from"},
		{name: "from with a space at the end", line: "from=\"192.0.2.10 \" " + pub, remote: v4, option: "from"},
		{name: "from a negated host name", line: "from=\"!evil.example.com,192.0.2.0/24\" " + pub, remote: v4, option: "from"},
		{name: "from a negated wildcard", line: "from=\"!198.51.100.*,192.0.2.0/24\" " + pub, remote: v4, option: "from"},
		{name: "from a negated address in a long v6 form", line: "from=\"2001:db8::/32,!2001:db8:0:0:0:0:0:5\" " + pub, remote: v6, option: "from"},
		{name: "from an address in a long v6 form", line: "from=\"2001:DB8:0::5\" " + pub, remote: v6},
		{name: "from a negated v4 address with a leading zero", line: "from=\"192.0.2.0/24,!192.0.2.010\" " + pub, remote: v4, option: "from"},
		{name: "expiry in the future", line: "expiry-time=\"20261207Z\" " + pub, remote: v4},
		{name: "expiry in the past", line: "expiry-time=\"202612061159Z\" " + pub, remote: v4, option: "expiry-time"},
		{name: "expiry at this second", line: "expiry-time=\"20261206120000Z\" " + pub, remote: v4, option: "expiry-time"},
		{name: "expiry not a date", line: "expiry-time=\"tomorrow\" " + pub, remote: v4, option: "expiry-time"},
		{name: "expiry, the earlier wins", line: "expiry-time=\"20300101Z\",expiry-time=\"20200101Z\" " + pub, remote: v4, option: "expiry-time"},
		{name: "a value with no quotes", line: "from=192.0.2.10 " + pub, remote: v4, option: "from"}}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			a := authorizedFile(t, r.line)
			a.Command = r.command
			a.now = func() time.Time { return at }
			p, err := a.Authorize(key.PublicKey(), r.remote)
			if r.option == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if p.NoPTY != r.noPTY || p.NoPortForwarding != r.noFwd || p.Command != r.cmd {
					t.Fatalf("principal = %+v, want noPTY %v, no forward %v and command %q", p, r.noPTY, r.noFwd, r.cmd)
				}
				return
			}
			var oe *KeyOptionError
			if !errors.As(err, &oe) || oe.Option != r.option {
				t.Fatalf("got %+v, %v, want a refusal by %s", p, err, r.option)
			}
			if !errors.Is(err, ErrNotAuthorized) || !strings.Contains(err.Error(), r.option) {
				t.Fatalf("the error %q does not name %s or match ErrNotAuthorized", err, r.option)
			}
		})
	}
}

// TestKeyOptionsFirstPassingLine checks the order of lines for one key: the
// first line whose options pass wins, as in sshd, and a refused line names
// its option only when no line passes.
func TestKeyOptionsFirstPassingLine(t *testing.T) {
	key := newSigner(t)
	pub := keyLine(key, "k")
	v4 := &net.UDPAddr{IP: net.ParseIP("192.0.2.10"), Port: 1}
	a := authorizedFile(t, "from=\"198.51.100.1\" "+pub, "no-pty "+pub, pub)
	p, err := a.Authorize(key.PublicKey(), v4)
	if err != nil || !p.NoPTY {
		t.Fatalf("got %+v, %v: want the no-pty line, the first that passes", p, err)
	}
	a = authorizedFile(t, "environment=\"A=b\" "+pub, "from=\"198.51.100.1\" "+pub)
	_, err = a.Authorize(key.PublicKey(), v4)
	var oe *KeyOptionError
	if !errors.As(err, &oe) || oe.Option != "environment" {
		t.Fatalf("got %v: want the refusal of the first line", err)
	}
}
