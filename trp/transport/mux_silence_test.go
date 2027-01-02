package transport

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"tuios.dev/trp/internal/linkshim"
)

const (
	lineEnv  = "TRP_SILENCE_LINE"
	lineSize = "TRP_SILENCE_MB"
)

func watched(t *testing.T, c Conn, kernel bool) <-chan struct{} {
	t.Helper()
	m := c.(*muxConn)
	quiet := c.(Silent).Silence()
	p := m.probe.Load()
	if kernel && p.sys == nil {
		t.Fatal("the probe has no socket to ask")
	}
	if !kernel {
		p.mu.Lock()
		p.sys = nil
		p.mu.Unlock()
	}
	return quiet
}

func echoOnce(t *testing.T, st Stream) {
	t.Helper()
	if _, err := st.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(st, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
}

func typeUntilSilent(t *testing.T, st Stream, quiet <-chan struct{}) time.Duration {
	t.Helper()
	start := time.Now()
	keys := time.NewTicker(25 * time.Millisecond)
	defer keys.Stop()
	end := time.After(20 * time.Second)
	for {
		select {
		case <-keys.C:
			if _, err := st.Write([]byte("b")); err != nil {
				t.Fatal(err)
			}
		case <-quiet:
			return time.Since(start)
		case <-end:
			t.Fatal("the connection never told that the peer stopped answering")
		}
	}
}

func noAlarm(t *testing.T, quiet <-chan struct{}, within time.Duration) {
	t.Helper()
	select {
	case <-quiet:
		t.Fatal("a healthy connection counts as silent")
	case <-time.After(within):
	}
}

func inSeconds(t *testing.T, took time.Duration) {
	t.Helper()
	toldBetween(t, took, SilentAfter)
}

func toldBetween(t *testing.T, took, least time.Duration) {
	t.Helper()
	t.Logf("told after %s", took.Round(10*time.Millisecond))
	if most := SilentAfter + 1500*time.Millisecond; took < least || took > most {
		t.Fatalf("told after %s, want %s to %s", took, least, most)
	}
}

// TestE2ETCPSilenceTellsThatThePeerStoppedAnswering is the TCP side of
// TestE2ESilenceTellsThatThePeerStoppedAnswering. The shim takes the bytes in
// its own kernel, as a proxy does, so only the missing answer shows the outage.
func TestE2ETCPSilenceTellsThatThePeerStoppedAnswering(t *testing.T) {
	if testing.Short() {
		t.Skip("a 3 s outage")
	}
	for name, kernel := range map[string]bool{"kernel": true, "plain": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := startEcho(t, ListenOptions{})
			shim, err := linkshim.New(s.l.Addr().String(), linkshim.Profile{}, linkshim.Profile{}, 1)
			if err != nil {
				t.Fatal(err)
			}
			defer shim.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			c, err := dialer(s, false, true).Dial(ctx, shim.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseWithError(0, "")
			quiet := watched(t, c, kernel)
			st, err := c.OpenStream(ctx)
			if err != nil {
				t.Fatal(err)
			}
			echoOnce(t, st)
			noAlarm(t, quiet, SilentAfter+time.Second)
			shim.Outage(true)
			inSeconds(t, typeUntilSilent(t, st, quiet))
		})
	}
}

// TestE2ETCPSilenceWaitsForASlowProxy uploads through a proxy that takes the
// whole file at once and sends it on at 50 KB/s. The kernel says that all bytes
// arrived, and the answer to the ping still waits behind the file.
func TestE2ETCPSilenceWaitsForASlowProxy(t *testing.T) {
	if testing.Short() {
		t.Skip("a slow line")
	}
	const size = 500 * 1000
	for name, kernel := range map[string]bool{"kernel": true, "plain": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := serveLine(t)
			shim, err := linkshim.New(s.l.Addr().String(), linkshim.Profile{Delay: 200 * time.Millisecond, Rate: 400e3}, linkshim.Profile{Delay: 200 * time.Millisecond}, 1)
			if err != nil {
				t.Fatal(err)
			}
			defer shim.Close()
			c, err := dialer(s, false, true).Dial(context.Background(), shim.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseWithError(0, "")
			quiet := watched(t, c, kernel)
			st := ask(t, c, 'u', size)
			go func() { _, _ = st.Write(make([]byte, size)) }()
			untilRead(t, st, 1, quiet)
		})
	}
}

// TestSilenceProbeRestsAfterTheAnswer checks that the timer of the probe is off
// as soon as the peer answers, so a heartbeat on an idle connection wakes the
// program no more than it did without the probe.
func TestSilenceProbeRestsAfterTheAnswer(t *testing.T) {
	s := startEcho(t, ListenOptions{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := dialer(s, false, true).Dial(ctx, s.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseWithError(0, "")
	watched(t, c, false)
	p := c.(*muxConn).probe.Load()
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		echoOnce(t, st)
		<-time.After(silenceFirst - 200*time.Millisecond)
		p.mu.Lock()
		if p.armed || p.timer.Stop() {
			t.Error("the timer of the probe still runs after the answer")
		}
		p.mu.Unlock()
	}
}

func shape(t *testing.T, spec string) {
	t.Helper()
	if out, err := exec.Command("sh", "-c", "ip link set lo mtu 1500 gso_max_size 1500 gso_max_segs 1 up && tc qdisc replace dev lo root netem "+spec).CombinedOutput(); err != nil {
		t.Skipf("cannot shape the line: %v: %s", err, out)
	}
}

func cutLine(t *testing.T) {
	t.Helper()
	if out, err := exec.Command("sh", "-c", "tc qdisc del dev lo root && tc qdisc add dev lo root netem loss 100%").CombinedOutput(); err != nil {
		t.Fatalf("cannot cut the line: %v: %s", err, out)
	}
}

func serveLine(t *testing.T) *server {
	t.Helper()
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen("127.0.0.1:0", id, ListenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Shutdown() })
	serve := func(st Stream) {
		var head [9]byte
		if _, err := io.ReadFull(st, head[:]); err != nil {
			return
		}
		n := int64(binary.BigEndian.Uint64(head[1:]))
		switch head[0] {
		case 'u':
			_, _ = io.CopyN(io.Discard, st, n)
			_, _ = st.Write([]byte("k"))
		case 'd':
			_, _ = st.Write(make([]byte, n))
		default:
			_, _ = io.Copy(st, st)
		}
	}
	go func() {
		for {
			c, err := l.Accept(context.Background())
			if err != nil {
				return
			}
			Admit(c)
			go func() {
				for {
					st, err := c.AcceptStream(context.Background())
					if err != nil {
						return
					}
					go serve(st)
				}
			}()
		}
	}()
	return &server{l: l, id: id}
}

func ask(t *testing.T, c Conn, what byte, n int) Stream {
	t.Helper()
	st, err := c.OpenStream(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write(binary.BigEndian.AppendUint64([]byte{what}, uint64(n))); err != nil {
		t.Fatal(err)
	}
	return st
}

// TestE2ESilenceOnARealLine runs each case in a network namespace of its own,
// where netem shapes the kernel's TCP. A slow line, 50 KB/s with 200 ms each way,
// must not count as silent while it carries a file, and a line that drops
// everything must.
//
// "plain" takes the socket away from the probe, as a userspace network or a
// system with no TCP statistics does. It may miss a line that dies under an
// upload, and must still raise no false alarm.
//
// TRP_SILENCE_MB is the size of the files. Without it they are 1 MB.
func TestE2ESilenceOnARealLine(t *testing.T) {
	if testing.Short() {
		t.Skip("slow lines")
	}
	if runtime.GOOS != "linux" {
		t.Skip("needs network namespaces")
	}
	const slow = "delay 200ms rate 400kbit limit 64"
	mb, _ := strconv.Atoi(os.Getenv(lineSize))
	size := max(mb, 1) * 1000 * 1000
	cases := map[string]func(t *testing.T, c Conn, quiet <-chan struct{}){
		"silent": func(t *testing.T, c Conn, quiet <-chan struct{}) {
			st := ask(t, c, 'e', 0)
			echoOnce(t, st)
			noAlarm(t, quiet, time.Second)
			cutLine(t)
			inSeconds(t, typeUntilSilent(t, st, quiet))
		},
		"silent in an upload": func(t *testing.T, c Conn, quiet <-chan struct{}) {
			shape(t, slow)
			st := ask(t, c, 'u', size)
			go func() { _, _ = st.Write(make([]byte, size)) }()
			noAlarm(t, quiet, 5*time.Second)
			cutLine(t)
			cut := time.Now()
			select {
			case <-quiet:
				toldBetween(t, time.Since(cut), SilentAfter-silenceEvery)
			case <-time.After(10 * time.Second):
				if c.(*muxConn).probe.Load().sys != nil {
					t.Fatal("the connection never told that the peer stopped answering")
				}
			}
		},
		"slow upload": func(t *testing.T, c Conn, quiet <-chan struct{}) {
			shape(t, slow)
			st := ask(t, c, 'u', size)
			go func() { _, _ = st.Write(make([]byte, size)) }()
			untilRead(t, st, 1, quiet)
		},
		"slow download": func(t *testing.T, c Conn, quiet <-chan struct{}) {
			shape(t, slow)
			st := ask(t, c, 'd', size)
			key := ask(t, c, 'e', 0)
			go func() { _, _ = key.Write([]byte("a")) }()
			untilRead(t, st, size, quiet)
		},
		"idle": func(t *testing.T, c Conn, quiet <-chan struct{}) {
			shape(t, "delay 200ms")
			echoOnce(t, ask(t, c, 'e', 0))
			noAlarm(t, quiet, 4*SilentAfter)
		},
	}
	if os.Getenv(lineEnv) == "" {
		for name := range cases {
			for _, mode := range []string{"kernel", "plain"} {
				t.Run(name+" "+mode, func(t *testing.T) {
					t.Parallel()
					cmd := exec.Command("unshare", "--user", "--map-root-user", "--net", os.Args[0], "-test.run=^TestE2ESilenceOnARealLine$", "-test.v")
					cmd.Env = append(os.Environ(), lineEnv+"="+name+"/"+mode)
					out, err := cmd.CombinedOutput()
					if err != nil && cmd.ProcessState == nil {
						t.Skipf("cannot make a network namespace: %v", err)
					}
					if err != nil {
						t.Fatalf("%v:\n%s", err, out)
					}
					t.Logf("%s", out)
				})
			}
		}
		return
	}
	for name, run := range cases {
		for mode, kernel := range map[string]bool{"kernel": true, "plain": false} {
			if os.Getenv(lineEnv) != name+"/"+mode {
				continue
			}
			shape(t, "delay 5ms")
			s := serveLine(t)
			c, err := dialer(s, false, true).Dial(context.Background(), s.l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseWithError(0, "")
			start := time.Now()
			run(t, c, watched(t, c, kernel))
			t.Logf("%s %s took %s", name, mode, time.Since(start).Round(10*time.Millisecond))
		}
	}
}

func untilRead(t *testing.T, st Stream, n int, quiet <-chan struct{}) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := io.CopyN(io.Discard, st, int64(n))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-quiet:
		t.Fatal("a slow line that carries data counts as silent")
	}
}
