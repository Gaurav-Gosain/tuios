package session

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// optionDaemonLogLevel is the one option path that describes the daemon process
// rather than a session. See verbSetOption.
const optionDaemonLogLevel = "daemon.log_level"

// optionAgentsEnabled is the agent switch, which only the person may set.
const optionAgentsEnabled = "agents.enabled"

// This file makes the configuration surface reachable and, more to the point,
// findable. set-option would take any string at all: a misspelled path was
// recorded, reported as set, and did nothing, and there was no verb that would
// say which paths exist. The whole sidebar and dock surface was in that state,
// because the runtime setter only ever understood six appearance paths.
//
// The registry in internal/config is the one source for what exists, what type
// it is, and what values it takes. Both verbs here read it, so a caller that
// asks what is settable and a caller that sets something cannot disagree.

// verbListOptions reports the settable configuration paths.
//
// This is the discovery half of the pair. An agent asked to turn the sidebar on
// had no way to learn that the path is appearance.sidebar.enabled short of
// reading the docs, and guessing was indistinguishable from succeeding.
func (d *Daemon) verbListOptions(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Section string `json:"section"`
		Prefix  string `json:"prefix"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}

	// The session is optional here: the set of options is a property of the
	// build, not of a session, so listing them works before any session exists.
	// A session only adds which of them this session has been told to override.
	var sess *Session
	if s := d.findTargetSession(cs, p.Session); s != nil {
		sess = s
	} else if p.Session != "" {
		return nil, mustResolve(d, cs, p.Session)
	}

	sections := map[string]bool{}
	out := make([]map[string]any, 0, len(config.Options()))
	for _, opt := range config.Options() {
		sections[opt.Section] = true
		if p.Section != "" && opt.Section != p.Section {
			continue
		}
		if p.Prefix != "" && !strings.HasPrefix(opt.Path, p.Prefix) {
			continue
		}
		row := map[string]any{
			"path":        opt.Path,
			"type":        opt.Type,
			"section":     opt.Section,
			"description": opt.Description,
			"default":     config.EffectiveDefault(opt),
		}
		if len(opt.Accepted) > 0 {
			row["accepted"] = opt.Accepted
		}
		if opt.Max > 0 {
			row["min"] = opt.Min
			row["max"] = opt.Max
		}
		if opt.Unit != "" {
			row["unit"] = opt.Unit
		}
		if opt.Auto {
			row["auto"] = true
		}
		if opt.Deprecated != "" {
			row["deprecated"] = opt.Deprecated
		}
		// The override, when this session carries one. It is reported separately
		// from the default because the two answer different questions: what this
		// session was told, and what it would do untold.
		if sess != nil {
			if v, ok := sess.GetOption(opt.Path); ok {
				row["session_value"] = v
			}
		}
		out = append(out, row)
	}

	if len(out) == 0 && (p.Section != "" || p.Prefix != "") {
		return nil, hintedVerbError(ErrVerbOptionNotFound, "no options match that filter", &VerbHint{
			Param:     "section",
			Available: sortedKeys(sections),
			Detail:    "section groups the options for display. prefix matches the start of a path.",
		})
	}

	return map[string]any{
		"type":     "option_list",
		"options":  out,
		"sections": sortedKeys(sections),
		"total":    len(out),
	}, nil
}

// sortedKeys returns a set's members in sorted order.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	// The list is short and fixed; a sort keeps the output stable between calls
	// so a caller can diff two of them.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// mustResolve re-runs session resolution for its error, for a caller that has
// already established the session is missing.
func mustResolve(d *Daemon, cs *connState, name string) *verbError {
	_, verr := d.resolveVerbSession(cs, name)
	if verr != nil {
		return verr
	}
	return newVerbError(ErrVerbInternal, "session "+name+" resolved on the second attempt")
}

// resolveOptionPath looks a key up in the registry, accepting the bare spelling
// of an appearance option as well as the full path.
//
// The runtime setter has always taken both ("border_style" and
// "appearance.border_style"), the CLI's completions offer both, and callers use
// both. Validation that only knew the long form would have made the short one
// an error for the first time, which is a break dressed up as a fix. It returns
// the option and the full path it resolved to, so everything downstream records
// one spelling.
func resolveOptionPath(key string) (config.Option, string, bool) {
	if opt, ok := config.LookupOption(key); ok {
		return opt, key, true
	}
	if !strings.Contains(key, ".") {
		full := "appearance." + key
		if opt, ok := config.LookupOption(full); ok {
			return opt, full, true
		}
	}
	return config.Option{}, key, false
}

// verbSetOption records a session option and applies it live where a client is
// attached.
//
// The validation is the change. The path is checked against the registry and
// the value against that option's type and accepted set, so a call that could
// never have an effect fails saying why instead of being recorded and reported
// as set. Deliberately still permissive in one direction: a path the registry
// does not know is refused, but the recorded value is kept for the paths it
// does, because the record is what get-option reads. A value set with no
// client attached also waits for the next client, which applies it.
func (d *Daemon) verbSetOption(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Key     string `json:"key"`
		Value   string `json:"value"`
		NoSave  bool   `json:"no_save"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Key == "" {
		return nil, invalidParam("key", `key is required, e.g. "appearance.sidebar.enabled"`)
	}

	opt, path, known := resolveOptionPath(p.Key)
	if msg, retired := config.RetiredOption(p.Key); !known && retired {
		return nil, invalidParam("key", msg)
	}
	if !known {
		return nil, hintedVerbError(ErrVerbOptionNotFound, "no such option "+echoName(p.Key), &VerbHint{
			Param:      "key",
			Verb:       "list-options",
			Command:    "tuios list-options",
			DidYouMean: closestMatch(p.Key, config.OptionPaths()),
			// Every path, not a sample: a caller that mistyped one can pick the
			// right one from the failure rather than making a second call to find
			// out what it should have said.
			Available: config.OptionPaths(),
			Detail:    "call list-options for each path with its type, default and accepted values.",
		})
	}
	// The agent switch is the person's. A pane that turned it off would
	// hide its own state and the Inbox from them, and one that turned it on
	// would undo their choice, so a pane may not set it. The settings page
	// and the file are where the person sets it.
	if path == optionAgentsEnabled && d.paneAuthority(cs) != nil {
		return nil, hintedVerbError(ErrVerbForbidden, "only the person can change agents.enabled. A process in a pane cannot", &VerbHint{
			Param:  "key",
			Detail: "Nothing was changed. The person sets it on the settings page or in config.toml.",
		})
	}

	// The daemon reads the agent switch from the config file, so a value
	// the file does not hold would leave the daemon and the client
	// disagreeing about it.
	if path == optionAgentsEnabled && p.NoSave {
		return nil, invalidParam("no_save", "agents.enabled is always saved, because the daemon reads it from the config file. Nothing was changed")
	}

	// Validate by attempting the set against a throwaway config. Doing it this
	// way rather than duplicating the type rules here means the check and the
	// apply can never disagree about what a value means.
	probe := config.DefaultConfig()
	if err := config.SetOptionValue(probe, path, p.Value); err != nil {
		hint := &VerbHint{
			Param:    "value",
			Accepted: opt.Accepted,
			Detail:   "type " + opt.Type + ", default " + echoName(opt.Default) + ". " + opt.Description,
		}
		// A theme has no Accepted set to fall back on and its names are one
		// separator apart from each other, so the near miss is the whole of what
		// a caller needs: catppuccin-mocha for catppuccin_mocha was reported as
		// a set that worked, and is now reported with the name that would have.
		if opt.Theme {
			hint.Verb = "list-themes"
			hint.Command = "tuios list-themes --filter " + p.Value
			hint.DidYouMean = closestMatch(p.Value, theme.AvailableThemes())
		}
		return nil, hintedVerbError(ErrVerbInvalidParams, err.Error(), hint)
	}

	// daemon.log_level names a property of this daemon process, not of one
	// session, so it is applied here and does not go on to the session record.
	//
	// A level read once at startup would make a daemon restart the only way to
	// look at a fault in more detail, and a restart is what ends the run the
	// fault was in. So a caller raises the level, reproduces, reads `tuios logs
	// -f`, and lowers it again. It answers with no session because a daemon
	// serving none can still be the thing that is wrong.
	if path == optionDaemonLogLevel {
		previous := GetDebugLevel()
		SetDebugLevel(ParseDebugLevel(p.Value))
		LogBasic("Client %s set the log level to %s (was %s)", cs.clientID, GetDebugLevel(), previous)
		return map[string]any{
			"type":     "option_set",
			"key":      path,
			"value":    p.Value,
			"applied":  true,
			"scope":    "daemon",
			"previous": previous.String(),
			"reason":   "the log level applies to the daemon at once. It is not saved to the config file",
			"no_save":  p.NoSave,
		}, nil
	}

	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	// A client older than no_save ignores the field and saves the value, so
	// the call is refused before anything changes.
	if p.NoSave && path != optionWindowSize {
		if tui := d.findTUIClient(sess.ID); tui != nil && !tui.holdsOptions() {
			return nil, hintedVerbError(ErrVerbInvalidParams, "the attached client is too old to apply a value without saving it. Nothing was changed", &VerbHint{
				Param:  "no_save",
				Detail: "Restart the client with the tuios version of the daemon, then set the value again.",
			})
		}
	}

	// Record the option in daemon-owned state so get-option can read it back.
	sess.SetOption(path, p.Value)
	d.events.publish(streamEvent{Type: EventOptionSet, Session: sess.Name(), Key: path, Value: p.Value})

	// daemon.window_size is the daemon's to apply: it decides the session's
	// size, and no client draws anything from the value itself.
	if path == optionWindowSize {
		d.recalculateAndBroadcastSize(sess.ID, "")
		out := map[string]any{
			"type":    "option_set",
			"key":     path,
			"value":   windowSizePolicy(p.Value),
			"applied": true,
			"scope":   "session",
			"reason":  "the session uses this size policy at once. It is not saved to the config file",
			"no_save": p.NoSave,
		}
		if eff := sess.WindowSizePolicy(); eff != "" && eff != windowSizePolicy(p.Value) && d.getSessionClientCount(sess.ID) > 0 {
			out["in_force"] = eff
			out["reason"] = "an attached client is too old for this policy, so the session uses " + eff + " until that client detaches"
		}
		return out, nil
	}

	// When a TUI is attached, also route the change so the live renderer applies
	// it. A routing failure is not fatal: the option is still recorded, so
	// applied reflects only whether the live apply succeeded. With no client
	// the value waits, and the next client that attaches applies it. See
	// option_pending.go.
	applied := false
	var reason string
	sess.optionApplyMu.Lock()
	if tui := d.findTUIClient(sess.ID); tui != nil {
		// A value sent to a client supersedes one still waiting, whether or
		// not the client applies it.
		sess.dropWaitingOption(path)
		applied, reason = d.routeOption(tui, path, p.Value, p.NoSave)
	} else {
		sess.waitOption(path, p.Value, p.NoSave)
		// A caller has to tell "nobody was attached" from "that key means
		// nothing" to act on applied false. The key is validated above, and
		// this says which of the two remaining cases it is. The file is only
		// ever written by a client, because the client holds the config the
		// writer marshals, so the reason says when that happens.
		reason = "no client is attached, so nothing is drawing it yet. " +
			"The next client that attaches applies it and saves it to the config file"
		if p.NoSave {
			reason = "no client is attached, so nothing is drawing it yet. " +
				"The next client that attaches applies it and does not save it"
		}
	}
	sess.optionApplyMu.Unlock()

	out := map[string]any{
		"type":    "option_set",
		"key":     path,
		"value":   p.Value,
		"applied": applied,
		// Echoed so a caller can tell this daemon from an older one, which
		// ignores no_save and saves the value.
		"no_save": p.NoSave,
	}
	if reason != "" {
		out["reason"] = reason
	}
	if opt.Deprecated != "" {
		out["deprecated"] = opt.Deprecated
	}
	return out, nil
}

// verbGetOption reads an option: what this session was told, then what
// config.toml says, then what the option does untold. See sessionOptions.
//
// Reading only the session's own overrides would make the ordinary question
// (what is the dockbar position) fail on every session that never set it,
// which is most of them. A caller cannot act on "not set" when what it wants
// is the value in effect.
func (d *Daemon) verbGetOption(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Key     string `json:"key"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Key == "" {
		return nil, invalidParam("key", `key is required, e.g. "appearance.sidebar.enabled"`)
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}

	opt, path, known := resolveOptionPath(p.Key)
	if path == optionWindowSize {
		if _, ok := sess.GetOption(path); !ok {
			// Untold, the session follows the daemon's [daemon] window_size,
			// which is not necessarily the built-in default.
			return map[string]any{
				"type": "option", "key": path, "value": d.windowSize,
				"source": "config", "default": config.EffectiveDefault(opt), "option_type": opt.Type,
			}, nil
		}
	}
	if path == optionAgentsEnabled {
		// The switch is the daemon's, read from config.toml at start and on
		// every reload, and not a session's. Reading the session's overrides
		// and then the built-in default reported true with source default
		// while [agents] enabled = false had every agent verb refused. A value
		// the session holds counts only when the daemon agrees with it: one it
		// does not agree with has not been applied.
		value := strconv.FormatBool(d.agentsEnabled())
		source := "default"
		if held, ok := sess.GetOption(path); ok && held == value {
			source = "session"
		} else if value != config.EffectiveDefault(opt) {
			source = "config"
		}
		return map[string]any{
			"type": "option", "key": path, "value": value,
			"source": source, "default": config.EffectiveDefault(opt), "option_type": opt.Type,
		}, nil
	}
	if value, source, ok := d.optionsFor(cs, sess).lookup(path); ok {
		out := map[string]any{"type": "option", "key": path, "value": value, "source": source}
		if known {
			out["default"] = config.EffectiveDefault(opt)
			out["option_type"] = opt.Type
		}
		return out, nil
	}

	// Unknown to the registry and never set here. Both halves of that are worth
	// saying: a caller with a typo and a caller reading a key from a newer build
	// need different remedies.
	available := sess.OptionKeys()
	return nil, hintedVerbError(ErrVerbOptionNotFound, "no such option "+echoName(p.Key), &VerbHint{
		Param:      "key",
		Verb:       "list-options",
		Command:    "tuios list-options",
		DidYouMean: closestMatch(p.Key, append(config.OptionPaths(), available...)),
		Available:  append(config.OptionPaths(), available...),
		Detail:     "the key is in neither this build's option registry nor this session's overrides.",
	})
}
