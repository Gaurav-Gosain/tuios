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
			base, hostPub, phoneLine := pairSetup(t)
			killDaemon(t, base)
			if out, err := tuiosCLI(t, base, "new", "home", "--detach"); err != nil {
				t.Fatalf("start the daemon: %v\n%s", err, out)
			}
			cfg := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")
			mustMkdir(filepath.Dir(cfg))
			f, err := os.OpenFile(cfg, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString("\n[hosts.laptop]\nallow = [\"list\", \"respond\"]\n")
			if cerr := f.Close(); err != nil || cerr != nil {
				t.Fatal(err, cerr)
			}

			args := []string{"--authorized-keys", filepath.Join(base, "authorized_keys"), "--listen", "127.0.0.1:0", "--host-key", hostPub,
				"--advertise-ssh", "127.0.0.1:2222", "--allow", "list,respond", "--timeout", "1m"}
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
			applied, err := tuiosCLI(t, base, "config", "apply")
			_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-apply.txt"),
				fmt.Appendf(nil, "reply %+v\nresult %v\nstderr:\n%s\ntuios config apply:\n%s", reply, last, run.stderr, applied), 0o644)
			if err != nil {
				t.Fatalf("tuios config apply: %v\n%s", err, applied)
			}
			waits := way != "terminal"
			if reply.Waits != waits || last["waits"] != waits {
				t.Errorf("ASSERTION: the phone hears waits %v and the computer %v, want %v", reply.Waits, last["waits"], waits)
			}
			if got := strings.Contains(run.stderr.String(), "tuios config apply"); got != waits {
				t.Errorf("ASSERTION: tuios pair names the command to run: %v, want %v:\n%s", got, waits, run.stderr)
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
