package session

import (
	"bufio"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/xpty"
	"github.com/google/uuid"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
)

type hostedPane struct {
	id        string
	pty       xpty.Pty
	cmd       *exec.Cmd
	procStart uint64
	exited    chan struct{}

	closeOnce sync.Once

	window     string
	x11Display string
	callsToken string

	openerLimit *AgentStart
	calls       hostedCalls

	grace       time.Duration
	resumeToken string

	startOnce sync.Once

	out    sync.Mutex
	ring   []byte
	outSeq int64

	connMu     sync.Mutex
	conn       net.Conn
	inputBytes uint64
	pending    bool
	orphan     *time.Timer
	closed     bool

	onEnd func()

	stop                     chan struct{}
	inMu                     sync.Mutex
	winsizeMu                sync.Mutex
	winsizeKeep              winsizeKeep
	wroteXpixel, wroteYpixel int
	kittyLink                *kittyLinkFar
}

func (hp *hostedPane) writeInput(p []byte) {
	hp.inMu.Lock()
	defer hp.inMu.Unlock()
	_, _ = hp.pty.Write(p)
}

type lockedInput struct {
	hp   *hostedPane
	conn net.Conn
}

// Count only bytes accepted from the owner, excluding local terminal replies.
// beginAttach replaces the connection under connMu. A buffered read from the
// previous owner must not change the count or reach the pane after that cut.
// Never hold connMu across a potentially blocking PTY write.
func (w lockedInput) Write(p []byte) (int, error) {
	w.hp.inMu.Lock()
	defer w.hp.inMu.Unlock()
	w.hp.connMu.Lock()
	if w.hp.conn != w.conn {
		w.hp.connMu.Unlock()
		return 0, io.ErrClosedPipe
	}
	w.hp.inputBytes += uint64(len(p))
	w.hp.connMu.Unlock()
	return w.hp.pty.Write(p)
}

type hostedPaneSpec struct {
	Width      int           `json:"width"`
	Height     int           `json:"height"`
	Cwd        string        `json:"cwd,omitempty"`
	Command    []string      `json:"command,omitempty"`
	Term       string        `json:"term,omitempty"`
	ColorTerm  string        `json:"color_term,omitempty"`
	Shell      string        `json:"shell,omitempty"`
	Session    string        `json:"session,omitempty"`
	Window     string        `json:"window,omitempty"`
	Resumable  bool          `json:"resumable,omitempty"`
	Resume     *hostedResume `json:"resume,omitempty"`
	KittyMedia bool          `json:"kitty_media,omitempty"`

	openerLimit *AgentStart
}

type hostedResume struct {
	Pane   string `json:"pane"`
	Token  string `json:"token"`
	Offset int64  `json:"offset"`
}

const (
	hostedPaneMinDim = 1
	hostedPaneMaxDim = 10000
)

func (d *Daemon) registerHostedPane(spec hostedPaneSpec, grace time.Duration, extraEnv []string) (*hostedPane, error) {
	width, height := clampHostedDim(spec.Width), clampHostedDim(spec.Height)

	shell := spec.Shell
	if shell == "" {
		shell = (&Session{config: &SessionConfig{PreferredShell: d.manager.PreferredShell}}).getShell()
	}
	hp := &hostedPane{id: uuid.New().String(), stop: make(chan struct{}), exited: make(chan struct{}), openerLimit: spec.openerLimit}
	if grace > 0 {
		hp.grace = grace
		hp.resumeToken = newHostedCallsToken()
	}
	if hostedWindowIDPattern().MatchString(spec.Window) {
		hp.window = spec.Window
		hp.callsToken = newHostedCallsToken()
	}
	for _, kv := range extraEnv {
		if display, ok := strings.CutPrefix(kv, "DISPLAY="); ok {
			hp.x11Display = display
		}
	}
	env := append(hostedPaneEnv(d, spec, hp), extraEnv...)

	build := func() *exec.Cmd {
		var cmd *exec.Cmd
		if len(spec.Command) > 0 {
			//tuios:allow-exec ptyspawn starts the pane program on a pseudo console
			cmd = exec.Command(spec.Command[0], spec.Command[1:]...)
		} else {
			//tuios:allow-exec ptyspawn starts the pane program on a pseudo console
			cmd = exec.Command(shell)
		}
		cmd.Env = env
		if len(spec.Command) > 0 {
			if marker := panescope.Marker(); marker != "" {
				cmd.Env = append(slices.Clone(env), panescope.Env+"="+marker)
			}
		}
		if spec.Cwd != "" {
			if info, statErr := os.Stat(spec.Cwd); statErr == nil && info.IsDir() {
				cmd.Dir = spec.Cwd
			}
		}
		return cmd
	}
	var (
		pty  xpty.Pty
		cmd  *exec.Cmd
		warm *warmShell
		err  error
	)
	if len(spec.Command) == 0 && d.manager != nil && d.manager.warm.enabled() {
		pty, cmd, warm, err = d.manager.warm.openHosted(width, height, build)
	} else {
		pty, cmd, err = ptyspawn.Spawn(width, height, build, debugLog)
	}
	if err != nil {
		return nil, err
	}
	if warm == nil {
		panescope.Place(cmd.Process.Pid, log.Printf)
	}

	hp.pty, hp.cmd = pty, cmd
	hp.procStart = processStart(cmd.Process)
	if warm != nil && len(warm.raw) > 0 {
		hp.ring = stripTerminalQueries(warm.raw)
		if over := len(hp.ring) - hostedRingSize; over > 0 {
			hp.ring = hp.ring[over:]
		}
		hp.outSeq = int64(len(hp.ring))
		warm.raw = nil
	}
	id := hp.id
	hp.onEnd = func() {
		d.hostedPanesMu.Lock()
		if d.hostedPanes[id] == hp {
			delete(d.hostedPanes, id)
		}
		d.hostedPanesMu.Unlock()
		if hp.x11Display != "" {
			d.dropIdleX11Holds()
		}
		if warm != nil {
			_ = os.Remove(warm.envFile)
		}
	}

	d.hostedPanesMu.Lock()
	if d.hostedPanesShut {
		d.hostedPanesMu.Unlock()
		_ = cmd.Process.Kill()
		_ = pty.Close()
		_ = cmd.Wait()
		return nil, errHandoffHostedOpen
	}
	if d.hostedPanes == nil {
		d.hostedPanes = make(map[string]*hostedPane)
	}
	d.hostedPanes[hp.id] = hp
	d.hostedPanesMu.Unlock()

	return hp, nil
}

func releaseSlave(pty xpty.Pty) {
	slaved, ok := pty.(interface{ Slave() *os.File })
	if !ok {
		return
	}
	if f := slaved.Slave(); f != nil {
		_ = f.Close()
	}
}

func clampHostedDim(v int) int {
	if v < hostedPaneMinDim {
		return 80
	}
	if v > hostedPaneMaxDim {
		return hostedPaneMaxDim
	}
	return v
}

func hostedPaneEnv(d *Daemon, spec hostedPaneSpec, hp *hostedPane) []string {
	env := guestenv.WithoutHostMultiplexer(os.Environ())

	term := guestenv.PaneTerm(spec.Term)
	colorTerm := spec.ColorTerm
	if colorTerm == "" {
		colorTerm = "truecolor"
	}
	env = append(env, "TERM="+term, "COLORTERM="+colorTerm)
	env = append(env, "TERM_PROGRAM="+guestenv.TermProgramFor(spec.Command, false, false))
	env = append(env, "TERM_PROGRAM_VERSION="+guestenv.TermProgramVersion())
	if spec.Session != "" {
		env = append(env, envvars.SessionRemote+"="+spec.Session)
	}
	if host := d.hostedPaneHostName(); host != "" {
		env = append(env, envvars.Host+"="+host)
	}
	env = append(env, "TUIOS_PANE_HOSTED=1")
	if hp != nil && hp.window != "" {
		env = append(env, envvars.PaneID+"="+hp.window)
	}
	return env
}

func (d *Daemon) hostedPaneHostName() string {
	if d.manager != nil {
		return d.manager.HostName()
	}
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return name
}

func (d *Daemon) lookupHostedPane(id string) *hostedPane {
	d.hostedPanesMu.Lock()
	defer d.hostedPanesMu.Unlock()
	return d.hostedPanes[id]
}

func (d *Daemon) forgetHostedPane(id string) {
	d.hostedPanesMu.Lock()
	hp := d.hostedPanes[id]
	delete(d.hostedPanes, id)
	d.hostedPanesMu.Unlock()
	if hp != nil {
		hp.close()
	}
}

func (d *Daemon) closeHostedPanes() {
	d.hostedPanesMu.Lock()
	panes := make([]*hostedPane, 0, len(d.hostedPanes))
	for id, hp := range d.hostedPanes {
		panes = append(panes, hp)
		delete(d.hostedPanes, id)
	}
	d.hostedPanesMu.Unlock()
	for _, hp := range panes {
		hp.close()
	}
}

func (hp *hostedPane) resize(width, height, xpixel, ypixel int) error {
	clampPx := func(v int) int { return min(max(v, 0), 65535) }
	hp.winsizeMu.Lock()
	defer hp.winsizeMu.Unlock()
	return hp.writeWinsizeLocked(clampHostedDim(width), clampHostedDim(height), clampPx(xpixel), clampPx(ypixel))
}

func (hp *hostedPane) writeWinsizeLocked(width, height, xpixel, ypixel int) error {
	oldW, oldH, readOld := kernelCells(hp.pty)
	if err := ptyspawn.SetWinsize(hp.pty, width, height, xpixel, ypixel); err != nil {
		return err
	}
	hp.winsizeKeep.wrote(oldW, oldH, readOld, width, height, time.Now())
	hp.wroteXpixel, hp.wroteYpixel = xpixel, ypixel
	return nil
}

func (hp *hostedPane) keepWinsize() {
	if !hp.winsizeKeep.armed.Load() {
		return
	}
	hp.winsizeMu.Lock()
	defer hp.winsizeMu.Unlock()
	w, h, ok := kernelCells(hp.pty)
	if !ok || !hp.winsizeKeep.check(w, h, time.Now()) {
		return
	}
	k := &hp.winsizeKeep
	LogBasic("Pane %s put its window size back to %dx%d over %dx%d; written again", shortID(hp.id), w, h, k.wroteW, k.wroteH)
	if err := hp.writeWinsizeLocked(k.wroteW, k.wroteH, hp.wroteXpixel, hp.wroteYpixel); err != nil {
		debugLog("[DEBUG] Pane %s: writing the window size %dx%d again failed: %v", shortID(hp.id), k.wroteW, k.wroteH, err)
	}
}

func (hp *hostedPane) close() {
	hp.closeOnce.Do(func() {
		hp.connMu.Lock()
		hp.closed = true
		c := hp.conn
		hp.conn = nil
		if hp.orphan != nil {
			hp.orphan.Stop()
			hp.orphan = nil
		}
		hp.connMu.Unlock()
		if c != nil {
			_ = c.Close()
		}
		if hp.stop != nil {
			close(hp.stop)
		}
		hp.calls.close()
		if hp.cmd != nil && hp.cmd.Process != nil && !hp.hasExited() {
			killPaneTree(hp.cmd.Process, hp.exited)
		}
		_ = hp.pty.Close()
		if hp.onEnd != nil {
			hp.onEnd()
		}
	})
}

func (hp *hostedPane) hasExited() bool {
	select {
	case <-hp.exited:
		return true
	default:
		return false
	}
}

func (d *Daemon) relayHostedPane(cs *connState, br *bufio.Reader, hp *hostedPane, resume *int64) {
	conn := cs.conn
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})

	if resume == nil {
		start, _, ok := hp.beginAttach(conn, 0, true)
		if !ok {
			_ = conn.Close()
			return
		}
		resume = &start
	}
	if !hp.finishAttach(conn, *resume) {
		_ = conn.Close()
		return
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-d.ctx.Done():
			hp.close()
		case <-cs.done:
		case <-done:
			return
		}
		_ = conn.Close()
	}()

	_, _ = io.Copy(lockedInput{hp, conn}, br)
	close(done)
	hp.detach(conn)
}

func (hp *hostedPane) foreground() (foregroundInfo, bool) {
	if hp.cmd == nil || hp.cmd.Process == nil {
		return foregroundInfo{}, false
	}
	shellPID := hp.cmd.Process.Pid
	info, running := foregroundProcess(shellPID)
	info.shellPID = shellPID
	return info, running
}

func (hp *hostedPane) processCwd() (string, bool) {
	if hp.cmd == nil || hp.cmd.Process == nil {
		return "", false
	}
	return ptyspawn.ProcessCwd(hp.cmd.Process.Pid)
}
