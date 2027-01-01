// Package pairing writes a pairing of tuios pair: the [hosts.DEVICE] table in
// the config and the key line in the authorized keys file.
//
// The files cannot change in one step, so the order of the writes keeps two
// promises at every stop between them. No key has more rights than it had, or
// than the person said yes to. The same device can always pair again. The pair
// id does this: a key works only while its table holds the same id. The first
// write puts the new id in, so the earlier key of the name stops there and no
// other key has the id yet. The second write puts the new key in the place of
// the earlier ones. The rest takes out tables that no key uses.
package pairing

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/hostsetup"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// Earlier finds the earlier pairings that a new pairing of device replaces:
// those of its name, and those of the key with the fingerprint fp. A pairing
// that stopped halfway counts, in either half: a table that no key opens, or a
// key line that no table names.
//
// name is the name to pair under: device, or the way the config already writes
// it. old is empty when nothing of the device is here, and also when the name
// belongs to something that tuios pair did not write. With deadOnly, a pairing
// whose key still works is not in old.
//
// taken is true when the key opens links under a name that is not in old. The
// key can then not pair: it would leave the limits of that name.
func Earlier(device, fp string, hosts map[string]config.HostConfig, keysPath string, deadOnly bool) (name string, old []string, taken bool) {
	all := pinnedKeys(keysPath)
	find := func(name string) (string, bool) {
		var tables []string
		for key := range hosts {
			if strings.EqualFold(key, name) {
				tables = append(tables, key)
			}
		}
		if len(tables) > 1 {
			return name, false
		}
		lines := sortx.DeleteFunc(slices.Clone(all), func(k hostsetup.PinnedKey) bool { return !strings.EqualFold(k.Name, name) })
		if slices.ContainsFunc(lines, func(k hostsetup.PinnedKey) bool { return k.Pair == "" }) {
			return name, false
		}
		if len(tables) == 0 {
			return name, len(lines) > 0
		}
		h := hosts[tables[0]]
		if h.Pair == "" || strings.TrimSpace(h.Addr) != "" {
			return name, false
		}
		live := slices.ContainsFunc(lines, func(k hostsetup.PinnedKey) bool { return k.Pair == h.Pair })
		return tables[0], !deadOnly || !live
	}
	name, ok := find(device)
	if ok {
		old = append(old, name)
	}
	for _, k := range all {
		if fp == "" || k.Fingerprint != fp || strings.EqualFold(k.Name, name) {
			continue
		}
		other, ok := find(k.Name)
		taken = taken || !ok
		if ok && !slices.Contains(old, other) {
			old = append(old, other)
		}
	}
	return name, old, taken
}

// AllowList is the allow list for a pairing when the person names none. An old
// list belongs to its key. The list of the key itself comes first, then the
// list of another key under the same name, because the person sees it and says
// yes to it, and then def.
//
// With unseen, nobody sees the list. A key then gets def, and a key that was
// here under one of the old names gets no word of def that its table does not
// have.
func AllowList(old []string, fp string, hosts map[string]config.HostConfig, keysPath string, unseen bool, def []string) []string {
	keys := pinnedKeys(keysPath)
	own := func(name string, live bool) bool {
		return hosts[name].Allow != nil && slices.ContainsFunc(keys, func(k hostsetup.PinnedKey) bool {
			return k.Fingerprint == fp && strings.EqualFold(k.Name, name) && (!live || k.Pair == hosts[name].Pair)
		})
	}
	list := slices.Clone(def)
	if unseen {
		for _, name := range old {
			if own(name, false) {
				list = slices.DeleteFunc(list, func(word string) bool { return !slices.Contains(hosts[name].Allow, word) })
			}
		}
		return list
	}
	i := slices.IndexFunc(old, func(name string) bool { return own(name, true) })
	if i < 0 {
		i = slices.IndexFunc(old, func(name string) bool { return hosts[name].Allow != nil })
	}
	if i < 0 {
		return list
	}
	return slices.Clone(hosts[old[i]].Allow)
}

func pinnedKeys(keysPath string) []hostsetup.PinnedKey {
	var all []hostsetup.PinnedKey
	for _, path := range keyFiles(keysPath) {
		all = append(all, hostsetup.PinnedKeys(path)...)
	}
	return all
}

func keyFiles(keysPath string) []string {
	files := []string{keysPath}
	for _, path := range hostsetup.AuthorizedKeysFiles() {
		if !sameFile(path, keysPath) {
			files = append(files, path)
		}
	}
	return files
}

func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// Request is one pairing that the person accepted.
type Request struct {
	FilesRoots []string
	ConfigPath string
	KeysPath   string
	// Device and Old are what Earlier returned.
	Device string
	Old    []string
	Allow  []string
	Pair   string
	// Line is the key line for the authorized keys file. It carries Pair.
	Line string
}

// Result says what the person must know about a pairing that worked.
type Result struct {
	Note config.WriteNote
	// Warnings are the parts of an earlier pairing that are still there.
	Warnings []string
}

// Do checks that every file can be written and then writes the pairing. An
// error before the first write leaves every file as it was.
func Do(req Request) (Result, error) {
	unlock, err := config.LockConfig(req.ConfigPath)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	p, err := makePlan(req)
	if err != nil {
		return Result{}, err
	}
	stop, _ := strconv.Atoi(testknob.String("pair_stop"))
	for i, s := range p.steps {
		if err := s.write(); err != nil {
			if s.must {
				return Result{}, err
			}
			p.result.Warnings = append(p.result.Warnings, s.left(err))
			break
		}
		if stop == i+1 {
			os.Exit(3)
		}
	}
	return p.result, nil
}

func limited(req Request) []string {
	var keyed []string
	for _, k := range pinnedKeys(req.KeysPath) {
		for _, name := range req.Old {
			if strings.EqualFold(name, k.Name) {
				keyed = append(keyed, name)
			}
		}
	}
	if len(keyed) == 0 {
		return req.Old
	}
	return keyed
}

type step struct {
	write func() error
	must  bool
	left  func(error) string
}

type plan struct {
	steps  []step
	result Result
}

func makePlan(req Request) (*plan, error) {
	if err := hostsetup.CheckKeysWritable(req.KeysPath); err != nil {
		return nil, errfmt.Errorf("cannot write %s: %w. tuios did not add the key and changed no file", req.KeysPath, err)
	}
	edit, err := config.PlanPairingFolders(req.ConfigPath, req.Device, req.Old, limited(req), req.Allow, req.Pair, req.FilesRoots)
	if errors.Is(err, config.ErrHostTableExists) {
		return nil, errfmt.Errorf("the config got a [hosts.%s] table while tuios waited. tuios did not add the key and changed no file. Run tuios pair again with another name", req.Device)
	}
	if err != nil {
		return nil, errfmt.Errorf("cannot write [hosts.%s] to the config: %w. tuios did not add the key and changed no file", req.Device, err)
	}
	p := &plan{result: Result{Note: edit.Note}}
	names := append([]string{req.Device}, req.Old...)
	p.steps = append(p.steps,
		step{must: true, write: func() error {
			if err := edit.Grant.Write(); err != nil {
				return errfmt.Errorf("cannot write [hosts.%s] to %s: %w. tuios did not add the key and changed no file. Run tuios pair again", req.Device, edit.Grant.Path, err)
			}
			return nil
		}},
		step{must: true, write: func() error {
			if err := hostsetup.ReplacePairedKeys(req.KeysPath, names, req.Line); err != nil {
				return errfmt.Errorf("cannot write the new key to %s: %w. The device is not paired. Correct the file, then pair the device again", req.KeysPath, err)
			}
			return nil
		}})

	for _, path := range keyFiles(req.KeysPath)[1:] {
		if !slices.ContainsFunc(hostsetup.PinnedKeys(path), func(k hostsetup.PinnedKey) bool {
			return k.Pair != "" && slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, k.Name) })
		}) {
			continue
		}
		p.steps = append(p.steps, step{
			write: func() error { return hostsetup.ReplacePairedKeys(path, names, "") },
			left: func(err error) string {
				return "tuios cannot change " + path + ": " + err.Error() + ". The file still has the line of an old key of this device. Remove the line."
			},
		})
	}
	gone := slices.DeleteFunc(slices.Clone(req.Old), func(name string) bool { return name == req.Device })
	for _, clean := range edit.Clean {
		p.steps = append(p.steps, step{write: clean.Write, left: func(err error) string {
			return "tuios cannot change " + clean.Path + ": " + err.Error() + ". The old table of " + strings.Join(gone, " and ") + " is still there. No key uses it. Remove it from the file."
		}})
	}
	for _, name := range edit.Left {
		p.result.Warnings = append(p.result.Warnings, "tuios cannot remove [hosts."+name+"] from the config. No key uses it. Remove it from the file.")
	}
	return p, nil
}
