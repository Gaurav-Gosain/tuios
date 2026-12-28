package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type firstUse struct {
	*live
	host, addr string
	server     *exec.Cmd
}

func startFirstUse(t *testing.T, w, h float32) *firstUse {
	t.Helper()
	bin := os.Getenv("TUIOS_BIN")
	if bin == "" {
		t.Skip("TUIOS_BIN is not set")
	}
	base, err := os.MkdirTemp("", "tf")
	if err != nil {
		t.Fatal(err)
	}
	f := &firstUse{live: &live{t: t, base: base, bin: bin}, host: filepath.Join(base, "devhost"), addr: "127.0.0.1:0"}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(k, "TUIOS") && !strings.HasPrefix(k, "XDG_") && !strings.HasPrefix(k, "SSH_") && k != "HOME" && k != "SHELL" && k != "ENV" {
			f.env = append(f.env, kv)
		}
	}
	for _, k := range []string{"XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "HOME"} {
		dir := filepath.Join(base, strings.ToLower(k))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		f.env = append(f.env, k+"="+dir)
	}
	names := filepath.Join(base, "bin")
	if err := os.MkdirAll(names, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bin, filepath.Join(names, "tuios")); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "SHELL=/bin/sh", "PATH="+names+string(os.PathListSeparator)+os.Getenv("PATH"))
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	build(t, root, f.host, "./devhost")
	t.Cleanup(func() {
		f.cli("kill-server")
		_ = os.RemoveAll(base)
	})
	f.must("new", "home", "--detach")
	f.serve()
	t.Cleanup(f.off)

	f.b, err = newBackend(t.TempDir(), func() {
		if f.app != nil {
			f.app.Redraw()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopAll(f.b) })
	f.app = phone.New(f.b, phone.Hooks{}, phone.Settings{})
	f.tt = ui.NewTesterWith(f.app.View, w, h, ui.TesterOptions{Dark: true})
	return f
}

func (f *firstUse) serve() {
	f.t.Helper()
	f.server = exec.Command(f.host, "-dir", f.base, "-listen", f.addr, "-tuios", f.bin)
	f.server.Env = f.env
	out, err := f.server.StderrPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.server.Start(); err != nil {
		f.t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if m := regexp.MustCompile(`listening on (\S+),`).FindStringSubmatch(lines.Text()); m != nil {
			f.addr = m[1]
			break
		}
	}
	go func() { _, _ = io.Copy(io.Discard, out) }()
}

func (f *firstUse) off() {
	_ = f.server.Process.Kill()
	_ = f.server.Wait()
}

func (f *firstUse) pair() (link string, asks <-chan string, answer func(string)) {
	f.t.Helper()
	cmd := exec.Command(f.bin, "pair", "--json", "--accept-local", "--machine", "studio", "--authorized-keys", filepath.Join(f.base, "authorized_keys"),
		"--listen", "127.0.0.1:0", "--host-key", filepath.Join(f.base, "host_key.pub"), "--advertise-ssh", f.addr, "--command", f.bin, "--timeout", "1m")
	cmd.Env, cmd.Dir = f.env, f.base
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	errs, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	var first struct{ URL string }
	r := bufio.NewReader(out)
	line, err := r.ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &first) != nil {
		more, _ := io.ReadAll(errs)
		f.t.Fatalf("tuios pair: %v\n%s%s", err, line, more)
	}
	go func() { _, _ = io.Copy(io.Discard, r) }()
	code := make(chan string, 1)
	go func() {
		for s := bufio.NewScanner(errs); s.Scan(); {
			if _, c, ok := strings.Cut(s.Text(), "Check: "); ok {
				code <- strings.TrimSpace(c)
			}
		}
	}()
	return first.URL, code, func(a string) { _, _ = io.WriteString(in, a+"\n") }
}

func (f *firstUse) types(name, text string) {
	f.t.Helper()
	f.rest()
	f.until("the field "+name, func() bool {
		at, ok := f.tt.AccessByRole(ui.RoleTextField, name)
		if ok {
			f.tt.ClickAt(at.Bounds.Center())
		}
		return ok
	})
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type(text)
	f.rest()
}

func (f *firstUse) says(text string) {
	f.t.Helper()
	f.until("the words "+text, func() bool { return f.tt.HasText(text) })
}

// TestLiveFirstUse: a person opens the app for the first time, pairs with the
// link of the real tuios pair, loses the link and gets it back. The pairing that
// the machine refuses says what to do.
func TestLiveFirstUse(t *testing.T) {
	for _, d := range []struct {
		name string
		w, h float32
	}{{"phone", 393, 852}, {"tablet", 1280, 800}} {
		t.Run(d.name, func(t *testing.T) {
			f := startFirstUse(t, d.w, d.h)
			f.draw()
			t.Logf("first screen: %q", f.tt.Texts())
			f.shot("1-first")
			f.click("Paste the link")
			f.says("Add a machine")
			t.Logf("add: %q", f.tt.Texts())
			f.shot("2-add")

			link, asks, answer := f.pair()
			f.types("Link from tuios pair", link)
			f.click("Connect")
			code := <-asks
			f.says(code[:3] + " " + code[3:])
			f.shot("3-check")
			answer("n")
			f.says("This device was not accepted on studio.")
			t.Logf("refused: %q", f.tt.Texts())
			f.shot("4-refused")

			link, asks, answer = f.pair()
			f.click("Use another link")
			f.types("Link from tuios pair", link)
			f.click("Connect")
			<-asks
			answer("y")
			start := time.Now()
			f.until("the machine is up", func() bool {
				ms := f.b.Snapshot().Machines
				return len(ms) == 1 && ms[0].Up()
			})
			t.Logf("up %d ms after the yes", time.Since(start).Milliseconds())
			f.draw()
			t.Logf("paired: %q", f.tt.Texts())
			f.shot("5-paired")

			f.click("More")
			f.until("the machine is in the list", func() bool { return f.tt.HasText("studio") })
			t.Logf("more: %q", f.tt.Texts())
			f.shot("6-more")
			f.off()
			f.until("the link is lost", func() bool { return !f.b.Snapshot().Machines[0].Up() })
			f.draw()
			f.shot("7-lost")
			for _, name := range f.tt.Texts() {
				if strings.HasPrefix(name, "studio, ") {
					f.click(name)
					break
				}
			}
			f.says("Forget this machine")
			t.Logf("lost: %q", f.tt.Texts())
			f.shot("8-lost-page")
			f.serve()
			start = time.Now()
			f.until("the machine is back", func() bool { return f.b.Snapshot().Machines[0].Up() })
			t.Logf("back after %d ms", time.Since(start).Milliseconds())
			f.shot("9-back")
		})
	}
}
