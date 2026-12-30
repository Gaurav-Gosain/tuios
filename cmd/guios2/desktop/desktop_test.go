package desktop

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
)

func TestBuildMenuAndFakePlatformDispatch(t *testing.T) {
	reg := actions.NewRegistry()
	var ran []string
	for _, id := range []string{"settings.open", "agents.toggle", "files.toggle", "changes.toggle", "reply.preview", "fan.compare", "navigator.open"} {
		actID := id
		reg.Handle(func() { ran = append(ran, actID) }, actID)
	}
	fake := &Fake{}
	fake.SetMenu(BuildMenu(reg))
	if len(fake.Menu.Sections) < 5 {
		t.Fatalf("expected >= 5 menu sections, got %d", len(fake.Menu.Sections))
	}
	for _, id := range []string{"settings.open", "agents.toggle", "files.toggle", "changes.toggle", "reply.preview", "fan.compare", "navigator.open"} {
		if !fake.ClickMenuItem(id) {
			t.Fatalf("menu item %q not found or not clickable", id)
		}
	}
	if len(ran) != 7 {
		t.Fatalf("expected 7 menu actions fired, got %v", ran)
	}
	ctrl := tray.New(tray.Options{})
	if err := fake.AttachTray(ctrl); err != nil || !fake.TrayAttached {
		t.Fatalf("AttachTray failed: err=%v attached=%v", err, fake.TrayAttached)
	}
	var clickedID, actID, actKey, actText string
	fake.OnNotificationClick(func(id string) { clickedID = id })
	fake.OnNotificationAction(func(id, action, text string) { actID, actKey, actText = id, action, text })
	fake.FireNotificationClick("needs:k1")
	fake.FireNotificationAction("needs:k1", "opt:1", "")
	if clickedID != "needs:k1" || actID != "needs:k1" || actKey != "opt:1" || actText != "" {
		t.Fatalf("unexpected notification callbacks: click=%q action=(%q,%q,%q)", clickedID, actID, actKey, actText)
	}
}
