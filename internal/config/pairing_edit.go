package config

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// FileEdit is the new content of one config file.
type FileEdit struct {
	Path      string
	was, next []byte
}

// ErrFileChanged is what FileEdit.Write returns when the file is not the one
// that the edit was made from. The file stays as it is.
var ErrFileChanged = errors.New("another program changed the file at the same moment")

// Write replaces the file in one step.
func (e FileEdit) Write() error {
	now, err := os.ReadFile(e.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !bytes.Equal(now, e.was) {
		return ErrFileChanged
	}
	return writeConfigBytes(e.next, e.Path)
}

// PairingEdit is what a pairing changes in the config files. PlanPairing makes
// it and writes nothing.
type PairingEdit struct {
	// Grant sets allow and pair of the device, in one write of one file, and
	// takes out allow_with_key, which belongs to the earlier key. From
	// then on no key with an earlier pair id of the device works. No limit
	// moves or goes: the other keys of its table stay where they are.
	Grant FileEdit
	// Clean takes out the tables of the earlier names of the device, one write
	// for each file, the file that holds the pair id last. Write it when no key
	// uses these names, because the first write can take a limit away.
	Clean []FileEdit
	// Left are the earlier names whose tables tuios cannot take out.
	Left []string
	// Note says where the change went when that is not the expected file.
	Note WriteNote
}

// LockConfig holds the lock that every write of the config takes, until unlock
// is called. PlanPairing and the writes of its plan go under one lock.
func LockConfig(path string) (unlock func(), err error) { return lockConfig(path) }

// PlanPairing plans the config side of a pairing: [hosts.DEVICE] gets allow and
// pair. old are the names of the earlier pairings of the same device. limited
// are those of them whose tables have its limits, which is every other key. The
// limits that the table of the device does not have go into it with the same
// write, so a device with a new name keeps them.
//
// It returns ErrHostTableExists when the config has a table of that name that
// is not the table of a pairing in old. Names match without regard to case, as
// the link policy matches them. Two tables in limited with other limits are
// refused: the one table that stays would give one of the two devices more.
func PlanPairing(path, device string, old, limited, allow []string, pair string) (PairingEdit, error) {
	return PlanPairingFolders(path, device, old, limited, allow, pair, nil)
}

// PlanPairingFolders includes the folders chosen for file transfers in the same write.
func PlanPairingFolders(path, device string, old, limited, allow []string, pair string, folders []string) (PairingEdit, error) {
	if err := federation.ValidHostName(device); err != nil {
		return PairingEdit{}, err
	}
	lc, err := loadLayered(path, true)
	if err != nil {
		return PairingEdit{}, errfmt.Errorf("%s: %w", errSaveFailed, err)
	}
	hosts, _ := lc.Merged()["hosts"].(map[string]any)
	var limits map[string]any
	first := ""
	for _, key := range slices.Sorted(maps.Keys(hosts)) {
		table, _ := hosts[key].(map[string]any)
		if strings.EqualFold(key, device) && key != device {
			return PairingEdit{}, ErrHostTableExists
		}
		if !slices.Contains(old, key) {
			if key == device {
				return PairingEdit{}, ErrHostTableExists
			}
			continue
		}
		addr, _ := table["addr"].(string)
		if id, _ := table["pair"].(string); id == "" || strings.TrimSpace(addr) != "" {
			return PairingEdit{}, ErrHostTableExists
		}
		if !slices.Contains(limited, key) {
			continue
		}
		these := maps.Clone(table)
		delete(these, "allow")
		delete(these, allowWithKey)
		delete(these, "pair")
		if first != "" && !reflect.DeepEqual(these, limits) {
			return PairingEdit{}, errfmt.Errorf("[hosts.%s] and [hosts.%s] in the config have different limits. Make them the same, or remove one of them", first, key)
		}
		first, limits = key, these
	}
	if folders != nil {
		if limits == nil {
			limits = map[string]any{}
		}
		values := make([]any, 0, len(folders))
		for _, dir := range folders {
			if !validFilesRoot(dir) {
				return PairingEdit{}, errors.New("Use a full folder path or start it with ~/.")
			}
			values = append(values, dir)
		}
		limits["files_roots"] = values
		limits["files_read_roots"] = values
	}
	p := pairingPlan{lc: lc, w: newLayerWriter(lc), data: make([][]byte, len(lc.Layers))}
	for i, l := range lc.Layers {
		p.data[i] = l.Data
	}
	out := PairingEdit{Note: WriteNote{Main: lc.Main}}
	if out.Grant, err = p.grant(limits, device, allow, pair, &out.Note); err != nil {
		return PairingEdit{}, err
	}
	for _, name := range old {
		if name == device || hosts[name] == nil {
			continue
		}
		if edits, ok := p.remove(name); ok {
			out.Clean = append(out.Clean, edits...)
		} else {
			out.Left = append(out.Left, name)
		}
	}
	return out, nil
}

type pairingPlan struct {
	lc   *LayeredConfig
	w    *layerWriter
	data [][]byte
}

func (p *pairingPlan) grant(limits map[string]any, device string, allow []string, pair string, note *WriteNote) (FileEdit, error) {
	words := make([]any, 0, len(allow))
	for _, word := range allow {
		words = append(words, word)
	}
	at := func(key string) []string { return []string{"hosts", device, key} }
	changes := []configChange{{path: at("allow"), value: words}, {path: at("pair"), value: pair}}
	have := map[string]any{"allow": words, "pair": pair}
	now, _ := lookupPath(p.lc.Merged(), []string{"hosts", device})
	table, _ := now.(map[string]any)
	if table[allowWithKey] != nil {
		changes = append(changes, configChange{path: at(allowWithKey), deleted: true})
	}
	for _, key := range slices.Sorted(maps.Keys(limits)) {
		have[key] = limits[key]
		if !reflect.DeepEqual(table[key], limits[key]) {
			changes = append(changes, configChange{path: at(key), value: deepCopy(limits[key])})
		}
	}

	first := 0
	for _, ch := range changes[:2] {
		i, err := p.w.target(ch.path, note)
		if err != nil {
			return FileEdit{}, err
		}
		first = max(first, i)
	}
	for i := first; i < len(p.data); i++ {
		if !p.w.writable(i) {
			continue
		}
		data := p.data[i]
		if p.lc.MainMissing && i == len(p.data)-1 {
			data = []byte(configFileHeader(p.lc.Main))
		}
		next, _, ok, err := editFile(data, changes)
		if err != nil || !ok || !p.gives(i, next, device, have) {
			continue
		}
		if i != first {
			note.addMoved(p.lc.Layers[first].Path, p.lc.Layers[i].Path)
		}
		edit := FileEdit{Path: p.lc.Layers[i].Path, was: p.data[i], next: next}
		p.data[i] = next
		return edit, nil
	}
	return FileEdit{}, errfmt.Errorf("the config sets [hosts.%s] in a way that tuios cannot change. Remove it from the file", device)
}

func (p *pairingPlan) gives(at int, next []byte, device string, want map[string]any) bool {
	merged := map[string]any{}
	for i, l := range p.lc.Layers {
		values := l.Values
		if i == at {
			parsed, err := parseLayer(next)
			if err != nil {
				return false
			}
			delete(parsed, IncludeKey)
			if l.Kind != LayerMain {
				resolveRelativePaths(parsed, filepath.Dir(l.Path))
			}
			values = parsed
		}
		mergeTables(merged, values)
	}
	got, _ := lookupPath(merged, []string{"hosts", device})
	return reflect.DeepEqual(got, any(want))
}

func (p *pairingPlan) remove(name string) (edits []FileEdit, ok bool) {
	table := []string{"hosts", name}
	var plain, paired []FileEdit
	next := slices.Clone(p.data)
	for _, i := range p.w.holders(table) {
		out, ok := dropTable(p.data[i], name)
		if !ok || !p.w.writable(i) {
			return nil, false
		}
		next[i] = out
		edit := FileEdit{Path: p.lc.Layers[i].Path, was: p.data[i], next: out}
		if _, has := lookupPath(p.lc.Layers[i].Values, append(slices.Clone(table), "pair")); has {
			paired = append(paired, edit)
		} else {
			plain = append(plain, edit)
		}
	}
	p.data = next
	return append(plain, paired...), true
}

func dropTable(data []byte, name string) ([]byte, bool) {
	values, err := parseLayer(data)
	if err != nil {
		return nil, false
	}
	out, _, ok, err := editFile(data, []configChange{{path: []string{"hosts", name}, deleted: true}})
	if hosts, _ := values["hosts"].(map[string]any); err == nil && !ok && len(hosts) == 1 {
		out, _, ok, err = editFile(data, []configChange{{path: []string{"hosts"}, deleted: true}})
	}
	return out, err == nil && ok
}
