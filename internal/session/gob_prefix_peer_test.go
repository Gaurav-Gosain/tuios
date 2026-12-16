package session

import (
	"bytes"
	"encoding/gob"
	"os"
	"os/exec"
	"reflect"
	"testing"
)

const gobPeerEnv = "TUIOS_TEST_GOB_PEER_OUT"

func gobPeerFrame(i int) *PTYFramePayload {
	return &PTYFramePayload{PTYID: "p", State: &TerminalState{Seq: int64(i), Width: 80, Height: 24, CursorX: i % 80}}
}

func gobPeerPayloads(t *testing.T) [][]byte {
	t.Helper()
	if out := os.Getenv(gobPeerEnv); out != "" {
		return nil
	}
	out := t.TempDir() + "/frames"
	cmd := exec.Command(os.Args[0], "-test.run=^TestGobPrefixLearnsPeerDefinitions$")
	cmd.Env = append(os.Environ(), gobPeerEnv+"="+out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("peer process: %v\n%s", err, b)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&frames); err != nil {
		t.Fatal(err)
	}
	return frames
}

func writeGobPeerPayloads(t *testing.T, out string) {
	if _, err := encodePayload(&StateSyncPayload{State: prefixTestState()}); err != nil {
		t.Fatal(err)
	}
	if _, err := encodePayload(&TerminalStatePayload{PTYID: "q", State: &TerminalState{Width: 1}}); err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	for i := range 3 {
		data, err := encodePayload(gobPeerFrame(i))
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, data)
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(frames); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A frame from another process carries type ids of that process. The kept
// decoder learns the peer's definitions from the first frame and reads every
// later frame without a new gob decoder.
func TestGobPrefixLearnsPeerDefinitions(t *testing.T) {
	if out := os.Getenv(gobPeerEnv); out != "" {
		writeGobPeerPayloads(t, out)
		return
	}
	frames := gobPeerPayloads(t)
	gp := gobPrefixFor(reflect.TypeFor[*PTYFramePayload]())
	if gp == nil {
		t.Fatal("PTYFramePayload has no kept decoder")
	}
	if bytes.HasPrefix(frames[0], gp.defs) {
		t.Skip("the peer process numbered the types as this one did")
	}
	for i, data := range frames {
		var got PTYFramePayload
		if err := decodePayload(data, &got); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if !reflect.DeepEqual(&got, gobPeerFrame(i)) {
			t.Fatalf("frame %d decoded as %+v", i, got.State)
		}
	}
	var got PTYFramePayload
	if err := gp.decode(frames[2], &got); err != nil {
		t.Fatalf("a frame with learned definitions missed the kept decoder: %v", err)
	}
	allocs := testing.AllocsPerRun(50, func() {
		var p PTYFramePayload
		_ = decodePayload(frames[1], &p)
	})
	fresh := testing.AllocsPerRun(50, func() {
		var p PTYFramePayload
		_ = gob.NewDecoder(bytes.NewReader(frames[1])).Decode(&p)
	})
	t.Logf("peer frame decode: %.0f allocations, %.0f with a new decoder", allocs, fresh)
	if allocs > 10 || allocs*2 > fresh {
		t.Fatalf("peer frame decode takes %.0f allocations, a new decoder %.0f: want a learned decoder", allocs, fresh)
	}
}

// Learned definitions are bounded: a peer that sends new definitions every
// time replaces old decoders and never grows the table.
func TestGobPrefixPeerTableIsBounded(t *testing.T) {
	gp := gobPrefixFor(reflect.TypeFor[*PTYFramePayload]())
	for i := range 3 * gobPeerMax {
		defs := extraTypeDefs(t, 1000+i)
		data := append(defs, freshGob(t, gobPeerFrame(i))...)
		var got PTYFramePayload
		_ = decodePayload(data, &got)
	}
	n := 0
	for _, p := range gp.peers {
		if p != nil {
			n++
		}
	}
	if n > gobPeerMax {
		t.Fatalf("%d learned decoders, want at most %d", n, gobPeerMax)
	}
}
