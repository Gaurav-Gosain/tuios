package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	paneLogDefaultMaxMB = 16
	paneLogMaxMB        = 1024
	paneLogMinBytes     = 4096
	paneLogDefaultKeep  = 3
	paneLogMaxKeep      = 20
	maxPanePipes        = 32
	maxPipeCommand      = 4096
	pipeStopWait        = 2 * time.Second
	paneLogDirName      = "pane-logs"
)

// ErrVerbNoPipe is the code of stop-pipe-pane on a pane that has no pipe.
const ErrVerbNoPipe = "no_pipe"

const (
	pipeKindFile    = "file"
	pipeKindCommand = "command"
)

type panePipeTable struct {
	mu sync.Mutex
	m  map[string]*panePipe

	dir   atomic.Pointer[string]
	maxMB atomic.Int64
	keep  atomic.Int64
}

type panePipe struct {
	d      *Daemon
	pty    *PTY
	window string
	kind   string
	subID  string
	sub    *ptySubscriber
	pos    int64

	path     string
	f        *os.File
	maxBytes int64
	keep     int
	size     int64

	command string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	cancel  context.CancelFunc
	exited  chan struct{}
	input   bool
	output  bool

	bytes   int64
	started time.Time
	stop    chan string
	done    chan struct{}
	reason  string
	err     error
}

// SetPaneLogDefaults sets the folder, cap and keep count a new pane log uses
// when its caller names none: [daemon] pane_log_dir, pane_log_max_mb and
// pane_log_keep. Zero values use the built-in defaults.
func (d *Daemon) SetPaneLogDefaults(dir string, maxMB, keep int) {
	d.panePipes.dir.Store(&dir)
	d.panePipes.maxMB.Store(int64(maxMB))
	d.panePipes.keep.Store(int64(keep))
}

func (d *Daemon) paneLogDir() string {
	if p := d.panePipes.dir.Load(); p != nil && *p != "" {
		if dir, verr := expandPath(*p); verr == nil {
			return dir
		}
	}
	return filepath.Join(filepath.Dir(DefaultDaemonLogPath()), paneLogDirName)
}

func (d *Daemon) paneLogMaxBytes() int64 {
	mb := d.panePipes.maxMB.Load()
	if mb <= 0 {
		mb = paneLogDefaultMaxMB
	}
	return min(mb, paneLogMaxMB) << 20
}

func (d *Daemon) paneLogKeep() int {
	k := int(d.panePipes.keep.Load())
	if k <= 0 {
		k = paneLogDefaultKeep
	}
	return min(k, paneLogMaxKeep)
}

func (p *panePipe) summary() map[string]any {
	out := map[string]any{
		"window":     p.window,
		"kind":       p.kind,
		"started_at": p.started.UTC().Format(time.RFC3339),
	}
	if p.kind == pipeKindFile {
		out["path"] = p.path
		out["max_bytes"] = p.maxBytes
		out["keep"] = p.keep
	} else {
		out["command"] = p.command
		out["input"] = p.input
		out["output"] = p.output
	}
	select {
	case <-p.done:
		out["bytes"] = p.bytes
		out["reason"] = p.reason
	default:
	}
	return out
}

var testHookPipeReplace func()

type pipePaneParams struct {
	Session  string `json:"session"`
	Window   string `json:"window"`
	Out      string `json:"out"`
	Log      bool   `json:"log"`
	Command  string `json:"command"`
	Input    bool   `json:"input"`
	Output   bool   `json:"output"`
	Toggle   bool   `json:"toggle"`
	MaxBytes int64  `json:"max_bytes"`
	Keep     int    `json:"keep"`
}

func (d *Daemon) verbPipePane(cs *connState, params json.RawMessage) (any, *verbError) {
	var p pipePaneParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	forms := 0
	for _, set := range []bool{p.Out != "", p.Log, p.Command != ""} {
		if set {
			forms++
		}
	}
	if forms != 1 {
		return nil, invalidParam("out", "pipe-pane needs one of out (a file), log (a new file in the default folder) or command.")
	}
	if p.Command != "" && (len(p.Command) > maxPipeCommand || strings.ContainsRune(p.Command, 0)) {
		return nil, invalidParam("command", "command must be at most "+strconv.Itoa(maxPipeCommand)+" bytes, with no NUL byte.")
	}
	if p.Command == "" && (p.Input || p.Output) {
		return nil, invalidParam("input", "input and output apply to a command only.")
	}
	if verr := d.pipeCommandLinkRefusal(cs, p.Command, p.Input); verr != nil {
		return nil, verr
	}
	maxBytes, keep := p.MaxBytes, p.Keep
	if maxBytes == 0 {
		maxBytes = d.paneLogMaxBytes()
	}
	if maxBytes < paneLogMinBytes || maxBytes > paneLogMaxMB<<20 {
		return nil, invalidParam("max_bytes", "max_bytes must be between "+strconv.Itoa(paneLogMinBytes)+" and "+strconv.Itoa(paneLogMaxMB<<20)+".")
	}
	if keep == 0 {
		keep = d.paneLogKeep()
	}
	if keep < 1 || keep > paneLogMaxKeep {
		return nil, invalidParam("keep", "keep must be between 1 and "+strconv.Itoa(paneLogMaxKeep)+".")
	}
	if p.Out != "" {
		if p.Out == "~" || hasControl(p.Out) {
			return nil, invalidParam("out", "out must be the absolute path of the log file, or one that starts with ~.")
		}
		out, verr := expandPath(p.Out)
		if verr != nil {
			return nil, invalidParam("out", verr.Message)
		}
		p.Out = out
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	win, pty, verr := d.recordTarget(sess, p.Window)
	if verr != nil {
		return nil, verr
	}
	if p.Log {
		p.Out = filepath.Join(d.paneLogDir(), paneLogName(sess.Name(), win, time.Now()))
		if err := os.MkdirAll(filepath.Dir(p.Out), 0o700); err != nil {
			return nil, fileError("pipe-pane", filepath.Dir(p.Out), err)
		}
	}

	d.panePipes.mu.Lock()
	defer d.panePipes.mu.Unlock()
	if d.panePipes.m == nil {
		d.panePipes.m = map[string]*panePipe{}
	}
	for {
		cur := d.panePipes.m[pty.ID]
		if cur == nil {
			break
		}
		d.panePipes.mu.Unlock()
		if testHookPipeReplace != nil {
			testHookPipeReplace()
		}
		cur.end("replaced")
		<-cur.done
		d.panePipes.mu.Lock()
		if p.Toggle {
			out := cur.summary()
			out["type"] = "pipe_closed"
			return out, nil
		}
	}
	if len(d.panePipes.m) >= maxPanePipes {
		return nil, newVerbError(ErrVerbBusy, "pipe-pane: "+strconv.Itoa(maxPanePipes)+" pane pipes run already. Stop one first")
	}

	pp := &panePipe{
		d: d, pty: pty, window: win.ID,
		subID: "pipe:" + pty.ID,
		stop:  make(chan string, 1),
		done:  make(chan struct{}),
	}
	if p.Command != "" {
		pp.kind, pp.command = pipeKindCommand, p.Command
		pp.input, pp.output = p.Input, p.Output || !p.Input
		if verr := pp.startCommand(); verr != nil {
			return nil, verr
		}
	} else {
		pp.kind, pp.path, pp.maxBytes, pp.keep = pipeKindFile, p.Out, maxBytes, keep
		fsys, verr := d.linkWriteFS(cs, p.Out)
		if verr != nil {
			return nil, verr
		}
		f, err := openPart(fsys, p.Out)
		fsys.Close()
		if err != nil {
			return nil, fileError("pipe-pane", p.Out, err)
		}
		pp.f = f
		if fi, err := f.Stat(); err == nil {
			pp.size = fi.Size()
		}
		if _, err := f.Seek(0, io.SeekEnd); err != nil {
			_ = f.Close()
			return nil, fileError("pipe-pane", p.Out, err)
		}
	}
	if pp.output || pp.kind == pipeKindFile {
		if verr := pp.subscribe(); verr != nil {
			pp.closeSink()
			return nil, verr
		}
	}
	pp.started = time.Now()
	d.panePipes.m[pty.ID] = pp
	pty.logging.Store(pp.sub != nil)
	go pp.run()
	what := pp.path
	if pp.kind == pipeKindCommand {
		what = "a command"
	}
	LogBasic("Pane %s pipes to %s", shortWindowID(win.ID), what)
	out := pp.summary()
	out["type"] = "pipe_open"
	return out, nil
}

func paneLogName(session string, win WindowState, now time.Time) string {
	name := win.CustomName
	if name == "" {
		name = shortWindowID(win.ID)
	}
	clean := func(s string) string {
		s = strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
				return r
			}
			return '-'
		}, s)
		s = strings.Trim(s, "-.")
		if len(s) > 40 {
			s = s[:40]
		}
		return cmp.Or(s, "pane")
	}
	return clean(session) + "-" + clean(name) + "-" + now.Format("20060102-150405") + ".log"
}

func (pp *panePipe) startCommand() *verbError {
	dir, _ := pp.pty.ProcessCwd()
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	ctx, cancel := context.WithCancel(pp.d.ctx)
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = childproc.CommandContext(ctx, "cmd.exe", "/c", pp.command)
	} else {
		cmd = childproc.CommandContext(ctx, "/bin/sh", "-c", pp.command)
	}
	cmd.Dir = dir
	cmd.Env = guestenv.DaemonChild()
	childproc.OwnGroup(cmd)
	cmd.WaitDelay = pipeStopWait
	if pp.output {
		w, err := cmd.StdinPipe()
		if err != nil {
			cancel()
			return newVerbError(ErrVerbInternal, "pipe-pane: "+err.Error())
		}
		pp.stdin = w
	}
	if pp.input {
		cmd.Stdout = pipeInput{pp.pty}
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return newVerbError(ErrVerbInternal, "pipe-pane: tuios could not start the command: "+err.Error())
	}
	pp.cmd, pp.cancel = cmd, cancel
	pp.exited = make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(pp.exited)
	}()
	return nil
}

type pipeInput struct{ pty *PTY }

func (w pipeInput) Write(b []byte) (int, error) { return w.pty.Write(b) }

func (pp *panePipe) subscribe() *verbError {
	for range 50 {
		pp.pty.outputMu.RLock()
		seq := pp.pty.outputSeq
		pp.pty.outputMu.RUnlock()
		if sub, ok := pp.pty.subscribeAt(pp.subID, seq, true); ok {
			sub.noPace.Store(true)
			pp.sub, pp.pos = sub, seq
			return nil
		}
		if pp.pty.ctx.Err() != nil {
			return newVerbError(ErrVerbUnknownPane, "pipe-pane: the pane closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return newVerbError(ErrVerbBusy, "pipe-pane: the pane did not take the pipe. Try again")
}

func (d *Daemon) verbStopPipePane(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	_, pty, verr := d.recordTarget(sess, p.Window)
	if verr != nil {
		return nil, verr
	}
	d.panePipes.mu.Lock()
	pp := d.panePipes.m[pty.ID]
	d.panePipes.mu.Unlock()
	if pp == nil {
		return nil, hintedVerbError(ErrVerbNoPipe, "stop-pipe-pane: the pane has no pipe", &VerbHint{
			Detail: "Nothing changed. list-pipe-panes shows the pipes that run.",
		})
	}
	pp.end("stopped")
	<-pp.done
	out := pp.summary()
	out["type"] = "pipe_closed"
	return out, nil
}

func (d *Daemon) verbListPipePanes(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct{}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	d.panePipes.mu.Lock()
	list := make([]map[string]any, 0, len(d.panePipes.m))
	for _, pp := range d.panePipes.m {
		list = append(list, pp.summary())
	}
	d.panePipes.mu.Unlock()
	sortx.SortFunc(list, func(a, b map[string]any) int {
		return cmp.Compare(a["window"].(string), b["window"].(string))
	})
	return map[string]any{"type": "pipes", "pipes": list}, nil
}

func (d *Daemon) stopPipes(reason string) {
	d.panePipes.mu.Lock()
	all := make([]*panePipe, 0, len(d.panePipes.m))
	for _, pp := range d.panePipes.m {
		all = append(all, pp)
	}
	d.panePipes.mu.Unlock()
	for _, pp := range all {
		pp.end(reason)
	}
	for _, pp := range all {
		select {
		case <-pp.done:
		case <-time.After(5 * time.Second):
			LogBasic("The pipe of pane %s did not close in time", shortWindowID(pp.window))
		}
	}
}

func (s *Session) loggedPanes() map[string]bool {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	var out map[string]bool
	for id, p := range s.ptys {
		if p.logging.Load() {
			if out == nil {
				out = make(map[string]bool)
			}
			out[id] = true
		}
	}
	return out
}

func (pp *panePipe) end(reason string) {
	select {
	case pp.stop <- reason:
	default:
	}
	if pp.cancel == nil {
		return
	}
	go func() {
		select {
		case <-pp.done:
		case <-time.After(2 * pipeStopWait):
			pp.cancel()
		}
	}()
}

func (pp *panePipe) run() {
	pp.publish()
	reason := pp.loop()
	pp.finish(reason)
	pp.publish()
}

func (pp *panePipe) publish() {
	if s := pp.pty.owner(); s != nil {
		s.PublishLiveFacts()
	}
}

func (pp *panePipe) loop() string {
	var wake <-chan struct{}
	if pp.sub != nil {
		wake = pp.sub.out.wake
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case reason := <-pp.stop:
			if reason == "stopped" || reason == "replaced" {
				if _, err := pp.takeAll(); err != nil {
					return pp.failed(err)
				}
			}
			return reason
		case <-pp.exited:
			return "command exited"
		case <-tick.C:
			if pp.sub != nil {
				pp.sub.out.trim()
			}
			if pp.pty.ctx.Err() != nil {
				return "closed"
			}
		case <-wake:
			closed, err := pp.takeAll()
			if err != nil {
				return pp.failed(err)
			}
			if closed {
				return pp.exitReason()
			}
		}
		if pp.sub != nil && pp.sub.gapped.Load() && pp.sub.out.len() == 0 {
			pp.recoverGap()
		}
	}
}

func (pp *panePipe) takeAll() (closed bool, err error) {
	if pp.sub == nil {
		return false, nil
	}
	var batch []byte
	for {
		c, ok, isClosed := pp.sub.out.pop()
		if isClosed {
			closed = true
			break
		}
		if !ok {
			break
		}
		if c.isResize() {
			continue
		}
		data := takeChunk(nil, c, pp.sub)
		end := c.end
		if c.frame != nil {
			end = c.frame.end
		}
		if end == 0 {
			end = pp.pos + int64(len(data))
		}
		if end <= pp.pos {
			continue
		}
		if start := end - int64(len(data)); start < pp.pos {
			data = data[pp.pos-start:]
		}
		pp.pos = end
		batch = append(batch, data...)
	}
	pp.pty.wakePacer()
	if len(batch) > 0 {
		err = pp.write(batch)
	}
	return closed, err
}

func (pp *panePipe) write(b []byte) error {
	pp.bytes += int64(len(b))
	if pp.kind == pipeKindCommand {
		_, err := pp.stdin.Write(b)
		return err
	}
	for len(b) > 0 {
		if pp.size >= pp.maxBytes {
			if err := pp.rotate(); err != nil {
				return err
			}
		}
		part := b[:min(int64(len(b)), pp.maxBytes-pp.size)]
		n, err := pp.f.Write(part)
		pp.size += int64(n)
		if err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func (pp *panePipe) rotate() error {
	if err := pp.f.Close(); err != nil {
		return err
	}
	pp.f = nil
	old := func(n int) string { return pp.path + "." + strconv.Itoa(n) }
	_ = os.Remove(old(pp.keep))
	for n := pp.keep - 1; n >= 1; n-- {
		if err := os.Rename(old(n), old(n+1)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(pp.path, old(1)); err != nil {
		return err
	}
	f, err := openPart(fileFS{}, pp.path)
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		_ = f.Close()
		return err
	}
	pp.f, pp.size = f, 0
	return nil
}

func (pp *panePipe) recoverGap() {
	pp.pty.unsubscribeSub(pp.subID, pp.sub)
	if sub, ok := pp.pty.subscribeAt(pp.subID, pp.pos, false); ok {
		sub.noPace.Store(true)
		pp.sub = sub
		return
	}
	lost := pp.pos
	if verr := pp.subscribe(); verr != nil {
		pp.end("closed")
		return
	}
	LogBasic("The pipe of pane %s lost %d bytes it could not keep up with", shortWindowID(pp.window), pp.pos-lost)
}

func (pp *panePipe) failed(err error) string {
	pp.err = err
	if pp.kind == pipeKindCommand {
		return "command exited"
	}
	return "write failed"
}

func (pp *panePipe) exitReason() string {
	if pp.pty.ctx.Err() != nil {
		return "closed"
	}
	if code, exited := pp.pty.ExitStatus(); exited {
		if sig := pp.pty.ExitSignal(); sig > 0 {
			return "killed " + strconv.Itoa(sig)
		}
		return "exited " + strconv.Itoa(code)
	}
	return "closed"
}

func (pp *panePipe) closeSink() {
	if pp.f != nil {
		if err := pp.f.Close(); err != nil && pp.err == nil {
			pp.err = err
		}
		pp.f = nil
	}
	if pp.cmd == nil {
		return
	}
	if pp.stdin != nil {
		_ = pp.stdin.Close()
	}
	select {
	case <-pp.exited:
	case <-time.After(pipeStopWait):
	}
	pp.cancel()
	<-pp.exited
}

func (pp *panePipe) finish(reason string) {
	if pp.sub != nil {
		pp.pty.unsubscribeSub(pp.subID, pp.sub)
	}
	pp.closeSink()
	d := pp.d
	d.panePipes.mu.Lock()
	if d.panePipes.m[pp.pty.ID] == pp {
		delete(d.panePipes.m, pp.pty.ID)
		pp.pty.logging.Store(false)
	}
	d.panePipes.mu.Unlock()
	pp.reason = reason
	if pp.err != nil && pp.kind == pipeKindFile {
		LogBasic("The pipe of pane %s ended: %s: %v", shortWindowID(pp.window), reason, pp.err)
	} else {
		LogBasic("The pipe of pane %s ended: %s", shortWindowID(pp.window), reason)
	}
	close(pp.done)
}

func pipeVerbs() map[string]verbEntry {
	summary := []verbParam{
		{Name: "window", Type: "string"},
		{Name: "kind", Type: "string"},
		{Name: "path", Type: "string"},
		{Name: "max_bytes", Type: "int"},
		{Name: "keep", Type: "int"},
		{Name: "command", Type: "string"},
		{Name: "input", Type: "bool"},
		{Name: "output", Type: "bool"},
		{Name: "started_at", Type: "string"},
		{Name: "bytes", Type: "int"},
		{Name: "reason", Type: "string"},
	}
	return map[string]verbEntry{
		"pipe-pane": {
			scope: scopeDeny,
			link:  needFiles,
			params: []verbParam{
				sessionParam,
				windowParam,
				{Name: "out", Type: "string"},
				{Name: "log", Type: "bool", Default: "false"},
				{Name: "command", Type: "string"},
				{Name: "input", Type: "bool", Default: "false"},
				{Name: "output", Type: "bool", Default: "false"},
				{Name: "toggle", Type: "bool", Default: "false"},
				{Name: "max_bytes", Type: "int", Default: "0"},
				{Name: "keep", Type: "int", Default: "0"},
			},
			returns: summary,
			handler: (*Daemon).verbPipePane,
		},
		"stop-pipe-pane": {
			scope:   scopeDeny,
			link:    needFiles,
			params:  []verbParam{sessionParam, windowParam},
			returns: summary,
			handler: (*Daemon).verbStopPipePane,
		},
		"list-pipe-panes": {
			scope:  scopeGlobal,
			link:   needList,
			params: []verbParam{},
			returns: []verbParam{
				{Name: "pipes", Type: "[]object"},
			},
			handler: (*Daemon).verbListPipePanes,
		},
	}
}

// pipeCommandLinkRefusal refuses the command form of pipe-pane over a link
// that may not start processes here. The verb's static link need is files,
// which covers the file forms; the command form runs /bin/sh -c on this
// machine, so it needs open, and write too when its output is typed into
// the pane.
func (d *Daemon) pipeCommandLinkRefusal(cs *connState, command string, input bool) *verbError {
	if command == "" || cs == nil || !cs.viaLink {
		return nil
	}
	var hosts linkPolicyTable
	if t := d.linkPolicies.Load(); t != nil {
		hosts = *t
	}
	policy := config.LinkPolicyFor(hosts, cs.linkPeer)
	need := []string{config.LinkAllowOpen}
	if input {
		need = append(need, config.LinkAllowWrite)
	}
	for _, n := range need {
		if !policy.Allows(n) {
			from := firstNonEmpty(cs.linkPeer, "the machine at the other end of this link")
			return hintedVerbError(ErrVerbForbidden, "pipe-pane with a command from "+from+" is refused: it starts a program here, and the link does not allow "+n, &VerbHint{
				Detail: "Nothing was started. Add " + n + " to allow in [hosts." + firstNonEmpty(cs.linkPeer, "<peer>") + "] on this machine, or use the out or log form.",
			})
		}
	}
	return nil
}
