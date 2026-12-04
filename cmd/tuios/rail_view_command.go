package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func newRailViewCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rail-view",
		Short: "Show the tuios rail alone in this terminal",
		Long: `Show the tuios rail alone in this terminal: the sessions, panes and
agents of the tuios daemon on this machine, with their state. The rail
draws as it does in tuios, at the full size of this terminal.

rail-view does not attach. It is no client of any session, so the size of
each pane does not change.

One session is selected, and the terminals section lists its panes. At the
start it is the session rex, else the first session. Click a session to
select it. The filter, the sort and the folds work as in the tuios rail, and
the mouse wheel scrolls a section.

In a Rex block, a click on a pane or an agent shows that pane in Rex. Rex
focuses the block that shows the pane, or opens the pane in a new split.
The "+" of the terminals section opens a new pane in the selected session
and shows it. This needs the tuios integration for Rex. Outside Rex, a click
on a pane does nothing.

The "+" of the sessions section makes a session.

Press q or Ctrl-C to quit.`,
		Example: `  # Show the rail in a narrow Rex split
  rex do tuios_rail_view

  # Show the rail in this terminal
  tuios rail-view`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runRailView()
		},
	}
}

func runRailView() error {
	if !session.IsDaemonRunning() {
		return errfmt.Errorf("the tuios daemon is not running. Start tuios, then run rail-view again")
	}
	client := session.NewTUIClient()
	if err := client.Connect(version, 80, 24); err != nil {
		return explainDialError(err)
	}
	defer func() { _ = client.Close() }()
	userConfig, settings := loadAndApplyConfig()
	settings.SidebarSections = railViewSections(settings.SidebarSections)
	m := app.NewOS(app.OSOptions{Client: app.ClientLocal, DaemonClient: client, UserConfig: userConfig, Settings: settings})
	act := app.RailActions{NewSession: railViewNewSession}
	if block := os.Getenv("REX_BLOCK"); block != "" {
		bin := os.Getenv("REX_BIN_DIR")
		act.Pick = func(sessionName, window string) error { return rexShowPane(bin, block, sessionName, window) }
		act.NewPane = railViewNewPane
	}
	_, err := tea.NewProgram(app.NewRailView(m, client, act), app.ProgramOptions()...).Run()
	return err
}

func railViewNewPane(sessionName string) (string, error) {
	raw, err := localVerb("new-window", map[string]any{"session": sessionName, "focus": false}, 10*time.Second, false)
	if err != nil {
		return "", err
	}
	var res struct {
		WindowID string `json:"window_id"`
	}
	if jerr := jsonx.Unmarshal(raw, &res); jerr != nil || res.WindowID == "" {
		return "", errfmt.Errorf("failed to read the new pane's id: %s", raw)
	}
	return res.WindowID, nil
}

func railViewNewSession(name string) error {
	_, err := localVerb("new-session", map[string]any{"name": name}, 10*time.Second, false)
	return err
}

func rexShowPane(bin, block, sessionName, window string) error {
	rex := rexProgram(rexEnv{bin: bin})
	if rex == "" {
		return errfmt.Errorf("rex is not on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := childproc.CommandContext(ctx, rex, "do", "-b", block, "tuios_rail", "session="+sessionName, "window="+window).CombinedOutput()
	if err != nil {
		return errfmt.Errorf("could not show the pane in Rex: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func railViewSections(source string) string {
	if source == "" {
		source = config.SidebarDefaultSections
	}
	var kept []string
	for _, e := range config.ParseSidebarSections(source) {
		if e.Name == "files" {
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
