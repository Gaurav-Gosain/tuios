package service

import (
	"errors"
	"fmt"
	"html"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func label(name string) string { return "dev.tuios." + name }

func plistPath(name string) string {
	home := ownHome()
	if useManagerHome() {
		home = passwdHome()
	}
	return filepath.Join(home, "Library", "LaunchAgents", label(name)+".plist")
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func launchctl(args ...string) error {
	out, err := childproc.Command("/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return errfmt.Errorf("launchctl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

func plist(s Spec) string {
	argv := LoginCommand(s.Shell, s.Binary)
	keepAlive := "\t<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>\n"
	if s.App != "" {
		argv = []string{"/usr/bin/open", "-g", "-a", s.App, "--args", "daemon", "--service"}
		keepAlive = ""
	}
	var args, env strings.Builder
	for _, a := range argv {
		args.WriteString("\t\t<string>" + html.EscapeString(a) + "</string>\n")
	}
	if len(s.Env) > 0 {
		env.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
		for _, kv := range s.Env {
			k, v, _ := strings.Cut(kv, "=")
			env.WriteString("\t\t<key>" + html.EscapeString(k) + "</key>\n\t\t<string>" + html.EscapeString(v) + "</string>\n")
		}
		env.WriteString("\t</dict>\n")
	}
	dir := ""
	if s.Dir != "" {
		dir = "\t<key>WorkingDirectory</key>\n\t<string>" + html.EscapeString(s.Dir) + "</string>\n"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- The TUIOS daemon. tuios daemon install-service wrote this file. -->
<!-- ` + socketMarker + html.EscapeString(s.Socket) + ` -->
<!-- ` + binaryMarker + html.EscapeString(s.Binary) + ` -->
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + label(s.Name) + `</string>
	<key>ProgramArguments</key>
	<array>
` + args.String() + `	</array>
	<key>RunAtLoad</key>
	<true/>
` + keepAlive + `	<key>ProcessType</key>
	<string>Interactive</string>
` + dir + env.String() + `</dict>
</plist>
`
}

// Render returns the agent's file and its text.
func Render(s Spec) (string, string, error) {
	if err := s.check(); err != nil {
		return "", "", err
	}
	return plistPath(s.Name), plist(s), nil
}

// ManagerEnv is empty on macOS: launchd gives an agent no variables of the
// login, so every carried one differs.
func ManagerEnv() (map[string]string, error) { return map[string]string{}, nil }

// Install writes the agent and loads it. Loading runs it once (RunAtLoad).
// A daemon that already runs makes that one exit 0, so start changes
// nothing here.
func Install(s Spec, _ bool) error {
	if err := checkHome(); err != nil {
		return err
	}
	path, text, err := Render(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return installAgent(path, text, loadedAgent(s.Name), launchctl)
}

func installAgent(path, text string, st Status, run func(...string) error) error {
	if st.Running || st.PID != 0 {
		return errors.New("the launch agent is running. Save your work in all panes before you stop the daemon and try again")
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if st.Detail != "not loaded" {
		if st.Detail != "not running" && st.Detail != "exited" {
			return errfmt.Errorf("the launch agent state is %q. Check the service status and try again when the agent stops", st.Detail)
		}
		if err := run("bootout", domain()+"/"+label(st.Name)); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil { //nolint:gosec // launchd reads the agent; it holds no secret
		return err
	}
	if err := run("bootstrap", domain(), path); err != nil {
		if old == nil {
			return errors.Join(err, os.Remove(path))
		}
		return errors.Join(err, os.WriteFile(path, old, 0o600))
	}
	return nil
}

// Uninstall removes the agent. bootout of an agent whose program runs would
// end the daemon, so the file goes and the agent stays loaded until logout.
func Uninstall(name string) error {
	path := plistPath(name)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return os.Remove(path)
}

// Serves reports whether an installed agent of this name serves socket.
func Serves(name, socket string) bool {
	sock, _ := readMarkers(plistPath(name))
	return sameSocket(sock, socket)
}

// Start starts the agent's program.
func Start(name string) error {
	if err := checkHome(); err != nil {
		return err
	}
	if err := launchctl("kickstart", domain()+"/"+label(name)); err == nil {
		return nil
	}
	return launchctl("bootstrap", domain(), plistPath(name))
}

// Get tells how the agent stands.
func Get(name string) Status {
	st := Status{Name: name, Supported: true, Linger: true}
	if u, err := user.Current(); err == nil {
		st.User = u.Username
	}
	path := plistPath(name)
	if _, err := os.Stat(path); err != nil {
		return st
	}
	st.File, st.Installed, st.Enabled = path, true, true
	st.Socket, st.Binary = readMarkers(path)
	if checkHome() != nil {
		return st
	}
	loaded := loadedAgent(name)
	st.Detail, st.Running, st.PID = loaded.Detail, loaded.Running, loaded.PID
	return st
}

// InspectAgent also checks for an agent that remains loaded after uninstall.
func InspectAgent(name string) Status {
	st := Get(name)
	if !st.Installed && checkHome() == nil {
		if _, err := os.Stat(plistPath(name)); os.IsNotExist(err) {
			loaded := loadedAgent(name)
			st.Detail, st.Running, st.PID = loaded.Detail, loaded.Running, loaded.PID
		}
	}
	return st
}

func loadedAgent(name string) Status {
	st := Status{Name: name}
	out, err := childproc.Command("/bin/launchctl", "print", domain()+"/"+label(name)).Output()
	if err == nil {
		for l := range strings.SplitSeq(string(out), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(l), " = "); ok && k == "state" {
				st.Detail = v
				st.Running = v == "running"
			}
			if k, v, ok := strings.Cut(strings.TrimSpace(l), " = "); ok && k == "pid" {
				st.PID, _ = strconv.Atoi(v)
			}
		}
	} else {
		st.Detail = "not loaded"
	}
	return st
}

// UsesLinger reports whether this system has the linger setting.
func UsesLinger() bool { return false }

func unescapeMarker(s string) string { return html.UnescapeString(s) }
