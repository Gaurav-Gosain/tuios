//go:build unix

package linediff

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func TestSplitAtLargeLineOffset(t *testing.T) {
	const off1 = 1 << 30
	const n = off1 + 2
	mem, err := unix.Mmap(-1, 0, n*4, unix.PROT_READ, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err != nil {
		t.Skipf("mmap failed: %v", err)
	}
	defer func() { _ = unix.Munmap(mem) }()
	a := unsafe.Slice((*int32)(unsafe.Pointer(&mem[0])), n)
	d := &differ{
		a:       a,
		b:       []int32{-1, -1},
		maxCost: 16,
	}
	x, y, _, _ := d.split(off1, n, 0, 2, true)
	if x < off1 || x > n || y < 0 || y > 2 {
		t.Fatalf("split(%d, %d, 0, 2) = (%d, %d), outside input ranges", off1, n, x, y)
	}
	if x != n || y != 0 {
		t.Fatalf("split(%d, %d, 0, 2) = (%d, %d), want (%d, 0)", off1, n, x, y, n)
	}
}
