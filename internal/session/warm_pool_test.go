package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
)

func warmTestCmd(dir string, env ...string) *exec.Cmd {
	c := exec.Command("/bin/bash")
	c.Dir = dir
	c.Env = append([]string{"PATH=/usr/bin:/bin", "TERM=xterm-256color"}, env...)
	return c
}

func TestWarmKeyIgnoresOnlyIdentity(t *testing.T) {
	base := warmKey(warmTestCmd("/tmp"), "a")
	same := warmKey(warmTestCmd("/tmp",
		envvars.PaneID+"=p1", envvars.WindowID+"=p1", envvars.PaneToken+"=tok",
		envvars.PaneGrants+"=read", envvars.Session+"=s1", envvars.SessionRemote+"=r",
		envvars.PaneTTY+"=/dev/pts/9", "HERDR_PANE_ID=h", "HERDR_ENV=1"), "a")
	if same != base {
		t.Fatal("ASSERTION: a pane's identity variables changed the key")
	}
	other := map[string]string{
		"folder":      warmKey(warmTestCmd("/var"), "a"),
		"environment": warmKey(warmTestCmd("/tmp", "SSH_AUTH_SOCK=/x"), "a"),
		"answers":     warmKey(warmTestCmd("/tmp"), "b"),
	}
	args := warmTestCmd("/tmp")
	args.Args = append(args.Args, "-l")
	other["arguments"] = warmKey(args, "a")
	for what, key := range other {
		if key == base {
			t.Errorf("ASSERTION: another %s gave the same key", what)
		}
	}
}

func TestWarmEnvDiff(t *testing.T) {
	have := []string{"PATH=/bin", "TERM=x", envvars.PaneTTY + "=/dev/pts/1", shellinteg.WarmEnv + "=/f", "OLD=1"}
	want := []string{"PATH=/bin", "TERM=x", envvars.PaneID + "=p", envvars.Session + "=s", envvars.PaneTTY + "=/dev/pts/2"}
	set, unset := warmEnvDiff(have, want)
	if !slices.Equal(set, []string{envvars.PaneID + "=p", envvars.Session + "=s"}) {
		t.Errorf("set = %q", set)
	}
	if !slices.Equal(unset, []string{"OLD"}) {
		t.Errorf("unset = %q", unset)
	}
}

func TestWarmableSpawns(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	cases := map[string]struct {
		sp   ptySpawn
		want bool
	}{
		"default shell":  {ptySpawn{windowID: "w"}, true},
		"a command":      {ptySpawn{command: []string{"htop"}}, false},
		"another host":   {ptySpawn{host: "far"}, false},
		"waits for host": {ptySpawn{waitHost: true}, false},
		"restored":       {ptySpawn{restored: &restoreSpec{}}, false},
		"own stdout":     {ptySpawn{stdout: w}, false},
		"extra files":    {ptySpawn{extraFiles: []*os.File{r}}, false},
	}
	for name, c := range cases {
		if got := c.sp.warmable(); got != c.want {
			t.Errorf("%s: warmable = %v, want %v", name, got, c.want)
		}
	}
}

func TestStripTerminalQueries(t *testing.T) {
	keep := "a\x1b[?2004h\x1b[>4;1m\x1b]133;A\x1b\\\x1b[6 q\x1b]0;title\x07\x1b[=5;1u\x1b[22;0tb"
	queries := []string{
		"\x1b[c", "\x1b[0c", "\x1b[>c", "\x1b[6n", "\x1b[?996n", "\x1b[?u", "\x1b[>0q",
		"\x1b[?2026$p", "\x1b[14t", "\x1b[?1;1;0S", "\x1b[?4m",
		"\x1b]11;?\x1b\\", "\x1b]4;1;?\x07", "\x1b]52;c;?\x07",
		"\x1bP+q696e646e\x1b\\", "\x1bP$qm\x1b\\", "\x1b_Gi=31,s=1,v=1,a=q,t=d;AAAA\x1b\\",
	}
	in := keep[:1]
	for _, q := range queries {
		in += q
	}
	in += keep[1:]
	if got := string(stripTerminalQueries([]byte(in))); got != keep {
		t.Fatalf("ASSERTION: stripped to %q, want %q", got, keep)
	}
	cut := "x\x1b]11;"
	if got := string(stripTerminalQueries([]byte(cut))); got != cut {
		t.Fatalf("ASSERTION: a cut sequence became %q", got)
	}
}

// TestWarmPoolFillsTakesAndDrains runs the pool with a real bash: it fills
// a key, hands its shell over with the pane's variables, keeps only the keys
// used last, and stops every shell when it closes.
func TestWarmPoolFillsTakesAndDrains(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	if !warmSupported {
		t.Skip("no warm pool on this platform")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p := newWarmPool()
	p.setDir(t.TempDir())
	p.setSize(1)
	t.Cleanup(p.Close)
	home := t.TempDir()
	tpl := func(dir string) warmTemplate {
		c := warmTestCmd(dir, "HOME="+home)
		c.Path, _ = exec.LookPath("bash")
		return warmTemplate{answer: true, cmd: c, kind: "bash", w: 80, h: 24}
	}
	waitCount := func(n int) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for p.count() != n {
			if time.Now().After(deadline) {
				t.Fatalf("the pool holds %d shells, want %d", p.count(), n)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	p.want("k1", tpl(os.TempDir()), 0)
	waitCount(1)
	var ws *warmShell
	deadline := time.Now().Add(10 * time.Second)
	for ws == nil && time.Now().Before(deadline) {
		if ws = p.take("k1"); ws == nil {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if ws == nil {
		t.Fatal("ASSERTION: take found no ready shell for a filled key")
	}
	if err := ws.hand(append(slices.Clone(ws.env), envvars.PaneID+"=pane-1"), 80, 24, 0, 0); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(ws.envFile); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			b, _ := os.ReadFile(ws.envFile)
			t.Fatalf("ASSERTION: the shell never read its variables file, which holds %q", b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !processAlive(ws.cmd.Process.Pid) {
		t.Fatal("ASSERTION: the take signal ended the shell")
	}
	ws.discardAndWait(time.Second)

	p.want("k2", tpl(home), 0)
	p.want("k3", tpl(filepath.Dir(home)), 0)
	waitCount(2)
	if p.take("k1") != nil {
		t.Fatal("ASSERTION: the pool kept a key past the two used last")
	}
	p.setSize(0)
	if n := p.count(); n != 0 {
		t.Fatalf("ASSERTION: warm_shells = 0 left %d shells", n)
	}
}

func splitLines(s string) []string {
	var out []string
	for len(s) > 0 {
		i := 0
		for i < len(s) && s[i] != '\n' {
			i++
		}
		out = append(out, s[:i])
		if i < len(s) {
			i++
		}
		s = s[i:]
	}
	return out
}

func TestWarmPoolSkipsAnRCThatReadsThePane(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home}
	rc := filepath.Join(home, ".bashrc")
	p := newWarmPool()
	write := func(body string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(rc, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(rc, at, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	write("PS1='x$ '\n", now)
	if file, name, cut := p.rcReadsCut("bash", env); cut {
		t.Fatalf("a plain .bashrc stops pooling: %s %s", file, name)
	}
	write("echo $HERDR_PANE_ID\n", now.Add(time.Second))
	if file, name, cut := p.rcReadsCut("bash", env); !cut || file != rc || name != "HERDR_" {
		t.Fatalf("a .bashrc with HERDR_PANE_ID gave %q %q %v", file, name, cut)
	}
	write("PS1='x$ '\n", now.Add(2*time.Second))
	if _, _, cut := p.rcReadsCut("bash", env); cut {
		t.Fatal("the scan kept an old answer after the .bashrc changed")
	}
	conf := filepath.Join(home, ".config", "fish", "conf.d")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "p.fish"), []byte("set -l s $TUIOS_SESSION\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, name, cut := p.rcReadsCut("fish", env); !cut || name != "TUIOS_SESSION" {
		t.Fatalf("a conf.d file with TUIOS_SESSION gave %q %v", name, cut)
	}
	zdot := t.TempDir()
	if err := os.WriteFile(filepath.Join(zdot, ".zshrc"), []byte("print $TUIOS_WINDOW_ID\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, cut := p.rcReadsCut("zsh", env); cut {
		t.Fatal("zsh read a ZDOTDIR it was not given")
	}
	if _, name, cut := p.rcReadsCut("zsh", append(env, shellinteg.ZDOTDIREnv+"="+zdot)); !cut || name != "TUIOS_WINDOW_ID" {
		t.Fatalf("the user's ZDOTDIR behind the shim gave %q %v", name, cut)
	}
}
