package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

const (
	holdNotRunStatus = 75
	holdCallBudget   = 10 * time.Second
	holdAskBudget    = 40 * time.Second
	holdRetry        = 2 * time.Second
)

type moment struct{ mono, wall time.Time }

func thisMoment() moment {
	now := time.Now()
	return moment{now, now.Round(0)}
}

func (m moment) ago() time.Duration { return max(time.Since(m.mono), time.Since(m.wall)) }

type heldThings struct {
	host   string
	ttl    time.Duration
	wait   time.Duration
	ask    session.HoldThing
	target *verbTarget
	hold   session.HoldRow
	sent   moment
}

func newHoldRunCommand() *cobra.Command {
	h := &heldThings{}
	var here bool
	cmd := &cobra.Command{
		Use:   "run THING... --reason TEXT -- COMMAND",
		Short: "Hold a checkout, a file or a phone while a command changes it",
		RunE: func(cmd *cobra.Command, args []string) error {
			n := cmd.ArgsLenAtDash()
			if n < 1 || n == len(args) {
				return errors.New("hold run needs a thing and a command, e.g. tuios hold run checkout:. --reason rebase -- git rebase main")
			}
			if os.Getenv(envvars.Hold) != "" {
				return holdNotRun("This command already runs under a hold, so it cannot take another one. Name all things in one 'tuios hold run'.")
			}
			if h.host == federation.LocalHostName {
				h.host = ""
			}
			if h.host == "" {
				for i := range n {
					args[i] = localThing(args[i])
				}
			}
			h.ttl = min(max(h.ttl, session.ThingMinTTL), session.ThingMaxTTL)
			h.ask.ID, h.ask.Things, h.ask.TTL, h.ask.Wait = rand.Text(), args[:n], h.ttl.Milliseconds(), h.wait > 0
			return h.run(args[n:], here || h.host == "")
		},
	}
	cmd.Flags().StringVar(&h.host, "on", "", "The linked machine that has the thing. The command runs there")
	cmd.Flags().BoolVar(&here, "here", false, "With --on, run the command on this machine, such as a tuios cp to the other one")
	cmd.Flags().StringVar(&h.ask.Reason, "reason", "", "What the hold is for, at most 200 characters (required)")
	cmd.Flags().DurationVar(&h.wait, "wait", 10*time.Minute, "Wait this long for another holder. 0 does not wait")
	cmd.Flags().DurationVar(&h.ttl, "ttl", session.ThingTTL, "End the hold after this long without contact, from 10s to 5m")
	return cmd
}

func holdNotRun(what string) error {
	return &diagnosticError{What: plainLine(what) + " The command did not run.", Status: holdNotRunStatus}
}

func holdSay(line string) { fmt.Fprintln(os.Stderr, "tuios: "+plainLine(line)) }

func localThing(arg string) string {
	kind, path, _ := strings.Cut(arg, ":")
	if kind == "phone" || path == "" || path[0] == '~' {
		return arg
	}
	path, _ = filepath.Abs(path)
	return kind + ":" + path
}

func (h *heldThings) on() string {
	if h.host == "" {
		return "this machine"
	}
	return h.host
}

func (h *heldThings) dial() (err error) {
	if h.target == nil {
		h.target, err = dialHost(h.host)
	}
	return err
}

func (h *heldThings) call(budget time.Duration) error {
	if err := h.dial(); err != nil {
		return err
	}
	sent := thisMoment()
	raw, err := h.target.client.CallWithTimeout("hold-thing", h.ask, budget)
	if err != nil {
		if errCode(err) == "" {
			h.target.Close()
			h.target = nil
		}
		return err
	}
	h.sent = sent
	var res struct {
		Hold session.HoldRow `json:"hold"`
	}
	err = jsonx.Unmarshal(raw, &res)
	h.hold = res.Hold
	return err
}

func (h *heldThings) release() error {
	h.ask.Number, h.ask.Release = h.hold.Number, true
	return h.call(holdCallBudget)
}

func (h *heldThings) take() error {
	if err := h.dial(); err != nil {
		if e, ok := errors.AsType[*diagnosticError](err); ok {
			e.Status = holdNotRunStatus
			return err
		}
		return holdNotRun(err.Error() + ".")
	}
	told := ""
	for start := thisMoment(); ; {
		err := h.call(holdAskBudget)
		waited := start.ago()
		line := ""
		if h.hold.WaitsFor != "" {
			line = h.hold.Name + " is held by " + h.hold.WaitsFor + "."
		}
		refused, _ := errors.AsType[*session.VerbCallError](err)
		switch {
		case refused != nil && refused.Code == session.ErrVerbUnknownVerb:
			return holdNotRun("tuios on " + h.on() + " is too old to hold a thing. Upgrade tuios on " + h.on() + ".")
		case refused != nil:
			return holdNotRun(refused.Message)
		case waited > h.wait+h.ttl && (err != nil || h.hold.Number != 0):
			if err == nil {
				_ = h.release()
			}
			return holdNotRun("The answers from " + h.on() + " are lost or too slow. Try again when the link is better.")
		case err != nil:
			line = "The answer from " + h.on() + " was lost. tuios asks again."
			<-time.After(holdRetry)
		case h.hold.Number != 0 && h.sent.ago() < h.ttl/2:
			return nil
		case waited > h.wait:
			_ = h.release()
			return holdNotRun(strings.TrimSpace("The wait of " + holdSpan(h.wait) + " ended. " + line))
		case h.hold.WaitsFor == "":
			continue
		default:
			line = "Waiting. " + line
		}
		if line != told {
			holdSay(line)
			told = line
		}
	}
}

func firstThing(name string, things int) string {
	for _, next := range []string{", checkout:", ", file:", ", phone:"} {
		if i := strings.Index(name, next); i >= 0 && things > 1 {
			name = name[:i]
		}
	}
	return name
}

func (h *heldThings) runThere(args []string) []string {
	line := runLine(args)
	args = []string{selfExe(), "run", "--host", h.host, "--timeout", "3600000"}
	if dir, ok := strings.CutPrefix(firstThing(h.hold.Name, len(h.ask.Things)), "checkout:"); ok {
		args = append(args, "--cwd", dir)
	}
	return append(args, "--", line)
}

func (h *heldThings) ended(err error) {
	if err == nil || errCode(err) != session.ErrVerbStaleHold && h.sent.ago() < h.ttl {
		return
	}
	h.hold.Number = 0
	holdSay("The hold on " + h.hold.Name + " ended before its command. This machine was asleep, or " + h.on() + " had no answer from it for too long. Another agent can change the same thing now. Check the result of the command.")
}

func (h *heldThings) run(args []string, here bool) error {
	stop := make(chan os.Signal, 2)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	var starting sync.Mutex
	var child *os.Process
	leave := heldThings{host: h.host, ask: h.ask}
	go func() {
		for sig := range stop {
			starting.Lock()
			if child == nil {
				_ = leave.release()
				os.Exit(130)
			}
			if sig != os.Interrupt {
				_ = child.Signal(sig)
			}
			starting.Unlock()
		}
	}()
	if err := h.take(); err != nil {
		return err
	}
	env := envvars.Hold + "=" + h.host + "/" + h.ask.ID
	if !here {
		args = h.runThere(args)
	}
	c := exec.Command(args[0], args[1:]...) //nolint:gosec // the command is the caller's own
	c.Stdin, c.Stdout, c.Stderr, c.Env = os.Stdin, os.Stdout, os.Stderr, append(os.Environ(), env)
	starting.Lock()
	err := c.Start()
	child = c.Process
	starting.Unlock()
	ended := make(chan error, 1)
	if err != nil {
		ended <- err
	} else {
		go func() { ended <- c.Wait() }()
	}
	tick := time.NewTicker(min(h.ttl/8, holdCallBudget))
	for {
		select {
		case <-tick.C:
			silent := h.sent.ago()
			if h.hold.Number == 0 || silent < h.ttl/4 {
				continue
			}
			h.ask.Number = h.hold.Number
			h.ended(h.call(min(holdCallBudget, max(h.ttl-silent, holdRetry))))
		case err := <-ended:
			if h.hold.Number != 0 {
				h.ended(h.release())
			}
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				code := exit.ExitCode()
				if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
					code = 128 + int(status.Signal())
				}
				return exitStatusError(code)
			}
			if err != nil {
				return holdNotRun(err.Error() + ".")
			}
			return nil
		}
	}
}
