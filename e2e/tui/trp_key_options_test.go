package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestTRPKeyOptions pairs keys whose authorized_keys lines carry options and
// connects each over tuios://. One case for each class of option, and each
// case has its control: the same step with a key that has no options, so a
// refusal comes from the option and not from a broken server.
//
// What it must do, and how each check could pass wrongly:
//   - command= as tuios pair writes it (stdio-proxy --as phone, restrict):
//     the key connects and lists sessions, but the [hosts.phone] policy holds
//     it. new-window is refused, and list-windows on the far machine itself
//     shows that no window was made, so a refusal by the client cannot pass.
//     A copy of a file is refused. The plain key makes the window and copies.
//   - command= with another command: refused, and the client names command.
//   - from=: a list with 127.0.0.1 lets the key in. A list without it, and a
//     list with it negated, refuse the key and name from.
//   - expiry-time=: a time in the future lets the key in, a time in the past
//     refuses it and names expiry-time.
//   - no-pty: the key calls verbs, but an attach is refused. The plain key
//     attaches and draws the far session in the same way.
//   - An option TRP cannot apply (environment=): refused, named.
//
// The artifact is trp-key-options.txt under artifactDir.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP key options"):
//   - with clientSession.dial in internal/trpserver/server.go dialling the
//     main socket for every key, the test fails at "new-window with the
//     paired key".
//   - with the from= check taken out of keyLimits.check in
//     trp/session/keyopts.go, the test fails at "from= without this address".
//   - with the expiry-time= check taken out of keyLimits.check, the test
//     fails at "expiry-time= in the past".
//   - with the no-pty check taken out of refuseStream in
//     internal/trpserver/server.go, the test fails at "attach with the
//     no-pty key".
//   - with the peer check taken out of receiveFile in
//     internal/trpserver/transfer.go, the test fails at "cp with the paired
//     key".
//   - with keyOptionsNoEffect holding "environment", the test fails at
//     "environment=".
func TestTRPKeyOptions(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	remote := remoteMachine(t)
	dir := filepath.Join(xdgDir(remote, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[hosts.phone]\nallow = [\"list\"]\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}

	var log strings.Builder
	step := func(format string, args ...any) {
		fmt.Fprintf(&log, format+"\n", args...)
	}
	defer func() {
		path := filepath.Join(artifactDir(t), "trp-key-options.txt")
		if err := os.WriteFile(path, []byte(log.String()), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		t.Logf("artifact: %s", path)
	}()

	key := func(name, options string) string {
		base := t.TempDir()
		killDaemon(t, base)
		pub := strings.TrimSpace(trpKey(t, base))
		line := pub + " " + name
		if options != "" {
			line = options + " " + line
		}
		trpAuthorize(t, remote, line+"\n")
		step("key %s: %s", name, strings.Replace(line, pub, "<key>", 1))
		return base
	}
	plain := key("plain", "")
	paired := key("paired", `command="`+tuiosBin+` stdio-proxy --as phone",restrict`)
	shell := key("shell", `command="/bin/sh"`)
	fromIn := key("from-in", `from="10.0.0.0/8,127.0.0.1"`)
	fromOut := key("from-out", `from="192.0.2.1"`)
	fromNeg := key("from-neg", `from="127.0.0.0/8,!127.0.0.1"`)
	future := key("future", `expiry-time="20990101Z"`)
	past := key("past", `expiry-time="20200101Z"`)
	noPTY := key("no-pty", "no-pty")
	env := key("env", `environment="A=b"`)

	srv := startTRPServer(t, remote)
	call := func(base, verb, params string) (string, error) {
		args := []string{"connect", "--pin", srv.pin, srv.uri(""), "--call", verb}
		if params != "" {
			args = append(args, "--params", params)
		}
		return trpCLI(t, base, nil, args...)
	}
	lets := func(what, base string) {
		t.Helper()
		out, err := call(base, "list-sessions", "")
		if err != nil || !strings.Contains(out, `"name":"work"`) {
			t.Fatalf("ASSERTION: %s: list-sessions over TRP: %v: %s", what, err, out)
		}
		step("%s: list-sessions works", what)
	}
	refuses := func(what, base, option string) {
		t.Helper()
		out, err := call(base, "list-sessions", "")
		if err == nil || strings.Contains(out, `"name":"work"`) {
			t.Fatalf("ASSERTION: %s: the key got in: %v: %s", what, err, out)
		}
		if !strings.Contains(out, `option "`+option+`"`) {
			t.Fatalf("ASSERTION: %s: the refusal does not name the option %s: %s", what, option, out)
		}
		step("%s: refused: %s", what, strings.TrimSpace(out))
	}
	window := func(base, name string) (string, error) {
		return call(base, "new-window", `{"session":"work","name":"`+name+`"}`)
	}
	farWindows := func() string {
		out, _ := tuiosCLI(t, remote, "call", "list-windows", `{"session":"work"}`)
		return out
	}

	lets("the plain key", plain)
	if out, err := window(plain, "by-plain"); err != nil || !strings.Contains(farWindows(), `"by-plain"`) {
		t.Fatalf("ASSERTION: new-window with the plain key: %v: %s", err, out)
	}
	step("the plain key: new-window made by-plain")

	lets("the paired key", paired)
	out, err := window(paired, "by-paired")
	if err == nil || strings.Contains(farWindows(), `"by-paired"`) {
		t.Fatalf("ASSERTION: new-window with the paired key went past the [hosts.phone] policy: %v: %s\n%s", err, out, farWindows())
	}
	step("the paired key: new-window refused: %s", strings.TrimSpace(out))
	src := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(src, []byte("trp key options\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := trpCLI(t, plain, nil, "cp", src, srv.uri("/by-plain.txt")); err != nil {
		t.Fatalf("ASSERTION: cp with the plain key: %v: %s", err, out)
	}
	step("the plain key: cp wrote by-plain.txt")
	out, err = trpCLI(t, paired, nil, "cp", src, srv.uri("/by-paired.txt"))
	if _, statErr := os.Stat(filepath.Join(xdgDir(remote, "HOME"), "by-paired.txt")); err == nil || statErr == nil || !strings.Contains(out, "may not copy files") {
		t.Fatalf("ASSERTION: cp with the paired key wrote a file: %v: %s", err, out)
	}
	step("the paired key: cp refused: %s", strings.TrimSpace(out))
	down := filepath.Join(t.TempDir(), "down.txt")
	out, err = trpCLI(t, paired, nil, "cp", srv.uri("/by-plain.txt"), down)
	if _, statErr := os.Stat(down); err == nil || statErr == nil || !strings.Contains(out, "may not copy files") {
		t.Fatalf("ASSERTION: cp from the far machine with the paired key: %v: %s", err, out)
	}
	step("the paired key: cp from the far machine refused: %s", strings.TrimSpace(out))

	refuses("command= with another command", shell, "command")

	lets("from= with this address", fromIn)
	refuses("from= without this address", fromOut, "from")
	refuses("from= with this address negated", fromNeg, "from")

	lets("expiry-time= in the future", future)
	refuses("expiry-time= in the past", past, "expiry-time")

	refuses("environment=", env, "environment")

	lets("the no-pty key", noPTY)
	attach := func(base string) *tuitest.Terminal {
		return startIn(t, base, startOpts{
			args: []string{"connect", "--pin", srv.pin, srv.uri("/work")},
			env:  []string{"SSH_AUTH_SOCK="},
		})
	}
	term := attach(plain)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: attach with the plain key never drew the far session: %v\n%s", err, term.Snapshot())
	}
	step("the plain key: attach drew the far session")
	_ = term.Close()
	term = attach(noPTY)
	code, err := term.WaitExit(uiTimeout)
	screen := term.Screen().Text()
	if err != nil || code == 0 || !strings.Contains(screen, "may not attach") || strings.Contains(screen, "╰──") {
		t.Fatalf("ASSERTION: attach with the no-pty key was not refused with its reason: exit %d, %v\n%s", code, err, term.Snapshot())
	}
	step("the no-pty key: attach refused, exit %d", code)
}
