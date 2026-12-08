package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTRPSipInTheBrowser opens the page at / of tuios-web with ?trp in
// headless Chrome against a real daemon. sip's terminal carries one pane over
// TRP through the client transport module of tuios-web. Without ?trp the
// module stands aside. With an unknown key TRP refuses and sip falls back to
// its own transport. With the key authorized, the page types into the pane
// and sees the output, holds the pane at the size of a smaller grid, then
// drops the connection and resumes the TRP session and the pane stream.
func TestTRPSipInTheBrowser(t *testing.T) {
	runner, chrome := trpBrowserRunner(t)
	node := trpNode(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	remote := remoteMachine(t)
	trpAuthorize(t, remote, "")
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "call", "new-window", `{"session":"work","name":"web"}`); err != nil {
		t.Fatalf("create the window: %v: %s", err, out)
	}
	addr, _ := startTuiosWeb(t, remote)
	out := filepath.Join(artifactDir(t), "trp-sip")
	cmd := exec.Command(node, "trp-sip.mjs")
	cmd.Dir = runner
	cmd.Env = append(os.Environ(),
		"TUIOS_CHROMIUM="+chrome,
		"TRP_WEB_BASE=http://"+addr+"/",
		"TRP_QUERY=session=work&window=web",
		"TRP_AUTHORIZED_KEYS="+filepath.Join(xdgDir(remote, "HOME"), ".ssh", "authorized_keys"),
		"TRP_OUT="+out,
	)
	done := make(chan struct{})
	var got []byte
	var err error
	go func() {
		got, err = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Minute):
		_ = cmd.Process.Kill()
		<-done
	}
	t.Logf("browser run:\n%s\nartifacts: %s", got, out)
	if err != nil {
		res, _ := os.ReadFile(filepath.Join(out, "result.json"))
		t.Fatalf("ASSERTION: sip over TRP failed: %v\nresult: %s", err, res)
	}
	for _, want := range []string{
		"PASS the plain page stays on its own transport",
		"PASS unknown key refused and the page fell back",
		"PASS connected over TRP",
		"PASS typed and saw the output",
		"PASS the pane follows the grid",
		"PASS resumed after the cut",
		"PASS typed after the resume and saw the output",
	} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("ASSERTION: the browser run has no %q line", want)
		}
	}
	if pane, _ := tuiosCLI(t, remote, "call", "capture-pane", `{"session":"work","window":"web"}`); !strings.Contains(pane, "after-cut-56") {
		t.Fatalf("ASSERTION: the input typed after the resume did not reach the pane on the daemon: %s", pane)
	}
}
