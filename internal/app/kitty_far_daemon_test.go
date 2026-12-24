package app

import (
	"encoding/base64"
	"fmt"
	"net"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestFarDaemonPaneCannotNameALocalFile: with tuios connect the daemon runs on
// another machine, and its panes name no host, since they run where it runs. A
// file that such a pane names is on that machine. The client must not read the
// file with that path here. A pane of the local daemon is the control.
func TestFarDaemonPaneCannotNameALocalFile(t *testing.T) {
	for _, far := range []bool{false, true} {
		t.Run(fmt.Sprintf("far=%v", far), func(t *testing.T) {
			r := newRig(t, 1, func(*rig) {
				if !far {
					return
				}
				socket, err := session.GetSocketPath()
				if err != nil {
					t.Fatal(err)
				}
				session.SetRemoteDaemon(&session.RemoteDaemon{
					Name:   "tuios://buildbox",
					Attach: func() (net.Conn, error) { return net.Dial("unix", socket) },
				})
				t.Cleanup(func() { session.SetRemoteDaemon(nil) })
			})
			w := r.m.Windows[0]
			if w.Host != "" {
				t.Fatalf("the pane names host %q, so this test shows nothing", w.Host)
			}
			if got := w.ProcessElsewhere(); got != far {
				t.Errorf("ProcessElsewhere is %v, want %v", got, far)
			}

			kp, host := remoteKitty(t)
			dir := t.TempDir()
			useKittyTempDirs(t, dir)
			path := base64.StdEncoding.EncodeToString([]byte(secretFile(t, dir, "picture")))
			r.m.KittyPassthrough = kp
			r.m.setupKittyPassthrough(w)
			w.LockIO()
			_, err := fmt.Fprintf(w.Terminal, "\x1b_Ga=T,t=f,f=32,s=2,v=2,i=7,q=2;%s\x1b\\", path)
			w.UnlockIO()
			if err != nil {
				t.Fatal(err)
			}
			if data := kp.FlushPending(); len(data) > 0 {
				kp.WriteToHost(data)
			}
			if sent := host.Total() > 0; sent == far {
				t.Errorf("%d bytes went to the terminal for the file", host.Total())
			}
		})
	}
}
