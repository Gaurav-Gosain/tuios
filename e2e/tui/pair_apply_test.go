package tuie2e

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// TestPairAppliesTheTableOfTheDevice: a yes typed in a terminal gives the
// running daemon the table of that device, and the change of another machine
// in config.toml still waits. A yes from a pipe, or --yes, applies nothing,
// and both the phone and the computer hear that the table waits.
//
// Negative control: with byPerson always true after the question, the yes of
// the pipe applies the table.
func TestPairAppliesTheTableOfTheDevice(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	for _, way := range []string{"terminal", "pipe", "flag"} {
		t.Run(way, func(t *testing.T) {
			base, hostPub, phoneLine, cfg := pairDaemon(t, "")
			appendFile(t, cfg, "\n[hosts.laptop]\nallow = [\"list\", \"respond\"]\n")

			reply, last, stderr := pairAnswered(t, base, hostPub, phoneLine, "list,respond", way)
			applied, err := tuiosCLI(t, base, "config", "apply")
			_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-apply.txt"),
				fmt.Appendf(nil, "reply %+v\nresult %v\nstderr:\n%s\ntuios config apply:\n%s", reply, last, stderr, applied), 0o644)
			if err != nil {
				t.Fatalf("tuios config apply: %v\n%s", err, applied)
			}
			waits := way != "terminal"
			if reply.Waits != waits || last["waits"] != waits {
				t.Errorf("ASSERTION: the phone hears waits %v and the computer %v, want %v", reply.Waits, last["waits"], waits)
			}
			if got := strings.Contains(stderr, "tuios config apply"); got != waits {
				t.Errorf("ASSERTION: tuios pair names the command to run: %v, want %v:\n%s", got, waits, stderr)
			}
			if got := strings.Contains(applied, "Machine phone may now do"); got != waits {
				t.Errorf("ASSERTION: the table of the phone waited: %v, want %v:\n%s", got, waits, applied)
			}
			if !strings.Contains(applied, "Machine laptop may now do") {
				t.Errorf("ASSERTION: the table of the laptop did not wait:\n%s", applied)
			}
		})
	}
}

// TestPairAgainKeepsTheLimits: the person gave the phone one folder and holds
// its mail. The phone pairs again under its name. The limits stay in
// config.toml and in force, and nothing waits, by a yes in a terminal and by a
// yes from a pipe.
//
// Negative control: with the old table removed before the new one is written,
// config.toml has no limit, and the yes of the pipe leaves them waiting.
func TestPairAgainKeepsTheLimits(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	const limits = "hold_mail = true\nfiles_roots = [\"/srv/shared\"]\nfiles_read_roots = [\"/srv/shared\"]\n"
	for _, way := range []string{"terminal", "pipe"} {
		t.Run(way, func(t *testing.T) {
			base, hostPub, phoneLine, cfg := pairDaemon(t, "")
			pairAnswered(t, base, hostPub, phoneLine, "list,mail,files", "terminal")
			appendFile(t, cfg, limits)
			if out, err := tuiosCLI(t, base, "config", "apply"); err != nil {
				t.Fatalf("set the limits: %v\n%s", err, out)
			}
			reply, last, stderr := pairAnswered(t, base, hostPub, phoneLine, "", way)
			after, err := os.ReadFile(cfg)
			if err != nil {
				t.Fatal(err)
			}
			applied, err := tuiosCLI(t, base, "config", "apply")
			_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-again.txt"),
				fmt.Appendf(nil, "reply %+v\nresult %v\nstderr:\n%s\nconfig.toml:\n%s\ntuios config apply:\n%s", reply, last, stderr, after, applied), 0o644)
			if err != nil {
				t.Fatalf("tuios config apply: %v\n%s", err, applied)
			}
			for _, key := range []string{"hold_mail = true", "files_roots = ['/srv/shared']", "files_read_roots = ['/srv/shared']"} {
				if !strings.Contains(strings.ReplaceAll(string(after), "\"", "'"), key) {
					t.Errorf("ASSERTION: config.toml lost %s:\n%s", key, after)
				}
			}
			if reply.Waits || last["waits"] != false || strings.Contains(applied, "Machine phone") {
				t.Errorf("ASSERTION: a part of the table waited. The phone hears %v, the computer %v:\n%s", reply.Waits, last["waits"], applied)
			}
		})
	}
}

// TestPairSaysWhenTheTableWaits: with --yes, waits is true when the table
// gives more than the rights in force, whatever the default for all machines in
// config.toml says, and the command to run is on the screen.
//
// Negative control: with waits from a compare with [hosts."*"] in the file,
// both cases say false.
func TestPairSaysWhenTheTableWaits(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	for _, tc := range []struct{ name, start, later, allow string }{
		{"a removed name with less", "\n[hosts.phone]\nallow = [\"list\"]\npair = \"OLD\"\n", "", "list,mail"},
		{"the default waits too", "\n[hosts.\"*\"]\nallow = [\"list\"]\n", "\n[hosts.\"*\"]\nallow = [\"list\", \"open\"]\n", "list,open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, hostPub, phoneLine, cfg := pairDaemon(t, tc.start)
			if tc.later == "" {
				if out, err := tuiosCLI(t, base, "hosts", "remove", "phone"); err != nil {
					t.Fatalf("remove the phone: %v\n%s", err, out)
				}
			}
			if tc.later != "" {
				body, err := os.ReadFile(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(cfg, []byte(strings.Replace(string(body), tc.start, tc.later, 1)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			reply, last, stderr := pairAnswered(t, base, hostPub, phoneLine, tc.allow, "flag")
			applied, err := tuiosCLI(t, base, "config", "apply")
			_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-waits.txt"),
				fmt.Appendf(nil, "reply %+v\nresult %v\nstderr:\n%s\ntuios config apply:\n%s", reply, last, stderr, applied), 0o644)
			if err != nil {
				t.Fatalf("tuios config apply: %v\n%s", err, applied)
			}
			if !strings.Contains(applied, "Machine phone may now do") {
				t.Fatalf("setup: the table of the phone did not wait:\n%s", applied)
			}
			if !reply.Waits || last["waits"] != true || !strings.Contains(stderr, "tuios config apply") {
				t.Errorf("ASSERTION: the table waited. The phone hears %v, the computer %v:\n%s", reply.Waits, last["waits"], stderr)
			}
		})
	}
}

func pairDaemon(t *testing.T, table string) (base, hostPub, phoneLine, cfg string) {
	t.Helper()
	base, hostPub, phoneLine = pairSetup(t)
	killDaemon(t, base)
	cfg = filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")
	mustMkdir(filepath.Dir(cfg))
	appendFile(t, cfg, table)
	if out, err := tuiosCLI(t, base, "new", "home", "--detach"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	return base, hostPub, phoneLine, cfg
}

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
}

func pairAnswered(t *testing.T, base, hostPub, phoneLine, allow, way string) (pairReplyT, map[string]any, string) {
	t.Helper()
	args := []string{"--authorized-keys", filepath.Join(base, "authorized_keys"), "--listen", "127.0.0.1:0", "--host-key", hostPub,
		"--advertise-ssh", "127.0.0.1:2222", "--timeout", "1m"}
	if allow != "" {
		args = append(args, "--allow", allow)
	}
	var stdin io.Reader = strings.NewReader("y\n")
	switch way {
	case "terminal":
		screen, tty, err := pty.Open()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tty.Close(); _ = screen.Close() })
		if _, err := io.WriteString(screen, "y\n"); err != nil {
			t.Fatal(err)
		}
		stdin = tty
	case "flag":
		args = append(args, "--yes")
	}
	run := startPairStdin(t, base, stdin, nil, args...)
	ph := run.phone(t)
	_, reply, err := post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
	last, exitErr := run.wait(t, 15*time.Second)
	if err != nil || !reply.OK || exitErr != nil {
		t.Fatalf("pairing failed: %+v %v, exit %v\nstderr:\n%s", reply, err, exitErr, run.stderr)
	}
	return reply, last, run.stderr.String()
}
