package tuie2e

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

// TestPairClientPairsWithTuiosPair runs the phone's side of the pairing
// (internal/pairclient) against a real tuios pair: a link with a wrong
// token is refused and leaves the code good, then the real link pairs and
// the answer holds the host key of the code, the user and the forced
// command.
func TestPairClientPairsWithTuiosPair(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	needTools(t, "ssh-keygen")
	base := t.TempDir()
	keys := filepath.Join(base, "keys")
	mustMkdir(keys)
	_, hostLine := keygen(t, keys, "host", "-t", "ed25519")
	_, phoneLine := keygen(t, keys, "phone", "-t", "ed25519")
	ak := filepath.Join(base, "sshdir", "authorized_keys")
	run := startPair(t, base, nil,
		"--yes", "--authorized-keys", ak, "--listen", "127.0.0.1:0",
		"--host-key", filepath.Join(keys, "host.pub"), "--advertise-ssh", "127.0.0.1:2222",
		"--allow", "list,mail,respond", "--timeout", "2m")
	ph := run.phone(t)
	var tr transcript
	tr.add("link: %s", ph.link)

	forged := strings.Replace(ph.link.String(), "&t=", "&t=AAAAAAAAAAAAAAAAAAAAAA", 1)
	bad, err := pairclient.Parse(forged)
	if err != nil {
		t.Fatalf("parse the forged link: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = bad.Pair(ctx, "phone", phoneLine)
	tr.add("wrong token: %v", err)
	if pe, ok := errors.AsType[*pairclient.Error](err); !ok || pe.Status != 403 {
		t.Fatalf("ASSERTION: a link with a wrong token gave %v, want the computer's 403 refusal", err)
	}

	link, err := pairclient.Parse(ph.link.String())
	if err != nil {
		t.Fatalf("ASSERTION: parse the real link: %v", err)
	}
	res, err := link.Pair(ctx, "phone", phoneLine)
	tr.add("pair: %+v %v", res, err)
	if err != nil {
		t.Fatalf("ASSERTION: the real link did not pair: %v\nstderr:\n%s", err, run.stderr)
	}
	if res.Device != "phone" || !strings.HasSuffix(res.Command, " stdio-proxy --as phone") || res.User == "" {
		t.Errorf("ASSERTION: result %+v, want device phone, a user and the forced command", res)
	}
	if res.HostKey != keyBody(hostLine) {
		t.Errorf("ASSERTION: host key %q, want %q", res.HostKey, keyBody(hostLine))
	}
	if res.Check != link.Check(phoneLine) || len(res.Check) != 6 {
		t.Errorf("ASSERTION: check code %q, the link computes %q", res.Check, link.Check(phoneLine))
	}
	if len(res.SSH) != 1 || res.SSH[0] != "127.0.0.1:2222" {
		t.Errorf("ASSERTION: ssh addresses %v, want the advertised one", res.SSH)
	}
	tr.save(t, "pair-client.txt")
}

// TestPairClientRefusesAnotherHostKey pairs with a code whose fingerprint
// names another host key: the client must refuse the answer, since a
// machine that did not show the code may have answered.
func TestPairClientRefusesAnotherHostKey(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	needTools(t, "ssh-keygen")
	base := t.TempDir()
	keys := filepath.Join(base, "keys")
	mustMkdir(keys)
	keygen(t, keys, "host", "-t", "ed25519")
	_, phoneLine := keygen(t, keys, "phone", "-t", "ed25519")
	run := startPair(t, base, nil,
		"--yes", "--authorized-keys", filepath.Join(base, "sshdir", "authorized_keys"), "--listen", "127.0.0.1:0",
		"--host-key", filepath.Join(keys, "host.pub"), "--advertise-ssh", "127.0.0.1:2222", "--timeout", "2m")
	ph := run.phone(t)
	other := *ph.link
	q := other.Query()
	q.Set("fp", "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	other.RawQuery = q.Encode()
	link, err := pairclient.Parse(other.String())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if link.Fingerprint == ph.link.Query().Get("fp") {
		t.Fatalf("the test link still names the computer's own host key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = link.Pair(ctx, "phone", phoneLine)
	if err == nil || !strings.Contains(err.Error(), "host key does not match") {
		t.Fatalf("ASSERTION: a host key that is not the code's gave %v, want a refusal", err)
	}
}
