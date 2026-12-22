package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"tuios.dev/ui/agent"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/inspect"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	inspectCallWait  = 30 * time.Second
	inspectWatchWait = 20 * time.Second
	inspectPickWait  = 100 * time.Second
	inspectAppPoll   = 250 * time.Millisecond
)

type inspectFlags struct {
	session string
	window  string
	json    bool
}

func newInspectCommand() *cobra.Command {
	var fl inspectFlags
	cmd := &cobra.Command{
		Use:   "inspect",
		Short: "Show the tree of the screen, like the inspector of a browser",
		Long: `Show the tree of parts that tuios shows: panes, panels and their rows.
A screen reader reads the same tree.

With no command, tuios inspect opens the inspector. The tree is on the
left. The selected part is on the right, and tuios marks it on the screen.
Press p and click a part of the screen to select it. The tree follows the
screen while it changes.

With -w, tuios inspect shows the tree of a tuios/ui app in that pane in
place of the tuios tree.

From inside a pane, the tuios tree needs the admin grant. The tree of an
app needs no grant. An action on an app needs the admin or respond grant.
Only this command checks that grant. The app takes actions from every
program that you run, so the check does not stop another program.

Commands:
  tree    Print the tree
  watch   Print each change to the tree
  find    Print the parts that match a role or a name
  act     Press, focus or fill a part
  pick    Wait for a click and print the part under it`,
		Example: `  # Open the inspector
  tuios inspect

  # Print the tree of the screen
  tuios inspect tree

  # Print the tree of the app in a pane, as JSON
  tuios inspect tree -w editor --json

  # Find the open panel and its selected row
  tuios inspect find role:dialog`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			src, err := inspectSource(fl)
			if err != nil {
				return err
			}
			return inspect.Run(src)
		},
	}
	cmd.PersistentFlags().StringVarP(&fl.session, "session", "s", "", sessionFlagUsage)
	cmd.PersistentFlags().StringVarP(&fl.window, "window", "w", "", "Show the tree of the tuios/ui app in this pane, by name or ID")
	cmd.AddCommand(newInspectTreeCommand(&fl), newInspectWatchCommand(&fl), newInspectFindCommand(&fl),
		newInspectActCommand(&fl), newInspectPickCommand(&fl))
	return cmd
}

func newInspectTreeCommand(fl *inspectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tree",
		Short: "Print the tree",
		Long: `Print the tree, one part per line: its role, its name, its ID, where it
is on the screen as x,y width x height, its states and its actions.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			src, err := inspectSource(*fl)
			if err != nil {
				return err
			}
			t, err := src.Tree(context.Background())
			if err != nil {
				return err
			}
			if fl.json {
				return inspectJSON(c.OutOrStdout(), t)
			}
			return t.WriteText(c.OutOrStdout())
		},
	}
	addJSONFlag(cmd, &fl.json, "Print the tree as JSON")
	return cmd
}

func newInspectWatchCommand(fl *inspectFlags) *cobra.Command {
	var count int
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Print each change to the tree",
		Long: `Print each change to the tree while it happens, one change per line: a
part that comes or goes, a new name, value, state or place, and a move of
the focus. Press ctrl+c to stop.

tuios builds the tree only while a command reads it.`,
		Example: `  # Print the next change and stop
  tuios inspect watch --count 1`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			src, err := inspectSource(*fl)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			return inspectWatch(ctx, c.OutOrStdout(), c.ErrOrStderr(), src, count, fl.json)
		},
	}
	cmd.Flags().IntVar(&count, "count", 0, "Stop after this many changes of the tree (default: run until ctrl+c)")
	addJSONFlag(cmd, &fl.json, "Print one JSON object per change of the tree")
	return cmd
}

func inspectWatch(ctx context.Context, out, errOut io.Writer, src inspect.Source, count int, asJSON bool) error {
	prev, err := src.Tree(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(errOut, "Watching the tree. Press ctrl+c to stop.")
	hash := prev.Hash()
	for seen := 0; count <= 0 || seen < count; {
		t, err := src.Watch(ctx, hash)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		changes := inspect.Diff(&prev, &t)
		prev, hash = t, t.Hash()
		if len(changes) == 0 {
			continue
		}
		seen++
		if asJSON {
			if err := inspectJSON(out, map[string]any{"hash": hash, "changes": changes}); err != nil {
				return err
			}
			continue
		}
		for _, c := range changes {
			if _, err := fmt.Fprintln(out, c.String()); err != nil {
				return err
			}
		}
	}
	return nil
}

func newInspectFindCommand(fl *inspectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "find QUERY",
		Short: "Print the parts that match a role or a name",
		Long: `Print the parts that match QUERY, one per line, each after its path.
Write role:NAME to match the role, name:TEXT to match the name, or plain
text to match the role, the name, the value or the ID. The match ignores
case. The exit status is 1 when no part matches.`,
		Example: `  tuios inspect find role:dialog
  tuios inspect find 'name:open settings'`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			src, err := inspectSource(*fl)
			if err != nil {
				return err
			}
			t, err := src.Tree(context.Background())
			if err != nil {
				return err
			}
			found := t.Search(args[0])
			if fl.json {
				if found == nil {
					found = []*inspect.Node{}
				}
				if err := inspectJSON(c.OutOrStdout(), found); err != nil {
					return err
				}
			} else {
				for _, n := range found {
					fmt.Fprintf(c.OutOrStdout(), "%s\n  %s\n", t.Path(n.ID), inspect.Line(n))
				}
			}
			if len(found) == 0 {
				if !fl.json {
					fmt.Fprintf(c.ErrOrStderr(), "No part matches %q.\n", args[0])
				}
				return &statusError{code: 1}
			}
			return nil
		},
	}
	addJSONFlag(cmd, &fl.json, "Print the parts as JSON")
	return cmd
}

func newInspectActCommand(fl *inspectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "act ID ACTION [VALUE...]",
		Short: "Press, focus or fill a part",
		Long: `Run an action on the part with the ID, as a person does with a click or
keys. The actions of a part are in the tree. tuios parts take press, and
panes also take focus. A tuios/ui app part can take press, select, fill,
type and toggle. Select, fill and type take a VALUE.

From inside a pane, an action on the tuios tree needs the admin grant. An
action on an app needs the admin or respond grant. Only this command checks
that grant. The app takes actions from every program that you run.`,
		Example: `  # Press the third row of the open panel
  tuios inspect act panel:palette:2 press

  # Fill a field of the app in a pane
  tuios inspect act -w form name fill Ada`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			src, err := inspectSource(*fl)
			if err != nil {
				return err
			}
			if err := src.Act(context.Background(), args[0], args[1], args[2:]); err != nil {
				return err
			}
			fmt.Fprintf(c.OutOrStdout(), "Done: %s on %s.\n", args[1], args[0])
			return nil
		},
	}
	return cmd
}

func newInspectPickCommand(fl *inspectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pick",
		Short: "Wait for a click and print the part under it",
		Long: `Wait for a click on the tuios screen and print the part under the clicked
cell, after its path. The click goes to the pick and not to the part. While
tuios waits, it marks the part under the pointer. Press esc in tuios to stop.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			src, err := inspectSource(*fl)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			fmt.Fprintln(c.ErrOrStderr(), "Click a part of the tuios screen.")
			t, id, err := src.Pick(ctx)
			if err != nil {
				return err
			}
			n, _, ok := t.Find(id)
			if !ok {
				return errors.New("no part is under the clicked cell")
			}
			if fl.json {
				return inspectJSON(c.OutOrStdout(), map[string]any{"path": t.Path(id), "node": n})
			}
			fmt.Fprintf(c.OutOrStdout(), "%s\n  %s\n", t.Path(id), inspect.Line(n))
			return nil
		},
	}
	addJSONFlag(cmd, &fl.json, "Print the part as JSON")
	return cmd
}

func inspectJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", b)
	return err
}

func inspectSource(fl inspectFlags) (inspect.Source, error) {
	st := federation.ParseSessionTarget(fl.session)
	if st.Qualified && st.Host != federation.LocalHostName {
		return nil, errfmt.Errorf("tuios inspect reads trees on this machine only. Run it on %s", st.Host)
	}
	if err := requireDaemon(); err != nil {
		return nil, err
	}
	chrome := &chromeSource{session: st.Session}
	if fl.window == "" {
		return chrome, nil
	}
	id, err := inspectWindowID(st.Session, fl.window)
	if err != nil {
		return nil, err
	}
	sock, err := session.GetSocketPath()
	if err != nil {
		return nil, err
	}
	path := session.UISocketPath(sock, id)
	if path == "" {
		return nil, errors.New("tuios inspect -w is not supported on this system")
	}
	return &appSource{pane: id, sock: path, chrome: chrome}, nil
}

func inspectWindowID(sessionName, window string) (string, error) {
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return "", err
	}
	defer t.Close()
	raw, err := t.client.Call("get-window", t.params(map[string]any{"session": sessionName, "window": window}))
	if err != nil {
		return "", t.explain("get-window", err)
	}
	var data struct {
		WindowID string `json:"window_id"`
		ID       string `json:"id"`
	}
	if err := jsonx.Unmarshal(t.result(raw), &data); err != nil || cmp.Or(data.WindowID, data.ID) == "" {
		return "", errfmt.Errorf("no pane %q was found", window)
	}
	return cmp.Or(data.WindowID, data.ID), nil
}

type chromeSource struct {
	session string
}

func (s *chromeSource) Name() string { return "tuios" }

func (s *chromeSource) call(ctx context.Context, wait time.Duration, args ...string) (map[string]any, error) {
	client := session.NewClient(&session.ClientConfig{Version: version})
	if err := client.Connect(); err != nil {
		return nil, explainDialError(err)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
		}
		_ = client.Close()
	}()
	msg, err := session.NewMessage(session.MsgExecuteCommand, &session.ExecuteCommandPayload{
		SessionName: s.session,
		CommandType: "Inspect",
		Args:        args,
		RequestID:   uuid.New().String(),
	})
	if err != nil {
		return nil, err
	}
	resp, err := client.SendControlMessageWait(msg, wait)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errfmt.Errorf("tuios can not reach the daemon: %w", err)
	}
	if resp.Type != session.MsgCommandResult {
		if resp.Type == session.MsgError {
			var e session.ErrorPayload
			if resp.ParsePayload(&e) == nil && e.Message != "" {
				return nil, errors.New(e.Message)
			}
		}
		return nil, errfmt.Errorf("the daemon sent an unexpected reply (%v)", resp.Type)
	}
	var result session.CommandResultPayload
	if err := resp.ParsePayload(&result); err != nil {
		return nil, err
	}
	if !result.Success {
		return nil, errors.New(result.Message)
	}
	return result.Data, nil
}

func inspectTreeOf(data map[string]any) (inspect.Tree, error) {
	var t inspect.Tree
	raw, _ := data["tree"].(string)
	if raw == "" {
		return t, errors.New("the client sent no tree")
	}
	err := jsonx.Unmarshal([]byte(raw), &t)
	t.Clean()
	return t, err
}

func (s *chromeSource) Tree(ctx context.Context) (inspect.Tree, error) {
	data, err := s.call(ctx, inspectCallWait, "tree")
	if err != nil {
		return inspect.Tree{}, err
	}
	return inspectTreeOf(data)
}

func (s *chromeSource) Watch(ctx context.Context, hash string) (inspect.Tree, error) {
	data, err := s.call(ctx, inspectWatchWait+5*time.Second, "watch", hash, strconv.Itoa(int(inspectWatchWait/time.Millisecond)))
	if err != nil {
		return inspect.Tree{}, err
	}
	return inspectTreeOf(data)
}

func (s *chromeSource) Act(ctx context.Context, id, action string, args []string) error {
	_, err := s.call(ctx, inspectCallWait, append([]string{"act", id, action}, args...)...)
	return err
}

func (s *chromeSource) pick(ctx context.Context) (map[string]any, inspect.Tree, error) {
	data, err := s.call(ctx, inspectPickWait, "pick")
	if err != nil {
		if ctx.Err() != nil {
			end, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, _ = s.call(end, time.Second, "unpick")
		}
		return nil, inspect.Tree{}, err
	}
	t, err := inspectTreeOf(data)
	return data, t, err
}

func (s *chromeSource) Pick(ctx context.Context) (inspect.Tree, string, error) {
	data, t, err := s.pick(ctx)
	if err != nil {
		return t, "", err
	}
	id, _ := data["node"].(string)
	return t, id, nil
}

func (s *chromeSource) outline(ctx context.Context, pane string, n *inspect.Node) error {
	if n == nil || n.Rect.Empty() {
		_, err := s.call(ctx, inspectCallWait, "outline", "off")
		return err
	}
	r := n.Rect
	_, err := s.call(ctx, inspectCallWait, "outline", pane, strconv.Itoa(r.X), strconv.Itoa(r.Y), strconv.Itoa(r.W), strconv.Itoa(r.H), n.Label())
	return err
}

func (s *chromeSource) Outline(ctx context.Context, n *inspect.Node) error {
	return s.outline(ctx, "-", n)
}

type appSource struct {
	pane   string
	sock   string
	chrome *chromeSource
}

func (s *appSource) Name() string { return "pane " + shortWindowID(s.pane) }

func (s *appSource) do(req agent.Request) (agent.Response, error) {
	c, err := agent.Dial(s.sock)
	if err != nil {
		return agent.Response{}, errfmt.Errorf("pane %s runs no tuios/ui app that serves agents: %w", shortWindowID(s.pane), err)
	}
	defer c.Close()
	resp, err := c.Do(req)
	if err != nil {
		err = errors.New(inspect.CleanText(err.Error()))
	}
	return resp, err
}

func (s *appSource) Tree(context.Context) (inspect.Tree, error) {
	resp, err := s.do(agent.Request{Op: "snapshot"})
	if err != nil {
		return inspect.Tree{}, err
	}
	if resp.Tree == nil {
		return inspect.Tree{}, errors.New("the app sent no tree")
	}
	return inspect.FromAgent(resp.Tree, s.pane), nil
}

func (s *appSource) Watch(ctx context.Context, hash string) (inspect.Tree, error) {
	deadline := time.Now().Add(inspectWatchWait)
	for {
		t, err := s.Tree(ctx)
		if err != nil || t.Hash() != hash || time.Now().After(deadline) {
			return t, err
		}
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(inspectAppPoll):
		}
	}
}

func (s *appSource) Act(_ context.Context, id, action string, args []string) error {
	if g := os.Getenv(envvars.PaneGrants); g != "" {
		names := strings.Split(g, ",")
		if !slices.Contains(names, "admin") && !slices.Contains(names, "respond") {
			return errors.New("this pane has no admin or respond grant, so it may not act on an app. Ask the person to give one with tuios set-pane-grants")
		}
	}
	ref := id
	if base, item, ok := strings.Cut(id, "#"); ok {
		ref = base
		if action == inspect.ActPress || action == inspect.ActSelect {
			action, args = inspect.ActSelect, []string{"#" + item}
		}
	}
	_, err := s.do(agent.Request{Op: "act", Steps: []agent.Step{{Ref: ref, Action: action, Args: args}}})
	return err
}

func (s *appSource) Pick(ctx context.Context) (inspect.Tree, string, error) {
	data, _, err := s.chrome.pick(ctx)
	if err != nil {
		return inspect.Tree{}, "", err
	}
	if pane, _ := data["pane"].(string); pane != s.pane {
		return inspect.Tree{}, "", errfmt.Errorf("the click was outside pane %s. Click inside the pane", shortWindowID(s.pane))
	}
	px, _ := data["px"].(float64)
	py, _ := data["py"].(float64)
	t, err := s.Tree(ctx)
	if err != nil {
		return t, "", err
	}
	n, ok := t.At(int(px), int(py))
	if !ok {
		return t, "", nil
	}
	return t, n.ID, nil
}

func (s *appSource) Outline(ctx context.Context, n *inspect.Node) error {
	return s.chrome.outline(ctx, s.pane, n)
}
