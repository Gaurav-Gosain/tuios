package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const paneViewLeaseRenew = 10 * time.Second

const paneViewSizePoll = 200 * time.Millisecond

const paneViewProbeWait = 1500 * time.Millisecond

const paneViewReset = "\x1b[!p\x1b[?1049l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1004l" +
	"\x1b[?2004l\x1b[=0;1u\x1b[>4m\x1b[?1l\x1b>\x1b(B\x1b[r\x1b[0 q\x1b[?25h\x1b[0m"

const paneViewClear = paneViewReset + "\x1b[H\x1b[2J\x1b[3J"

const (
	paneViewClosed = 3
)

func newPaneViewCommand() *cobra.Command {
	var sessionName, window, size, cwd, name, rexBin string
	var newPane, own, rexWatch bool
	var history int
	var rexDetach string
	cmd := &cobra.Command{
		Use:   "pane-view",
		Short: "Show one pane in this terminal, with no tuios around it",
		Long: `Show one tuios pane in this terminal, with no tuios around it.

The pane's output goes to this terminal as it is, and what you type goes to
the pane. Ctrl-C and every other key reach the program in the pane. Close
this terminal, or end pane-view with a signal, to stop viewing. The pane and
its session keep running.

A TML window, such as tuios tml show --pane opens, shows a surface rather
than a program. pane-view draws the surface as tuios draws it, in your tuios
theme, at the size of this terminal, and gives it your keys, clicks and
pastes. In a popup, an esc the surface does not use closes it. Run inside a
tuios pane, pane-view draws the surface but gives it no input, and its last
line says so. A TML window on another machine (-s HOST:SESSION) shows its
placeholder instead.

pane-view does not attach. With --size follow (the default), the pane takes
this terminal's size while no tuios client shows the session; with several
viewers, the largest. When the last viewer leaves, the pane goes back to its
own size. While a client shows the session, the pane is only made smaller to
fit this terminal. A zoomed pane is different: it takes the whole size of this
terminal, and a client with fewer rows shows the top rows of the pane. With
--size pane, the pane keeps its own size and is only made smaller.

pane-view tells the daemon this terminal's colours and graphics, so a
program in the pane that asks sees this terminal while no client shows the
session.

In a terminal that reads OSC 7501, such as Rex, pane-view reports the pane's
agent state there as one record, and clears it when the state is gone and
when pane-view ends. The pane's own OSC 7501 is then not passed through.

With --new, pane-view opens a new pane and shows it. The pane is in the
session rex unless -s names another, and the session starts with no client
when it is missing. The new pane starts in --cwd, else in this folder. Put a
command after -- to run it in place of the shell.

pane-view --new and --own make the pane belong to this terminal:

- In a Rex block, pane-view tells Rex to run it again after Rex restarts, so
  the block shows the same pane again. tuios must be on your login shell's
  PATH for this.
- When you close the Rex block, the pane ends at once, also while Rex keeps
  the closed block for Undo Close. When Rex quits, stops or crashes, the
  pane keeps running.
- When the program in the pane exits, the pane ends and the Rex block closes.
- SIGUSR1 makes pane-view leave the pane running when its terminal closes.

When pane-view shows a pane, it first writes the pane's history, up to
--history rows, into this terminal's scrollback.

Exit status: the status of the pane's program, 128 plus the signal that
ended it, 3 when the pane's window closed with its program still running
or its TML surface closed, and 1 for an error.`,
		Example: `  # Show the pane named build of the session work
  tuios pane-view -s work -w build

  # Keep the pane at the size the session gives it
  tuios pane-view -s work -w build --size pane

  # Show a pane of the session work on the host build, through the link
  tuios pane-view -s build:work -w agent

  # Open a new pane in the session rex and show it, as a Rex block does
  tuios pane-view --new --cwd ~/src/app`,
		Args: cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			if rexWatch {
				return runRexWatch()
			}
			if rexDetach != "" {
				return runRexDetach(rexDetach)
			}
			if size != "follow" && size != "pane" {
				return errfmt.Errorf("--size takes follow or pane, not %q", size)
			}
			if history < 0 {
				return errfmt.Errorf("--history takes 0 or more rows, not %d", history)
			}
			if name != "" && !newPane {
				return errfmt.Errorf("only pane-view --new takes --name. Name a pane that runs with tuios set-window --name")
			}
			if len(args) > 0 && !newPane {
				return errfmt.Errorf("only pane-view --new takes a command. Put it after --")
			}
			rex := takeRexEnv()
			if newPane {
				return runNewPaneView(sessionName, window, cwd, name, args, size, history, rex, rexBin)
			}
			if window == "" {
				return errfmt.Errorf("pane-view needs a pane: pass -w with its id or name, or --new for a new pane")
			}
			host, sess, win, err := resolveTarget(sessionName, window)
			if err != nil {
				return err
			}
			return runPaneView(paneViewOptions{host: host, session: sess, window: win, follow: size == "follow", own: own, history: history, rex: rex, rexBin: rexBin})
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "The pane to show, by id or name")
	cmd.Flags().StringVar(&size, "size", "follow", "follow: the pane takes this terminal's size when it can. pane: the pane keeps its size")
	cmd.Flags().BoolVar(&newPane, "new", false, "Open a new pane and show it. The pane belongs to this terminal")
	cmd.Flags().BoolVar(&own, "own", false, "The pane belongs to this terminal: it ends when you close the terminal on purpose")
	cmd.Flags().StringVar(&name, "name", "", "With --new: the name of the new pane")
	cmd.Flags().StringVar(&cwd, "cwd", "", "With --new: the folder the new pane starts in, or its file:// URL (default: this folder)")
	cmd.Flags().IntVar(&history, "history", 10000, "The most rows of the pane's history to write first")
	cmd.Flags().StringVar(&rexBin, "rex-bin", "", "The tuios that Rex runs again in this block after Rex restarts")
	_ = cmd.Flags().MarkHidden("rex-bin")
	cmd.Flags().BoolVar(&rexWatch, "rex-watch", false, "Watch the Rex server and end the pane of each block that closes")
	_ = cmd.Flags().MarkHidden("rex-watch")
	cmd.Flags().StringVar(&rexDetach, "rex-detach", "", "Keep the pane of this Rex block running when the block closes")
	_ = cmd.Flags().MarkHidden("rex-detach")
	return cmd
}

type paneViewOptions struct {
	host, session, window string
	follow, own           bool
	history               int
	rex                   rexEnv
	rexBin                string
}

func paneViewCwd(cwd string) (string, error) {
	if len(cwd) < len("file://") || !strings.EqualFold(cwd[:len("file://")], "file://") {
		return cwd, nil
	}
	dir, host, ok := session.ParseCwdAnnouncement(cwd)
	switch {
	case !ok:
		return "", errfmt.Errorf("--cwd %s is not a folder URL. Give a folder on this machine", cwd)
	case host != "":
		return "", errfmt.Errorf("--cwd %s is a folder on %s. Give a folder on this machine", cwd, host)
	}
	return dir, nil
}

func runNewPaneView(sessionName, window, cwd, name string, command []string, size string, history int, rex rexEnv, rexBin string) error {
	if window != "" {
		return errfmt.Errorf("pane-view --new opens its own pane. Leave out -w")
	}
	if strings.Contains(sessionName, ":") {
		return errfmt.Errorf("pane-view --new opens a pane on this machine only. Name a session without a machine")
	}
	if sessionName == "" {
		sessionName = paneViewBackendSession
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	} else if dir, err := paneViewCwd(cwd); err != nil {
		return err
	} else {
		cwd = dir
	}
	cols, rows := 80, 24
	if c, r, err := term.GetSize(int(os.Stdout.Fd())); err == nil && c > 0 && r > 0 {
		cols, rows = c, r
	}
	id, err := createBackendPane(sessionName, cwd, name, command, cols, rows)
	if err != nil {
		return err
	}
	if rex.block != "" {
		_ = os.Setenv("REX_BLOCK", rex.block)
	}
	if rex.token != "" {
		_ = os.Setenv("OSC7577_TOKEN", rex.token)
	}
	if err := execOwned(sessionName, id, size, history, rexBin); err != nil {
		_ = os.Unsetenv("OSC7577_TOKEN")
		_ = os.Unsetenv("REX_BLOCK")
		return runPaneView(paneViewOptions{session: sessionName, window: id, follow: size == "follow", own: true, history: history, rex: rex, rexBin: rexBin})
	}
	return nil
}

type paneView struct {
	host      string
	session   string
	sessionID string
	window    string
	follow    bool
	own       bool
	history   int
	rex       rexEnv
	rexBin    string
	detached  atomic.Bool
	leaving   atomic.Bool
	rexView   string
	keepPane  atomic.Bool
	paneMu    sync.Mutex
	paneDone  bool
	sigs      chan os.Signal
	ending    atomic.Bool
	histFirst int64
	histIDs   bool
	viewer    *session.ViewerReport
	in        *os.File
	out       *os.File
	keys      <-chan []byte
	pending   []byte

	outMu                               sync.Mutex
	between, statusOn                   bool
	statusWant, statusSent, statusTitle string

	mu     sync.Mutex
	stream *session.PaneStream
	seq    uint64
	bootID string
	cols   int
	rows   int
	filter queryFilter
}

func runPaneView(o paneViewOptions) error {
	in, out := os.Stdin, os.Stdout
	if !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		return errfmt.Errorf("pane-view needs a terminal on its input and output")
	}
	if win, ok := paneViewTMLTarget(o); ok {
		return runTMLPaneView(o, win)
	}
	v := &paneView{host: o.host, session: o.session, window: o.window, follow: o.follow, own: o.own, history: o.history, rex: o.rex, rexBin: o.rexBin, in: in, out: out}
	v.cols, v.rows = v.termSize()
	if v.rex.block != "" {
		v.cols, v.rows = v.settledSize()
	}

	old, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return errfmt.Errorf("failed to put the terminal in raw mode: %w", err)
	}
	v.rexView = v.rexViewPath()
	var restoreOnce sync.Once
	restore := func() {
		restoreOnce.Do(func() {
			v.dropRexView()
			_, _ = io.WriteString(out, v.clearStatus()+paneViewReset)
			_ = term.Restore(int(in.Fd()), old)
		})
	}
	defer restore()
	v.sigs = make(chan os.Signal, 4)
	signal.Notify(v.sigs, paneViewSignals...)
	go func() {
		for sig := range v.sigs {
			if isDetachSignal(sig) {
				v.detached.Store(true)
				continue
			}
			if v.ending.Load() {
				continue
			}
			closed := isHangupSignal(sig) && v.blockClosedOnPurpose()
			if isHangupSignal(sig) && !closed && !v.detached.Load() {
				v.keepPane.Store(true)
			}
			v.leave(restore, closed, 128+signalNumber(sig))
		}
	}()

	keys := make(chan []byte, 16)
	v.keys = keys
	go readKeys(in, keys)
	v.viewer = v.probe()
	v.viewer.RexBlock = v.rex.block

	reply, err := v.connect()
	if err != nil && v.own && v.host == "" && (verbCode(err, session.ErrVerbWindowNotFound) || verbCode(err, session.ErrVerbSessionNotFound)) {
		reply, err = v.replacePane()
	}
	if err != nil {
		return err
	}
	v.reportResume()
	v.session, v.sessionID, v.window = reply.Session, reply.SessionID, reply.Window
	v.watchRexClose(func() { v.leave(restore, true, 0) })
	if reply.Title != "" && reply.Title != "Terminal "+shortWindowID(reply.Window) {
		_, _ = fmt.Fprintf(out, "\x1b]2;%s\x07", sanitizeTitle(reply.Title))
	}
	v.statusTitle = reply.Title
	v.between = true
	if v.statusOn {
		v.filter.dropStatus = true
		go v.followStatus()
	}

	go v.pumpInput()
	go v.watchSize()
	go v.renewLease()

	for {
		end, err := v.pumpOutput()
		if end == "the daemon stopped" {
			end, err = "", errors.New(end)
		}
		if end != "" {
			ended := paneEnded(end)
			if ended && v.own {
				v.ending.Store(true)
			}
			if c := v.clearResume(); c != "" {
				v.writeOut([]byte(c))
			}
			restore()
			if ended && v.own {
				v.closePane()
				v.closeRexBlock()
			}
			return paneViewExit(end)
		}
		if rerr := v.reconnect(); rerr != nil {
			restore()
			return errfmt.Errorf("lost the pane stream (%v) and could not resume it: %w", err, rerr)
		}
	}
}

func (v *paneView) leave(restore func(), closed bool, code int) {
	if !v.leaving.CompareAndSwap(false, true) {
		return
	}
	if closed {
		if c := v.clearResume(); c != "" {
			v.writeOut([]byte(c))
		}
	}
	restore()
	if closed {
		v.closePane()
	}
	os.Exit(code)
}

func paneEnded(end string) bool {
	return end == "closed" || strings.HasPrefix(end, "exited ") || strings.HasPrefix(end, "killed ")
}

func paneViewExit(end string) error {
	if code, ok := strings.CutPrefix(end, "exited "); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(code)); err == nil {
			if n == 0 {
				return nil
			}
			if n < 0 {
				n = 1
			}
			return &statusError{code: n}
		}
	}
	if sig, ok := strings.CutPrefix(end, "killed "); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(sig)); err == nil && n > 0 {
			return &statusError{code: 128 + n}
		}
	}
	if end == "closed" {
		return &statusError{code: paneViewClosed}
	}
	return errfmt.Errorf("the pane stream ended: %s", end)
}

func (v *paneView) termSize() (int, int) {
	cols, rows, err := term.GetSize(int(v.out.Fd()))
	if err != nil || cols <= 0 || rows <= 0 {
		return 80, 24
	}
	return min(cols, 4096), min(rows, 4096)
}

func readKeys(in *os.File, keys chan<- []byte) {
	buf := make([]byte, session.PaneStreamMaxInput)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			keys <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			close(keys)
			return
		}
	}
}

var paneViewProbeQuery = func() string {
	var b strings.Builder
	b.WriteString("\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b]12;?\x1b\\")
	for i := range 16 {
		fmt.Fprintf(&b, "\x1b]4;%d;?\x1b\\", i)
	}
	b.WriteString("\x1b[>q\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\")
	b.WriteString(paneViewStatusQuery)
	b.WriteString("\x1b[c")
	return b.String()
}()

var (
	probeColor = regexp.MustCompile(`\x1b\](10|11|12|4;(\d+));rgba?:([0-9a-fA-F]+)/([0-9a-fA-F]+)/([0-9a-fA-F]+)(?:/[0-9a-fA-F]+)?(?:\x07|\x1b\\)`)
	probeDA1   = regexp.MustCompile(`\x1b\[\?([0-9;]*)c`)
	probeKitty = regexp.MustCompile(`\x1b_Gi=31;OK\x1b\\`)
)

func (v *paneView) probe() *session.ViewerReport {
	_, _ = io.WriteString(v.out, paneViewProbeQuery)
	var got []byte
	deadline := time.After(paneViewProbeWait)
	for {
		select {
		case b, ok := <-v.keys:
			if !ok {
				return parseProbe(got)
			}
			got = append(got, b...)
			if loc := probeDA1.FindIndex(got); loc != nil {
				v.statusOn = probeStatus(got[:loc[1]])
				r := parseProbe(got[:loc[1]])
				v.pending = stripProbe(got)
				return r
			}
		case <-deadline:
			v.pending = stripProbe(got)
			return parseProbe(got)
		}
	}
}

var probeAnswer = regexp.MustCompile(`\x1b[\]P_][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[\?[0-9;]*c`)

func stripProbe(b []byte) []byte {
	return probeAnswer.ReplaceAll(b, nil)
}

func parseProbe(b []byte) *session.ViewerReport {
	r := &session.ViewerReport{}
	var pal [16]string
	for _, m := range probeColor.FindAllSubmatch(b, -1) {
		hex := "#" + probeHex(m[3]) + probeHex(m[4]) + probeHex(m[5])
		switch string(m[1]) {
		case "10":
			r.Fg = hex
		case "11":
			r.Bg = hex
		default:
			if i, err := strconv.Atoi(string(m[2])); err == nil && i >= 0 && i < 16 {
				pal[i] = hex
			}
		}
	}
	if pal != [16]string{} {
		r.Palette = strings.Join(pal[:], ",")
	}
	if m := probeDA1.FindSubmatch(b); m != nil {
		for p := range strings.SplitSeq(string(m[1]), ";") {
			if p == "4" {
				r.Sixel = true
			}
		}
	}
	r.Kitty = probeKitty.Match(b)
	return r
}

func probeHex(c []byte) string {
	n, err := strconv.ParseUint(string(c), 16, 32)
	if err != nil || len(c) == 0 {
		return "00"
	}
	maxv := uint64(1)<<(4*len(c)) - 1
	return fmt.Sprintf("%02x", n*255/maxv)
}

type errPaneViewPermanent struct{ err error }

func (e *errPaneViewPermanent) Error() string { return e.err.Error() }
func (e *errPaneViewPermanent) Unwrap() error { return e.err }

var permanentCodes = map[string]bool{
	session.ErrVerbWindowNotFound:  true,
	session.ErrVerbSessionNotFound: true,
	session.ErrVerbInvalidParams:   true,
	session.ErrVerbForbidden:       true,
}

func (v *paneView) dial() (*session.VerbClient, error) {
	if v.host == "" {
		return dialVerb()
	}
	if err := ensureDaemon(); err != nil {
		return nil, err
	}
	client, _, err := session.DialVerbClientThroughHost(v.host, version)
	if err != nil {
		return nil, explainHostConnectError(v.host, err)
	}
	return client, nil
}

func (v *paneView) connect() (session.PaneStreamReply, error) {
	client, err := v.dial()
	if err != nil {
		return session.PaneStreamReply{}, err
	}
	params := map[string]any{"window": v.window, "lease_cols": v.cols, "lease_rows": v.rows, "fit": v.follow, "row_ids": v.history > 0 && v.host == ""}
	if v.viewer != nil {
		params["viewer"] = v.viewer
	}
	if v.sessionID != "" {
		params["session_id"] = v.sessionID
	} else if v.session != "" {
		params["session"] = v.session
	}
	v.mu.Lock()
	if v.bootID != "" {
		params["from_seq"] = v.seq
		params["boot_id"] = v.bootID
	}
	v.mu.Unlock()
	stream, reply, err := client.OpenPaneStream(params)
	if err != nil {
		_ = client.Close()
		var verr *session.VerbCallError
		if errors.As(err, &verr) && permanentCodes[verr.Code] {
			return reply, &errPaneViewPermanent{err: err}
		}
		return reply, err
	}
	v.mu.Lock()
	v.stream = stream
	v.bootID = reply.BootID
	v.seq = reply.Seq
	v.mu.Unlock()
	return reply, nil
}

func (v *paneView) reconnect() error {
	var err error
	for attempt := range 20 {
		time.Sleep(time.Duration(min(200*(attempt+1), 2000)) * time.Millisecond)
		if _, err = v.connect(); err == nil {
			return nil
		}
		if _, ok := errors.AsType[*errPaneViewPermanent](err); ok {
			return err
		}
	}
	return err
}

func (v *paneView) current() *session.PaneStream {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.stream
}

func (v *paneView) pumpOutput() (string, error) {
	stream := v.current()
	for {
		kind, payload, err := stream.ReadFrame()
		if err != nil {
			return "", err
		}
		switch kind {
		case session.PaneFrameHistory:
			if len(payload) >= 8 {
				v.histFirst, v.histIDs = int64(binary.BigEndian.Uint64(payload[:8])), true
			}
		case session.PaneFrameSnapshot:
			seq, _ := session.PaneFrameSeq(payload)
			v.setSeq(seq)
			if len(payload) >= 12 {
				v.writeOut([]byte(paneViewClear))
				v.filter = queryFilter{dropStatus: v.statusOn}
				if v.histIDs {
					v.histIDs = false
					older := v.olderHistory(v.histFirst)
					_, termRows := v.size()
					v.writeOut(v.filter.Write(historyPush(older, max(termRows, int(binary.BigEndian.Uint16(payload[10:12]))))))
				}
				v.writeOut(v.filter.Write(payload[12:]))
			}
		case session.PaneFrameOutput:
			seq, _ := session.PaneFrameSeq(payload)
			if len(payload) >= 8 {
				v.writeOut(v.filter.Write(payload[8:]))
			}
			v.setSeq(seq)
		case session.PaneFrameResize:
			seq, _ := session.PaneFrameSeq(payload)
			v.setSeq(seq)
		case session.PaneFrameError:
			var e struct {
				Code string `json:"code"`
			}
			if jsonx.Unmarshal(payload, &e) == nil && e.Code == session.ErrVerbLeaseExpired {
				cols, rows := v.size()
				_ = stream.Lease(cols, rows)
			}
		case session.PaneFrameEnd:
			_ = stream.Close()
			return string(payload), nil
		}
	}
}

func (v *paneView) setSeq(seq uint64) {
	v.mu.Lock()
	v.seq = seq
	v.mu.Unlock()
}

func (v *paneView) size() (int, int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.cols, v.rows
}

func (v *paneView) pumpInput() {
	var f inputFilter
	if out := f.Write(v.pending); len(out) > 0 {
		_ = v.current().Input(out)
	}
	forwardKeys(&f, v.keys, func(b []byte) {
		if err := v.current().Input(b); err != nil {
			time.Sleep(50 * time.Millisecond)
		}
	})
	v.sigs <- paneViewHangup
}

func (v *paneView) watchSize() {
	for range time.Tick(paneViewSizePoll) {
		cols, rows := v.termSize()
		v.mu.Lock()
		changed := cols != v.cols || rows != v.rows
		v.cols, v.rows = cols, rows
		v.mu.Unlock()
		if changed {
			_ = v.current().Lease(cols, rows)
		}
	}
}

func (v *paneView) renewLease() {
	for range time.Tick(paneViewLeaseRenew) {
		cols, rows := v.size()
		_ = v.current().Lease(cols, rows)
	}
}

func sanitizeTitle(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}
