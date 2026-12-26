package tape

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

type argSpec struct {
	min, max int
	usage    string
	check    func(args []string) (badArg int, err error)
}

const unlimited = -1

var keyRepeat = argSpec{0, 1, "an optional count, as in Down 5", checkEach(checkPositiveInt)}

var argSpecs = func() map[CommandType]argSpec {
	specs := map[CommandType]argSpec{
		CommandTypeNewWindow:      {0, 1, "an optional window name", nil},
		CommandTypeCloseWindow:    {0, 1, "an optional window name", nil},
		CommandTypeMinimizeWindow: {0, 1, "an optional window name", nil},
		CommandTypeRestoreWindow:  {0, 1, "an optional window name", nil},
		CommandTypeFocusWindow:    {1, 1, "a window name or id", nil},
		CommandTypeFocus:          {1, 1, "a window name or id", nil},
		CommandTypeRenameWindow:   {1, 2, `a new name, or the old name and the new one`, nil},

		CommandTypeSplit:          {1, 1, "horizontal, vertical, left, right, up or down", checkEach(checkOneOf("horizontal", "vertical", "h", "v", "left", "right", "up", "down"))},
		CommandTypePreselect:      {1, 1, "left, right, up or down", checkEach(checkOneOf("left", "right", "up", "down"))},
		CommandTypeFocusDirection: {1, 1, "left, right, up or down", checkEach(checkOneOf("left", "right", "up", "down"))},
		CommandTypeArrangePanes: {1, unlimited, "tiled, even-horizontal or even-vertical, then optional window names", func(args []string) (int, error) {
			return 0, checkOneOf("tiled", "even-horizontal", "even-vertical")(args[0])
		}},
		CommandTypeSetMultifocus:     {0, unlimited, "the window names, or none to clear the set", nil},
		CommandTypeSetMasterPosition: {1, 1, "left, right, top, bottom or center", checkEach(checkOneOf("left", "right", "top", "bottom", "center"))},
		CommandTypeSetMasterCount:    {1, 1, "a number of master panes", checkEach(checkPositiveInt)},

		CommandTypeSwitchWS:        {1, 1, "a workspace number", checkEach(checkPositiveInt)},
		CommandTypeMoveToWS:        {1, 1, "a workspace number", checkEach(checkPositiveInt)},
		CommandTypeMoveAndFollowWS: {1, 1, "a workspace number", checkEach(checkPositiveInt)},

		CommandTypeSaveLayout:         {1, 1, "a layout name", nil},
		CommandTypeLoadLayout:         {1, 1, "a layout name", nil},
		CommandTypeSet:                {2, 2, "a config path and a value, as in Set appearance.border_style rounded", nil},
		CommandTypeSetConfig:          {2, 2, "a config path and a value", nil},
		CommandTypeSetTheme:           {1, 1, "a theme name", nil},
		CommandTypeSetDockbarPosition: {1, 1, "top, bottom or hidden", nil},
		CommandTypeSetBorderStyle:     {1, 1, "a border style name", nil},
		CommandTypeShowNotification:   {1, 2, "a message and an optional type: info, success, warning or error", nil},
		CommandTypeOutput: {1, 1, "a file name", func([]string) (int, error) {
			return -1, errfmt.Errorf("tuios does not render tapes to a file, so Output does nothing. Remove the line, or use Screenshot")
		}},
		CommandTypeSource: {1, 1, "a tape file to include", nil},

		CommandTypeAction:  {1, unlimited, "an action name, as in Action toggle_spotlight, then key=value for a user action", checkActionArgs},
		CommandTypePress:   {1, unlimited, `keys, as in Press "ctrl+b q"`, nil},
		CommandTypeRun:     {1, 1, `a command line, as in Run "make test"`, nil},
		CommandTypeWaitFor: {1, unlimited, `a condition, as in WaitFor text "ready" 10s`, checkCondition(CommandTypeWaitFor)},
		CommandTypeExpect:  {1, unlimited, `a condition, as in Expect text "ready"`, checkCondition(CommandTypeExpect)},
	}
	for _, ct := range [...]CommandType{
		CommandTypeEnter, CommandTypeSpace, CommandTypeBackspace,
		CommandTypeDelete, CommandTypeTab, CommandTypeEscape,
		CommandTypeUp, CommandTypeDown, CommandTypeLeft,
		CommandTypeRight, CommandTypeHome, CommandTypeEnd,
	} {
		specs[ct] = keyRepeat
	}
	for _, ct := range [...]CommandType{
		CommandTypeTerminalMode, CommandTypeWindowManagementMode, CommandTypeNextWindow,
		CommandTypePrevWindow, CommandTypeToggleTiling, CommandTypeEnableTiling,
		CommandTypeDisableTiling, CommandTypeSnapLeft, CommandTypeSnapRight,
		CommandTypeSnapFullscreen, CommandTypeRotateSplit, CommandTypeEqualizeSplits,
		CommandTypeToggleZoom, CommandTypeScreenshot, CommandTypeSmartSplit,
		CommandTypeCommandPalette, CommandTypeEnableAnimations, CommandTypeDisableAnimations,
		CommandTypeToggleAnimations, CommandTypeCycleMasterPosition, CommandTypeAddMaster,
		CommandTypeRemoveMaster, CommandTypeSwapWithMaster, CommandTypeFocusMaster,
	} {
		specs[ct] = argSpec{0, 0, "no arguments", nil}
	}
	for _, ct := range [...]CommandType{
		CommandTypeType, CommandTypeSleep, CommandTypeWait, CommandTypeWaitUntilRegex,
		CommandTypeKeyCombo, CommandTypeComment,
	} {
		specs[ct] = argSpec{0, unlimited, "", nil}
	}
	return specs
}()

func checkEach(check func(string) error) func([]string) (int, error) {
	return func(args []string) (int, error) {
		for i, a := range args {
			if err := check(a); err != nil {
				return i, err
			}
		}
		return 0, nil
	}
}

func checkPositiveInt(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return errfmt.Errorf("%q is not a positive whole number", s)
	}
	return nil
}

func checkOneOf(values ...string) func(string) error {
	return func(s string) error {
		for _, v := range values {
			if strings.EqualFold(s, v) {
				return nil
			}
		}
		return errfmt.Errorf("%q is not one of %s", s, strings.Join(values, ", "))
	}
}

func checkActionArgs(args []string) (int, error) {
	if err := checkAction(args[0]); err != nil {
		return 0, err
	}
	for i, a := range args[1:] {
		if !strings.HasPrefix(args[0], config.UserActionPrefix) {
			return i + 1, errfmt.Errorf("only a user action takes arguments, and %s is not one", args[0])
		}
		if k, _, ok := strings.Cut(a, "="); !ok || k == "" {
			return i + 1, errfmt.Errorf("%q is not key=value", a)
		}
	}
	return 0, nil
}

func checkAction(name string) error {
	if IsActionName(name) {
		return nil
	}
	return errfmt.Errorf("%q is not an action. Run 'tuios keybinds list' for the action names", name)
}

// IsActionName reports whether name is a keybinding action a tape may run:
// an entry of the action table, hidden ones included, a
// [[keybindings.command]] entry, or a user action.
func IsActionName(name string) bool {
	if strings.HasPrefix(name, config.CommandActionPrefix) && len(name) > len(config.CommandActionPrefix) {
		return true
	}
	if strings.HasPrefix(name, config.UserActionPrefix) && len(name) > len(config.UserActionPrefix) {
		return true
	}
	_, ok := config.LookupAction(name)
	return ok
}

func checkCondition(ct CommandType) func([]string) (int, error) {
	return func(args []string) (int, error) {
		_, err := ParseCondition(&Command{Type: ct, Args: args})
		return 0, err
	}
}

func checkArgs(cmd *Command) (int, error) {
	spec, ok := argSpecs[cmd.Type]
	if !ok {
		return -1, nil
	}
	n := len(cmd.Args)
	if n < spec.min {
		return -1, errfmt.Errorf("%s needs %s", cmd.Type, spec.usage)
	}
	if spec.max != unlimited && n > spec.max {
		if spec.max == 0 {
			return spec.max, errfmt.Errorf("%s takes no arguments", cmd.Type)
		}
		return spec.max, errfmt.Errorf("%s takes %s, and %q is one too many", cmd.Type, spec.usage, cmd.Args[spec.max])
	}
	if spec.check != nil && n > 0 {
		if i, err := spec.check(cmd.Args); err != nil {
			if strings.HasPrefix(err.Error(), string(cmd.Type)) {
				return i, err
			}
			return i, errfmt.Errorf("%s: %v", cmd.Type, err)
		}
	}
	return -1, nil
}

// Condition is what WaitFor waits for and Expect checks:
//
//	text "pattern" [in "pane"]   the pane's screen matches the regular expression
//	pane "name"                  a pane with this name or id exists
//	gone "name"                  no pane has this name or id
//	focus "name"                 the focused pane has this name or id
//	panes N                      the current workspace has N panes
//	agent "state" [in "pane"]    the pane's agent reports this state
//	workspace N                  workspace N is the one on screen
//	mode terminal|window         tuios is in this mode
//
// Without "in", text and agent read the focused pane. WaitFor takes an
// optional timeout after the condition, as a duration: WaitFor text "ok" 30s.
type Condition struct {
	Kind    string
	Value   string
	Pattern *regexp.Regexp // Kind "text"
	Count   int            // Kind "panes" and "workspace"
	Pane    string         // the pane after "in", empty for the focused one
	Timeout time.Duration  // WaitFor only
}

// DefaultWaitTimeout is how long WaitFor waits when the tape gives no timeout.
const DefaultWaitTimeout = 10 * time.Second

var conditionKinds = map[string]bool{
	"text": true, "agent": true,
	"pane": false, "gone": false, "focus": false, "panes": false, "workspace": false, "mode": false,
}

// ParseCondition reads the condition of a WaitFor or an Expect command.
func ParseCondition(cmd *Command) (Condition, error) {
	var c Condition
	if len(cmd.Args) == 0 {
		return c, errfmt.Errorf("%s needs a condition: text, pane, gone, focus, panes, agent, workspace or mode", cmd.Type)
	}
	c.Kind = strings.ToLower(cmd.Args[0])
	takesPane, ok := conditionKinds[c.Kind]
	if !ok {
		return c, errfmt.Errorf("%q is not a condition. Use text, pane, gone, focus, panes, agent, workspace or mode", cmd.Args[0])
	}
	if cmd.Type == CommandTypeWaitFor {
		c.Timeout = DefaultWaitTimeout
	}
	var values []string
	rest := cmd.Args[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case strings.EqualFold(a, "in") && i+1 < len(rest):
			if !takesPane {
				return c, errfmt.Errorf("%s %s does not take a pane", cmd.Type, c.Kind)
			}
			c.Pane = rest[i+1]
			i++
		case isDuration(a):
			if cmd.Type != CommandTypeWaitFor {
				return c, errfmt.Errorf("%s checks once and takes no timeout. Use WaitFor to wait", cmd.Type)
			}
			d, _ := time.ParseDuration(a)
			if d <= 0 {
				return c, errfmt.Errorf("the timeout %q must be more than zero", a)
			}
			c.Timeout = d
		default:
			values = append(values, a)
		}
	}
	if len(values) != 1 {
		return c, errfmt.Errorf("%s %s needs one value, got %d", cmd.Type, c.Kind, len(values))
	}
	c.Value = values[0]
	switch c.Kind {
	case "text":
		re, err := regexp.Compile(c.Value)
		if err != nil {
			return c, errfmt.Errorf("the pattern %q is not a regular expression: %v", c.Value, err)
		}
		c.Pattern = re
	case "panes", "workspace":
		n, err := strconv.Atoi(c.Value)
		if err != nil || n < 0 {
			return c, errfmt.Errorf("%s %s needs a number, got %q", cmd.Type, c.Kind, c.Value)
		}
		c.Count = n
	case "mode":
		v := strings.ToLower(c.Value)
		if v != "terminal" && v != "window" {
			return c, errfmt.Errorf("%s mode needs terminal or window, got %q", cmd.Type, c.Value)
		}
		c.Value = v
	}
	return c, nil
}

// String spells the condition the way a tape writes it.
func (c Condition) String() string {
	s := c.Kind + " " + strconv.Quote(c.Value)
	if c.Pane != "" {
		s += " in " + strconv.Quote(c.Pane)
	}
	return s
}

func isDuration(s string) bool {
	if s == "" || !isDigit(s[0]) {
		return false
	}
	_, err := time.ParseDuration(s)
	return err == nil
}
