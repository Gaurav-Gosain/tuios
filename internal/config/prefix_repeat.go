package config

// DefaultPrefixRepeat is the prefix commands that stay armed when
// keybindings.repeat is unset, so the same key pressed again continues rather
// than being typed into a pane.
//
// They are the ones with a direction or a size: walking panes, moving one,
// resizing one, cycling a width, stepping through workspaces. What they have
// in common is that one press is rarely the whole intention. tmux marks the
// same kind of binding with -r, and all seventeen of its repeatable defaults
// are of this shape.
//
// Nothing destructive is here, and nothing that opens a panel. A second press
// of those is either a mistake or a dismissal, and neither should be made
// easier to do by accident.
var DefaultPrefixRepeat = []string{
	"nudge_window_left",
	"nudge_window_right",
	"nudge_window_up",
	"nudge_window_down",
	"next_window",
	"prev_window",
	"next_workspace",
	"prev_workspace",
	"focus_up",
	"focus_down",
	"resize_master_shrink",
	"resize_master_grow",
	"resize_height_shrink",
	"resize_height_grow",
	"resize_master_shrink_left",
	"resize_master_grow_left",
	"resize_height_shrink_top",
	"resize_height_grow_top",
	"resize_pane_left_5",
	"resize_pane_right_5",
	"resize_pane_up_5",
	"resize_pane_down_5",
	"resize_pane_left_20",
	"resize_pane_right_20",
	"resize_pane_up_20",
	"resize_pane_down_20",
	"move_divider_left_5",
	"move_divider_right_5",
	"move_divider_up_5",
	"move_divider_down_5",
	"move_divider_left_20",
	"move_divider_right_20",
	"move_divider_up_20",
	"move_divider_down_20",
	"prefix_next_attention",
	"prefix_next_finished",
	"terminal_next_window",
	"terminal_prev_window",
	"terminal_focus_left",
	"terminal_focus_right",
	"scroll_cycle_width",
	"scroll_focus_left",
	"scroll_focus_right",
	"scroll_move_left",
	"scroll_move_right",
}
