package theme

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// ButtonHover applies the shared secondary-button hover, press, and keyboard
// focus feedback across every screen.
func ButtonHover() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation: ui.Animation{Duration: MotionFast, Ease: ui.EaseOut},
			Colors:    true,
			Pose:      true,
		}),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Scale(0.97), s.Background(s.Palette.SurfacePressed)),
		s.Focused(s.BorderColor(s.Palette.Accent)),
	)
}

// PrimaryHover applies the shared primary-button hover, press, and keyboard
// focus feedback across every screen.
func PrimaryHover() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation: ui.Animation{Duration: MotionFast, Ease: ui.EaseOut},
			Opacity:   true,
			Pose:      true,
		}),
		s.Hover(s.Opacity(0.92)),
		s.Pressed(s.Scale(0.97), s.Opacity(0.86)),
		s.Focused(s.BorderColor(s.Palette.Accent)),
	)
}

// SoftShadow applies a subtle elevation shadow on light windows and none on
// dark windows, where crisp borders separate floating surfaces.
func SoftShadow() s.Attr {
	return s.Shadow(s.BoxShadow{Y: 2, Blur: 6, Color: s.LightDark(s.RGBA(0, 0, 0, 0.14), s.Transparent)})
}

// FloatShadow is SoftShadow for a pane that lies over other panes: dark windows
// have it too, because there a quiet border alone does not part the two.
func FloatShadow() s.Attr {
	return s.Shadow(s.BoxShadow{Y: 2, Blur: 6, Color: s.LightDark(s.RGBA(0, 0, 0, 0.14), s.RGBA(0, 0, 0, 0.35))})
}

// RowHover applies the shared interactive row hover, subtle press, and focus
// ring across navigation lists, tabs, and icon controls.
func RowHover() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation: ui.Animation{Duration: MotionFast, Ease: ui.EaseOut},
			Colors:    true,
			Pose:      true,
		}),
		s.Hover(s.Background(s.Palette.SurfacePressed)),
		s.Pressed(s.Scale(0.985)),
		s.Focused(s.BorderColor(s.Palette.Accent)),
	)
}

// SidebarWidthFor chooses a sidebar width that prevents crowding on compact
// windows (such as 900x600 or 1440x900 at 150% text) and uses room on
// ultrawide displays.
func SidebarWidthFor(winW float32) float32 {
	switch {
	case winW > 0 && winW < 820:
		return 196
	case winW > 0 && winW < 1020:
		return 216
	case winW >= 1800:
		return 300
	default:
		return SidebarWidth
	}
}

// ListPaneWidthFor chooses the list-column width in Agents, Files, and Review
// so detail content never clips on narrow or scaled windows and expands on
// ultrawide ones.
func ListPaneWidthFor(winW float32) float32 {
	switch {
	case winW > 0 && winW < 820:
		return 196
	case winW > 0 && winW < 1020:
		return 248
	case winW >= 1800:
		return 380
	default:
		return 316
	}
}

// NamedAccentColor maps a named accent (red, green, blue, violet, ...) or hex
// string to a theme-aware accent color.
func NamedAccentColor(name string) s.Color {
	k := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(k, "#") && (len(k) == 7 || len(k) == 4) {
		return s.Hex(k)
	}
	if hue, ok := Accents[k]; ok {
		return s.Oklch(0.68, 0.14, hue)
	}
	switch k {
	case "red", "bright red":
		return Err()
	case "green", "bright green":
		return Ok()
	case "yellow", "amber", "orange", "bright yellow":
		return Need()
	case "blue", "bright blue":
		return s.Oklch(0.68, 0.14, 240)
	case "cyan", "teal", "bright cyan":
		return s.Oklch(0.70, 0.12, 195)
	case "magenta", "purple", "violet", "pink", "bright magenta":
		return Accent()
	default:
		return Accent()
	}
}
