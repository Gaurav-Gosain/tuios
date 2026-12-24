//go:build unix

package trpserver_test

import (
	"bytes"
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

func transferWorkers() []string {
	var buf bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&buf, 1)
	var left []string
	for g := range strings.SplitSeq(buf.String(), "\n\n") {
		if strings.Contains(g, "trplink.ReceiveFile") || strings.Contains(g, "trplink.SendFile") {
			left = append(left, g)
		}
	}
	return left
}

func setLimit[T int64 | uint64](p *T, n uint64) { *p = T(n) }

func limitFileSize(t *testing.T, size uint64) {
	t.Helper()
	signal.Ignore(syscall.SIGXFSZ)
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Skip(err)
	}
	limit := old
	setLimit(&limit.Cur, size)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old) })
}

// TestAFailedCopyEndsOnBothSides fails a copy in three ways: the local file
// does not exist, the local file gets shorter during the copy, and the server
// cannot write past 4 MiB. Each copy must end with its cause, and no side may
// keep a goroutine that waits on the stream.
func TestAFailedCopyEndsOnBothSides(t *testing.T) {
	for _, tcp := range []bool{false, true} {
		name := map[bool]string{false: "quic", true: "tcp"}[tcp]
		for _, how := range []string{"missing", "shorter", "disk"} {
			t.Run(name+" "+how, func(t *testing.T) {
				r := newResumeRig(t, time.Minute)
				r.relay.blockUDP.Store(tcp)
				c := r.dial(t, trpclient.Options{})
				src, dst := filepath.Join(t.TempDir(), "src"), filepath.Join(t.TempDir(), "dst")
				want := "no such file"
				var progress func(done, size int64)
				if how != "missing" {
					if err := os.WriteFile(src, bytes.Repeat([]byte("0123456789abcdef"), 1<<20), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				switch how {
				case "shorter":
					want = "got shorter"
					progress = func(done, _ int64) {
						if done > 0 {
							_ = os.Truncate(src, 1<<20)
						}
					}
				case "disk":
					want = "file too large"
					limitFileSize(t, 4<<20)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				_, err := c.Put(ctx, src, dst, progress)
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("the copy ended with %v, want %q", err, want)
				}
				var left []string
				for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
					if left = transferWorkers(); len(left) == 0 {
						return
					}
				}
				t.Fatalf("goroutines of the failed copy still run:\n%s", strings.Join(left, "\n\n"))
			})
		}
	}
}
