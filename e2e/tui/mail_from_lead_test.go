package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMailFromYourLeadIsMarked is item 2 of the lead's list
// (design/lead-ergonomics.md): a worker read its lead's assignment as another
// agent's data and idled for two hours. Mail from the pane that started the
// reader now reads "from your lead", worked out when it is read, so the hint
// can say such mail directs the work.
//
// How it could pass wrongly, written down first:
//   - the label could follow the from the sender claims: a peer pane and a call
//     from outside every pane both send with --from naming the lead, and
//     neither may be marked;
//   - it could be stored with the message, so a lead that closed stays one:
//     after the lead pane closes, its own earlier mail must read without it;
//   - every mail could be marked: the peer's mail is read in the same listing.
//
// NEGATIVE CONTROL: on main no mail reads "from your lead".
func TestMailFromYourLeadIsMarked(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "crew"
	mustCLI(t, base, "new", sess, "--detach")
	waitForSessionInfo(t, base, sess)
	lead := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "lead", "--no-focus", "--print-id"))
	peer := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "peer", "--no-focus", "--print-id"))
	typeIn := func(pane, line string) {
		t.Helper()
		mustCLI(t, base, "send-text", "-s", sess, "-w", pane, line+"\n")
	}
	for _, p := range []string{lead, peer} {
		typeIn(p, "tuios set-agent-state idle --harness claude-code -m ready")
	}
	waitUntil(t, "the lead pane reads as an agent", 20*time.Second, func() (bool, string) {
		out, _ := tuiosCLI(t, base, "get-agent-state", "-s", sess, "-w", lead)
		return strings.Contains(out, "idle"), out
	})
	started := filepath.Join(base, "started")
	typeIn(lead, "tuios start-agent 'sleep 600' -s "+sess+" --name worker --ready-timeout 3000 > "+started+" 2>&1; echo DONE >> "+started)
	waitForFileText(t, started, func(s string) bool { return strings.Contains(s, "DONE") }, "start-agent never came back in the lead pane")

	sent := filepath.Join(base, "sent")
	typeIn(lead, "tuios send-agent-message -s "+sess+" -w worker 'LEAD-ASSIGNMENT' >> "+sent+" 2>&1")
	typeIn(peer, "tuios send-agent-message -s "+sess+" -w worker --from "+lead+" 'PEER-CLAIMS-LEAD' >> "+sent+" 2>&1")
	mustCLI(t, base, "send-agent-message", "-s", sess, "-w", "worker", "--from", lead, "OUTSIDE-CLAIMS-LEAD")

	var mail string
	waitUntil(t, "the worker has all three mails", 20*time.Second, func() (bool, string) {
		mail, _ = tuiosCLI(t, base, "read-agent-messages", "-s", sess, "-w", "worker")
		return strings.Count(mail, "-CLAIMS-LEAD")+strings.Count(mail, "LEAD-ASSIGNMENT") == 3, mail
	})
	marked := map[string]bool{}
	for _, block := range strings.Split(mail, "\n#") {
		for _, body := range []string{"LEAD-ASSIGNMENT", "PEER-CLAIMS-LEAD", "OUTSIDE-CLAIMS-LEAD"} {
			if strings.Contains(block, body) {
				marked[body] = strings.Contains(block, "from your lead")
			}
		}
	}
	if !marked["LEAD-ASSIGNMENT"] {
		t.Errorf("ASSERTION: the lead's own mail does not read from your lead:\n%s", mail)
	}
	if marked["PEER-CLAIMS-LEAD"] || marked["OUTSIDE-CLAIMS-LEAD"] {
		t.Errorf("ASSERTION: a mail that only claims to be from the lead reads from your lead:\n%s", mail)
	}

	mustCLI(t, base, "close-window", "-s", sess, lead)
	waitUntil(t, "the lead's mail no longer reads from your lead once the lead closed", 20*time.Second, func() (bool, string) {
		after, _ := tuiosCLI(t, base, "read-agent-messages", "-s", sess, "-w", "worker")
		return strings.Contains(after, "LEAD-ASSIGNMENT") && !strings.Contains(after, "from your lead"), after
	})
	saveText(t, "mail-from-lead", mail)
}

// TestMailFromYourLeadCrossesALink starts a worker on build from an agent's
// pane here, with the real CLI and the real proxy. On a link that build pins
// with --as, the lead's mail reads "from your lead" on build and another
// pane's does not. On a link with no pin, the lead's mail names the machine
// and says that it is news, and the person on build is asked to let that
// machine lead.
//
// NEGATIVE CONTROL: on main no mail over a link reads "from your lead".
func TestMailFromYourLeadCrossesALink(t *testing.T) {
	for _, pinned := range []bool{true, false} {
		name := "not pinned"
		if pinned {
			name = "pinned"
		}
		t.Run(name, func(t *testing.T) {
			base, remote := t.TempDir(), remoteMachine(t)
			command := tuiosBin
			if pinned {
				dir := filepath.Join(remote, "XDG_CONFIG_HOME", "tuios")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				table := "[hosts.laptop]\nallow = [\"list\", \"mail\", \"open\", \"write\"]\n"
				if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(table), 0o600); err != nil {
					t.Fatal(err)
				}
				command = filepath.Join(base, "forced-command")
				script := "#!/bin/sh\n[ \"$1\" = stdio-proxy ] && set -- stdio-proxy --as laptop\nexec " + posixQuote(tuiosBin) + " \"$@\"\n"
				if err := os.WriteFile(command, []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			mustCLI(t, remote, "new", "far", "--detach")
			ssh := writeFakeSSHTo(t, base, remote)
			writeOneHostConfig(t, base, command)
			env := []string{"TUIOS_SSH=" + ssh}
			killDaemon(t, base)
			const sess = "crew"
			if out, err := tuiosCLIEnv(t, base, env, "new", sess, "--detach"); err != nil {
				t.Fatalf("start the hub daemon: %v\n%s", err, out)
			}
			waitForHostListing(t, base, func(s string) bool {
				return strings.Contains(s, "build") && strings.Contains(s, "up")
			}, "the hub never reported build up")
			pane := func(name string) string {
				id := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, name, "--no-focus", "--print-id"))
				mustCLI(t, base, "send-text", "-s", sess, "-w", id, "tuios set-agent-state idle --harness claude-code -m ready\n")
				waitUntil(t, name+" reads as an agent", 20*time.Second, func() (bool, string) {
					out, _ := tuiosCLI(t, base, "get-agent-state", "-s", sess, "-w", id)
					return strings.Contains(out, "idle"), out
				})
				return id
			}
			lead, peer := pane("lead"), pane("peer")

			started := filepath.Join(base, "started")
			mustCLI(t, base, "send-text", "-s", sess, "-w", lead, "tuios start-agent 'sleep 600' -s build:far --cwd "+remote+" --name worker --ready-timeout 3000 > "+started+" 2>&1; echo DONE >> "+started+"\n")
			waitForFileText(t, started, func(s string) bool { return strings.Contains(s, "DONE") }, "start-agent never came back in the lead pane")
			if out, _ := tuiosCLI(t, remote, "list-windows", "-s", "far"); !strings.Contains(out, "worker") {
				text, _ := os.ReadFile(started)
				t.Fatalf("start-agent in the lead pane started no worker on build:\n%s\n%s", text, out)
			}
			sent := filepath.Join(base, "sent")
			mustCLI(t, base, "send-text", "-s", sess, "-w", lead, "tuios send-agent-message -s build:far -w worker 'LEAD-ASSIGNMENT' >> "+sent+" 2>&1\n")
			mustCLI(t, base, "send-text", "-s", sess, "-w", peer, "tuios send-agent-message -s build:far -w worker --from "+lead+" 'PEER-CLAIMS-LEAD' >> "+sent+" 2>&1\n")

			var mail string
			waitUntil(t, "the worker has both mails", 20*time.Second, func() (bool, string) {
				mail, _ = tuiosCLI(t, remote, "read-agent-messages", "-s", "far", "-w", "worker")
				return strings.Contains(mail, "LEAD-ASSIGNMENT") && strings.Contains(mail, "PEER-CLAIMS-LEAD"), mail
			})
			for _, block := range strings.Split("\n"+mail, "\n#") {
				marked, news := strings.Contains(block, "from your lead"), strings.Contains(block, "has not let that machine lead agents")
				switch {
				case strings.Contains(block, "LEAD-ASSIGNMENT"):
					if marked != pinned || news == pinned {
						t.Errorf("ASSERTION: the lead's mail over a link that is %s reads:\n%s", name, block)
					}
				case strings.Contains(block, "PEER-CLAIMS-LEAD"):
					if marked || news {
						t.Errorf("ASSERTION: another pane's mail that claims the lead is marked:\n%s", block)
					}
				}
			}
			asks, _ := tuiosCLI(t, remote, "access", "--json")
			if asked := strings.Contains(asks, "link-lead"); asked == pinned {
				t.Errorf("ASSERTION: over a link that is %s, the person was asked is %v:\n%s", name, asked, asks)
			}
			saveText(t, "mail-from-lead-over-a-link-"+strings.ReplaceAll(name, " ", "-"), mail)
		})
	}
}
