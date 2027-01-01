package session

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"reflect"
	"runtime"
	"sync"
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

func extraTypeDefs(t testing.TB, i int) []byte {
	t.Helper()
	typ := reflect.StructOf([]reflect.StructField{
		{Name: fmt.Sprintf("F%d", i), Type: reflect.TypeFor[[]map[string][]int64]()},
		{Name: fmt.Sprintf("G%d", i), Type: reflect.TypeFor[string]()},
	})
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	zero := reflect.New(typ).Interface()
	if err := enc.Encode(zero); err != nil {
		t.Fatal(err)
	}
	first := bytes.Clone(buf.Bytes())
	buf.Reset()
	if err := enc.Encode(zero); err != nil {
		t.Fatal(err)
	}
	return first[:len(first)-buf.Len()]
}

// A peer that puts type definitions of its own between the kept ones and
// the value must not grow the kept decoder: each such payload goes through
// a new decoder, and the heap stays flat over thousands of them.
func TestGobPrefixPeerTypesKeepMemoryFlat(t *testing.T) {
	st := prefixTestState()
	gp := gobPrefixFor(reflect.TypeOf(st))
	if gp == nil {
		t.Fatal("SessionState has no kept decoder")
	}
	value := bytes.Clone(gp.first[len(gp.defs):])
	const n = 3000
	payloads := make([][]byte, n)
	for i := range payloads {
		p := append(bytes.Clone(gp.defs), extraTypeDefs(t, i)...)
		payloads[i] = append(p, value...)
	}
	heap := func() uint64 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	var back SessionState
	_ = decodePayload(payloads[0], &back)
	before := heap()
	for _, p := range payloads {
		if gp.decode(p, &back) != errGobPrefixMiss {
			t.Fatal("the kept decoder took a payload with extra type definitions")
		}
		back = SessionState{}
		if err := decodePayload(p, &back); err != nil {
			t.Fatalf("a payload a new decoder reads failed: %v", err)
		}
	}
	grew := int64(heap()) - int64(before)
	t.Logf("heap grew %d bytes over %d payloads with new type definitions", grew, n)
	if grew > 256<<10 {
		t.Fatalf("heap grew %d bytes over %d payloads, want under 256 KiB", grew, n)
	}
	if err := decodePayload(gp.first, &back); err != nil {
		t.Fatalf("the kept decoder no longer reads our own payload: %v", err)
	}
}

func TestGobPrefixLazyInitAndOneShotSkip(t *testing.T) {
	type value struct{ N int }
	typ := reflect.TypeFor[*value]()
	enc := newGobPrefix(typ)
	if !enc.ensureEnc() || enc.dec != nil {
		t.Fatal("unexpected encoder state")
	}
	raw, err := enc.encode(&value{N: 7})
	if err != nil {
		t.Fatal(err)
	}
	dec := newGobPrefix(typ)
	var got value
	if err := dec.decode(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.N != 7 || dec.encInit || dec.dec != nil {
		t.Fatal("unexpected decoder state")
	}
	att := &AttachedPayload{SessionName: "s1"}
	if !skipGobPrefix(att) {
		t.Fatal("cached the attach payload")
	}
	var old AttachedPayload
	if err := decodePayload(freshGob(t, att), &old); err != nil || old.SessionName != "s1" {
		t.Fatalf("attach decode failed: %v", err)
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for range 50 {
				if i%2 == 0 {
					if !dec.ensureEnc() {
						t.Error("encoder unavailable")
						return
					}
					data, err := dec.encode(&value{N: 7})
					if err != nil || !bytes.Equal(raw, data) {
						t.Error("encoder changed the payload")
						return
					}
				} else {
					var dst value
					if err := dec.decode(raw, &dst); err != nil || dst.N != 7 {
						t.Errorf("decode failed: %v", err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
}

func TestGobPrefixTableIsBounded(t *testing.T) {
	if gobPrefixKinds.Load() > gobPrefixMaxTypes {
		t.Fatalf("%d kept types, want at most %d", gobPrefixKinds.Load(), gobPrefixMaxTypes)
	}
	for i := range 2 * gobPrefixMaxTypes {
		typ := reflect.PointerTo(reflect.StructOf([]reflect.StructField{{Name: fmt.Sprintf("B%d", i), Type: reflect.TypeFor[int]()}}))
		gobPrefixFor(typ)
		t.Cleanup(func() {
			if _, kept := gobPrefixes.LoadAndDelete(typ); kept {
				gobPrefixKinds.Add(-1)
			}
		})
	}
	if got := gobPrefixKinds.Load(); got > gobPrefixMaxTypes {
		t.Fatalf("%d kept types after asking for %d, want at most %d", got, 2*gobPrefixMaxTypes, gobPrefixMaxTypes)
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
