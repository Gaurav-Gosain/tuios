package main

import (
	"os"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agenthook"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func newAgentHookCommand() *cobra.Command {
	var o agenthook.Options
	cmd := &cobra.Command{
		Use:   "agent-hook <harness> [event] [payload]",
		Short: "Report a harness hook event as the pane's agent state",
		Args:  cobra.RangeArgs(1, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("timeout") {
				o.Timeout = 0
			}
			agenthook.Run(o, args, agenthook.IO{
				Stdin:    os.Stdin,
				StdinTTY: term.IsTerminal(int(os.Stdin.Fd())),
				Stdout:   os.Stdout,
				Stderr:   os.Stderr,
				Getenv:   os.Getenv,
				Dial: func() (verbCaller, error) {
					c, err := session.DialVerbClientAs(version)
					if err != nil {
						return nil, err
					}
					return c, nil
				},
				Self:       integration.SelfProcess,
				HarnessPID: integration.HarnessPID,
				Holds:      configHoldsApprovals,
				StampDir:   statusLineStampDir,
				Now:        time.Now,
			})
			return nil
		},
	}
	addSessionFlag(cmd, &o.Session, "Session of the pane to report for (default: TUIOS_SESSION)")
	addWindowFlag(cmd, &o.Window, "Pane to report for, by window id or name (default: TUIOS_PANE_ID, then the controlling terminal, then the parent processes)")
	cmd.Flags().BoolVar(&o.Explain, "explain", false, "Print what was decided and why to stderr")
	cmd.Flags().DurationVar(&o.Timeout, "timeout", agenthook.Deadline, "Give up after this long")
	cmd.Flags().IntVar(&o.Integration, "integration", 0, "Version marker of a managed hook entry. tuios ignores it")
	_ = cmd.Flags().MarkHidden("integration")
	return cmd
}

func configHoldsApprovals(harness string, plan bool) bool {
	cfg, err := config.LoadExistingUserConfig()
	return err == nil && cfg != nil && cfg.Agents.On() && session.ApprovalPolicyFromConfig(cfg.Agents.Approvals).Holds(harness, plan)
}

type verbCaller = agenthook.Caller
