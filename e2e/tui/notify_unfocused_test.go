package tuie2e

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// An OSC 99 notification sent with o=unfocused is for a person who is not
// looking at the pane. tuios skips it while the pane has focus, and shows it
// once focus has moved to another pane. Local and daemon panes both do this.
func TestNotifyOnlyWhenUnfocused(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		name := "local"
		if daemon {
			name = "daemon"
		}
		t.Run(name, func(t *testing.T) {
			host := &paneHostCopy{}
			base := t.TempDir()
			writeConfig(t, base, "[notifications]\nduration = 30\n")
			term := startIn(t, base, startOpts{cols: 140, rows: 40, out: host, daemonDefault: daemon})
			waitBoot(t, term)
			newWindow(t, term)
			enterTerminalMode(t, term)

			runInShell(t, term, `printf '\033]99;o=unfocused;FOCUSED''NOTE\033\\'; echo SENT''NOW`, "SENTNOW", shellTimeout)
			stayTrue(t, "a notification only for an unfocused pane stays hidden while the pane has focus", time.Second, func() (bool, string) {
				return !strings.Contains(dockRow(term.Screen()), "FOCUSEDNOTE") && !strings.Contains(host.String(), "FOCUSEDNOTE"), term.Snapshot()
			})

			if err := term.SendKeys(`sleep 2; printf '\033]99;o=unfocused;LATER''NOTE\033\\'`, tuitest.Enter); err != nil {
				t.Fatalf("send the delayed notification: %v", err)
			}
			leaveTerminalMode(t, term)
			newWindow(t, term)
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return strings.Contains(dockRow(s), "LATERNOTE")
			}, shellTimeout); err != nil {
				t.Fatalf("a notification only for an unfocused pane never showed after the pane lost focus: %v\n%s", err, term.Snapshot())
			}
		})
	}
}
