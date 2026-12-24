package config

import "strings"

//go:noinline
func parseKeybindTable(spec string) map[string][]string {
	if spec == "" {
		return map[string][]string{}
	}
	out := make(map[string][]string, strings.Count(spec, "\n")+1)
	for spec != "" {
		var line string
		if i := strings.IndexByte(spec, '\n'); i >= 0 {
			line, spec = spec[:i], spec[i+1:]
		} else {
			line, spec = spec, ""
		}
		if line == "" {
			continue
		}
		action, rest, ok := strings.Cut(line, "\t")
		if !ok {
			out[action] = []string{}
			continue
		}
		out[action] = strings.Split(rest, "\t")
	}
	return out
}
