package main

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func newSSHCommand() *cobra.Command {
	var sshPort, sshHost, sshKeyPath, sshDefaultSession, sshAuthorizedKeys string
	var sshEphemeral, sshNoAuth bool
	var sshHandshakeTimeout, sshIdleTimeout time.Duration
	var sshMaxHandshakes, sshMaxSessions int

	sshCmd := &cobra.Command{
		Use:   "ssh",
		Short: "Run tuios as an SSH server",
		RunE: func(cmd *cobra.Command, _ []string) error {
			startPprofServer()
			f := sshServerFlags{
				host:           sshHost,
				port:           sshPort,
				keyPath:        sshKeyPath,
				defaultSession: sshDefaultSession,
				authorizedKeys: sshAuthorizedKeys,
				ephemeral:      sshEphemeral,
				noAuth:         sshNoAuth,
			}
			flags := cmd.Flags()
			if flags.Changed("handshake-timeout") {
				f.handshakeTimeout = &sshHandshakeTimeout
			}
			if flags.Changed("idle-timeout") {
				f.idleTimeout = &sshIdleTimeout
			}
			if flags.Changed("max-handshakes") {
				f.maxHandshakes = &sshMaxHandshakes
			}
			if flags.Changed("max-sessions") {
				f.maxSessions = &sshMaxSessions
			}
			if err := f.checkLimits(); err != nil {
				return err
			}
			if err := startCPUProfile(); err != nil {
				return err
			}
			defer stopCPUProfile()
			return runSSHServer(f)
		},
	}
	sshCmd.Flags().StringVar(&sshPort, "port", "2222", "SSH server port")
	sshCmd.Flags().StringVar(&sshHost, "host", "localhost", "SSH server host")
	sshCmd.Flags().StringVar(&sshKeyPath, "key-path", "", "Path to SSH host key (auto-generated if not specified)")
	sshCmd.Flags().StringVar(&sshDefaultSession, "default-session", "", "Default session name for all connections")
	sshCmd.Flags().BoolVar(&sshEphemeral, "ephemeral", false, "Run in ephemeral mode (standalone, no daemon)")
	sshCmd.Flags().StringVar(&sshAuthorizedKeys, "authorized-keys", "", "Path to the public keys allowed to connect (default ~/.config/tuios/authorized_keys). Keys with options are not accepted")
	sshCmd.Flags().BoolVar(&sshNoAuth, "no-auth", false, "Give every connection a shell without checking who it is (trusted networks only)")
	sshCmd.Flags().DurationVar(&sshHandshakeTimeout, "handshake-timeout", config.SSHDefaultHandshakeTimeout, "Close a connection that does not log in within this time. 0 turns the limit off. Replaces handshake_timeout in [ssh]")
	sshCmd.Flags().DurationVar(&sshIdleTimeout, "idle-timeout", config.SSHDefaultIdleTimeout, "Close a connection after this time with no traffic. 0 turns the limit off. Replaces idle_timeout in [ssh]")
	sshCmd.Flags().IntVar(&sshMaxHandshakes, "max-handshakes", config.SSHDefaultMaxHandshakes, "Close a new connection at once when this many connections are logging in. 0 turns the limit off. Replaces max_handshakes in [ssh]")
	sshCmd.Flags().IntVar(&sshMaxSessions, "max-sessions", config.SSHDefaultMaxSessions, "Refuse a new session when this many sessions are open. 0 turns the limit off. Replaces max_sessions in [ssh]")
	return sshCmd
}
