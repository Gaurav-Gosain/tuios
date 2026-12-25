package fnv

import "testing"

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
