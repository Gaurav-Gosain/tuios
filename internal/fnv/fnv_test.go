package fnv

import (
	"fmt"
	"testing"
)

func TestMixChangesHash(t *testing.T) {
	base := Offset64
	if MixU(base, 1) == MixU(base, 2) {
		t.Fatal("MixU collided on 1 and 2")
	}
	if MixI(base, -1) == MixI(base, 1) {
		t.Fatal("MixI collided on -1 and 1")
	}
	if MixB(base, true) == MixB(base, false) {
		t.Fatal("MixB collided on true and false")
	}
	if MixS(base, "") == MixS(base, "a") {
		t.Fatal("MixS collided on empty and non-empty string")
	}
	if MixS(base, "ab") == MixS(base, "ba") {
		t.Fatal("MixS collided on reversed short strings")
	}
	if MixS(base, "0123456789abcdef") == MixS(base, "0123456789abcdeg") {
		t.Fatal("MixS collided on long strings differing in last byte")
	}
	if MixS(MixS(base, "a"), "bc") == MixS(MixS(base, "ab"), "c") {
		t.Fatal("MixS did not delimit string lengths")
	}
	if got := testing.AllocsPerRun(100, func() {
		h := Offset64
		h = MixU(h, 42)
		h = MixI(h, -7)
		h = MixB(h, true)
		_ = MixS(h, "0123456789abcdefg")
	}); got != 0 {
		t.Fatalf("Mix helpers allocated %.0f times, want 0", got)
	}
}

func TestMixSNoWordBoundaryCollisions(t *testing.T) {
	for seed := uint64(0); seed < 4000; seed++ {
		h := MixU(Offset64, seed)
		seen := make(map[uint64]string, 100)
		for a := range 10 {
			for b := range 10 {
				s := fmt.Sprintf("Step 1/%d build %d", a, b)
				got := MixS(h, s)
				if prev, dup := seen[got]; dup {
					t.Fatalf("seed %d: MixS collided on %q and %q (%x)", seed, prev, s, got)
				}
				seen[got] = s
			}
		}
	}
	buf := []byte("0123456789abcdef01234567")
	seen := make(map[uint64]string, 256*24)
	for pos := range len(buf) {
		orig := buf[pos]
		for v := range 256 {
			if byte(v) == orig {
				continue
			}
			buf[pos] = byte(v)
			s := string(buf)
			got := MixS(Offset64, s)
			if prev, dup := seen[got]; dup {
				t.Fatalf("MixS single-byte mutation collided: %q and %q (%x)", prev, s, got)
			}
			seen[got] = s
		}
		buf[pos] = orig
	}
}
