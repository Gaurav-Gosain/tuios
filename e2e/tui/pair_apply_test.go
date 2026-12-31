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

// TestPairAsksWhatTheDeviceMayDo: a new phone pairs in a terminal with no
// --allow. The person chooses one of four answers, and the phone gets that
// list at once. Enter and the end of the input add nothing. A y is no answer
// here, and the question stays. A phone that pairs again keeps its list and
// gets the short question.
//
// Negative control: with the first answer taken for Enter, the phone pairs.
func TestPairAsksWhatTheDeviceMayDo(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	for _, tc := range []struct{ name, typed, allow string }{
		{"everything", "1\n", "[list mail open write respond files transcripts]"},
		{"answer agents", "y\n5\n2\n", "[list mail respond transcripts]"},
		{"only look", " 3 \n", "[list]"},
		{"transfer files", "4\n\n", "[list files]"},
		{"enter", "\n", ""},
		{"end", "\x04", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, hostPub, phoneLine, cfg := pairDaemon(t, "")
			keysPath := filepath.Join(base, "authorized_keys")
			args := []string{"--authorized-keys", keysPath, "--listen", "127.0.0.1:0", "--host-key", hostPub, "--advertise-ssh", "127.0.0.1:2222", "--timeout", "1m"}
			pair := func(typed string) (pairReplyT, map[string]any, string) {
				screen, tty := pairTerminal(t)
				run := startPairStdin(t, base, tty, nil, args...)
				go typeAtTheQuestion(run, screen, typed)
				ph := run.phone(t)
				_, reply, err := post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
				last, _ := run.wait(t, 15*time.Second)
				if err != nil {
					t.Fatalf("no reply: %v\n%s", err, run.stderr)
				}
				return reply, last, run.stderr.String()
			}
			reply, last, asked := pair(tc.typed)
			body, _ := os.ReadFile(cfg)
			keys, _ := os.ReadFile(keysPath)
			_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-choice.txt"), fmt.Appendf(nil, "reply %+v\nresult %v\nstderr:\n%s\nconfig.toml:\n%s", reply, last, asked, body), 0o644)
			for _, want := range []string{"What may phone do on this machine?", "Everything you can do", "See and answer agents", "Only look", "edit allow in [hosts.phone] in config.toml"} {
				if !strings.Contains(asked, want) {
					t.Errorf("ASSERTION: the question does not say %q:\n%s", want, asked)
				}
			}
			for line := range strings.Lines(asked) {
				if len(strings.TrimRight(line, "\n")) > 80 && !strings.Contains(line, "tuios://") && strings.Contains(asked[strings.Index(asked, "A device asks"):strings.Index(asked, "Type 1, 2")], line) {
					t.Errorf("ASSERTION: a line of the question is wider than 80 columns: %q", line)
				}
			}
			if tc.allow == "" {
				if reply.OK || last["ok"] != false || len(keys) != 0 || strings.Contains(string(body), "phone") {
					t.Errorf("ASSERTION: no answer paired the phone: %+v %v\n%s\n%s", reply, last, keys, body)
				}
				return
			}
			if !reply.OK || reply.Waits || last["waits"] != false || fmt.Sprint(last["allow"]) != tc.allow {
				t.Fatalf("ASSERTION: the phone got %v and waits %v, want %s:\n%s", last["allow"], last["waits"], tc.allow, asked)
			}
			_, last, asked = pair("y\n")
			if fmt.Sprint(last["allow"]) != tc.allow || strings.Contains(asked, "What may") {
				t.Errorf("ASSERTION: the phone that pairs again got %v, want %s with the short question:\n%s", last["allow"], tc.allow, asked)
			}
		})
	}
}

// TestPairDropsWhatWasTypedBeforeTheQuestion: keys typed in the terminal
// before the phone asks do not answer the question, with Enter and without it.
// The person then refuses, and nothing is paired.
//
// Negative control: with the waiting input kept, each case pairs the phone.
func TestPairDropsWhatWasTypedBeforeTheQuestion(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	for _, tc := range []struct{ name, before, answer, allow string }{
		{"1 and Enter", "1\n", "\n", ""},
		{"1 without Enter", "1", "\n", ""},
		{"y and Enter", "y\n", "n\n", "list,write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, hostPub, phoneLine, cfg := pairDaemon(t, "")
			keysPath := filepath.Join(base, "authorized_keys")
			args := []string{"--authorized-keys", keysPath, "--listen", "127.0.0.1:0", "--host-key", hostPub, "--advertise-ssh", "127.0.0.1:2222", "--timeout", "1m"}
			if tc.allow != "" {
				args = append(args, "--allow", tc.allow)
			}
			screen, tty := pairTerminal(t)
			run := startPairStdin(t, base, tty, nil, args...)
			ph := run.phone(t)
			if _, err := io.WriteString(screen, tc.before); err != nil {
				t.Fatal(err)
			}
			go typeAtTheQuestion(run, screen, tc.answer)
			_, reply, err := post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
			last, _ := run.wait(t, 15*time.Second)
			body, _ := os.ReadFile(cfg)
			keys, _ := os.ReadFile(keysPath)
			_ = os.WriteFile(filepath.Join(artifactDir(t), "typed-before.txt"), fmt.Appendf(nil, "reply %+v\nresult %v\nstderr:\n%s\nconfig.toml:\n%s", reply, last, run.stderr, body), 0o644)
			if err != nil || !strings.Contains(run.stderr.String(), "A device asks to pair.") {
				t.Fatalf("setup: no question: %v\n%s", err, run.stderr)
			}
			if reply.OK || last["ok"] != false || !strings.Contains(fmt.Sprint(last["error"]), "was not accepted") || len(keys) != 0 || strings.Contains(string(body), "phone") {
				t.Errorf("ASSERTION: keys from before the question answered it: %+v %v\n%s\n%s", reply, last, keys, body)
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

// TestPairYesGivesAnotherKeyTheDefault: the key line of a lost phone is gone
// and its table with write is not. Another key pairs under the name with
// --yes. It gets the default list.
//
// Negative control: with the list of the table taken, the key gets write.
func TestPairYesGivesAnotherKeyTheDefault(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base, hostPub, phoneLine, cfg := pairDaemon(t, "")
	pairAnswered(t, base, hostPub, phoneLine, "list,write", "terminal")
	if err := os.WriteFile(filepath.Join(base, "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, otherLine := keygen(t, filepath.Join(base, "keys"), "other", "-t", "ed25519")
	_, last, stderr := pairAnswered(t, base, hostPub, otherLine, "", "flag")
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-yes.txt"), fmt.Appendf(nil, "result %v\nstderr:\n%s\nconfig.toml:\n%s", last, stderr, body), 0o644)
	if fmt.Sprint(last["allow"]) != "[list mail]" || strings.Contains(string(body), "write\"") {
		t.Errorf("ASSERTION: the other key got %v:\n%s", last["allow"], body)
	}
}

// TestARefusedPairAgainChangesNoFile: config.toml has the table of the phone in
// a form that tuios cannot change. The pairing stops, and the old key and
// config.toml stay, so the old pairing still works.
//
// Negative control: with the keys file written before the config, the old key is
// gone.
func TestARefusedPairAgainChangesNoFile(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base, hostPub, phoneLine, cfg := pairDaemon(t, "")
	keysPath := filepath.Join(base, "authorized_keys")
	pairAnswered(t, base, hostPub, phoneLine, "list", "terminal")
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, id, ok := strings.Cut(string(body), "pair = ")
	if !ok {
		t.Fatalf("setup: no pair id:\n%s", body)
	}
	id, _, _ = strings.Cut(id, "\n")
	inline := "hosts = { phone = { allow = [\"list\"], pair = " + id + " } }\n"
	if err := os.WriteFile(cfg, []byte(inline), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := os.ReadFile(keysPath)
	if err != nil {
		t.Fatal(err)
	}
	run := startPairStdin(t, base, strings.NewReader("y\n"), nil, "--authorized-keys", keysPath, "--listen", "127.0.0.1:0", "--host-key", hostPub,
		"--advertise-ssh", "127.0.0.1:2222", "--timeout", "1m")
	ph := run.phone(t)
	_, reply, err := post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
	_, _ = run.wait(t, 15*time.Second)
	if err != nil || reply.OK || !strings.Contains(run.stderr.String(), "Remove it from the file") {
		t.Errorf("ASSERTION: the pairing did not stop with a reason: %+v %v\n%s", reply, err, run.stderr)
	}
	if after, _ := os.ReadFile(keysPath); string(after) != string(keys) {
		t.Errorf("ASSERTION: authorized_keys changed:\n%s", after)
	}
	if after, _ := os.ReadFile(cfg); string(after) != inline {
		t.Errorf("ASSERTION: config.toml changed:\n%s", after)
	}
}

// TestPairStopsAfterEachWrite: tuios pair ends after each of its writes, with
// the limits of the phone in config.toml or in config.d. The person runs tuios
// config apply there. The old key and the new key get no more than the phone
// had, and the phone pairs again.
//
// Negative control: with a pair id that differs from the key line not taken
// over, the pairing after write 1 is refused.
func TestPairStopsAfterEachWrite(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	const limits = "hold_mail = true\nfiles_roots = [\"/srv/shared\"]\nfiles_read_roots = [\"/srv/shared\"]\n"
	for _, layout := range []string{"config.toml", "config.d"} {
		for _, name := range []string{"phone", "tablet"} {
			t.Run(layout+" "+name, func(t *testing.T) {
				base, hostPub, phoneLine, cfg := pairDaemon(t, "")
				keysPath := filepath.Join(base, "authorized_keys")
				pairAnswered(t, base, hostPub, phoneLine, "list,mail", "terminal")
				if layout == "config.toml" {
					appendFile(t, cfg, limits)
				} else {
					dropIn := filepath.Join(filepath.Dir(cfg), "config.d", "limits.toml")
					mustMkdir(filepath.Dir(dropIn))
					appendFile(t, dropIn, "[hosts.phone]\n"+limits)
				}
				if out, err := tuiosCLI(t, base, "config", "apply"); err != nil {
					t.Fatalf("set the limits: %v\n%s", err, out)
				}
				args := []string{"--authorized-keys", keysPath, "--listen", "127.0.0.1:0", "--host-key", hostPub,
					"--advertise-ssh", "127.0.0.1:2222", "--timeout", "1m", "--name", name}
				for stop := 1; stop <= 4; stop++ {
					run := startPairStdin(t, base, strings.NewReader("y\n"), []string{fmt.Sprintf("TUIOS_TEST_KNOBS=pair_stop=%d", stop)}, args...)
					ph := run.phone(t)
					_, _, _ = post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
					_, _ = run.wait(t, 15*time.Second)
					applied, err := tuiosCLI(t, base, "config", "apply")
					if err != nil {
						t.Fatalf("after write %d: tuios config apply: %v\n%s", stop, err, applied)
					}
					if strings.Contains(applied, "Machine phone may now") || (strings.Contains(applied, "Machine tablet") && !strings.Contains(applied, "Machine tablet may now write files in /srv/shared here")) {
						t.Errorf("ASSERTION: after write %d a machine got more:\n%s", stop, applied)
					}
				}
				last := startPairStdin(t, base, strings.NewReader("y\n"), nil, args...)
				ph := last.phone(t)
				_, reply, err := post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
				_, exitErr := last.wait(t, 15*time.Second)
				shown, _ := tuiosCLI(t, base, "config", "show")
				keys, _ := os.ReadFile(keysPath)
				_ = os.WriteFile(filepath.Join(artifactDir(t), "pair-stops.txt"),
					fmt.Appendf(nil, "reply %+v\nstderr:\n%s\nconfig:\n%s\nkeys:\n%s", reply, last.stderr, shown, keys), 0o644)
				if err != nil || exitErr != nil || !reply.OK || reply.Device != name {
					t.Fatalf("ASSERTION: the phone cannot pair again: %+v %v %v\n%s", reply, err, exitErr, last.stderr)
				}
				if n := strings.Count(string(keys), "stdio-proxy"); n != 1 {
					t.Errorf("ASSERTION: the keys file has %d lines of tuios:\n%s", n, keys)
				}
			})
		}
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

func pairTerminal(t *testing.T) (screen, tty *os.File) {
	t.Helper()
	screen, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tty.Close(); _ = screen.Close() })
	return screen, tty
}

func typeAtTheQuestion(run *pairRun, screen *os.File, text string) {
	give := time.After(20 * time.Second)
	look := time.NewTicker(20 * time.Millisecond)
	defer look.Stop()
	for {
		select {
		case <-give:
			return
		case <-look.C:
			if asked := run.stderr.String(); strings.HasSuffix(asked, "refuse it: ") || strings.HasSuffix(asked, "[y/N] ") {
				_, _ = io.WriteString(screen, text)
				return
			}
		}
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
	var screen *os.File
	switch way {
	case "terminal":
		screen, stdin = pairTerminal(t)
	case "flag":
		args = append(args, "--yes")
	}
	run := startPairStdin(t, base, stdin, nil, args...)
	if screen != nil {
		go typeAtTheQuestion(run, screen, "y\n")
	}
	ph := run.phone(t)
	_, reply, err := post(ph.addr, http.MethodPost, "/v1/pair", pairBody(ph.token, "phone", phoneLine))
	last, exitErr := run.wait(t, 15*time.Second)
	if err != nil || !reply.OK || exitErr != nil {
		t.Fatalf("pairing failed: %+v %v, exit %v\nstderr:\n%s", reply, err, exitErr, run.stderr)
	}
	return reply, last, run.stderr.String()
}
