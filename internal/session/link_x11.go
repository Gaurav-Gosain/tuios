package session

import (
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

var x11ForwardedDisplay = lazyre.New(`^localhost:[0-9]{1,4}\.0$`)

func validX11Env(display, xauth string) bool {
	if display == "" || !x11ForwardedDisplay().MatchString(display) {
		return false
	}
	return filepath.IsAbs(xauth) && !strings.ContainsAny(xauth, "\x00\n")
}

// LinkX11AuthPath is the Xauthority file of the X11 display a link from peer
// forwards, next to the daemon socket, so it is private to the user. The
// name stays the same across redials, so a pane that outlived a dropped link
// finds the new cookie at the same path.
func LinkX11AuthPath(socketPath, peer string) string {
	if peer == "" || !linkPeerPattern().MatchString(peer) {
		peer = "link"
	}
	return filepath.Join(filepath.Dir(socketPath), "x11-"+peer+".auth")
}

func linkX11Env(cs *connState) []string {
	if cs == nil {
		return nil
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.linkX11Display == "" {
		return nil
	}
	return []string{"DISPLAY=" + cs.linkX11Display, "XAUTHORITY=" + cs.linkX11Auth}
}
