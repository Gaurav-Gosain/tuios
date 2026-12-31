package config

import (
	_ "embed"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// FileKey describes one key of config.toml that only the file and the
// settings page of a client that owns the file can change. Path uses NAME for
// a name the person chooses, such as the name of a host.
type FileKey struct {
	Path        string
	Type        string
	Section     string
	Description string
	Default     string
	Accepted    []string
	// FileOnly keeps the key off the settings page, and says why. Leave it
	// empty for every key a person can safely change on screen.
	FileOnly string
}

// NeedsApply reports whether the daemon reads the key. The daemon puts a
// change that gives a pane or another machine more in force only on tuios
// config apply.
func (k FileKey) NeedsApply() bool {
	switch k.Section {
	case "daemon", "hosts", "agents", "notify", "ssh", "plugins":
		return true
	}
	return false
}

// File key types beyond the scalar ones of the option registry.
const (
	FileKeyList   = "list"
	FileKeyMap    = "map"
	FileKeyTable  = "table"
	FileKeyTables = "tables"
)

func tomlList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func dockLookKey(path string) FileKey {
	k := lookFileKeys()[path]
	desc := strings.TrimSuffix(k.Description, ".") + ". A look can set it."
	typ := k.Type
	if typ == LookList {
		typ = FileKeyList
	}
	return FileKey{Path: path, Type: typ, Section: "dock", Description: desc, Default: k.Default, Accepted: sortx.DeleteFunc(slices.Clone(k.Accepted), func(s string) bool { return s == "" })}
}

//go:embed file_keys.bin.gz
var fileKeysBinGZ []byte

var (
	fileKeysOnce sync.Once
	fileKeysList []FileKey
)

func loadFileKeys() []FileKey {
	fileKeysOnce.Do(func() {
		r := newGZBinReader(fileKeysBinGZ)
		n := int(r.uvarint())
		out := make([]FileKey, n)
		for i := range out {
			if r.byte() != 0 {
				out[i] = dockLookKey(r.str())
				continue
			}
			out[i] = FileKey{
				Path:        r.str(),
				Type:        r.str(),
				Section:     r.str(),
				Description: r.str(),
				Default:     r.str(),
				Accepted:    r.strs(),
				FileOnly:    r.str(),
			}
		}
		fileKeysList = out
	})
	return fileKeysList
}

var fileKeysSkipped = map[string]string{
	"keybindings": "a binding section. See KEYBINDINGS.md",
	"hooks":       "a map of event to commands. See HOOKS.md",
}

// FileKeys returns every file key, with the defaults that DefaultConfig sets.
func FileKeys() []FileKey {
	return slices.Clone(fileKeysWithDefaults())
}

var (
	fileKeysDefaultsOnce sync.Once
	fileKeysDefaultsList []FileKey
)

func fileKeysWithDefaults() []FileKey {
	fileKeysDefaultsOnce.Do(func() {
		def := DefaultConfig()
		out := slices.Clone(loadFileKeys())
		for i, k := range out {
			if v, ok := fileKeyDefault(def, k.Path); ok {
				out[i].Default = v
			}
		}
		fileKeysDefaultsList = out
	})
	return fileKeysDefaultsList
}

var fileKeyPresets = sync.OnceValue(func() map[string]*UserConfig {
	out := make(map[string]*UserConfig)
	for _, name := range Presets() {
		if name == PresetTuios {
			continue
		}
		cfg := &UserConfig{}
		if applyPreset(&cfg.Keybindings, name) == nil {
			out[name] = cfg
		}
	}
	return out
})

func (k FileKey) WithPreset(name string) FileKey {
	if k.Section == "keybindings" && name != "" && name != PresetTuios {
		if cfg := fileKeyPresets()[name]; cfg != nil {
			if v, ok := fileKeyDefault(cfg, k.Path); ok {
				k.Default = v
			}
		}
	}
	return k
}

// IsFileKey reports whether path is a file key, or a key inside a table that
// is one.
func IsFileKey(path string) bool {
	_, ok := LookupFileKey(path)
	return ok
}

// LookupFileKey returns the file key that path names. NAME in a key matches
// any one segment, and a table key matches every path below it.
func LookupFileKey(path string) (FileKey, bool) {
	parts := SplitFileKey(path)
	for _, k := range loadFileKeys() {
		kp := strings.Split(k.Path, ".")
		if len(parts) < len(kp) || (!k.IsTable() && len(parts) != len(kp)) {
			continue
		}
		if slices.EqualFunc(kp, parts[:len(kp)], func(a, b string) bool { return a == "NAME" || a == b }) {
			return k, true
		}
	}
	return FileKey{}, false
}

// IsTable reports whether the key holds a table, a list of tables or a map.
func (k FileKey) IsTable() bool {
	return k.Type == FileKeyTable || k.Type == FileKeyTables || k.Type == FileKeyMap
}

func fileKeyDefault(cfg *UserConfig, path string) (string, bool) {
	if strings.Contains(path, "NAME") {
		return "", false
	}
	v := reflect.ValueOf(cfg).Elem()
	for _, seg := range SplitFileKey(path) {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return "", false
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			return "", false
		}
		f, ok := fieldByTOMLNameDeep(v, seg)
		if !ok {
			return "", false
		}
		v = f
	}
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return "", false
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Bool:
		if !v.Bool() {
			return "", false
		}
		return "true", true
	case reflect.Int, reflect.Int64:
		if v.Int() == 0 {
			return "", false
		}
		return strconv.FormatInt(v.Int(), 10), true
	case reflect.String:
		if v.String() == "" {
			return "", false
		}
		return v.String(), true
	case reflect.Slice:
		if v.Len() == 0 {
			return "", false
		}
		items := make([]string, v.Len())
		for i := range v.Len() {
			items[i] = fmt.Sprint(v.Index(i).Interface())
		}
		return tomlList(items), true
	}
	return "", false
}

func fieldByTOMLNameDeep(v reflect.Value, name string) (reflect.Value, bool) {
	if f, ok := fieldByTOMLName(v, name); ok {
		return f, true
	}
	for i := range v.NumField() {
		sf := v.Type().Field(i)
		if !sf.Anonymous || sf.Type.Kind() != reflect.Struct {
			continue
		}
		if f, ok := fieldByTOMLNameDeep(v.Field(i), name); ok {
			return f, true
		}
	}
	return reflect.Value{}, false
}
