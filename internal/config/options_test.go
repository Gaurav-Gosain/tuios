package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestOptionSpecsDecodedLazily(t *testing.T) {
	if optionSpecsDecoded.Load() {
		t.Skip("option specs already decoded by an earlier test")
	}
	if len(OptionFlags()) == 0 {
		t.Fatal("OptionFlags returned empty")
	}
	_ = EnvSets()
	for _, path := range fastIntPaths {
		_ = IntValue(nil, path)
	}
	cfg := DefaultConfig()
	_ = Resolve(cfg, Overrides{})
	if optionSpecsDecoded.Load() {
		t.Fatal("OptionFlags, EnvSets, startup IntValue, or Resolve decoded options_specs.json.bz2")
	}
}

func TestFastIntOptionsMatchSpecs(t *testing.T) {
	def := DefaultConfig()
	for _, path := range fastIntPaths {
		opt, ok := LookupOption(path)
		if !ok {
			t.Fatalf("fastIntPaths path %q not in option registry", path)
		}
		textDef, _ := GetOptionValue(def, path)
		wantNil := opt.resolveInt(textDef)
		if got, ok := fastIntValue(nil, path); !ok || got != wantNil {
			t.Fatalf("%s nil cfg: fast=(%d,%v), want=%d", path, got, ok, wantNil)
		}
		for _, sample := range []int{-5, 0, 1, 10, 999999} {
			cfg := *def
			if f, ok := resolveOptionField(&cfg, path); ok {
				f.SetInt(int64(sample))
			}
			text, _ := GetOptionValue(&cfg, path)
			want := opt.resolveInt(text)
			if got, ok := fastIntValue(&cfg, path); !ok || got != want {
				t.Fatalf("%s(%d): fast=(%d,%v), want=%d", path, sample, got, ok, want)
			}
		}
	}
}

var optionWalkSkips = map[string]string{
	"workspaces.base_index":            "file configuration resolved together with default keybindings at load time",
	"keybindings":                      "maps of action to keys, not scalar paths",
	"hooks":                            "a free-form map of event to command",
	"actions":                          "user actions run as the person, so set-option, a verb any pane can call, must not be able to add or change one",
	"menus":                            "menu rows run actions as the person, so set-option, a verb any pane can call, must not be able to add one",
	"daemon.agent_binaries":            "a list, which a value arriving as one string cannot spell",
	"rex.servers":                      "a list, which a value arriving as one string cannot spell",
	"appearance.scroll_column_presets": "a list of percents, which a value arriving as one string cannot spell",
	"daemon.unset_env":                 "a list, which a value arriving as one string cannot spell",
	"daemon.respond_from_shell":        "a grant to act as the person, which set-option, a verb any pane can call, must not be able to switch",
	"daemon.single_client":             "detaches the person's other clients on every attach, which set-option, a verb any pane can call, must not be able to switch; detach-client needs admin for the same reason",
	"daemon.display":                   "gives every new pane the display of the person's client, which set-option, a verb any pane can call, must not be able to switch",
	"daemon.ssh_agent":                 "points every new pane's SSH_AUTH_SOCK at a link the daemon keeps, which set-option, a verb any pane can call, must not be able to switch",
	"notifications.agent.sounds":       "file paths, which no accepted set or range can check",
	"files.remote.allow_hosts":         "a list of host names, which a value arriving as one string cannot spell",
	"files.remote.deny_hosts":          "a list of host names, which a value arriving as one string cannot spell",
	"files.remote.open_types":          "a list of file types, which a value arriving as one string cannot spell",
	"files.remote.open_programs":       "lets the system app run a program from another machine, which set-option, a verb any pane can call, must not be able to switch",
	"dock.left":                        "an ordered list of component names, not a scalar path",
	"dock.center":                      "an ordered list of component names, not a scalar path",
	"dock.right":                       "an ordered list of component names, not a scalar path",
	"dock.custom":                      "a free-form map of component name to its command and refresh",
	"dock.tabs":                        "the workspace strip's look, a table edited in the file beside [dock.custom]; number_glyphs is a list a value arriving as one string cannot spell",
	"dock.session":                     "the session cell's format and look, a table edited in the file beside [dock.custom]",
	"hosts":                            "a map of host name to its address, which no single settable path can spell",
	"notify":                           "where the Inbox's text goes and with which credentials, which a pane must not change over the control protocol",
	"plugins":                          "which plugins run outside every pane with the person's rights, which set-option, a verb any pane can call, must not be able to change",
	"ssh":                              "the limits of the tuios ssh server, read from the file when it starts; a pane must not change what guards the server over the control protocol",
	"tailscale":                        "file-plane config for what the hosts table suggests, read from the file by the two callers that use it, like [hosts] above",
	"trp":                              "the relays and their pins that tuios server and tuios connect read from the file when they start; a pane must not change where TRP connects over the control protocol",
	"appearance.sidebar.agent_row":     "a table of tokens, each with a look and an ordered rule list, which no single settable path can spell",
	"appearance.sidebar.pane":          "the rail pane's command, which runs in a pane the person did not open; set-option must not be able to set it, for the reason appearance.sidebar.custom is kept out",
	"appearance.sidebar.custom":        "the rail section's command, which runs outside every pane on every refresh, as dock commands and hooks do; set-option, a verb any pane can call in the default open mode, must not be able to set it, the way daemon.respond_from_shell is kept out above",
	"appearance.sidebar.left":          "the second rail's file-only configuration includes a command that runs outside panes; do not expose its table through set-option until safe scalar controls have separate registry entries",
	"appearance.sidebar.right":         "the second rail's file-only configuration includes a command that runs outside panes; do not expose its table through set-option until safe scalar controls have separate registry entries",
	"hints.patterns":                   "a list of regular expressions, which a value arriving as one string cannot spell",
	"links.rules":                      "a list of tables, each a regex and a url, which a value arriving as one string cannot spell",
	"tasks.stages":                     "a list of stages, which a value arriving as one string cannot spell",
	"tasks.watch":                      "commands tuios starts in a pane when a file changes, which set-option, a verb any pane can call, must not be able to change",
	"files.open":                       "commands tuios starts outside every pane with the person's rights, which set-option, a verb any pane can call, must not be able to change",
	"quick_look.previewer":             "commands tuios starts outside every pane with the person's rights, which set-option, a verb any pane can call, must not be able to change",
	"scratch.session":                  "no longer used: read only so a config from the first scratch design loads and validation can say to remove it",
	"agents.approvals":                 "which harnesses hold their prompts for the Inbox is not for a pane to change over the control protocol",
	"agents.permissions":               "what a pane may do through tuios is not for a pane to change over the control protocol",
	"agents.recap":                     "file-plane config the daemon reads from the file, like [hosts]",
	"agents.queue":                     "file-plane config the daemon reads from the file, like [hosts]",
	"agents.checkpoints":               "file-plane config the daemon reads from the file, like [hosts]",
	"agents.mail":                      "whether tuios types into an agent's pane is not for a pane to change over the control protocol",
	"agents.herdr_protocol":            "file-plane config the daemon reads from the file, like [hosts]",
	"agents.presets":                   "a map of preset name to a start-agent, which no single settable path can spell, like [hosts]",
	"agents.silent_after":              "file-plane config the daemon reads from the file, like [hosts]",
	"agents.host_program_status":       "file-plane config a client reads from the file when it starts, like [hosts]",
	"profile":                          "a set of defaults the parse applies; the welcome screen and the palette write it to the file",
}

var optionWalkInsideSkips = map[string]string{
	"keybindings.window_mode": "one switch, not a key map, which the settings page turns off (discussion #2249)",
}

// TestOptionRegistryCoversEveryScalarField is the guard that keeps the
// hand-written table and the config structs in step: a field added to
// UserConfig without an entry fails here rather than being silently unreachable
// from the control protocol.
func TestOptionRegistryCoversEveryScalarField(t *testing.T) {
	fields := walkScalarPaths(t, reflect.TypeFor[UserConfig](), "")

	for _, path := range fields {
		if _, ok := LookupOption(path); !ok {
			t.Errorf("config field %q has no registry entry", path)
		}
	}
	for _, opt := range Options() {
		if !slices.Contains(fields, opt.Path) {
			t.Errorf("registry entry %q names no field on UserConfig", opt.Path)
		}
	}

	paths := OptionPaths()
	if !slices.IsSorted(paths) {
		t.Error("OptionPaths is not sorted")
	}
	if len(slices.Compact(slices.Clone(paths))) != len(paths) {
		t.Error("OptionPaths has a duplicate")
	}
	if len(paths) != len(optionSpecsLoaded()) {
		t.Errorf("OptionPaths has %d paths for %d specs", len(paths), len(optionSpecsLoaded()))
	}
	var wantFlags []Option
	var wantEnvs []struct{ path, env string }
	for _, opt := range optionSpecsLoaded() {
		if opt.Flag != "" {
			wantFlags = append(wantFlags, Option{Path: opt.Path, Type: opt.Type, Flag: opt.Flag})
		}
		if opt.Env != "" {
			wantEnvs = append(wantEnvs, struct{ path, env string }{opt.Path, opt.Env})
		}
	}
	gotFlags := OptionFlags()
	slices.SortFunc(wantFlags, func(a, b Option) int { return strings.Compare(a.Flag, b.Flag) })
	if !reflect.DeepEqual(gotFlags, wantFlags) {
		t.Errorf("OptionFlags returned %v, want %v", gotFlags, wantFlags)
	}
	if len(optionEnvList) != len(wantEnvs) {
		t.Errorf("optionEnvList has %d entries, want %d", len(optionEnvList), len(wantEnvs))
	}
	for i := range min(len(optionEnvList), len(wantEnvs)) {
		if optionEnvList[i] != wantEnvs[i] {
			t.Errorf("optionEnvList[%d] = %v, want %v", i, optionEnvList[i], wantEnvs[i])
		}
	}
}

func walkScalarPaths(t *testing.T, structType reflect.Type, prefix string) []string {
	t.Helper()

	var paths []string
	for field := range structType.Fields() {
		name := tomlFieldName(field)
		if name == "" || name == "-" {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		if _, skip := optionWalkSkips[path]; skip {
			for inside := range optionWalkInsideSkips {
				if strings.HasPrefix(inside, path+".") {
					paths = append(paths, inside)
				}
			}
			continue
		}

		fieldType := field.Type
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}
		switch fieldType.Kind() {
		case reflect.Bool, reflect.Int, reflect.String:
			paths = append(paths, path)
		case reflect.Struct:
			paths = append(paths, walkScalarPaths(t, fieldType, path)...)
		default:
			t.Errorf("field %q is a %s that is neither scalar nor skipped", path, fieldType.Kind())
		}
	}
	return paths
}

func TestSetOptionValueRejectsBadInput(t *testing.T) {
	cases := []struct{ name, path, value string }{
		{"unknown path", "appearance.no_such_key", "1"},
		{"outside the accepted set", "appearance.border_style", "wobbly"},
		{"outside auto-enter set", "appearance.auto_enter_terminal_on_focus", "sometimes"},
		{"non-numeric int", "appearance.scroll_lines", "several"},
		{"out-of-range int", "appearance.scroll_lines", "9999"},
		{"unparseable bool", "appearance.hide_window_buttons", "maybe"},
		{"the rail section's command", "appearance.sidebar.custom.command", "echo"},
		{"the rail pane's command", "appearance.sidebar.pane.command", "echo"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			err := SetOptionValue(cfg, tc.path, tc.value)
			if err == nil {
				t.Fatalf("set %s=%q was accepted", tc.path, tc.value)
			}
			if !strings.Contains(err.Error(), tc.path) {
				t.Errorf("error %q does not name the path %q", err, tc.path)
			}
		})
	}

	if _, ok := GetOptionValue(DefaultConfig(), "appearance.no_such_key"); ok {
		t.Error("GetOptionValue reported an unknown path as found")
	}
}

func TestSetOptionValueRoundTrips(t *testing.T) {
	cases := []struct {
		path, set, want string
	}{
		{"appearance.hide_window_buttons", "on", "true"},
		{"appearance.sidebar.enabled", "false", "false"},
		{"appearance.scrollback_lines", "500", "500"},
		{"notifications.agent.settle_seconds", "0", "0"},
		{"agents.acp_version", "0", "0"},
		{"appearance.border_style", "double", "double"},
		{"appearance.word_characters", "", ""},
		{"appearance.sidebar.position", "right", "right"},
		{"notifications.agent.states.idle", "yes", "true"},
	}

	for _, tc := range cases {
		cfg := DefaultConfig()
		if err := SetOptionValue(cfg, tc.path, tc.set); err != nil {
			t.Fatalf("set %s=%q: %v", tc.path, tc.set, err)
		}
		got, ok := GetOptionValue(cfg, tc.path)
		if !ok {
			t.Fatalf("get %s: not found after setting it", tc.path)
		}
		if got != tc.want {
			t.Errorf("set %s=%q, read back %q, want %q", tc.path, tc.set, got, tc.want)
		}
	}
}

// TestOptionSpecsAreWellFormed checks the parts of an entry that only a human
// writes, since nothing else reads them closely enough to notice a blank one.
func TestOptionSpecsAreWellFormed(t *testing.T) {
	sections := []string{
		"appearance", "motion", "sidebar", "dock", "scrollbar", "selection",
		"startup", "daemon", "notifications", "tape", "debug",
		"screenshot", "recording", "screensaver", "spotlight", "hints", "panes", "scratch", "pip", "style", "mermaid", "launcher",
		"agents", "workspaces", "worktree", "review", "files", "mouse", "keybindings",
	}
	for _, opt := range Options() {
		if opt.Description == "" {
			t.Errorf("%s: no description", opt.Path)
		}
		if !slices.Contains(sections, opt.Section) {
			t.Errorf("%s: section %q is not one of the display groups", opt.Path, opt.Section)
		}
		switch opt.Type {
		case OptionBool, OptionInt, OptionString:
		default:
			t.Errorf("%s: type %q is not bool, int or string", opt.Path, opt.Type)
		}
		if opt.Type != OptionInt && (opt.Min != 0 || opt.Max != 0) {
			t.Errorf("%s: a %s option carries a range", opt.Path, opt.Type)
		}
		if len(opt.Accepted) > 0 && !slices.Contains(opt.Accepted, opt.Default) && opt.Default != "" {
			t.Errorf("%s: default %q is outside its own accepted set", opt.Path, opt.Default)
		}
	}
}
