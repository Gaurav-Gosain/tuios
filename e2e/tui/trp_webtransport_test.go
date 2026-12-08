package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func trpBrowserRunner(t *testing.T) (dir, chrome string) {
	t.Helper()
	chrome = os.Getenv("TUIOS_CHROMIUM")
	if chrome == "" {
		t.Skip("TUIOS_CHROMIUM names no Chrome to run the page in")
	}
	dir, err := filepath.Abs("../../clienttests")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "@playwright", "test")); err != nil {
		t.Skip("clienttests has no node_modules: run npm ci in clienttests")
	}
	return dir, chrome
}

// TestTRPWebTransportInTheBrowser opens the /trp/ page of tuios-web in
// headless Chrome against a real daemon and tuios server --listen. The page
// first gets refused with its new browser key, connects over WebTransport once
// the key is in authorized_keys, types into a pane and sees the output, then
// drops the connection and resumes the TRP session and the pane stream.
func TestTRPWebTransportInTheBrowser(t *testing.T) {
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
	srv := startTRPServer(t, remote)
	addr, _ := startTuiosWeb(t, remote)
	out := filepath.Join(artifactDir(t), "trp-webtransport")
	cmd := exec.Command(node, "trp-webtransport.mjs")
	cmd.Dir = runner
	cmd.Env = append(os.Environ(),
		"TUIOS_CHROMIUM="+chrome,
		"TRP_WEB_URL=http://"+addr+"/trp/?session=work&window=web&renderer=canvas",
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
		t.Fatalf("ASSERTION: the page over WebTransport failed: %v\nresult: %s\nserver log:\n%s", err, res, trpReadLog(srv.log))
	}
	for _, want := range []string{"PASS unknown key refused", "PASS connected over WebTransport", "PASS typed and saw the output", "PASS resumed after the cut", "PASS typed after the resume and saw the output"} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("ASSERTION: the browser run has no %q line", want)
		}
	}
	log := trpReadLog(srv.log)
	if !strings.Contains(log, "over webtransport") || !strings.Contains(log, "resumed session") {
		t.Fatalf("ASSERTION: the server log shows no session over webtransport and no resumed session:\n%s", log)
	}
	if pane, _ := tuiosCLI(t, remote, "call", "capture-pane", `{"session":"work","window":"web"}`); !strings.Contains(pane, "after-cut-56") {
		t.Fatalf("ASSERTION: the input typed after the resume did not reach the pane on the daemon: %s", pane)
	}
}
