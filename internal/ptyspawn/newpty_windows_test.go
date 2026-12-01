//go:build windows

package ptyspawn

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"
	"golang.org/x/sys/windows"
)

func garbageDLL(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{conptyDLLName, openConsoleName} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not a PE image"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func useConPTYDLL(t *testing.T, dir string) {
	t.Helper()
	prev := sideBySideConPTY
	sideBySideConPTY = func() (*conptyDLL, error) { return loadConPTYDLL(dir) }
	t.Cleanup(func() { sideBySideConPTY = prev })
}

func spawnEcho(t *testing.T, marker string) (xpty.Pty, []string) {
	t.Helper()
	pty, logged, _ := spawnUntil(t, marker, command(os.Getenv("ComSpec"), "/c", "echo "+marker), printed(marker))
	return pty, logged
}

func command(argv ...string) func() *exec.Cmd {
	return func() *exec.Cmd { return exec.Command(argv[0], argv[1:]...) }
}

func printed(marker string) func([]byte) bool {
	return func(out []byte) bool { return bytes.Contains(out, []byte(marker)) }
}

func spawnUntil(t *testing.T, what string, newCmd func() *exec.Cmd, done func([]byte) bool) (xpty.Pty, []string, []byte) {
	t.Helper()
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	pty, cmd, err := Spawn(80, 24, newCmd, logf)
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = pty.Close()
	})

	var (
		mu  sync.Mutex
		out []byte
	)
	got := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 4096)
		answered := 0
		for {
			n, err := pty.Read(buf)
			mu.Lock()
			out = append(out, buf[:n]...)
			seen := append([]byte(nil), out...)
			mu.Unlock()
			for ; bytes.Count(seen, []byte("\x1b[c")) > answered; answered++ {
				_, _ = pty.Write([]byte("\x1b[?62;4;22c"))
			}
			if done(seen) || err != nil {
				got <- seen
				return
			}
		}
	}()
	select {
	case out := <-got:
		if !done(out) {
			t.Fatalf("the pane closed before it printed %s; it printed %q", what, out)
		}
		return pty, logged, out
	case <-time.After(15 * time.Second):
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("the pane never printed %s; it printed %q", what, out)
	}
	return nil, nil, nil
}

func hasSixel(out []byte) bool {
	for i := bytes.Index(out, []byte("\x1bP")); i >= 0; {
		params := bytes.TrimLeft(out[i+2:], "0123456789;")
		if len(params) > 0 && params[0] == 'q' {
			return true
		}
		next := bytes.Index(out[i+2:], []byte("\x1bP"))
		if next < 0 {
			return false
		}
		i += 2 + next
	}
	return false
}

const conptyTestDirEnv = "TUIOS_E2E_CONPTY_DIR"

// TestPaneUsesConPTYDLLWhenPresent is the positive half of the fallback
// tests: with the real DLL in the folder, the pane opens on it, the log names
// it, and a sixel image the guest draws reaches tuios, which the inbox ConPTY
// drops.
//
// The guest is this test binary (TestPaneSixelGuest). It was powershell.exe,
// whose first start on a fresh runner loads the .NET runtime and can take
// longer than the wait, so the test failed when nothing was wrong.
func TestPaneUsesConPTYDLLWhenPresent(t *testing.T) {
	dir := os.Getenv(conptyTestDirEnv)
	if dir == "" {
		t.Skipf("set %s to a folder holding %s and %s from the Microsoft.Windows.Console.ConPTY package", conptyTestDirEnv, conptyDLLName, openConsoleName)
	}
	useConPTYDLL(t, dir)

	guest := func() *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPaneSixelGuest$", "-test.count=1")
		cmd.Env = append(os.Environ(), sixelGuestEnv+"=1")
		return cmd
	}
	pty, logged, out := spawnUntil(t, "a sixel image", guest, hasSixel)
	if _, ok := pty.(*dllPty); !ok {
		t.Fatalf("pane pty is %T, want *dllPty on %s", pty, dir)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "pane on the pseudo console of "+filepath.Join(dir, conptyDLLName)) {
		t.Fatalf("log = %q, want one line naming %s", logged, filepath.Join(dir, conptyDLLName))
	}
	sixel := out[bytes.Index(out, []byte("\x1bP")):]
	t.Logf("sixel reached the master side: %q", sixel[:min(len(sixel), 32)])
}

const sixelGuestEnv = "TUIOS_PTYSPAWN_SIXEL_GUEST"

const sixelImage = "\x1bPq#0;2;100;0;0#0~~~~\x1b\\"

// TestPaneSixelGuest is the guest TestPaneUsesConPTYDLLWhenPresent starts in
// its pane. It turns on VT output on the pane's console, as a program that
// draws images does, writes sixelImage, and stays until the test ends the
// pane.
func TestPaneSixelGuest(t *testing.T) {
	if os.Getenv(sixelGuestEnv) != "1" {
		t.Skip("run by TestPaneUsesConPTYDLLWhenPresent")
	}
	open := func(name string) windows.Handle {
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		return h
	}
	conout, conin := open("CONOUT$"), open("CONIN$")
	var mode uint32
	if err := windows.GetConsoleMode(conout, &mode); err != nil {
		t.Fatalf("GetConsoleMode: %v", err)
	}
	if err := windows.SetConsoleMode(conout, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		t.Fatalf("SetConsoleMode: %v", err)
	}
	if err := windows.WriteFile(conout, []byte(sixelImage), nil, nil); err != nil {
		t.Fatalf("write the image: %v", err)
	}
	buf := make([]byte, 64)
	for {
		var n uint32
		if err := windows.ReadFile(conin, buf, &n, nil); err != nil || n == 0 {
			return
		}
	}
}

// TestPaneOnConPTYDLLFindsProgramLikeInbox starts a program given relative
// to cmd.Dir, or rooted on its drive, on both ConPTYs. CreateProcess
// resolves a relative program against the daemon's current directory, not
// cmd.Dir, so each pane has to make the path absolute itself, and the DLL
// pane has to do it as the inbox pane does.
func TestPaneOnConPTYDLLFindsProgramLikeInbox(t *testing.T) {
	dllDir := os.Getenv(conptyTestDirEnv)
	if dllDir == "" {
		t.Skipf("set %s to a folder holding %s and %s from the Microsoft.Windows.Console.ConPTY package", conptyTestDirEnv, conptyDLLName, openConsoleName)
	}
	root := os.Getenv("SystemRoot")
	vol := filepath.VolumeName(root)
	t.Chdir(vol + `\`)
	elsewhere := filepath.Join(root, "System32")
	forms := []struct{ name, dir, path string }{
		{"relative", root, `System32\cmd.exe`},
		{"relative without extension", root, `System32\cmd`},
		{"rooted on the drive", elsewhere, root[len(vol):] + `\System32\cmd.exe`},
	}
	for _, pane := range []struct {
		name, dir string
		want      func(xpty.Pty) bool
	}{
		{"inbox", t.TempDir(), func(p xpty.Pty) bool { _, ok := p.(*xpty.ConPty); return ok }},
		{"dll", dllDir, func(p xpty.Pty) bool { _, ok := p.(*dllPty); return ok }},
	} {
		for _, form := range forms {
			t.Run(pane.name+"/"+form.name, func(t *testing.T) {
				useConPTYDLL(t, pane.dir)
				marker := "program-found-marker"
				pty, _, _ := spawnUntil(t, marker, func() *exec.Cmd {
					cmd := exec.Command(form.path, "/c", "echo "+marker)
					cmd.Dir = form.dir
					return cmd
				}, printed(marker))
				if !pane.want(pty) {
					t.Fatalf("pane pty is %T, want the %s one", pty, pane.name)
				}
			})
		}
	}
}

func TestConPTYDLLIsNotTakenFromWorkingDirOrPath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		t.Fatal(err)
	}
	beside := filepath.Dir(exe)
	for _, name := range []string{conptyDLLName, openConsoleName} {
		if _, err := os.Stat(filepath.Join(beside, name)); err == nil {
			t.Skipf("the test binary's folder %s already holds a %s, which this test would replace", beside, name)
		}
	}

	planted := t.TempDir()
	garbageDLL(t, planted)
	t.Chdir(planted)
	t.Setenv("PATH", planted+string(os.PathListSeparator)+os.Getenv("PATH"))

	dll, err := exeConPTYDLL()
	if dll != nil || err != nil {
		t.Fatalf("lookup beside the executable found something: dll=%v err=%v", dll, err)
	}

	garbageDLL(t, beside)
	t.Cleanup(func() {
		_ = os.Remove(filepath.Join(beside, conptyDLLName))
		_ = os.Remove(filepath.Join(beside, openConsoleName))
	})
	dll, err = exeConPTYDLL()
	if dll != nil || err == nil || !strings.Contains(err.Error(), "failed to load "+filepath.Join(beside, conptyDLLName)) {
		t.Fatalf("lookup did not find the conpty.dll beside the executable: dll=%v err=%v", dll, err)
	}
}

func TestPaneUsesInboxConPTYWithoutDLL(t *testing.T) {
	useConPTYDLL(t, t.TempDir())

	pty, logged := spawnEcho(t, "inbox-marker")
	if _, ok := pty.(*xpty.ConPty); !ok {
		t.Fatalf("pane pty is %T, want the inbox *xpty.ConPty", pty)
	}
	if len(logged) != 0 {
		t.Fatalf("log = %q, want nothing: a pane with no DLL to try is not an exception", logged)
	}
}

func TestPaneFallsBackToInboxWhenDLLWillNotLoad(t *testing.T) {
	dir := t.TempDir()
	garbageDLL(t, dir)
	useConPTYDLL(t, dir)

	pty, logged := spawnEcho(t, "fallback-marker")
	if _, ok := pty.(*xpty.ConPty); !ok {
		t.Fatalf("pane pty is %T, want the inbox *xpty.ConPty", pty)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "failed to load "+filepath.Join(dir, conptyDLLName)) || !strings.Contains(logged[0], "inbox ConPTY") {
		t.Fatalf("log = %q, want one line naming the refused DLL and the inbox ConPTY", logged)
	}
}

func TestPaneFallsBackToInboxWithoutOpenConsole(t *testing.T) {
	dir := t.TempDir()
	garbageDLL(t, dir)
	if err := os.Remove(filepath.Join(dir, openConsoleName)); err != nil {
		t.Fatal(err)
	}
	useConPTYDLL(t, dir)

	pty, logged := spawnEcho(t, "no-openconsole-marker")
	if _, ok := pty.(*xpty.ConPty); !ok {
		t.Fatalf("pane pty is %T, want the inbox *xpty.ConPty", pty)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], openConsoleName) || !strings.Contains(logged[0], "inbox ConPTY") {
		t.Fatalf("log = %q, want one line naming the missing %s and the inbox ConPTY", logged, openConsoleName)
	}
}
