package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

func testBackend(t *testing.T, list ...saved) *backend {
	t.Helper()
	dir := t.TempDir()
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machines.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := newBackend(dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, c := range b.conns {
			c.stop()
		}
	})
	return b
}

func names(t *testing.T, b *backend) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(b.dir, "machines.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []saved
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range list {
		out = append(out, m.Name)
	}
	return out
}

const (
	keyA = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAA"
	keyB = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBBB"
)

// TestPairingTheSameMachineAgain: the host key says which machine it is. The
// same one takes the place of its old entry, also under a new name. Another
// one with the same name gets a name of its own.
func TestPairingTheSameMachineAgain(t *testing.T) {
	b := testBackend(t, saved{Name: "me", Addr: "127.0.0.1:1", HostKey: keyA, TRPAddr: "127.0.0.1:2", TRPPin: "SHA256:x"})
	m, was := b.add(saved{Name: "studio", Addr: "127.0.0.1:3", HostKey: keyA})
	if m.Name != "studio" || was != "me" || m.TRPPin != "SHA256:x" {
		t.Fatalf("paired as %q, was %q, pin %q", m.Name, was, m.TRPPin)
	}
	m, was = b.add(saved{Name: "studio", Addr: "127.0.0.1:4", HostKey: keyB})
	if m.Name != "studio-2" || was != "" {
		t.Fatalf("another machine paired as %q, was %q", m.Name, was)
	}
	if got := names(t, b); !slices.Equal(got, []string{"studio", "studio-2"}) {
		t.Fatalf("saved machines: %q", got)
	}
	m, was = b.add(saved{Name: "studio-2", Addr: "127.0.0.1:4", HostKey: keyA + "C"})
	if m.Name != "studio-2" || was != "studio-2" || len(names(t, b)) != 2 {
		t.Fatalf("a machine with a new host key paired as %q, was %q: %q", m.Name, was, names(t, b))
	}
}

// TestAnAddressOfAKnownMachine: a typed address of a machine that is in the
// list joins that machine.
func TestAnAddressOfAKnownMachine(t *testing.T) {
	b := testBackend(t, saved{Name: "studio", Addr: "studio.invalid:22", HostKey: keyA})
	m := b.known(saved{Name: "192.0.2.7", Addr: "192.0.2.7:22", User: "me", HostKey: keyA})
	if want := []string{"192.0.2.7:22", "studio.invalid:22"}; m.Name != "studio" || !slices.Equal(m.sshAddrs(), want) {
		t.Fatalf("joined as %q with %q", m.Name, m.sshAddrs())
	}
}

// TestAnAddressThatFailsSavesNothing: the list keeps only machines that
// connected.
func TestAnAddressThatFailsSavesNothing(t *testing.T) {
	b := testBackend(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := b.Add(ctx, addr, "me"); err == nil {
		t.Fatal("no error")
	}
	if n := len(b.Snapshot().Machines); n != 0 {
		t.Fatalf("%d machines in the list", n)
	}
	if left, _ := filepath.Glob(filepath.Join(b.dir, "adding-*")); len(left) != 0 {
		t.Fatalf("files left: %q", left)
	}
}

// TestPairErrorsSayWhatToDo: each refusal of a computer gets its own words.
func TestPairErrorsSayWhatToDo(t *testing.T) {
	l := pairclient.Link{Machine: "studio", PairAddrs: []string{"192.0.2.7:1"}}
	for _, tc := range []struct {
		err   error
		fault phone.PairFault
	}{
		{&pairclient.Error{Status: 410, Text: "This code is used or too old. Run tuios pair again."}, phone.PairUsed},
		{&pairclient.Error{Status: 403, Text: "The person at the computer did not accept the key."}, phone.PairRejected},
		{&pairclient.Error{Status: 409, Text: "This key is in the authorized keys file already."}, phone.PairFailed},
		{context.DeadlineExceeded, phone.PairUnreachable},
	} {
		f, ok := errors.AsType[*phone.PairError](pairError(l, tc.err))
		if !ok || f.Fault != tc.fault || f.Next == "" || f.Machine != "studio" {
			t.Errorf("%v gives %+v", tc.err, f)
		}
	}
	if err := pairError(l, &pairclient.Error{Status: 409, Text: "The name phone is in use on this computer. Give the phone another name."}); !errors.Is(err, phone.ErrNameInUse) {
		t.Errorf("a name in use gives %v", err)
	}
}
