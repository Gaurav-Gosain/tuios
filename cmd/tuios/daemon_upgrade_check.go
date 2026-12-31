package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type upgradeCheck struct {
	legacyState bool
	oldHistory  bool
	Warnings    []string `json:"warnings,omitempty"`
	Checked     bool     `json:"checked"`
	Live        bool     `json:"live"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Binary      string   `json:"binary"`
	Reason      string   `json:"reason,omitempty"`
	Blocked     []string `json:"blocked"`
	CloseExited []string `json:"close_exited"`
	Panes       int      `json:"panes"`
}

func runDaemonUpgradeCheck(out io.Writer, binary string, asJSON bool) error {
	c, err := checkDaemonUpgrade(binary)
	if c.Live && c.oldHistory {
		c.Warnings = append(c.Warnings, "The running daemon sends only the last 1,000 scrollback rows per pane. Save older output before you upgrade.")
	}
	if c.Live {
		c.Warnings = append(c.Warnings, "Use the current session names after the upgrade. The daemon forgets previous names.")
	}
	if c.Live && c.legacyState {
		c.Warnings = append(c.Warnings,
			"The daemon resets session creation and activity times.",
			"In detached sessions, panes with close_on_exit can stay open after their programs exit.")
	}
	if asJSON {
		if err != nil && c.Reason == "" {
			c.Reason = err.Error()
		}
		data, _ := jsonx.Marshal(c)
		fmt.Fprintln(out, string(data))
		return err
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The daemon runs %s. %s reports %s.\n", c.From, c.Binary, c.To)
	switch {
	case c.Live && c.Checked:
		fmt.Fprintf(out, "A live upgrade can start now. %d %s keep running.\n", c.Panes, plural.Word(c.Panes, "pane", "panes"))
	case c.Live:
		fmt.Fprintln(out, "The daemon cannot list its panes before an upgrade. If one cannot be handed over, the upgrade stops and changes nothing.")
	default:
		fmt.Fprintf(out, "A live upgrade cannot start now: %s.\n", strings.TrimSuffix(c.Reason, "."))
	}
	for _, warning := range c.Warnings {
		fmt.Fprintln(out, warning)
	}
	for _, b := range c.Blocked {
		fmt.Fprintf(out, "  %s\n", b)
	}
	if n := len(c.CloseExited); n > 0 {
		fmt.Fprintf(out, "The upgrade closes %d exited %s on other machines:\n", n, plural.Word(n, "pane", "panes"))
		for _, e := range c.CloseExited {
			fmt.Fprintf(out, "  %s\n", e)
		}
	}
	return nil
}

func checkDaemonUpgrade(binary string) (upgradeCheck, error) {
	c := upgradeCheck{Blocked: []string{}, CloseExited: []string{}}
	if binary == "" {
		exe, err := os.Executable()
		if err != nil {
			return c, errfmt.Errorf("find this tuios: %w", err)
		}
		binary = exe
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		return c, err
	}
	c.Binary = binary
	if err := session.CheckUpgradeBinary(binary); err != nil {
		c.Reason = err.Error()
		return c, nil
	}
	client, err := dialVerb()
	if err != nil {
		return c, err
	}
	defer func() { _ = client.Close() }()
	raw, err := client.Call("hello", map[string]any{"client": "tuios", "version": version, "protocol": session.VerbProtocolVersion})
	if err != nil {
		return c, err
	}
	var hello struct {
		Version string `json:"daemon_version"`
		Handoff int    `json:"handoff"`
	}
	_ = jsonx.Unmarshal(raw, &hello)
	c.From = hello.Version
	writes := hello.Handoff
	if writes == 0 {
		if writes, err = unreportedHandoff(client); err != nil {
			return c, err
		}
	}
	acc, err := handoffAcceptsOf(binary, writes)
	c.To = acc.Version
	if err != nil {
		c.Reason = fmt.Sprintf("%s cannot take the daemon over: %v", binary, err)
		return c, nil
	}
	if writes == 0 {
		c.Reason = "the daemon predates live upgrades"
		return c, nil
	}
	c.legacyState = writes < 4
	c.oldHistory = writes < 5
	raw, err = client.Call("daemon-upgrade-check", map[string]any{})
	if verr, ok := errors.AsType[*session.VerbCallError](err); ok && verr.Code == session.ErrVerbUnknownVerb {
		c.Live = true
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var got struct {
		NeedsThingHolds bool     `json:"needs_thing_holds"`
		Live            bool     `json:"live"`
		Reason          string   `json:"reason"`
		Blocked         []string `json:"blocked"`
		CloseExited     []string `json:"close_exited"`
		Panes           int      `json:"panes"`
	}
	if err := jsonx.Unmarshal(raw, &got); err != nil {
		return c, errfmt.Errorf("read the daemon's answer: %w", err)
	}
	c.Checked, c.Live, c.Reason, c.Panes = true, got.Live, got.Reason, got.Panes
	if c.Live && got.NeedsThingHolds && !acc.ThingHolds {
		c.Live, c.Reason = false, session.ErrThingHolds.Error()
	}
	if got.Blocked != nil {
		c.Blocked = got.Blocked
	}
	if got.CloseExited != nil {
		c.CloseExited = got.CloseExited
	}
	return c, nil
}

func unreportedHandoff(client *session.VerbClient) (int, error) {
	if runtime.GOOS == "windows" {
		return 0, nil
	}
	_, err := client.Call("list-verbs", map[string]any{"verb": "daemon-upgrade"})
	if session.VerbErrCode(err) == session.ErrVerbUnknownVerb {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return session.UnreportedHandoffVersion, nil
}
