package theme

import (
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// Shared motion durations for guios2. All primary transitions stay under 180 ms
// with calm ease-out curves, zero bounce, and full suppression under ReduceMotion.
const (
	MotionFast = 110 * time.Millisecond
	MotionBase = 150 * time.Millisecond
	MotionPage = 170 * time.Millisecond
)

// Motion attaches tr to an element and disables all animation when the desktop
// requests reduced motion.
func Motion(tr *ui.Transition) s.Attr {
	c := ui.Current()
	return s.Of(
		ui.Animate(tr),
		s.When(func() bool { return c.Preferences().ReduceMotion }, ui.Animate(nil)),
	)
}

// MotionListMove returns the shared list reorder animation, or a zero duration
// animation when reduced motion is enabled.
func MotionListMove() ui.Animation {
	if c := ui.Current(); c != nil && c.Preferences().ReduceMotion {
		return ui.Animation{Duration: time.Nanosecond}
	}
	return ui.Animation{Duration: MotionBase, Ease: ui.EaseOut}
}

// MotionPageStyle animates a full-pane page opening and closing (Agents, Files,
// Review, Preview, Compare).
func MotionPageStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionPage, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(10), s.Scale(0.992)),
		s.Exit(s.Opacity(0), s.Y(6)),
	)
}

// MotionSheetStyle animates sheets, palettes, dialogs, and overlays entering
// and leaving.
func MotionSheetStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(8), s.Scale(0.97)),
		s.Exit(s.Opacity(0), s.Y(5), s.Scale(0.985)),
	)
}

// MotionFadeStyle fades an overlay in place without shifting its layout
// coordinates, keeping interactive buttons fixed while opening.
func MotionFadeStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
		}),
		s.Enter(s.Opacity(0)),
		s.Exit(s.Opacity(0)),
	)
}

// MotionToastStyle animates toasts rising near the foot of the window.
func MotionToastStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(10)),
		s.Exit(s.Opacity(0), s.Y(6)),
	)
}

// MotionWorkspaceStyle animates switching workspaces horizontally in the stage.
func MotionWorkspaceStyle(forward bool) s.Attr {
	enterX, exitX := float32(22), float32(-16)
	if !forward {
		enterX, exitX = -22, 16
	}
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.X(enterX)),
		s.Exit(s.Opacity(0), s.X(exitX)),
	)
}

// MotionPaneStyle animates panes splitting, closing, swapping, and resizing
// without re-laying out terminal content on every frame, while tracking 1:1
// during active split-bar drags.
func MotionPaneStyle(dragging func() bool) s.Attr {
	c := ui.Current()
	tr := &ui.Transition{
		Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
		ExitDuration: MotionFast,
		Opacity:      true,
		Pose:         true,
		Position:     true,
		Size:         true,
		Colors:       true,
	}
	return s.Of(
		ui.Animate(tr),
		s.When(func() bool {
			if c.Preferences().ReduceMotion {
				return true
			}
			return dragging != nil && dragging()
		}, ui.Animate(nil)),
		s.Enter(s.Opacity(0), s.Scale(0.96)),
		s.Exit(s.Opacity(0), s.Scale(0.96)),
	)
}

// MotionSidebarStyle animates the sidebar width folding and unfolding.
func MotionSidebarStyle() s.Attr {
	return Motion(&ui.Transition{
		Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
		ExitDuration: MotionFast,
		Width:        true,
		Opacity:      true,
	})
}

// MotionSidebarInnerStyle slides sidebar content cleanly as it folds or opens
// without reflowing inner text.
func MotionSidebarInnerStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.X(-14)),
		s.Exit(s.Opacity(0), s.X(-14)),
	)
}

// MotionCardMoveStyle flies a matched card smoothly across columns (Working ->
// Needs you -> Done) while crossfading its state tint.
func MotionCardMoveStyle(match any) s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut, Oklab: true},
			ExitDuration: MotionFast,
			Match:        match,
			Fly:          true,
			Opacity:      true,
			Pose:         true,
			Colors:       true,
		}),
		s.Enter(s.Opacity(0), s.Scale(0.97)),
		s.Exit(s.Opacity(0), s.Scale(0.97)),
	)
}

// MotionAnswerStyle animates an agent question card leaving when answered and
// the confirmation entering.
func MotionAnswerStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(8), s.Scale(0.985)),
		s.Exit(s.Opacity(0), s.Y(-6), s.Scale(0.985)),
	)
}

// MotionPillStyle animates small status badges such as Unsaved and Saved.
func MotionPillStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionFast, Ease: ui.EaseOut, Oklab: true},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
			Colors:       true,
		}),
		s.Enter(s.Opacity(0), s.Scale(0.94)),
		s.Exit(s.Opacity(0), s.Scale(0.94)),
	)
}

// MotionColorStyle smoothly crossfades status colors in Oklab (for machine
// connection dots and status labels).
func MotionColorStyle() s.Attr {
	return Motion(&ui.Transition{
		Animation: ui.Animation{Duration: MotionBase, Ease: ui.EaseOut, Oklab: true},
		Colors:    true,
	})
}

// MotionRevealStyle glides inline details (such as host drop recovery buttons)
// into and out of place.
func MotionRevealStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionBase, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(-4)),
		s.Exit(s.Opacity(0), s.Y(-4)),
	)
}

// MotionCountTickStyle animates a changing counter digit gliding smoothly into
// place over MotionFast.
func MotionCountTickStyle() s.Attr {
	return s.Of(
		Motion(&ui.Transition{
			Animation:    ui.Animation{Duration: MotionFast, Ease: ui.EaseOut},
			ExitDuration: MotionFast,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(-4)),
		s.Exit(s.Opacity(0), s.Y(4)),
	)
}
