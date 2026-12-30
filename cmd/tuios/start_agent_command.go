package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/spf13/cobra"
)

func newStartAgentCommand() *cobra.Command {
	var sessionName, name, cwd, repo, prompt, protocol, task, parent, preset string
	var model, effort, permissionMode, news string
	var env, grants []string
	var workspace, readyTimeout int
	var focus, clone, jsonOutput, printID, noWait, lowMemory bool
	cmd := &cobra.Command{
		Use:   "start-agent [agent] [-- args...]",
		Short: "Start an agent in a new pane and return once it is ready",
		Args:  cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, args []string) error {
			positional, extra := args, []string(nil)
			if dash := c.ArgsLenAtDash(); dash >= 0 {
				positional, extra = args[:dash], args[dash:]
			}
			if len(positional) == 0 {
				if preset == "" {
					return errors.New("start-agent needs an agent or a preset. Try 'tuios start-agent claude' or 'tuios start-agent --preset NAME'")
				}
				positional = []string{""}
			}
			if len(positional) != 1 {
				return errfmt.Errorf("start-agent takes one agent, got %d arguments. Quote the agent with its arguments, pass the prompt with --prompt, and put more arguments for the agent after --", len(positional))
			}
			callerEnv, err := fanCallerEnv(env, os.Getenv, os.Environ())
			if err != nil {
				return err
			}
			return runStartAgent(startAgentOptions{
				session: sessionName, agent: positional[0], args: extra, name: name, cwd: cwd, repo: repo, prompt: prompt, protocol: protocol,
				env: callerEnv, explicitEnv: len(env) > 0, workspace: workspace, readyTimeout: readyTimeout, focus: focus, clone: clone,
				grants: grants, task: task, parent: parent, model: model, effort: effort, permissionMode: permissionMode,
				preset: preset, printID: printID, noWait: noWait, lowMemory: lowMemory, news: news,
			}, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName, "Session to open the pane in, HOST:SESSION for another machine. Created when it does not exist (default: this pane's session, else the most recently active)")
	cmd.Flags().StringVar(&name, "name", "", "The pane's name, which list-agents shows and -w takes")
	cmd.Flags().StringVar(&cwd, "cwd", "", "The directory the agent starts in (default: the calling pane's, else the focused pane's)")
	cmd.Flags().StringVar(&repo, "repo", "", "A directory inside a repository: the agent starts in its main checkout")
	cmd.Flags().BoolVar(&clone, "clone", false, "On another machine, clone this repository there when it has no checkout")
	cmd.Flags().IntVar(&workspace, "workspace", 0, "The workspace to open the pane on (default: the calling pane's workspace, else the one the session shows)")
	cmd.Flags().BoolVar(&focus, "focus", false, "Focus the new pane")
	cmd.Flags().StringVar(&prompt, "prompt", "", "A first prompt, typed once the agent is ready")
	cmd.Flags().StringVar(&parent, "parent", "", "The agent pane the new agent reports to, by window id (default: the agent pane this runs in)")
	cmd.Flags().StringVar(&news, "news", "", "Who gets mail when the agent finishes, stops, goes silent or ends: parent, root (also the first agent of the chain) or off (default: [agents.mail] news)")
	_ = cmd.RegisterFlagCompletionFunc("news", cobra.FixedCompletions(config.AgentNewsModes, cobra.ShellCompDirectiveNoFileComp))
	cmd.Flags().StringVar(&model, "model", "", "The model, passed with the harness's own model flag")
	cmd.Flags().StringVar(&effort, "effort", "", "The effort, one the harness lists, such as low, medium or high")
	cmd.Flags().StringVar(&permissionMode, "permission-mode", "", "The permission mode, one the harness lists, such as plan or acceptEdits")
	cmd.Flags().StringVar(&task, "task", "", "A task card of the session, such as t3, to claim for the new pane")
	cmd.Flags().StringVar(&protocol, "protocol", "", "Run the agent headless over acp or codex (the Codex app-server) instead of in its own TUI")
	_ = cmd.RegisterFlagCompletionFunc("protocol", cobra.FixedCompletions([]string{"acp", "codex"}, cobra.ShellCompDirectiveNoFileComp))
	cmd.Flags().IntVar(&readyTimeout, "ready-timeout", 0, "Milliseconds to wait for the agent to be ready (default 120000)")
	cmd.Flags().StringArrayVar(&env, "env", nil, "Pass a variable to the agent: NAME for your own value, NAME=VALUE to set one. Repeatable. PATH is sent too, except to a session on another machine")
	cmd.Flags().StringSliceVar(&grants, "grants", nil, "What the agent may do through tuios, comma separated: read, write, mail, fan, files, task, respond, admin, or none (default: [agents.permissions], or the calling pane's own)")
	cmd.Flags().StringVar(&preset, "preset", "", "Start from [agents.presets.NAME] of your config. Then you can leave out the agent")
	cmd.Flags().BoolVar(&printID, "print-id", false, "Print only the new pane's full id")
	cmd.Flags().BoolVar(&lowMemory, "low-memory", false, lowMemoryHelp)
	cmd.Flags().BoolVar(&lowMemory, "force", false, "Start the agent even when memory is low")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "Return once the agent has started, without waiting for it to be ready; --prompt is typed once it is")
	addJSONFlag(cmd, &jsonOutput)
	_ = cmd.RegisterFlagCompletionFunc("grants", completeGrantNames)
	return cmd
}

type startAgentOptions struct {
	session, agent, name, cwd, repo, prompt string
	protocol                                string
	task                                    string
	parent                                  string
	model, effort, permissionMode           string
	args                                    []string
	env                                     map[string]string
	explicitEnv                             bool
	workspace, readyTimeout                 int
	focus, clone                            bool
	grants                                  []string
	preset                                  string
	printID                                 bool
	noWait, lowMemory                       bool
	news                                    string
}

const lowMemoryHelp = "Start the agent although memory is low. An agent that starts another is refused then without this"

func startAgentEnv(o startAgentOptions, host string) map[string]string {
	if host != "" && !o.explicitEnv {
		return nil
	}
	return o.env
}

func startAgentPlace(host string, o startAgentOptions) (map[string]any, error) {
	switch {
	case o.cwd != "" && (o.repo != "" || o.clone):
		return nil, errors.New("--cwd names the directory, and --repo and --clone name a repository. Pass one")
	case o.cwd != "" && host == "":
		abs, err := filepath.Abs(o.cwd)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cwd": abs}, nil
	case o.cwd != "":
		return map[string]any{"cwd": o.cwd}, nil
	case host == "" && o.repo == "" && !o.clone:
		return map[string]any{}, nil
	case host == "" && o.repo != "" && !o.clone:
		abs, err := filepath.Abs(o.repo)
		if err != nil {
			return nil, err
		}
		return map[string]any{"repo": abs}, nil
	}
	return repoParams(host, o.repo, o.clone)
}

func runStartAgent(o startAgentOptions, jsonOutput bool) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	host, _ := splitHostSession(o.session)
	own := startAgentParams(o, host)
	if o.preset != "" {
		merged, err := expandAgentPreset(o.preset, own)
		if err != nil {
			return reportVerbError(err, jsonOutput)
		}
		own = merged
		o.agent, _ = own["agent"].(string)
		if n, ok := own["ready_timeout"].(float64); ok {
			o.readyTimeout = int(n)
		}
	}
	var taskHost, taskSession string
	if host, name := splitHostSession(o.session); host == hostAny {
		if o.cwd != "" || o.repo != "" {
			return reportVerbError(errors.New("--cwd and --repo name a directory on one machine. With -s any:SESSION the agent starts in the picked machine's checkout of this repository"), jsonOutput)
		}
		if o.task != "" && name == "" {
			return reportVerbError(errors.New("--task with -s any: name the card's session, as -s any:SESSION"), jsonOutput)
		}
		req := placeRequest{agent: o.agent, repoURL: originIfAny(), clone: o.clone}
		if o.task != "" {
			req.task, req.taskSession = o.task, name
		}
		ans, err := placeAgent(req)
		if err != nil {
			return reportVerbError(err, jsonOutput)
		}
		if !jsonOutput {
			fmt.Println(placedLine(ans))
		}
		o.session = name
		if ans.Host != "" {
			o.session = ans.Host + ":" + name
			o.clone = o.clone || ans.Clone
			if o.task != "" {
				taskHost, taskSession = ans.TaskHost, name
			}
		}
	}
	t, err := dialSessionTarget(o.session)
	if err != nil {
		return err
	}
	defer t.Close()
	place, err := startAgentPlace(t.host, o)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	params := t.params(own)
	maps.Copy(params, place)
	if taskHost != "" {
		params["task_host"], params["task_session"] = taskHost, taskSession
	}
	wait := o.readyTimeout
	if wait <= 0 {
		wait = 120000
	}
	if lead := linkLeadParams(t.host); lead != nil {
		params["link_lead"] = lead
	}
	raw, err := t.client.CallWithTimeout("start-agent", params, time.Duration(wait)*time.Millisecond+5*time.Minute)
	oldNote := ""
	if call, ok := errors.AsType[*session.VerbCallError](err); ok && call.Code == session.ErrVerbInvalidParams && call.Hint != nil && call.Hint.Param == "link_lead" && strings.Contains(call.Message, "has no parameter") {
		delete(params, "link_lead")
		oldNote = "The tuios on " + t.host + " is too old to send news of this agent. Wait for it with tuios wait-for agent-state."
		raw, err = t.client.CallWithTimeout("start-agent", params, time.Duration(wait)*time.Millisecond+5*time.Minute)
	}
	if err != nil {
		return reportVerbError(explainHostedVerb(t, "start-agent", err), jsonOutput)
	}
	var res struct {
		Session        string `json:"session"`
		CreatedSession bool   `json:"created_session"`
		WindowID       string `json:"window_id"`
		Name           string `json:"name"`
		Agent          string `json:"agent"`
		Command        string `json:"command"`
		Cwd            string `json:"cwd"`
		Cloned         bool   `json:"cloned"`
		Ready          bool   `json:"ready"`
		ReadyBy        string `json:"ready_by"`
		State          string `json:"state"`
		BlockedBy      string `json:"blocked_by"`
		Reason         string `json:"reason"`
		PromptStatus   string `json:"prompt_status"`
		PromptNote     string `json:"prompt_note"`
		AfterReady     string `json:"after_ready_status"`
		AfterReadyNote string `json:"after_ready_note"`
		Task           *struct {
			ID string `json:"id"`
		} `json:"task"`
		Parent *struct {
			Window string `json:"window"`
		} `json:"parent"`
		TaskNote string `json:"task_note"`
		NewsNote string `json:"news_note"`
		PathFrom string `json:"path_from"`
		Outcome  string `json:"outcome"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if !jsonOutput && res.PathFrom == "daemon" && params["env"] != nil {
		fmt.Fprintln(os.Stderr, "The agent is not on this command's PATH. It was found on the PATH the daemon gives new panes, and runs with that PATH.")
	}
	if note := cmp.Or(res.NewsNote, oldNote); note != "" {
		fmt.Fprintln(os.Stderr, plainLine(note))
	}
	switch {
	case jsonOutput:
		if err := printVerbResultOn(t, raw, true); err != nil {
			return err
		}
	case o.printID:
		fmt.Println(res.WindowID)
		if !res.Ready && res.Outcome != "started" {
			fmt.Fprintf(os.Stderr, "%s is not ready: %s\n", shortWindowID(res.WindowID), plainLine(res.Reason))
		}
	default:
		if res.CreatedSession {
			fmt.Printf("Created session '%s'%s.\n", plainLine(res.Session), t.on())
		}
		if res.Cloned {
			fmt.Printf("Cloned the repository to %s%s.\n", plainLine(res.Cwd), t.on())
		}
		who := fmt.Sprintf("%s (%s)", orNone(plainLine(res.Name)), shortWindowID(res.WindowID))
		if res.Parent != nil {
			fmt.Printf("%s reports to the agent in pane %s.\n", who, shortWindowID(res.Parent.Window))
		}
		switch {
		case res.Task != nil:
			fmt.Printf("%s holds task %s.\n", who, plainLine(res.Task.ID))
		case res.TaskNote != "":
			fmt.Println(plainLine(res.TaskNote))
		}
		switch {
		case res.Outcome == "started":
			fmt.Printf("%s started%s.\n", who, t.on())
		case res.Ready:
			fmt.Printf("%s is ready. It reads %s%s.\n", who, plainLine(res.ReadyBy), t.on())
		default:
			state := plainLine(res.State)
			if res.BlockedBy != "" {
				state += " (" + plainLine(res.BlockedBy) + ")"
			}
			fmt.Printf("%s is not ready. It reads %s%s. %s\n", who, state, t.on(), plainLine(res.Reason))
		}
		fmt.Printf("Pane %s\n", res.WindowID)
		if res.CreatedSession {
			fmt.Println("To open the session, run " + agentAttachCommand(t.host, res.Session))
		}
		if res.AfterReady != "" && res.AfterReady != "sent" {
			fmt.Printf("The after_ready steps are %s. %s\n", plainLine(res.AfterReady), plainLine(res.AfterReadyNote))
		}
		switch res.PromptStatus {
		case "":
		case "pending":
			fmt.Println("The prompt is typed once the agent is ready.")
		case "sent":
			fmt.Println("The prompt was typed and taken.")
		default:
			fmt.Printf("The prompt is %s. %s\n", plainLine(res.PromptStatus), plainLine(res.PromptNote))
		}
	}
	started := res.Outcome == "started" || res.Ready
	settled := func(status string) bool { return status == "" || status == "sent" || (o.noWait && status == "pending") }
	if !started || !settled(res.PromptStatus) || !settled(res.AfterReady) {
		return &statusError{code: 1}
	}
	return nil
}

func linkLeadParams(host string) map[string]any {
	pane := os.Getenv(envvars.PaneID)
	if host == "" || pane == "" {
		return nil
	}
	var own struct {
		Harness      string `json:"harness_id"`
		Conversation string `json:"agent_session_id"`
		Session      string `json:"session"`
		Window       string `json:"window_id"`
		State        string `json:"state"`
	}
	err := localVerbInto("get-agent-state", map[string]any{"session": os.Getenv(envvars.Session), "window": pane}, 5*time.Second, false, &own)
	own.Session = cmp.Or(own.Session, os.Getenv(envvars.Session))
	if err != nil || own.Window == "" || own.State == "" || own.State == "none" {
		return nil
	}
	lead := map[string]any{"session": own.Session, "window": own.Window, "as": host}
	if run := session.AgentRunID(own.Window, own.Harness, own.Conversation); run != "" {
		lead["run"] = run
	}
	return lead
}

func startAgentParams(o startAgentOptions, host string) map[string]any {
	params := map[string]any{}
	for k, v := range map[string]string{"agent": o.agent, "name": o.name, "prompt": o.prompt, "protocol": o.protocol, "task": o.task, "parent": o.parent,
		"model": o.model, "effort": o.effort, "permission_mode": o.permissionMode, "news": o.news} {
		if v != "" {
			params[k] = v
		}
	}
	if len(o.args) > 0 {
		params["args"] = o.args
	}
	if env := startAgentEnv(o, host); len(env) > 0 {
		params["env"] = env
	}
	if o.workspace > 0 {
		params["workspace"] = o.workspace
	}
	if o.noWait {
		params["no_wait"] = true
	}
	if o.lowMemory {
		params["low_memory"] = true
	}
	if o.readyTimeout > 0 {
		params["ready_timeout"] = o.readyTimeout
	}
	if o.focus {
		params["focus"] = true
	}
	if len(o.grants) > 0 {
		params["grants"] = o.grants
	}
	return params
}

func expandAgentPreset(preset string, params map[string]any) (map[string]any, error) {
	var res struct {
		Params map[string]any `json:"params"`
	}
	if err := localVerbInto("agent-preset", map[string]any{"preset": preset, "params": params}, 0, false, &res); err != nil {
		return nil, err
	}
	return res.Params, nil
}

func agentAttachCommand(host, name string) string {
	cmd := serverCommand("attach") + " "
	if host != "" {
		cmd += "--host " + shquote.Word(plainLine(host)) + " "
	}
	return cmd + sessionNameArg(name)
}

func sessionNameArg(name string) string {
	plain := plainLine(name)
	arg := shquote.Word(plain)
	if plain != name && session.ValidateSessionName(name) == nil {
		var encoded strings.Builder
		for _, b := range []byte(name) {
			fmt.Fprintf(&encoded, "\\%03o", b)
		}
		arg = `"$(printf '` + encoded.String() + `')"`
	} else if strings.HasPrefix(plain, "=") || strings.HasPrefix(plain, "%") {
		arg = shquote.Quote(plain)
	}
	if strings.HasPrefix(name, "-") {
		return "-- " + arg
	}
	return arg
}
