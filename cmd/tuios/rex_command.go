package main

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func newRexCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rex",
		Short: "List, open, start and close the shells of Rex servers",
		Long: `List, open, start and close the shells of Rex servers. tuios lists this
machine's Rex server, the hosts in that server's host list, and the servers in
[rex] servers. A Rex block opens in a tuios pane that runs tuios rex-attach.
The shell stays on the Rex server. See docs/REX.md.`,
		Example: `  tuios rex ls
  tuios rex open build
  tuios rex new studio
  tuios rex close a1b2c3d4`,
	}
	cmd.AddCommand(newRexLsCommand(), newRexOpenCommand(), newRexNewCommand(), newRexCloseCommand())
	return cmd
}

func listRex(all bool) ([]session.RexServerRow, error) {
	var res struct {
		Servers []session.RexServerRow `json:"servers"`
	}
	if err := localVerbInto("list-rex", map[string]any{"all": all}, 0, false, &res); err != nil {
		return nil, err
	}
	return res.Servers, nil
}

func newRexLsCommand() *cobra.Command {
	var jsonOut, all bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List the Rex servers with their sessions and blocks",
		Long: `List the Rex servers with their sessions and blocks. Each server shows its
state: up, connecting or down with the reason. Each block shows its short id,
its label or title, and the tuios pane that shows it.`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			servers, err := listRex(all)
			if err != nil {
				return err
			}
			if jsonOut {
				b, err := jsonx.Marshal(map[string]any{"servers": servers})
				if err != nil {
					return err
				}
				fmt.Println(string(b))
				return nil
			}
			if len(servers) == 0 {
				fmt.Println("No Rex server is listed. Start Rex, or add a server to [rex] servers.")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			for _, s := range servers {
				line := s.Name + "\t" + s.Status
				if s.Reason != "" {
					line += "\t" + s.Reason
				}
				_, _ = fmt.Fprintln(tw, line)
				for _, sess := range s.Sessions {
					_, _ = fmt.Fprintf(tw, "  %s\t%d blocks\n", sess.Label, len(sess.Blocks))
					for _, b := range sess.Blocks {
						_, _ = fmt.Fprintf(tw, "    %s\t%s\t%s\n", rexShort(b.ID), b.Name(), rexBlockNote(b))
					}
				}
			}
			return tw.Flush()
		},
	}
	addJSONFlag(cmd, &jsonOut)
	cmd.Flags().BoolVar(&all, "all", false, "Also show this machine's server when no Rex server runs here")
	return cmd
}

func rexShort(id string) string {
	id = strings.TrimPrefix(id, "block:")
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	return id
}

func paneShort(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func rexBlockNote(b session.RexBlockRow) string {
	var notes []string
	if b.AgentState != "" {
		notes = append(notes, b.AgentState)
	}
	if b.Pane != nil {
		notes = append(notes, "pane "+b.Pane.Session+":"+paneShort(b.Pane.Window))
	}
	if b.Detached {
		notes = append(notes, "detached")
	}
	if b.Minimized {
		note := "minimized"
		if b.Command != "" {
			note += ", runs " + b.Command
		}
		notes = append(notes, note)
	}
	if b.WindowLabel != "" {
		notes = append(notes, "tab "+b.WindowLabel)
	}
	return strings.Join(notes, ", ")
}

type rexFound struct {
	server session.RexServerRow
	block  session.RexBlockRow
}

func findRexBlock(servers []session.RexServerRow, server, want string) (rexFound, error) {
	var hits []rexFound
	for _, s := range servers {
		if server != "" && s.Name != server {
			continue
		}
		for _, sess := range s.Sessions {
			for _, b := range sess.Blocks {
				if b.ID == want || rexShort(b.ID) == want || b.Label != "" && b.Label == want {
					hits = append(hits, rexFound{s, b})
				}
			}
		}
	}
	switch len(hits) {
	case 0:
		return rexFound{}, errfmt.Errorf("no Rex block %q. Run tuios rex ls to see the blocks", want)
	case 1:
		return hits[0], nil
	}
	return rexFound{}, errfmt.Errorf("%d Rex blocks match %q. Give the block id, or the server with --server", len(hits), want)
}

func newRexOpenCommand() *cobra.Command {
	var server, sess string
	var noFocus bool
	cmd := &cobra.Command{
		Use:   "open BLOCK",
		Short: "Show a Rex block in a tuios pane",
		Long: `Show a Rex block in a tuios pane. BLOCK is the block id, its short id or its
label. When a tuios pane already shows the block, tuios focuses that pane.
Otherwise a new pane opens the block with its screen and scrollback. A
minimized block is shown again in Rex and gets the focus there.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			servers, err := listRex(false)
			if err != nil {
				return err
			}
			hit, err := findRexBlock(servers, server, args[0])
			if err != nil {
				return err
			}
			if hit.block.Minimized {
				if _, err := localVerb("rex-show", map[string]any{"server": hit.server.Name, "block_id": hit.block.ID}, 0, false); err != nil {
					return err
				}
			}
			if hit.block.Pane != nil {
				_, err := localVerb("focus-window", map[string]any{"session": hit.block.Pane.Session, "window": hit.block.Pane.Window}, 0, false)
				if err == nil {
					fmt.Printf("%s  %s\n", paneShort(hit.block.Pane.Window), hit.block.Name())
				}
				return err
			}
			if hit.server.Status != "up" {
				return errfmt.Errorf("the Rex server %s is %s. %s", hit.server.Name, hit.server.Status, hit.server.Reason)
			}
			self, err := os.Executable()
			if err != nil {
				self = "tuios"
			}
			return runNewWindow(newWindowOptions{
				session: sess, name: hit.block.Label, focus: !noFocus,
				command:     []string{self, "rex-attach", hit.server.Target, "--block", hit.block.ID, "--view"},
				closeOnExit: true,
			})
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "The Rex server, when two servers have a block that matches")
	addSessionFlag(cmd, &sess)
	cmd.Flags().BoolVar(&noFocus, "no-focus", false, "Leave the focus where it is")
	return cmd
}

func newRexNewCommand() *cobra.Command {
	var sess string
	var noFocus bool
	cmd := &cobra.Command{
		Use:   "new [SERVER]",
		Short: "Start a new Rex shell in a tuios pane",
		Long: `Start a new shell on a Rex server, in a new tuios pane. SERVER is a name from
tuios rex ls, or any target new-window --rex takes. The default is local.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			target := "local"
			if len(args) == 1 {
				target = args[0]
				if servers, err := listRex(false); err == nil {
					for _, s := range servers {
						if s.Name == target {
							target = s.Target
						}
					}
				}
			}
			self, err := os.Executable()
			if err != nil {
				self = "tuios"
			}
			return runNewWindow(newWindowOptions{session: sess, focus: !noFocus, command: []string{self, "rex-attach", target}, closeOnExit: true})
		},
	}
	addSessionFlag(cmd, &sess)
	cmd.Flags().BoolVar(&noFocus, "no-focus", false, "Leave the focus where it is")
	return cmd
}

func newRexCloseCommand() *cobra.Command {
	var server string
	cmd := &cobra.Command{
		Use:   "close BLOCK",
		Short: "Close a Rex block and end its shell",
		Long: `Close a Rex block and end its shell. BLOCK is the block id, its short id or
its label. A tuios pane that shows the block closes with it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			servers, err := listRex(false)
			if err != nil {
				return err
			}
			hit, err := findRexBlock(servers, server, args[0])
			if err != nil {
				return err
			}
			_, err = localVerb("rex-close", map[string]any{"server": hit.server.Name, "block_id": hit.block.ID}, 0, false)
			return err
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "The Rex server, when two servers have a block that matches")
	return cmd
}
