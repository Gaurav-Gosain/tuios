package cli

import (
	"path/filepath"
	"runtime"
	"strings"
)

func wholePath(name string) string {
	if at, err := filepath.Abs(name); err == nil {
		return at
	}
	return name
}

func realFile(name string) string {
	at := wholePath(name)
	to, err := filepath.EvalSymlinks(at)
	switch {
	case err != nil:
		return at
	case runtime.GOOS == "windows" && strings.EqualFold(to, at), runtime.GOOS == "darwin" && to == "/private"+at:
		return at
	}
	return to
}

func wantedBy(file, cmd string) wanted {
	if file == "" {
		return programWanted(shellLine(cmd))
	}
	at, to := wholePath(file), realFile(file)
	w := wanted{"read " + to, fileText(at)}
	if to != at {
		w.text += "\nThis name opens another file:\n" + fileText(to)
	}
	return w
}

func linkWanted(address string) wanted {
	name, isFile := strings.CutPrefix(address, "file:")
	if !isFile {
		w := wanted{"open " + address, plainly(address)}
		_, host, _ := strings.Cut(address, "://")
		if i := strings.IndexAny(host, "/\\?#"); i >= 0 {
			host = host[:i]
		}
		if i := strings.LastIndex(host, "@"); i >= 0 {
			w.text += "\nThis address opens the site:\n" + plainly(host[i+1:])
		}
		return w
	}
	w := wantedBy(name, "")
	w.key = "open " + w.key
	return w
}

func programWanted(argv []string) wanted { return wanted{commandKey(argv), plainly(commandText(argv))} }
