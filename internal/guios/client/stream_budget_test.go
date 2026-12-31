package client

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestPaneOutputAllocations(t *testing.T) {
	conn := &tripConn{}
	vc := daemonclient.New(conn, nil)
	ps, _, err := vc.OpenPaneStream(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	s := Stream{ps: ps}
	frame := make([]byte, 13+4096)
	frame[0] = daemonclient.PaneFrameOutput
	binary.BigEndian.PutUint32(frame[1:], uint32(len(frame)-5))
	for i := range 102 {
		frame[13] = byte(i)
		conn.replies.Write(frame)
	}
	buf := make([]byte, 4096)
	count := 0
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := io.ReadFull(&s, buf[:1]); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(&s, buf[1:]); err != nil {
			t.Fatal(err)
		}
		if buf[0] != byte(count) || !bytes.Equal(buf[1:], frame[14:]) {
			t.Fatalf("wrong data for frame %d", count)
		}
		count++
	})
	t.Logf("%.2f allocations per 4 KiB frame", allocs)
	if allocs > 0 {
		t.Fatalf("the stream allocated %.2f times per frame", allocs)
	}
}

func TestPaneOutputBufferLimit(t *testing.T) {
	conn := &tripConn{}
	vc := daemonclient.New(conn, nil)
	ps, _, err := vc.OpenPaneStream(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	s := Stream{ps: ps}
	for _, size := range []int{1024, 256 << 10, 512, 600 << 10} {
		frame := make([]byte, 13+size)
		frame[0] = daemonclient.PaneFrameOutput
		binary.BigEndian.PutUint32(frame[1:], uint32(len(frame)-5))
		conn.replies.Write(frame)
		if _, err := io.ReadFull(&s, make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		if size == 256<<10 {
			if cap(s.frame) < size+8 {
				t.Fatal("the stream discarded a full batch")
			}
		} else if s.buf != nil || cap(s.frame) > 64<<10 {
			t.Fatalf("the stream kept a large frame after reading %d bytes", size)
		}
	}
}
