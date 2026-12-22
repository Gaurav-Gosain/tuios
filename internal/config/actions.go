package config

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Action is an action name as config.toml, tape and the protocol spell it.
type Action = string

// RunScope says what runs an action.
type RunScope uint8

const (
	// RunDispatch: the input dispatcher, from any key table that binds it.
	RunDispatch RunScope = iota
	// RunView: the view whose key table holds the action (the Inbox, the
	// review, the rail's lists, copy mode's exit), not the dispatcher.
	RunView
	// RunMotion: a copy-mode motion.
	RunMotion
)

// ActionSpec is one action: its name and the line that describes it. It is
// the one declaration of the action. ActionDescriptions, LookupAction,
// Actions and the handler tables (HandlerTable) are derived from it.
//
// It holds only constants and literals, so the compiler emits actionTable as
// data with no init code. A func or a computed value in it breaks that.
type ActionSpec struct {
	Name Action
	// Desc is one line of plain English, the help and keybinds list text.
	// In a numbered family it holds one %d, the number.
	Desc string
	// Count > 0 makes a numbered family: Name is a prefix, and the actions
	// are Name+"1" to Name+Count.
	Count uint8
	Run   RunScope
	// Hidden keeps the action out of the lists a person reads.
	Hidden bool
	// Aliases are the action's older names. Config, presets, tapes and the
	// protocol may still use one: the loader rewrites a keybinding to Name,
	// and LookupAction, the dispatcher and the registry answer an alias as
	// the action itself.
	Aliases []Action
	// GUI lets the GUI bridge's action command run it (see
	// internal/guibridge). The bridge has no screen, so these are the actions
	// that change the session: its panes, their layout, the workspaces and
	// the focus.
	GUI bool
	// Repeat keeps the prefix armed after the action when
	// keybindings.repeat is unset (DefaultPrefixRepeat): the same key again
	// continues.
	Repeat bool
	// Mobile puts the action on the web client's phone bar.
	Mobile MobileButton
}

// MobileButton is an action's button on the web client's phone bar: its
// label, and its place from the left. A zero Order means no button.
type MobileButton struct {
	Label string
	Order uint8
}

var actionTable = [...]ActionSpec{
	{Name: "file_search", Desc: "Search files below the folder the sidebar shows", Run: RunView},
	{Name: "file_create", Desc: "Files: new file, or a folder with a trailing /"},
	{Name: "file_rename", Desc: "Files: rename this file"},
	{Name: "file_delete", Desc: "Files: delete this file"},
	{Name: "file_delete_forever", Desc: "Files: delete for good, with no trash"},
	{Name: "file_copy", Desc: "Files: copy this file"},
	{Name: "file_cut", Desc: "Files: cut this file"},
	{Name: "file_paste", Desc: "Files: paste into this folder"},
	{Name: "file_open", Desc: "Files: open this folder, or copy this file's path"},
	{Name: "file_edit", Desc: "Files: edit this text file in a new pane"},
	{Name: "file_copy_path", Desc: "Files: copy the path of this file or folder"},
	{Name: "file_quick_look", Desc: "Files: show a preview of this file or folder"},
	{Name: "file_open_system", Desc: "Files: open this file or folder with the system opener"},
	{Name: "path_preview", Desc: "Path: show a preview of the path under the pointer"},
	{Name: "path_edit", Desc: "Path: open the file in the editor, in a new pane on its machine"},
	{Name: "path_open_system", Desc: "Path: open the file with the system app of this machine"},
	{Name: "path_copy_here", Desc: "Path: copy the file of another machine to a folder here"},
	{Name: "path_reveal", Desc: "Path: show the file in the Files view of its machine"},
	{Name: "path_copy", Desc: "Path: copy the path"},
	{Name: "path_copy_far", Desc: "Path: copy the host and the path, as host:path"},
	{Name: "url_open", Desc: "Link: open the web link under the pointer, through a forward for a pane on another machine"},
	{Name: "url_forward", Desc: "Link: forward the port of the link under the pointer from the machine of its pane"},
	{Name: "url_copy", Desc: "Link: copy the web link under the pointer"},
	{Name: "seek_down", Desc: "Preview: move forward in the file", Run: RunView},
	{Name: "seek_up", Desc: "Preview: move back in the file", Run: RunView},
	{Name: "half_down", Desc: "Preview: move half a page forward", Run: RunView},
	{Name: "half_up", Desc: "Preview: move half a page back", Run: RunView},
	{Name: "go_inside", Desc: "Preview: move the keyboard inside the file", Run: RunView},
	{Name: "go_back", Desc: "Preview: move the keyboard back to the list", Run: RunView},
	{Name: "full_size", Desc: "Preview: fill the area of the panes, or go back", Run: RunView},
	{Name: "line_down", Desc: "Preview: move one line forward", Run: RunView},
	{Name: "line_up", Desc: "Preview: move one line back", Run: RunView},
	{Name: "start", Desc: "Preview: go to the start of the file", Run: RunView},
	{Name: "find", Desc: "Preview: search in the file", Run: RunView},
	{Name: "find_next", Desc: "Preview: go to the next match", Run: RunView},
	{Name: "find_prev", Desc: "Preview: go to the match before", Run: RunView},
	{Name: "filmstrip", Desc: "Preview: show the filmstrip of a film, or hide it", Run: RunView},
	{Name: "play_pause", Desc: "Preview: play a GIF or a film, or pause it", Run: RunView},
	{Name: "copy_mode", Desc: "Preview: copy mode on the text, to select and copy it", Run: RunView},
	{Name: "next_view", Desc: "Preview: show the next view of the file", Run: RunView},
	{Name: "select_text", Desc: "Preview: start copy mode at the cursor and select text", Run: RunView},
	{Name: "select_lines", Desc: "Preview: start copy mode at the cursor and select whole lines", Run: RunView},
	{Name: "open_details", Desc: "Preview: open the closed sections of a Markdown file, or the selected row of a folder", Run: RunView},
	{Name: "column_left", Desc: "Preview: move a column left, 1 second back in a film, or up from a folder", Run: RunView},
	{Name: "column_right", Desc: "Preview: move a column right, 1 second on in a film, or into a folder row", Run: RunView},
	{Name: "go_to", Desc: "Preview: go to a line", Run: RunView},
	{Name: "zoom_in", Desc: "Preview: zoom in on the picture", Run: RunView},
	{Name: "zoom_out", Desc: "Preview: zoom out of the picture", Run: RunView},
	{Name: "zoom_fit", Desc: "Preview: fit the picture in the panel", Run: RunView},
	{Name: "zoom_actual", Desc: "Preview: show the picture at 100%", Run: RunView},
	{Name: "wrap", Desc: "Preview: wrap long lines, or cut them", Run: RunView},
	{Name: "open_editor", Desc: "Preview: open the file in your editor, in a new pane", Run: RunView},
	{Name: "parent", Desc: "Preview: show the folder above, or the folder of the file", Run: RunView},
	{Name: "reveal_in_rail", Desc: "Preview: show this folder in the rail's files section", Run: RunView},
	{Name: "selection_copy", Desc: "Agents view: copy the selected text"},
	{Name: "selection_copy_markdown", Desc: "Agents view: copy the selected entries as Markdown"},
	{Name: "selection_search", Desc: "Agents view: search the thread for the selected text"},
	{Name: "end", Desc: "Preview: go to the end of the file", Run: RunView},
	{Name: "file_send", Desc: "Files: send this file or folder to a host"},
	{Name: "file_insert_path", Desc: "Files: paste the path into the focused pane"},
	{Name: "transfers_down", Desc: "Copies: next copy", Run: RunView},
	{Name: "transfers_up", Desc: "Copies: previous copy", Run: RunView},
	{Name: "transfers_pause", Desc: "Copies: pause or go on with the copy", Run: RunView},
	{Name: "transfers_cancel", Desc: "Copies: cancel the copy, after a question", Run: RunView},
	{Name: "transfers_retry", Desc: "Copies: try a failed copy again", Run: RunView},
	{Name: "transfers_clear", Desc: "Copies: remove the copies that ended", Run: RunView},
	{Name: "transfers_answer", Desc: "Copies: answer a copy that waits for an answer", Run: RunView},
	{Name: "transfers_close", Desc: "Copies: close the panel", Run: RunView},
	{Name: "files_down", Desc: "Files: next row", Run: RunView},
	{Name: "files_up", Desc: "Files: previous row", Run: RunView},
	{Name: "files_page_down", Desc: "Files: down a page", Run: RunView},
	{Name: "files_page_up", Desc: "Files: up a page", Run: RunView},
	{Name: "files_top", Desc: "Files: first row", Run: RunView},
	{Name: "files_bottom", Desc: "Files: last row", Run: RunView},
	{Name: "files_open", Desc: "Files: go into the folder, or show the file", Run: RunView},
	{Name: "files_parent", Desc: "Files: go to the folder above", Run: RunView},
	{Name: "files_home", Desc: "Files: go to the home folder", Run: RunView},
	{Name: "files_go_to", Desc: "Files: go to a folder on any machine", Run: RunView},
	{Name: "files_find", Desc: "Files: find a file below this folder", Run: RunView},
	{Name: "files_filter", Desc: "Files: filter this folder as you type", Run: RunView},
	{Name: "files_quick_look", Desc: "Files: show or hide quick look beside the list", Run: RunView},
	{Name: "files_fill", Desc: "Files: quick look fills the view, or gives the room back", Run: RunView},
	{Name: "files_hidden", Desc: "Files: show or hide hidden files", Run: RunView},
	{Name: "files_sort", Desc: "Files: sort by name, size or time", Run: RunView},
	{Name: "files_sort_reverse", Desc: "Files: reverse the sort", Run: RunView},
	{Name: "files_edit", Desc: "Files: edit the file in a new pane on its machine", Run: RunView},
	{Name: "files_open_system", Desc: "Files: open with the system", Run: RunView},
	{Name: "files_insert_path", Desc: "Files: type the path into the pane the view came from", Run: RunView},
	{Name: "files_copy_path", Desc: "Files: copy the path", Run: RunView},
	{Name: "files_close", Desc: "Files: close the view", Run: RunView},
	{Name: "files_mark", Desc: "Files: mark the row and go to the next", Run: RunView},
	{Name: "files_mark_all", Desc: "Files: mark every row, or none", Run: RunView},
	{Name: "files_copy", Desc: "Files: copy the marked rows to the other side", Run: RunView},
	{Name: "files_move", Desc: "Files: move the marked rows to the other side", Run: RunView},
	{Name: "files_yank", Desc: "Files: take the marked rows for a paste", Run: RunView},
	{Name: "files_paste", Desc: "Files: paste a copy here", Run: RunView},
	{Name: "files_paste_move", Desc: "Files: move what was taken to here", Run: RunView},
	{Name: "files_rename", Desc: "Files: rename the row", Run: RunView},
	{Name: "files_new", Desc: "Files: new file, or a folder with a name that ends in /", Run: RunView},
	{Name: "files_trash", Desc: "Files: move to the trash", Run: RunView},
	{Name: "files_undo", Desc: "Files: undo the last rename, move, trash or new folder", Run: RunView},
	{Name: "files_two_sides", Desc: "Files: one side or two", Run: RunView},
	{Name: "files_other_side", Desc: "Files: the keys go to the other side", Run: RunView},
	{Name: "files_prev_tab", Desc: "Files: previous tab", Run: RunView},
	{Name: "files_next_tab", Desc: "Files: next tab", Run: RunView},
	{Name: "files_new_tab", Desc: "Files: open a tab on this folder", Run: RunView},
	{Name: "files_close_tab", Desc: "Files: close the tab", Run: RunView},
	{Name: "files_narrow", Desc: "Files: move the divider left", Run: RunView},
	{Name: "files_widen", Desc: "Files: move the divider right", Run: RunView},
	{Name: "files_zoom", Desc: "Files: show the side with the keys alone, or both", Run: RunView},
	{Name: "files_machine", Desc: "Files: show this side on another machine", Run: RunView},
	{Name: "files_review", Desc: "Files: review the changed file under the cursor", Run: RunView},
	{Name: "files_tab_1", Desc: "Files: go to tab 1", Run: RunView},
	{Name: "files_tab_2", Desc: "Files: go to tab 2", Run: RunView},
	{Name: "files_tab_3", Desc: "Files: go to tab 3", Run: RunView},
	{Name: "files_tab_4", Desc: "Files: go to tab 4", Run: RunView},
	{Name: "files_tab_5", Desc: "Files: go to tab 5", Run: RunView},
	{Name: "files_tab_6", Desc: "Files: go to tab 6", Run: RunView},
	{Name: "files_tab_7", Desc: "Files: go to tab 7", Run: RunView},
	{Name: "files_tab_8", Desc: "Files: go to tab 8", Run: RunView},
	{Name: "files_tab_9", Desc: "Files: go to tab 9", Run: RunView},
	{Name: "help_next", Desc: "Hover help: explain the next component", Run: RunView},
	{Name: "help_prev", Desc: "Hover help: explain the previous component", Run: RunView},
	{Name: "help_deeper", Desc: "Hover help: explain the next part of the component", Run: RunView},
	{Name: "help_shallower", Desc: "Hover help: explain the previous part, or the whole component", Run: RunView},
	{Name: "help_scroll_up", Desc: "Hover help: scroll the explanation up", Run: RunView},
	{Name: "help_scroll_down", Desc: "Hover help: scroll the explanation down", Run: RunView},
	{Name: "help_keys", Desc: "Hover help: show every key of the target, or its main keys", Run: RunView},

	{Name: "list_up", Desc: "Lists: up one row", Run: RunView},
	{Name: "list_down", Desc: "Lists: down one row", Run: RunView},
	{Name: "list_page_up", Desc: "Lists: up a page", Run: RunView},
	{Name: "list_page_down", Desc: "Lists: down a page", Run: RunView},
	{Name: "list_first", Desc: "Lists: first row", Run: RunView},
	{Name: "list_last", Desc: "Lists: last row", Run: RunView},

	{Name: "inbox_down", Desc: "Agents view: next row", Run: RunView},
	{Name: "inbox_up", Desc: "Agents view: previous row", Run: RunView},
	{Name: "inbox_page_down", Desc: "Agents view: ten rows down", Run: RunView},
	{Name: "inbox_page_up", Desc: "Agents view: ten rows up", Run: RunView},
	{Name: "inbox_first", Desc: "Agents view: first row", Run: RunView},
	{Name: "inbox_last", Desc: "Agents view: last row", Run: RunView},
	{Name: "inbox_go", Desc: "Agents view: go to the agent's pane and close the view, or open the mail", Run: RunView},
	{Name: "inbox_peek", Desc: "Agents view: read the prompt here and answer it", Run: RunView},
	{Name: "inbox_dismiss", Desc: "Agents view: dismiss what needs you on the row", Run: RunView},
	{Name: "inbox_reply", Desc: "Agents view: reply to the agent or the mail", Run: RunView},
	{Name: "inbox_resume", Desc: "Agents view: resume the conversation in its pane, or every marked one", Run: RunView},
	{Name: "inbox_pass_on", Desc: "Agents view: pass held mail on to the agent it was for", Run: RunView},
	{Name: "inbox_let_lead", Desc: "Agents view: let the lead agent answer the start-up prompts of the agents it started", Run: RunView},
	{Name: "inbox_trust_repo", Desc: "Agents view: trust every work folder of the repository an agent asks about", Run: RunView},
	{Name: "inbox_filter", Desc: "Agents view: show only what needs you, then each kind, then every agent", Run: RunView},
	{Name: "inbox_select", Desc: "Agents view: search the agents, with selector terms such as harness:codex", Run: RunView},
	{Name: "inbox_mailbox", Desc: "Agents view: open the whole mailbox", Run: RunView},
	{Name: "inbox_close", Desc: "Agents view: close", Run: RunView},
	{Name: "inbox_escape", Desc: "Agents view: go back one step: out of the region, then the search, then the view", Run: RunView},
	{Name: "inbox_region_next", Desc: "Agents view: focus the next region: list, focus, reply, side column", Run: RunView},
	{Name: "inbox_region_prev", Desc: "Agents view: focus the region before", Run: RunView},
	{Name: "inbox_next_needs", Desc: "Agents view: go to the next agent that needs you", Run: RunView},
	{Name: "inbox_list_narrower", Desc: "Agents view: make the list narrower", Run: RunView},
	{Name: "inbox_list_wider", Desc: "Agents view: make the list wider", Run: RunView},
	{Name: "inbox_side", Desc: "Agents view: hide the side column, or show it again", Run: RunView},
	{Name: "inbox_zoom", Desc: "Agents view: show the focused region alone, or the whole view again", Run: RunView},
	{Name: "inbox_write", Desc: "Agents view: write a reply to the selected agent", Run: RunView},
	{Name: "inbox_sort", Desc: "Agents view: group by state, session, machine or project, or step the sort", Run: RunView},
	{Name: "inbox_view_pane", Desc: "Agents view: zoom the selected agent's pane, and come back with the same key", Run: RunView},
	{Name: "inbox_review", Desc: "Agents view: review the changes in the agent's pane", Run: RunView},
	{Name: "inbox_snooze", Desc: "Agents view: snooze what needs you on the row, then 1 to 4 for how long", Run: RunView},
	{Name: "inbox_undo", Desc: "Agents view: undo the last dismiss, snooze or settle", Run: RunView},
	{Name: "inbox_settle", Desc: "Agents view: settle the agent, or every marked one. Put away until it needs you", Run: RunView},
	{Name: "inbox_show_snoozed", Desc: "Agents view: show or hide the snoozed rows", Run: RunView},
	{Name: "inbox_deny_reason", Desc: "Agents view: reject the approval or plan and say why", Run: RunView},
	{Name: "inbox_new_agent", Desc: "Agents view: start a new agent", Run: RunView},
	{Name: "inbox_detail_down", Desc: "Agents view: scroll the card down", Run: RunView},
	{Name: "inbox_detail_up", Desc: "Agents view: scroll the card up", Run: RunView},
	{Name: "inbox_reject", Desc: "Agents view: reject the held approval, or keep the plan planning", Run: RunView},
	{Name: "inbox_allow", Desc: "Agents view: allow the held approval once, or approve the plan", Run: RunView},
	{Name: "inbox_allow_always", Desc: "Agents view: always allow the held approval", Run: RunView},
	{Name: "inbox_open", Desc: "Agents view: open the focus on a narrow screen, or show every row of a long group", Run: RunView},
	{Name: "inbox_back", Desc: "Agents view: go back from the focus on a narrow screen", Run: RunView},
	{Name: "inbox_help", Desc: "Agents view: show every key", Run: RunView},
	{Name: "inbox_mark", Desc: "Agents view: mark the agent or Resume row for a bulk answer", Run: RunView},
	{Name: "inbox_mark_all", Desc: "Agents view: mark every agent shown, or clear the marks", Run: RunView},
	{Name: "inbox_tab_prev", Desc: "Agents view: the focus's tab to the left", Run: RunView},
	{Name: "inbox_tab_next", Desc: "Agents view: the focus's tab to the right", Run: RunView},
	{Name: "inbox_expand", Desc: "Agents view: show every line of every card in the thread, or fold them again", Run: RunView},
	{Name: "inbox_code_wrap", Desc: "Agents view: wrap the long lines of the thread's code blocks, or cut them again", Run: RunView},
	{Name: "inbox_code_left", Desc: "Agents view: scroll the lowest wide code block on screen to the left", Run: RunView},
	{Name: "inbox_code_right", Desc: "Agents view: scroll the lowest wide code block on screen to the right", Run: RunView},
	{Name: "inbox_code_copy", Desc: "Agents view: copy the code of the lowest code block on screen", Run: RunView},
	{Name: "inbox_block_source", Desc: "Agents view: show the lowest diagram on screen as its source, or as the diagram again", Run: RunView},
	{Name: "inbox_block_picture", Desc: "Agents view: draw the lowest Mermaid diagram on screen as a picture, or as text", Run: RunView},
	{Name: "inbox_fold", Desc: "Agents view: fold or open the group of the row under the cursor", Run: RunView},
	{Name: "inbox_pin", Desc: "Agents view: pin the agent under the cursor to the top of its group, or unpin it", Run: RunView},
	{Name: "inbox_prompt_prev", Desc: "Agents view: show the thread's previous prompt at the top", Run: RunView},
	{Name: "inbox_prompt_next", Desc: "Agents view: show the thread's next prompt at the top", Run: RunView},
	{Name: "inbox_child", Desc: "Agents view: select the next agent a card in the thread started or sent mail to. Enter opens its thread", Run: RunView},
	{Name: "inbox_jump_back", Desc: "Agents view: go back to the thread you opened another agent from", Run: RunView},
	{Name: "inbox_compare", Desc: "Agents view: compare the attempts of the fan under the cursor, ask a judge, keep one", Run: RunView},
	{Name: "inbox_board", Desc: "Agents view: show the task board, or the agents again", Run: RunView},
	{Name: "inbox_take", Desc: "Agents view: take the card for the focused pane", Run: RunView},
	{Name: "inbox_ship", Desc: "Agents view: Ready to merge: commit, push or open a pull request for the card in review", Run: RunView},
	{Name: "inbox_stage_prev", Desc: "Agents view: move the card to the stage before", Run: RunView},
	{Name: "inbox_stage_next", Desc: "Agents view: move the card to the stage after", Run: RunView},
	{Name: "inbox_board_layout", Desc: "Agents view: show the board as columns or as a list", Run: RunView},
	{Name: "inbox_dispatch_mode", Desc: "Agents view: on the board, turn task dispatch from manual to pull to auto", Run: RunView},
	{Name: "inbox_dispatch_pause", Desc: "Agents view: pause all task dispatch, or start it again", Run: RunView},
	{Name: "inbox_view_list", Desc: "Agents view: show the agents as a column or as a strip above the focus", Run: RunView},
	{Name: "inbox_artifact", Desc: "Agents view: open what the agent has shown, such as a TML form, and use it", Run: RunView},

	{Name: "agent_unread", Desc: "Agents: mark the pane's finished turn unread", Run: RunView},
	{Name: "agent_snooze", Desc: "Agents: snooze what needs you in the pane", Run: RunView},
	{Name: "agent_reply", Desc: "Agents: reply to the agent", Run: RunView},
	{Name: "agent_review", Desc: "Agents: review the pane's changes", Run: RunView},
	{Name: "agent_subagents", Desc: "Agents: open or close the subagent rows", Run: RunView},
	{Name: "agent_cancel_queued", Desc: "Agents: drop the newest queued message", Run: RunView},
	{Name: "peek_approve", Desc: "Prompt: approve", Run: RunView},
	{Name: "peek_approve_always", Desc: "Prompt: approve and do not ask again", Run: RunView},
	{Name: "peek_deny", Desc: "Prompt: reject", Run: RunView},
	{Name: "peek_type", Desc: "Prompt: type an answer", Run: RunView},
	{Name: "peek_read_again", Desc: "Prompt: read the prompt again", Run: RunView},
	{Name: "peek_go", Desc: "Prompt: go to the pane", Run: RunView},
	{Name: "peek_back", Desc: "Prompt: back to the agents view", Run: RunView},
	{Name: "mail_down", Desc: "Mailbox: next thread", Run: RunView},
	{Name: "mail_up", Desc: "Mailbox: previous thread", Run: RunView},
	{Name: "mail_page_down", Desc: "Mailbox: ten threads down, or a page of the open thread", Run: RunView},
	{Name: "mail_page_up", Desc: "Mailbox: ten threads up, or a page of the open thread", Run: RunView},
	{Name: "mail_open", Desc: "Mailbox: open the thread, or reply in an open one", Run: RunView},
	{Name: "mail_reply", Desc: "Mailbox: reply in the open thread", Run: RunView},
	{Name: "mail_focus_pane", Desc: "Mailbox: go to the pane that last wrote", Run: RunView},
	{Name: "mail_copy", Desc: "Mailbox: copy the message in view, as it was sent", Run: RunView},
	{Name: "mail_new", Desc: "Mailbox: write a new message to an agent", Run: RunView},
	{Name: "mail_back", Desc: "Mailbox: back, or close", Run: RunView},

	{Name: "reorder_up", Desc: "Rail: move this session or machine up"},
	{Name: "reorder_down", Desc: "Rail: move this session or machine down"},
	{Name: "host_disconnect", Desc: "Close the link to a machine until you connect it again"},
	{Name: "host_connect", Desc: "Open the link to a machine that you disconnected"},
	{Name: "host_mute", Desc: "Keep a machine's finished and errored agents out of the Inbox"},
	{Name: "host_unmute", Desc: "Show all of a machine's rows in the Inbox again"},

	{Name: "new_window", Desc: "New window", GUI: true, Mobile: MobileButton{Label: "new", Order: 1}, Aliases: []Action{"prefix_new_window", "window_prefix_new"}},
	{Name: "new_window_ssh", Desc: "New window that runs the focused pane's ssh"},
	{Name: "close_window", Desc: "Close window", GUI: true, Mobile: MobileButton{Label: "close", Order: 2}, Aliases: []Action{"prefix_close_window", "window_prefix_close"}},
	{Name: "rename_window", Desc: "Rename window"},
	{Name: "set_accent", Desc: "Accent color"},
	{Name: "set_session_accent", Desc: "Session color"},
	{Name: "set_note", Desc: "Write a note for the session: what it is for or what comes next"},
	{Name: "minimize_window", Desc: "Minimize window", GUI: true},
	{Name: "restore_all", Desc: "Restore all minimized", GUI: true, Aliases: []Action{"minimize_prefix_restore_all"}},
	{Name: "toggle_zoom", Desc: "Toggle zoom (fullscreen)", GUI: true},
	{Name: "toggle_pip", Desc: "Pin or unpin the picture-in-picture view"},
	{Name: "focus_rail_pane", Desc: "Type into the pane in the rail"},
	{Name: "start_screensaver", Desc: "Start the screen saver now"},
	{Name: "open_pane_menu", Desc: "Open the menu of the focused pane"},
	{Name: "nudge_window_left", Desc: "Move the floating window left", Repeat: true},
	{Name: "nudge_window_right", Desc: "Move the floating window right", Repeat: true},
	{Name: "nudge_window_up", Desc: "Move the floating window up", Repeat: true},
	{Name: "nudge_window_down", Desc: "Move the floating window down", Repeat: true},
	{Name: "screenshot", Desc: "Pick what to screenshot"},
	{Name: "screenshot_window", Desc: "Screenshot this window"},
	{Name: "screenshot_screen", Desc: "Screenshot the whole screen"},
	{Name: "record_screen", Desc: "Start or stop a recording of the screen"},
	{Name: "record_mark", Desc: "Name the current frame of the screen recording"},
	{Name: "next_window", Desc: "Next window", GUI: true, Repeat: true},
	{Name: "prev_window", Desc: "Previous window", GUI: true, Repeat: true},
	{Name: "last_pane", Desc: "Back to the previous pane", GUI: true},
	{Name: "select_window_", Desc: "Select window %d", Count: 9, GUI: true},

	{Name: "toggle_multifocus_active", Desc: "Add or remove the focused pane from multifocus", GUI: true},
	{Name: "toggle_multifocus_all", Desc: "Add all panes on the workspace to multifocus, or clear it", GUI: true},
	{Name: "close_workspace", Desc: "Close every pane on a workspace, after a confirmation"},

	{Name: "next_workspace", Desc: "Switch to the next workspace that has panes", Repeat: true},
	{Name: "prev_workspace", Desc: "Switch to the previous workspace that has panes", Repeat: true},
	{Name: "switch_workspace_", Desc: "Switch to workspace %d", Count: 9, GUI: true},
	{Name: "move_and_follow_", Desc: "Move to workspace %d and follow", Count: 9, GUI: true},
	{Name: "workspace_prefix_rename", Desc: "Rename workspace"},
	{Name: "workspace_pill_switch", Desc: "Switch to workspace"},

	{Name: "snap_left", Desc: "Snap or focus left", GUI: true},
	{Name: "snap_right", Desc: "Snap or focus right", GUI: true},
	{Name: "focus_up", Desc: "Focus the pane above", GUI: true, Repeat: true, Aliases: []Action{"terminal_focus_up"}},
	{Name: "focus_down", Desc: "Focus the pane below", GUI: true, Repeat: true, Aliases: []Action{"terminal_focus_down"}},
	{Name: "snap_fullscreen", Desc: "Fullscreen", GUI: true},
	{Name: "unsnap", Desc: "Unsnap", GUI: true},
	{Name: "snap_corner_1", Desc: "Snap to top-left", GUI: true},
	{Name: "snap_corner_2", Desc: "Snap to top-right", GUI: true},
	{Name: "snap_corner_3", Desc: "Snap to bottom-left", GUI: true},
	{Name: "snap_corner_4", Desc: "Snap to bottom-right", GUI: true},
	{Name: "toggle_tiling", Desc: "Toggle tiling mode", GUI: true, Aliases: []Action{"window_prefix_tiling"}},
	{Name: "swap_left", Desc: "Swap left", GUI: true},
	{Name: "swap_right", Desc: "Swap right", GUI: true},
	{Name: "swap_up", Desc: "Swap up", GUI: true},
	{Name: "swap_down", Desc: "Swap down", GUI: true},
	{Name: "resize_master_shrink", Desc: "Decrease pane width", GUI: true, Repeat: true},
	{Name: "resize_master_grow", Desc: "Increase pane width", GUI: true, Repeat: true},
	{Name: "resize_height_shrink", Desc: "Decrease focused window height", GUI: true, Repeat: true},
	{Name: "resize_height_grow", Desc: "Increase focused window height", GUI: true, Repeat: true},
	{Name: "resize_master_shrink_left", Desc: "Decrease pane width from left edge", GUI: true, Repeat: true},
	{Name: "resize_master_grow_left", Desc: "Increase pane width from left edge", GUI: true, Repeat: true},
	{Name: "resize_height_shrink_top", Desc: "Decrease focused window height from top edge", GUI: true, Repeat: true},
	{Name: "resize_height_grow_top", Desc: "Increase focused window height from top edge", GUI: true, Repeat: true},
	{Name: "resize_width_10", Desc: "Set focused window width to 10%", GUI: true},
	{Name: "resize_width_20", Desc: "Set focused window width to 20%", GUI: true},
	{Name: "resize_width_30", Desc: "Set focused window width to 30%", GUI: true},
	{Name: "resize_width_40", Desc: "Set focused window width to 40%", GUI: true},
	{Name: "resize_width_50", Desc: "Set focused window width to 50%", GUI: true},
	{Name: "resize_width_60", Desc: "Set focused window width to 60%", GUI: true},
	{Name: "resize_width_70", Desc: "Set focused window width to 70%", GUI: true},
	{Name: "resize_width_80", Desc: "Set focused window width to 80%", GUI: true},
	{Name: "resize_width_90", Desc: "Set focused window width to 90%", GUI: true},
	{Name: "resize_height_10", Desc: "Set focused window height to 10%", GUI: true},
	{Name: "resize_height_20", Desc: "Set focused window height to 20%", GUI: true},
	{Name: "resize_height_30", Desc: "Set focused window height to 30%", GUI: true},
	{Name: "resize_height_40", Desc: "Set focused window height to 40%", GUI: true},
	{Name: "resize_height_50", Desc: "Set focused window height to 50%", GUI: true},
	{Name: "resize_height_60", Desc: "Set focused window height to 60%", GUI: true},
	{Name: "resize_height_70", Desc: "Set focused window height to 70%", GUI: true},
	{Name: "resize_height_80", Desc: "Set focused window height to 80%", GUI: true},
	{Name: "resize_height_90", Desc: "Set focused window height to 90%", GUI: true},

	{Name: "split_horizontal", Desc: "Split the window horizontally (top/bottom)", GUI: true, Mobile: MobileButton{Label: "hsplit", Order: 9}, Aliases: []Action{"prefix_split_horizontal"}},
	{Name: "split_vertical", Desc: "Split the window vertically (left/right)", GUI: true, Mobile: MobileButton{Label: "vsplit", Order: 8}, Aliases: []Action{"prefix_split_vertical"}},
	{Name: "split_ssh_horizontal", Desc: "Split top/bottom, and run the focused pane's ssh in the new pane"},
	{Name: "split_ssh_vertical", Desc: "Split left/right, and run the focused pane's ssh in the new pane"},
	{Name: "rotate_split", Desc: "Rotate split", GUI: true, Aliases: []Action{"prefix_rotate_split"}},
	{Name: "equalize_splits", Desc: "Equalize all split ratios", GUI: true, Aliases: []Action{"prefix_equalize_splits"}},
	{Name: "preselect_left", Desc: "Preselect left for next window", GUI: true},
	{Name: "preselect_right", Desc: "Preselect right for next window", GUI: true},
	{Name: "preselect_up", Desc: "Preselect up for next window", GUI: true},
	{Name: "preselect_down", Desc: "Preselect down for next window", GUI: true},
	{Name: "cycle_tiling_scheme", Desc: "Cycle the workspace's tiling scheme: spiral, longest side, alternate, smart split, columns", GUI: true},
	{Name: "set_tiling_scheme_spiral", Desc: "Set the workspace's tiling scheme to spiral", GUI: true},
	{Name: "set_tiling_scheme_longest_side", Desc: "Set the workspace's tiling scheme to longest side", GUI: true},
	{Name: "set_tiling_scheme_alternate", Desc: "Set the workspace's tiling scheme to alternate", GUI: true},
	{Name: "set_tiling_scheme_smart_split", Desc: "Set the workspace's tiling scheme to smart split", GUI: true},
	{Name: "set_tiling_scheme_columns", Desc: "Set the workspace's tiling scheme to columns", GUI: true},

	{Name: "cycle_master_position", Desc: "Move the master panes to the next side: left, right, top, bottom, center", GUI: true},
	{Name: "set_master_position_left", Desc: "Put the master panes on the left", GUI: true},
	{Name: "set_master_position_right", Desc: "Put the master panes on the right", GUI: true},
	{Name: "set_master_position_top", Desc: "Put the master panes at the top", GUI: true},
	{Name: "set_master_position_bottom", Desc: "Put the master panes at the bottom", GUI: true},
	{Name: "set_master_position_center", Desc: "Put the master panes in the center, with the stack on both sides", GUI: true},
	{Name: "add_master", Desc: "Make one more pane a master pane", GUI: true},
	{Name: "remove_master", Desc: "Make one pane fewer a master pane", GUI: true},
	{Name: "swap_with_master", Desc: "Swap the focused pane with the master pane", GUI: true},
	{Name: "focus_master", Desc: "Focus the master pane", GUI: true},

	{Name: "enter_terminal_mode", Desc: "Enter terminal mode"},
	{Name: "enter_window_mode", Desc: "Enter window management mode"},
	{Name: "hold_window_mode", Desc: "Hold for window management mode", Run: RunView},
	{Name: "toggle_help", Desc: "Toggle help", Mobile: MobileButton{Label: "help", Order: 11}, Aliases: []Action{"prefix_help"}},
	{Name: "toggle_hover_help", Desc: "Explain the part of the screen under the pointer, or stop"},
	{Name: "toggle_keep_awake", Desc: "Keep this computer awake while a pane is busy, or let it sleep"},
	{Name: "open_settings", Desc: "Open settings", Mobile: MobileButton{Label: "config", Order: 10}, Aliases: []Action{"prefix_settings"}},
	{Name: "quit", Desc: "Quit"},
	{Name: "focus_sidebar", Desc: "Focus sidebar"},
	{Name: "next_session", Desc: "Next session", GUI: true},
	{Name: "prev_session", Desc: "Previous session", GUI: true},
	{Name: "next_host", Desc: "Go to the next machine"},
	{Name: "prev_host", Desc: "Go to the previous machine"},
	{Name: "next_agent", Desc: "Next agent pane, in the rail's order", GUI: true},
	{Name: "prev_agent", Desc: "Previous agent pane, in the rail's order", GUI: true},
	{Name: "switch_session_", Desc: "Switch to session %d", Count: 9, GUI: true},

	{Name: "copy_selection", Desc: "Copy selection to clipboard"},
	{Name: "paste_clipboard", Desc: "Paste from clipboard"},
	{Name: "paste_image", Desc: "Paste the clipboard image as a file path"},
	{Name: "paste_buffer", Desc: "Paste the newest paste buffer"},
	{Name: "choose_buffer", Desc: "Choose a paste buffer to paste"},
	{Name: "clear_selection", Desc: "Clear the text selection"},
	{Name: "hints", Desc: "Label the text on the pane to copy it"},
	{Name: "display_panes", Desc: "Label the panes and focus one by its label"},
	{Name: "pick_path", Desc: "Pick a file or folder and type its path at the cursor"},
	{Name: "toggle_scratch", Desc: "Show or hide the scratch terminal", GUI: true},
	{Name: "toggle_calm", Desc: "Calm mode"},
	{Name: ActionLeaveMode, Desc: "Turn off the key mode on top"},
	{Name: "hints_all_panes", Desc: "Label the text on all panes to copy it"},
	{Name: "open_path_here", Desc: "Label the paths on the pane and open one with the system app here, as a read-only copy when it is on another machine"},

	{Name: ActionEditScrollback, Desc: "Open the scrollback in the editor"},
	{Name: ActionCopyLastOutput, Desc: "Copy the output of the last command"},
	{Name: ActionClearScrollback, Desc: "Clear the scrollback and the screen above the prompt"},
	{Name: ActionTogglePaneLog, Desc: "Log the focused pane to a file, or stop its log"},
	{Name: ActionToggleTimeMarks, Desc: "Show or hide when commands and agent turns ran"},

	{Name: ActionCopyModeSearchForward, Desc: "Enter copy mode and search forward"},
	{Name: ActionCopyModeSearchBackward, Desc: "Enter copy mode and search backward"},
	{Name: ActionCopyModeSelect, Desc: "Copy mode: select by character", Run: RunView},
	{Name: ActionCopyModeSelectLine, Desc: "Copy mode: select by line", Run: RunView},
	{Name: ActionCopyModeSelectBlock, Desc: "Copy mode: select a block", Run: RunView},
	{Name: ActionCopyModeSwapEnds, Desc: "Copy mode: go to the other end of the selection", Run: RunView},
	{Name: ActionCopyModeYank, Desc: "Copy mode: copy the selection", Run: RunView},
	{Name: ActionCopyModeCancel, Desc: "Copy mode: end the selection, or leave copy mode", Run: RunView},
	{Name: ActionCopyModeTerminal, Desc: "Copy mode: leave copy mode and go to terminal mode", Run: RunView},
	{Name: ActionCopyModeSearchNext, Desc: "Copy mode: go to the next match", Run: RunView},
	{Name: ActionCopyModeSearchPrevious, Desc: "Copy mode: go to the previous match", Run: RunView},
	{Name: ActionCopyModeClearSearch, Desc: "Copy mode: clear the search", Run: RunView},
	{Name: ActionCopyModeFindChar, Desc: "Copy mode: go to the next character that you type", Run: RunView},
	{Name: ActionCopyModeFindCharBack, Desc: "Copy mode: go to the previous character that you type", Run: RunView},
	{Name: ActionCopyModeTillChar, Desc: "Copy mode: go to the cell before the next character that you type", Run: RunView},
	{Name: ActionCopyModeTillCharBack, Desc: "Copy mode: go to the cell after the previous character that you type", Run: RunView},
	{Name: ActionCopyModeTop, Desc: "Copy mode: go to the first line", Run: RunMotion},
	{Name: ActionCopyModePromptPrevious, Desc: "Copy mode: go to the previous prompt", Run: RunMotion},
	{Name: ActionCopyModePromptNext, Desc: "Copy mode: go to the next prompt", Run: RunMotion},
	{Name: ActionCopyModeSetMark, Desc: "Copy mode: set a mark at the cursor", Run: RunView},
	{Name: ActionCopyModeJumpMark, Desc: "Copy mode: go to a mark", Run: RunView},
	{Name: ActionCopyModeAppend, Desc: "Copy mode: add the selection to the newest paste buffer", Run: RunView},
	{Name: ActionCopyModeLeft, Desc: "Copy mode: move left", Run: RunMotion},
	{Name: ActionCopyModeRight, Desc: "Copy mode: move right", Run: RunMotion},
	{Name: ActionCopyModeUp, Desc: "Copy mode: move up", Run: RunMotion},
	{Name: ActionCopyModeDown, Desc: "Copy mode: move down", Run: RunMotion},
	{Name: ActionCopyModeLineStart, Desc: "Copy mode: go to the start of the line", Run: RunMotion},
	{Name: ActionCopyModeFirstNonBlank, Desc: "Copy mode: go to the first nonblank character of the line", Run: RunMotion},
	{Name: ActionCopyModeLineEnd, Desc: "Copy mode: go to the last nonblank character of the line", Run: RunMotion},
	{Name: ActionCopyModeExit, Desc: "Copy mode: leave copy mode. With a selection, copy it first", Run: RunView},
	{Name: ActionCopyModeSinglePane, Desc: "Multi copy mode: keep copy mode on the focused pane only", Run: RunView},
	{Name: ActionCopyModeAllPanes, Desc: "Copy mode: go to multi copy mode on the multifocus set", Run: RunView},
	{Name: ActionCopyModeWordForward, Desc: "Copy mode: move forward a word", Run: RunMotion},
	{Name: ActionCopyModeWordBackward, Desc: "Copy mode: move backward a word", Run: RunMotion},
	{Name: ActionCopyModeWordEnd, Desc: "Copy mode: move to the end of the word", Run: RunMotion},
	{Name: ActionCopyModeBigWordForward, Desc: "Copy mode: move forward a word, words split only at spaces", Run: RunMotion},
	{Name: ActionCopyModeBigWordBackward, Desc: "Copy mode: move backward a word, words split only at spaces", Run: RunMotion},
	{Name: ActionCopyModeBigWordEnd, Desc: "Copy mode: move to the end of the word, words split only at spaces", Run: RunMotion},
	{Name: ActionCopyModeHalfPageUp, Desc: "Copy mode: move up half a page", Run: RunMotion},
	{Name: ActionCopyModeHalfPageDown, Desc: "Copy mode: move down half a page", Run: RunMotion},
	{Name: ActionCopyModePageUp, Desc: "Copy mode: move up a page", Run: RunMotion},
	{Name: ActionCopyModePageDown, Desc: "Copy mode: move down a page", Run: RunMotion},
	{Name: ActionCopyModeBottom, Desc: "Copy mode: go to the last line, or to line N after a count", Run: RunMotion},
	{Name: ActionCopyModeScreenTop, Desc: "Copy mode: go to the top row of the view", Run: RunMotion},
	{Name: ActionCopyModeScreenMiddle, Desc: "Copy mode: go to the middle row of the view", Run: RunMotion},
	{Name: ActionCopyModeScreenBottom, Desc: "Copy mode: go to the last row of the view", Run: RunMotion},
	{Name: ActionCopyModeParagraphUp, Desc: "Copy mode: go to the blank line above the paragraph", Run: RunMotion},
	{Name: ActionCopyModeParagraphDown, Desc: "Copy mode: go to the blank line below the paragraph", Run: RunMotion},
	{Name: ActionCopyModeMatchingBracket, Desc: "Copy mode: go to the matching bracket", Run: RunMotion},
	{Name: ActionCopyModeRepeatCharSearch, Desc: "Copy mode: repeat the last f, F, t or T", Run: RunMotion},
	{Name: ActionCopyModeRepeatCharSearchBack, Desc: "Copy mode: repeat the last f, F, t or T the other way", Run: RunMotion},
	{Name: ActionReviewNextHunk, Desc: "Review: next hunk, going on into the next file", Run: RunView},
	{Name: ActionReviewPrevHunk, Desc: "Review: previous hunk, going back into the previous file", Run: RunView},
	{Name: ActionReviewNextFile, Desc: "Review: next file", Run: RunView},
	{Name: ActionReviewPrevFile, Desc: "Review: previous file", Run: RunView},
	{Name: ActionReviewStageHunk, Desc: "Review: stage the hunk under the cursor", Run: RunView},
	{Name: ActionReviewUnstageHunk, Desc: "Review: unstage the hunk under the cursor", Run: RunView},
	{Name: ActionReviewStageFile, Desc: "Review: stage the whole file", Run: RunView},
	{Name: ActionReviewUnstageFile, Desc: "Review: unstage the whole file", Run: RunView},
	{Name: ActionReviewUndoStage, Desc: "Review: undo the last stage or unstage", Run: RunView},

	{Name: "settings_sidebar", Desc: "Sidebar settings"},
	{Name: "rename_session", Desc: "Rename the session the menu was opened on"},
	{Name: "rename_workspace", Desc: "Rename the workspace the session is showing"},
	{Name: "kill_session", Desc: "Kill the session the menu was opened on"},
	{Name: "kill_session_next", Desc: "Kill session, go to next"},
	{Name: "kill_session_quit", Desc: "Kill session and quit"},
	{Name: "restart_daemon", Desc: "Restart the daemon with the newest tuios installed"},

	{Name: "toggle_logs", Desc: "Toggle log viewer"},
	{Name: "toggle_cache_stats", Desc: "Toggle cache statistics"},
	{Name: "toggle_spotlight", Desc: "Toggle spotlight", Aliases: []Action{"prefix_toggle_spotlight"}},

	{Name: "prefix_rename_window", Desc: "Rename window"},
	{Name: "prefix_keybinds", Desc: "Open the keybind manager"},
	{Name: "prefix_next_window", Desc: "Next window", GUI: true, Mobile: MobileButton{Label: "next", Order: 3}, Aliases: []Action{"window_prefix_next"}},
	{Name: "prefix_prev_window", Desc: "Previous window", GUI: true, Mobile: MobileButton{Label: "prev", Order: 4}, Aliases: []Action{"window_prefix_prev"}},
	{Name: "prefix_select_0", Desc: "Jump to window 0", GUI: true},
	{Name: "prefix_select_1", Desc: "Jump to window 1", GUI: true},
	{Name: "prefix_select_2", Desc: "Jump to window 2", GUI: true},
	{Name: "prefix_select_3", Desc: "Jump to window 3", GUI: true},
	{Name: "prefix_select_4", Desc: "Jump to window 4", GUI: true},
	{Name: "prefix_select_5", Desc: "Jump to window 5", GUI: true},
	{Name: "prefix_select_6", Desc: "Jump to window 6", GUI: true},
	{Name: "prefix_select_7", Desc: "Jump to window 7", GUI: true},
	{Name: "prefix_select_8", Desc: "Jump to window 8", GUI: true},
	{Name: "prefix_select_9", Desc: "Jump to window 9", GUI: true},
	{Name: "prefix_toggle_tiling", Desc: "Toggle tiling mode", GUI: true, Mobile: MobileButton{Label: "tile", Order: 7}},
	{Name: "prefix_workspace", Desc: "Enter workspace prefix"},
	{Name: "prefix_minimize", Desc: "Enter minimize prefix"},
	{Name: "prefix_window", Desc: "Enter window prefix"},
	{Name: "prefix_detach", Desc: "Detach, leave running"},
	{Name: "prefix_close_session", Desc: "Close session and panes"},
	{Name: "prefix_exit_mode", Desc: "Leave terminal mode"},
	{Name: "prefix_selection", Desc: "Enter copy/scrollback mode"},
	{Name: "prefix_debug", Desc: "Enter debug prefix"},
	{Name: "prefix_tape", Desc: "Enter tape manager prefix"},
	{Name: "prefix_quit", Desc: "Quit (daemon: kills session)"},
	{Name: "prefix_fullscreen", Desc: "Fullscreen current window", GUI: true, Mobile: MobileButton{Label: "zoom", Order: 5}},
	{Name: "mark_pane", Desc: "Mark the focused pane, or clear the mark"},
	{Name: "join_marked_left", Desc: "Join the marked pane left of this one"},
	{Name: "join_marked_right", Desc: "Join the marked pane right of this one"},
	{Name: "join_marked_up", Desc: "Join the marked pane above this one"},
	{Name: "join_marked_down", Desc: "Join the marked pane below this one"},
	{Name: "resize_pane_left_5", Desc: "Narrow the focused pane by 5", Repeat: true},
	{Name: "resize_pane_right_5", Desc: "Widen the focused pane by 5", Repeat: true},
	{Name: "resize_pane_up_5", Desc: "Shorten the focused pane by 5", Repeat: true},
	{Name: "resize_pane_down_5", Desc: "Heighten the focused pane by 5", Repeat: true},
	{Name: "resize_pane_left_20", Desc: "Narrow the focused pane by 20", Repeat: true},
	{Name: "resize_pane_right_20", Desc: "Widen the focused pane by 20", Repeat: true},
	{Name: "resize_pane_up_20", Desc: "Shorten the focused pane by 20", Repeat: true},
	{Name: "resize_pane_down_20", Desc: "Heighten the focused pane by 20", Repeat: true},
	{Name: "move_divider_left_5", Desc: "Move the pane divider left by 5", Repeat: true},
	{Name: "move_divider_right_5", Desc: "Move the pane divider right by 5", Repeat: true},
	{Name: "move_divider_up_5", Desc: "Move the pane divider up by 5", Repeat: true},
	{Name: "move_divider_down_5", Desc: "Move the pane divider down by 5", Repeat: true},
	{Name: "move_divider_left_20", Desc: "Move the pane divider left by 20", Repeat: true},
	{Name: "move_divider_right_20", Desc: "Move the pane divider right by 20", Repeat: true},
	{Name: "move_divider_up_20", Desc: "Move the pane divider up by 20", Repeat: true},
	{Name: "move_divider_down_20", Desc: "Move the pane divider down by 20", Repeat: true},
	{Name: "new_workspace", Desc: "Go to the first empty workspace"},
	{Name: "last_workspace", Desc: "Go back to the last workspace"},
	{Name: "break_pane", Desc: "Move the focused pane to the first empty workspace, and follow it"},
	{Name: "last_session", Desc: "Go back to the last session"},
	{Name: "send_prefix", Desc: "Send the leader key to the focused pane"},
	{Name: "nest", Desc: "Send every key to the pane, the leader too, until nest_exit_key"},
	{Name: "rex_detach", Desc: "Rex: detach the pane and keep its shell running on the Rex server"},
	{Name: "move_workspace_left", Desc: "Swap this workspace with the one before it"},
	{Name: "move_workspace_right", Desc: "Swap this workspace with the one after it"},
	{Name: "send_to_workspace_", Desc: "Send the focused pane to workspace %d", Count: 9, GUI: true},
	{Name: "reload_config", Desc: "Reload the config file"},
	{Name: "toggle_mouse", Desc: "Turn mouse capture off or on (off: the terminal selects text)"},
	{Name: "cycle_layout", Desc: "Cycle the layout: BSP, master-stack, scrolling"},
	{Name: "prefix_scrollback", Desc: "Open the scrollback browser"},
	{Name: "prefix_screenshot", Desc: "Take a screenshot"},
	{Name: "prefix_file_search", Desc: "Open the Files view at the focused pane's folder"},
	{Name: "prefix_toggle_sidebar", Desc: "Toggle the session sidebar"},
	{Name: "prefix_toggle_other_rail", Desc: "Toggle the opposite sidebar"},
	{Name: "prefix_explore", Desc: "Focus/leave sidebar"},
	{Name: "prefix_jump_notif", Desc: "Jump to newest message"},
	{Name: "prefix_last_message", Desc: "Show the last message in full"},
	{Name: "prefix_mail", Desc: "Open the agents view on the mail for you"},
	{Name: "prefix_inbox", Desc: "Open the agents view"},
	{Name: "prefix_transfers", Desc: "Show the copies between machines"},
	{Name: "prefix_next_attention", Desc: "Jump to the oldest item needing you", GUI: true, Repeat: true},
	{Name: "prefix_review", Desc: "Review the focused pane's changes"},
	{Name: "prefix_next_finished", Desc: "Jump to the newest unseen finished turn", GUI: true, Repeat: true},
	{Name: "prefix_agents_settings", Desc: "Open the Agents settings"},
	{Name: "prefix_session_switcher", Desc: "Go to a session"},
	{Name: "prefix_new_task", Desc: "Write a new task card"},
	{Name: "new_agent", Desc: "Start an agent: open the New agent sheet of the agents view"},
	{Name: "prefix_workspace_switcher", Desc: "Go to a workspace of this session"},
	{Name: "choose_tree", Desc: "Find a pane in every session and go to it"},
	{Name: "goto_picker", Desc: "Go to an agent, session, workspace or pane"},
	{Name: "new_worktree", Desc: "Make a worktree session in the focused pane's repository"},
	{Name: "prefix_layout", Desc: "Enter layout prefix"},

	{Name: "prefix_cancel", Desc: "Leave the prefix menu", Aliases: []Action{"debug_prefix_cancel", "layout_prefix_cancel", "minimize_prefix_cancel", "tape_prefix_cancel", "window_prefix_cancel", "workspace_prefix_cancel"}},
	{Name: "tape_prefix_review", Desc: "Review project tape"},
	{Name: "tape_prefix_record", Desc: "Start recording"},
	{Name: "tape_prefix_stop", Desc: "Stop recording"},

	{Name: "toggle_tape_manager", Desc: "Toggle tape manager", Aliases: []Action{"tape_prefix_manager"}},
	{Name: "stop_recording", Desc: "Stop tape recording"},

	{Name: "debug_prefix_logs", Desc: "Toggle log viewer"},
	{Name: "debug_prefix_cache", Desc: "Toggle cache statistics"},
	{Name: "debug_prefix_animations", Desc: "Toggle animations"},
	{Name: "debug_prefix_showkeys", Desc: "Toggle showkeys overlay"},

	{Name: "terminal_next_window", Desc: "Next window (terminal mode)", Repeat: true},
	{Name: "terminal_prev_window", Desc: "Previous window (terminal mode)", Repeat: true},
	{Name: "terminal_exit_mode", Desc: "Exit terminal mode (to window mode)"},
	{Name: "terminal_focus_left", Desc: "Focus the pane to the left", GUI: true, Repeat: true},
	{Name: "terminal_focus_right", Desc: "Focus the pane to the right", GUI: true, Repeat: true},
	{Name: "terminal_scroll_up", Desc: "Scroll into the pane's scrollback", Run: RunView},
	{Name: "terminal_scroll_down", Desc: "Scroll back down toward live output", Run: RunView},
	{Name: "terminal_scroll_page_up", Desc: "Scroll up one page", Run: RunView},
	{Name: "terminal_scroll_page_down", Desc: "Scroll down one page", Run: RunView},
	{Name: "terminal_paste_host", Desc: "Paste from the host clipboard", Run: RunView},

	{Name: "command_palette", Desc: "Open the command palette", Mobile: MobileButton{Label: "cmds", Order: 6}, Aliases: []Action{"prefix_command_palette"}},
	{Name: "launcher", Desc: "Open the app launcher"},
	{Name: "command_line", Desc: "Run a tuios command in this session"},
	{Name: "new_session", Desc: "Make a session, asking which machine"},

	{Name: "script_pause", Desc: "Pause or resume the playing tape", Run: RunView},

	{Name: "layout_prefix_load", Desc: "Open the layout picker"},
	{Name: "layout_prefix_save", Desc: "Save the current layout"},
	{Name: "window_prefix_rename", Desc: "Rename the window"},
	{Name: "window_prefix_float", Desc: "Float the pane or tile it. A TML popup becomes a pane, and a TML pane a popup", GUI: true},
	{Name: "prefix_tuios", Desc: "Open the tuios menu: the tuios keys a preset moved"},
	{Name: "open_keybind_presets", Desc: "Choose the keys: tuios, tmux, screen or zellij"},
	{Name: "use_simple_controls", Desc: "Use simple controls: buttons on the dock, no window mode"},
	{Name: "use_keyboard_controls", Desc: "Use keyboard controls: the leader key and window mode"},
	{Name: "new_window_on_host", Desc: "Open a new window on another machine"},
	{Name: "toggle_shared_borders", Desc: "Toggle shared borders between neighbouring panes"},
	{Name: "next_saved_layout", Desc: "Load the next saved layout"},
	{Name: "prev_saved_layout", Desc: "Load the previous saved layout"},
	{Name: "clear_multifocus", Desc: "Take every pane out of multifocus"},
	{Name: "layout_bsp", Desc: "Tile the workspace as a BSP tree"},
	{Name: "layout_master_stack", Desc: "Tile the workspace as master and stack"},
	{Name: "layout_scrolling", Desc: "Tile the workspace as scrolling columns"},
	{Name: "layout_off", Desc: "Turn tiling off on the workspace"},
	{Name: "all_windows", Desc: "Go to a pane of this session"},
	{Name: "theme_picker", Desc: "Choose a theme"},
	{Name: "look_picker", Desc: "Choose a look: a theme with its borders and dock"},
	{Name: "share_look", Desc: "Share my look"},
	{Name: "edit_theme", Desc: "Edit the current theme"},
	{Name: "toggle_focus_follows_mouse", Desc: "Toggle focus follows mouse"},
	{Name: "add_machine", Desc: "Add a machine"},
	{Name: "ports_picker", Desc: "Show the port forwards: open, stop or add one"},
	{Name: "slow_commands", Desc: "Show the last slow shell commands and go to their panes"},
	{Name: "open_mailbox", Desc: "Open the agents' mailbox"},
	{Name: "dispatch_pause", Desc: "Pause all task dispatch"},
	{Name: "dispatch_resume", Desc: "Start task dispatch again"},
	{Name: "release_notes", Desc: "Show the release notes"},
	{Name: "multi_copy_mode", Desc: "Copy mode in every pane of the multifocus set"},

	{Name: "minimize_prefix_focus_only", Hidden: true, GUI: true},
	{Name: "minimize_prefix_focused", Hidden: true, GUI: true},
	{Name: "minimize_prefix_restore_", Count: 9, Hidden: true, GUI: true},
	{Name: "repo_new_worktree", Hidden: true},
	{Name: "repo_toggle_fold", Hidden: true},
	{Name: "restore_minimized_", Count: 9, Hidden: true, GUI: true},
	{Name: "scroll_consume", Hidden: true},
	{Name: "scroll_cycle_width", Hidden: true, Repeat: true},
	{Name: "scroll_expel", Hidden: true},
	{Name: "scroll_focus_left", Hidden: true, Repeat: true},
	{Name: "scroll_focus_right", Hidden: true, Repeat: true},
	{Name: "scroll_maximize", Hidden: true},
	{Name: "scroll_move_left", Hidden: true, Repeat: true},
	{Name: "scroll_move_right", Hidden: true, Repeat: true},
	{Name: "session_new_worktree", Hidden: true},
	{Name: "session_unlock_worktree", Hidden: true},
	{Name: "smart_split", Hidden: true},
	{Name: "workspace_prefix_move_", Count: 9, Hidden: true, GUI: true},
	{Name: "workspace_prefix_switch_", Count: 9, Hidden: true, GUI: true},
}

// Actions returns the table, with each numbered family as one entry.
func Actions() []ActionSpec { return actionTable[:] }

// LookupAction returns the action a name names: an entry of the table, one
// of its aliases (the spec is the action's, with its own Name), or one member
// of a numbered family, with its number in Desc.
func LookupAction(name string) (ActionSpec, bool) {
	spec, ok := actionIndex()[name]
	return spec, ok
}

// ActionAliases are the older names of the action name names, or nil.
func ActionAliases(name string) []Action {
	spec, ok := LookupAction(name)
	if !ok {
		return nil
	}
	return spec.Aliases
}

// CanonicalAction is the name of the action name names: the name itself, or
// for an alias the action's own name. A name the table does not hold is
// returned as it is.
func CanonicalAction(name string) string {
	if spec, ok := LookupAction(name); ok && spec.Count == 0 {
		return spec.Name
	}
	if action, ok := GUIMenuIDs[name]; ok {
		return action
	}
	return name
}

var actionIndex = sync.OnceValue(func() map[string]ActionSpec {
	idx := make(map[string]ActionSpec, len(actionTable)+40)
	for _, spec := range actionTable {
		if spec.Count == 0 {
			idx[spec.Name] = spec
			for _, alias := range spec.Aliases {
				idx[alias] = spec
			}
			continue
		}
		for n := 1; n <= int(spec.Count); n++ {
			member := spec
			member.Name = spec.Name + strconv.Itoa(n)
			member.Desc = strings.Replace(spec.Desc, "%d", strconv.Itoa(n), 1)
			member.Count = 0
			idx[member.Name] = member
		}
	}
	return idx
})

// VisibleActions returns every action a person reads in a list: each entry of
// the table that is not Hidden, with each numbered family as its members.
func VisibleActions() []ActionSpec {
	var out []ActionSpec
	for _, spec := range actionTable {
		if spec.Hidden {
			continue
		}
		if spec.Count == 0 {
			out = append(out, spec)
			continue
		}
		for n := 1; n <= int(spec.Count); n++ {
			member := spec
			member.Name = spec.Name + strconv.Itoa(n)
			member.Desc = strings.Replace(spec.Desc, "%d", strconv.Itoa(n), 1)
			member.Count = 0
			out = append(out, member)
		}
	}
	return out
}

// GUIRunnable reports whether the GUI bridge's action command runs name: an
// action of the table, or a member of a numbered family, with GUI set.
func GUIRunnable(name string) bool {
	spec, ok := LookupAction(name)
	return ok && spec.GUI
}

func prefixRepeatActions() []string {
	var names []string
	for _, spec := range actionTable {
		if !spec.Repeat {
			continue
		}
		if spec.Count == 0 {
			names = append(names, spec.Name)
			continue
		}
		for n := 1; n <= int(spec.Count); n++ {
			names = append(names, spec.Name+strconv.Itoa(n))
		}
	}
	return names
}

// MobileCommand is one button of the web client's phone bar.
type MobileCommand struct {
	Label, Action string
}

// MobileCommands are the phone bar's buttons, left to right: the actions
// with a Mobile button, by its Order.
func MobileCommands() []MobileCommand {
	var spec []ActionSpec
	for _, s := range actionTable {
		if s.Mobile.Order > 0 {
			spec = append(spec, s)
		}
	}
	sortx.SortFunc(spec, func(a, b ActionSpec) int { return int(a.Mobile.Order) - int(b.Mobile.Order) })
	out := make([]MobileCommand, len(spec))
	for i, s := range spec {
		out[i] = MobileCommand{Label: s.Mobile.Label, Action: s.Name}
	}
	return out
}

func actionDescriptions() map[string]string {
	idx := actionIndex()
	out := make(map[string]string, len(idx))
	for name, spec := range idx {
		if !spec.Hidden && name == spec.Name {
			out[name] = spec.Desc
		}
	}
	return out
}

// HandlerTable binds a function to each action of one RunScope. Bind panics
// on a name that is not in the action table or not of the table's scope, so
// a handler cannot be bound under a name nothing else knows. Missing lists
// the actions of the scope that have no function.
type HandlerTable[H any] struct {
	scope RunScope
	fns   map[Action]H
}

// NewHandlerTable returns an empty table for the actions of scope.
func NewHandlerTable[H any](scope RunScope) *HandlerTable[H] {
	return &HandlerTable[H]{scope: scope, fns: make(map[Action]H)}
}

// Bind binds fn to the action a, a table entry or one member of a numbered
// family.
func (t *HandlerTable[H]) Bind(a Action, fn H) {
	spec, ok := LookupAction(a)
	if !ok {
		panic("config: action " + a + " is bound to a handler but is not in the action table")
	}
	if spec.Name != a {
		panic("config: action " + a + " is an alias of " + spec.Name + ". Bind the action by its name")
	}
	if spec.Run != t.scope {
		panic("config: action " + a + " is bound in a handler table of another scope")
	}
	t.fns[a] = fn
}

// Lookup returns the function bound to name or to the action name is an
// alias of.
func (t *HandlerTable[H]) Lookup(name string) (H, bool) {
	fn, ok := t.fns[CanonicalAction(name)]
	return fn, ok
}

// Missing lists, sorted, the actions of the table's scope with no function.
func (t *HandlerTable[H]) Missing() []Action {
	var missing []Action
	for name, spec := range actionIndex() {
		if spec.Run != t.scope || name != spec.Name && spec.Count == 0 {
			continue
		}
		if _, ok := t.fns[name]; !ok {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	return missing
}
