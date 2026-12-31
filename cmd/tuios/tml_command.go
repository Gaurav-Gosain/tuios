package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/tmldraw"
	"github.com/spf13/cobra"
	"tuios.dev/tml"
)

type tmlShowOptions struct {
	session   string
	pane      bool
	popup     bool
	name      string
	width     string
	height    string
	workspace int
	wait      bool
	timeout   int
	jsonOut   bool
	events    bool
}

func newTMLCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tml",
		Short: "Show TML documents: dashboards, results and forms",
	}
	cmd.AddCommand(newTMLRunCommand(), newTMLEditCommand(), newTMLBuildCommand(), newTMLExportCommand(),
		newTMLShowCommand(), newTMLCloseCommand(), newTMLValidateCommand(), newTMLRenderCommand(),
		newTMLPatchCommand(), newTMLReplaceCommand(), newTMLGetCommand(), newTMLListCommand())
	return cmd
}

func newTMLShowCommand() *cobra.Command {
	var o tmlShowOptions
	cmd := &cobra.Command{
		Use:   "show FILE",
		Short: "Show a TML document as a popup or a pane",
		Args: cobra.MatchAll(cobra.ExactArgs(1), func(_ *cobra.Command, _ []string) error {
			const maxWait = (1<<63 - 1 - 10*time.Second) / time.Millisecond
			if o.timeout < 0 || int64(o.timeout) > int64(maxWait) {
				return errfmt.Errorf("invalid timeout. Give --timeout a value from 0 to %d milliseconds", int64(maxWait))
			}
			if o.timeout != 0 && !o.wait {
				return errfmt.Errorf("--timeout needs --wait. Add --wait or omit --timeout")
			}
			return nil
		}),
		RunE: func(_ *cobra.Command, args []string) error {
			return runTMLShow(args[0], o, os.Stdin, os.Stdout)
		},
	}
	addSessionFlag(cmd, &o.session)
	cmd.Flags().BoolVar(&o.popup, "popup", false, "Show it as a popup (the default)")
	cmd.Flags().BoolVar(&o.pane, "pane", false, "Show it as a tiled pane")
	cmd.Flags().StringVar(&o.name, "name", "", "Name for the window (default: the document's title)")
	cmd.Flags().StringVar(&o.width, "width", "", "Popup width in cells or percent (default: 80%)")
	cmd.Flags().StringVar(&o.height, "height", "", "Popup height in cells or percent (default: 60%)")
	cmd.Flags().IntVar(&o.workspace, "workspace", 0, "Workspace to open it on (default: the current one)")
	cmd.Flags().BoolVar(&o.wait, "wait", false, "Wait for the surface to close. With --json, check reason before you use value")
	cmd.Flags().IntVar(&o.timeout, "timeout", 0, "With --wait, set the time in milliseconds. The default and zero mean up to 24 hours")
	addJSONFlag(cmd, &o.jsonOut)
	cmd.Flags().BoolVar(&o.events, "events", false, "Print the surface's events as JSON lines until it closes")
	cmd.MarkFlagsMutuallyExclusive("popup", "pane")
	cmd.MarkFlagsMutuallyExclusive("wait", "events")
	return cmd
}

func readTMLSource(name string, stdin io.Reader) ([]byte, error) {
	limit := tml.PersonLimits().DocBytes
	r := stdin
	if name != "-" {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errfmt.Errorf("the document is larger than %d bytes, the limit", limit)
	}
	return data, nil
}

func checkTMLSource(name string, src []byte, w io.Writer) error {
	_, err := checkedTMLDocument(name, src, w)
	return err
}

func checkedTMLDocument(name string, src []byte, w io.Writer) (*tml.Node, error) {
	lim := tml.PersonLimits()
	doc, problems, err := tml.Check(src, &tml.ValidateOptions{Limits: &lim})
	for _, p := range problems {
		fmt.Fprintf(w, "%s:%s\n", name, p.String())
	}
	if err != nil {
		return nil, errfmt.Errorf("%s is not a valid TML document: %w", name, err)
	}
	return doc, nil
}

func runTMLShow(name string, o tmlShowOptions, stdin io.Reader, stdout io.Writer) error {
	src, err := readTMLSource(name, stdin)
	if err != nil {
		return err
	}
	doc, err := checkedTMLDocument(name, src, os.Stderr)
	if err != nil {
		return err
	}
	if tml.HasCommands(doc) {
		fmt.Fprintln(os.Stderr, "This document has commands. tuios tml show does not run them. To run a file you trust, use tuios tml run FILE.")
	}
	if o.session, err = localSession("tml show", o.session); err != nil {
		return err
	}
	client, err := dialVerb()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	params := map[string]any{"doc": string(src)}
	if o.session != "" {
		params["session"] = o.session
	}
	if o.pane {
		params["target"] = session.TMLTargetPane
	}
	if o.name != "" {
		params["name"] = o.name
	}
	if o.width != "" {
		params["width"] = o.width
	}
	if o.height != "" {
		params["height"] = o.height
	}
	if o.workspace != 0 {
		params["workspace"] = o.workspace
	}
	callTimeout := defaultPopupCallTimeout
	if o.events {
		params["events"] = true
	}
	if o.wait {
		params["wait"] = true
		callTimeout = 24 * time.Hour
		if o.timeout > 0 {
			params["timeout"] = o.timeout
			callTimeout = time.Duration(o.timeout)*time.Millisecond + 10*time.Second
		}
	}
	raw, err := client.CallWithTimeout("tml-open", params, callTimeout)
	if err != nil {
		return reportVerbError(explainVerbError("tml-open", err), o.jsonOut)
	}
	if o.events {
		return streamTMLEvents(client, raw, stdout)
	}
	return writeTMLShowResult(stdout, raw, o)
}

func writeTMLShowResult(stdout io.Writer, raw json.RawMessage, o tmlShowOptions) error {
	if o.jsonOut {
		_, err := fmt.Fprintln(stdout, string(raw))
		return err
	}
	var res struct {
		Surface  string          `json:"surface"`
		WindowID string          `json:"window_id"`
		Reason   string          `json:"reason"`
		Value    json.RawMessage `json:"value"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if !o.wait {
		_, err := fmt.Fprintf(stdout, "%s  %s\n", res.Surface, shortWindowID(res.WindowID))
		return err
	}
	value := res.Value
	if len(value) == 0 {
		value = json.RawMessage("null")
	}
	if _, err := fmt.Fprintln(stdout, string(value)); err != nil {
		return err
	}
	switch res.Reason {
	case session.TMLDismissed:
		return &statusError{code: 1}
	case session.TMLClosedByProgram:
		return &statusError{code: 2}
	}
	return nil
}

func newTMLCloseCommand() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "close SURFACE [VALUE]",
		Short: "Close a TML surface",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			params := map[string]any{"surface": args[0]}
			if len(args) == 2 {
				if !json.Valid([]byte(args[1])) {
					return errfmt.Errorf("VALUE is not JSON. Quote a string, such as '\"done\"'")
				}
				params["value"] = json.RawMessage(args[1])
			}
			raw, err := localVerb("tml-close", params, 0, jsonOut)
			if err != nil {
				return err
			}
			if jsonOut {
				_, err = fmt.Println(string(raw))
				return err
			}
			return nil
		},
	}
	addJSONFlag(cmd, &jsonOut)
	return cmd
}

func newTMLValidateCommand() *cobra.Command {
	var layout string
	cmd := &cobra.Command{
		Use:   "validate FILE",
		Short: "Check a TML document",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			var w, h int
			if layout != "" {
				var ok bool
				if w, h, ok = parseCellSize(layout); !ok {
					return errfmt.Errorf("--layout %q is not a size. Give the width and the height in cells, such as 80x24", layout)
				}
			}
			src, err := readTMLSource(args[0], os.Stdin)
			if err != nil {
				return err
			}
			if err := checkTMLSource(args[0], src, os.Stdout); err != nil {
				return &statusError{code: 1}
			}
			if layout == "" {
				return nil
			}
			lim := tml.PersonLimits()
			doc, err := tml.Parse(src, &tml.ParseOptions{Limits: &lim})
			if err != nil {
				return errfmt.Errorf("%s: %w", args[0], err)
			}
			out, err := tmldraw.Layout(doc, tmldraw.Options{Width: w, Height: h, Placement: "pane"})
			if err != nil {
				return errfmt.Errorf("%s: %w", args[0], err)
			}
			_, err = fmt.Print(out)
			return err
		},
	}
	cmd.Flags().StringVar(&layout, "layout", "", "Print the place and size of each box at this size, such as 80x24")
	return cmd
}

func parseCellSize(s string) (w, h int, ok bool) {
	ws, hs, found := strings.Cut(strings.ToLower(strings.TrimSpace(s)), "x")
	if !found {
		return 0, 0, false
	}
	w, errW := strconv.Atoi(ws)
	h, errH := strconv.Atoi(hs)
	if errW != nil || errH != nil || w < 1 || h < 1 || w > 4096 || h > 4096 {
		return 0, 0, false
	}
	return w, h, true
}

func streamTMLEvents(client *session.VerbClient, raw json.RawMessage, stdout io.Writer) error {
	if _, err := fmt.Fprintln(stdout, string(raw)); err != nil {
		return err
	}
	for {
		line, err := client.ReadEventLine(0)
		if err != nil {
			return errfmt.Errorf("the event stream ended: %w", err)
		}
		if _, err := fmt.Fprintln(stdout, string(line)); err != nil {
			return err
		}
		var ev struct {
			TML *session.TMLEvent `json:"tml"`
		}
		if jsonx.Unmarshal(line, &ev) == nil && ev.TML != nil && ev.TML.Name == "close" && ev.TML.Reason != "" {
			return nil
		}
	}
}

func tmlCall(verb string, params map[string]any) error {
	raw, err := localVerb(verb, params, 0, false)
	if err != nil {
		return err
	}
	_, err = fmt.Println(string(raw))
	return err
}

func readTMLArg(arg string) ([]byte, error) {
	if arg != "-" {
		return []byte(arg), nil
	}
	return readTMLSource("-", os.Stdin)
}

func newTMLPatchCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "patch SURFACE OPS",
		Short: "Change a TML surface's state with a JSON Patch",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			ops, err := readTMLArg(args[1])
			if err != nil {
				return err
			}
			if !json.Valid(ops) {
				return errfmt.Errorf("OPS is not JSON. Give a JSON Patch, such as '[{\"op\":\"replace\",\"path\":\"/n\",\"value\":1}]'")
			}
			return tmlCall("tml-patch", map[string]any{"surface": args[0], "ops": json.RawMessage(ops)})
		},
	}
}

func newTMLReplaceCommand() *cobra.Command {
	var keep bool
	cmd := &cobra.Command{
		Use:   "replace SURFACE FILE",
		Short: "Swap a TML surface's document",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			src, err := readTMLSource(args[1], os.Stdin)
			if err != nil {
				return err
			}
			if err := checkTMLSource(args[1], src, os.Stderr); err != nil {
				return err
			}
			return tmlCall("tml-replace", map[string]any{"surface": args[0], "doc": string(src), "keep_state": keep})
		},
	}
	cmd.Flags().BoolVar(&keep, "keep-state", false, "Keep the surface's state instead of the new document's")
	return cmd
}

func newTMLGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get SURFACE",
		Short: "Print a TML surface: its document, state and version",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return tmlCall("tml-get", map[string]any{"surface": args[0]})
		},
	}
}

func newTMLListCommand() *cobra.Command {
	var sess string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the open TML surfaces of a session",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			params := map[string]any{}
			if sess != "" {
				params["session"] = sess
			}
			return tmlCall("tml-list", params)
		},
	}
	addSessionFlag(cmd, &sess)
	return cmd
}
