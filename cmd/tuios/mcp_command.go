package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/mcp"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func newMCPCommand() *cobra.Command {
	var write bool
	var scope string
	var integrationVersion int
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve tuios to an agent harness as an MCP server over stdio",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			startPprofServer()
			if err := startCPUProfile(); err != nil {
				return err
			}
			defer stopCPUProfile()
			if scope != session.ScopeOwn && scope != session.ScopeAll {
				return errfmt.Errorf("--scope must be own or all, not %q", scope)
			}
			_ = integrationVersion
			srv := mcp.New(mcp.Options{
				Name:      "tuios",
				Version:   version,
				Write:     write,
				ScopeAll:  scope == session.ScopeAll,
				PaneID:    os.Getenv(envvars.PaneID),
				PaneToken: os.Getenv(envvars.PaneToken),
				Dial:      dialMCPConn,
				Verbs:     mcpVerbDocs(),
				Leave:     mcpLeaveAgentTools(),
				Log: func(format string, args ...any) {
					fmt.Fprintf(os.Stderr, "tuios mcp: "+format+"\n", args...)
				},
			})
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return srv.Serve(ctx, os.Stdin, os.Stdout)
		},
	}
	cmd.Flags().BoolVar(&write, "write", false, "List the tools that type into panes: send_text, send_keys, ask_agent, respond and fan")
	cmd.Flags().StringVar(&scope, "scope", session.ScopeOwn, "own: only this pane's session and fan group. all: every session")
	cmd.Flags().IntVar(&integrationVersion, "integration", 0, "Marks an entry tuios integration install wrote")
	_ = cmd.Flags().MarkHidden("integration")
	return cmd
}

func mcpVerbDocs() []mcp.VerbDoc {
	raw, err := jsonx.Marshal(session.VerbDocs())
	if err != nil {
		return nil
	}
	var out []mcp.VerbDoc
	_ = jsonx.Unmarshal(raw, &out)
	return out
}

func mcpSocketPath() (string, error) {
	if s := os.Getenv(envvars.Socket); s != "" {
		return s, nil
	}
	return session.GetSocketPath()
}

func dialMCPConn() (mcp.Conn, error) {
	path, err := mcpSocketPath()
	if err != nil {
		return nil, err
	}
	c, err := session.DialVerbClientAt(path, version)
	if err != nil {
		return nil, errfmt.Errorf("no tuios daemon answered on %s: %w. Start tuios, or run tuios new --detach", path, err)
	}
	return mcpConn{c}, nil
}

type mcpConn struct{ c *session.VerbClient }

func (m mcpConn) Call(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	raw, err := m.c.CallWithTimeout(verb, params, timeout)
	if ce, ok := errors.AsType[*session.VerbCallError](err); ok {
		var hint any
		if ce.Hint != nil {
			hint = ce.Hint
		}
		return nil, &mcp.CallError{Code: ce.Code, Message: ce.Message, Hint: hint}
	}
	return raw, err
}

func (m mcpConn) ReadEventLine(timeout time.Duration) ([]byte, error) {
	return m.c.ReadEventLine(timeout)
}

func (m mcpConn) Close() error { return m.c.Close() }

func mcpLeaveAgentTools() func(verb string) bool {
	cfg, err := config.LoadUserConfig()
	if err != nil || cfg == nil || cfg.Agents.On() {
		return nil
	}
	return func(verb string) bool { return session.AgentOnlyCall(verb, nil) }
}
