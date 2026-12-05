package session

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

var layoutTapeActions = map[string]string{
	"RotateSplit":         "rotate_split",
	"EqualizeSplits":      "equalize_splits",
	"ToggleTiling":        "toggle_tiling",
	"AddMaster":           "add_master",
	"RemoveMaster":        "remove_master",
	"SwapWithMaster":      "swap_with_master",
	"CycleMasterPosition": "cycle_master_position",
}

func layoutActionOp(name string) (op, mode string, ok bool) {
	switch name {
	case "toggle_tiling":
		return "tiling", "", true
	case "cycle_layout":
		return "next", "", true
	case "rotate_split":
		return "rotate", "", true
	case "equalize_splits":
		return "equalize", "", true
	case "cycle_master_position":
		return "master.position", "", true
	case "add_master":
		return "master.add", "", true
	case "remove_master":
		return "master.remove", "", true
	case "swap_with_master":
		return "master.swap", "", true
	case "scroll_consume":
		return "scroll.consume", "", true
	case "scroll_expel":
		return "scroll.expel", "", true
	case "scroll_move_left":
		return "scroll.moveLeft", "", true
	case "scroll_move_right":
		return "scroll.moveRight", "", true
	case "scroll_cycle_width":
		return "scroll.width", "", true
	case "scroll_maximize":
		return "scroll.max", "", true
	case "scroll_focus_left":
		return "scroll.left", "", true
	case "scroll_focus_right":
		return "scroll.right", "", true
	case "layout_bsp":
		return "mode", ArrangeModeBSP, true
	case "layout_master_stack":
		return "mode", ArrangeModeMaster, true
	case "layout_scrolling":
		return "mode", ArrangeModeScroll, true
	case "layout_off":
		return "mode", ArrangeModeFloating, true
	}
	if side, found := strings.CutPrefix(name, "set_master_position_"); found {
		for _, p := range config.MasterPositions {
			if p == side {
				return "master.position", side, true
			}
		}
	}
	return "", "", false
}

// IsLayoutAction reports whether name is a batch C1 action: one the
// daemon runs as a layout op whatever the layout, or resize_master_grow and
// shrink, which it runs in the split layout only.
func IsLayoutAction(name string) bool {
	if _, _, ok := layoutActionOp(name); ok {
		return true
	}
	return isStepAction(name)
}

func isStepAction(name string) bool {
	switch name {
	case "resize_master_grow", "resize_master_shrink", "resize_height_grow", "resize_height_shrink":
		return true
	}
	return IsPaneSizeAction(name) || IsTilingSchemeAction(name)
}

// IsPaneSizeAction reports whether name sets the focused pane's size in the
// split layout: resize_width_N and resize_height_N, a share of the layout in
// percent, and the left and top edge steps. The daemon runs one with a TUI
// attached only where it arranges the layout itself (daemonArranges).
func IsPaneSizeAction(name string) bool {
	if _, _, ok := paneShareOf(name); ok {
		return true
	}
	_, _, ok := nearEdgeOf(name)
	return ok
}

// IsTilingSchemeAction reports whether name sets the insertion scheme of the
// workspace's split tree: cycle_tiling_scheme or set_tiling_scheme_SCHEME.
func IsTilingSchemeAction(name string) bool {
	_, ok := tilingSchemeOf(name)
	return ok
}

func paneShareOf(name string) (horizontal bool, pct int, ok bool) {
	rest, found := strings.CutPrefix(name, "resize_width_")
	horizontal = found
	if !found {
		if rest, found = strings.CutPrefix(name, "resize_height_"); !found {
			return false, 0, false
		}
	}
	pct, err := strconv.Atoi(rest)
	return horizontal, pct, err == nil && pct >= 10 && pct <= 90 && pct%10 == 0
}

func nearEdgeOf(name string) (horizontal bool, cells int, ok bool) {
	switch name {
	case "resize_master_grow_left":
		return true, 4, true
	case "resize_master_shrink_left":
		return true, -4, true
	case "resize_height_grow_top":
		return false, 2, true
	case "resize_height_shrink_top":
		return false, -2, true
	}
	return false, 0, false
}

type tilingSchemeChoice struct {
	scheme layout.AutoScheme
	next   bool
}

func tilingSchemeOf(name string) (tilingSchemeChoice, bool) {
	if name == "cycle_tiling_scheme" {
		return tilingSchemeChoice{next: true}, true
	}
	if s, found := strings.CutPrefix(name, "set_tiling_scheme_"); found && slices.Contains(config.TilingSchemes, s) {
		return tilingSchemeChoice{scheme: layout.ParseAutoScheme(s)}, true
	}
	return tilingSchemeChoice{}, false
}

func (d *Daemon) headlessArrange(sess *Session, caller *connState, op, mode string) error {
	if caller == nil {
		return errNeedsClient{verb: "Action " + op}
	}
	params := map[string]any{"session": sess.Name(), "op": op}
	if mode != "" {
		params["mode"] = mode
	}
	if _, verr := d.callVerb(caller, "arrange", params); verr != nil {
		return verr
	}
	return nil
}
