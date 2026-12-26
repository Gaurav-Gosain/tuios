package config

import "strings"

//go:noinline
func parseKeybindTable(spec string) map[string][]string {
	out := make(map[string][]string, strings.Count(spec, "\n")+1)
	keys := make([]string, 0, strings.Count(spec, "\t"))
	for spec != "" {
		var line string
		line, spec, _ = strings.Cut(spec, "\n")
		if line == "" {
			continue
		}
		action, rest, more := strings.Cut(line, "\t")
		start := len(keys)
		for more {
			var key string
			key, rest, more = strings.Cut(rest, "\t")
			keys = append(keys, key)
		}
		out[action] = keys[start:len(keys):len(keys)]
	}
	return out
}
