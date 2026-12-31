//go:build linux

package panescope

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

func serviceSlice() (string, bool) {
	sliceOnce.Do(func() {
		raw, err := os.ReadFile("/proc/self/cgroup")
		if err == nil {
			switch knob := testknob.String("pane_scope"); knob {
			case "off":
			default:
				theSlice, isService = sliceOf(string(raw), knob != "")
			}
		}
	})
	return theSlice, isService
}

var (
	sliceOnce sync.Once
	theSlice  string
	isService bool
)

func unifiedPath(cgroup string) (string, bool) {
	for line := range strings.SplitSeq(cgroup, "\n") {
		if path, ok := strings.CutPrefix(line, "0::"); ok {
			return path, true
		}
	}
	return "", false
}

func sliceOf(cgroup string, force bool) (string, bool) {
	path, ok := unifiedPath(cgroup)
	if !ok || (!force && !userService(path)) {
		return "", false
	}
	slice := filepath.Base(filepath.Dir(path))
	if !strings.HasSuffix(slice, ".slice") {
		slice = ""
	}
	return slice, true
}

func userService(path string) bool {
	return strings.Contains(path, "/user@") && strings.HasSuffix(path, ".service")
}

var (
	ownUnitOnce sync.Once
	ownUnitVal  string
)

func ownUnit() string {
	ownUnitOnce.Do(func() {

		raw, err := os.ReadFile("/proc/self/cgroup")
		if err != nil {
			ownUnitVal = ""
			return
		}
		ownUnitVal = unitOf(string(raw), os.Getenv("SYSTEMD_EXEC_PID"), os.Getpid())
		return
	})
	return ownUnitVal
}

func unitOf(cgroup, mainPID string, pid int) string {
	path, ok := unifiedPath(cgroup)
	if !ok || !userService(path) || mainPID != strconv.Itoa(pid) {
		return ""
	}
	return path
}

func mayHold(pid int) bool {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cgroup"))
	path, ok := unifiedPath(string(raw))
	_, service := serviceSlice()
	return place{mark: ownMark(), service: service, unit: ownUnit()}.mayHold(path, err == nil && ok)
}

const (
	retryFirst = time.Second
	retryMost  = 30 * time.Second
	retryFor   = 10 * time.Minute

	refusalsMost = 3
)

type job struct {
	pid  int
	logf func(string, ...any)
}

type placer struct {
	mu      sync.Mutex
	jobs    []job
	running bool
}

var (
	queue     placer
	toldOK    atomic.Bool
	toldQuiet atomic.Bool
	toldStray atomic.Bool
)

func enqueue(pid int, slice string, logf func(string, ...any)) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	queue.jobs = append(queue.jobs, job{pid: pid, logf: logf})
	if !queue.running {
		queue.running = true
		go queue.run(slice)
	}
}

func (q *placer) next() (job, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if off.Load() {
		q.jobs = nil
	}
	if len(q.jobs) == 0 {
		q.jobs, q.running = nil, false
		return job{}, false
	}
	return q.jobs[0], true
}

func (q *placer) pop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = q.jobs[1:]
}

func (q *placer) giveUp() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs, q.running = nil, false
}

func (q *placer) run(slice string) {
	wait, until, refusals := retryFirst, time.Now().Add(retryFor), 0
	for {
		j, ok := q.next()
		if !ok {
			return
		}
		name := Name(j.pid)
		err := settle(j, slice)
		switch {
		case err == nil:
			silent.Store(false)
			wait, until, refusals = retryFirst, time.Now().Add(retryFor), 0
			if j.logf != nil && toldOK.CompareAndSwap(false, true) {
				j.logf("Each pane runs in a systemd scope of its own, such as %s", name)
			}
			q.pop()
		case cgroupOf(j.pid) == "":
			q.pop()
		case noAnswer(err):
			silent.Store(true)
			if j.logf != nil && toldQuiet.CompareAndSwap(false, true) {
				j.logf("The systemd user manager does not answer. New panes stay in the daemon's unit until it does. tuios tries again: %v", err)
			}
			if time.Now().After(until) {
				q.giveUp()
				return
			}
			time.Sleep(wait)
			wait = min(2*wait, retryMost)
		default:
			q.pop()
			refusals++
			var said refusal
			if refusals == 1 && j.logf != nil {
				j.logf("Panes stay in the daemon's unit: could not start the scope %s: %v", name, err)
			}
			if refusals == refusalsMost || !errors.As(err, &said) {
				off.Store(true)
			}
		}
	}
}

type refusal string

func (r refusal) Error() string { return string(r) }

func noAnswer(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout() || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, unix.ECONNREFUSED) || errors.Is(err, unix.ECONNRESET) || errors.Is(err, unix.EPIPE)
}

const (
	moveLimit  = time.Second
	strayTries = 5
)

func settle(j job, slice string) error {
	pid, name := j.pid, Name(j.pid)
	now := cgroupOf(pid)
	if now == "" {
		return nil
	}
	if has := filepath.Base(now); isScopeOf(has, pid) {
		name = has
	} else {
		if err := startScope(name, pid, slice); err != nil {
			return err
		}
		for end := time.Now().Add(moveLimit); filepath.Base(cgroupOf(pid)) != name && time.Now().Before(end); {
			time.Sleep(awaitStep)
		}
	}
	for range strayTries {
		strays := straysOf(pid)
		if len(strays) == 0 {
			return nil
		}
		for _, stray := range strays {
			err := managerCall("AttachProcessesToUnit", "ssau", attachBody(name, stray))
			if err != nil && noAnswer(err) {
				return err
			}
			if err != nil && cgroupOf(stray) != "" && j.logf != nil && toldStray.CompareAndSwap(false, true) {
				j.logf("Process %d stays outside the scope %s of its pane. Later refusals are not logged: %v", stray, name, err)
			}
		}
	}
	return nil
}

func straysOf(pid int) []int {
	here := cgroupOf(os.Getpid())
	var out []int
	for next := childrenOf(pid); len(next) > 0; {
		child := next[len(next)-1]
		next = append(next[:len(next)-1], childrenOf(child)...)
		if cgroupOf(child) == here {
			out = append(out, child)
		}
	}
	return out
}

func childrenOf(pid int) []int {
	dir := "/proc/" + strconv.Itoa(pid) + "/task/"
	tasks, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []int
	for _, task := range tasks {
		raw, _ := os.ReadFile(dir + task.Name() + "/children")
		for _, f := range strings.Fields(string(raw)) {
			if n, err := strconv.Atoi(f); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

func cgroupOf(pid int) string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(raw)) {
		if path, ok := strings.CutPrefix(line, "0::"); ok {
			return strings.TrimSpace(path)
		}
	}
	return ""
}

func unit() string {
	self := os.Getpid()
	if main, _ := strconv.Atoi(os.Getenv("SYSTEMD_EXEC_PID")); main == self {
		if own := cgroupOf(self); strings.HasSuffix(own, ".service") {
			return own
		}
	}
	return ""
}

func scopes(pids []int) []string {
	var out []string
	for _, pid := range pids {
		if path := cgroupOf(pid); isScopeOf(filepath.Base(path), pid) {
			out = append(out, path)
		}
	}
	return out
}

func managerThere() bool {
	for _, path := range []string{privateSocket(), busSocket()} {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

const awaitStep = 2 * time.Millisecond

func await(ctx context.Context, limit time.Duration) bool {
	pid := os.Getpid()
	if sid, err := unix.Getsid(0); err != nil || sid != pid {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	tick := time.NewTicker(awaitStep)
	defer tick.Stop()
	for !isScopeOf(filepath.Base(cgroupOf(pid)), pid) {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
	return true
}

const callTimeout = 2 * time.Second

func startScope(name string, pid int, slice string) error {
	return managerCall("StartTransientUnit", "ssa(sv)a(sa(sv))", transientScopeBody(name, pid, slice))
}

func managerCall(member, signature string, body []byte) error {
	conn, bus, err := dialManager()
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(callTimeout))
	r := bufio.NewReader(conn)
	if err := auth(conn, r); err != nil {
		return err
	}
	serial := uint32(1)
	if bus {
		if _, err := conn.Write(methodCall(serial, "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello", "org.freedesktop.DBus", "", nil)); err != nil {
			return err
		}
		if err := awaitReply(r, serial); err != nil {
			return err
		}
		serial++
	}
	if _, err := conn.Write(methodCall(serial, "/org/freedesktop/systemd1", "org.freedesktop.systemd1.Manager", member, "org.freedesktop.systemd1", signature, body)); err != nil {
		return err
	}
	return awaitReply(r, serial)
}

func privateSocket() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "systemd", "private")
	}
	return ""
}

func busSocket() string {
	for part := range strings.SplitSeq(os.Getenv("DBUS_SESSION_BUS_ADDRESS"), ";") {
		rest, ok := strings.CutPrefix(part, "unix:")
		if !ok {
			continue
		}
		for kv := range strings.SplitSeq(rest, ",") {
			if p, ok := strings.CutPrefix(kv, "path="); ok && p != "" {
				return p
			}
		}
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "bus")
	}
	return ""
}

func dialManager() (net.Conn, bool, error) {
	if path := privateSocket(); path != "" {
		if c, err := net.DialTimeout("unix", path, callTimeout); err == nil {
			return c, false, nil
		}
	}
	path := busSocket()
	if path == "" {
		return nil, false, errors.New("no user manager: XDG_RUNTIME_DIR and DBUS_SESSION_BUS_ADDRESS are not set")
	}
	c, err := net.DialTimeout("unix", path, callTimeout)
	if err != nil {
		return nil, false, err
	}
	return c, true, nil
}

func auth(conn net.Conn, r *bufio.Reader) error {
	uid := hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))
	if _, err := conn.Write([]byte("\x00AUTH EXTERNAL " + uid + "\r\n")); err != nil {
		return err
	}
	line, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "OK ") {
		return errors.New("the user manager refused the connection: " + strings.TrimSpace(line))
	}
	_, err = conn.Write([]byte("BEGIN\r\n"))
	return err
}

type enc struct{ b []byte }

func (e *enc) align(n int) {
	for len(e.b)%n != 0 {
		e.b = append(e.b, 0)
	}
}

func (e *enc) byte(v byte) { e.b = append(e.b, v) }

func (e *enc) u32(v uint32) {
	e.align(4)
	e.b = binary.LittleEndian.AppendUint32(e.b, v)
}

func (e *enc) str(s string) {
	e.u32(uint32(len(s)))
	e.b = append(e.b, s...)
	e.b = append(e.b, 0)
}

func (e *enc) sig(s string) {
	e.b = append(e.b, byte(len(s)))
	e.b = append(e.b, s...)
	e.b = append(e.b, 0)
}

func (e *enc) field(code byte, typ, v string) {
	e.align(8)
	e.byte(code)
	e.sig(typ)
	if typ == "g" {
		e.sig(v)
	} else {
		e.str(v)
	}
}

func (e *enc) prop(key, typ string) {
	e.align(8)
	e.str(key)
	e.sig(typ)
}

func (e *enc) beginArray(elemAlign int) (int, int) {
	e.align(4)
	at := len(e.b)
	e.b = append(e.b, 0, 0, 0, 0)
	e.align(elemAlign)
	return at, len(e.b)
}

func (e *enc) endArray(at, start int) {
	binary.LittleEndian.PutUint32(e.b[at:], uint32(len(e.b)-start))
}

func methodCall(serial uint32, path, iface, member, dest, signature string, body []byte) []byte {
	h := &enc{}
	h.byte('l')
	h.byte(1)
	h.byte(0)
	h.byte(1)
	h.u32(uint32(len(body)))
	h.u32(serial)
	at, start := h.beginArray(8)
	h.field(1, "o", path)
	h.field(2, "s", iface)
	h.field(3, "s", member)
	h.field(6, "s", dest)
	if signature != "" {
		h.field(8, "g", signature)
	}
	h.endArray(at, start)
	h.align(8)
	return append(h.b, body...)
}

func transientScopeBody(name string, pid int, slice string) []byte {
	e := &enc{}
	e.str(name)
	e.str("fail")
	at, start := e.beginArray(8)
	e.prop("Description", "s")
	e.str("tuios pane")
	e.prop("PIDs", "au")
	pat, pstart := e.beginArray(4)
	e.u32(uint32(pid))
	e.endArray(pat, pstart)
	if slice != "" {
		e.prop("Slice", "s")
		e.str(slice)
	}
	e.prop("CollectMode", "s")
	e.str("inactive-or-failed")
	e.prop("OOMPolicy", "s")
	e.str("continue")
	e.prop("Delegate", "b")
	e.u32(1)
	e.endArray(at, start)
	at, start = e.beginArray(8)
	e.endArray(at, start)
	return e.b
}

func attachBody(name string, pid int) []byte {
	e := &enc{}
	e.str(name)
	e.str("")
	at, start := e.beginArray(4)
	e.u32(uint32(pid))
	e.endArray(at, start)
	return e.b
}

func awaitReply(r *bufio.Reader, serial uint32) error {
	for {
		typ, reply, errName, body, order, err := readMessage(r)
		if err != nil {
			return err
		}
		if reply != serial || (typ != 2 && typ != 3) {
			continue
		}
		if typ == 2 {
			return nil
		}
		msg := errName
		if len(body) >= 4 {
			if n := int(order.Uint32(body)); 4+n <= len(body) {
				msg += ": " + string(body[4:4+n])
			}
		}
		return refusal(msg)
	}
}

const maxMessage = 1 << 20

func readMessage(r *bufio.Reader) (byte, uint32, string, []byte, binary.ByteOrder, error) {
	fixed := make([]byte, 16)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return 0, 0, "", nil, nil, err
	}
	var order binary.ByteOrder = binary.LittleEndian
	if fixed[0] == 'B' {
		order = binary.BigEndian
	}
	bodyLen := int(order.Uint32(fixed[4:]))
	fieldsLen := int(order.Uint32(fixed[12:]))
	pad := (8 - (16+fieldsLen)%8) % 8
	if bodyLen > maxMessage || fieldsLen > maxMessage {
		return 0, 0, "", nil, nil, errors.New("the user manager sent a message too large")
	}
	rest := make([]byte, fieldsLen+pad+bodyLen)
	if _, err := io.ReadFull(r, rest); err != nil {
		return 0, 0, "", nil, nil, err
	}
	fields := rest[:fieldsLen]
	var reply uint32
	var errName string
	i := 0
	alignTo := func(n int) { i = (i + n - 1) / n * n }
	for i < len(fields) {
		alignTo(8)
		if i+2 > len(fields) {
			break
		}
		code := fields[i]
		sigLen := int(fields[i+1])
		i += 2
		if i+sigLen+1 > len(fields) {
			break
		}
		sig := string(fields[i : i+sigLen])
		i += sigLen + 1
		switch sig {
		case "u":
			alignTo(4)
			if i+4 > len(fields) {
				return 0, 0, "", nil, nil, errors.New("bad header")
			}
			if code == 5 {
				reply = order.Uint32(fields[i:])
			}
			i += 4
		case "s", "o":
			alignTo(4)
			if i+4 > len(fields) {
				return 0, 0, "", nil, nil, errors.New("bad header")
			}
			n := int(order.Uint32(fields[i:]))
			i += 4
			if i+n+1 > len(fields) {
				return 0, 0, "", nil, nil, errors.New("bad header")
			}
			if code == 4 {
				errName = string(fields[i : i+n])
			}
			i += n + 1
		case "g":
			if i >= len(fields) {
				return 0, 0, "", nil, nil, errors.New("bad header")
			}
			n := int(fields[i])
			i += 1 + n + 1
		default:
			return 0, 0, "", nil, nil, errors.New("bad header field type " + sig)
		}
	}
	return fixed[1], reply, errName, rest[fieldsLen+pad:], order, nil
}
