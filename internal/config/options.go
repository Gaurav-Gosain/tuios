package config

import (
	"bytes"
	"compress/bzip2"
	_ "embed"
	"errors"
	"io"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// Option describes one settable configuration path.
//
// The registry below is what lets a caller outside the process discover and
// change a setting. Before it, a runtime set-config knew six hardcoded paths,
// so the sidebar, the dock and everything else in the file were reachable only
// by editing the file and reloading.
type Option struct {
	Path        string   `json:"path"`                 // dotted toml path, e.g. "appearance.sidebar.position"
	Type        string   `json:"type"`                 // bool, int or string
	Section     string   `json:"section"`              // grouping for display
	Description string   `json:"description"`          // one line
	Accepted    []string `json:"accepted,omitempty"`   // closed value set, when there is one
	Default     string   `json:"default"`              // derived from DefaultConfig at init; write it only for a field DefaultConfig leaves unset
	Min         int      `json:"min,omitempty"`        // int options only
	Max         int      `json:"max,omitempty"`        // int options only, and only when a range is enforced
	Deprecated  string   `json:"deprecated,omitempty"` // why it is deprecated and what replaced it
	// Color marks a string option whose value is a colour literal. The type
	// stays string because that is what the field holds and what crosses the
	// protocol; this says what the string means, which is what lets the settings
	// panel offer a colour picker instead of a text field and what makes an
	// unparseable colour an error at the CLI rather than a broken border later.
	//
	// A colour option with Accepted set takes either one of those keywords or a
	// literal, which is the scrollbar tint's shape.
	Color bool `json:"color,omitempty"`
	// Theme marks the string option whose value is a registered theme id. Like
	// Color it says what the string means rather than what it is, and for the
	// same reason: the set is open (a user's own theme file joins it) and far
	// too long to publish as Accepted, so neither a closed set nor no check at
	// all is right. Without it a misspelled theme was recorded, reported as
	// applied, and drew the palette it already had.
	Theme bool `json:"theme,omitempty"`
	// GlyphSet marks the string option whose value is a glyph set id. Like
	// Theme it names an open set kept in a directory of its own, so neither an
	// Accepted list nor no check at all is right, and for the same reason:
	// without it a misspelled set is recorded, reported as applied, and draws
	// the glyphs it already had.
	GlyphSet bool `json:"glyph_set,omitempty"`
	// Percent marks an int option whose value is a share of something, with
	// Min and Max as the real ends of its travel rather than as a guard against
	// a silly number. Like Color and Theme it says what the value means rather
	// than what it is, and it is what earns the option a gauge on the settings
	// panel and a % after its number.
	//
	// The line it draws is between a proportion and a count. Both are ints with
	// a Max, but a gauge on a count says nothing: notifications.duration allows
	// up to an hour, so the usual two seconds would draw an empty bar, and
	// appearance.scrollback_lines allows a million, so ten thousand would too.
	// A proportion is the case
	// where the far end is a place you would actually put the value, which is
	// the only case where seeing how far along it sits tells you anything.
	Percent bool `json:"percent,omitempty"`
	// Follows names the option whose value this one takes while it is unset.
	// Such an option takes the empty string as a value, which clears it, so
	// it can go back to following once it has been set.
	Follows string `json:"follows,omitempty"`
	// DefaultClears marks a string option whose Default is a word rather than
	// a value. Writing that word clears the field back to unset, and an unset
	// field reads back as it. It is for an option where the empty string is a
	// value of its own: an empty mode icon hides the icon, so the empty string
	// cannot also be the way back to the built-in.
	DefaultClears bool `json:"default_clears,omitempty"`
	// Icon marks a string option whose value is drawn in the dock as an icon.
	// A value with a control character, or wider than DockModeIconMaxWidth
	// cells, is refused, because it would break the dock row's layout.
	Icon bool `json:"icon,omitempty"`
	// BoxSize marks a string option whose value is a size in cells (60) or
	// percent (80%), read by ParseBoxSize. An empty value means the default.
	BoxSize bool `json:"box_size,omitempty"`
	// Auto marks an int option that also takes the word "auto". Its config
	// field is a string type, such as FPSLimit, that can hold either.
	Auto bool `json:"auto,omitempty"`
	// Fallback is the word a load warning gives for what a value outside
	// Accepted is read as. Empty means "default".
	// Zero says what 0 in the file means for an int option: a value
	// (ZeroIsValue, the default) or "not set" (ZeroIsDefault), which reads as
	// the option's default.
	Zero ZeroRule `json:"-"`
	// Flag is the name of the CLI flag that sets this option for one run of
	// tuios, tuios ssh and tuios-web, such as "border-style". Empty means no
	// flag. The flag takes its type, help and check from this entry.
	Flag string `json:"-"`
	// Env is the environment variable that sets this option for the
	// process, such as "TUIOS_PR_POLL_SECONDS". Empty means none. A set
	// variable is laid over the file by WithEnv, so it wins over the file.
	Env      string `json:"env,omitempty"`
	Fallback string `json:"-"`
	// Unit is what an int option's number counts, such as "ms", "s",
	// "cells" or "MiB", shown after the value on the settings page and in
	// list-options. An entry whose path ends in a unit (_ms, _seconds,
	// _hours, _mb ...) gets it from the path when it names none, and a
	// Percent option gets "%". Empty means a plain count.
	Unit string `json:"unit,omitempty"`
	// Normalize is what the option's reader does to a value before it
	// compares it with Accepted, such as trimming spaces or folding case. The
	// load check does the same, so it warns only about a value the reader
	// does not take. Nil compares the value as written.
	Normalize func(string) string `json:"-"`
	// Check rejects a value of an open string option that does not parse,
	// such as a duration or a field list, at set time rather than as a
	// warning on the next load. Nil checks nothing beyond the rest.
	Check func(string) error `json:"-"`
}

// UnsetText is how a reader is told an option is unset and what it follows,
// for an option with Follows. Empty for any other option.
func (o Option) UnsetText() string {
	if o.Follows == "" {
		return ""
	}
	return "(follows " + o.Follows + ")"
}

// The three types an option can carry. A config value crosses the protocol as a
// string, so these say how to parse it back.
const (
	OptionBool   = "bool"
	OptionInt    = "int"
	OptionString = "string"
)

// The enum sets shared by the registry, the validator and the settings page,
// so one spelling serves all three.
var (
	DockbarPositions     = []string{"bottom", "top", "hidden"}
	SidebarPositions     = []string{"left", "right", "hidden"}
	WhichKeyPositions    = []string{"bottom-right", "bottom-left", "top-right", "top-left", "center"}
	WindowTitlePositions = []string{"bottom", "top", "hidden"}
	// DockPrefixIndicators are where an armed leader shows: on the dock's
	// mode pill, or on the floating badge it had before the pill could.
	DockPrefixIndicators = []string{"pill", "badge"}
	// DockModePills are what the mode pill shows while tiling is on: the
	// tiling icon, or the icon of the input mode (terminal or window).
	DockModePills = []string{"tiling", "input"}
	// WindowModeIndicators are what can show window mode beside the dock's
	// mode pill. See Settings.WindowModeIndicator.
	WindowModeIndicators = []string{"bar", "border", "tint"}
	// WindowTitleStyles are the shapes of a pane's title: pill has rounded
	// caps on a fill, tab is the fill alone, plain is the text on the line.
	WindowTitleStyles = []string{"pill", "tab", "plain"}
	// WindowTitleAligns are where the title sits on its row. auto is the end
	// away from the window buttons on the top row, and the middle on the
	// bottom row.
	WindowTitleAligns = []string{"auto", "left", "center", "right"}
)

// The shipped edges for the dock, the rail and the window title. Named because
// DefaultConfig, DefaultSettings, the registry and the typo fallback in
// ApplyAppearanceConfig all have to agree on them. v0.8.0 moved all three: the
// dock and the title were at the bottom and the rail on the left before it.
const (
	DefaultDockbarPosition     = "top"
	DefaultSidebarPosition     = "right"
	DefaultWindowTitlePosition = "top"
	DefaultDockPrefixIndicator = "pill"
	DefaultDockModePill        = "tiling"
	DefaultWindowModeIndicator = "bar"
	// DefaultBorderGradientAngle runs the gradient from the top left corner
	// to the bottom right one.
	DefaultBorderGradientAngle = 45
	DefaultWindowTitleStyle    = "pill"
	DefaultWindowTitleAlign    = "auto"
)

//go:generate go run ./gen_options.go

//go:embed options_specs.json.bz2
var optionSpecsArchive []byte

var optionSpecsDecoded atomic.Bool

type packedOption struct {
	Option
	Zero     ZeroRule `json:"zero,omitempty"`
	Flag     string   `json:"flag,omitempty"`
	Fallback string   `json:"fallback,omitempty"`
}

var optionFlagList = [...]Option{
	{Path: "appearance.border_style", Type: OptionString, Flag: "border-style"},
	{Path: "appearance.confirm_quit", Type: OptionBool, Flag: "confirm-quit"},
	{Path: "appearance.dockbar_position", Type: OptionString, Flag: "dockbar-position"},
	{Path: "appearance.hide_clock", Type: OptionBool, Flag: "hide-clock"},
	{Path: "appearance.hide_scrollbar", Type: OptionBool, Flag: "hide-scrollbar"},
	{Path: "appearance.hide_window_buttons", Type: OptionBool, Flag: "hide-window-buttons"},
	{Path: "appearance.scrollback_lines", Type: OptionInt, Flag: "scrollback-lines"},
	{Path: "appearance.shared_borders", Type: OptionBool, Flag: "shared-borders"},
	{Path: "appearance.show_clock", Type: OptionBool, Flag: "show-clock"},
	{Path: "appearance.show_cpu", Type: OptionBool, Flag: "show-cpu"},
	{Path: "appearance.show_ram", Type: OptionBool, Flag: "show-ram"},
	{Path: "appearance.window_button_position", Type: OptionString, Flag: "window-button-position"},
	{Path: "appearance.window_button_style", Type: OptionString, Flag: "window-button-style"},
	{Path: "appearance.window_title_position", Type: OptionString, Flag: "window-title-position"},
	{Path: "appearance.zoom_max_width", Type: OptionInt, Flag: "zoom-max-width"},
}

var optionEnvList = [...]struct{ path, env string }{
	{"daemon.agent_autodetect", "TUIOS_AGENT_AUTODETECT"},
	{"daemon.agent_detect_seconds", "TUIOS_AGENT_DETECT_SECONDS"},
	{"daemon.agent_stall_seconds", "TUIOS_AGENT_STALL_SECONDS"},
	{"daemon.subagent_fade_seconds", "TUIOS_SUBAGENT_FADE_SECONDS"},
	{"daemon.cleanup_seconds", "TUIOS_CLEANUP_SECONDS"},
	{"daemon.pr_poll_seconds", "TUIOS_PR_POLL_SECONDS"},
	{"daemon.transfer_keep_seconds", "TUIOS_TRANSFER_KEEP_SECONDS"},
	{"daemon.dispatch_ready_seconds", "TUIOS_DISPATCH_READY_SECONDS"},
}

var (
	optionSpecsOnce sync.Once
	optionSpecsList []Option
)

func optionSpecsLoaded() []Option {
	optionSpecsOnce.Do(func() {
		optionSpecsDecoded.Store(true)
		raw, err := io.ReadAll(bzip2.NewReader(bytes.NewReader(optionSpecsArchive)))
		if err != nil {
			panic("config: read option specs: " + err.Error())
		}
		var packed []packedOption
		if err := jsonx.Unmarshal(raw, &packed); err != nil {
			panic("config: decode option specs: " + err.Error())
		}
		out := make([]Option, len(packed))
		for idx, p := range packed {
			o := p.Option
			o.Zero = p.Zero
			o.Flag = p.Flag
			o.Fallback = p.Fallback
			switch o.Path {
			case "appearance.drop_preview_delay":
				o.Check = checkDropPreviewDelay
			case "appearance.sidebar.agent_rest_fold":
				o.Check = checkAgentRestFold
			case "appearance.sidebar.done_hold":
				o.Check = checkDoneHold
			case "appearance.sidebar.subagent_fields":
				o.Check = CheckSubagentFields
			case "appearance.sidebar.subagent_hide_finished":
				o.Check = CheckSubagentHide
			case "daemon.pane_log_dir":
				o.Check = CheckPaneLogDir
			case "worktree.path":
				o.Check = worktree.ValidatePathTemplate
			case "agents.view_list", "agents.map_layout", "agents.mermaid", "agents.askpass", "agents.name_hint",
				"agents.card_preview", "panes.navigator_layout", "review.focus", "review.scope":
				o.Normalize = trimLower
			case "notifications.agent.sound_mode":
				o.Normalize = strings.TrimSpace
			}
			out[idx] = o
		}
		optionSpecsList = out
	})
	return optionSpecsList
}

var (
	optionIndexOnce sync.Once
	optionIndexMap  map[string]int
)

func optionIndex() map[string]int {
	optionIndexOnce.Do(func() {
		specs := optionSpecsLoaded()
		deriveOptionDefaults(specs, DefaultConfig())
		byPath := make(map[string]int, len(specs))
		for i := range specs {
			byPath[specs[i].Path] = i
		}
		optionIndexMap = byPath
	})
	return optionIndexMap
}

func deriveOptionDefaults(specs []Option, defaults *UserConfig) {
	for i := range specs {
		if specs[i].Unit == "" {
			specs[i].Unit = unitFromPath(specs[i])
		}
		field, ok := resolveOptionField(defaults, specs[i].Path)
		if !ok {
			continue
		}
		if text, set, ok := optionFieldText(field, specs[i]); ok && set {
			specs[i].Default = text
		}
	}
}

var pathUnits = []struct{ suffix, unit string }{
	{"_ms", "ms"}, {"_seconds", "s"}, {"_minutes", "min"}, {"_hours", "h"},
	{"_days", "days"}, {"_mb", "MiB"}, {"_kb", "KiB"}, {"_lines", "lines"},
	{"_cells", "cells"},
}

func unitFromPath(o Option) string {
	if o.Type != OptionInt {
		return ""
	}
	if o.Percent {
		return "%"
	}
	for _, pu := range pathUnits {
		if strings.HasSuffix(o.Path, pu.suffix) {
			return pu.unit
		}
	}
	return ""
}

// WithUnit is text, an int option's value, followed by its unit: "2000 ms",
// "45%", "1 cell". text is returned as it is when the option has no unit or text is not
// a number, such as "auto".
func (o Option) WithUnit(text string) string {
	if o.Unit == "" {
		return text
	}
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return text
	}
	unit := o.Unit
	switch {
	case unit == "%":
		return text + "%"
	case (n == 1 || n == -1) && len(unit) > 2 && strings.HasSuffix(unit, "s"):
		unit = strings.TrimSuffix(unit, "s")
	}
	return text + " " + unit
}

var (
	optionsSortedOnce sync.Once
	optionsSortedList []Option
)

// Options returns every settable option, sorted by path.
func Options() []Option {
	optionsSortedOnce.Do(func() {
		optionIndex()
		out := slices.Clone(optionSpecsLoaded())
		sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		optionsSortedList = out
	})
	return slices.Clone(optionsSortedList)
}

// LookupOption returns the option a dotted path names.
//
//go:noinline
func LookupOption(path string) (Option, bool) {
	i, ok := optionIndex()[path]
	if !ok {
		return Option{}, false
	}
	return optionSpecsList[i], true
}

// OptionFlags returns the options that have a CLI flag, sorted by flag name.
// It reads the registry without filling the derived defaults (see
// optionIndex), because every run of tuios registers the flags, and most runs
// read no option: Default is left out of the result for that reason.
func OptionFlags() []Option {
	out := make([]Option, len(optionFlagList))
	copy(out, optionFlagList[:])
	return out
}

// OptionPaths returns every path, sorted, for a did-you-mean hint on a typo.
func OptionPaths() []string {
	optionIndex()
	specs := optionSpecsLoaded()
	paths := make([]string, 0, len(specs))
	for _, opt := range specs {
		paths = append(paths, opt.Path)
	}
	slices.Sort(paths)
	return paths
}

func (o Option) checkValue(value string) error {
	if o.Color {
		if value == "" || slices.Contains(o.Accepted, value) || theme.IsColor(value) {
			return nil
		}
		return errfmt.Errorf("%s: %s. Use an empty value to unset it", o.Path, ColourProblem(value, o.Accepted...))
	}
	if o.Theme && !theme.Exists(value) {
		return errfmt.Errorf("%s: no theme named %q. Call list-themes to see the themes, "+
			"or write %s.json in the themes folder first", o.Path, value, value)
	}
	if o.GlyphSet && !theme.GlyphSetExists(value) {
		return errfmt.Errorf("%s: no glyph set named %q. Call list-glyphs to see the glyph sets, "+
			"or write %s.json in the glyphs folder first", o.Path, value, value)
	}
	if o.Icon && value != o.Default && !DockModeIconUsable(value) {
		return errfmt.Errorf("%s: %q is not a usable icon. Use at most %d cells and no control characters",
			o.Path, value, DockModeIconMaxWidth)
	}
	if o.BoxSize && strings.TrimSpace(value) != "" {
		if _, _, err := ParseBoxSize(value); err != nil {
			return errfmt.Errorf("%s: %w", o.Path, err)
		}
	}
	if len(o.Accepted) > 0 && !slices.Contains(o.Accepted, value) {
		return errfmt.Errorf("%s: %q is not one of %s", o.Path, value, strings.Join(o.Accepted, ", "))
	}
	if o.Check != nil {
		if err := o.Check(value); err != nil {
			return errfmt.Errorf("%s: %w", o.Path, err)
		}
	}
	return nil
}

// SetOptionValue validates value against the option's type and accepted set,
// then writes it to cfg.
func SetOptionValue(cfg *UserConfig, path, value string) error {
	opt, ok := LookupOption(path)
	if !ok {
		if msg, retired := RetiredOption(path); retired {
			return errors.New(msg)
		}
		return errfmt.Errorf("unknown config option %q", path)
	}
	if err := opt.checkValue(value); err != nil {
		return err
	}
	field, ok := resolveOptionField(cfg, path)
	if !ok {
		return errfmt.Errorf("unknown config option %q", path)
	}
	if opt.Follows != "" && strings.TrimSpace(value) == "" && field.Kind() == reflect.Pointer {
		field.SetZero()
		return nil
	}

	if opt.DefaultClears && strings.TrimSpace(value) == opt.Default && field.Kind() == reflect.Pointer {
		field.SetZero()
		return nil
	}

	switch opt.Type {
	case OptionBool:
		parsed, err := parseOptionBool(value)
		if err != nil {
			return errfmt.Errorf("%s: %w", path, err)
		}
		if optionKind(field) != reflect.Bool {
			return errfmt.Errorf("%s: registry says bool, config field is %s", path, optionKind(field))
		}
		optionTarget(field).SetBool(parsed)
	case OptionInt:
		if opt.Auto && strings.EqualFold(strings.TrimSpace(value), FPSAuto) {
			if optionKind(field) != reflect.String {
				return errfmt.Errorf("%s: registry says int or auto, config field is %s", path, optionKind(field))
			}
			optionTarget(field).SetString(FPSAuto)
			return nil
		}
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			if opt.Auto {
				return errfmt.Errorf("%s: %q is not a whole number or auto", path, value)
			}
			return errfmt.Errorf("%s: %q is not a whole number", path, value)
		}
		if opt.Max > 0 && (parsed < opt.Min || parsed > opt.Max) {
			return errfmt.Errorf("%s: %d is outside %d..%d", path, parsed, opt.Min, opt.Max)
		}
		if opt.Auto && optionKind(field) == reflect.String {
			stored := ""
			if parsed != 0 {
				stored = strconv.Itoa(parsed)
			}
			optionTarget(field).SetString(stored)
			return nil
		}
		if optionKind(field) != reflect.Int {
			return errfmt.Errorf("%s: registry says int, config field is %s", path, optionKind(field))
		}
		optionTarget(field).SetInt(int64(parsed))
	case OptionString:
		if optionKind(field) != reflect.String {
			return errfmt.Errorf("%s: registry says string, config field is %s", path, optionKind(field))
		}
		optionTarget(field).SetString(value)
	default:
		return errfmt.Errorf("%s: registry carries no type", path)
	}
	return nil
}

// GetOptionValue reads the current value of a path as a string. A field that
// is unset (a nil pointer, or an empty auto-or-int field) reads back as the
// option's default, since that is what the app will act on. ok is false only
// for a path the registry does not carry.
func GetOptionValue(cfg *UserConfig, path string) (string, bool) {
	opt, ok := LookupOption(path)
	if !ok {
		return "", false
	}
	field, ok := resolveOptionField(cfg, path)
	if !ok {
		return "", false
	}
	text, set, ok := optionFieldText(field, opt)
	if !ok {
		return "", false
	}
	if !set {
		return opt.Default, true
	}
	return text, true
}

func optionFieldText(field reflect.Value, opt Option) (text string, set, ok bool) {
	if field.Kind() == reflect.Pointer {
		if field.IsNil() {
			return "", false, true
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(field.Bool()), true, true
	case reflect.Int:
		return strconv.FormatInt(field.Int(), 10), true, true
	case reflect.String:
		if opt.Auto {
			v := strings.TrimSpace(field.String())
			if v == "" {
				return "", false, true
			}
			if strings.EqualFold(v, FPSAuto) {
				return FPSAuto, true, true
			}
			return v, true, true
		}
		return field.String(), true, true
	default:
		return "", false, false
	}
}

func resolveOptionField(cfg *UserConfig, path string) (reflect.Value, bool) {
	if cfg == nil || path == "" {
		return reflect.Value{}, false
	}
	value := reflect.ValueOf(cfg).Elem()
	for segment := range strings.SplitSeq(path, ".") {
		if value.Kind() != reflect.Struct {
			return reflect.Value{}, false
		}
		field, ok := fieldByTOMLName(value, segment)
		if !ok {
			return reflect.Value{}, false
		}
		value = field
	}
	return value, true
}

func fieldByTOMLName(value reflect.Value, name string) (reflect.Value, bool) {
	i, ok := tomlFieldIndex(value.Type())[name]
	if !ok {
		return reflect.Value{}, false
	}
	return value.Field(i), true
}

var tomlFieldIndexes sync.Map

func tomlFieldIndex(structType reflect.Type) map[string]int {
	if m, ok := tomlFieldIndexes.Load(structType); ok {
		return m.(map[string]int)
	}
	m := make(map[string]int, structType.NumField())
	for i := range structType.NumField() {
		if name := tomlFieldName(structType.Field(i)); name != "" {
			if _, dup := m[name]; !dup {
				m[name] = i
			}
		}
	}
	tomlFieldIndexes.Store(structType, m)
	return m
}

func tomlFieldName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
	return name
}

func optionKind(field reflect.Value) reflect.Kind {
	fieldType := field.Type()
	if fieldType.Kind() == reflect.Pointer {
		fieldType = fieldType.Elem()
	}
	return fieldType.Kind()
}

func optionTarget(field reflect.Value) reflect.Value {
	if field.Kind() != reflect.Pointer {
		return field
	}
	fresh := reflect.New(field.Type().Elem())
	field.Set(fresh)
	return fresh.Elem()
}

var optionBoolWords = map[string]bool{
	"true": true, "on": true, "1": true, "yes": true, "enabled": true,
	"false": false, "off": false, "0": false, "no": false, "disabled": false,
}

func parseOptionBool(value string) (bool, error) {
	parsed, ok := optionBoolWords[strings.ToLower(strings.TrimSpace(value))]
	if !ok {
		return false, errfmt.Errorf("%q is not a true or false value", value)
	}
	return parsed, nil
}

// ZeroRule is what 0 means for an int option. See Option.Zero.
type ZeroRule uint8

const (
	// ZeroIsValue: 0 is a value like any other, such as a gap of 0.
	ZeroIsValue ZeroRule = iota
	// ZeroIsDefault: 0 is what an option the file leaves out holds, so it
	// reads as the default, such as a master ratio of 0.
	ZeroIsDefault
)

func trimLower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
