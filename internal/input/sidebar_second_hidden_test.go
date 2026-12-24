package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestAKeyLeavesASecondSidebarThatIsGone gives the keyboard to the sidebar on
// the right and then makes the terminal too narrow for two. The next key used
// to end in a nil model, and so did each key after it. The keyboard now goes
// back to the panes. While the sidebar is on screen the key stays in it.
func TestAKeyLeavesASecondSidebarThatIsGone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
		stays bool
	}{
		{"on screen", 160, true},
		{"too narrow", 40, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := railOS(t)
			on := true
			o.UserConfig.Appearance.Sidebar.Right = &config.SidebarEdgeConfig{Enabled: &on}
			o.Width = 160
			o.FocusOtherSidebar()
			if !o.SidebarFocusOnSecondary() {
				t.Fatal("the second sidebar did not take the keyboard")
			}
			o.Width = tc.width

			m, _ := HandleKeyPress(press("j"), o)

			if m != o {
				t.Fatalf("the key gave the model %p, want %p", m, o)
			}
			if o.SidebarFocused != tc.stays {
				t.Errorf("SidebarFocused = %v after the key, want %v", o.SidebarFocused, tc.stays)
			}
		})
	}
}
