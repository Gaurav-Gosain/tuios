package vt

import (
	"io"
	"testing"
	"time"
)

func TestBufPipeWriteNeverBlocks(t *testing.T) {
	p := newBufPipe()
	done := make(chan struct{})
	go func() {
		for range 1000 {
			_, _ = p.Write([]byte("\x1b[0n"))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Write blocked with no reader")
	}
	buf := make([]byte, 4)
	n, err := p.Read(buf)
	if err != nil || n != 4 || string(buf[:n]) != "\x1b[0n" {
		t.Fatalf("Read got n=%d err=%v data=%q", n, err, buf[:n])
	}
}

func TestBufPipeDiscardDropsWithoutAlloc(t *testing.T) {
	p := newBufPipe()
	_, _ = p.Write([]byte("before"))
	p.setDiscard()
	if got := p.take(); len(got) != 0 {
		t.Fatalf("take after setDiscard = %q, want empty", got)
	}
	allocs := testing.AllocsPerRun(100, func() {
		_, _ = p.WriteString("\x1b[?1;2c")
	})
	if allocs > 0 {
		t.Fatalf("WriteString after setDiscard allocated %.1f times, want 0", allocs)
	}
	if got := p.take(); len(got) != 0 {
		t.Fatalf("take after Write = %q, want empty", got)
	}
}

func TestDiscardEndsReadAndRespectsClose(t *testing.T) {
	p := newBufPipe()
	done := make(chan error, 1)
	go func() { _, err := p.Read(make([]byte, 8)); done <- err }()
	p.setDiscard()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Errorf("read returned %v", err)
		}
	case <-time.After(time.Second):
		t.Error("discard left a reader blocked")
	}
	_ = p.Close()
	if _, err := p.WriteString("late"); err != io.ErrClosedPipe {
		t.Errorf("write after close returned %v", err)
	}
}
