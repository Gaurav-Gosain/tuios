package config

import (
	"reflect"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// ProfileOverride is a key in the config files that wins over the value a
// profile gives it.
type ProfileOverride struct {
	Path   []string
	Label  string
	values map[string]any
}

// Key is the dotted name of the key, as the config file writes it.
func (o ProfileOverride) Key() string { return displayKey(o.Path) }

var simpleProfileKeys = []ProfileOverride{
	{Path: []string{"dock", "left"}, Label: "The left side of the dock"},
	{Path: []string{"dock", "right"}, Label: "The right side of the dock"},
	{Path: []string{"keybindings", "window_mode"}, Label: "Window mode"},
	{Path: []string{"appearance", "dockbar_position"}, Label: "The position of the dock"},
	{Path: []string{"appearance", "focus_follows_mouse"}, Label: "Focus follows the mouse"},
	{Path: []string{"appearance", "right_click_opens_menu"}, Label: "A right-click opens the menu"},
	{Path: []string{"startup", "tiled"}, Label: "Tiled windows at start"},
	{Path: []string{"appearance", "window_button_style"}, Label: "The style of the window buttons"},
	{Path: []string{"appearance", "window_button_position"}, Label: "The position of the window buttons"},
}

// SimpleOverrides lists the keys that the config files at path set to a value
// other than the one the Simple profile gives. A key at the Simple value is
// not listed, because it changes nothing on screen.
func SimpleOverrides(path string) ([]ProfileOverride, error) {
	lc, err := loadLayered(path, true)
	if err != nil {
		return nil, err
	}
	simple, err := simpleProfileTable()
	if err != nil {
		return nil, err
	}
	var out []ProfileOverride
	for _, o := range simpleProfileKeys {
		var v any
		o.values = make(map[string]any)
		for _, layer := range lc.Layers {
			if got, ok := lookupPath(layer.Values, o.Path); ok {
				v = got
				o.values[layer.Real] = got
			}
		}
		if len(o.values) == 0 {
			continue
		}
		if want, ok := lookupPath(simple, o.Path); ok && reflect.DeepEqual(v, want) {
			continue
		}
		out = append(out, o)
	}
	return out, nil
}

func simpleProfileTable() (map[string]any, error) {
	cfg, err := ParseUserConfig([]byte("profile = \"simple\"\n"))
	if err != nil {
		return nil, err
	}
	data, err := MarshalUserConfig(cfg)
	if err != nil {
		return nil, err
	}
	return parseLayer(data)
}

// RemoveConfigKeys takes keys out of the config files at path. It edits the
// lines the way a save does, so the other keys and the comments stay. A file
// tuios cannot write keeps its key, and the WriteNote names it.
func RemoveConfigKeys(path string, keys []ProfileOverride) (WriteNote, error) {
	saveMu.Lock()
	defer saveMu.Unlock()
	gen := saveSeq.Add(1)
	unlock, err := lockConfig(path)
	if err != nil {
		return WriteNote{}, err
	}
	defer unlock()
	lc, err := loadLayered(path, true)
	if err != nil {
		return WriteNote{}, err
	}
	if lc.Merged()["profile"] != ProfileSimple {
		return WriteNote{}, errfmt.Errorf("the profile changed. Check the file and try again")
	}
	var changes []configChange
	for _, k := range keys {
		current := make(map[string]any)
		for _, layer := range lc.Layers {
			if value, ok := lookupPath(layer.Values, k.Path); ok {
				current[layer.Real] = value
			}
		}
		if k.values != nil && !reflect.DeepEqual(k.values, current) {
			return WriteNote{}, errfmt.Errorf("the setting %s changed. Check the file and try again", k.Key())
		}
		if len(current) != 0 {
			changes = append(changes, configChange{path: k.Path, deleted: true})
		}
	}
	note, err := applyLockedChanges(lc, changes)
	if err == nil {
		for _, ch := range changes {
			keyGen[path+"\x01"+displayKey(ch.path)] = gen
		}
	}
	return note, err
}
