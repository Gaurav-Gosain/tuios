//go:build linux

package session

import (
	"cmp"
	"encoding/binary"
	"net"
	"os"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

func procListenRows(tb testing.TB) []procNetListen {
	tb.Helper()
	var out []procNetListen
	for _, f := range listenFamilies {
		data, err := os.ReadFile(f.proc)
		if err != nil {
			continue
		}
		out = append(out, parseProcNetTCP(string(data))...)
	}
	return sortedListens(out)
}

func sortedListens(rows []procNetListen) []procNetListen {
	slices.SortFunc(rows, func(a, b procNetListen) int {
		return cmp.Or(cmp.Compare(a.inode, b.inode), cmp.Compare(a.port, b.port), cmp.Compare(a.addr, b.addr))
	})
	return rows
}

func openListeners(t *testing.T) map[int]bool {
	t.Helper()
	ports := map[int]bool{}
	for _, at := range [][2]string{{"tcp4", "127.0.0.1:0"}, {"tcp4", "0.0.0.0:0"}, {"tcp6", "[::1]:0"}, {"tcp", ":0"}} {
		for _, multipath := range []bool{false, true} {
			var lc net.ListenConfig
			lc.SetMultipathTCP(multipath)
			l, err := lc.Listen(t.Context(), at[0], at[1])
			if err != nil {
				if at[0] == "tcp6" {
					continue
				}
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = l.Close() })
			c, err := net.Dial(l.Addr().Network(), l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			ports[l.Addr().(*net.TCPAddr).Port] = true
		}
	}
	return ports
}

// TestDiagListsWhatProcLists compares the two listings of the kernel. Other
// programs open and close sockets meanwhile, so only a round in which /proc
// said the same before and after counts.
func TestDiagListsWhatProcLists(t *testing.T) {
	for _, f := range listenFamilies {
		if _, err := diagListenRows(f.family); err != nil {
			t.Skipf("this kernel does not answer for family %d: %v", f.family, err)
		}
	}
	mine := openListeners(t)
	for range 200 {
		before := procListenRows(t)
		got, ok := listenRows()
		after := procListenRows(t)
		if !slices.Equal(before, after) {
			continue
		}
		if !ok || !slices.Equal(sortedListens(got), before) {
			t.Fatalf("sock_diag lists\n%v\n/proc lists\n%v", got, before)
		}
		seen := 0
		for port := range mine {
			if slices.ContainsFunc(got, func(l procNetListen) bool { return l.port == port }) {
				seen++
			}
		}
		if seen != len(mine) {
			t.Fatalf("%d of the %d sockets of this test are listed", seen, len(mine))
		}
		return
	}
	t.Skip("the sockets of this machine never stood still")
}

func TestListenRowsWithoutDiag(t *testing.T) {
	mine := openListeners(t)
	for _, f := range listenFamilies {
		old := f.noDiag.Swap(true)
		t.Cleanup(func() { f.noDiag.Store(old) })
	}
	got, ok := listenRows()
	if !ok {
		t.Fatal("no listing from /proc")
	}
	for port := range mine {
		if !slices.ContainsFunc(got, func(l procNetListen) bool { return l.port == port }) {
			t.Errorf("port %d is missing", port)
		}
	}
}

func TestARefusedDiagIsNotAskedAgain(t *testing.T) {
	f := &listenFamily{family: 255, proc: "/proc/net/tcp"}
	if _, ok := f.rows(); !ok {
		t.Fatal("no listing from /proc after the refusal")
	}
	if !f.noDiag.Load() {
		t.Fatal("the family is asked again after a refusal")
	}
}

func TestAppendDiagRowsRefusesBrokenMessages(t *testing.T) {
	msg := func(kind, flags uint16, body []byte) []byte {
		b := make([]byte, diagHeaderLen, diagHeaderLen+len(body))
		binary.NativeEndian.PutUint32(b, uint32(diagHeaderLen+len(body)))
		binary.NativeEndian.PutUint16(b[4:], kind)
		binary.NativeEndian.PutUint16(b[6:], flags)
		return append(b, body...)
	}
	sock := make([]byte, diagSocketLen)
	sock[0], sock[1] = unix.AF_INET, diagListen
	binary.BigEndian.PutUint16(sock[4:], 8080)
	copy(sock[8:], []byte{127, 0, 0, 1})
	binary.NativeEndian.PutUint32(sock[68:], 77)
	good := msg(unix.SOCK_DIAG_BY_FAMILY, 0, sock)

	rows, done, err := appendDiagRows(nil, append(slices.Clone(good), msg(unix.NLMSG_DONE, 0, make([]byte, 4))...))
	if want := []procNetListen{{addr: "127.0.0.1", port: 8080, inode: 77}}; err != nil || !done || !slices.Equal(rows, want) {
		t.Fatalf("rows %v done %v err %v, want %v", rows, done, err, want)
	}
	refused := make([]byte, 4)
	binary.NativeEndian.PutUint32(refused, uint32(0xffffffff-uint32(unix.ENOENT)+1))
	for name, c := range map[string]struct {
		in   []byte
		want error
	}{
		"cut header":  {good[:diagHeaderLen-1], errDiagShort},
		"cut body":    {good[:len(good)-1], errDiagShort},
		"cut socket":  {msg(unix.SOCK_DIAG_BY_FAMILY, 0, sock[:diagSocketLen-4]), errDiagShort},
		"zero length": {make([]byte, diagHeaderLen), errDiagShort},
		"changed":     {msg(unix.SOCK_DIAG_BY_FAMILY, unix.NLM_F_DUMP_INTR, sock), errDiagChanged},
		"refused":     {msg(unix.NLMSG_ERROR, 0, refused), unix.ENOENT},
	} {
		if _, _, err := appendDiagRows(nil, c.in); err != c.want {
			t.Errorf("%s: error %v, want %v", name, err, c.want)
		}
	}
}

func BenchmarkListenRows(b *testing.B) {
	b.Run("diag", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			listenRows()
		}
	})
	b.Run("proc", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			procListenRows(b)
		}
	})
}
