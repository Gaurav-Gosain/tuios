// Package session provides persistent session management for TUIOS.
// It implements a daemon-client architecture similar to tmux, allowing
// terminal sessions to persist when the client disconnects.
package session

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// MessageType identifies the type of protocol message.
type MessageType uint8

const (
	// Client -> Server messages
	MsgHello            MessageType = iota + 1 // Initial handshake with client info
	MsgAttach                                  // Attach to a session
	MsgDetach                                  // Detach from session (session persists)
	MsgNew                                     // Create a new session
	MsgList                                    // List available sessions
	MsgKill                                    // Kill/terminate a session
	MsgInput                                   // Keyboard/mouse input bytes
	MsgResize                                  // Terminal resize event
	MsgPing                                    // Asks for a MsgPong; a client sends it after a large input as a barrier (paste_retry.go)
	MsgCreatePTY                               // Create new PTY in session
	MsgClosePTY                                // Close a PTY
	MsgListPTYs                                // Reserved: list PTYs (no sender)
	MsgFocusPTY                                // Reserved: focus PTY (never dispatched)
	MsgGetState                                // Reserved: get session state (no sender)
	MsgUpdateState                             // Update session state
	MsgSubscribePTY                            // Subscribe to PTY output
	MsgUnsubscribePTY                          // Unsubscribe from PTY output
	MsgGetTerminalState                        // Get terminal state for a PTY
	MsgExecuteCommand                          // Execute a tape command (routed to TUI)
	MsgSendKeys                                // Reserved: send-keys moved to the JSON verb plane
	MsgSetConfig                               // Reserved: set-config moved to the JSON verb plane
	MsgCapturePane                             // Reserved: capture-pane moved to the JSON verb plane

	// Server -> Client messages
	MsgWelcome       // Response to Hello with server info
	MsgAttached      // Successfully attached to session
	MsgDetached      // Confirm detach
	MsgSessionList   // List of sessions
	MsgOutput        // Reserved: never sent
	MsgError         // Error message
	MsgPong          // Response to MsgPing
	MsgSessionEnded  // Session terminated
	MsgWindowChanged // Reserved: never sent
	MsgPTYList       // Reserved: response to MsgListPTYs
	MsgPTYCreated    // New PTY created
	MsgPTYClosed     // PTY closed
	MsgPTYOutput     // Output from a specific PTY
	MsgStateData     // Reserved: response to MsgGetState
	MsgTerminalState // Terminal state for a PTY (screen + scrollback)
	MsgCommandResult // Result of a remote command execution
	MsgRemoteCommand // Remote command from daemon to TUI client for execution
	MsgGetLogs       // Request to retrieve daemon logs
	MsgLogsData      // Response with log entries
	MsgQueryWindows  // Reserved: list-windows moved to the JSON verb plane
	MsgWindowList    // Reserved: response to MsgQueryWindows
	MsgQuerySession  // Reserved: session-info moved to the JSON verb plane
	MsgSessionInfo   // Reserved: response to MsgQuerySession

	// Multi-client support messages
	MsgStateSync     // Broadcast state update to all clients in session
	MsgClientJoined  // Notification that another client joined the session
	MsgClientLeft    // Notification that another client left the session
	MsgSessionResize // Session effective size changed (min of all clients)
	MsgForceRefresh  // Reserved: refreshes ride the client event channel now
	// MsgRequestFullSync is declared and never sent. No daemon has ever had a
	// handler for it, and the case it was meant for, a client that missed a
	// state sync, is handled where the sync is queued instead: the queue keeps
	// the newest snapshot rather than the first (see app.OS.QueueStateSync), so
	// there is nothing to re-request. It stays in place because the iota order
	// is the wire format and removing it would move every value below it.
	MsgRequestFullSync

	// Appended after all existing types to keep every value above stable for
	// older clients that share this iota order.
	MsgResurrect  // Restore a saved session on demand (cold-start restore)
	MsgPTYResized // A pane's emulator changed size at this point in its output stream
	// MsgAgentMail is one message stored in the session's agent ring, pushed to
	// every attached TUI client at the moment it is stored. It exists because an
	// attached client is the one reader that cannot poll: an idle client must do
	// no work, and a message an agent leaves has to reach the person anyway.
	MsgAgentMail
	// MsgHostsChanged tells every attached TUI client that the daemon's [hosts]
	// table changed: a host was added, removed or redialed. It is pushed for
	// the same reason MsgAgentMail is: a client whose daemon has no hosts stops
	// polling for them, so the only way it can learn about the first host is
	// to be told. It carries no listing; the client polls once on receipt.
	MsgHostsChanged
	// MsgReadDir asks the daemon to list a directory, and MsgDirListing is the
	// answer. Appended, so every value above stays where an older peer expects
	// it; see the note on ProtocolVersion.
	//
	// The rail's file section used to read the filesystem itself. That was the
	// same machine as the pane for as long as a pane could only be on this
	// machine, and federation ended that: a client attached to a session on
	// another host was listing its own disk and reporting that the pane's
	// directory did not exist. The daemon that owns the pane owns the
	// filesystem the pane is on, so the listing is asked for rather than taken.
	//
	// Over a link it keeps to the read rules file-list keeps to
	// (verb_files_confine.go). A machine that may list panes is not thereby
	// one that may list ~/.ssh or /proc.
	MsgReadDir
	MsgDirListing
	// MsgClientFocus reports whether the host terminal of a TUI client has
	// focus, from the terminal's focus events (DECSET 1004). A client sends it
	// only to a daemon whose welcome set ClientFocus, so an older daemon never
	// receives a type it would refuse. See client_focus.go.
	MsgClientFocus
	// MsgLayoutTree carries one workspace's BSP tree as a client just shaped
	// it, as an op the daemon applies and versions. A client sends it only to
	// a daemon whose welcome set LayoutTreeOps. See layout_tree.go.
	MsgLayoutTree
	// MsgTypeAtPrompt asks the daemon to write text to a pane only if the
	// pane's shell holds the terminal, and MsgPromptTyped says whether it did.
	// The daemon owns the PTY, so it is the one side that can see a daemon
	// pane at its prompt, and checking and writing in one step leaves no gap
	// for a program to start in between. A client sends it only to a daemon
	// whose welcome set TypeAtPrompt. See type_at_prompt.go.
	MsgTypeAtPrompt
	MsgPromptTyped
	// MsgClientGraphics updates the graphics a TUI client's terminal draws,
	// after the hello: an SSH client's terminal is asked for DA1 only once
	// the session runs. A client sends it only to a daemon whose welcome set
	// ClientGraphics. See client_graphics.go.
	MsgClientGraphics
	// MsgMasterLayout carries one workspace's master-stack shape (the master
	// position and count) as an op the daemon applies and versions. A client
	// sends it only to a daemon whose welcome set MasterLayoutOps. See
	// master_layout.go.
	MsgMasterLayout
	// MsgClientActivity says the person at a TUI client gave input: a key, a
	// paste, a click, a drag or a wheel turn. The window_size latest policy
	// reads it to pick the client whose size the session takes. A client
	// sends it only to a daemon whose welcome set WindowSize. See
	// window_size.go.
	MsgClientActivity
	// MsgWatchDir asks the daemon to say when the names in one folder change,
	// and MsgDirChanged is it saying so. One watch per connection: a new
	// MsgWatchDir replaces the last, and an empty folder ends it. The rail's
	// files section asks for it when it lists a folder this client cannot
	// watch itself, because the folder is on another machine. A client sends
	// it only to a daemon whose welcome set DirWatch. See daemon_dirwatch.go.
	MsgWatchDir
	MsgDirChanged
	// MsgSidebarVisibility says whether the session shows the sidebar rail,
	// as an op the daemon applies and versions. A client sends it only to a
	// daemon whose welcome set SidebarOps. See sidebar_visibility.go.
	MsgSidebarVisibility
	// MsgSessionUsed says the person used the client's session: a key, a
	// paste, a click, a drag or a wheel turn from the terminal the client
	// runs in. Keys a script sends through the client (send-keys, a tape)
	// are not reported. A bare attach picks the session used last. A client
	// sends it only to a daemon whose welcome set SessionUsed. See
	// session_used.go.
	MsgSessionUsed
	// MsgSessionsChanged tells a client that the session listing changed: a
	// session, a window, a title, a folder or an agent state it shows. It has
	// no payload. The client asks for the listing again. The daemon sends it
	// only to a client whose hello set ListingPush. See
	// daemon_listing_push.go.
	MsgSessionsChanged
	// MsgPaneMark tells a client that a pane it does not stream rang the
	// bell or printed, once until the client subscribes to the pane or drops
	// it. The daemon sends it only to a client whose hello set PaneMarks.
	// See pane_marks.go.
	MsgPaneMark
	// MsgGoodbye is the daemon's last message to a client before it stops:
	// why it stops. The daemon sends it only to a client whose hello set
	// Goodbye. See daemon_goodbye.go.
	MsgGoodbye
	// MsgTMLSurface is one TML surface as the daemon holds it: the tree, the
	// state and the version, or a mark that it closed. The daemon sends it
	// only to a client whose hello set TMLSurfaces. See tml_surface.go.
	MsgTMLSurface
	// MsgPluginApprovals lists the native plugins that wait for the
	// person's approval on this machine (PluginApprovalsPayload). An empty
	// list closes the client's dialog. The daemon sends it only to a client
	// whose hello set PluginApprovals. See plugin_approval.go.
	MsgPluginApprovals
	// MsgDaemonUpgrading tells a TUI client, just before the daemon closes
	// its connection, that a live upgrade is replacing the daemon's image and
	// every pane keeps running. A local client waits for the new image and
	// attaches again; one that cannot says so when it exits, rather than that
	// the daemon was lost. An older client ignores the type and says the
	// daemon was lost. See handoff.go.
	MsgDaemonUpgrading
	// MsgPluginUI carries a plugin's dock cells or one notice
	// (PluginUIPayload), to the clients that read MsgPluginApprovals. See
	// plugin_ui.go.
	MsgPluginUI
	// MsgPrompt carries the open prompt, or a mark that it closed
	// (PromptPayload). The daemon sends it only to a client whose hello set
	// Prompts. An older client sends none and is sent none. See prompt.go.
	MsgPrompt
	// MsgClientTheme reports the theme a TUI client shows, previews from the
	// theme picker included (ClientThemePayload). The daemon publishes it as a
	// theme event. A client sends it only to a daemon whose welcome set
	// ThemeEvents. See theme_event.go.
	MsgClientTheme
	// MsgReadHistory asks for history lines of a pane by number
	// (ReadHistoryPayload), and MsgHistoryPage answers it. A client sends it
	// only when both sides listed FeatureRemoteHistory. See pty_history.go.
	MsgReadHistory
	MsgHistoryPage
	// MsgPTYFrame is one frame of a pane the client is behind on
	// (PTYFramePayload), sent in place of its bytes. MsgPTYLag is the
	// client's report that it is behind on a pane (PTYLagPayload). Both only
	// when both sides listed FeaturePTYFrames. See pty_frames.go.
	MsgPTYFrame
	MsgPTYLag
	// MsgPTYFrameDrawn is the client's report that it drew a frame of a pane
	// (PTYFrameDrawnPayload). Only when both sides listed
	// FeaturePTYFrameAcks. See pty_frames.go.
	MsgPTYFrameDrawn
	// MsgScrollColumns carries one workspace's scrolling layout columns as a
	// client just shaped them, as an op the daemon applies and versions. A
	// client sends it only to a daemon whose welcome set ScrollColumnOps. See
	// scroll_columns.go.
	MsgScrollColumns
	// MsgPTYGraphicsMark follows each kitty graphics frame the daemon sends
	// a client, and MsgPTYGraphicsTaken is the client's report that its
	// terminal took everything up to a mark (both PTYGraphicsMarkPayload).
	// Only when both sides listed FeatureGraphicsHold. See
	// graphics_backpressure.go.
	MsgPTYGraphicsMark
	MsgPTYGraphicsTaken

	// msgTypeEnd is one past the last message type. It stays last: a type
	// added above it is walked by the tests that sweep every type.
	msgTypeEnd
)

// DaemonUpgradingPayload is the body of MsgDaemonUpgrading: the version the
// daemon is being upgraded to, and the path of the binary the person
// confirmed for it. A local client runs that binary as its own new image, so
// it is on the build the daemon is (see app/upgrade_follow.go). Binary is
// empty from an older daemon, and gob drops it for an older client.
type DaemonUpgradingPayload struct {
	Version string
	Binary  string
}

// WatchDirPayload is the body of MsgWatchDir. WindowID is the pane the folder
// was listed for, which says which machine the folder is on. An empty Dir ends
// the watch.
type WatchDirPayload struct {
	WindowID string
	Dir      string
}

// DirChangedPayload is the body of MsgDirChanged: the folder whose names
// changed.
type DirChangedPayload struct {
	Dir string
}

// HostsChangedPayload names the change behind a MsgHostsChanged push.
type HostsChangedPayload struct {
	Added    []string
	Removed  []string
	Redialed []string
	// Changed names hosts whose link, sessions or agents changed, pushed by
	// the fleet (host_fleet.go). Added after the others: gob drops a field the
	// reader does not have, so an older client reads the push as before.
	Changed []string
}

// Message is the base protocol message structure.
// Wire format (v2): [4 bytes length][1 byte type][1 byte codec][payload]
// The codec byte is 0 (gob) or 2 (gob after an 8-byte request id, see
// wireCodecGobTagged). The value 1 once meant JSON and stays reserved.
type Message struct {
	Type    MessageType
	Payload []byte
	// ReqID ties a reply to the request it answers. A client sets it on a
	// request it waits for, and the daemon copies it onto every message it
	// sends in answer, MsgError included. Zero is a message that answers
	// nothing in particular: a broadcast, a push, or anything to or from a
	// peer that does not read request ids. It travels in the frame header
	// (wireCodecGobTagged), outside the payload, so a reply is matched to its
	// request without decoding it.
	ReqID uint64
}

// HelloPayload is sent by client on initial connection.
type HelloPayload struct {
	Version   string `json:"version"`    // Client version
	Term      string `json:"term"`       // TERM environment variable
	ColorTerm string `json:"color_term"` // COLORTERM environment variable
	Shell     string `json:"shell"`      // Preferred shell
	Width     int    `json:"width"`      // Terminal width
	Height    int    `json:"height"`     // Terminal height
	// Graphics capabilities from client's terminal
	PixelWidth    int    `json:"pixel_width,omitempty"`    // Terminal width in pixels
	PixelHeight   int    `json:"pixel_height,omitempty"`   // Terminal height in pixels
	CellWidth     int    `json:"cell_width,omitempty"`     // Cell width in pixels
	CellHeight    int    `json:"cell_height,omitempty"`    // Cell height in pixels
	KittyGraphics bool   `json:"kitty_graphics,omitempty"` // Kitty graphics protocol support
	SixelGraphics bool   `json:"sixel_graphics,omitempty"` // Sixel graphics support
	TerminalName  string `json:"terminal_name,omitempty"`  // Detected terminal (kitty, wezterm, etc.)
	// KittyAnimation says the host terminal edits image frames (kitty a=f,
	// a=a, a=c). Without it the daemon refuses those commands itself, in
	// order with its other answers. See Session.SetKittyAnimation.
	KittyAnimation bool `json:"kitty_animation,omitempty"`
	// SymbolImages says the client draws a pane's sixel image as block
	// glyphs when its terminal has neither sixel nor kitty graphics. Such a
	// client shows the image, so the panes are told they can draw sixel.
	SymbolImages bool `json:"symbol_images,omitempty"`
	// Features is what the client can do beyond the protocol version. See
	// features.go.
	Features []string `json:"features,omitempty"`
	// Protocol is the wire protocol version the client speaks. Zero means a
	// client that predates the field, which is read as LegacyProtocolVersion:
	// gob ignores a field the peer does not know, so silence here is age, not
	// disagreement.
	Protocol int `json:"protocol,omitempty"`
	// LayoutTreeOps says the client sends BSP trees as MsgLayoutTree ops, and
	// ScratchWorkspaces that it shows a scratch group from its own workspace.
	// Every client sets both, and a v0.12 daemon reads them, so they stay on
	// the wire. This daemon does not read them.
	LayoutTreeOps     bool `json:"layout_tree_ops,omitempty"`
	ScratchWorkspaces bool `json:"scratch_workspaces,omitempty"`
	// DaemonActions says the client sends the keymap actions that are an op
	// on session state (daemonActions) to the daemon as an intent, and takes
	// their result from the state push. The daemon runs those actions itself
	// only while every attached client says so; for a client that predates
	// it they are routed to it as before. See daemon_actions.go.
	DaemonActions bool `json:"daemon_actions,omitzero"`
	// ScrollColumnOps says the client sends its scrolling layout columns as
	// MsgScrollColumns ops and takes the session's columns from every state.
	// The daemon then keeps the columns out of its pushes. A client that
	// predates it sends them in its pushes, which the daemon takes as before.
	// See scroll_columns.go.
	ScrollColumnOps bool `json:"scroll_column_ops,omitzero"`
	// WindowSize says the client reports input with MsgClientActivity and
	// can draw a session larger than its own terminal, as a view that
	// follows the cursor. Every client sets it and a v0.12 daemon reads it.
	// This daemon does not. See window_size.go.
	WindowSize bool `json:"window_size,omitzero"`
	// HoldOptions says the client applies a set_config with ConfigNoSave
	// and keeps the value out of its config file. A client that predates it
	// would save the value, so the daemon refuses set-option no_save for it.
	HoldOptions bool `json:"hold_options,omitzero"`
	// SSHAuthSock is the client's SSH_AUTH_SOCK. With [daemon] ssh_agent =
	// "follow", the session's agent link points at it while this client is
	// the newest to attach or use the session. Only the tuios attach and new
	// commands send it. See ssh_agent_follow.go.
	SSHAuthSock string `json:"ssh_auth_sock,omitempty"`
	// Display is the client's WAYLAND_DISPLAY, XDG_RUNTIME_DIR, DISPLAY and
	// XAUTHORITY. With [daemon] display = "follow" and a daemon that has no
	// display of its own, new panes of the session get them while this
	// client is the newest to attach or use the session. Only the tuios
	// attach and new commands send it. gob drops it on a daemon that
	// predates it, and a client that predates it sends none. See
	// display_follow.go.
	Display ClientDisplay `json:"display,omitzero"`
	// Machine is the short host name of the machine the client runs on. A
	// larger client names it in the hint over the space a smaller session
	// leaves. It is a label and nothing else: no check reads it. The daemon
	// keeps it only when it is a valid link peer name.
	Machine string `json:"machine,omitempty"`
	// ClientKind says what serves the client when it is not a terminal on
	// Machine: "ssh" for the SSH server, "web" for tuios-web. The hint names
	// such a client by its kind, since Machine is the server's.
	ClientKind string `json:"client_kind,omitempty"`
	// ViewChrome says the client draws a session of another size, or one
	// whose agreed reserve is less than its own chrome, as a view inside its
	// own chrome. Under latest the daemon leaves the chrome of such a client
	// out of the agreed reserve when it is not the session's size. Every
	// client sets it and a v0.12 daemon reads it. This daemon does not. See
	// calculateSessionReserve.
	ViewChrome bool `json:"view_chrome,omitzero"`
	// ListingPush says the client reads MsgSessionsChanged. The daemon sends
	// it to no other client. See daemon_listing_push.go.
	ListingPush bool `json:"listing_push,omitzero"`
	// PaneMarks says the client reads MsgPaneMark. The daemon sends it to no
	// other client. See pane_marks.go.
	PaneMarks bool `json:"pane_marks,omitzero"`
	// Goodbye says the client reads MsgGoodbye. See daemon_goodbye.go.
	Goodbye bool `json:"goodbye,omitzero"`
	// TMLSurfaces says the client draws TML surfaces: it reads
	// MsgTMLSurface. The daemon sends it to no other client. A client
	// attached through a host sets it too, and draws them only when the
	// welcome sets TMLLink. See tml_surface.go.
	TMLSurfaces bool `json:"tml_surfaces,omitzero"`
	// PluginApprovals says the client asks the person about native plugins
	// that wait for approval: it reads MsgPluginApprovals. The daemon sends
	// it to no other client. See plugin_approval.go.
	PluginApprovals bool `json:"plugin_approvals,omitzero"`
	// Prompts says the client shows prompts in its palette: it reads
	// MsgPrompt. The daemon sends it to no other client. See prompt.go.
	Prompts bool `json:"prompts,omitzero"`
}

// WelcomePayload is sent by server in response to Hello.
type WelcomePayload struct {
	Version      string   `json:"version"`       // Server version
	SessionNames []string `json:"session_names"` // Available sessions
	// Protocol is the wire protocol version the daemon speaks. Zero means a
	// daemon that predates the field; see HelloPayload.Protocol.
	Protocol int `json:"protocol,omitempty"`
	// Features is what the daemon can do beyond the protocol version. See
	// features.go.
	Features []string `json:"features,omitempty"`
	// ClientFocus says the daemon reads MsgClientFocus. gob leaves it false
	// from a daemon that predates it, and the client then sends none.
	ClientFocus bool `json:"client_focus,omitempty"`
	// LayoutTreeOps says the daemon reads MsgLayoutTree. A client that sees it
	// false (a daemon that predates it) keeps sending its trees inside its
	// state pushes, which is what every client did before.
	LayoutTreeOps bool `json:"layout_tree_ops,omitempty"`
	// TypeAtPrompt says the daemon answers MsgTypeAtPrompt. A client that
	// does not see it types nothing into a daemon pane it cannot check.
	TypeAtPrompt bool `json:"type_at_prompt,omitempty"`
	// ClientGraphics says the daemon reads MsgClientGraphics.
	ClientGraphics bool `json:"client_graphics,omitempty"`
	// KittyAnimationRefusal says the daemon refuses a kitty frame edit in a
	// pane itself when not every attached client's host can make it. A client
	// that does not see it (a daemon that predates it) refuses the edit
	// itself, as every client did before. See Daemon.recountTUIClients.
	KittyAnimationRefusal bool `json:"kitty_animation_refusal,omitempty"`
	// MasterLayoutOps says the daemon reads MsgMasterLayout. A client that
	// does not see it keeps a master layout change to itself.
	MasterLayoutOps bool `json:"master_layout_ops,omitzero"`
	// WindowSize says the daemon reads MsgClientActivity and can size a
	// session larger than a client. A client that does not see it (a daemon
	// that predates it) never draws a session larger than its own terminal
	// and sends no activity.
	WindowSize bool `json:"window_size,omitzero"`
	// DirWatch says the daemon reads MsgWatchDir and sends MsgDirChanged.
	DirWatch bool `json:"dir_watch,omitzero"`
	// SidebarOps says the daemon reads MsgSidebarVisibility and keeps whether
	// the rail is shown as session state. A client that does not see it keeps
	// its rail to itself, as every client did before.
	SidebarOps bool `json:"sidebar_ops,omitzero"`
	// ThemeEvents says the daemon reads MsgClientTheme. A client that does
	// not see it reports no theme.
	ThemeEvents bool `json:"theme_events,omitzero"`
	// DaemonActions says the daemon runs the actions of daemonActions itself
	// when an attached client sent DaemonActions in its hello. A client that
	// does not see it runs them in its own state, as before.
	DaemonActions bool `json:"daemon_actions,omitzero"`
	// ScrollColumnOps says the daemon reads MsgScrollColumns. A client that
	// does not see it sends its columns in its pushes, as before.
	ScrollColumnOps bool `json:"scroll_column_ops,omitzero"`
	// RequestIDs says the daemon reads tagged frames and tags its answer to a
	// tagged request with the same id (see Message.ReqID). A client that does
	// not see it matches replies by message type, as every client did before.
	RequestIDs bool `json:"request_ids,omitzero"`
	// EmptyWorkspacePanes says the daemon reads ExecuteCommandPayload's
	// Workspace, CwdFrom and FocusIfShown on a NewWindow. A client that does
	// not see it opens no pane on a switch to an empty workspace: an older
	// daemon would open it on the workspace the person left, or move the
	// session to it.
	EmptyWorkspacePanes bool `json:"empty_workspace_panes,omitzero"`
	// SessionUsed says the daemon reads MsgSessionUsed. A client that does
	// not see it sends none, and an older daemon picks a bare attach by
	// activity alone.
	SessionUsed bool `json:"session_used,omitzero"`
	// DetachOthers says the daemon reads AttachPayload.DetachOthers. A client
	// asked for tuios attach -d warns when it does not see it: an older
	// daemon attaches and detaches nobody.
	DetachOthers bool `json:"detach_others,omitzero"`
	// ListingPush says the daemon sends MsgSessionsChanged to a client whose
	// hello set ListingPush. Such a client stops polling the listing. A
	// client that does not see it (a daemon that predates it) keeps polling.
	ListingPush bool `json:"listing_push,omitzero"`
	// PaneMarks says the daemon sends MsgPaneMark to a client whose hello set
	// PaneMarks. A client that does not see it (a daemon that predates it)
	// marks no tab for a pane it does not stream.
	PaneMarks bool `json:"pane_marks,omitzero"`
	// TMLLink says the daemon serves its TML surfaces to a client attached
	// over a link: it takes tml-input, tml-get and tml-place from that
	// machine. A client attached through a host draws a surface only when
	// it sees this. Otherwise it says the far daemon is too old. See
	// tml_surface.go, "Surfaces over a link".
	TMLLink bool `json:"tml_link,omitzero"`
}

// AttachPayload requests attachment to a session.
type AttachPayload struct {
	SessionName string `json:"session_name"`         // Session to attach to (empty = default)
	CreateNew   bool   `json:"create_new,omitempty"` // Create if doesn't exist
	Width       int    `json:"width"`                // Client terminal width
	Height      int    `json:"height"`               // Client terminal height
	// Reserve is the chrome this client draws around the panes. See
	// LayoutReserve. A client that sends none reserves nothing, which is what an
	// older client means and what a client with no chrome means.
	Reserve LayoutReserve `json:"reserve,omitempty"`
	// Served marks a client that serves a remote viewer (tuios-web, the SSH
	// server). Its size is the viewer's, not its own terminal's, so it is not
	// refused for running in a pane of the session. See nested_attach.go.
	Served bool `json:"served,omitempty"`
	// AllowNested lets the attach through from a pane of its own session, as
	// tuios attach --force asks.
	AllowNested bool `json:"allow_nested,omitempty"`
	// NestProbe is the nonce of the probe the client wrote to its terminal.
	// See nest_probe.go.
	NestProbe string `json:"nest_probe,omitempty"`
	// ViewOnly marks a client that sends no input, such as a tuios-web
	// viewer started with --read-only. Under the largest and latest
	// window_size policies it does not count toward the session's size;
	// under smallest it counts like any client. An older daemon ignores it.
	ViewOnly bool `json:"view_only,omitzero"`
	// UpgradeDialog says the client shows a live upgrade's dialog to the
	// person at it and answers it only with a key they pressed: the tuios
	// TUI, and not gui-bridge, whose renderer is never a key. Only such a
	// client counts as one that could answer a pane's upgrade. A client that
	// predates it sends none, and does not count. See upgrade_confirm.go.
	UpgradeDialog bool `json:"upgrade_dialog,omitzero"`
	// PluginDialog says the client shows a plugin change's dialog, asked for
	// from a pane, in the same way (plugin_confirm.go). A client that
	// predates it sends none, and does not count.
	PluginDialog bool `json:"plugin_dialog,omitzero"`
	// Passive displays and accepts input for a pane but does not implement
	// renderer commands (for example a session shown in a sidebar rail).
	// Command routing skips it; its viewport does not size the shared session.
	Passive bool `json:"passive,omitempty"`
	// Cwd is the start directory of a session this attach creates, whether
	// unnamed/default or named with CreateNew. See NewPayload.Cwd. An attach
	// to a session that exists ignores it.
	Cwd string `json:"cwd,omitempty"`
	// DetachOthers takes every other client off the session as this one
	// attaches, as tuios attach -d asks. See detach_client.go. An older
	// daemon ignores it.
	DetachOthers bool `json:"detach_others,omitzero"`
	// Reconnect marks the attach a client makes on its own to get back a
	// session it lost, through a host link that dropped. It is not the
	// person attaching, so single_client does not detach anybody for it.
	Reconnect bool `json:"reconnect,omitzero"`
}

// LayoutReserve is the rows and columns a client keeps for its own chrome (the
// sidebar rail, the dock) before a single pane is placed.
//
// It is on the wire because a pane's box is not a per-client quantity. Every
// client attached is looking at the same PTYs, and a PTY has exactly one size,
// so the box the panes are partitioned into has to be identical everywhere. The
// daemon takes the largest reserve any client asks for and hands that back as
// the session's; a client whose own chrome is narrower than the agreed reserve
// leaves the difference blank rather than handing it to the panes.
//
// Without this each client folded its own reserve into the box privately, so
// two clients with different chrome partitioned different boxes, computed
// different rectangles for the same panes, and dragged the shared PTYs back and
// forth between the two answers: a narrowing resize each way, on every push.
type LayoutReserve struct {
	Left   int `json:"left,omitempty"`
	Right  int `json:"right,omitempty"`
	Top    int `json:"top,omitempty"`
	Bottom int `json:"bottom,omitempty"`
}

// Max returns the reserve that satisfies both, which is the one a session
// agrees on: every client's own chrome fits inside it.
func (r LayoutReserve) Max(o LayoutReserve) LayoutReserve {
	return LayoutReserve{
		Left:   max(r.Left, o.Left),
		Right:  max(r.Right, o.Right),
		Top:    max(r.Top, o.Top),
		Bottom: max(r.Bottom, o.Bottom),
	}
}

// AttachedPayload confirms successful session attachment.
type AttachedPayload struct {
	SessionName string        `json:"session_name"`    // Attached session name
	SessionID   string        `json:"session_id"`      // Session unique ID
	Width       int           `json:"width"`           // Current session width
	Height      int           `json:"height"`          // Current session height
	WindowCount int           `json:"window_count"`    // Number of windows in session
	State       *SessionState `json:"state,omitempty"` // Session state for restore
	// Reserve is the session's agreed chrome reserve, the largest any attached
	// client asks for. The panes go in what is left of the size above.
	Reserve LayoutReserve `json:"reserve,omitempty"`
	// Generation is where this session's layout had got to when the reply was
	// written, so a broadcast still in flight from before it is recognised as
	// stale. See SessionResizePayload.Generation.
	Generation uint64 `json:"generation,omitempty"`
	// HumanNonce is a secret issued for this attach. The client passes it as
	// human_nonce when it sends mail from=human, and the daemon stores such
	// mail as verified_human only while the attach it was issued to is live.
	// Empty from an older daemon, which verifies nothing; a client then sends
	// no nonce and its mail is stored as claimed_human.
	HumanNonce string `json:"human_nonce,omitempty"`
	// Rig says the daemon is a docs rig (rig.go). A client started with
	// TUIOS_RIG=1 then lets a tape's keys act for the person. False from an
	// older daemon.
	Rig bool `json:"rig,omitempty"`
	// Policy is the window_size policy the size above was settled under. A
	// client reports input only under latest, and a resize broadcast is not
	// sent to the client it answers, so the reply has to say it. Empty from
	// an older daemon, which leaves the client reporting all input.
	Policy string `json:"policy,omitempty"`
	// SizedBy names the machine of the client whose size the session took,
	// for the hint a larger client shows. Empty when it is not known.
	SizedBy string `json:"sized_by,omitempty"`
	// SizedByClient is the connection ID of that client, and ClientID is
	// this client's own. Together they tell a client whether it sets the
	// size. Under latest a client that does not lays the panes out around
	// the agreed reserve alone. Empty from an older daemon.
	SizedByClient string `json:"sized_by_client,omitempty"`
	ClientID      string `json:"client_id,omitempty"`
	// SizedByKind is that client's ClientKind. See HelloPayload.ClientKind.
	SizedByKind string `json:"sized_by_kind,omitempty"`
	// ClientCount is how many TUI clients the session has with this one. A
	// client alone in its session draws no leftover.
	ClientCount int `json:"client_count,omitempty"`
}

// NewPayload requests creation of a new session.
type NewPayload struct {
	SessionName string `json:"session_name,omitempty"` // Desired session name (auto-generated if empty)
	Width       int    `json:"width"`                  // Initial terminal width
	Height      int    `json:"height"`                 // Initial terminal height
	// Detach requests a headless session: the daemon spawns an initial window
	// with no client attached, so the session is immediately usable by control
	// verbs. Additive and backward compatible; older daemons ignore it and
	// simply create an empty session. Zero value keeps the pre-existing
	// "create an empty session" behavior.
	Detach bool `json:"detach,omitempty"`
	// Global creates the session as a global one: a session meant to hold
	// panes from more than one machine. See SessionState.Global.
	//
	// It also suppresses the initial window a detached create would spawn. A
	// global session's first pane is the one the user picks a machine for, and
	// a window spawned here would be a local pane nobody asked for, in the one
	// session whose whole point is that the machine is chosen.
	Global bool `json:"global,omitempty"`
	// Cwd is the directory the session's windows start in when nothing else
	// names one, the first window included. See Session.startDir. An older
	// daemon ignores it, and the windows start in the daemon's directory.
	Cwd string `json:"cwd,omitempty"`
}

// ScratchPanes is how many of windows are scratch panes, shown or hidden.
// The rail pane also carries Scratch and is not one. A daemon from before
// Rail marks it as a scratch pane only.
func ScratchPanes(windows []WindowSummary) int {
	n := 0
	for _, w := range windows {
		if w.Scratch && !w.Rail {
			n++
		}
	}
	return n
}

// RailPanes is how many of windows are the rail pane. It is in a session's
// window count and is not a pane of the session's layout.
func RailPanes(windows []WindowSummary) int {
	n := 0
	for _, w := range windows {
		if w.Rail {
			n++
		}
	}
	return n
}

// WindowSummary is a lightweight per-window entry in a session listing: enough
// for a session-management surface to draw and expand a non-attached session's
// window tree without querying that session's PTYs.
type WindowSummary struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	AgentState string `json:"agent_state,omitempty"`
	// AgentReason is why AgentState is what it is when it is not the state
	// the agent last gave: "silent" for a hooked pane that stopped
	// reporting, whose AgentState here is unknown. Additive and omitted when
	// empty. See WindowState.AgentReason.
	AgentReason string `json:"agent_reason,omitempty"`
	// AgentStateAt is when the pane entered AgentState (Unix nanoseconds).
	// Additive and omitted when zero, so an older peer just reads no elapsed time.
	AgentStateAt int64 `json:"agent_state_at,omitempty"`
	// AgentHarness is which agent is running in the pane, as the detecting
	// manifest or the reporting source named it. Without it a rail watching
	// eight agents cannot say which of them is Claude. Additive and omitted when
	// empty, which is what an older peer sends and what every client reads as
	// "the agent did not say".
	AgentHarness string `json:"agent_harness,omitempty"`
	// AgentMessage is the short note the pane reported alongside its state
	// ("editing files", "awaiting approval"). It is the one thing a rail
	// watching somebody else's session cannot infer from the state alone.
	// Additive and omitted when empty, which is what an older peer sends and
	// what every client reads as "the agent did not say".
	AgentMessage string `json:"agent_message,omitempty"`
	// AgentKind is what sort of block a needs_input pane is on ("approval",
	// "question"), so a rail watching another session can say what the pane
	// wants from you. Empty in any other state. Additive and omitted when
	// empty, which is what an older peer sends and reads as "not said".
	AgentKind string `json:"agent_kind,omitempty"`
	// CompletionSeq is the pane's count of finished turns (see
	// WindowState.CompletionSeq), so a rail can mark a finished turn in a
	// session it is not attached to. Additive and omitted when zero, which is
	// what an older peer sends and what reads as no turn counted.
	CompletionSeq uint64 `json:"completion_seq,omitempty"`
	// AgentMeta is what the pane reported about its agent through
	// set-agent-meta, so a rail watching another session can draw it too.
	// Additive and omitted when empty, which is what an older peer sends.
	AgentMeta []AgentMetaToken `json:"agent_meta,omitempty"`
	// AgentQueued is how many messages wait in the pane's delivery queue, so a
	// rail watching another session can say so. Additive and omitted when zero,
	// which is what an older peer sends.
	AgentQueued int `json:"agent_queued,omitempty"`
	// DraftHeld is WindowState.AgentDraftHeld. Additive and omitted when
	// false, which is what an older peer sends.
	DraftHeld bool `json:"agent_draft_held,omitempty"`
	// AgentSettled is WindowState.AgentSettled, so the agents view of a
	// client watching another session draws the agent on the Settled shelf
	// too. Additive and omitted when false, which is what an older peer sends.
	AgentSettled bool `json:"agent_settled,omitempty"`
	// AgentQuiet is WindowState.AgentQuiet, so a client watching another session
	// draws the mark too. Additive and omitted when false, which is what an older
	// peer sends.
	AgentQuiet bool `json:"agent_quiet,omitempty"`
	// Subagents is how many subagents the pane's agent is running, so a rail
	// watching another session can say so. Additive and omitted when zero,
	// which is what an older peer sends.
	Subagents int `json:"agent_subagents,omitzero"`
	// SubagentList is the subagents themselves
	// (WindowState.AgentSubagentList), so a rail watching another session
	// can draw a row for each. Additive and omitted when empty, which is what
	// an older peer sends.
	SubagentList []SubagentInfo `json:"agent_subagent_list,omitempty"`
	// ProgramStatus is the pane's OSC 7501 records (WindowState.ProgramStatus),
	// so a rail watching another session can show them. Additive and omitted
	// when empty, which is what an older peer sends.
	ProgramStatus []ProgramStatusRecord `json:"program_status,omitempty"`
	// ForegroundCmd is what the pane is running, for a row that would otherwise
	// repeat the title its siblings carry. Empty for a shell and for a pane the
	// user has named, whose name is already the answer. Additive and omitted
	// when empty, so an older peer just reads the title as before.
	ForegroundCmd string `json:"foreground_cmd,omitempty"`
	// Workspace is the workspace the pane sits on, so a client previewing a
	// session it is not attached to can say where a pane lives. Additive and
	// omitted when zero, which is exactly how an older daemon's listing reads:
	// unknown, and the row goes untagged rather than wrongly tagged.
	Workspace int `json:"workspace,omitempty"`
	// Scratch marks the session's scratch terminal, shown or hidden. A rail
	// leaves the row out, as the attached client does. Additive and omitted
	// when false.
	Scratch bool `json:"scratch,omitempty"`
	// Rail marks the client's rail pane, which also carries Scratch so an
	// older reader leaves it out. A count of scratch panes skips it.
	// Additive and omitted when false.
	Rail bool `json:"rail,omitempty"`
	// Note is the pane's return note (WindowState.Note). Additive and omitted
	// when empty, which is what an older peer sends.
	Note string `json:"note,omitempty"`
	// AgentParent is the agent pane that started this one, set only for a
	// pane with an agent link (WindowState.AgentLink), so a rail watching
	// another session can draw the child under its parent. Additive and
	// omitted when nil, which is what an older peer sends.
	AgentParent *PaneRef `json:"agent_parent,omitempty"`
	// Cwd is the folder the pane works in, as WindowState.Cwd has it. The
	// agents view warns when two working agents share one. Additive and
	// omitted when empty.
	Cwd string `json:"cwd,omitempty"`
}

// ClientInfo describes one daemon connection for listing.
type ClientInfo struct {
	ClientID string `json:"client_id"` // Daemon-assigned connection ID
	PID      int    `json:"pid"`       // Kernel peer process ID
	Session  string `json:"session"`   // Current session name, empty while detached
}

// SessionInfo describes a single session for listing.
type SessionInfo struct {
	Name        string `json:"name"`         // Session name
	ID          string `json:"id"`           // Session unique ID
	Created     int64  `json:"created"`      // Unix timestamp of creation
	LastActive  int64  `json:"last_active"`  // Unix timestamp of last activity
	WindowCount int    `json:"window_count"` // Number of windows
	Attached    bool   `json:"attached"`     // Whether a client is attached
	Width       int    `json:"width"`        // Session width
	Height      int    `json:"height"`       // Session height
	// Windows lists per-window summaries so a client can expand a non-attached
	// session's tree from the listing alone. Omitted by older daemons, which
	// older and newer clients both read back as "windows not known yet".
	Windows []WindowSummary `json:"windows,omitempty"`
	// DisplayName and Accent carry the session's daemon-owned label and accent
	// slot. Only a state push carries them, and a push only reaches the session
	// a client is attached to, so without them here a client could not show a
	// label for any session but its own. Both are omitted when unset, which is
	// how a client reads "fall back to Name".
	DisplayName string `json:"display_name,omitempty"`
	Accent      string `json:"accent,omitempty"`
	// Note is the session's return note (SessionState.Note), so a client can
	// show it for a session it is not attached to. Omitted when empty, which
	// is also what an older daemon sends.
	Note string `json:"note,omitempty"`
	// CurrentWorkspace is the workspace the session is showing, which is what
	// decides whether one of its panes counts as "here" and so goes untagged.
	// Additive and omitted when zero; a client reading zero tags nothing, which
	// is the same graceful silence it had before the field existed.
	CurrentWorkspace int `json:"current_workspace,omitempty"`
	// Dir and Branch say where the focused pane's shell is: the directory's
	// base name ("~" for home) and the git branch checked out there. A rail
	// labels an unnamed session with Dir and follows any label with Branch.
	// Both are omitted when unknown, which an older daemon always is.
	Dir    string `json:"dir,omitempty"`
	Branch string `json:"branch,omitempty"`
	// Restored marks a session rebuilt from saved state that nobody has attached
	// to yet, so a listing can say why it is here without the client having to
	// attach to find out. Omitted when false, which is what an older daemon
	// sends and what every client reads as "an ordinary live session".
	Restored bool `json:"restored,omitempty"`
	// Global marks a session meant to hold panes from more than one machine,
	// which the rail files in its own group rather than under a machine. See
	// SessionState.Global. Omitted when false, which is what an older daemon
	// sends and what every client reads as an ordinary session.
	Global bool `json:"global,omitempty"`
	// Space is the space the session is filed under. See SessionState.Space.
	// Omitted when the session is in none, which is also what an older daemon
	// sends.
	Space string `json:"space,omitempty"`
	// Rank is the session's place in the daemon's session order, which the
	// listing is already sorted by. See SessionState.Rank. Omitted for a
	// session nobody placed, and always by an older daemon: a listing with no
	// rank anywhere is one whose order a client may still seed.
	Rank int `json:"rank,omitempty"`
	// Worktree is set for a session whose directory is a git worktree: which
	// repository, which branch, and whether the directory still exists. It is
	// what the rail groups by. Omitted for every other session, which is also
	// what an older daemon sends.
	Worktree *WorktreeInfo `json:"worktree,omitempty"`
}

// SessionListPayload contains list of available sessions.
type SessionListPayload struct {
	Sessions []SessionInfo `json:"sessions"`
}

// KillPayload requests termination of a session.
type KillPayload struct {
	SessionName string `json:"session_name"` // Session to kill
}

// ResurrectPayload requests restoring a saved session on demand.
type ResurrectPayload struct {
	SessionName string `json:"session_name"` // Session to resurrect from saved state
}

// SessionEndedPayload tells an attached client that its session was terminated.
// It is sent on MsgSessionEnded, a message type that has existed since the first
// protocol version but had no payload defined, so both fields are optional and
// an older client that ignores the message is unaffected.
type SessionEndedPayload struct {
	SessionName string `json:"session_name,omitempty"` // Session that ended
	Reason      string `json:"reason,omitempty"`       // Short human explanation
	// Nested says the session did not end: the daemon took this client off
	// it, because its output turned out to reach a pane of the session it
	// shows. Reason is the refusal. See nested_attach.go.
	Nested bool `json:"nested,omitempty"`
	// Detached says the session did not end: the daemon took this client off
	// it because another client attached with -d, single_client is on, or
	// detach-client named it. Reason is what the client shows. See
	// detach_client.go.
	Detached bool `json:"detached,omitzero"`
}

// ResizePayload notifies of terminal resize.
type ResizePayload struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ErrorPayload contains an error message.
type ErrorPayload struct {
	Code    int    `json:"code"`    // Error code
	Message string `json:"message"` // Human-readable error
	// Session and Unnamed come with ErrCodeNestedAttach: the session the
	// caller runs in, and whether its attach named no session, so a client can
	// word the refusal for where it is shown.
	Session string `json:"session,omitempty"`
	Unnamed bool   `json:"unnamed,omitempty"`
}

// PTY-related payloads

// CreatePTYPayload requests creation of a new PTY.
type CreatePTYPayload struct {
	Title  string `json:"title,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	// WindowID is the client-side window UUID. It is exported to the spawned
	// shell as TUIOS_WINDOW_ID. Empty from older clients (unset, as before).
	WindowID string `json:"window_id,omitempty"`
}

// PTYCreatedPayload confirms PTY creation.
type PTYCreatedPayload struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ClosePTYPayload requests closing a PTY.
type ClosePTYPayload struct {
	PTYID string `json:"pty_id"`
}

// ResizePTYPayload requests resizing a specific PTY.
type ResizePTYPayload struct {
	PTYID  string `json:"pty_id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Reserve is the sending client's own chrome, read only when PTYID is
	// empty, which is the message that announces a client's viewport rather
	// than a pane's size. See LayoutReserve.
	Reserve LayoutReserve `json:"reserve,omitempty"`
}

// SubscribePTYPayload requests subscribing to PTY output. FromSeq, when
// positive, is the stream position the client's emulator has been restored to,
// so the daemon replays only what came after it. Zero means the client has no
// claim to make and the daemon uses whatever position it recorded for this
// connection, which is what an older client sends.
//
// FromSnapshot marks a subscribe that follows a freshly restored snapshot: the
// client holds an authoritative copy of the pane's state at FromSeq, so a
// rolled catch-up (whose ring has moved past FromSeq) must not clear that
// state before replaying the tail. The clear exists for a client resuming a
// screen it drew byte by byte, whose missing bytes would otherwise splice two
// halves of the stream; a snapshot is already the whole of it, and clearing
// it is what emptied rows a full-screen program had drawn (issue #123).
type SubscribePTYPayload struct {
	PTYID        string `json:"pty_id"`
	FromSeq      int64  `json:"from_seq,omitempty"`
	FromSnapshot bool   `json:"from_snapshot,omitempty"`
	// Frames says the client takes frames for this pane when it floods
	// (FeaturePTYFrames). A client that records the stream needs its bytes.
	Frames bool `json:"frames,omitempty"`
}

// PTYResizedPayload announces the size the daemon's emulator took, delivered in
// the pane's output stream at the byte it took it. Two emulators fed the same
// bytes only agree on where a line wrapped if they change width at the same
// byte, so a client applies this where it arrives rather than when it asked.
type PTYResizedPayload struct {
	PTYID  string `json:"pty_id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// AgentMailPayload is the MsgAgentMail body: the stored message, as the ring
// holds it. The client keeps its own mirror of the ring from these, so opening
// the mailbox costs no round trip and a message that arrived while the person
// was looking elsewhere is already there when they look.
//
// A push carries either a stored message or a read receipt, never both. The
// receipt lists the ids a read just marked read, so the count a client draws
// beside a pane's inbox follows the agent actually reading rather than the
// client's guess. A seen receipt lists the ids a peek just marked seen, in
// SeenIDs. A client that does not know the field sees an empty push and
// ignores it, and keeps counting the message unread, which it still is.
type AgentMailPayload struct {
	Message AgentMessage `json:"message"`
	ReadIDs []uint64     `json:"read_ids,omitempty"`
	ReadAt  int64        `json:"read_at,omitempty"`
	SeenIDs []uint64     `json:"seen_ids,omitempty"`
	SeenAt  int64        `json:"seen_at,omitempty"`
}

// UnsubscribePTYPayload requests unsubscribing from PTY output.
type UnsubscribePTYPayload struct {
	PTYID string `json:"pty_id"`
}

// GetTerminalStatePayload requests terminal state for a PTY.
type GetTerminalStatePayload struct {
	PTYID              string `json:"pty_id"`
	IncludeScrollback  bool   `json:"include_scrollback,omitempty"`
	MaxScrollbackLines int    `json:"max_scrollback_lines,omitempty"` // 0 = default (1000)
	// HaveScrollback is how many scrollback rows the caller's own emulator
	// already holds. The daemon sends only the rows beyond it, because that is
	// all the caller can use: a client whose emulator survived keeps its own
	// history and merges just the lines that scrolled off while it was away.
	// Zero means none, which is a fresh emulator and the whole window.
	//
	// A daemon that predates this field ignores it and sends the whole window,
	// which is what the caller already handles, so the two directions of
	// version skew are both safe.
	HaveScrollback int `json:"have_scrollback,omitempty"`
	// Packed asks for the cells in their packed form (TerminalState.Styles and
	// the Packed fields) instead of as [][]CellState. A daemon that predates
	// the field ignores it and sends cells, which every client reads.
	Packed bool `json:"packed,omitempty"`
	// Graphics asks for the pane's kitty graphics commands with the state,
	// for a client that draws kitty images. See kitty_replay.go. A daemon
	// that predates the field sends none, and the pane shows its text alone,
	// as it did before.
	Graphics bool `json:"graphics,omitempty"`
}

// TerminalStatePayload contains the terminal state response.
// Note: TerminalState struct is defined in session.go
type TerminalStatePayload struct {
	PTYID string         `json:"pty_id"`
	State *TerminalState `json:"state"`
	// Graphics is the pane's kitty graphics commands, when they were asked
	// for.
	Graphics []KittyReplay `json:"graphics,omitempty"`
	// Sixels is the pane's sixel images whose marker cells the snapshot
	// holds, when graphics were asked for. See RemapSixelMarkers.
	Sixels []SixelReplay `json:"sixels,omitempty"`
}

// ExecuteCommandPayload requests execution of a tape command.
// The command is routed to the TUI client attached to the session.
type ExecuteCommandPayload struct {
	SessionName string   `json:"session_name,omitempty"` // Target session (empty = most recently active)
	CommandType string   `json:"command_type"`           // Tape command type (e.g., "NewWindow", "SwitchWorkspace")
	Args        []string `json:"args,omitempty"`         // Command arguments
	TapeScript  string   `json:"tape_script,omitempty"`  // Raw tape script to execute (alternative to CommandType)
	RequestID   string   `json:"request_id,omitempty"`   // Optional ID for matching responses
	// Cwd is the directory a NewWindow starts its shell in. Empty keeps the
	// default. An older daemon ignores it and the window starts where it
	// would have before.
	Cwd string `json:"cwd,omitempty"`
	// Workspace is the workspace a NewWindow goes on. Zero is the session's
	// current one. A client in a scratch group sends the group's workspace,
	// which is never the session's current one. An older daemon ignores it.
	Workspace int `json:"workspace,omitempty"`
	// Cols and Rows are the size a NewWindow's pane will have once the
	// client places it. The daemon starts the process at this size, so a
	// shell is not resized while it starts. Zero leaves the session's size.
	// An older daemon ignores them.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
	// SSHFrom names the window a NewWindow follows into ssh. When that
	// window's pane runs an ssh or mosh client, the new window runs the same
	// client to the same destination instead of a shell. When it does not,
	// or the NewWindow names its own command, the field changes nothing. An
	// older daemon ignores it and opens a shell.
	SSHFrom string `json:"ssh_from,omitempty"`
	// CwdFrom names the window whose directory a NewWindow starts in, when
	// Cwd is empty. The daemon reads the directory from that pane's process,
	// because the client may not know it. A window that is gone, is on
	// another machine, or has no directory gives the session's start
	// directory. A client opening a window on the empty workspace it just
	// switched to sends the pane focused on the workspace it came from. An
	// older daemon ignores it and the window starts where it would have
	// before.
	CwdFrom string `json:"cwd_from,omitempty"`
	// FocusIfShown asks for a NewWindow that changes nothing about what the
	// person sees. The new window takes the focus only when its workspace is
	// the one the session shows when the daemon adds it. It never changes the
	// session's current workspace, and it does not count as a focus move, so
	// a push the client sends after a later switch still wins. A client
	// sends it for the pane it opens on an empty workspace, and only to a
	// daemon whose welcome set EmptyWorkspacePanes.
	FocusIfShown bool `json:"focus_if_shown,omitempty"`
	// TabKey is the herdr tab key of Workspace as the client last saw it
	// (see SessionState.WorkspaceTabKey). The pane a client opens on an empty
	// workspace is asked for right after the switch that shows it, and the
	// switch can leave a workspace below it empty, which renumbers it before
	// the request lands. The key still names it. An older daemon ignores it
	// and reads Workspace.
	TabKey int `json:"tab_key,omitempty"`
	// KeepOpen keeps a NewWindow that runs a command after the command
	// exits, with a line that shows the exit status, as new-window's
	// keep_open does. See keep_open.go. An older daemon ignores it and
	// closes the window when the command exits.
	KeepOpen bool `json:"keep_open,omitempty"`
}

// CommandResultPayload contains the result of a remote command execution.
type CommandResultPayload struct {
	RequestID string         `json:"request_id,omitempty"` // Matches the request
	Success   bool           `json:"success"`              // Whether the command succeeded
	Message   string         `json:"message,omitempty"`    // Result message or error
	Data      map[string]any `json:"data,omitempty"`       // Structured data (window_id, etc.)
}

// RemoteCommandPayload is sent from daemon to TUI client for execution.
// This is the routed version of ExecuteCommand/SendKeys/SetConfig.
type RemoteCommandPayload struct {
	RequestID    string   `json:"request_id,omitempty"`
	CommandType  string   `json:"command_type"`            // "tape_command", "send_keys", "set_config"
	TapeCommand  string   `json:"tape_command,omitempty"`  // For tape commands
	TapeArgs     []string `json:"tape_args,omitempty"`     // Arguments for tape command
	TapeScript   string   `json:"tape_script,omitempty"`   // Raw tape script
	Keys         string   `json:"keys,omitempty"`          // For send_keys
	Literal      bool     `json:"literal,omitempty"`       // For send_keys (send to PTY)
	Raw          bool     `json:"raw,omitempty"`           // For send_keys (no splitting)
	WindowTarget string   `json:"window_target,omitempty"` // For send_keys (target window by name or ID)
	ConfigPath   string   `json:"config_path,omitempty"`   // For set_config
	ConfigValue  string   `json:"config_value,omitempty"`  // For set_config
	// ConfigNoSave asks the client to apply the value without saving it, now
	// or on any later save. Sent only to a client whose hello set
	// HoldOptions. See verbSetOption.
	ConfigNoSave bool `json:"config_no_save,omitempty"`
}

// GetLogsPayload requests log entries from the daemon.
type GetLogsPayload struct {
	Count int  `json:"count,omitempty"` // Number of entries to return (0 = all)
	Clear bool `json:"clear,omitempty"` // Clear logs after retrieval
}

// LogsDataPayload contains log entries from the daemon.
type LogsDataPayload struct {
	Entries []LogEntry `json:"entries"`
}

// StateSyncPayload broadcasts state changes to all clients in a session.
type StateSyncPayload struct {
	State       *SessionState `json:"state"`                  // Full session state
	TriggerType string        `json:"trigger_type,omitempty"` // What triggered the sync: "window", "workspace", "tiling", etc.
	SourceID    string        `json:"source_id,omitempty"`    // Client ID that triggered the change
}

// ClientJoinedPayload notifies clients that another client joined.
type ClientJoinedPayload struct {
	ClientID    string `json:"client_id"`    // Joining client's ID
	ClientCount int    `json:"client_count"` // Total clients now attached
	Width       int    `json:"width"`        // New client's width
	Height      int    `json:"height"`       // New client's height
}

// ClientLeftPayload notifies clients that another client left.
type ClientLeftPayload struct {
	ClientID    string `json:"client_id"`    // Leaving client's ID
	ClientCount int    `json:"client_count"` // Total clients now attached
}

// SessionResizePayload notifies clients of effective session size change.
// The effective size is the minimum dimensions of all attached clients.
type SessionResizePayload struct {
	Width       int `json:"width"`        // New effective width (min of all clients)
	Height      int `json:"height"`       // New effective height (min of all clients)
	ClientCount int `json:"client_count"` // Number of clients
	// Reserve is the session's agreed chrome reserve, the largest any attached
	// client asks for. It travels with the size because it is the other half of
	// the same answer: the panes' box is the size less this.
	Reserve LayoutReserve `json:"reserve,omitempty"`
	// Generation counts the times this session's layout has been settled, and
	// is what lets a client tell a stale announcement from a fresh one.
	//
	// It has to. Each of these is written to each client on a goroutine of its
	// own, so two settlements close together race for the connection and the
	// order they arrive in is the scheduler's choice. Measured: two clients
	// announcing their chrome at the same moment ended up holding different
	// reserves for good, because one of them took the older of two messages
	// last. A client ignores any generation it has already passed.
	//
	// Zero means a daemon that predates the field, and is never treated as
	// stale.
	Generation uint64 `json:"generation,omitempty"`
	// Policy is the window_size policy the size was settled under:
	// smallest, largest or latest. Empty from a daemon that predates it.
	Policy string `json:"policy,omitempty"`
	// SizedBy names the machine of the client whose size the session took.
	// See AttachedPayload.SizedBy.
	SizedBy string `json:"sized_by,omitempty"`
	// SizedByClient is the connection ID of that client. See
	// AttachedPayload.SizedByClient.
	SizedByClient string `json:"sized_by_client,omitempty"`
	// SizedByKind is that client's ClientKind.
	SizedByKind string `json:"sized_by_kind,omitempty"`
}

// Error codes
const (
	ErrCodeUnknown         = 1
	ErrCodeSessionNotFound = 2
	ErrCodeSessionExists   = 3
	ErrCodeInvalidMessage  = 4
	ErrCodeInternal        = 5
	ErrCodeNotAttached     = 6
	ErrCodePTYNotFound     = 7
	ErrCodeNoTUIAttached   = 8 // No TUI client attached to handle the command
	ErrCodeCommandFailed   = 9 // Command execution failed
	// ErrCodeForbidden refuses a message a machine linked to this one may not
	// send under its link policy. Nothing was done. See link_policy.go.
	ErrCodeForbidden = 10
	// ErrCodeBusy refuses a message the daemon has no room for now: other
	// large messages hold its read budget, the pane has not read the last
	// large input, or the daemon has too many connections. Nothing was done,
	// and the sender may try again. See frame_budget.go.
	ErrCodeBusy = 11
)

// WriteMessage writes one framed message.
// Wire format: [4 bytes BE length][1 byte type][1 byte codec][payload]
//
// The header and the payload go out through net.Buffers. On a *net.UnixConn,
// which is what every production caller passes, that is one writev with no
// copy of the payload; on any other writer it is one write for the header and
// one for the payload. Writing the length, the type and codec bytes and the
// payload separately would be three syscalls under the caller's send lock,
// for the same bytes on the wire.
//
// Measured on a unix socket against three writes, a 64-byte frame takes about
// 1.3us instead of 2.2us and a 4 KiB frame 1.65us instead of 2.2us. At 64 KiB
// and above the copy into the socket dominates and the two are within noise of each other.
func WriteMessage(w io.Writer, msg *Message) error {
	var hdr [6 + reqIDLen]byte
	head := hdr[:6]
	// Length counts the type and codec bytes plus the payload, and the
	// request id when there is one.
	binary.BigEndian.PutUint32(hdr[:4], uint32(2+len(msg.Payload)))
	hdr[4], hdr[5] = byte(msg.Type), wireCodecGob
	if msg.ReqID != 0 {
		binary.BigEndian.PutUint32(hdr[:4], uint32(2+reqIDLen+len(msg.Payload)))
		hdr[5] = wireCodecGobTagged
		binary.BigEndian.PutUint64(hdr[6:], msg.ReqID)
		head = hdr[:]
	}

	if len(msg.Payload) == 0 {
		if _, err := w.Write(head); err != nil {
			return errfmt.Errorf("failed to write message header: %w", err)
		}
	} else {
		bufs := net.Buffers{head, msg.Payload}
		if _, err := bufs.WriteTo(w); err != nil {
			return errfmt.Errorf("failed to write message: %w", err)
		}
	}

	// Debug logging
	LogMessage("SEND", msg)

	return nil
}

// ReadMessage reads one framed message. The codec byte is read and ignored.
// Wire format: [4 bytes BE length][1 byte type][1 byte codec][payload]
func ReadMessage(r io.Reader) (*Message, error) {
	var totalLen uint32
	if err := binary.Read(r, binary.BigEndian, &totalLen); err != nil {
		if err == io.EOF {
			return nil, err
		}
		return nil, errfmt.Errorf("failed to read message length: %w", err)
	}
	return readMessageBody(r, totalLen, nil)
}

// ReadMessageBuffered reads a framed message from r, a *bufio.Reader over
// conn, applying boundaryTimeout only to the 4-byte length prefix and
// bodyTimeout to the header and payload. Splitting the deadline keeps a large
// payload that arrives across several reads from being cut mid-frame, which
// would desync the stream. A timeout of 0 clears the read deadline for that
// part: at the boundary, the read then waits for the next frame with no
// wakeup at all.
//
// The client's read loop goes through here. The daemon reads with
// Daemon.readClientFrame, which checks a frame's type and charges its memory
// before it reads the body. Neither may read conn directly once the reader
// holds bytes.
func ReadMessageBuffered(conn net.Conn, r io.Reader, boundaryTimeout, bodyTimeout time.Duration) (*Message, error) {
	totalLen, err := readFrameLength(conn, r, boundaryTimeout, bodyTimeout)
	if err != nil {
		return nil, err
	}
	return readMessageBody(r, totalLen, nil)
}

// readFrameLength reads the length prefix of the next frame with
// boundaryTimeout, then arms bodyTimeout for the rest of the frame.
func readFrameLength(conn net.Conn, r io.Reader, boundaryTimeout, bodyTimeout time.Duration) (uint32, error) {
	setBoundaryDeadline(conn, boundaryTimeout)

	var totalLen uint32
	if err := binary.Read(r, binary.BigEndian, &totalLen); err != nil {
		if err == io.EOF {
			return 0, err
		}
		return 0, errfmt.Errorf("failed to read message length: %w", err)
	}

	if bodyTimeout > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(bodyTimeout))
	} else {
		_ = conn.SetReadDeadline(time.Time{})
	}
	return totalLen, nil
}

// setBoundaryDeadline arms the deadline for the wait between frames, or
// clears it when there is none.
//
// The read loops do not poll their done channels with a short deadline. A
// 100 ms poll costs an idle connection a timer, a wakeup and an empty read ten
// times a second on each side, and it is not needed: the only things that
// close those channels close the connection with them, and a closed
// connection wakes the read on its own.
func setBoundaryDeadline(conn net.Conn, timeout time.Duration) {
	if timeout > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(timeout))
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
}

// frameHeader is what precedes a frame's payload: its type, the request id
// it carries (0 when it carries none) and the length of the payload.
type frameHeader struct {
	Type       MessageType
	ReqID      uint64
	PayloadLen uint32
	TotalLen   uint32
}

// readFrameHeader reads the type, codec and request id that follow the
// length prefix, and checks the length against them.
func readFrameHeader(r io.Reader, totalLen uint32) (frameHeader, error) {
	// Sanity check length (max 16MB). A frame past this is not skipped: a
	// length that large is more likely a stream out of step than a frame.
	if totalLen > maxFrameBytes {
		return frameHeader{}, errfmt.Errorf("message too large: %d bytes (raw: 0x%08x)", totalLen, totalLen)
	}

	if totalLen < 2 {
		return frameHeader{}, errfmt.Errorf("message too small: %d bytes", totalLen)
	}

	// Read type and codec. The codec byte is gob, with or without a request
	// id in front of the payload.
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return frameHeader{}, errfmt.Errorf("failed to read message header (after len=%d): %w", totalLen, err)
	}

	h := frameHeader{Type: MessageType(header[0]), PayloadLen: totalLen - 2, TotalLen: totalLen}
	tagged := header[1] == wireCodecGobTagged
	if tagged && h.PayloadLen < reqIDLen {
		// Too short to hold the id it says it carries, which no sender writes:
		// the same fault as a frame too small for its header.
		return frameHeader{}, errfmt.Errorf("tagged message too small: %d bytes", totalLen)
	}

	if tagged {
		var id [reqIDLen]byte
		if _, err := io.ReadFull(r, id[:]); err != nil {
			return frameHeader{}, errfmt.Errorf("failed to read request id (len=%d, type=%d): %w", h.PayloadLen, h.Type, err)
		}
		h.ReqID = binary.BigEndian.Uint64(id[:])
		if h.ReqID == 0 {
			// Zero is the id of a message that answers nothing, and that
			// message goes out untagged. A tagged zero would read as the
			// same Message as an untagged frame, so the frame a relay writes
			// back would not be the one it read. No sender writes one.
			return frameHeader{}, errfmt.Errorf("tagged message with request id 0 (type=%d)", h.Type)
		}
		h.PayloadLen -= reqIDLen
	}
	return h, nil
}

// skipPayload reads the payload of a refused frame and drops it, so the
// stream stays in step.
func skipPayload(r io.Reader, h frameHeader) error {
	if _, err := io.CopyN(io.Discard, r, int64(h.PayloadLen)); err != nil {
		return errfmt.Errorf("failed to skip a refused message payload (len=%d, type=%d): %w", h.PayloadLen, h.Type, err)
	}
	return nil
}

// readMessageBody reads the header and payload after the length prefix has
// already been consumed from r. limit, when not nil, is the largest frame
// accepted for each message type. A frame over its type's limit is skipped
// unread and reported as a *FrameTooLargeError, after which the stream is
// still in step. A nil limit allows every type the 16 MB any frame may have.
func readMessageBody(r io.Reader, totalLen uint32, limit func(MessageType) uint32) (*Message, error) {
	h, err := readFrameHeader(r, totalLen)
	if err != nil {
		return nil, err
	}

	// A frame over its own type's limit is skipped before any of it is
	// decoded, which is the point of the limit: see wire_bounds.go. The
	// request id was read first so the refusal can answer the request.
	if limit != nil {
		if typeMax := limit(h.Type); totalLen > typeMax {
			if err := skipPayload(r, h); err != nil {
				return nil, err
			}
			return nil, &FrameTooLargeError{Type: h.Type, Size: totalLen, Limit: typeMax, ReqID: h.ReqID}
		}
	}
	return readFramePayloadOf(r, h)
}

// readFramePayloadOf reads the payload h announces and builds the message.
func readFramePayloadOf(r io.Reader, h frameHeader) (*Message, error) {
	payload, err := readFramePayload(r, int(h.PayloadLen))
	if err != nil {
		return nil, errfmt.Errorf("failed to read message payload (len=%d, type=%d): %w", h.PayloadLen, h.Type, err)
	}

	msg := &Message{
		Type:    h.Type,
		Payload: payload,
		ReqID:   h.ReqID,
	}

	// Debug logging
	LogMessage("RECV", msg)

	return msg, nil
}

// readFramePayload reads n payload bytes into memory that grows as they
// arrive: it starts at firstFrameChunk, or twice what a buffered reader
// already holds, and doubles, by frameGrowStep at most, up to n. A sender that
// announces more than it sends costs at most twice what it sent, not what it
// announced.
func readFramePayload(r io.Reader, n int) ([]byte, error) {
	if n == 0 {
		return nil, nil
	}
	first := firstFrameChunk
	// Bytes a buffered reader already holds have arrived. Starting at twice
	// them costs no more than the doublings would after them, and takes most
	// frames in one buffer.
	if b, ok := r.(interface{ Buffered() int }); ok {
		first = max(first, 2*b.Buffered())
	}
	payload := make([]byte, 0, min(n, first))
	for len(payload) < n {
		if len(payload) == cap(payload) {
			want := min(n, cap(payload)+min(cap(payload), frameGrowStep))
			next := make([]byte, len(payload), want)
			copy(next, payload)
			payload = next
		}
		k, err := io.ReadFull(r, payload[len(payload):cap(payload)])
		payload = payload[:len(payload)+k]
		if err != nil {
			return nil, err
		}
	}
	return payload, nil
}

// NewMessage creates a message with a gob-encoded payload. A nil payload
// gives an empty one.
func NewMessage(msgType MessageType, payload any) (*Message, error) {
	var data []byte
	var err error

	if payload != nil {
		data, err = encodePayload(withoutCardBodies(payload))
		if err != nil {
			return nil, errfmt.Errorf("failed to encode payload: %w", err)
		}
	}

	return &Message{
		Type:    msgType,
		Payload: data,
	}, nil
}

// ParsePayload decodes the message's gob payload into v. An empty payload
// leaves v untouched.
func (m *Message) ParsePayload(v any) error {
	return decodePayload(m.Payload, v)
}

// Binary message helpers for high-frequency PTY I/O
// These bypass the codec system for maximum performance.
// Format: [4 bytes length][1 byte type][1 byte codec=0][36 bytes PTY ID][raw data]

// ptyFrameHeaderLen is the fixed part of a binary PTY frame: the length
// prefix, the type and codec bytes, and the padded PTY id.
const ptyFrameHeaderLen = 4 + 2 + 36

// ptyFrameBufs hands out frame buffers so a keystroke does not allocate one.
var ptyFrameBufs = sync.Pool{New: func() any {
	b := make([]byte, 0, ptyFrameHeaderLen+4096)
	return &b
}}

// writePTYFrame writes one binary PTY frame in a single Write.
//
// Both callers write straight to an unbuffered unix socket, so separate
// writes for the length, the type and codec bytes, the 36-byte id and the data
// would be four syscalls. On the input path the user waits through them with
// the client's whole-client mutex held. One assembled frame and one write
// measured 1140ns for a keystroke, against 3346ns for four writes.
//
// The bytes are unchanged. The id field is still a fixed 36 bytes, zero padded
// when the id is shorter and truncated when it is longer, which is what copy
// into a 36-byte slice did before.
func writePTYFrame(w io.Writer, msg MessageType, ptyID string, data []byte) error {
	bufp := ptyFrameBufs.Get().(*[]byte)
	buf := (*bufp)[:0]
	if cap(buf) < ptyFrameHeaderLen+len(data) {
		buf = make([]byte, 0, ptyFrameHeaderLen+len(data))
	}
	buf = buf[:ptyFrameHeaderLen]
	binary.BigEndian.PutUint32(buf, uint32(2+36+len(data)))
	buf[4], buf[5] = byte(msg), wireCodecGob
	clear(buf[6:ptyFrameHeaderLen])
	copy(buf[6:ptyFrameHeaderLen], ptyID)
	buf = append(buf, data...)

	_, err := w.Write(buf)

	// A batch far larger than the pool's buffers should not be kept alive by
	// it; anything up to the usual size goes back.
	if cap(buf) <= ptyFrameHeaderLen+256*1024 {
		*bufp = buf
		ptyFrameBufs.Put(bufp)
	}
	return err
}

// WritePTYOutput writes PTY output in optimized binary format.
func WritePTYOutput(w io.Writer, ptyID string, data []byte) error {
	return writePTYFrame(w, MsgPTYOutput, ptyID, data)
}

// WritePTYInput writes PTY input in optimized binary format.
func WritePTYInput(w io.Writer, ptyID string, data []byte) error {
	return writePTYFrame(w, MsgInput, ptyID, data)
}

// ParseBinaryPTYMessage parses a binary PTY message (Input or Output).
// Returns ptyID and data.
func ParseBinaryPTYMessage(payload []byte) (ptyID string, data []byte, err error) {
	if len(payload) < 36 {
		return "", nil, errfmt.Errorf("payload too short for PTY message: %d bytes", len(payload))
	}
	// Trim the NUL padding from the ID. The loop this replaces stopped at the
	// first byte that was not NUL, so an ID of nothing but padding came back
	// as 36 NUL bytes rather than empty (FuzzReadMessageFraming).
	ptyID = strings.TrimRight(string(payload[:36]), "\x00")
	data = payload[36:]
	return ptyID, data, nil
}

// ReadDirPayload asks for one directory's names.
type ReadDirPayload struct {
	// WindowID is the pane the listing is about, or empty for a directory the
	// user named by hand. It is what lets the daemon answer whether the pane
	// announced a directory its shell is not in; without a pane there is no
	// such question.
	WindowID string `json:"window_id,omitempty"`
	Dir      string `json:"dir"`
	// Max bounds the listing. Zero means the daemon's own bound.
	Max int `json:"max,omitempty"`
	// Pinned marks a directory the user walked into by hand, so the pane's
	// own directory is no longer what is being listed.
	//
	// The window still travels with it, because the window says which machine
	// the files are on and that is true wherever the user has browsed to. What
	// it must not do is answer the spoof question: comparing a folder somebody
	// chose against the folder the pane's shell is in reports every step away
	// from the pane as the pane lying about where it is, which is what "read
	// only: wrong folder" on a hand-picked directory was.
	//
	// False is a pane-steered listing, which is what an older client sends and
	// what the check has always applied to.
	Pinned bool `json:"pinned,omitempty"`
}

// DirEntry is one name in a listing. Only the two facts a directory read
// already returns: anything more would cost a stat per name, and the icon and
// the ordering are the client's business.
type DirEntry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"is_dir"`
}

// DirListingPayload is the answer.
type DirListingPayload struct {
	Dir     string     `json:"dir"`
	Entries []DirEntry `json:"entries,omitempty"`
	// Capped reports that the directory holds more names than were sent.
	Capped bool `json:"capped,omitempty"`
	// Spoofed reports that the pane announced this directory and its shell is
	// somewhere else. The daemon answers it because the daemon is the only side
	// holding both facts: the announcement arrived in its window state and the
	// shell is its own process. A client cannot compute it for a pane on
	// another machine without reading a pid that means nothing where it is.
	Spoofed bool `json:"spoofed,omitempty"`
	// Err is the reason there is no listing, already in words a person can act
	// on, or empty on success.
	Err string `json:"err,omitempty"`
}
