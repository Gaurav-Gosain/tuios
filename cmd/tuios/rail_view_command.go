package main

import (
	"bufio"
	"context"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/input"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func newRailViewCommand() *cobra.Command {
	var fit bool
	cmd := &cobra.Command{
		Use:   "rail-view",
		Short: "Show the tuios rail alone in this terminal",
		Long: `Show the tuios rail alone in this terminal: the sessions, panes, agents,
files and machines of the tuios daemon on this machine, with their state.
The rail draws as it does in tuios, at the full size of this terminal. It
reads the [sidebar] sections, the keys and the theme of your tuios config.

rail-view does not attach. It is no client of any session, so the size of
each pane does not change.

One session is selected, and the terminals section lists its panes. At the
start it is the session rex, else the first session. The filter, the sort,
the folds, the files section and the mouse wheel work as in the tuios rail.
The rail keys work, and the rail always has the keyboard.

In a Rex block, a row shows what it names in Rex:

- A pane or an agent: Rex focuses the block that shows the pane, or shows
  the pane in a new split.
- A session, also one on another machine: Rex focuses a block that shows a
  pane of the session, or shows each pane of the session in a new tab.
- A file: the file opens in the file editor of the sidebar settings, in a
  new split.
- The mail of the agents: the mail opens in the tuios client that shows the
  session, or in a new split with a tuios client.
- The reply key on an agent: Rex asks for the answer to the agent.
- The "+" of the terminals section: a new pane of the selected session in
  a new split.

The files section lists the folder of the focused Rex block.

This needs the tuios integration for Rex. Outside Rex, a row that shows a
pane does nothing.

Press q or Ctrl-C to quit.`,
		Example: `  # Show the rail in a narrow Rex split
  rex do tuios_rail_view

  # Show the rail in this terminal
  tuios rail-view`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runRailView(fit)
		},
	}
	cmd.Flags().BoolVar(&fit, "fit", false, "In a Rex block, set the width of the block to the rail width of the tuios config")
	return cmd
}

func runRailView(fit bool) error {
	if running, err := session.DaemonAvailable(); err != nil {
		return err
	} else if !running {
		return errfmt.Errorf("the tuios daemon is not running. Start tuios, then run rail-view again")
	}
	client := session.NewTUIClient()
	if err := client.Connect(version, 80, 24); err != nil {
		return explainDialError(err)
	}
	defer func() { _ = client.Close() }()
	userConfig, settings := loadAndApplyConfig()
	settings.SidebarSections = railViewSections(settings.SidebarSections)
	m := app.NewOS(app.OSOptions{
		Client: app.ClientLocal, DaemonClient: client, KeybindRegistry: config.NewKeybindRegistry(userConfig),
		UserConfig: userConfig, Settings: settings,
	})
	opt := app.RailOptions{Key: func(msg tea.KeyPressMsg, o *app.OS) tea.Cmd {
		_, cmd := input.HandleSidebarKey(msg, o)
		return cmd
	}}
	var rex *rexRail
	if block := os.Getenv("REX_BLOCK"); block != "" {
		rex = &rexRail{bin: rexProgram(rexEnv{bin: os.Getenv("REX_BIN_DIR")}), block: block}
		opt.Host = rex
		if fit {
			opt.Fit = rex.fit
		}
	}
	p := tea.NewProgram(app.NewRailView(m, client, opt), app.ProgramOptions()...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if rex != nil && rex.bin != "" {
		go rex.watchFocus(ctx, func(f app.RailFocus) { p.Send(f) })
	}
	_, err := p.Run()
	return err
}

func railViewSections(source string) string {
	if source == "" {
		source = config.SidebarDefaultSections
	}
	var kept []string
	for _, e := range config.ParseSidebarSections(source) {
		if e.Name == "pane" {
			continue
		}
		if e.Share > 0 {
			kept = append(kept, e.Name+":"+strconv.Itoa(e.Share))
		} else {
			kept = append(kept, e.Name)
		}
	}
	return strings.Join(kept, ",")
}

type rexRail struct {
	bin, block string
}

const rexRailWait = 10 * time.Second

func (r *rexRail) rex(timeout time.Duration, args ...string) ([]byte, error) {
	if r.bin == "" {
		return nil, errfmt.Errorf("rex is not on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return childproc.CommandContext(ctx, r.bin, append([]string{"--autostart=false"}, args...)...).CombinedOutput()
}

func (r *rexRail) do(timeout time.Duration, action string, args ...string) error {
	out, err := r.rex(timeout, append([]string{"do", "-b", r.block, action}, args...)...)
	if err != nil {
		return errfmt.Errorf("could not do it in Rex: %s", lastLine(out, err))
	}
	return nil
}

func lastLine(out []byte, err error) string {
	s := strings.TrimSpace(string(out))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimPrefix(s, "Error: ")
	if s == "" {
		return err.Error()
	}
	return s
}

func hostSession(host, name string) string {
	if host == "" {
		return name
	}
	return host + ":" + name
}

func (r *rexRail) ShowPane(host, sessionName, window string) error {
	return r.do(rexRailWait, "tuios_rail", "session="+hostSession(host, sessionName), "window="+window)
}

func (r *rexRail) ShowSession(host, sessionName string) error {
	return r.do(rexRailWait, "tuios_rail", "session="+hostSession(host, sessionName), "show=session")
}

func (r *rexRail) NewPane(sessionName string) error {
	return r.do(rexRailWait, "tuios_rail", "session="+sessionName, "show=new")
}

func (r *rexRail) NewRemoteSession(host, sessionName string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := childproc.CommandContext(ctx, self, "new", "--host", host, sessionName, "--detach").CombinedOutput()
	if err != nil {
		return errfmt.Errorf("could not make the session on %s: %s", host, lastLine(out, err))
	}
	return r.ShowSession(host, sessionName)
}

func (r *rexRail) OpenFile(sessionName, dir, path string, editor []string) error {
	argv, err := jsonx.Marshal(editor)
	if err != nil {
		return err
	}
	return r.do(rexRailWait, "tuios_rail", "session="+sessionName, "show=file", "file="+path, "folder="+dir, "editor="+string(argv))
}

func (r *rexRail) OpenMail(sessionName, window string) error {
	args := []string{"session=" + sessionName, "show=mail"}
	if window != "" {
		args = append(args, "window="+window)
	}
	return r.do(time.Minute, "tuios_rail", args...)
}

func (r *rexRail) Answer(sessionName, window string) error {
	return r.do(10*time.Minute, "tuios_answer", "session="+sessionName, "window="+window)
}

func (r *rexRail) OpenURL(rawURL string) error {
	out, err := r.rex(rexRailWait, "open", rawURL)
	if err != nil {
		return errfmt.Errorf("could not open the link in Rex: %s", lastLine(out, err))
	}
	return nil
}

func (r *rexRail) fit(want, have int) {
	_ = r.do(rexRailWait, "tuios_rail_view", "columns="+strconv.Itoa(want), "have="+strconv.Itoa(have))
}

func (r *rexRail) watchFocus(ctx context.Context, send func(app.RailFocus)) {
	sid := r.sessionID()
	if sid == "" {
		return
	}
	var mu sync.Mutex
	last := ""
	check := func() {
		mu.Lock()
		defer mu.Unlock()
		block := r.focusedBlock(sid)
		if block == "" || block == r.block || block == last {
			return
		}
		last = block
		send(r.blockFocus(block))
	}
	check()
	cmd := childproc.CommandContext(ctx, r.bin, "--autostart=false", "events", "-s", sid, "--json")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	defer func() { _ = cmd.Wait() }()
	lines := bufio.NewScanner(out)
	lines.Buffer(make([]byte, 64*1024), 1<<20)
	for lines.Scan() {
		if strings.Contains(lines.Text(), "session_view_changed") {
			check()
		}
	}
	_ = lines.Err()
}

func (r *rexRail) sessionID() string {
	out, err := r.rex(rexRailWait, "api", "call", "target.resolve", `{"kinds":["session"],"queries":[`+strconv.Quote(r.block)+`]}`)
	if err != nil {
		return ""
	}
	var res struct {
		Results []struct {
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	if jsonx.Unmarshal(out, &res) != nil || len(res.Results) == 0 {
		return ""
	}
	return res.Results[0].Target.Session
}

func (r *rexRail) focusedBlock(sid string) string {
	out, err := r.rex(rexRailWait, "api", "call", "session.view", `{"session_id":`+strconv.Quote(sid)+`}`)
	if err != nil {
		return ""
	}
	var view struct {
		Windows []struct {
			Focused string `json:"focused_block_id"`
			Layers  []struct {
				Blocks []struct {
					ID string `json:"block_id"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if jsonx.Unmarshal(out, &view) != nil {
		return ""
	}
	for _, w := range view.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.ID == r.block {
					return w.Focused
				}
			}
		}
	}
	return ""
}

func (r *rexRail) blockFocus(block string) app.RailFocus {
	var proc struct {
		Foreground struct {
			PID int    `json:"pid"`
			Cwd string `json:"cwd"`
		} `json:"foreground"`
	}
	if out, err := r.rex(rexRailWait, "block", "call", "-b", block, "process"); err == nil {
		_ = jsonx.Unmarshal(out, &proc)
	}
	if f, ok := tuiosFocus(block, proc.Foreground.PID); ok {
		return f
	}
	var pwd struct {
		Pwd string `json:"pwd"`
	}
	if out, err := r.rex(rexRailWait, "block", "call", "-b", block, "pwd"); err == nil && jsonx.Unmarshal(out, &pwd) == nil {
		if dir := localFileURLPath(pwd.Pwd); dir != "" {
			return app.RailFocus{Dir: dir}
		}
	}
	return app.RailFocus{Dir: proc.Foreground.Cwd}
}

func tuiosFocus(block string, pid int) (app.RailFocus, bool) {
	c, err := dialVerb()
	if err != nil {
		return app.RailFocus{}, false
	}
	conn := &listConn{c: c, dial: dialVerb}
	defer conn.Close()
	clientSession := ""
	if raw, err := conn.CallWithTimeout("list-clients", nil, listCallTimeout); err == nil && pid > 0 {
		var list struct {
			Clients []struct {
				PID     int    `json:"pid"`
				Session string `json:"session"`
			} `json:"clients"`
		}
		if jsonx.Unmarshal(raw, &list) == nil {
			for _, cl := range list.Clients {
				if cl.PID == pid && cl.Session != "" {
					clientSession = cl.Session
				}
			}
		}
	}
	names, _ := listSessionNames(conn)
	for _, name := range names {
		panes, _ := listSessionPanes(conn, "", name, false, 0)
		for _, p := range panes {
			if slices.Contains(p.RexBlocks, block) || p.Session == clientSession && p.Focused {
				return app.RailFocus{Session: p.Session, Window: p.WindowID, Dir: p.Cwd}, true
			}
		}
	}
	return app.RailFocus{}, false
}

func localFileURLPath(s string) string {
	if !strings.HasPrefix(s, "file://") {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if h := u.Hostname(); h != "" && h != "localhost" {
		if name, _ := os.Hostname(); !strings.EqualFold(h, name) {
			return ""
		}
	}
	return u.Path
}
