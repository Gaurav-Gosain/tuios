package config

import (
	"bytes"
	_ "embed"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
	"github.com/pelletier/go-toml/v2"
)

// PresetTuios is the preset of the tuios defaults themselves.
const PresetTuios = "tuios"

//go:generate go run ../tarpack/gen.go presets.tar.gz presets/*.toml

//go:embed presets.tar.gz
var presetsArchive []byte

var (
	presetsOnce sync.Once
	presetsMap  map[string][]byte
)

func presetData() map[string][]byte {
	presetsOnce.Do(func() {
		files, err := tarpack.Unpack(presetsArchive)
		if err != nil {
			panic("config: unpack presets archive: " + err.Error())
		}
		presetsMap = files
	})
	return presetsMap
}

// PresetAbout is what a preset says about itself, for the cheat sheet and the
// preset picker. It is not config.
type PresetAbout struct {
	Name    string   `toml:"name"`
	Summary string   `toml:"summary"`
	Direct  bool     `toml:"direct"`
	Samples []string `toml:"samples"`
	Model   string   `toml:"model"`
	Same    []string `toml:"same"`
	Missing []string `toml:"missing"`
	Notes   []string `toml:"notes"`
}

type keybindPreset struct {
	LeaderKey       string              `toml:"leader_key"`
	LeaderTwice     string              `toml:"leader_twice"`
	Repeat          []string            `toml:"repeat"`
	Lock            *bool               `toml:"lock"`
	About           PresetAbout         `toml:"about"`
	PrefixMode      map[string][]string `toml:"prefix_mode"`
	TerminalMode    map[string][]string `toml:"terminal_mode"`
	TuiosPrefix     map[string][]string `toml:"tuios_prefix"`
	WindowPrefix    map[string][]string `toml:"window_prefix"`
	WorkspacePrefix map[string][]string `toml:"workspace_prefix"`
}

// Presets lists the preset names, tuios first.
func Presets() []string {
	files := presetData()
	names := []string{PresetTuios}
	for p := range files {
		base := strings.TrimPrefix(p, "presets/")
		names = append(names, strings.TrimSuffix(base, ".toml"))
	}
	rank := func(n string) int {
		if i := slices.Index([]string{PresetTuios, "tmux", "screen", "zellij"}, n); i >= 0 {
			return i
		}
		return 99
	}
	rest := names[1:]
	sort.SliceStable(rest, func(i, j int) bool {
		ri, rj := rank(rest[i]), rank(rest[j])
		if ri != rj {
			return ri < rj
		}
		return rest[i] < rest[j]
	})
	return names
}

func loadPreset(name string) (*keybindPreset, error) {
	data, ok := presetData()["presets/"+name+".toml"]
	if !ok {
		return nil, errfmt.Errorf("%q is not a keybind preset. Use one of: %s", name, strings.Join(Presets(), ", "))
	}
	var p keybindPreset
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, errfmt.Errorf("keybind preset %s: %w", name, err)
	}
	return &p, nil
}

// PresetInfo is what a preset says about itself. The tuios preset has a name
// and a summary only.
func PresetInfo(name string) (PresetAbout, error) {
	if name == "" || name == PresetTuios {
		return PresetAbout{Name: PresetTuios, Summary: "the tuios keys", Samples: []string{"n", "t", "w"}}, nil
	}
	p, err := loadPreset(name)
	if err != nil {
		return PresetAbout{}, err
	}
	return p.About, nil
}

// PresetSource returns a preset file as tuios ships it, for tuios keybinds
// preset show.
func PresetSource(name string) ([]byte, error) {
	if name == "" || name == PresetTuios {
		return nil, errfmt.Errorf("the tuios preset is the defaults themselves. Run tuios keybinds list")
	}
	if _, err := loadPreset(name); err != nil {
		return nil, err
	}
	return slices.Clone(presetData()["presets/"+name+".toml"]), nil
}

func applyPreset(kb *KeybindingsConfig, name string) error {
	if name == "" || name == PresetTuios {
		return nil
	}
	p, err := loadPreset(name)
	if err != nil {
		return err
	}
	if p.LeaderKey != "" {
		kb.LeaderKey = p.LeaderKey
	}
	if p.Repeat != nil {
		kb.Repeat = slices.Clone(p.Repeat)
	}
	if p.LeaderTwice != "" {
		kb.LeaderTwice = p.LeaderTwice
	}
	if p.Lock != nil {
		lock := *p.Lock
		kb.Lock = &lock
	}
	kb.PrefixMode = overlayPresetSection(kb.PrefixMode, p.PrefixMode)
	kb.TerminalMode = overlayPresetSection(kb.TerminalMode, p.TerminalMode)
	kb.TuiosPrefix = overlayPresetSection(kb.TuiosPrefix, p.TuiosPrefix)
	kb.WindowPrefix = overlayPresetSection(kb.WindowPrefix, p.WindowPrefix)
	kb.WorkspacePrefix = overlayPresetSection(kb.WorkspacePrefix, p.WorkspacePrefix)
	return nil
}

func overlayPresetSection(defaults, preset map[string][]string) map[string][]string {
	out := maps.Clone(defaults)
	if out == nil {
		out = map[string][]string{}
	}
	for action, keys := range preset {
		out[action] = slices.Clone(keys)
	}
	return out
}

// DefaultKeybindingsFor is the default keybindings under a preset: what
// fillMissingKeybinds fills a config from, and what a reset goes back to.
func DefaultKeybindingsFor(preset string) KeybindingsConfig {
	kb := DefaultConfig().Keybindings
	_ = applyPreset(&kb, preset)
	return kb
}

// CheatSheetLine is one line of a preset's cheat sheet: the keys to press and
// what they do.
type CheatSheetLine struct {
	Keys string `json:"keys"`
	Does string `json:"does"`
}

// CheatSheet is a preset in three groups: the keys that do what they do in the
// other multiplexer, the tuios keys the preset moved and where to, and what
// the other multiplexer has that tuios does not.
type CheatSheet struct {
	Preset  string           `json:"preset"`
	Model   string           `json:"model,omitempty"`
	Same    []CheatSheetLine `json:"same"`
	Moved   []CheatSheetLine `json:"moved"`
	Missing []string         `json:"missing"`
	Notes   []string         `json:"notes,omitempty"`
}

// PresetCheatSheet builds a preset's cheat sheet from its file and the keymap
// it gives, so the sheet cannot name a key the preset does not bind.
func PresetCheatSheet(name string) (CheatSheet, error) {
	p, err := loadPreset(name)
	if err != nil {
		return CheatSheet{}, err
	}
	kb := DefaultKeybindingsFor(name)
	leader := kb.LeaderKey
	describe := func(action string) string {
		if d := ActionDescriptions()[action]; d != "" {
			return d
		}
		return action
	}
	sheet := CheatSheet{Preset: name, Model: p.About.Model, Missing: p.About.Missing, Notes: p.About.Notes}

	defaults := DefaultConfig().Keybindings
	for action, keys := range p.TerminalMode {
		for _, key := range keys {
			if !slices.Contains(defaults.TerminalMode[action], key) {
				sheet.Same = append(sheet.Same, CheatSheetLine{Keys: key, Does: describe(action)})
			}
		}
	}
	same := slices.Clone(p.About.Same)
	for action, keys := range p.PrefixMode {
		if len(keys) > 0 && action != "prefix_tuios" {
			same = append(same, action)
		}
	}
	slices.Sort(same)
	for _, action := range slices.Compact(same) {
		if keys := kb.PrefixMode[action]; len(keys) > 0 {
			sheet.Same = append(sheet.Same, CheatSheetLine{Keys: leader + " " + strings.Join(keys, " or "), Does: describe(action)})
		}
	}
	for _, sub := range []struct {
		gate    string
		preset  map[string][]string
		resolve map[string][]string
	}{
		{"prefix_window", p.WindowPrefix, kb.WindowPrefix},
		{"prefix_workspace", p.WorkspacePrefix, kb.WorkspacePrefix},
	} {
		gate := kb.PrefixMode[sub.gate]
		if len(gate) == 0 {
			continue
		}
		actionKeys := make([]string, 0, len(sub.preset))
		for k := range sub.preset {
			actionKeys = append(actionKeys, k)
		}
		slices.Sort(actionKeys)
		for _, action := range actionKeys {
			if keys := sub.resolve[action]; len(keys) > 0 {
				sheet.Same = append(sheet.Same, CheatSheetLine{
					Keys: leader + " " + gate[0] + " " + strings.Join(keys, " or "),
					Does: describe(action),
				})
			}
		}
	}
	menu := leader + " " + strings.Join(kb.PrefixMode["prefix_tuios"], " or ")
	tuios := defaults.PrefixMode
	moved := make([]string, 0, len(p.TuiosPrefix))
	for k := range p.TuiosPrefix {
		moved = append(moved, k)
	}
	slices.Sort(moved)
	for _, action := range moved {
		keys := kb.TuiosPrefix[action]
		if len(keys) == 0 {
			continue
		}
		line := CheatSheetLine{Keys: menu + " " + strings.Join(keys, " or "), Does: describe(action)}
		if was := tuios[action]; len(was) > 0 && !slices.Contains(keys, was[0]) {
			line.Does += " (was " + DefaultLeaderKey + " " + was[0] + ")"
		}
		sheet.Moved = append(sheet.Moved, line)
	}
	sheet.Same = collapseNumbered(sheet.Same)
	sheet.Moved = collapseNumbered(sheet.Moved)
	return sheet, nil
}

func collapseNumbered(lines []CheatSheetLine) []CheatSheetLine {
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Keys < lines[j].Keys })
	digit := func(s string) (string, byte, bool) {
		if n := len(s); n > 0 && s[n-1] >= '0' && s[n-1] <= '9' && (n == 1 || s[n-2] == ' ' || s[n-2] == '+') {
			return s[:n-1], s[n-1], true
		}
		return "", 0, false
	}
	var out []CheatSheetLine
	for i := 0; i < len(lines); {
		kp, kd, ok := digit(lines[i].Keys)
		dp, dd, ok2 := digit(lines[i].Does)
		j := i + 1
		for ok && ok2 && j < len(lines) {
			kp2, kd2, a := digit(lines[j].Keys)
			dp2, dd2, b := digit(lines[j].Does)
			if !a || !b || kp2 != kp || dp2 != dp || kd2 != dd2 {
				break
			}
			j++
		}
		if j-i >= 3 {
			last := lines[j-1]
			_, lk, _ := digit(last.Keys)
			out = append(out, CheatSheetLine{
				Keys: kp + string(kd) + " to " + string(lk),
				Does: dp + string(dd) + " to " + string(lk),
			})
		} else {
			out = append(out, lines[i:j]...)
		}
		i = j
	}
	return out
}

// The values of keybindings.leader_twice.
const (
	LeaderTwiceSend          = "send"
	LeaderTwiceLastWorkspace = "last_workspace"
)

// LeaderTwiceModes lists the values of keybindings.leader_twice.
var LeaderTwiceModes = []string{LeaderTwiceSend, LeaderTwiceLastWorkspace}
