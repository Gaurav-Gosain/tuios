package keys

// MainActions are the actions main guios runs from a key, the ones its
// which-key card lists. Pass Supports(MainActions) until an app runs its
// own set.
var MainActions = map[string]bool{
	"new_window": true, "close_window": true, "last_pane": true, "next_window": true, "prev_window": true, "toggle_zoom": true,
	"prefix_new_window": true, "window_prefix_new": true,
	"prefix_close_window": true, "window_prefix_close": true,
	"prefix_next_window": true, "window_prefix_next": true,
	"prefix_prev_window": true, "window_prefix_prev": true,
	"prefix_select_0": true, "prefix_fullscreen": true,
	"terminal_focus_left": true, "terminal_focus_right": true, "terminal_focus_up": true, "terminal_focus_down": true,
	"prefix_split_horizontal": true, "prefix_split_vertical": true, "split_horizontal": true, "split_vertical": true,
	"prev_session": true, "next_session": true, "prefix_session_switcher": true, "goto_picker": true, "choose_tree": true,
	"prefix_close_session": true, "prefix_command_palette": true, "prefix_settings": true, "prefix_keybinds": true,
	"prefix_file_search": true, "prefix_selection": true, "multi_copy_mode": true, "prefix_help": true, "nest": true, "prefix_explore": true, "prefix_transfers": true, "toggle_calm": true, "prefix_debug": true, "prefix_tape": true, "prefix_scrollback": true, "copy_last_output": true, "hints": true, "display_panes": true, "prefix_toggle_other_rail": true, "toggle_scratch": true, "prefix_agents_settings": true,
	"prefix_next_finished": true, "next_agent": true, "prev_agent": true, "prefix_jump_notif": true, "prefix_last_message": true,
	"prefix_workspace_switcher": true, "paste_image": true, "paste_buffer": true, "choose_buffer": true,
	"prefix_screenshot": true, "pick_path": true, "edit_scrollback": true, "prefix_rename_window": true, "window_prefix_rename": true, "workspace_prefix_rename": true, "set_note": true, "prefix_review": true, "prefix_inbox": true,
	"prefix_next_attention": true, "prefix_mail": true,
	"toggle_multifocus_active": true, "toggle_multifocus_all": true, "clear_multifocus": true, "toggle_pip": true, "all_windows": true, "agent_subagents": true,
	"inbox_filter": true, "inbox_sort": true, "inbox_mark": true, "inbox_mark_all": true, "inbox_artifact": true,
	"review_next_hunk": true, "review_prev_hunk": true, "review_next_file": true, "review_prev_file": true,
	"review_stage_hunk": true, "review_unstage_hunk": true, "review_stage_file": true, "review_unstage_file": true, "review_undo_stage": true,
	"workspace_prefix_switch_1": true, "workspace_prefix_move_1": true, "new_workspace": true,
	"prev_workspace": true, "next_workspace": true,
	"prefix_workspace": true, "prefix_window": true, "prefix_layout": true, "prefix_minimize": true,
	"workspace_prefix_cancel": true, "window_prefix_cancel": true, "layout_prefix_cancel": true, "minimize_prefix_cancel": true,
	"prefix_toggle_tiling": true, "toggle_tiling": true, "window_prefix_tiling": true, "cycle_layout": true,
	"prefix_rotate_split": true, "rotate_split": true, "prefix_equalize_splits": true, "equalize_splits": true,
	"window_prefix_float":     true,
	"minimize_prefix_focused": true, "minimize_prefix_restore_1": true, "minimize_prefix_restore_all": true,
	"snap_corner_1": true, "snap_corner_2": true, "snap_corner_3": true, "snap_corner_4": true,
	"snap_left": true, "snap_right": true, "snap_fullscreen": true, "unsnap": true,
	"cycle_master_position": true, "swap_with_master": true, "focus_master": true, "add_master": true, "remove_master": true,
	"scroll_focus_left": true, "scroll_focus_right": true, "scroll_move_left": true, "scroll_move_right": true,
	"scroll_cycle_width": true, "scroll_maximize": true, "scroll_consume": true, "scroll_expel": true,

	"nudge_window_left": true, "nudge_window_right": true, "nudge_window_up": true, "nudge_window_down": true,
	"resize_master_grow": true, "resize_master_shrink": true, "resize_height_grow": true, "resize_height_shrink": true,
	"resize_pane_left_5": true, "resize_pane_right_5": true, "resize_pane_up_5": true, "resize_pane_down_5": true,
	"resize_pane_left_20": true, "resize_pane_right_20": true, "resize_pane_up_20": true, "resize_pane_down_20": true,
	"resize_width_50": true, "resize_width_60": true, "resize_width_70": true, "resize_width_80": true, "resize_width_90": true,
	"resize_height_50": true, "resize_height_60": true, "resize_height_70": true, "resize_height_80": true, "resize_height_90": true,
	"close_workspace": true, "last_workspace": true,
}

// Supports returns a Supports function over a set of actions.
func Supports(set map[string]bool) func(string) bool {
	return func(action string) bool { return set[action] }
}
