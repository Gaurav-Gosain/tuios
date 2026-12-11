package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestTRPClientRailShowsTheFarHosts attaches a full client over TRP to a
// daemon that has a host of its own, and opens the rail. The rail must list
// the host of the far daemon.
//
// How it could pass wrongly, and what holds each case:
//   - The rail could read the hosts of this machine's daemon: this machine
//     has no host, and tuios hosts here must not name elsewhere.
//   - The attach could go to this machine's daemon: tuios ls here must not
//     list the far session.
func TestTRPClientRailShowsTheFarHosts(t *testing.T) {
	requireReal(t, "a far daemon behind a TRP server")
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	dir := filepath.Join(xdgDir(remote, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "[hosts.elsewhere]\naddr = \"nobody@192.0.2.1\"\nconnect_timeout = 1\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)

	term := startIn(t, base, startOpts{
		args: []string{"connect", "--pin", srv.pin, srv.uri("/work")},
		env:  []string{"SSH_AUTH_SOCK="},
	})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s", err, term.Snapshot())
	}
	toggleSidebarViaPalette(t, term)
	railShows(t, term, hostOpen+" elsewhere")
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "rail-over-trp")
	saveFrame(t, term, "rail-over-trp")

	if out, _ := tuiosCLI(t, base, "hosts"); strings.Contains(out, "elsewhere") {
		t.Fatalf("ASSERTION: this machine's daemon has the host, so the rail could have read it here:\n%s", out)
	}
	if out, _ := tuiosCLI(t, base, "ls"); strings.Contains(out, "work") {
		t.Fatalf("ASSERTION: this machine's daemon holds the session, so the attach did not go over TRP:\n%s", out)
	}
}
