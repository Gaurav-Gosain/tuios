package config

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// SetLinkAllowInFile adds word to what the machine name may do here, or takes
// it away, in the allow list of its [hosts.NAME] table. The config is the one
// whose main file is at path. A table with no allow list gets one that holds
// what the machine may do now, so no default is lost, and a machine with no
// table gets a table. Only the allow value changes: the other lines and the
// comments stay. It returns the [hosts] table that the config holds after.
func SetLinkAllowInFile(path, name, word string, on bool) (map[string]HostConfig, WriteNote, error) {
	unlock, lockErr := lockConfig(path)
	if lockErr != nil {
		return nil, WriteNote{}, lockErr
	}
	defer unlock()
	if !slices.Contains(LinkCapabilities, word) {
		return nil, WriteNote{}, errfmt.Errorf("%q is not a link capability", word)
	}
	hosts, err := HostsInFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, WriteNote{}, err
		}
		hosts = map[string]HostConfig{}
	}
	key := name
	for k := range hosts {
		if strings.EqualFold(k, name) {
			key = k
		}
	}
	peer := key
	if key == LinkPolicyDefaultName {
		peer = ""
	}
	h, exists := hosts[key]
	have := h.Allow
	if have == nil {
		have = LinkPolicyFor(hosts, peer).Allow
	}
	allow := slices.DeleteFunc(slices.Clone(have), func(s string) bool { return strings.TrimSpace(s) == word })
	if on {
		allow = append(allow, word)
	}
	if exists && slices.Equal(allow, h.Allow) {
		return hosts, WriteNote{}, nil
	}

	change := addAllowTable
	if exists {
		change = editAllow
	}
	note, restore, err := change(path, key, allow)
	if err != nil {
		return nil, note, err
	}
	after, err := HostsInFile(path)
	if err == nil && slices.Equal(LinkPolicyFor(after, peer).Allow, cleanLinkAllow(allow)) {
		return after, note, nil
	}
	return nil, note, errors.Join(errfmt.Errorf("the config sets [hosts.%s] in a way that tuios cannot change", key), restore())
}

func addAllowTable(path, key string, allow []string) (WriteNote, func() error, error) {
	target, note, err := writeTargetFor(path, []string{"hosts", key})
	if err != nil {
		return note, nil, err
	}
	old, err := readConfigForEdit(target)
	if err != nil {
		return note, nil, err
	}
	if key != LinkPolicyDefaultName {
		note, err = addLinkPolicyLocked(path, key, nil, allow, "")
		return note, func() error { return writeConfigBytes(old, target) }, err
	}
	lines := trimTrailingBlank(splitLines(string(old)))
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, "[hosts."+tomlKey(key)+"]", allowLine(allow))
	return note, func() error { return writeConfigBytes(old, target) }, writeConfigBytes([]byte(joinLines(lines)), target)
}

func editAllow(path, key string, allow []string) (WriteNote, func() error, error) {
	target, note, err := writeTargetFor(path, []string{"hosts", key})
	if err != nil {
		return note, nil, err
	}
	old, err := readConfigForEdit(target)
	if err != nil {
		return note, nil, err
	}
	lines := splitLines(string(old))
	start, end, found := findTableBlock(lines, []string{"hosts", key})
	if !found {
		return note, nil, errfmt.Errorf("%s does not hold a [hosts.%s] table that tuios can change", target, key)
	}
	next := append([]string{}, lines[:start+1]...)
	if at, last, tail, ok := allowEntry(lines, start+1, end); ok {
		next = append(next, lines[start+1:at]...)
		next = append(next, allowLine(allow)+tail)
		next = append(next, lines[last+1:]...)
	} else {
		next = append(next, allowLine(allow))
		next = append(next, lines[start+1:]...)
	}
	return note, func() error { return writeConfigBytes(old, target) }, writeConfigBytes([]byte(joinLines(next)), target)
}

func allowEntry(lines []string, from, to int) (first, last int, tail string, ok bool) {
	for i := from; i < to; i++ {
		name, _, found := strings.Cut(lines[i], "=")
		if !found || strings.Trim(strings.TrimSpace(name), "\"'") != "allow" {
			continue
		}
		text := ""
		for j := i; j < to; j++ {
			before := len(text)
			text += lines[j]
			for at := before; at < len(text); at++ {
				if text[at] != ']' {
					continue
				}
				var got struct {
					Allow []string `toml:"allow"`
				}
				if toml.Unmarshal([]byte(text[:at+1]), &got) == nil {
					return i, j, text[at+1:], true
				}
			}
			text += "\n"
		}
		return 0, 0, "", false
	}
	return 0, 0, "", false
}

func allowLine(allow []string) string {
	parts := make([]string, 0, len(allow))
	for _, c := range allow {
		parts = append(parts, tomlString(c))
	}
	return "allow = [" + strings.Join(parts, ", ") + "]"
}
