package session

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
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
	return false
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
