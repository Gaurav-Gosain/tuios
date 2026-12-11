package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/x11fwd"
	"golang.org/x/term"
)

type hostReport struct {
	Host          string   `json:"host"`
	Addr          string   `json:"addr"`
	Transport     string   `json:"transport"`
	Status        string   `json:"status"`
	Muted         bool     `json:"muted"`
	Reason        string   `json:"reason"`
	Detail        string   `json:"detail"`
	Fix           string   `json:"fix"`
	DaemonVersion string   `json:"daemon_version"`
	Protocol      int      `json:"protocol"`
	MinProtocol   int      `json:"min_protocol"`
	Sessions      int      `json:"sessions"`
	LastOK        int64    `json:"last_ok"`
	LastTry       int64    `json:"last_try"`
	Drops         int      `json:"drops"`
	DropReason    string   `json:"drop_reason"`
	X11           string   `json:"x11"`
	Stalls        int      `json:"stalls"`
	Events        string   `json:"events"`
	EventsNote    string   `json:"events_note"`
	Queued        int      `json:"queued"`
	Cores         int      `json:"cores"`
	Load1         float64  `json:"load1"`
	LoadOK        *bool    `json:"load_ok"`
	RTTMillis     int64    `json:"rtt_ms"`
	GroupsMissing []string `json:"groups_missing"`
}

func runListHosts(jsonOutput bool) error {
	raw, err := localVerb("list-hosts", nil, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(raw, jsonOutput)
	}
	return printHostList(os.Stdout, raw)
}

func printHostList(w io.Writer, raw json.RawMessage) error {
	var res struct {
		Hosts          []hostReport `json:"hosts"`
		Total          int          `json:"total"`
		ConfigProblems []string     `json:"config_problems"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}

	if len(res.Hosts) == 0 {
		fmt.Fprintln(w, "No hosts are configured.")
		fmt.Fprintln(w, "Add a machine with 'tuios hosts add NAME ADDRESS'.")
		fmt.Fprintln(w, "The daemon opens the link at once. No restart is needed.")
		printConfigProblems(w, res.ConfigProblems)
		return nil
	}

	rows := make([][]string, 0, len(res.Hosts))
	for _, h := range res.Hosts {
		version := h.DaemonVersion
		if version == "" {
			version = "-"
		}
		protocol := "-"
		if h.Protocol > 0 {
			protocol = strconv.Itoa(h.Protocol)
		}
		sessions := "-"
		if h.Status == string(federation.StatusUp) {
			sessions = strconv.Itoa(h.Sessions)
		}
		load := "-"
		if h.Cores > 0 {
			load = strconv.FormatFloat(h.Load1, 'f', 2, 64) + " on " + strconv.Itoa(h.Cores) + " cores"
			if h.LoadOK != nil && !*h.LoadOK {
				load = "not known, " + strconv.Itoa(h.Cores) + " cores"
			}
			if h.RTTMillis > 0 {
				load += ", " + strconv.FormatInt(h.RTTMillis, 10) + " ms"
			}
		}
		addr := h.Addr
		if h.Transport == federation.TransportTRP {
			addr += " (trp)"
		}
		rows = append(rows, []string{
			h.Host,
			addr,
			hostStatusWord(h.Status),
			version,
			protocol,
			sessions,
			load,
			formatTimeAgo(h.LastOK),
		})
	}

	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("8"))).
		Headers("HOST", "ADDRESS", "STATUS", "VERSION", "PROTO", "SESSIONS", "LOAD", "LAST OK").
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			base := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return base.Bold(true).Foreground(lipgloss.Color("12"))
			}
			switch col {
			case 0:
				return base.Foreground(lipgloss.Color("3")).Bold(true)
			case 2:
				return base.Foreground(hostStatusColor(res.Hosts[row].Status))
			case 1, 3, 4:
				return base.Foreground(lipgloss.Color("8"))
			default:
				return base
			}
		})
	lipgloss.Fprintln(w, t.Render())
	fmt.Fprintf(w, "\n%s. Attach a session on a host with 'tuios attach --host NAME SESSION'.\n", plural.Count(res.Total, "host"))

	for _, h := range res.Hosts {
		if h.Status == string(federation.StatusUp) || h.Reason == "" {
			continue
		}
		fmt.Fprintf(w, "%s: %s\n", h.Host, h.Reason)
		if h.Detail != "" {
			fmt.Fprintf(w, "  the link reported: %s\n", h.Detail)
		}
		if h.Fix != "" {
			fmt.Fprintf(w, "  %s\n", h.Fix)
		}
		if h.Status == string(federation.StatusNoBinary) {
			fmt.Fprintf(w, "  Run 'tuios hosts test %s' to see where the link looked.\n", h.Host)
		}
		if h.Status == string(federation.StatusApproval) {
			fmt.Fprintf(w, "  Run 'tuios hosts signin %s' to open the sign-in page.\n", h.Host)
		}
	}

	for _, h := range res.Hosts {
		if h.Drops == 0 && h.Stalls == 0 {
			continue
		}
		if h.Drops > 0 {
			fmt.Fprintf(w, "%s: the link dropped %s. %s\n", h.Host, timesWord(h.Drops), h.DropReason)
		}
		if h.Stalls > 0 {
			fmt.Fprintf(w, "%s: a stream stopped being read %s. The link stayed up.\n", h.Host, timesWord(h.Stalls))
		}
	}

	for _, h := range res.Hosts {
		if len(h.GroupsMissing) > 0 {
			fmt.Fprint(w, groupsMissingNote(h.Host, h.GroupsMissing))
		}
	}

	for _, h := range res.Hosts {
		if h.X11 != "" {
			fmt.Fprintf(w, "%s: X11 forwarding: %s\n", h.Host, h.X11)
		}
	}

	for _, h := range res.Hosts {
		if h.Events != "polling" {
			continue
		}
		note := h.EventsNote
		if note == "" {
			note = "Its agents are polled rather than streamed."
		}
		fmt.Fprintf(w, "%s: %s\n", h.Host, note)
	}
	for _, h := range res.Hosts {
		if h.Muted {
			fmt.Fprintf(w, "%s: muted in the Inbox. Only its questions and approvals come through. Run 'tuios hosts unmute %s' to see all of it.\n", h.Host, h.Host)
		}
		if h.Queued > 0 {
			fmt.Fprintf(w, "%s: %s here for the link. The Inbox shows %s. Dismiss the item there to discard %s.\n", h.Host, plural.Count(h.Queued, "message")+" "+plural.Word(h.Queued, "waits", "wait"), plural.Word(h.Queued, "it", "them"), plural.Word(h.Queued, "it", "them"))
		}
	}
	printConfigProblems(w, res.ConfigProblems)
	return nil
}

func groupsMissingNote(host string, groups []string) string {
	return fmt.Sprintf("%[1]s: you joined %[2]s after the daemon on %[1]s started. New panes on %[1]s do not get %[3]s.\n"+
		"  To fix this, log in to %[1]s again and run: tuios restart-server. This stops the programs in its panes.\n",
		host, groupList(groups), plural.Word(len(groups), "this group", "these groups"))
}

func groupList(groups []string) string {
	if len(groups) == 1 {
		return "the group " + groups[0]
	}
	return "the groups " + strings.Join(groups, ", ")
}

func printConfigProblems(w io.Writer, problems []string) {
	for _, p := range problems {
		fmt.Fprintf(w, "config: %s\n", p)
	}
}

func hostStatusColor(status string) color.Color {
	switch federation.Status(status) {
	case federation.StatusUp:
		return lipgloss.Color("2")
	case federation.StatusUnreachable:
		return lipgloss.Color("1")
	case federation.StatusIncompatible, federation.StatusNoBinary, federation.StatusReconnecting, federation.StatusApproval:
		return lipgloss.Color("3")
	default:
		return lipgloss.Color("8")
	}
}

type hostSessionsEntry struct {
	Host      string `json:"host"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Error     string `json:"error"`
	Stale     bool   `json:"stale"`
	FetchedAt int64  `json:"fetched_at"`
	Sessions  []struct {
		Name         string `json:"name"`
		DisplayName  string `json:"display_name"`
		WindowCount  int    `json:"window_count"`
		ScratchCount int    `json:"scratch_count"`
		RailCount    int    `json:"rail_count"`
		Attached     bool   `json:"attached"`
		Restored     bool   `json:"restored"`
		Space        string `json:"space"`
		LastActive   int64  `json:"last_active"`
		Created      int64  `json:"created"`
	} `json:"sessions"`
}

func runListSessionsAllHosts(host string, jsonOutput bool) error {

	params := map[string]any{}
	if host != "" {
		params["host"] = host
	}
	raw, err := localVerb("list-host-sessions", params, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(markHostRows(raw), jsonOutput)
	}

	var res struct {
		Hosts []hostSessionsEntry `json:"hosts"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}

	total, reachable := 0, 0
	for _, h := range res.Hosts {
		if h.Error != "" {
			fmt.Printf("%s: %s\n", h.Host, hostTrouble(h.Status, h.Reason))
			if !h.Stale || len(h.Sessions) == 0 {
				fmt.Println()
				continue
			}
			fmt.Printf("  As of %s, when it last answered:\n", formatTimeAgo(h.FetchedAt))
		} else {
			reachable++
			fmt.Printf("%s\n", h.Host)
		}
		if len(h.Sessions) == 0 {
			fmt.Println("  No sessions.")
			fmt.Println()
			continue
		}
		rowsBySpace := map[string][][]string{}
		for _, s := range h.Sessions {
			if !h.Stale {
				total++
			}
			status := "detached"
			if s.Attached {
				status = "attached"
			}
			if s.Restored {
				status = session.RestoredTag
			}
			name := s.Name
			if s.DisplayName != "" {
				name = s.DisplayName
			}
			rowsBySpace[s.Space] = append(rowsBySpace[s.Space], []string{
				name,
				lsWindowsText(max(0, s.WindowCount-s.RailCount), s.ScratchCount),
				status,
				formatTimeAgo(s.Created),
				formatTimeAgo(s.LastActive),
			})
		}
		fmt.Println(renderSpaceGroups(rowsBySpace))
		fmt.Println()
	}
	fmt.Printf("%s on %s.\n", plural.Count(total, "session"), plural.Count(reachable, "host"))
	return nil
}

type hostAgentsEntry struct {
	Host      string `json:"host"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Error     string `json:"error"`
	Session   string `json:"session"`
	Stale     bool   `json:"stale"`
	FetchedAt int64  `json:"fetched_at"`
	Agents    []struct {
		Session   string `json:"session"`
		WindowID  string `json:"window_id"`
		Name      string `json:"name"`
		State     string `json:"state"`
		Message   string `json:"message"`
		HarnessID string `json:"harness_id"`
		Unread    int    `json:"unread"`
	} `json:"agents"`
}

func runListAgentsAllHosts(host string, all bool, selector string, jsonOutput bool) error {

	params := map[string]any{"all": all}
	if host != "" {
		params["host"] = host
	}
	if selector != "" {
		params["select"] = selector
	}
	raw, err := localVerb("list-host-agents", params, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(markHostRows(raw), jsonOutput)
	}

	var res struct {
		Hosts []hostAgentsEntry `json:"hosts"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}

	total := 0
	for _, h := range res.Hosts {
		if h.Error != "" {
			fmt.Printf("%s: %s\n", h.Host, hostTrouble(h.Status, h.Reason))
			if !h.Stale || len(h.Agents) == 0 {
				fmt.Println()
				continue
			}
			fmt.Printf("  As of %s, when it last answered:\n", formatTimeAgo(h.FetchedAt))
		} else {
			fmt.Println(h.Host)
		}
		if len(h.Agents) == 0 {
			fmt.Println("  No agent panes.")
			fmt.Println()
			continue
		}
		rows := make([][]string, 0, len(h.Agents))
		for _, a := range h.Agents {
			if !h.Stale {
				total++
			}
			unread := ""
			if a.Unread > 0 {
				unread = strconv.Itoa(a.Unread)
			}
			rows = append(rows, []string{
				plainLine(cmp.Or(a.Session, h.Session)),
				shortWindowID(a.WindowID),
				plainLine(a.Name),
				plainLine(a.State),
				orNone(plainLine(a.HarnessID)),
				unread,
				plainLine(a.Message),
			})
		}
		t := table.New().
			Border(lipgloss.RoundedBorder()).
			BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("8"))).
			Headers("SESSION", "ID", "NAME", "STATE", "HARNESS", "MAIL", "NOTE").
			Rows(rows...).
			StyleFunc(func(row, _ int) lipgloss.Style {
				base := lipgloss.NewStyle().Padding(0, 1)
				if row == table.HeaderRow {
					return base.Bold(true).Foreground(lipgloss.Color("12"))
				}
				return base
			})
		lipgloss.Println(t.Render())
		fmt.Println()
	}
	fmt.Printf("%s. A pane on another host is read only in this release.\n", plural.Count(total, "agent pane"))
	return nil
}

func hostTrouble(status, reason string) string {
	if reason == "" {
		return status
	}
	return status + ". " + reason
}

var stdioProxyAs, stdioProxyPair string

func runStdioProxy(pinnedPeer, pairID string) error {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		return errfmt.Errorf("stdio-proxy is not meant to be run by hand. " +
			"The tuios daemon runs it over ssh to read another machine's listings")
	}
	if pinnedPeer != "" {
		if err := session.ValidLinkPeerName(pinnedPeer); err != nil {
			return err
		}
	}
	socketPath, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	var x11 atomic.Pointer[x11fwd.Display]
	return federation.ServeProxy(os.Stdin, os.Stdout, federation.ProxyConfig{
		Dial: func(open federation.StreamOpen) (net.Conn, error) {
			if d := x11.Load(); d != nil {
				display, auth := d.Env()
				return session.DialForLinkX11(socketPath, open, pinnedPeer, pairID, display, auth)
			}
			return session.DialForLink(socketPath, open, pinnedPeer, pairID)
		},
		X11: func(offer *federation.Stream, from federation.StreamOpen, openBack func() (io.ReadWriteCloser, error)) {
			x11fwd.ServeOffer(offer, x11fwd.FarConfig{
				AuthPath: session.LinkX11AuthPath(socketPath, cmp.Or(pinnedPeer, from.From)),
				Allowed:  func() error { return session.LinkX11Allowed(socketPath, from, pinnedPeer, pairID) },
				Open:     openBack,
				Publish:  func(d *x11fwd.Display) { x11.Store(d) },
				Reserve: func() (int, []net.Listener, func(), error) {
					return session.LinkX11Reserve(socketPath, from, pinnedPeer, pairID)
				},
			})
		},
	})
}

func timesWord(n int) string {
	if n == 1 {
		return "once"
	}
	return strconv.Itoa(n) + " times"
}
