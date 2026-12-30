package phone_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestProjectFolderShortcut checks the folder target at normal and doubled text size.
func TestProjectFolderShortcut(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		for _, scale := range []float32{1, 2} {
			r := projects(t, d)
			r.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
			r.settle()
			const name = "Files of web on devbox"
			item, ok := r.AccessByRole(ui.RoleButton, name)
			if !ok || min(item.Bounds.H, item.Bounds.W) < 44 {
				t.Fatalf("%s at %g has no 44 point folder target: %v", d.name, scale, item.Bounds)
			}
			r.tap(name)
			r.asked("open devbox /home/me/src/web")
			r.shows("README.md")
			r.back()
			r.sees("Projects")
		}
	}
}

// TestReadingTargets checks the available width inside the tablet pane and the touch area of each action.
func TestReadingTargets(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		for _, scale := range []float32{1, 2} {
			r := open(t, d, func(b *phonetest.Backend) { b.AddChanges(phonetest.Changes()...) })
			r.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
			r.settle()
			check := func(page string) {
				t.Helper()
				r.settle()
				for _, item := range r.AccessAll() {
					if item.Offscreen || item.Bounds.H <= 0 || item.Bounds.W <= 0 {
						continue
					}
					switch item.Role {
					case ui.RoleButton, ui.RoleSwitch, ui.RoleRadio, ui.RoleTab, ui.RoleMenuItem, ui.RoleLink:
						b := item.UnclippedBounds
						height := float32(43.99)
						if page == "Changes" && item.Selectable && (strings.HasPrefix(item.Name, "Line ") || strings.HasPrefix(item.Name, "Added line ") || strings.HasPrefix(item.Name, "Removed line ")) {
							height = 20*scale + 2
						}
						if strings.TrimSpace(item.Name) == "" || b.H < height || b.W < 43.99 || b.X < -1 || b.X+b.W > d.w+1 {
							t.Errorf("%v at %g, %s: %q has bounds %v", d.name, scale, page, item.Name, b)
						}
					}
				}
			}
			r.settings()
			check("Settings")
			r.a.SetTab(phone.TabHome)
			r.settle()
			phone.Pages()["files"](r.a)
			r.waits("docs")
			check("Files")
			r.walk("README.md")
			r.waits("The site and its sign-in.")
			check("Markdown")
			phone.Pages()["changes"](r.a)
			r.waits("token.go")
			check("Changes")
			r.tap("Line 37: }")
			r.sees("Write note")
			check("Changes")
		}
	}
}

// TestTabletFileHead checks the controls inside the pane beside Home.
func TestTabletFileHead(t *testing.T) {
	r := open(t, aTablet)
	phone.Pages()["files"](r.a)
	r.waits("docs")
	r.walk("go.mod")
	r.asked("view devbox /home/me/src/web/go.mod")
	r.until("file actions", func() bool { return !r.HasText("Reading go.mod") && r.named("Send to an agent") })
	r.settle()
	for _, name := range []string{"More for go.mod", "Save to this device", "Share", "Send to an agent"} {
		visible := false
		for _, item := range r.AccessAll() {
			b := item.UnclippedBounds
			if item.Name == name && b.X > 800 && b.X+b.W <= aTablet.w && min(b.H, b.W) >= 44 && !item.Offscreen {
				visible = true
			}
		}
		if !visible {
			t.Errorf("%s does not fit in the preview", name)
		}
	}
}

// TestLargeProjectFilter brings a selected machine fully into view at twice the text size.
func TestLargeProjectFilter(t *testing.T) {
	r := projects(t, anIPhone)
	r.SetPreferences(ui.Preferences{TextScale: 2, ReduceMotion: true})
	r.settle()
	tab, ok := r.AccessByRole(ui.RoleTab, "laptop")
	if !ok || tab.Offscreen {
		t.Fatal("no machine to select")
	}
	r.ClickAt(tab.Bounds.Center())
	r.settle()
	r.sees("docs-sync")
	r.hides("dark-mode")
	tab, ok = r.AccessByRole(ui.RoleTab, "laptop")
	if !ok || tab.Bounds.W != tab.UnclippedBounds.W || min(tab.Bounds.W, tab.Bounds.H) < 44 {
		t.Errorf("selected machine has bounds %v, want %v", tab.Bounds, tab.UnclippedBounds)
	}
}
