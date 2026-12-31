package hosts

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// ForwardEntry is one port forward managed by the Port forwards panel.
type ForwardEntry struct {
	ID    int
	Host  string
	Port  int
	Local int
	Addr  string
	State string
	Err   string

	hold io.Closer
}

// ForwardsPanel is the modal Port forwards sheet for forwarding remote ports
// to localhost over linked machines.
type ForwardsPanel struct {
	Open     *ui.Signal[bool]
	Entries  *ui.Signal[[]ForwardEntry]
	Host     *ui.Signal[string]
	PortText *ui.Signal[string]
	LocalTxt *ui.Signal[string]
	Status   *ui.Signal[string]

	model  *Model
	notify func(string)
	post   func(func())

	mu     sync.Mutex
	nextID int
	all    []*ForwardEntry
}

// NewForwardsPanel returns a Port forwards panel over m.
func NewForwardsPanel(m *Model, post func(func()), notify func(string)) *ForwardsPanel {
	if post == nil {
		post = func(fn func()) { fn() }
	}
	return &ForwardsPanel{
		Open:     ui.NewSignal(false),
		Entries:  ui.NewSignalFunc[[]ForwardEntry](nil, func(_, _ []ForwardEntry) bool { return false }),
		Host:     ui.NewSignal(""),
		PortText: ui.NewSignal(""),
		LocalTxt: ui.NewSignal(""),
		Status:   ui.NewSignal(""),
		model:    m,
		notify:   notify,
		post:     post,
	}
}

// Show opens the Port forwards sheet and preselects the first available host.
func (fp *ForwardsPanel) Show() {
	if fp.Host.Peek() == "" && fp.model != nil {
		for _, r := range fp.model.Reports.Peek() {
			if r.Host != "" && r.Status == client.HostUp {
				fp.Host.Set(r.Host)
				break
			}
		}
	}
	fp.Status.Set("")
	fp.Open.Set(true)
}

// Close closes the Port forwards sheet.
func (fp *ForwardsPanel) Close() {
	fp.Open.Set(false)
}

// StopAll closes all active port forward child processes.
func (fp *ForwardsPanel) StopAll() {
	fp.mu.Lock()
	defer fp.mu.Unlock()
	for _, f := range fp.all {
		if f.hold != nil {
			_ = f.hold.Close()
			f.hold = nil
		}
	}
	fp.all = nil
}

func (fp *ForwardsPanel) syncEntries() {
	fp.mu.Lock()
	out := make([]ForwardEntry, len(fp.all))
	for i, f := range fp.all {
		out[i] = *f
	}
	fp.mu.Unlock()
	fp.Entries.Set(out)
}

// StartForward parses the current form values and starts a port forward.
func (fp *ForwardsPanel) StartForward() {
	host := strings.TrimSpace(fp.Host.Peek())
	if host == "" && fp.model != nil {
		for _, r := range fp.model.Reports.Peek() {
			if r.Host != "" {
				host = r.Host
				break
			}
		}
	}
	if host == "" {
		fp.Status.Set("Connect a machine before forwarding a port.")
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(fp.PortText.Peek()))
	if err != nil || port <= 0 || port > 65535 {
		fp.Status.Set("Enter a valid remote port number (1 to 65535).")
		return
	}
	localPort := -1
	if lt := strings.TrimSpace(fp.LocalTxt.Peek()); lt != "" {
		lp, lerr := strconv.Atoi(lt)
		if lerr != nil || lp <= 0 || lp > 65535 {
			fp.Status.Set("Enter a valid local port number (1 to 65535).")
			return
		}
		localPort = lp
	}
	fp.mu.Lock()
	fp.nextID++
	e := &ForwardEntry{
		ID:    fp.nextID,
		Host:  host,
		Port:  port,
		Local: localPort,
		State: "starting",
	}
	fp.all = append(fp.all, e)
	fp.mu.Unlock()
	fp.PortText.Set("")
	fp.LocalTxt.Set("")
	fp.Status.Set("")
	fp.syncEntries()

	args := []string{"forward", fmt.Sprintf("%s:%d", host, port), "--until-stdin-closes"}
	if localPort > 0 {
		args = append(args, "--local", strconv.Itoa(localPort))
	}
	cmd := childproc.Command(cli.Tuios, args...)
	hold, herr := cmd.StdinPipe()
	var out io.ReadCloser
	if herr == nil {
		out, herr = cmd.StdoutPipe()
	}
	if herr == nil {
		herr = cmd.Start()
	}
	if herr != nil {
		fp.mu.Lock()
		e.State = "ended"
		e.Err = herr.Error()
		fp.mu.Unlock()
		fp.syncEntries()
		return
	}
	fp.mu.Lock()
	e.hold = hold
	fp.mu.Unlock()
	go func() {
		sc := bufio.NewScanner(out)
		if sc.Scan() {
			addr := strings.TrimSpace(sc.Text())
			fp.mu.Lock()
			if e.State == "starting" {
				e.Addr = addr
				e.State = "open"
			}
			fp.mu.Unlock()
			fp.post(fp.syncEntries)
		}
		_, _ = io.Copy(io.Discard, out)
		werr := cmd.Wait()
		fp.mu.Lock()
		stopping := e.State == "stopping"
		e.State = "ended"
		e.hold = nil
		if werr != nil && !stopping {
			e.Err = werr.Error()
		}
		if stopping {
			for i, cur := range fp.all {
				if cur.ID == e.ID {
					fp.all = append(fp.all[:i], fp.all[i+1:]...)
					break
				}
			}
		}
		fp.mu.Unlock()
		fp.post(fp.syncEntries)
	}()
}

// StopForward stops the forward with id.
func (fp *ForwardsPanel) StopForward(id int) {
	fp.mu.Lock()
	for i, e := range fp.all {
		if e.ID != id {
			continue
		}
		if e.hold != nil {
			e.State = "stopping"
			_ = e.hold.Close()
			e.hold = nil
		} else {
			fp.all = append(fp.all[:i], fp.all[i+1:]...)
		}
		break
	}
	fp.mu.Unlock()
	fp.syncEntries()
}

var (
	fwdBackdrop = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Center), s.Justify(s.Center), s.ZIndex(90))
	fwdCard = s.Of(s.Width(480), s.MaxWidth(520), s.Radius(14), s.BorderWidth(1), s.Padding(20), s.Gap(14),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.22)}))
	fwdInput = s.Of(s.Height(34), s.Padding(0, 10), s.Radius(8), s.BorderWidth(1), s.FontSize(13), s.Grow(1), s.MinWidth(0))
	fwdBtn   = s.Of(s.Height(34), s.Padding(0, 12), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true))
)

// View renders the Port forwards modal sheet when Open is true.
func (fp *ForwardsPanel) View() {
	ui.Show(fp.Open, func() {
		ui.Box().Style(fwdBackdrop, theme.MotionFadeStyle(), s.Background(theme.Scrim)).
			OnClick(fp.Close).Children(func() {
			ui.Column().Style(fwdCard, theme.MotionSheetStyle(), s.Background(theme.Raised), s.BorderColor(theme.Line2)).
				Focusable().AutoFocus().Label("Port forwards").
				OnClick(func() {}).
				OnKey(func(ev ui.KeyEvent) bool {
					if ev.Key == ui.KeyEscape {
						fp.Close()
						return true
					}
					return false
				}).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("Port forwards").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
					ui.ButtonBase().Style(fwdBtn, theme.ButtonHover(), s.Height(28), s.Background(theme.Fill), s.TextColor(theme.Text2)).
						Label("Close").OnClick(fp.Close).Children(func() { ui.Text("Close") })
				})
				ui.Text("Forward a remote port to localhost on a linked machine.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInputBase(fp.Host).Placeholder("Machine").Label("Machine").
						Style(fwdInput, s.Background(theme.Well), s.BorderColor(theme.Line), s.TextColor(theme.Text))
					ui.TextInputBase(fp.PortText).Placeholder("Remote port").OnSubmit(fp.StartForward).Label("Remote port").
						Style(fwdInput, s.Width(110), s.Grow(0), s.Background(theme.Well), s.BorderColor(theme.Line), s.TextColor(theme.Text))
					ui.TextInputBase(fp.LocalTxt).Placeholder("Local (auto)").OnSubmit(fp.StartForward).Label("Local port").
						Style(fwdInput, s.Width(100), s.Grow(0), s.Background(theme.Well), s.BorderColor(theme.Line), s.TextColor(theme.Text))
					ui.ButtonBase().Style(fwdBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
						Label("Forward port").OnClick(fp.StartForward).Children(func() { ui.Text("Forward") })
				})
				ui.Show(func() bool { return fp.Status.Get() != "" }, func() {
					ui.Text(fp.Status.Get).Style(s.FontSize(12), s.TextColor(theme.Err))
				})
				ui.Dynamic(func() {
					items := fp.Entries.Get()
					if len(items) == 0 {
						ui.Text("No ports forwarded yet.").Style(s.FontSize(13), s.TextColor(theme.Text3), s.Padding(8, 0))
						return
					}
					ui.Column().Style(s.Gap(6)).Children(func() {
						for _, it := range items {
							entry := it
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(8, 10), s.Radius(8),
								s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
								ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
									label := fmt.Sprintf("%s:%d", entry.Host, entry.Port)
									if entry.Addr != "" {
										label += " -> " + entry.Addr
									}
									ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text))
									detail := entry.State
									if entry.Err != "" {
										detail = entry.Err
									}
									ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(theme.Text3))
								})
								ui.ButtonBase().Style(fwdBtn, theme.ButtonHover(), s.Height(26), s.Background(theme.Fill), s.TextColor(theme.Text)).
									Label("Stop forward").OnClick(func() { fp.StopForward(entry.ID) }).
									Children(func() { ui.Text("Stop") })
							})
						}
					})
				})
			})
		})
	})
}
