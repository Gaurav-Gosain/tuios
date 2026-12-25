package integration

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// RexID is the name integration install, status and uninstall take for Rex.
const RexID = "rex"

const rexLuaAsset = "assets/rex/tuios.lua"

const rexMarker = "-- added by tuios integration"

const rexRequireLine = `require("tuios").setup{} ` + rexMarker

const rexBackendLine = `require("tuios").setup{ backend = true } ` + rexMarker

const rexHeader = "-- tuios for Rex:"

var rexRequireRE = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?m)^[ \t]*[^-\n]*require[ \t]*\(?[ \t]*["']tuios["']`)
})

var rexVersionRE = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?m)^M\.version[ \t]*=[ \t]*([0-9]+)`)
})

// RexRunner runs the rex CLI with args and returns what it printed on
// stdout. An error carries what it printed on stderr.
type RexRunner func(args ...string) (string, error)

// RexLua is the tuios.lua this build ships.
func RexLua() []byte { return assets()[rexLuaAsset] }

func rexLuaVersion(data []byte) int {
	if !bytes.HasPrefix(data, []byte(rexHeader)) {
		return -1
	}
	m := rexVersionRE().FindSubmatch(data)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// RexConfigPath is init.lua as Rex finds it: REX_CONFIG, else rex/init.lua
// in the account's configuration folder.
func RexConfigPath(env Env) string {
	if p := strings.TrimSpace(env.env("REX_CONFIG")); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		if d := env.env("AppData"); d != "" {
			return filepath.Join(d, "rex", "init.lua")
		}
	}
	if d := strings.TrimSpace(env.env("XDG_CONFIG_HOME")); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "rex", "init.lua")
	}
	return filepath.Join(env.Home, ".config", "rex", "init.lua")
}

// RexCheck is what tuios_check reports from inside Rex.
type RexCheck struct {
	// Tuios is the tuios the actions run, as the Rex server finds it.
	Tuios   string `json:"tuios"`
	Version string `json:"version"`
	// LuaVersion is M.version of the tuios.lua Rex loaded.
	LuaVersion int `json:"lua_version"`
	// Session is the tuios session of the focused Rex pane, if any.
	Session     string `json:"session"`
	SessionNote string `json:"session_note"`
	// Agent is the default harness of the start action, and whether
	// start-agent would find it.
	Agent          string `json:"agent"`
	AgentInstalled *bool  `json:"agent_installed"`
	AgentNote      string `json:"agent_note"`
	// Actions is how many actions Rex took from tuios actions --json at its
	// last config load. ActionsCurrent says whether that list is the one the
	// tuios on disk gives now, so false means Rex should reload. ActionsNote
	// says why the list could not be read, when Rex has only the built-in
	// fallback actions.
	Actions        int    `json:"actions"`
	ActionsCurrent *bool  `json:"actions_current"`
	ActionsNote    string `json:"actions_note"`
	// KeysNote names keys of setup{ keys = ... } that were not bound because
	// no action has the name.
	KeysNote string `json:"keys_note"`
	// StartupCommand is the Startup command that makes each new Rex block a
	// tuios pane, given in backend mode. StartupSet says whether tuios_check
	// fix=true set it in the Rex app, and StartupNote says why not.
	StartupCommand string `json:"startup_command"`
	StartupSet     *bool  `json:"startup_set"`
	StartupNote    string `json:"startup_note"`
}

// RexStatus is what integration status says about Rex.
type RexStatus struct {
	// Config is init.lua, Lua the tuios.lua beside it.
	Config string
	Lua    string
	// LuaState is missing, current, older, edited or foreign.
	LuaState   string
	LuaVersion int
	// Line is marked (install's), by_hand (the person's own) or missing.
	Line string
	// Loaded says the Rex server lists the tuios actions. LoadedNote says
	// why it could not be asked.
	Loaded     bool
	LoadedNote string
	// Check is tuios_check's answer, nil when it could not run; CheckNote
	// says why.
	Check     *RexCheck
	CheckNote string
}

// RexResult is what install or uninstall did.
type RexResult struct {
	Config string
	Lua    string
	// Notes are lines a person reads, in order.
	Notes []string
	Check *RexCheck
}

func rexLuaState(path string) (state string, version int, data []byte, err error) {
	data, err = readOptional(path)
	if err != nil {
		return "", 0, nil, err
	}
	shipped := RexLua()
	switch v := rexLuaVersion(data); {
	case data == nil:
		return "missing", 0, nil, nil
	case bytes.Equal(data, shipped):
		return "current", v, data, nil
	case v < 0:
		return "foreign", v, data, nil
	case v < rexLuaVersion(shipped):
		return "older", v, data, nil
	default:
		return "edited", v, data, nil
	}
}

func rexLine(init []byte) string {
	for _, line := range strings.Split(string(init), "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), rexMarker) {
			return "marked"
		}
	}
	if rexRequireRE().Match(init) {
		return "by_hand"
	}
	return "missing"
}

// RexInstall writes tuios.lua next to init.lua and adds the require line,
// then has Rex check the config, puts both files back when the check fails,
// reloads the server and runs tuios_check as the proof. force replaces a
// tuios.lua the person edited or wrote. A line of the person's own that
// requires tuios is left as it is. backend turns on backend mode in the
// marked line, and has tuios_check set the Startup command of the Rex app.
func RexInstall(env Env, rex RexRunner, force, backend bool) (RexResult, error) {
	cfg := RexConfigPath(env)
	lua := filepath.Join(filepath.Dir(cfg), "tuios.lua")
	res := RexResult{Config: cfg, Lua: lua}
	state, version, oldLua, err := rexLuaState(lua)
	if err != nil {
		return res, err
	}
	switch state {
	case "edited", "foreign":
		if !force {
			what := "is not one tuios wrote"
			if state == "edited" {
				what = "has changes of your own"
			}
			return res, errfmt.Errorf("%s %s, so it was left as it is. Run with --force to replace it. tuios then keeps the current file as %s%s", lua, what, lua, BackupSuffix)
		}
	case "older":
		res.Notes = append(res.Notes, "Replaced tuios.lua version "+strconv.Itoa(version)+" with version "+strconv.Itoa(rexLuaVersion(RexLua()))+".")
	}
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		return res, errfmt.Errorf("failed to make %s: %w", filepath.Dir(cfg), err)
	}
	oldInit, err := readOptional(cfg)
	if err != nil {
		return res, err
	}
	luaChanged := state != "current"
	if luaChanged {
		if err := writeAtomic(lua, oldLua, RexLua()); err != nil {
			return res, err
		}
		res.Notes = append(res.Notes, "Wrote "+lua+".")
	}
	line := rexRequireLine
	if backend {
		line = rexBackendLine
	}
	newInit := oldInit
	switch rexLine(oldInit) {
	case "marked":
		if backend {
			newInit = rexMarkedLine(oldInit, line)
			if !bytes.Equal(newInit, oldInit) {
				if err := writeAtomic(cfg, oldInit, newInit); err != nil {
					return res, rexUndo(res, err, lua, oldLua, luaChanged, cfg, nil, false)
				}
				res.Notes = append(res.Notes, "Turned on backend mode in the require line of "+cfg+".")
			}
		}
	case "by_hand":
		res.Notes = append(res.Notes, cfg+" already requires tuios on a line of your own, so it was left as it is.")
		if backend && !bytes.Contains(oldInit, []byte("backend")) {
			res.Notes = append(res.Notes, "Add backend = true to setup{} in that line for backend mode.")
		}
	default:
		newInit = append([]byte{}, oldInit...)
		if len(newInit) > 0 && !bytes.HasSuffix(newInit, []byte("\n")) {
			newInit = append(newInit, '\n')
		}
		newInit = append(newInit, []byte(line+"\n")...)
		if err := writeAtomic(cfg, oldInit, newInit); err != nil {
			return res, rexUndo(res, err, lua, oldLua, luaChanged, cfg, nil, false)
		}
		res.Notes = append(res.Notes, "Added the require line to "+cfg+".")
	}
	initChanged := !bytes.Equal(newInit, oldInit)
	if out, err := rex("config", "check"); err != nil {
		return res, rexUndo(res, errfmt.Errorf("rex config check refused the config: %s%s", oneLine(out), rexErr(err)), lua, oldLua, luaChanged, cfg, oldInit, initChanged)
	}
	if _, err := rex("config", "reload"); err != nil {
		res.Notes = append(res.Notes, "Rex did not reload its config"+rexErr(err)+". The actions load when Rex next starts, or run rex config reload.")
		return res, nil
	}
	check, note := RexRunCheck(rex, backend)
	res.Check = check
	if note != "" {
		res.Notes = append(res.Notes, note)
	}
	return res, nil
}

func rexMarkedLine(init []byte, line string) []byte {
	lines := strings.Split(string(init), "\n")
	for i, l := range lines {
		if strings.HasSuffix(strings.TrimSpace(l), rexMarker) {
			lines[i] = line
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func rexUndo(res RexResult, cause error, lua string, oldLua []byte, luaChanged bool, cfg string, oldInit []byte, initChanged bool) error {
	var failed []string
	restore := func(path string, old []byte) {
		now, _ := readOptional(path)
		var err error
		if old == nil {
			err = os.Remove(path)
		} else {
			err = writeAtomic(path, now, old)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, path+": "+err.Error())
		}
	}
	if initChanged {
		restore(cfg, oldInit)
	}
	if luaChanged {
		restore(lua, oldLua)
	}
	if len(failed) > 0 {
		return errfmt.Errorf("%w. Putting the files back also failed: %s", cause, strings.Join(failed, "; "))
	}
	return errfmt.Errorf("%w. The files were put back as they were", cause)
}

// RexUninstall removes the line install added and a tuios.lua that is the one
// this build ships, then reloads Rex. A line or file of the person's own
// stays, and the result says so.
func RexUninstall(env Env, rex RexRunner) (RexResult, error) {
	cfg := RexConfigPath(env)
	lua := filepath.Join(filepath.Dir(cfg), "tuios.lua")
	res := RexResult{Config: cfg, Lua: lua}
	init, err := readOptional(cfg)
	if err != nil {
		return res, err
	}
	if init != nil {
		var kept []string
		for _, line := range strings.SplitAfter(string(init), "\n") {
			if !strings.HasSuffix(strings.TrimSpace(line), rexMarker) {
				kept = append(kept, line)
			}
		}
		if out := []byte(strings.Join(kept, "")); !bytes.Equal(out, init) {
			if err := writeAtomic(cfg, init, out); err != nil {
				return res, err
			}
			res.Notes = append(res.Notes, "Removed the require line from "+cfg+".")
			init = out
		}
		if rexLine(init) == "by_hand" {
			res.Notes = append(res.Notes, cfg+" still requires tuios on a line of your own. Remove it yourself if you want the actions gone.")
		}
	}
	state, _, data, err := rexLuaState(lua)
	if err != nil {
		return res, err
	}
	switch state {
	case "current", "older":
		if err := os.Remove(lua); err != nil {
			return res, errfmt.Errorf("failed to remove %s: %w", lua, err)
		}
		res.Notes = append(res.Notes, "Removed "+lua+".")
	case "edited", "foreign":
		res.Notes = append(res.Notes, lua+" has changes of your own, so it was left in place.")
	}
	_ = data
	if _, err := rex("config", "reload"); err != nil {
		res.Notes = append(res.Notes, "Rex did not reload its config"+rexErr(err)+". The actions go when Rex next starts.")
	}
	return res, nil
}

// RexStatusOf reports the files, whether Rex loaded the actions, and what
// tuios_check says from inside Rex.
func RexStatusOf(env Env, rex RexRunner) (RexStatus, error) {
	cfg := RexConfigPath(env)
	st := RexStatus{Config: cfg, Lua: filepath.Join(filepath.Dir(cfg), "tuios.lua")}
	state, version, _, err := rexLuaState(st.Lua)
	if err != nil {
		return st, err
	}
	st.LuaState, st.LuaVersion = state, version
	init, err := readOptional(cfg)
	if err != nil {
		return st, err
	}
	st.Line = rexLine(init)
	if rex == nil {
		st.LoadedNote = "rex is not on PATH"
		return st, nil
	}
	out, err := rex("actions")
	if err != nil {
		st.LoadedNote = "rex actions failed" + rexErr(err)
		return st, nil
	}
	st.Loaded = strings.Contains(out, "tuios_check")
	if st.Loaded {
		st.Check, st.CheckNote = RexRunCheck(rex, false)
	}
	return st, nil
}

// RexRunCheck runs tuios_check inside Rex and reads its answer. The note says
// why there is none. fix runs it with fix=true for the first Rex app that
// is connected, since only an app can set its own Startup command.
func RexRunCheck(rex RexRunner, fix bool) (*RexCheck, string) {
	args := []string{"do"}
	if fix {
		if id := rexAppClient(rex); id != "" {
			args = append(args, "-C", id)
		}
		args = append(args, "tuios_check", "fix=true")
	} else {
		args = append(args, "tuios_check")
	}
	out, err := rex(args...)
	if err != nil {
		if strings.Contains(err.Error(), "no sessions") {
			return nil, "Rex has no session open, so tuios_check could not run yet. Open one and run tuios: Check the Rex Integration from the palette."
		}
		return nil, "tuios_check did not run in Rex" + rexErr(err)
	}
	i := strings.Index(out, "{")
	if i < 0 {
		return nil, "tuios_check gave no answer: " + oneLine(out)
	}
	var c RexCheck
	if err := jsonx.Unmarshal([]byte(out[i:]), &c); err != nil {
		return nil, "tuios_check gave an answer tuios cannot read: " + oneLine(out)
	}
	return &c, ""
}

func rexAppClient(rex RexRunner) string {
	out, err := rex("api", "call", "client.list")
	i := strings.Index(out, "{")
	if err != nil || i < 0 {
		return ""
	}
	var list struct {
		Clients []struct {
			ID   string `json:"client_id"`
			Info struct {
				Kind string `json:"kind"`
			} `json:"info"`
		} `json:"clients"`
	}
	if jsonx.Unmarshal([]byte(out[i:]), &list) != nil {
		return ""
	}
	for _, c := range list.Clients {
		if c.ID != "" && c.Info.Kind != "" && c.Info.Kind != "cli" {
			return c.ID
		}
	}
	return ""
}

func rexErr(err error) string {
	if err == nil {
		return ""
	}
	return ": " + oneLine(err.Error())
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
