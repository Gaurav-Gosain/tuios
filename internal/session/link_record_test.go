package session

import (
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestRecordingAPaneOnALinkNeedsList: a recording carries everything a pane
// shows, so a link that may move files but not see panes must not start or
// stop one. With list and files the verbs go through.
func TestRecordingAPaneOnALinkNeedsList(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, _ := twoWindowSession(t, d, "work")
	dir := t.TempDir()
	d.SetLinkPolicies(map[string]config.HostConfig{
		"mover":  {Allow: []string{config.LinkAllowFiles}, FilesRoots: []string{dir}},
		"viewer": {Allow: []string{config.LinkAllowList, config.LinkAllowFiles}, FilesRoots: []string{dir}},
	})
	out := filepath.Join(dir, "pane.cast")
	record := map[string]any{"session": "work", "window": a, "out": out}
	stop := map[string]any{"session": "work", "window": a}

	mover := dialLink(t, sp)
	result(t, linkPeer(t, mover, "mover"))
	mustRefuse(t, callP(mover, t, "record-pane", record), ErrVerbForbidden, "record-pane from a link with files but not list")
	mustRefuse(t, callP(mover, t, "stop-recording", stop), ErrVerbForbidden, "stop-recording from a link with files but not list")

	viewer := dialLink(t, sp)
	result(t, linkPeer(t, viewer, "viewer"))
	result(t, callP(viewer, t, "record-pane", record))
	result(t, callP(viewer, t, "stop-recording", stop))
}
