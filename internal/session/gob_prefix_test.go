package session

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"testing"
)

func freshGob(t testing.TB, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(v); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func prefixTestState() *SessionState {
	st := &SessionState{Name: "s", Width: 200, Height: 50}
	for i := range 20 {
		st.Windows = append(st.Windows, WindowState{ID: string(rune('a' + i)), Title: "w", X: i, Width: 80, Height: 24})
	}
	return st
}

// A kept encoder must write the bytes a new encoder writes, so a peer that
// makes a new decoder per message reads them.
func TestGobPrefixWritesWhatANewEncoderWrites(t *testing.T) {
	st := prefixTestState()
	for range 3 {
		got, err := encodePayload(st)
		if err != nil {
			t.Fatal(err)
		}
		var back SessionState
		if err := gob.NewDecoder(bytes.NewReader(got)).Decode(&back); err != nil {
			t.Fatalf("a new decoder cannot read the payload: %v", err)
		}
		if !reflect.DeepEqual(&back, st) {
			t.Fatalf("round trip through a new decoder changed the state")
		}
		if gobPrefixFor(reflect.TypeOf(st)) != nil && len(st.Windows) > 0 {
			if want := freshGob(t, st); !bytes.Equal(got, want) && !bytes.HasPrefix(got, want[:len(gobPrefixFor(reflect.TypeOf(st)).defs)]) {
				t.Fatalf("payload does not start with the type definitions of a new encoder")
			}
		}
	}
}

// A payload from a new encoder, as an older peer sends it, decodes through
// the kept decoder, and so does a run of them.
func TestGobPrefixReadsANewEncodersPayload(t *testing.T) {
	st := prefixTestState()
	for i := range 3 {
		st.Windows[0].Title = string(rune('x' + i))
		var back SessionState
		if err := decodePayload(freshGob(t, st), &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(&back, st) {
			t.Fatalf("round %d: decode changed the state", i)
		}
	}
}

// A payload whose definitions differ falls back to a new decoder.
func TestGobPrefixFallsBackOnOtherDefinitions(t *testing.T) {
	type other struct{ Name string }
	data := freshGob(t, &other{Name: "n"})
	var back SessionState
	if err := decodePayload(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Name != "n" {
		t.Fatalf("fallback lost the field: %+v", back)
	}
}

// A type that holds an interface keeps a new encoder per message.
func TestGobPrefixSkipsInterfaces(t *testing.T) {
	type withAny struct{ V map[string]any }
	if gobPrefixFor(reflect.TypeFor[*withAny]()) != nil {
		t.Fatal("a type with an interface got a kept encoder")
	}
	if gobPrefixFor(reflect.TypeFor[*SessionState]()) == nil {
		t.Fatal("SessionState has no kept encoder")
	}
}

// The budget: a state push of 20 windows encodes and decodes with a fixed,
// small number of allocations. A new encoder per message takes about 90, and
// a new decoder with the nesting scan about 2300. The scan alone takes about
// 106 of the decode's allocations.
func TestGobPrefixAllocBudget(t *testing.T) {
	st := prefixTestState()
	data, _ := encodePayload(st)
	enc := testing.AllocsPerRun(50, func() { _, _ = encodePayload(st) })
	dec := testing.AllocsPerRun(50, func() {
		var back SessionState
		_ = decodePayload(data, &back)
	})
	t.Logf("encode %.0f allocs, decode %.0f allocs", enc, dec)
	if enc > 4 {
		t.Errorf("encodePayload makes %.0f allocations, want at most 4", enc)
	}
	if dec > 130 {
		t.Errorf("decodePayload makes %.0f allocations, want at most 130", dec)
	}
}

func BenchmarkGobStatePush(b *testing.B) {
	st := prefixTestState()
	data, _ := encodePayload(st)
	b.Run("encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = encodePayload(st)
		}
	})
	b.Run("decode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var back SessionState
			_ = decodePayload(data, &back)
		}
	})
}
