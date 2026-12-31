package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestSmallPairShowsHowToAccept(t *testing.T) {
	l := newLens("")
	r := pairRig(t, device{w: 320, h: 568, top: 20}, l.hooks(), &pairing{hold: make(chan struct{})})
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.settle()
	l.code.Set("tuios://pair?x")
	r.waits("482 913")
	r.settle()
	cancel := r.box("Cancel")
	for _, words := range []string{"482 913", "Codes match? Accept on studio. If not, tap Cancel."} {
		b, ok := r.Find(words)
		if !ok || b.Y < 20 || b.Y+b.H > cancel.Y-24 {
			t.Errorf("%q at %v must be visible above Cancel at %v", words, b, cancel)
		}
	}
}

func TestSmallTerminalKeepsSessionName(t *testing.T) {
	r := openSet(t, device{w: 320, h: 568, top: 20}, phone.Hooks{}, onlyTerminals(), plainPanes)
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.a.SetTab(phone.TabTerminal)
	r.until("the terminal", func() bool { return r.onScreen("Terminal build") })
	r.tap("logs")
	r.until("last pane", func() bool { return r.onScreen("Last pane") })
	r.settle()
	if b := r.box("Other terminals, web"); b.W < 90 || b.H < 44 {
		t.Errorf("no room for the session name and chevron at %v", b)
	}
	for _, label := range []string{"Last pane", "Find in pane", "New pane", "Pane menu"} {
		if b := r.box(label); min(b.W, b.H) < 44 {
			t.Errorf("%s at %v", label, b)
		}
	}
}

func TestSmallPairShowsFirstHomeChoice(t *testing.T) {
	l := newLens("")
	r := pairRig(t, device{w: 320, h: 568, top: 20}, l.hooks(), &pairing{state: dc.TransportUp})
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.settle()
	l.code.Set("tuios://pair?x")
	r.waits("studio is connected.")
	r.settle()
	label, visible := r.Find("Needs you")
	choice, ok := r.AccessNamed("Needs you, Questions are at the top. Your agents are below.")
	if !visible || label.H < 24 || !ok || choice.Bounds.H < 44 || choice.Bounds.Y+44 > r.box("Open Home").Y {
		t.Errorf("first choice at %v: %q", choice.Bounds, r.Texts())
	}
}

func TestSmallFilesShowSizeAndDate(t *testing.T) {
	r := open(t, device{w: 320, h: 568, top: 20})
	r.SetPreferences(ui.Preferences{TextScale: 1.6})
	r.settle()
	const web = "/home/me/src/web"
	r.f.Tree[web] = []files.Entry{phonetest.Entry(web+"/README.md", 22, 0)}
	r.walk("More", "Files", "web")
	r.waits("README.md")
	r.settle()
	if b, ok := r.Find("22 bytes, just now"); !ok || b.H < 50 {
		t.Errorf("file information at %v needs two lines: %q", b, r.Texts())
	}
	r.walk("README.md")
	r.shows("The site and its sign-in.")
	if b, ok := r.AccessByRole(ui.RoleHeading, "README.md"); !ok || b.UnclippedBounds.H > 40 {
		t.Errorf("file name at %v breaks across lines", b.UnclippedBounds)
	}
}
