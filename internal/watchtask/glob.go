// Package watchtask runs a command in a pane and runs it again when the files
// it watches change: tuios task NAME -- CMD, and the [[tasks.watch]] entries
// of the config.
//
// The pane shows the command's output. The task reports its state with the
// Program Status Protocol (OSC 7501), app name App, and the client draws that
// state on the task's dock item. Between changes the task costs nothing: the
// kernel wakes the watcher (inotify, FSEvents through kqueue), never a timer.
package watchtask

import (
	"path"
	"strings"
)

// App is the app name a task reports its state under. The daemon keeps a
// task out of the agent list, and the dock reads the state by this name.
const App = "tuios-task"

// Match reports whether the slash-separated path rel matches pattern. A
// pattern with no slash matches the last element of the path, so "*.go"
// matches every Go file at any depth. "**" matches any number of folders.
func Match(pattern, rel string) bool {
	pattern = strings.TrimPrefix(pattern, "./")
	if !strings.Contains(pattern, "/") {
		ok, _ := path.Match(pattern, path.Base(rel))
		return ok
	}
	return matchParts(strings.Split(pattern, "/"), strings.Split(rel, "/"))
}

func matchParts(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			pat = pat[1:]
			if len(pat) == 0 {
				return true
			}
			for i := range len(name) + 1 {
				if matchParts(pat, name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], name[0]); !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

// MatchAny reports whether rel matches one of patterns. No patterns match
// every path.
func MatchAny(patterns []string, rel string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if Match(p, rel) {
			return true
		}
	}
	return false
}
