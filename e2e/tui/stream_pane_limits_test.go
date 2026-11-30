package tuie2e

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// What stream-pane refuses, and what it bounds. The happy path is in
// stream_pane_test.go; these hold the verb to the limits around it: the link
// policy on every frame, a pane's grants on every frame and for as long as the
// stream lasts, the memory one client frame may hold, how fast a lease may
// resize a pane, and the end of a stream when its pane goes.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "stream-pane limits"):
//   - with maxPaneInputFrame back at 1 MiB, the daemon holds a megabyte for
//     each stream that announced one, and TestStreamPaneClientFrameMemory
//     fails at "the daemon grew".
//   - with PTY.SetLease resizing on every call, a burst of lease frames
//     resizes the pane once for each, and TestStreamPaneLeaseChurn fails at
//     "resized the pane".
//   - with the access recheck left out of paneStream.stream, a pane whose
//     read grant is taken away keeps its stream, and
//     TestStreamPaneFromAPane fails at "the stream outlived the read grant".

// limitsConfig gives the phone every capability and the reader only list.
const limitsConfig = "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 60\n\n" +
	"[hosts.phone]\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\"]\n\n" +
	"[hosts.reader]\nallow = [\"list\"]\n"

// limitsDaemon starts a daemon with limitsConfig and the session the
// stream_pane helpers read, with two panes. It returns base and the two
// window ids.
func limitsDaemon(t *testing.T) (string, *phoneLink, *linkStream, string, string) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(limitsConfig), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if out, err := tuiosCLI(t, base, "new", streamSession, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	link := startPhoneLink(t, base)
	ctl := link.open(t, true)
	if _, verr := ctl.call(t, "new-window", map[string]any{"session": streamSession}); verr != nil {
		t.Fatalf("new-window: %v", verr)
	}
	res, verr := ctl.call(t, "list-windows", map[string]any{"session": streamSession})
	if verr != nil {
		t.Fatalf("list-windows: %v", verr)
	}
	wins := res["windows"].([]any)
	if len(wins) != 2 {
		t.Fatalf("want 2 windows, got %d", len(wins))
	}
	w1, w2 := wins[0].(map[string]any)["window_id"].(string), wins[1].(map[string]any)["window_id"].(string)
	spPrompt(t, ctl, w1)
	spPrompt(t, ctl, w2)
	return base, link, ctl, w1, w2
}

// frameWithin reads one pane frame, or reports a timeout.
func (s *linkStream) frameWithin(wait time.Duration) (byte, []byte, error) {
	s.timeout = wait
	defer func() { s.timeout = 0 }()
	return s.tryFrame()
}

// nextOf reads frames until one of type typ and returns its payload.
func (s *linkStream) nextOf(t *testing.T, typ byte, wait time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		got, payload, err := s.frameWithin(time.Until(deadline))
		if err != nil {
			t.Fatalf("waiting for a %c frame: %v", typ, err)
		}
		if got == typ {
			return payload
		}
	}
	t.Fatalf("no %c frame within %s", typ, wait)
	return nil
}

// frameCode is the code of an E frame.
func frameCode(t *testing.T, payload []byte) string {
	t.Helper()
	var e struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(payload, &e); err != nil {
		t.Fatalf("an E frame is not JSON: %q", payload)
	}
	return e.Code
}

// TestStreamPaneHeldToTheLinkPolicy: a peer allowed only list may stream a
// pane, and every input and lease frame it sends is refused. A presence
// nonce is good only on the kind of stream it was made on.
func TestStreamPaneHeldToTheLinkPolicy(t *testing.T) {
	base, link, ctl, w1, w2 := limitsDaemon(t)
	reader := startLinkAs(t, base, "reader")

	rs := reader.open(t, true)
	if _, verr := rs.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1, "lease_cols": 40, "lease_rows": 10}); verr == nil || verr.Code != "forbidden" {
		t.Fatalf("a lease from a peer without write: want forbidden, got %v", verr)
	}
	rs.close()

	rs = reader.open(t, true)
	if _, verr := rs.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1}); verr != nil {
		t.Fatalf("stream-pane with list: %v", verr)
	}
	rs.nextOf(t, 'S', uiTimeout)
	rs.send(t, 'I', []byte("echo READER-$((3*3))\r"))
	if code := frameCode(t, rs.nextOf(t, 'E', uiTimeout)); code != "forbidden" {
		t.Fatalf("an input frame from a peer without write: want forbidden, got %s", code)
	}
	rs.send(t, 'L', []byte{0, 30, 0, 8})
	if code := frameCode(t, rs.nextOf(t, 'E', uiTimeout)); code != "forbidden" {
		t.Fatalf("a lease frame from a peer without write: want forbidden, got %s", code)
	}
	spType(t, ctl, w1, "echo SZ-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "SZ-"); got == "8x30" {
		t.Fatalf("a refused lease frame resized the pane to %s", got)
	}
	if strings.Contains(strings.Join(spLines(t, ctl, w1), "\n"), "READER-9") {
		t.Fatalf("a refused input frame reached the pane")
	}
	rs.close()

	// A presence for a peer with list only: the nonce is made, and the
	// verbs that use it still need their own capability.
	rc := reader.open(t, true)
	if _, verr := rc.call(t, "attach-presence", nil); verr != nil {
		t.Fatalf("attach-presence with list: %v", verr)
	}
	if _, verr := rc.call(t, "reply-approval", map[string]any{"request_id": "x", "decision": "once", "human_nonce": "00"}); verr == nil || verr.Code != "forbidden" {
		t.Fatalf("reply-approval from a peer without respond: want forbidden, got %v", verr)
	}
	rc.close()

	// The nonce of a presence on a vouched stream does not answer from a
	// stream the hub did not vouch for, on the same link and process.
	pres, verr := ctl.call(t, "attach-presence", nil)
	if verr != nil {
		t.Fatalf("attach-presence: %v", verr)
	}
	hook := startApprovalHook(t, base, w2)
	id := spApproval(t, ctl, w2)
	plain := link.open(t, false)
	if _, verr := plain.call(t, "reply-approval", map[string]any{"request_id": id, "decision": "once", "human_nonce": pres["human_nonce"]}); verr == nil || verr.Code != "not_human" {
		t.Fatalf("a presence nonce on a stream the hub did not vouch for: want not_human, got %v", verr)
	}
	plain.close()
	if _, verr := ctl.call(t, "reply-approval", map[string]any{"request_id": id, "decision": "deny", "human_nonce": pres["human_nonce"]}); verr != nil {
		t.Fatalf("the presence nonce on its own stream: %v", verr)
	}
	hook.wait(t)
}

// TestStreamPaneClientFrameMemory: what one client frame may make the daemon
// hold. Each stream announces an input frame of 1 MiB and sends all of it but
// the last byte, so a daemon that takes such a frame holds a megabyte per
// stream while it waits for the rest. One that refuses it holds nothing.
func TestStreamPaneClientFrameMemory(t *testing.T) {
	base, link, ctl, w1, _ := limitsDaemon(t)
	const streams = 96
	const announced = 1 << 20
	var opened []*linkStream
	defer func() {
		for _, s := range opened {
			s.close()
		}
	}()
	for range streams {
		s := link.open(t, true)
		opened = append(opened, s)
		if _, verr := s.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1}); verr != nil {
			t.Fatalf("stream-pane: %v", verr)
		}
	}
	before := daemonRSS(t, base)
	body := make([]byte, 5+announced-1)
	body[0] = 'I'
	binary.BigEndian.PutUint32(body[1:5], announced)
	for i := 5; i < len(body); i++ {
		body[i] = 'a'
	}
	for _, s := range opened {
		s.write(t, body)
	}
	// Every byte has gone through the proxy once a verb on the control
	// stream answers after them.
	pause(t, "let the proxy pass every byte before the control verb", 2*time.Second)
	if _, verr := ctl.call(t, "session-info", map[string]any{"session": streamSession}); verr != nil {
		t.Fatalf("session-info: %v", verr)
	}
	after := daemonRSS(t, base)
	grew := (after - before) / 1024
	t.Logf("daemon RSS %d KiB -> %d KiB (+%d MiB) with %d streams that each announced %d bytes", before, after, grew, streams, announced)
	if grew > streams/3 {
		t.Fatalf("the daemon grew by %d MiB for %d streams that each announced a 1 MiB frame and never finished it", grew, streams)
	}

	// The bound is on one frame, not on input: a frame at the limit is
	// typed, and a longer paste goes as more frames.
	s := link.open(t, true)
	if _, verr := s.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	s.nextOf(t, 'S', uiTimeout)
	// A program reads the frame in raw mode and counts it. A shell line
	// would not do: a shell without line editing (dash on Linux CI) reads
	// in canonical mode, where the terminal keeps only 4095 bytes of a line.
	spType(t, ctl, w1, "stty raw -echo; head -c 65536 | wc -c | sed 's/^ */LIMIT-/'; stty sane\n")
	pause(t, "the shell must be in raw mode before the input", 500*time.Millisecond)
	s.send(t, 'I', []byte(strings.Repeat("x", 64<<10)))
	spWait(t, ctl, w1, "LIMIT-65536")
	s.close()
}

// TestStreamPaneLeaseChurn: a client that sends lease frames as fast as it
// can resizes the pane at a bounded rate, and the pane ends at the last
// lease it sent.
func TestStreamPaneLeaseChurn(t *testing.T) {
	_, link, ctl, w1, _ := limitsDaemon(t)

	watch := link.open(t, true)
	if _, verr := watch.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	watch.nextOf(t, 'S', uiTimeout)
	leaser := link.open(t, true)
	if _, verr := leaser.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	leaser.nextOf(t, 'S', uiTimeout)

	const burst = 300
	var frames []byte
	for i := range burst {
		cols := byte(40 + i%2)
		frames = append(frames, 'L', 0, 0, 0, 4, 0, cols, 0, 10)
	}
	frames = append(frames, 'L', 0, 0, 0, 4, 0, 45, 0, 12)
	start := time.Now()
	leaser.write(t, frames)

	resizes := 0
	last := ""
	for {
		typ, payload, err := watch.frameWithin(1500 * time.Millisecond)
		if errors.Is(err, errSPTimeout) {
			break
		}
		if err != nil {
			t.Fatalf("read the watching stream: %v", err)
		}
		if typ == 'R' {
			resizes++
			last = fmt.Sprintf("%dx%d", binary.BigEndian.Uint16(payload[8:10]), binary.BigEndian.Uint16(payload[10:12]))
		}
	}
	took := time.Since(start)
	t.Logf("%d lease frames resized the pane %d times in %s; last size %s", burst+1, resizes, took.Round(time.Millisecond), last)
	if limit := int(took/(100*time.Millisecond)) + 3; resizes > limit {
		t.Fatalf("%d lease frames resized the pane %d times in %s, more than %d", burst+1, resizes, took.Round(time.Millisecond), limit)
	}
	if last != "45x12" {
		t.Fatalf("after the burst the pane is %s, want the last lease 45x12", last)
	}
	spType(t, ctl, w1, "echo SZ-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "SZ-"); got != "12x45" {
		t.Fatalf("the shell sees %s, want 12x45", got)
	}
	leaser.close()
	watch.close()
}

// TestStreamPaneEndsWithItsWindow: a stream ends with an X frame when its
// window closes or its session is killed, lease or not.
func TestStreamPaneEndsWithItsWindow(t *testing.T) {
	base, link, _, w1, w2 := limitsDaemon(t)

	s2 := link.open(t, true)
	if _, verr := s2.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w2, "lease_cols": 30, "lease_rows": 8}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	s2.nextOf(t, 'S', uiTimeout)
	s1 := link.open(t, true)
	if _, verr := s1.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	s1.nextOf(t, 'S', uiTimeout)

	if out, err := tuiosCLI(t, base, "close-window", "-s", streamSession, w2); err != nil {
		t.Fatalf("close-window: %v\n%s", err, out)
	}
	t.Logf("closed window: X %q", s2.nextOf(t, 'X', uiTimeout))
	if _, _, err := s2.frameWithin(uiTimeout); err == nil || errors.Is(err, errSPTimeout) {
		t.Fatalf("the stream of a closed window stayed open: %v", err)
	}

	if out, err := tuiosCLI(t, base, "kill-session", streamSession); err != nil {
		t.Fatalf("kill-session: %v\n%s", err, out)
	}
	t.Logf("killed session: X %q", s1.nextOf(t, 'X', uiTimeout))
	if _, _, err := s1.frameWithin(uiTimeout); err == nil || errors.Is(err, errSPTimeout) {
		t.Fatalf("the stream of a killed session stayed open: %v", err)
	}
}

// paneClient is a stream-pane client that runs inside a pane, as an agent
// would. It logs what it got, one line each, to the file named by its
// second argument.
const paneClient = `import json, os, socket, struct, sys
win, path = sys.argv[1], sys.argv[2]
log = open(path, "w", buffering=1)
s = socket.socket(socket.AF_UNIX)
s.connect(os.environ["TUIOS_SOCKET"])
r = s.makefile("rb")
def call(req):
    s.sendall((json.dumps(req) + "\n").encode())
    return r.readline().decode().strip()
log.write("PRESENCE " + call({"id": 1, "verb": "attach-presence"}) + "\n")
log.write("REPLY " + call({"id": 2, "verb": "stream-pane", "params": {"window": win}}) + "\n")
def frame(t, p):
    s.sendall(t + struct.pack(">I", len(p)) + p)
frame(b"I", b"echo FROMPANE-$((5*5))\r")
frame(b"L", struct.pack(">HH", 30, 8))
seen = 0
while True:
    h = r.read(5)
    if len(h) < 5:
        log.write("EOF\n")
        break
    n = struct.unpack(">I", h[1:5])[0]
    p = r.read(n)
    t = chr(h[0])
    if t in "EX":
        log.write(t + " " + p.decode(errors="replace") + "\n")
    elif seen < 20:
        seen += 1
        log.write(t + "\n")
`

// TestStreamPaneFromAPane: a process inside a pane that holds only the read
// grant may stream a sibling pane. It may not type into it, lease it, or hold
// a presence, and its stream ends once the read grant is taken away.
func TestStreamPaneFromAPane(t *testing.T) {
	base, _, ctl, w1, w2 := limitsDaemon(t)
	script := filepath.Join(base, "paneclient.py")
	logPath := filepath.Join(base, "paneclient.log")
	if err := os.WriteFile(script, []byte(paneClient), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "set-pane-grants", "-s", streamSession, "-w", w1, "--grants", "read"); err != nil {
		t.Fatalf("set-pane-grants: %v\n%s", err, out)
	}
	spType(t, ctl, w2, "echo SZ-$(stty size | tr ' ' x)\n")
	w2Size := spSize(t, ctl, w2, "SZ-")
	spType(t, ctl, w1, fmt.Sprintf("python3 %s %s %s\n", script, w2, logPath))

	readLog := func() string {
		b, _ := os.ReadFile(logPath)
		return string(b)
	}
	waitLog := func(what string, ok func(string) bool) string {
		t.Helper()
		deadline := time.Now().Add(uiTimeout)
		for {
			got := readLog()
			if ok(got) {
				return got
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s; the pane client logged:\n%s\npane:\n%s", what, got, strings.Join(spLines(t, ctl, w1), "\n"))
			}
			pause(t, "poll the pane client log again", 100*time.Millisecond)
		}
	}
	got := waitLog("the pane client never got two refusals", func(s string) bool {
		return strings.Count(s, "\nE ") >= 2
	})
	if !strings.Contains(got, "PRESENCE ") || !strings.Contains(got, `"forbidden"`) || strings.Contains(got, "human_nonce") {
		t.Fatalf("attach-presence from inside a pane was not refused:\n%s", got)
	}
	if !strings.Contains(got, `"type":"pane_stream"`) {
		t.Fatalf("a pane with the read grant could not stream its sibling:\n%s", got)
	}
	for line := range strings.SplitSeq(got, "\n") {
		if strings.HasPrefix(line, "E ") && !strings.Contains(line, `"forbidden"`) {
			t.Fatalf("a frame from the pane was refused with another code: %s", line)
		}
	}
	if strings.Contains(strings.Join(spLines(t, ctl, w2), "\n"), "FROMPANE-25") {
		t.Fatalf("a pane without the write grant typed into its sibling through stream-pane")
	}
	spType(t, ctl, w2, "clear; echo SZ2-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w2, "SZ2-"); got != w2Size {
		t.Fatalf("a pane without the write grant leased its sibling from %s to %s", w2Size, got)
	}

	// The grant goes, and the stream with it.
	if out, err := tuiosCLI(t, base, "set-pane-grants", "-s", streamSession, "-w", w1, "--grants", "none"); err != nil {
		t.Fatalf("set-pane-grants: %v\n%s", err, out)
	}
	spType(t, ctl, w2, "echo AFTER-REVOKE\n")
	got = waitLog("the stream outlived the read grant", func(s string) bool {
		return strings.Contains(s, "\nX ") && strings.Contains(s, "\nEOF")
	})
	t.Logf("the pane client logged:\n%s", got)
}

// TestStreamPaneLeaseOnTheDesktop: an attached tuios client draws a pane a
// phone leased smaller, and draws it at full size again when the lease ends.
// The frames go to TUIOS_E2E_FRAMES as stream-lease-held and
// stream-lease-released.
// TestStreamPaneLeaseOutlivesADroppedLink: a link that drops ends its stream
// without a close frame. The lease stays for 15 s, so a viewer that comes back
// finds the pane at the size it left, and then the lease ends.
// TestStreamPaneLeaseOnTheDesktop and TestPhoneStreamsAPaneAndAnswersTheInbox
// are the other half: a stream closed on purpose gives its lease back at once.
//
// How this could pass wrongly, written down first:
//   - The proxy could report the drop as a close on purpose. The lease would
//     end at once and the "held" check fails.
//   - The lease could never end. The "released" check waits past the 15 s.
//   - The pane could read 6x30 for a reason other than the lease. The control
//     link that types the checks holds no lease, and the released check reads
//     another size from the same pane.
func TestStreamPaneLeaseOutlivesADroppedLink(t *testing.T) {
	base, _, ctl, w1, _ := limitsDaemon(t)

	viewer := startPhoneLink(t, base)
	ps := viewer.open(t, true)
	if _, verr := ps.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1, "lease_cols": 30, "lease_rows": 6}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	ps.nextOf(t, 'S', uiTimeout)
	spType(t, ctl, w1, "clear; echo SZ-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "SZ-"); got != "6x30" {
		t.Fatalf("the leased pane is %s, want 6x30", got)
	}

	// The link drops: the proxy's stdin ends, as when ssh goes, and no close
	// frame comes for the stream.
	_ = viewer.in.Close()
	if err := viewer.cmd.Wait(); err != nil {
		t.Logf("stdio-proxy exited: %v", err)
	}
	dropped := time.Now()
	pause(t, "the lease must hold just after the link drops", time.Second)
	spType(t, ctl, w1, "clear; echo HELD-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "HELD-"); got != "6x30" {
		t.Fatalf("ASSERTION: %s after the link dropped the pane is %s, want 6x30: the lease ended with the link", time.Since(dropped).Round(time.Millisecond), got)
	}

	deadline := dropped.Add(25 * time.Second)
	for i := 0; ; i++ {
		prefix := fmt.Sprintf("BACK%d-", i)
		spType(t, ctl, w1, "clear; echo "+prefix+"$(stty size | tr ' ' x)\n")
		got := spSize(t, ctl, w1, prefix)
		if got != "6x30" {
			t.Logf("the lease ended %s after the link dropped; the pane is %s", time.Since(dropped).Round(100*time.Millisecond), got)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: the pane is still 6x30 %s after the link dropped", time.Since(dropped).Round(time.Second))
		}
		pause(t, "poll the pane size again", time.Second)
	}
}

func TestStreamPaneLeaseOnTheDesktop(t *testing.T) {
	base, link, ctl, w1, _ := limitsDaemon(t)
	term := attachIn(t, base, streamSession, startOpts{})
	// Tiled, so both panes show side by side.
	enableTiling(t, term)

	ps := link.open(t, true)
	if _, verr := ps.call(t, "stream-pane", map[string]any{"session": streamSession, "window": w1, "lease_cols": 30, "lease_rows": 6}); verr != nil {
		t.Fatalf("stream-pane: %v", verr)
	}
	ps.nextOf(t, 'S', uiTimeout)
	spType(t, ctl, w1, "clear; echo SZ-$(stty size | tr ' ' x); seq 101 102; echo LEASED-END\n")
	if got := spSize(t, ctl, w1, "SZ-"); got != "6x30" {
		t.Fatalf("the leased pane is %s, want 6x30", got)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHas(s, "LEASED-END", "SZ-6x30") }, uiTimeout); err != nil {
		t.Fatalf("the desktop never drew the leased pane: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "stream-lease-held")

	ps.close()
	spType(t, ctl, w1, "clear; echo BACK-$(stty size | tr ' ' x); echo RELEASED-END\n")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHas(s, "RELEASED-END") }, uiTimeout); err != nil {
		t.Fatalf("the desktop never drew the released pane: %v\n%s", err, term.Snapshot())
	}
	// The lease ends a moment after the stream closes, so the size is read
	// again until it changes.
	tries := 0
	waitUntil(t, "the pane leaves the leased size after the stream closed", uiTimeout, func() (bool, string) {
		prefix := "BACK-"
		if tries > 0 {
			prefix = fmt.Sprintf("BACK%d-", tries)
			spType(t, ctl, w1, "clear; echo "+prefix+"$(stty size | tr ' ' x)\n")
		}
		tries++
		got := spSize(t, ctl, w1, prefix)
		return got != "6x30", "the pane is " + got
	})
	saveFrame(t, term, "stream-lease-released")
	alive(t, term, "after the lease")
}

// TestStreamPaneYieldingLease: a desktop app holds a pane with a yielding
// lease over this machine's socket. While a TUI client shows the session the
// pane keeps the size the client gave it. With no client the lease sizes the
// pane and its cell, and the pane goes back to the client's size when one
// attaches again. The lease needs no renewal. The stream's V and F frames
// reach the theme answers and the session's host focus. The transcript goes
// to stream-yield.txt.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md, "stream-pane limits"): with
// leasedSizeLocked ignoring yield, the lease clamps the attached client's
// pane and the test fails at "clamped the client's pane".
func TestStreamPaneYieldingLease(t *testing.T) {
	base, _, ctl, w1, _ := limitsDaemon(t)
	var log strings.Builder
	term := attachIn(t, base, streamSession, startOpts{})
	enableTiling(t, term)
	spType(t, ctl, w1, "clear; echo T0-$(stty size | tr ' ' x)\n")
	tui := spSize(t, ctl, w1, "T0-")
	fmt.Fprintf(&log, "client size %s\n", tui)

	conn, err := net.Dial("unix", hubSocket(base))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	req, _ := json.Marshal(map[string]any{"id": 1, "verb": "stream-pane", "params": map[string]any{
		"session": streamSession, "window": w1, "yield": true, "lease_cols": 30, "lease_rows": 6,
		"cell_width": 9, "cell_height": 18}})
	if _, err := conn.Write(append(req, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
	br := bufio.NewReader(conn)
	reply, err := br.ReadString('\n')
	if err != nil || !strings.Contains(reply, `"pane_stream"`) {
		t.Fatalf("stream-pane: %v %s", err, reply)
	}
	codes := make(chan string, 16)
	go func() {
		var head [5]byte
		for {
			if _, err := io.ReadFull(br, head[:]); err != nil {
				return
			}
			payload := make([]byte, binary.BigEndian.Uint32(head[1:]))
			if _, err := io.ReadFull(br, payload); err != nil {
				return
			}
			if head[0] == 'E' {
				codes <- string(payload)
			}
		}
	}()
	send := func(typ byte, payload []byte) {
		b := binary.BigEndian.AppendUint32([]byte{typ}, uint32(len(payload)))
		if _, err := conn.Write(append(b, payload...)); err != nil {
			t.Fatalf("send %c: %v", typ, err)
		}
	}

	pause(t, "the yielding lease must leave the pane at the client's size", time.Second)
	spType(t, ctl, w1, "clear; echo T1-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "T1-"); got != tui {
		t.Fatalf("a yielding lease clamped the client's pane: %s, want %s", got, tui)
	}
	fmt.Fprintf(&log, "yield lease held, client attached: %s\n", tui)

	// The client leaves. The lease sizes the pane, and its cell sets the
	// pixels the emulator answers CSI 14 t with: 6x18 by 30x9.
	_ = term.Close()
	spType(t, ctl, w1, "clear; echo T2-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "T2-"); got != "6x30" {
		t.Fatalf("with no client the yielding lease did not size the pane: %s, want 6x30", got)
	}
	spType(t, ctl, w1, `clear; bash -c 'stty -echo; printf "\033[14t"; IFS= read -rs -t 2 -d t x; stty echo; echo PX-${x#*[}-END'`+"\n")
	if !spShows(t, ctl, w1, "PX-4;108;270-END") {
		t.Fatalf("the pane did not take the lease's cell:\n%s", strings.Join(spLines(t, ctl, w1), "\n"))
	}
	log.WriteString("no client: 6x30, CSI 14 t answers 4;108;270\n")

	// The theme changes mid-stream: OSC 11 answers the new background.
	send('V', []byte(`{"bg":"#123456","fg":"#fedcba"}`))
	pause(t, "the V frame reaches the daemon before the query", 300*time.Millisecond)
	spType(t, ctl, w1, `clear; bash -c 'stty -echo; printf "\033]11;?\007"; IFS= read -rs -t 1 -d X x; stty echo; echo BG-$(printf %s "$x" | grep -o "rgb:[0-9a-f/]*")-END'`+"\n")
	if !spShows(t, ctl, w1, "BG-rgb:1212/3434/5656-END") {
		t.Fatalf("OSC 11 did not follow the V frame:\n%s", strings.Join(spLines(t, ctl, w1), "\n"))
	}
	log.WriteString("V frame: OSC 11 answers rgb:1212/3434/5656\n")

	// F 2 makes the session focused for session-info; F 0 takes it back.
	focus := func() string {
		res, verr := ctl.call(t, "session-info", map[string]any{"session": streamSession})
		if verr != nil {
			t.Fatalf("session-info: %v", verr)
		}
		return fmt.Sprint(res["host_focus"])
	}
	send('F', []byte{2})
	pause(t, "the F frame reaches the daemon", 300*time.Millisecond)
	if got := focus(); got != "focused" {
		t.Fatalf("after F 2 host_focus is %s, want focused", got)
	}
	send('F', []byte{0})
	pause(t, "the F frame reaches the daemon", 300*time.Millisecond)
	if got := focus(); got == "focused" {
		t.Fatalf("after F 0 host_focus is still focused")
	}
	fmt.Fprintf(&log, "F 2: host_focus focused; F 0: %s\n", focus())

	// No L frame for longer than the 30 seconds a lease lasts: a local
	// yielding lease does not expire.
	select {
	case e := <-codes:
		t.Fatalf("the stream got an E frame: %s", e)
	case <-time.After(33 * time.Second):
	}
	spType(t, ctl, w1, "clear; echo T3-$(stty size | tr ' ' x)\n")
	if got := spSize(t, ctl, w1, "T3-"); got != "6x30" {
		t.Fatalf("the yielding lease expired: the pane is %s after 33s, want 6x30", got)
	}
	log.WriteString("33s without L: still 6x30, no E frame\n")

	// A client attaches again, and the pane goes back to its size.
	term = attachIn(t, base, streamSession, startOpts{})
	waitWindowCount(t, term, 2, "after the reattach")
	deadline := time.Now().Add(uiTimeout)
	for i := 0; ; i++ {
		mark := fmt.Sprintf("T4%d-", i)
		spType(t, ctl, w1, "clear; echo "+mark+"$(stty size | tr ' ' x)\n")
		got := spSize(t, ctl, w1, mark)
		if got != "6x30" {
			fmt.Fprintf(&log, "client attached again: %s\n", got)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pane kept the lease's size after a client attached")
		}
		pause(t, "poll again", 200*time.Millisecond)
	}
	writeReviewArtifact(t, "stream-yield.txt", log.String())
}
