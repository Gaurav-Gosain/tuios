package app

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/dockengine"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// The dock engine's half of the Bubble Tea loop: build the plan, start the
// scheduler, listen on its channel, and fold each update into the model.
//
// The listener is the same shape every other off-goroutine source in this
// package uses (listenPTYDataUntil and friends): a command that blocks on a
// channel and is re-armed by whoever handles its message. A blocked receive is
// not a timer, which is why a dock with nothing to poll still costs nothing.

// InitDockComponents builds the component plan from the loaded config and
// starts the engine. Returns the command that listens for updates, or nil when
// there is nothing to listen to.
func (m *OS) InitDockComponents() tea.Cmd {
	m.rebuildDockPlan()
	m.dockEngine.Stop()

	comps := dockRefreshableComponents(m.UserConfig, m.dockPlan, m.Settings.ShowClock, &m.Settings)
	// The rail's custom section is one more component on the same scheduler.
	// It draws on the rail and not the bar, which is why it is built here and
	// not in the plan: the plan is the bar's membership.
	m.railCustom.runnable = m.railCustomRunnable()
	rail := m.railCustomComponent()
	m.railCustom.on = rail != nil
	if rail != nil {
		comps = append(comps, rail)
	}
	secondary := m.secondaryRailCustomComponent()
	m.railCustomSecond.on = secondary != nil
	if secondary != nil {
		comps = append(comps, secondary)
	}
	m.dockEngine = dockengine.New(comps, railFolder)
	m.dockEngine.SetContext(m.SessionName, dockSocketPath(), m.AttachedHost)
	// Before Start, so the first run is told the focus and the size rather
	// than running with none.
	m.railCustom.ctx = m.railContextNow()
	m.dockEngine.SetRailContext(m.railCustom.ctx)
	m.railCustomSecond.ctx = m.secondaryRailContextNow()
	m.dockEngine.SetSecondaryRailContext(m.railCustomSecond.ctx)
	// The built-ins are filled here rather than by the engine, because their
	// values come from model state this goroutine owns.
	for _, c := range comps {
		if c.Builtin {
			m.refreshBuiltinDockComponent(c.Name)
		}
	}
	m.dockEngine.Start()
	return ListenForDockComponents(m.dockEngine)
}

// StopDockComponents kills every component this client started. Components are
// UI: they belong to the attached client and die with it, and a push component
// is a process that would otherwise outlive the session that started it.
func (m *OS) StopDockComponents() {
	m.dockEngine.Stop()
	m.dockEngine = nil
	m.railCustom.on = false
}

// SyncDockContext re-stamps the session name, socket and host onto the engine, for
// the paths that learn which session they are on after Init has run: a daemon
// attach names the session when the connection lands, and a session switch
// changes it. Without this a component's TUIOS_SESSION would be whatever was
// known at boot, which for an attach is nothing.
func (m *OS) SyncDockContext() {
	m.dockEngine.SetContext(m.SessionName, dockSocketPath(), m.AttachedHost)
}

// ReloadDockComponents rebuilds the plan after the config file changed. Without
// this a dock component added to the file would need a restart, which for a
// feature whose whole distribution story is "copy a file" would be most of the
// story missing.
func (m *OS) ReloadDockComponents(cfg *config.UserConfig) tea.Cmd {
	if cfg != nil {
		m.UserConfig = cfg
	}
	return m.InitDockComponents()
}

// DockMetersSyncCmd keeps the CPU and RAM samplers in step with their live
// settings. Update calls it after each handler, so settings, remote commands
// and tape actions all use the existing dock reload path. An unchanged meter
// set costs no timer or reload; a meter omitted from the plan never polls.
func (m *OS) DockMetersSyncCmd() tea.Cmd {
	if m.dockEngine == nil {
		return nil
	}
	for _, meter := range []struct {
		name string
		on   bool
	}{
		{config.DockComponentCPU, m.Settings.ShowCPU},
		{config.DockComponentRAM, m.Settings.ShowRAM},
	} {
		_, running := m.dockEngine.Component(meter.name)
		if running != (m.dockPlan.Has(meter.name) && meter.on) {
			return m.ReloadDockComponents(nil)
		}
	}
	return nil
}

// dockSocketPath is the socket a component's command talks back through, so a
// component can call tuios verbs without working out where the session lives.
// Empty when there is no daemon, which is the honest answer for a standalone
// session: there is no socket to call.
func dockSocketPath() string {
	socket, err := session.GetSocketPath()
	if err != nil {
		return ""
	}
	return socket
}

// ListenForDockComponents blocks on the engine's channel and turns each update
// into a message. Returns nil when there is no engine, so a model without one
// arms nothing.
//
// The listener belongs to one engine and ends when that engine stops. A config
// reload replaces the engine, and a listener parked on the old channel would
// otherwise wait forever on a receive nothing answers: one goroutine leaked per
// reload. The message carries the engine it came from, so Update re-arms only
// the current engine's listener.
func ListenForDockComponents(e *dockengine.Engine) tea.Cmd {
	if e == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case u := <-e.Updates():
			u.From = e
			return dockComponentMsg(u)
		case <-e.Done():
			return nil
		}
	}
}

// handleDockComponent folds one update into the model and reports whether the
// frame has to be redrawn.
//
// This is the render gate the design turns on: a poll whose value has not moved
// draws nothing. A one-second component watching a number that changes every
// five minutes costs sixty executions an hour and no frames.
func (m *OS) handleDockComponent(msg dockComponentMsg) bool {
	if msg.Builtin {
		return m.refreshBuiltinDockComponent(msg.Name)
	}
	changed, newFailure := m.dockEngine.ApplyUpdate(dockengine.Update(msg))
	if msg.Name == railSecondaryComponent {
		if changed {
			m.railCustomSecond.gen++
		}
		if newFailure {
			title := m.secondaryRailCustomConfig().ResolvedTitle()
			m.LogWarn("Rail section %s failed: %s", title, msg.Err)
			m.ShowNotification("Rail section "+title+": "+dockFailureDetail(msg), "warning", m.Settings.NotificationDuration)
			return true
		}
		return changed
	}
	if msg.Name == railCustomComponent {
		if changed {
			// The render cache keys on this, so new rows redraw the rail and
			// an unchanged value draws nothing, as the bar does.
			m.railCustom.gen++
		}
		if newFailure {
			m.LogWarn("Rail section %s failed: %s", m.railCustomTitle(), msg.Err)
			m.ShowNotification("Rail section "+m.railCustomTitle()+": "+dockFailureDetail(msg), "warning", m.Settings.NotificationDuration)
			return true
		}
		return changed
	}
	if newFailure {
		// Quiet on the bar, loud exactly once. A cell that fails is hidden
		// rather than left showing a value its command can no longer produce,
		// but a component that silently shows nothing is the failure mode the
		// hackability audit kept finding, so the first failure of a streak is
		// put in front of the person who wrote it.
		name := strings.TrimPrefix(msg.Name, config.DockCustomPrefix)
		m.LogWarn("Dock component %s failed: %s", name, msg.Err)
		m.ShowNotification("Dock component "+name+": "+dockFailureDetail(msg), "warning", m.Settings.NotificationDuration)
		return true
	}
	return changed
}

// dockFailureDetail is the one line a failure notice carries: the exit code
// when there is one, the error otherwise.
func dockFailureDetail(msg dockComponentMsg) string {
	if msg.Exit > 0 {
		return "exit " + strconv.Itoa(msg.Exit)
	}
	return msg.Err
}

// refreshBuiltinDockComponent re-measures one of the built-ins that move on
// their own and reports whether its cell text changed.
//
// These live on the same scheduler as a user's own components on purpose. If
// the clock and the meters could not be expressed as components then the
// component model would be a bolt-on rather than the thing the dock is made of.
// It also keeps them off the maintenance tick, which would otherwise run at
// sixty frames a second for a clock that moves once a second and meters that
// move once every two.
func (m *OS) refreshBuiltinDockComponent(name string) bool {
	switch name {
	case config.DockComponentClock:
		return m.dockEngine.SetBuiltinText(name, time.Now().Format(m.dockClockFormat()))
	case config.DockComponentCPU:
		m.UpdateCPUHistory()
		return m.dockEngine.SetBuiltinText(name, m.GetCPUGraph())
	case config.DockComponentRAM:
		m.UpdateRAMUsage()
		return m.dockEngine.SetBuiltinText(name, m.GetRAMUsage())
	}
	return false
}

// dockClockFormat is the layout the clock and the status badge both render.
func (m *OS) dockClockFormat() string {
	if m.UserConfig == nil {
		return config.DefaultClockFormat
	}
	return m.UserConfig.Dock.DockClockFormat(&m.Settings)
}

// DockClockText is the clock's current reading, for the status badge. It comes
// from the engine so the badge and the dock cell can never disagree, and falls
// back to reading the wall clock for a model with no engine (a test fixture, or
// a frame drawn before Init).
func (m *OS) DockClockText() string {
	if text := m.dockEngine.Text(config.DockComponentClock); text != "" {
		return text
	}
	return time.Now().Format(m.dockClockFormat())
}

// NotifyDockEvent marks every event-driven component watching this type as due.
// Called from the paths that already know something happened, so the wake is
// paid for by the thing that happened rather than by a clock, and costs nothing
// at all when nothing is happening.
func (m *OS) NotifyDockEvent(eventType string) {
	// The rail section's run reads the focus when it starts, so the focus
	// this event is about goes to the engine before the event wakes it.
	m.syncRailContext()
	m.dockEngine.NotifyEvent(eventType)
	// Both spellings resolve. The hook table calls it after-focus-change and
	// the daemon's event hub calls it window-focused, and a component author
	// should not have to know which of the two they are talking to.
	if alias := dockEventAlias(eventType); alias != "" {
		m.dockEngine.NotifyEvent(alias)
	}
}

func (m *OS) notifyDockWindowVisibility(event string) {
	m.NotifyDockEvent(event)
	m.NotifyDockEvent(string(hooks.AfterLayoutChange))
}

// dockEventAliases maps a hook event to the name the daemon's event hub gives
// the same thing. Refresh contracts accept either.
var dockEventAliases = map[string]string{
	string(hooks.AfterNewWindow):       "window-created",
	string(hooks.AfterCloseWindow):     "window-closed",
	string(hooks.AfterFocusChange):     "window-focused",
	string(hooks.AfterWorkspaceSwitch): "workspace-switched",
	string(hooks.AfterAgentState):      "agent-state",
	string(hooks.AfterLayoutChange):    "layout-changed",
	string(hooks.AfterAttach):          "attached",
	string(hooks.AfterDetach):          "detached",
	string(hooks.AfterResize):          "resized",
	// The daemon's hub has no theme event, since the theme is the client's.
	// The client fires both spellings, so either name works in a contract.
	string(hooks.AfterThemeChange): "theme-changed",
}

func dockEventAlias(eventType string) string { return dockEventAliases[eventType] }

// RefreshDockComponent re-runs one component now, or every one when name is
// empty. This is what the refresh-dock verb reaches, and it is what makes a
// component scriptable from a hook, from cron, and from an agent.
func (m *OS) RefreshDockComponent(name string) error {
	if strings.TrimSpace(name) == "" {
		m.dockEngine.RefreshAll()
		return nil
	}
	// A caller may name a component with or without the custom/ prefix; the
	// short form is what they wrote in the config file.
	if _, ok := m.dockEngine.Component(name); !ok {
		if _, ok := m.dockEngine.Component(config.DockCustomPrefix + name); ok {
			name = config.DockCustomPrefix + name
		}
	}
	return m.dockEngine.Refresh(name)
}

// RunDockComponentClick runs a component's on-click command, the way a hook is
// run: off the render goroutine, stdout discarded. The cell that was clicked is
// named in the environment along with the button, so one script can serve a
// left and a right click. It reports whether the component had a command to
// run, so a cell without one falls through to whatever is under it. The cmd
// runs the command, and a command that fails comes back as a
// dockClickFailedMsg with the end of its stderr, so the failure is not silent.
func (m *OS) RunDockComponentClick(name string, button int) (bool, tea.Cmd) {
	if strings.HasPrefix(name, config.DockPluginPrefix) {
		return m.runPluginCellClick(name)
	}
	c, ok := m.dockEngine.Component(name)
	if !ok || strings.TrimSpace(c.OnClick) == "" {
		return false, nil
	}
	env := m.dockEngine.CommandEnv(name, "TUIOS_CLICK_BUTTON="+strconv.Itoa(button))
	command := c.OnClick
	short := strings.TrimPrefix(name, config.DockCustomPrefix)
	return true, func() tea.Msg {
		// #nosec G204 - the user's own config, run as the user, exactly as a
		// hook's command is.
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = env
		var stderr tailBuffer
		cmd.Stdout, cmd.Stderr = nil, &stderr
		if err := cmd.Run(); err != nil {
			return dockClickFailedMsg{Name: short, Detail: clickFailureDetail(err, stderr.String())}
		}
		return nil
	}
}

// dockClickFailedMsg says that the click on a dock cell failed. Detail is the
// exit status and the last line the command wrote to stderr.
type dockClickFailedMsg struct{ Name, Detail string }

// handleDockClickFailed puts a failed click in front of the person, once.
func (m *OS) handleDockClickFailed(msg dockClickFailedMsg) {
	m.LogWarn("The click on dock component %s failed: %s", msg.Name, msg.Detail)
	m.ShowNotification("Dock component "+msg.Name+": the click failed: "+msg.Detail, "warning", 2*m.Settings.NotificationDuration)
}

// clickFailureDetail is "exit N" or the error, then the last line of stderr.
func clickFailureDetail(err error, stderr string) string {
	detail := err.Error()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		detail = "exit " + strconv.Itoa(exit.ExitCode())
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		detail += ": " + overlay.Truncate(sanitizeLinkText(last), 120)
	}
	return detail
}

// tailBuffer keeps the last tailBufferMax bytes written to it, so a click
// command that floods stderr costs a bounded amount of memory.
type tailBuffer struct{ b []byte }

const tailBufferMax = 4096

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if over := len(t.b) - tailBufferMax; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.b) }

// dockComponentMsg carries an engine's update into Update. One message per
// update keeps the render gate simple: the handler compares the new text
// against the old and skips the frame when nothing moved.
type dockComponentMsg dockengine.Update
