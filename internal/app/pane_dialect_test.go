package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

// TestADropFollowsTheMachineOfThePane: a pane of this session can run on a
// linked machine. Its program and its folder tell which quotes it reads.
func TestADropFollowsTheMachineOfThePane(t *testing.T) {
	for _, tc := range []struct{ program, harness, cwd, in, want string }{
		{"cmd", "", "/home/ann", "/tmp/a b;touch PROBE;#", "'/tmp/a b;touch PROBE;#'"},
		{"claude.exe", "", `C:\Docs`, `C:\Users\O'Brien\report.png`, `"C:\Users\O'Brien\report.png"`},
		{"cmd.exe", "", `C:\Docs`, `C:\Docs\Q4_$50k.pdf`, `"C:\Docs\Q4_$50k.pdf"`},
		{"", "", `C:\Docs`, `C:\a b&calc`, `"C:/a b&calc"`},
		{"claude", "claude-code", "/home/ann", "/tmp/what's up!.png", `"/tmp/what's up!.png"`},
		{"node", "gemini-cli", "/home/ann", "/tmp/what's up!.png", `"/tmp/what's up!.png"`},
		{"node", "", "/home/ann", "/tmp/what's up!.png", ""},
		{"", "claude-code", "/home/ann", "/tmp/what's up!.png", ""},
	} {
		w, typed := layoutWindow(t, "w1")
		w.Workspace, w.Host, w.Cwd = 1, "box", tc.cwd
		w.ForegroundCmd, w.AgentHarness = tc.program, tc.harness
		m := layoutOS(w)
		m.finishDrop(&pendingDrop{window: "w1", host: "box", paths: []string{tc.in}})
		if got := typed.String(); got != tc.want {
			t.Errorf("ASSERTION: %q in %s gets %q for %q, want %q", tc.program, tc.cwd, got, tc.in, tc.want)
		}
		if tc.want == "" && !strings.Contains(lastMessage(m), "tuios did not paste it") {
			t.Errorf("a refused drop says %q", lastMessage(m))
		}
	}
}

// TestADropPastedAsTextIsQuoted: the dialog of a drop on another machine can
// paste the path in place of the file.
func TestADropPastedAsTextIsQuoted(t *testing.T) {
	w, typed := layoutWindow(t, "w1")
	w.Workspace, w.Host = 1, "box"
	m := layoutOS(w)
	m.transfers.dialog = &copyDialog{kind: copyDialogDrop, drop: &dropAsk{window: "w1", host: "box", paths: []string{"/tmp/a;touch PROBE", "/tmp/b c"}}}
	m.CopyDialogActivate(1)
	if got, want := typed.String(), "'/tmp/a;touch PROBE' '/tmp/b c'"; got != want {
		t.Errorf("ASSERTION: the pane gets %q, want %q", got, want)
	}
}

// TestAPickedHomePathKeepsItsTilde: a quoted ~ is a folder name to a shell.
func TestAPickedHomePathKeepsItsTilde(t *testing.T) {
	for d, want := range map[pastequote.Dialect]string{
		pastequote.Unknown: "~/'my docs/a.txt'",
		pastequote.Csh:     "~/'my docs/a.txt'",
		pastequote.Agent:   "'~/my docs/a.txt'",
	} {
		if text, refusal := pathPickerText(d, "~", "my docs", "a.txt"); text != want {
			t.Errorf("dialect %d gives %q (%s), want %q", d, text, refusal, want)
		}
	}
}
