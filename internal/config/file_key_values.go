package config

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// FileKeyValue returns the value at path in cfg, and false when the path does
// not reach one. A segment names a TOML key, a map key or a list index.
func FileKeyValue(cfg *UserConfig, path string) (reflect.Value, bool) {
	v, ok := fileKeyRaw(cfg, path)
	if !ok {
		return reflect.Value{}, false
	}
	v = derefValue(v)
	return v, v.IsValid()
}

// FileKeyIsSet reports whether config.toml gives the key at path a value: a
// pointer that is not nil, a nonzero value, or a seeded SSH count. An
// explicit zero disables the limit. Missing counts have nonzero defaults.
func FileKeyIsSet(cfg *UserConfig, path string) bool {
	v, ok := fileKeyRaw(cfg, path)
	if !ok {
		return false
	}
	if v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		return !v.IsNil()
	}
	return !v.IsZero() || path == "ssh.max_sessions" || path == "ssh.max_handshakes"
}

func fileKeyRaw(cfg *UserConfig, path string) (reflect.Value, bool) {
	if cfg == nil {
		return reflect.Value{}, false
	}
	v := reflect.ValueOf(cfg).Elem()
	for _, seg := range SplitFileKey(path) {
		v = derefValue(v)
		if !v.IsValid() {
			return reflect.Value{}, false
		}
		switch v.Kind() {
		case reflect.Struct:
			f, ok := fieldByTOMLNameDeep(v, seg)
			if !ok {
				return reflect.Value{}, false
			}
			v = f
		case reflect.Map:
			if v.Type().Key().Kind() != reflect.String {
				return reflect.Value{}, false
			}
			v = v.MapIndex(reflect.ValueOf(seg).Convert(v.Type().Key()))
		case reflect.Slice:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= v.Len() {
				return reflect.Value{}, false
			}
			v = v.Index(i)
		default:
			return reflect.Value{}, false
		}
	}
	return v, v.IsValid()
}

func derefValue(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

// FileKeyText returns a scalar value at path as text, and "" when it is not
// set.
func FileKeyText(cfg *UserConfig, path string) string {
	v, ok := FileKeyValue(cfg, path)
	if !ok {
		return ""
	}
	switch v.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int64, reflect.Int32:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.String:
		return v.String()
	}
	return ""
}

// FileKeyItems returns the list at path. A map of strings reads as NAME = VALUE
// items.
func FileKeyItems(cfg *UserConfig, path string) []string {
	v, ok := FileKeyValue(cfg, path)
	if !ok {
		return nil
	}
	switch v.Kind() {
	case reflect.Slice:
		out := make([]string, 0, v.Len())
		for i := range v.Len() {
			e := derefValue(v.Index(i))
			switch {
			case !e.IsValid():
			case e.Kind() == reflect.String:
				out = append(out, e.String())
			case e.CanInt():
				out = append(out, strconv.FormatInt(e.Int(), 10))
			}
		}
		return out
	case reflect.Map:
		keys := make([]string, 0, v.Len())
		for _, k := range v.MapKeys() {
			keys = append(keys, k.String())
		}
		slices.Sort(keys)
		out := make([]string, 0, len(keys))
		for _, k := range keys {
			e := derefValue(v.MapIndex(reflect.ValueOf(k).Convert(v.Type().Key())))
			switch {
			case !e.IsValid():
			case e.Kind() == reflect.String:
				out = append(out, k+" = "+e.String())
			case e.Kind() == reflect.Slice && e.Type().Elem().Kind() == reflect.String:
				words := make([]string, e.Len())
				for i := range e.Len() {
					words[i] = e.Index(i).String()
				}
				out = append(out, k+" = "+strings.Join(words, ", "))
			}
		}
		return out
	}
	return nil
}

// FileKeyNames returns the names of a table of tables at path, in order.
func FileKeyNames(cfg *UserConfig, path string) []string {
	v, ok := FileKeyValue(cfg, path)
	if !ok || v.Kind() != reflect.Map {
		return nil
	}
	names := make([]string, 0, v.Len())
	for _, k := range v.MapKeys() {
		names = append(names, k.String())
	}
	slices.Sort(names)
	return names
}

// FileKeyLen returns the length of the list of tables at path.
func FileKeyLen(cfg *UserConfig, path string) int {
	v, ok := FileKeyValue(cfg, path)
	if !ok || v.Kind() != reflect.Slice {
		return 0
	}
	return v.Len()
}

func editableEntries(path string) error {
	if k, ok := LookupFileKey(path); ok && k.IsTable() {
		_, err := editableFileKey(path)
		return err
	}
	parts := append(SplitFileKey(path), "NAME")
	for _, k := range loadFileKeys() {
		kp := strings.Split(k.Path, ".")
		if len(kp) < len(parts) || !slices.EqualFunc(kp[:len(parts)], parts, func(a, b string) bool { return a == "NAME" || a == b }) {
			continue
		}
		if k.FileOnly == "" {
			return nil
		}
	}
	return errfmt.Errorf("%s holds no entries that the settings page can change", path)
}

func editableFileKey(path string) (FileKey, error) {
	k, ok := LookupFileKey(path)
	if !ok {
		return FileKey{}, errfmt.Errorf("%s is not a key of the config file", path)
	}
	if k.FileOnly != "" {
		return FileKey{}, errfmt.Errorf("%s is set in config.toml only: it %s", k.Path, k.FileOnly)
	}
	return k, nil
}

// SetFileKeyText sets the scalar at path from text. Empty text removes a value
// that may be unset. It refuses a path that is not a file key, a key kept in
// the file only, and a value the key does not accept.
func SetFileKeyText(cfg *UserConfig, path, value string) error {
	k, err := editableFileKey(path)
	if err != nil {
		return err
	}
	value = strings.TrimSpace(value)
	if k.Path == path && len(k.Accepted) > 0 && value != "" && !slices.Contains(k.Accepted, value) {
		return errfmt.Errorf("%s takes one of %s, not %q", path, strings.Join(k.Accepted, ", "), value)
	}
	return editFileKey(cfg, path, func(v reflect.Value) error { return setScalar(v, path, value) })
}

// SetFileKeyItems sets the list at path. A map of strings takes NAME = VALUE
// items.
func SetFileKeyItems(cfg *UserConfig, path string, items []string) error {
	k, err := editableFileKey(path)
	if err != nil {
		return err
	}
	if k.Path == path && len(k.Accepted) > 0 {
		for _, it := range items {
			if !slices.Contains(k.Accepted, it) {
				return errfmt.Errorf("%s takes items from %s, not %q", path, strings.Join(k.Accepted, ", "), it)
			}
		}
	}
	return editFileKey(cfg, path, func(v reflect.Value) error { return setItems(v, path, items) })
}

// AddFileKeyEntry adds an empty table at path: a new name in a table of
// tables, or one more entry at the end of a list of tables.
func AddFileKeyEntry(cfg *UserConfig, path, name string) error {
	if err := editableEntries(path); err != nil {
		return err
	}
	return editFileKey(cfg, path, func(v reflect.Value) error {
		switch v.Kind() {
		case reflect.Map:
			name = strings.TrimSpace(name)
			if name == "" || strings.ContainsAny(name, "\"\n") {
				return errfmt.Errorf("type a name with no quote or line break")
			}
			if v.IsNil() {
				v.Set(reflect.MakeMap(v.Type()))
			}
			key := reflect.ValueOf(name).Convert(v.Type().Key())
			if v.MapIndex(key).IsValid() {
				return errfmt.Errorf("%s already has %s", path, name)
			}
			v.SetMapIndex(key, reflect.New(v.Type().Elem()).Elem())
		case reflect.Slice:
			v.Set(reflect.Append(v, reflect.New(v.Type().Elem()).Elem()))
		default:
			return errfmt.Errorf("%s holds no tables", path)
		}
		return nil
	})
}

// RemoveFileKeyEntry removes the table at path: a name of a table of tables,
// or an entry of a list of tables.
func RemoveFileKeyEntry(cfg *UserConfig, path string) error {
	segs := SplitFileKey(path)
	if len(segs) < 2 {
		return errfmt.Errorf("%s names no entry", path)
	}
	parent, last := JoinFileKey(segs[:len(segs)-1]...), segs[len(segs)-1]
	if err := editableEntries(parent); err != nil {
		return err
	}
	return editFileKey(cfg, parent, func(v reflect.Value) error {
		switch v.Kind() {
		case reflect.Map:
			v.SetMapIndex(reflect.ValueOf(last).Convert(v.Type().Key()), reflect.Value{})
		case reflect.Slice:
			i, err := strconv.Atoi(last)
			if err != nil || i < 0 || i >= v.Len() {
				return errfmt.Errorf("%s names no entry", path)
			}
			v.Set(reflect.AppendSlice(v.Slice(0, i), v.Slice(i+1, v.Len())))
		default:
			return errfmt.Errorf("%s names no entry", path)
		}
		return nil
	})
}

func editFileKey(cfg *UserConfig, path string, fn func(reflect.Value) error) error {
	if cfg == nil {
		return errfmt.Errorf("cannot set %s: no configuration is loaded", path)
	}
	return editAt(reflect.ValueOf(cfg).Elem(), SplitFileKey(path), path, fn)
}

// ResetFileKey puts the scalar at path back to its default: the value
// DefaultConfig gives it, or no value at all, so that the default in the code
// applies. A pointer goes back to nil, so the key leaves config.toml.
func ResetFileKey(cfg *UserConfig, path string) error {
	if _, err := editableFileKey(path); err != nil {
		return err
	}
	if cfg == nil {
		return errfmt.Errorf("cannot reset %s: no configuration is loaded", path)
	}
	segs := SplitFileKey(path)
	defaults := DefaultConfig()
	if strings.HasPrefix(path, "keybindings.") {
		_ = applyPreset(&defaults.Keybindings, cfg.Keybindings.Preset)
	}
	def, hasDef := fileKeyRaw(defaults, path)
	return editAt(reflect.ValueOf(cfg).Elem(), segs[:len(segs)-1], path, func(parent reflect.Value) error {
		if parent.Kind() != reflect.Struct {
			return errfmt.Errorf("%s: no key %s", path, segs[len(segs)-1])
		}
		f, ok := fieldByTOMLNameDeep(parent, segs[len(segs)-1])
		if !ok || !f.CanSet() {
			return errfmt.Errorf("%s: no key %s", path, segs[len(segs)-1])
		}
		if hasDef && def.Type() == f.Type() {
			f.Set(def)
		} else {
			f.SetZero()
		}
		return nil
	})
}

// SplitFileKey splits a key path at its dots. A segment in double quotes
// keeps its dots, as the name in hosts."box.example.com".addr does.
func SplitFileKey(path string) []string {
	var segs []string
	for path != "" {
		if path[0] == '"' {
			if q, err := strconv.QuotedPrefix(path); err == nil {
				name, _ := strconv.Unquote(q)
				segs = append(segs, name)
				path = strings.TrimPrefix(path[len(q):], ".")
				continue
			}
		}
		seg, rest, _ := strings.Cut(path, ".")
		segs = append(segs, seg)
		path = rest
	}
	return segs
}

// JoinFileKey joins segments into a key path, and quotes a segment that holds
// a dot or a quote, so that SplitFileKey gives the same segments back.
func JoinFileKey(segs ...string) string {
	quoted := make([]string, len(segs))
	for i, s := range segs {
		if strings.ContainsAny(s, ".\"") {
			s = strconv.Quote(s)
		}
		quoted[i] = s
	}
	return strings.Join(quoted, ".")
}

func editAt(v reflect.Value, segs []string, path string, fn func(reflect.Value) error) error {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			next := reflect.New(v.Type().Elem())
			if err := editAt(next.Elem(), segs, path, fn); err != nil {
				return err
			}
			v.Set(next)
			return nil
		}
		v = v.Elem()
	}
	if len(segs) == 0 {
		return fn(v)
	}
	seg := segs[0]
	switch v.Kind() {
	case reflect.Struct:
		f, ok := fieldByTOMLNameDeep(v, seg)
		if !ok || !f.CanSet() {
			return errfmt.Errorf("%s: no key %s", path, seg)
		}
		return editAt(f, segs[1:], path, fn)
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return errfmt.Errorf("%s: no key %s", path, seg)
		}
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		key := reflect.ValueOf(seg).Convert(v.Type().Key())
		elem := reflect.New(v.Type().Elem()).Elem()
		if cur := v.MapIndex(key); cur.IsValid() {
			elem.Set(cur)
		}
		if err := editAt(elem, segs[1:], path, fn); err != nil {
			return err
		}
		v.SetMapIndex(key, elem)
		return nil
	case reflect.Slice:
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 || i >= v.Len() {
			return errfmt.Errorf("%s: no entry %s", path, seg)
		}
		return editAt(v.Index(i), segs[1:], path, fn)
	}
	return errfmt.Errorf("%s: no key %s", path, seg)
}

func setScalar(v reflect.Value, path, value string) error {
	switch v.Kind() {
	case reflect.Bool:
		if value == "" {
			value = "false"
		}
		b, err := strconv.ParseBool(value)
		if err != nil {
			return errfmt.Errorf("%s takes true or false, not %q", path, value)
		}
		v.SetBool(b)
	case reflect.Int, reflect.Int64, reflect.Int32:
		if value == "" {
			value = "0"
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return errfmt.Errorf("%s takes a whole number, not %q", path, value)
		}
		v.SetInt(n)
	case reflect.String:
		v.SetString(value)
	default:
		return errfmt.Errorf("%s holds a %s, not one value", path, v.Kind())
	}
	return nil
}

func setItems(v reflect.Value, path string, items []string) error {
	clean := items
	if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.String {
		clean = make([]string, 0, len(items))
		for _, it := range items {
			if it = strings.TrimSpace(it); it != "" {
				clean = append(clean, it)
			}
		}
	}
	switch {
	case v.Kind() == reflect.Slice && (v.Type().Elem().Kind() == reflect.String || isIntKind(v.Type().Elem().Kind())):
		out := reflect.MakeSlice(v.Type(), len(clean), len(clean))
		for i, it := range clean {
			if v.Type().Elem().Kind() == reflect.String {
				out.Index(i).SetString(it)
				continue
			}
			n, err := strconv.ParseInt(it, 10, 64)
			if err != nil {
				return errfmt.Errorf("%s takes whole numbers, not %q", path, it)
			}
			out.Index(i).SetInt(n)
		}
		if items == nil {
			out = reflect.Zero(v.Type())
		}
		v.Set(out)
	case v.Kind() == reflect.Map && (v.Type().Elem().Kind() == reflect.String ||
		v.Type().Elem().Kind() == reflect.Slice && v.Type().Elem().Elem().Kind() == reflect.String):
		out := reflect.MakeMap(v.Type())
		for _, it := range clean {
			name, value, ok := strings.Cut(it, "=")
			name, value = strings.TrimSpace(name), strings.TrimSpace(value)
			if !ok || name == "" {
				return errfmt.Errorf("%s takes NAME = VALUE items, not %q", path, it)
			}
			key := reflect.ValueOf(name).Convert(v.Type().Key())
			if v.Type().Elem().Kind() == reflect.String {
				out.SetMapIndex(key, reflect.ValueOf(value).Convert(v.Type().Elem()))
				continue
			}
			words := strings.Split(value, ",")
			list := reflect.MakeSlice(v.Type().Elem(), 0, len(words))
			for _, w := range words {
				if w = strings.TrimSpace(w); w != "" {
					list = reflect.Append(list, reflect.ValueOf(w).Convert(v.Type().Elem().Elem()))
				}
			}
			out.SetMapIndex(key, list)
		}
		v.Set(out)
	default:
		return errfmt.Errorf("%s holds no list", path)
	}
	return nil
}

func isIntKind(k reflect.Kind) bool {
	return k == reflect.Int || k == reflect.Int32 || k == reflect.Int64
}

// FileKeyKeepsEmpty reports whether an empty list at path stays in
// config.toml as []. A key tagged omitempty drops it, and its default comes
// back on the next load.
func FileKeyKeepsEmpty(path string) bool {
	segs := SplitFileKey(path)
	if len(segs) == 0 {
		return false
	}
	parent, ok := FileKeyType(JoinFileKey(segs[:len(segs)-1]...))
	if !ok {
		return false
	}
	f, ok := structFieldByTOMLName(parent, segs[len(segs)-1])
	if !ok {
		return false
	}
	_, opts, _ := strings.Cut(f.Tag.Get("toml"), ",")
	return !slices.Contains(strings.Split(opts, ","), "omitempty")
}

func structFieldByTOMLName(t reflect.Type, name string) (reflect.StructField, bool) {
	if t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	for f := range t.Fields() {
		tag, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
		switch {
		case !f.IsExported() || tag == "-":
		case f.Anonymous && tag == "":
			if sf, ok := structFieldByTOMLName(derefTypeOf(f.Type), name); ok {
				return sf, true
			}
		case tag == name:
			return f, true
		}
	}
	return reflect.StructField{}, false
}

func derefTypeOf(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// FileKeyField is one key of a table: its TOML name and its Go type.
type FileKeyField struct {
	Name string
	Type reflect.Type
}

// FileKeyFields returns the keys of a table type in the order the type
// declares them. The keys of an embedded table come in its place.
func FileKeyFields(t reflect.Type) []FileKeyField {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []FileKeyField
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		tag, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
		if tag == "-" {
			continue
		}
		if f.Anonymous && tag == "" {
			out = append(out, FileKeyFields(f.Type)...)
			continue
		}
		if tag == "" {
			continue
		}
		out = append(out, FileKeyField{Name: tag, Type: f.Type})
	}
	return out
}

// FileKeyType returns the Go type of the value at path. A segment below a map
// or a list stands for any of its entries.
func FileKeyType(path string) (reflect.Type, bool) {
	if v, ok := fileKeyTypes.Load(path); ok {
		r := v.(fileKeyTypeResult)
		return r.t, r.ok
	}
	t, ok := walkFileKeyType(path)
	fileKeyTypes.Store(path, fileKeyTypeResult{t, ok})
	return t, ok
}

type fileKeyTypeResult struct {
	t  reflect.Type
	ok bool
}

var fileKeyTypes sync.Map

func walkFileKeyType(path string) (reflect.Type, bool) {
	t := reflect.TypeFor[UserConfig]()
	for _, seg := range SplitFileKey(path) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		switch t.Kind() {
		case reflect.Map, reflect.Slice:
			t = t.Elem()
		case reflect.Struct:
			found := false
			for _, f := range FileKeyFields(t) {
				if f.Name == seg {
					t, found = f.Type, true
					break
				}
			}
			if !found {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t, true
}
