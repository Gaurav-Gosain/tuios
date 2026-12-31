package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

// HelpBinding represents a single keybinding for the help menu
type HelpBinding struct {
	Action      string   // Action name (e.g., "new_window")
	Keys        []string // Keybindings (e.g., ["n", "ctrl+n"])
	Description string   // Human-readable description
	Category    string   // Category name
}

// HelpCategory represents a category of keybindings
type HelpCategory struct {
	Name     string        // Display name
	Bindings []HelpBinding // Bindings in this category
}

// GetHelpCategories generates all help categories from the keybind registry
func GetHelpCategories(registry *config.KeybindRegistry, s *config.Settings) []HelpCategory {
	categories := []HelpCategory{
		{
			Name: "Window Management",
			Bindings: generateCategoryBindings(registry, "Window Management", []string{
				"new_window", "new_window_ssh", "close_window", "minimize_window", "restore_all",
				"rename_window", "toggle_zoom", "toggle_pip", "focus_rail_pane", "toggle_spotlight",
				"next_window", "prev_window",
				"terminal_next_window", "terminal_prev_window",
				"terminal_focus_left", "terminal_focus_right",
				"focus_up", "focus_down",
				"copy_selection", "focus_sidebar",
				"next_session", "prev_session", "next_host", "prev_host",
				"next_agent", "prev_agent",
				"toggle_multifocus_active", "toggle_multifocus_all", "close_workspace",
			}),
		},
		{
			Name:     "Workspaces",
			Bindings: generateWorkspaceBindings(registry, s),
		},
		{
			Name: "Layout",
			Bindings: generateCategoryBindings(registry, "Layout", []string{
				"snap_left", "snap_right", "focus_up", "focus_down",
				"snap_fullscreen", "unsnap",
				"snap_corner_1", "snap_corner_2", "snap_corner_3", "snap_corner_4",
			}),
		},
		{
			Name: "Tiling",
			Bindings: generateCategoryBindings(registry, "Tiling", []string{
				"toggle_tiling", "swap_left", "swap_right", "swap_up", "swap_down",
				"resize_master_shrink", "resize_master_grow", "resize_height_shrink", "resize_height_grow",
				"resize_master_shrink_left", "resize_master_grow_left", "resize_height_shrink_top", "resize_height_grow_top",
				"cycle_master_position", "swap_with_master", "focus_master", "add_master", "remove_master",
			}),
		},
		{
			Name: "BSP",
			Bindings: generateCategoryBindings(registry, "BSP", []string{
				"split_horizontal", "split_vertical", "split_ssh_horizontal", "split_ssh_vertical",
				"rotate_split", "equalize_splits",
				"preselect_left", "preselect_right", "preselect_up", "preselect_down",
			}),
		},
		{
			Name:     "Mouse",
			Bindings: generateMouseBindings(),
		},
		{
			Name:     "Sidebar",
			Bindings: generateSidebarBindings(registry, s),
		},
		{
			Name:     HelpCategoryAgents,
			Bindings: generateAgentBindings(registry, s),
		},
		{
			Name:     HelpCategoryCopyMode,
			Bindings: append(generateCopyModeBindings(registry, s), generateHintsBindings(registry, s)...),
		},
		{
			Name: "Modes",
			Bindings: append(append(generateCategoryBindings(registry, "Modes", []string{
				"enter_terminal_mode", "enter_window_mode",
				"terminal_exit_mode",
				"toggle_help", "quit",
			}), generateSpotlightOffBindings(registry, s)...), append(messageViewKeys(), generateListBindings()...)...),
		},
		{
			Name:     "Debug",
			Bindings: generateDebugBindings(s),
		},
		{
			Name:     "Tape",
			Bindings: generateTapeBindings(s),
		},
		{
			Name:     "Prefix",
			Bindings: generatePrefixBindings(registry),
		},
	}

	filteredCategories := []HelpCategory{}
	for _, cat := range categories {
		if len(cat.Bindings) > 0 {
			filteredCategories = append(filteredCategories, cat)
		}
	}

	return filteredCategories
}

// HelpCategories is the help overlay's sections for this client. The Agents
// section waits until an agent has been seen, like the prefix menu's Inbox
// lines: its keys mean nothing before, and the tab strip is one row wide
// without it.
//
// On a daemon that cannot review a pane's changes, the review's keys are left
// out of the Agents section, since each would do what an unbound key does.
func (m *OS) HelpCategories() []HelpCategory {
	cats := GetHelpCategories(m.KeybindRegistry, &m.Settings)
	hasAddTab := false
	if m.Settings.Simple {
		for _, h := range m.dockWorkspaceHits {
			if h.Workspace == 0 {
				hasAddTab = true
				break
			}
		}
	}
	if hasAddTab {
		for i := range cats {
			if cats[i].Name == "Mouse" {
				appendHelpBinding(&cats[i].Bindings, []string{"click + beside the tabs"}, "Open a new tab", "Mouse")
			}
		}
	}
	if !m.agentsOn() {
		cats = withoutAgentHelp(cats)
	}
	if m.Settings.Simple && m.HelpSearchMode {
		query := strings.ToLower(m.HelpSearchQuery())
		if strings.Contains(query, "tab") || strings.Contains(query, "workspace") {
			cats = append(cats, m.helpTabKeys(query))
		}
	}
	if !m.agentsSeen() {
		cats = sortx.DeleteFunc(cats, func(c HelpCategory) bool { return c.Name == HelpCategoryAgents })
	} else if !m.agentsPageAvailable() {
		for i := range cats {
			if cats[i].Name == HelpCategoryAgents {
				cats[i].Bindings = sortx.DeleteFunc(slices.Clone(cats[i].Bindings), func(b HelpBinding) bool {
					return b.Description == config.ActionDescriptions()["prefix_agents_settings"]
				})
			}
		}
	}
	if !m.IsDaemonSession {
		for _, cat := range cats {
			if cat.Name != "Prefix" {
				continue
			}
			for i, b := range cat.Bindings {
				switch b.Action {
				case "prefix_detach":
					cat.Bindings[i].Description = "Enter window mode"
					if m.WindowModeOff() {
						cat.Bindings[i].Description = "Window mode is off"
					}
				case "prefix_quit":
					cat.Bindings[i].Description = "Quit tuios and close all panes"
				}
			}
		}
	}
	return cats
}

const (
	helpRailReview   = "Rail agent row: review the pane's changes"
	helpInboxReview  = "Agents view: review the changes in the agent's pane"
	helpReviewPrefix = "Review: "
)

// HelpCategoryAgents is the section gathering every key that deals with
// agents: the prefix chords that reach the Inbox, the rail's agent controls,
// the palette's state filter, and the keys inside the Inbox, its prompt and
// the mailbox. They were spread over Prefix and Rail, where the same letter
// means different things, and the Inbox's own keys were in no section.
const HelpCategoryAgents = "Agents"

//go:noinline
func appendHelpBinding(bindings *[]HelpBinding, keys []string, desc, cat string) {
	var live []string
	for _, k := range keys {
		if k = strings.TrimSpace(k); k != "" {
			live = append(live, k)
		}
	}
	if len(live) > 0 {
		*bindings = append(*bindings, HelpBinding{Keys: live, Description: desc, Category: cat})
	}
}

func generateAgentBindings(registry *config.KeybindRegistry, s *config.Settings) []HelpBinding {
	const cat = HelpCategoryAgents
	presses := config.PressesByAction(registry)
	var bindings []HelpBinding
	add := func(keys []string, desc string) { appendHelpBinding(&bindings, keys, desc, cat) }
	for _, action := range []string{"prefix_inbox", "prefix_next_attention", "prefix_next_finished", "prefix_review", "prefix_mail", "prefix_jump_notif", "prefix_agents_settings"} {
		desc := config.ActionDescriptions()[action]
		add(presses[action], desc)
	}
	if keys := presses["command_palette"]; len(keys) > 0 {
		add([]string{keys[0] + ", @"}, "Palette: panes running an agent; @n needs you, @w working, @d done, @i idle, @e errored, @a needs you or errored")
	}
	railKey := func(action string) []string {
		var out []string
		for _, k := range registry.Keys(config.TableSidebar, action) {
			out = append(out, "rail "+k)
		}
		return out
	}
	add(railKey("agents_filter"), "Rail agents: all sessions, or this one")
	add(railKey("agents_sort"), "Rail agents: needs you, priority, or recency")
	add(railKey("mail"), "Rail: the mailbox of the pane under the cursor")
	agentRowKey := func(action string) []string {
		var out []string
		for _, k := range registry.Keys(config.TableSidebarAgents, action) {
			out = append(out, "rail "+k)
		}
		return out
	}
	add(agentRowKey(config.ActionAgentReply), "Rail agent row: reply to the agent")
	add(agentRowKey(config.ActionAgentReview), helpRailReview)
	add(agentRowKey(config.ActionAgentUnread), "Rail agent row: mark its finished turn unread")
	add(agentRowKey(config.ActionAgentSnooze), "Rail agent row: snooze what needs you in its pane")
	add(agentRowKey(config.ActionAgentCancelQueued), "Rail agent row: drop the newest queued message")
	add(agentRowKey(config.ActionAgentSubagents), "Rail agent row: open or close its subagent rows")

	inbox := func(action, desc string) {
		add(registry.GetInboxKeys(action), desc)
	}
	add([]string{"1-9"}, "Agents view: answer a held approval or a question by its number")
	for _, action := range []string{
		config.ActionInboxAllow, config.ActionInboxAllowAlways, config.ActionInboxReject, config.ActionInboxDenyReason, config.ActionInboxReply,
		config.ActionInboxPeek, config.ActionInboxGo, config.ActionInboxWrite, config.ActionInboxNewAgent, config.ActionInboxCompare, config.ActionInboxArtifact,
		config.ActionInboxBoard, config.ActionInboxBoardLayout, config.ActionInboxMap, config.ActionInboxViewList, config.ActionInboxTake, config.ActionInboxShip,
		config.ActionInboxStagePrev, config.ActionInboxStageNext,
		config.ActionInboxDismiss, config.ActionInboxClearEnded, config.ActionInboxResume, config.ActionInboxPassOn, config.ActionInboxLetLead, config.ActionInboxTrustRepo, config.ActionInboxFilter,
		config.ActionInboxSelect, config.ActionInboxMailbox, config.ActionInboxReview, config.ActionInboxSnooze,
		config.ActionInboxKeepDraft, config.ActionInboxSettle, config.ActionInboxUndo, config.ActionInboxShowSnoozed, config.ActionInboxMark, config.ActionInboxMarkAll,
		config.ActionInboxViewPane, config.ActionInboxOpen, config.ActionInboxBack,
		config.ActionInboxTabPrev, config.ActionInboxTabNext, config.ActionInboxRefresh, config.ActionInboxExpand, config.ActionInboxCodeWrap, config.ActionInboxCodeLeft, config.ActionInboxCodeRight, config.ActionInboxCodeCopy, config.ActionInboxBlockSource, config.ActionInboxBlockPicture, config.ActionInboxFold, config.ActionInboxPin,
		config.ActionInboxPromptPrev, config.ActionInboxPromptNext, config.ActionInboxQueue, config.ActionInboxChild, config.ActionInboxJumpBack,
		config.ActionInboxDetailDown, config.ActionInboxDetailUp,
		config.ActionInboxRegionNext, config.ActionInboxRegionPrev, config.ActionInboxEscape, config.ActionInboxNextNeeds,
		config.ActionInboxListNarrower, config.ActionInboxListWider, config.ActionInboxSide, config.ActionInboxZoom,
	} {
		inbox(action, config.ActionDescriptions()[action])
	}
	inbox(config.ActionPeekApprove, "Prompt: approve")
	inbox(config.ActionPeekApproveAlways, "Prompt: approve and do not ask again")
	inbox(config.ActionPeekDeny, "Prompt: reject")
	inbox(config.ActionPeekType, "Prompt: type an answer")
	inbox(config.ActionMailReply, "Mailbox: reply in the open thread")
	inbox(config.ActionMailFocusPane, "Mailbox: go to the pane that last wrote")
	inbox(config.ActionMailNew, "Mailbox: write a new message to an agent")
	review := func(action, desc string) { add(registry.Keys(config.TableReview, action), desc) }
	review(config.ActionReviewNextHunk, "Review: next hunk")
	review(config.ActionReviewPrevHunk, "Review: previous hunk")
	review(config.ActionReviewNextFile, "Review: next file")
	review(config.ActionReviewPrevFile, "Review: previous file")
	for _, action := range []string{config.ActionReviewStageHunk, config.ActionReviewUnstageHunk,
		config.ActionReviewStageFile, config.ActionReviewUnstageFile, config.ActionReviewUndoStage} {
		review(action, config.ActionDescriptions()[action])
	}
	add([]string{"c", "C"}, "Review: a note on the line, or on the whole hunk")
	add([]string{"e", "x"}, "Review: edit or resolve the note under the cursor")
	add([]string{"S"}, "Review: send the unsent notes to the agent, typed when it is at rest")
	add([]string{"u", "b"}, "Review: uncommitted changes only, or another base")
	add([]string{"w"}, "Review: compare a fan's attempts; m marks, d diffs two, V checks all, K keeps one")
	return bindings
}

// HelpCategorySidebar is the name of the section listing the rail's keys, used
// by the rail's own help key to open the overlay already on it.
const HelpCategorySidebar = "Sidebar"

// OpenHelpAtCategory shows the help overlay with a named section selected. The
// rail has its own keys and no way to discover them from inside it, so its help
// key opens this one overlay on the rail's section rather than a second surface
// that would have to be kept in step with it. An unknown name falls back to the
// usual auto-selection.
func (m *OS) OpenHelpAtCategory(name string) {
	m.ShowHelp = true
	m.HelpScrollOffset = 0
	m.HelpSearchMode = false
	m.helpSearch.Set("")
	m.HelpCategory = -1
	for i, cat := range m.HelpCategories() {
		if cat.Name == name {
			m.HelpCategory = i
			return
		}
	}
}

// HelpStepCategory moves the help's section strip by delta under the list
// rule, so left on the first section goes to the last. A section not yet
// chosen (-1, before the first frame picked one) steps from the first.
func (m *OS) HelpStepCategory(delta int) {
	n := len(m.HelpCategories())
	m.HelpCategory = m.listStep(max(m.HelpCategory, 0), delta, n)
}

func generateCategoryBindings(registry *config.KeybindRegistry, categoryName string, actions []string) []HelpBinding {
	presses := config.PressesByAction(registry)
	bindings := []HelpBinding{}
	for _, action := range actions {
		keys := presses[action]
		if len(keys) == 0 {
			continue
		}

		desc := config.ActionDescriptions()[action]
		if action == "minimize_window" {
			desc = "Minimize keeps the program running"
		}
		if desc == "" {
			desc = formatActionName(action)
		}

		bindings = append(bindings, HelpBinding{
			Action:      action,
			Keys:        keys,
			Description: desc,
			Category:    categoryName,
		})
	}
	return bindings
}

func generateWorkspaceBindings(registry *config.KeybindRegistry, s *config.Settings) []HelpBinding {
	bindings := generateCategoryBindings(registry, "Workspaces", []string{"new_workspace", "next_workspace", "prev_workspace", "last_workspace"})
	presses := config.PressesByAction(registry)

	for i := 1; i <= 9; i++ {
		action := fmt.Sprintf("switch_workspace_%d", i)
		keys := presses[action]
		if len(presses["prefix_workspace"]) > 0 {
			keys = slices.Concat(keys, presses[fmt.Sprintf("workspace_prefix_switch_%d", i)])
		}
		if len(keys) > 0 {
			bindings = append(bindings, HelpBinding{
				Action:      action,
				Keys:        keys,
				Description: fmt.Sprintf("Switch to workspace %d", i-s.WorkspaceIndexOffset),
				Category:    "Workspaces",
			})
		}
	}

	for i := 1; i <= 9; i++ {
		action := fmt.Sprintf("move_and_follow_%d", i)
		keys := presses[action]
		if len(keys) > 0 {
			bindings = append(bindings, HelpBinding{
				Action:      action,
				Keys:        keys,
				Description: fmt.Sprintf("Move to workspace %d and follow", i-s.WorkspaceIndexOffset),
				Category:    "Workspaces",
			})
		}
	}

	for i := 1; i <= 9; i++ {
		action := fmt.Sprintf("send_to_workspace_%d", i)
		keys := presses[action]
		if len(keys) > 0 {
			bindings = append(bindings, HelpBinding{
				Action:      action,
				Keys:        keys,
				Description: fmt.Sprintf("Send the focused pane to workspace %d", i-s.WorkspaceIndexOffset),
				Category:    "Workspaces",
			})
		}
	}

	if chord := contextMenuHint(registry, "workspace_prefix_rename", s, WindowManagementMode); chord != "" {
		bindings = append(bindings, HelpBinding{
			Action:      "workspace_prefix_rename",
			Keys:        []string{chord},
			Description: "Rename workspace",
			Category:    "Workspaces",
		})
	}

	return bindings
}

func generateMouseBindings() []HelpBinding {
	const cat = "Mouse"
	return []HelpBinding{
		{Keys: []string{"click"}, Description: "Focus a pane and start typing in it", Category: cat},
		{Keys: []string{"double / triple click"}, Description: "Select the word / line under the pointer", Category: cat},
		{Keys: []string{"drag title bar"}, Description: "Move a pane", Category: cat},
		{Keys: []string{"alt+drag"}, Description: "Move a pane, even while typing in it", Category: cat},
		{Keys: []string{"alt+right-drag"}, Description: "Resize a pane. Never opens the menu", Category: cat},
		{Keys: []string{"ctrl+drag"}, Description: "Move a pane. Drops when you release ctrl", Category: cat},
		{Keys: []string{"ctrl+shift+click"}, Description: "Add or remove a pane from multi-select", Category: cat},
		{Keys: []string{"drag pane border"}, Description: "Resize one edge: divider or floating side", Category: cat},
		{Keys: []string{"right-drag"}, Description: "Resize a pane from the nearest corner", Category: cat},
		{Keys: []string{"right-click"}, Description: "Pane menu, if the program ignores the mouse", Category: cat},
		{Keys: []string{"ctrl/shift + right-click"}, Description: "Pane menu, even if the program uses the mouse", Category: cat},
		{Keys: []string{"ctrl+click a link"}, Description: "Open the link. See appearance.link_click", Category: cat},
		{Keys: []string{"hover a link"}, Description: "Show where the link goes", Category: cat},
		{Keys: []string{"wheel"}, Description: "Scroll the scrollback, or the program", Category: cat},
		{Keys: []string{"drag right edge"}, Description: "Drag the scrollbar, if there is one", Category: cat},
		{Keys: []string{"right-click desktop"}, Description: "Desktop menu", Category: cat},
		{Keys: []string{"click dock entry"}, Description: "Restore that minimized window", Category: cat},
		{Keys: []string{"right-click dock"}, Description: "Dock menu, or the entry's own menu", Category: cat},
		{Keys: []string{"right-click workspace tab"}, Description: "Switch to, rename or close that workspace", Category: cat},
		{Keys: []string{"drag a panel"}, Description: "Move the panel. Click outside to close", Category: cat},
	}
}

func generateSidebarBindings(registry *config.KeybindRegistry, s *config.Settings) []HelpBinding {
	const cat = "Sidebar"

	bindings := generateCategoryBindings(registry, cat, []string{"focus_sidebar"})
	for _, action := range [...]string{"prefix_explore", "prefix_toggle_sidebar", "prefix_toggle_other_rail"} {
		for _, key := range registry.GetKeys(action) {
			desc := config.ActionDescriptions()[action]
			if desc == "" {
				desc = formatActionName(action)
			}
			bindings = append(bindings, HelpBinding{
				Action:      action,
				Keys:        []string{s.LeaderKey + ", " + key},
				Description: desc,
				Category:    cat,
			})
		}
	}

	addSidebar := func(actions []string) {
		for _, action := range actions {
			bindings = append(bindings, HelpBinding{
				Action:      action,
				Keys:        registry.Keys(config.TableSidebar, action),
				Description: config.ScopedDescription(config.ScopeSidebar, action, s.WorkspaceIndexOffset),
				Category:    cat,
			})
		}
	}
	addSidebar([]string{"exit", "cursor_down", "cursor_up", "first", "last", "collapse", "expand", "activate"})
	if first, last := registry.Keys(config.TableSidebar, "jump_1"), registry.Keys(config.TableSidebar, "jump_9"); len(first) > 0 && len(last) > 0 {
		bindings = append(bindings, HelpBinding{
			Keys:        []string{first[0] + "-" + last[0]},
			Description: "Jump to a session by its position in the rail",
			Category:    cat,
		})
	}
	addSidebar([]string{
		"reorder_down", "reorder_up", "section", "switch_edge", "agents_filter", "agents_sort",
		"file_search", "mail", "palette", "narrow", "widen", "new_session", "new_window",
		"menu", "kill", "rename", "accent", "help",
	})

	addTable := func(table config.Table, rows [][2]string) {
		for _, r := range rows {
			bindings = append(bindings, HelpBinding{
				Action:      r[0],
				Keys:        registry.Keys(table, r[0]),
				Description: r[1],
				Category:    cat,
			})
		}
	}
	addTable(config.TableSidebarFiles, [][2]string{
		{"file_create", "Files: make a file, or a folder with a / at the end"},
		{"file_rename", "Files: rename the file under the cursor"},
		{"file_delete", "Files: delete the file under the cursor"},
		{"file_delete_forever", "Files: delete for good, with no trash"},
		{"file_copy", "Files: copy the file under the cursor"},
		{"file_cut", "Files: cut the file under the cursor"},
		{"file_paste", "Files: paste into the folder on screen"},
		{"file_open", "Files: open the folder, or copy the file path"},
		{"file_edit", "Files: edit a text file in the configured editor"},
		{"file_copy_path", "Files: copy the path of the file or folder"},
		{"file_send", "Files: send the file or folder to a host"},
		{"file_insert_path", "Files: paste the path into the focused pane"},
		{"file_quick_look", "Files: show a preview of the file or folder"},
		{"file_open_system", "Files: open with the system opener"},
	})
	addTable(config.TableQuickLook, [][2]string{
		{"seek_down", "Preview: move forward in the file"},
		{"seek_up", "Preview: move back in the file"},
		{"go_inside", "Preview: move the keyboard inside the file"},
		{"full_size", "Preview: fill the area of the panes"},
	})
	addTable(config.TableTransfers, [][2]string{
		{config.ActionTransfersPause, "Copies: pause the copy, or go on with it"},
		{config.ActionTransfersCancel, "Copies: cancel the copy, after a question"},
		{config.ActionTransfersRetry, "Copies: try a failed copy again"},
		{config.ActionTransfersClear, "Copies: remove the copies that ended"},
		{config.ActionTransfersAnswer, "Copies: answer a copy that waits for an answer"},
	})

	bound := bindings[:0]
	for _, b := range bindings {
		if len(b.Keys) > 0 {
			bound = append(bound, b)
		}
	}
	bindings = bound

	return append(bindings, sidebarGestures()...)
}

func sidebarGestures() []HelpBinding {
	const cat = "Sidebar"
	return []HelpBinding{
		{Keys: []string{"click a row"}, Description: "Attach to that session, or focus that pane", Category: cat},
		{Keys: []string{"hover a session"}, Description: "Preview its panes in the terminals section", Category: cat},
		{Keys: []string{"drag a session"}, Description: "Reorder the sessions", Category: cat},
		{Keys: []string{"right-click a row"}, Description: "Open that row's menu", Category: cat},
		{Keys: []string{"click a header's +"}, Description: "New session, or new terminal in the one shown", Category: cat},
		{Keys: []string{"click blank rail"}, Description: "Give the rail the keyboard", Category: cat},
		{Keys: []string{"drag the rail edge"}, Description: "Resize the rail", Category: cat},
		{Keys: []string{"hover a clipped row"}, Description: "Scroll its text past the edge to read the rest", Category: cat},
		{Keys: []string{"wheel"}, Description: "Scroll the rail", Category: cat},
	}
}

func generateListBindings() []HelpBinding {
	const cat = "Modes"
	return []HelpBinding{
		{Keys: []string{"ctrl+u"}, Description: "Lists: clear a typed filter", Category: cat},
		{Keys: []string{"alt+backspace", "ctrl+w"}, Description: "Text fields: delete the last word", Category: cat},
		{Keys: []string{"wheel"}, Description: "Lists: scroll the list under the pointer", Category: cat},
		{Keys: []string{"/"}, Description: "Settings: search every tab", Category: cat},
		{Keys: []string{"1-9"}, Description: "Settings: go to that tab", Category: cat},
		{Keys: []string{"backspace"}, Description: "Settings: reset the row to its default", Category: cat},
		{Keys: []string{"ctrl+z"}, Description: "Settings: undo the last change", Category: cat},
		{Keys: []string{"tab"}, Description: "Settings search: go to the row's tab", Category: cat},
	}
}

func generateCopyModeBindings(registry *config.KeybindRegistry, s *config.Settings) []HelpBinding {
	if registry == nil {
		registry = config.NewKeybindRegistry(config.DefaultConfig())
	}
	var enter []string
	for _, key := range registry.GetConfig().Keybindings.PrefixMode["prefix_selection"] {
		enter = append(enter, s.LeaderKey+", "+key)
	}
	out := copyModeKeys(registry, enter...)
	for _, row := range []struct{ action, desc string }{
		{config.ActionCopyModeExit, "Leave copy mode"},
		{config.ActionCopyModeSinglePane, "Multi copy mode: keep copy mode on this pane only"},
		{config.ActionCopyModeAllPanes, "Go to multi copy mode on the multifocus set"},
		{config.ActionEditScrollback, "Open the scrollback in the editor"},
		{config.ActionHints, "Label the text in view to copy it"},
	} {
		if keys := registry.Keys(config.TableCopyMode, row.action); len(keys) > 0 {
			out = append(out, HelpBinding{Action: row.action, Keys: keys, Description: row.desc, Category: HelpCategoryCopyMode})
		}
	}
	return out
}

var copyModeMotionRows = []struct {
	actions     []string
	fixed       map[string]string
	lead        string
	desc, desc2 string
}{
	{actions: []string{config.ActionCopyModeLeft, config.ActionCopyModeDown, config.ActionCopyModeUp, config.ActionCopyModeRight}, desc: "Move cursor"},
	{actions: []string{config.ActionCopyModeWordForward, config.ActionCopyModeWordBackward, config.ActionCopyModeWordEnd}, fixed: map[string]string{config.ActionCopyModeWordForward: "w", config.ActionCopyModeWordBackward: "b"}, desc: "Word fwd/back/end", desc2: "Word fwd/back"},
	{actions: []string{config.ActionCopyModeBigWordForward, config.ActionCopyModeBigWordBackward, config.ActionCopyModeBigWordEnd}, desc: "Word fwd/back/end, split only at spaces"},
	{actions: []string{config.ActionCopyModeLineStart, config.ActionCopyModeFirstNonBlank, config.ActionCopyModeLineEnd}, fixed: map[string]string{config.ActionCopyModeLineStart: "0", config.ActionCopyModeFirstNonBlank: "^", config.ActionCopyModeLineEnd: "$"}, desc: "Line start/first/end", desc2: "Line start/end"},
	{actions: []string{config.ActionCopyModeBottom}, lead: "gg", desc: "Jump top/bottom"},
	{actions: []string{config.ActionCopyModeHalfPageUp, config.ActionCopyModeHalfPageDown}, desc: "Half page up/down"},
	{actions: []string{config.ActionCopyModePageUp, config.ActionCopyModePageDown}, fixed: map[string]string{config.ActionCopyModePageUp: "ctrl+b"}, desc: "Page up/down"},
	{actions: []string{config.ActionCopyModeScreenTop, config.ActionCopyModeScreenMiddle, config.ActionCopyModeScreenBottom}, desc: "Top/middle/bottom of the view"},
	{actions: []string{config.ActionCopyModeParagraphUp, config.ActionCopyModeParagraphDown}, desc: "Paragraph up/down"},
	{actions: []string{config.ActionCopyModeMatchingBracket}, desc: "Matching bracket"},
	{actions: []string{config.ActionCopyModePromptPrevious, config.ActionCopyModePromptNext}, desc: "Previous/next prompt (OSC 133)"},
	{actions: []string{config.ActionCopyModeSetMark, config.ActionCopyModeJumpMark}, desc: "Set a mark, go to a mark (then a letter)"},
	{actions: []string{config.ActionCopyModeAppend}, desc: "Add the selection to the newest paste buffer"},
	{actions: []string{config.ActionCopyModeRepeatCharSearch, config.ActionCopyModeRepeatCharSearchBack}, desc: "Repeat the last f/F/t/T forward/back"},
}

func appendCopyModeMotions(out []HelpBinding, registry *config.KeybindRegistry) []HelpBinding {
	for _, row := range copyModeMotionRows {
		var first, second []string
		if row.lead != "" {
			first = append(first, row.lead)
		}
		for _, action := range row.actions {
			keys := registry.Keys(config.TableCopyMode, action)
			if f := row.fixed[action]; f != "" {
				keys = append([]string{f}, keys...)
			}
			if len(keys) > 0 {
				first = append(first, keys[0])
			}
			if len(keys) > 1 {
				second = append(second, keys[1])
			}
		}
		if len(first) == 0 {
			continue
		}
		out = append(out, HelpBinding{Action: row.actions[0], Keys: []string{strings.Join(first, ", ")}, Description: row.desc, Category: HelpCategoryCopyMode})
		if len(second) > 0 {
			out = append(out, HelpBinding{Action: row.actions[0], Keys: []string{strings.Join(second, ", ")}, Description: cmp.Or(row.desc2, row.desc), Category: HelpCategoryCopyMode})
		}
	}
	return out
}

func copyModeKeys(registry *config.KeybindRegistry, enter ...string) []HelpBinding {
	var out []HelpBinding
	if registry != nil {
		out = make([]HelpBinding, 0, 2*len(copyModeMotionRows)+16)
	}
	if len(enter) > 0 {
		out = append(out, HelpBinding{Keys: enter, Description: "Enter copy mode", Category: "Copy Mode"})
	}
	if registry != nil {
		out = appendCopyModeMotions(out, registry)
	}
	for _, row := range []struct {
		actions []string
		fixed   string
		desc    string
	}{
		{[]string{config.ActionCopyModeFindChar, config.ActionCopyModeFindCharBack, config.ActionCopyModeTillChar, config.ActionCopyModeTillCharBack}, "", "Jump to a character on the line"},
		{[]string{config.ActionCopyModeSearchForward, config.ActionCopyModeSearchBackward}, "", "Search forward/backward. In a selection, the match moves its end"},
		{[]string{config.ActionCopyModeSearchNext, config.ActionCopyModeSearchPrevious}, "", "Repeat search/reverse"},
		{[]string{config.ActionCopyModeClearSearch}, "", "Clear the search highlights"},
		{[]string{config.ActionCopyModeSelect, config.ActionCopyModeSelectLine}, "", "Visual char/line"},
		{[]string{config.ActionCopyModeSelectBlock}, "", "Visual block"},
		{[]string{config.ActionCopyModeSwapEnds}, "", "Other end of selection, the opposite corner of a block"},
		{[]string{config.ActionCopyModeYank}, "c", "Yank to clipboard"},
		{[]string{config.ActionCopyModeTerminal, config.ActionCopyModeCancel}, "", "Exit copy mode"},
		{nil, "ctrl+c", "Exit copy mode from any state. Nothing is copied"},
	} {
		var keys []string
		for _, action := range row.actions {
			if registry != nil {
				keys = append(keys, registry.Keys(config.TableCopyMode, action)...)
			}
		}
		if row.fixed != "" {
			keys = append(keys, row.fixed)
		}
		if len(keys) == 0 {
			continue
		}
		b := HelpBinding{Keys: []string{strings.Join(keys, ", ")}, Description: row.desc, Category: "Copy Mode"}
		if len(row.actions) > 0 {
			b.Action = row.actions[0]
		}
		out = append(out, b)
	}
	return out
}

// HelpCategoryCopyMode is the section listing copy mode's keys and hints
// mode's. The ? key in hints mode opens the help on it, because the dock's
// legend has room for only some of hints mode's keys on a narrow screen.
const HelpCategoryCopyMode = "Copy Mode"

const helpHintsPrefix = "Hints: "

func generateHintsBindings(registry *config.KeybindRegistry, s *config.Settings) []HelpBinding {
	const cat = HelpCategoryCopyMode
	var bindings []HelpBinding
	presses := config.PressesByAction(registry)
	for _, open := range []struct{ action, desc string }{
		{"hints", helpHintsPrefix + "label the text on the pane"},
		{"hints_all_panes", helpHintsPrefix + "label the text on all panes"},
	} {
		if keys := presses[open.action]; len(keys) > 0 {
			bindings = append(bindings, HelpBinding{Action: open.action, Keys: keys, Description: open.desc, Category: cat})
		}
	}
	return append(bindings, hintsModeKeys(s.LeaderKey)...)
}

func hintsModeKeys(leader string) []HelpBinding {
	const cat = HelpCategoryCopyMode
	return []HelpBinding{
		{Keys: []string{"label"}, Description: helpHintsPrefix + "copy the text the label is on", Category: cat},
		{Keys: []string{"shift+label"}, Description: helpHintsPrefix + "copy the text and type it into the pane", Category: cat},
		{Keys: []string{"ctrl+label"}, Description: helpHintsPrefix + "open the link or the file, or copy other text", Category: cat},
		{Keys: []string{"backspace"}, Description: helpHintsPrefix + "remove the last letter you typed", Category: cat},
		{Keys: []string{hintsHelpKey}, Description: helpHintsPrefix + "close hints and show these keys", Category: cat},
		{Keys: []string{"esc", "q", leader}, Description: helpHintsPrefix + "close hints. q closes only when no label uses q", Category: cat},
	}
}

func generateDebugBindings(s *config.Settings) []HelpBinding {
	return []HelpBinding{
		{Keys: []string{s.LeaderKey + ", D, l"}, Description: "Toggle log viewer", Category: "Debug"},
		{Keys: []string{s.LeaderKey + ", D, c"}, Description: "Toggle cache stats", Category: "Debug"},
		{Keys: []string{s.LeaderKey + ", D, k"}, Description: "Toggle showkeys", Category: "Debug"},
		{Keys: []string{s.LeaderKey + ", D, a"}, Description: "Toggle animations", Category: "Debug"},
	}
}

func generateTapeBindings(s *config.Settings) []HelpBinding {
	bindings := []HelpBinding{}

	bindings = append(bindings, HelpBinding{
		Action:      "tape_manager",
		Keys:        []string{s.LeaderKey + ", T, m"},
		Description: "Open tape manager",
		Category:    "Tape Scripting",
	})
	bindings = append(bindings, HelpBinding{
		Action:      "tape_record",
		Keys:        []string{s.LeaderKey + ", T, r"},
		Description: "Start recording",
		Category:    "Tape Scripting",
	})
	bindings = append(bindings, HelpBinding{
		Action:      "tape_stop",
		Keys:        []string{s.LeaderKey + ", T, s"},
		Description: "Stop recording",
		Category:    "Tape Scripting",
	})

	return bindings
}

func generateSpotlightOffBindings(registry *config.KeybindRegistry, s *config.Settings) []HelpBinding {
	fixed := spotlightOffKeys()
	out := []HelpBinding{fixed[0]}
	if keys := registry.GetKeys("toggle_spotlight"); len(keys) > 0 {
		out = append(out, HelpBinding{
			Action:      "spotlight_off",
			Keys:        []string{s.LeaderKey + ", " + keys[0]},
			Description: "Turn off spotlight, in any mode",
			Category:    "Modes",
		})
	}
	return append(out, fixed[1:]...)
}

func spotlightOffKeys() []HelpBinding {
	return []HelpBinding{
		{Action: "spotlight_off", Keys: []string{"esc"}, Description: "Turn off spotlight, in window mode", Category: "Modes"},
		{Action: "spotlight_off", Keys: []string{"click the Spotlight chip"}, Description: "Turn off spotlight, in any mode", Category: "Modes"},
	}
}

func messageViewKeys() []HelpBinding {
	const cat = "Modes"
	return []HelpBinding{
		{Keys: []string{"j", "k", "up", "down"}, Description: "Message view: scroll one line", Category: cat},
		{Keys: []string{"ctrl+d", "ctrl+u", "space", "pgdown", "pgup"}, Description: "Message view: scroll half a page", Category: cat},
		{Keys: []string{"g", "G", "home", "end"}, Description: "Message view: first or last line", Category: cat},
		{Keys: []string{"y"}, Description: "Message view: copy the message", Category: cat},
		{Keys: []string{"enter"}, Description: "Message view: go to the pane the message came from", Category: cat},
		{Keys: []string{"esc", "q"}, Description: "Message view: close", Category: cat},
	}
}

// FixedKeyGroup is one context's keys that are not registry bindings: copy
// mode's motions, hints mode's labels, the message view, the list keys, and
// the pointer gestures. ID is stable, for JSON.
type FixedKeyGroup struct {
	ID       string
	Name     string
	Bindings []HelpBinding
}

// FixedKeyGroups is every key the help overlay lists that no config section
// binds, grouped by the context it acts in. `tuios keybinds list` prints them
// after the registry's bindings, so the list and the overlay read the same
// rows. leader is spelled into the rows that name it.
func FixedKeyGroups(leader string) []FixedKeyGroup {
	if leader == "" {
		leader = config.DefaultLeaderKey
	}
	return []FixedKeyGroup{
		{ID: "copy_mode", Name: "Copy mode", Bindings: copyModeKeys(nil, leader+", [")},
		{ID: "hints_mode", Name: "Hints mode", Bindings: hintsModeKeys(leader)},
		{ID: "message_view", Name: "Message view", Bindings: messageViewKeys()},
		{ID: "spotlight", Name: "Spotlight", Bindings: spotlightOffKeys()},
		{ID: "lists", Name: "Lists and panels", Bindings: generateListBindings()},
		{ID: "mouse", Name: "Mouse", Bindings: generateMouseBindings()},
		{ID: "mouse.sidebar", Name: "Sidebar mouse", Bindings: sidebarGestures()},
	}
}

func generatePrefixBindings(registry *config.KeybindRegistry) []HelpBinding {
	bindings := []HelpBinding{}

	prefixActions := []string{
		"new_window", "close_window", "prefix_rename_window",
		"prefix_next_window", "prefix_prev_window",
		"prefix_select_0", "prefix_select_1", "prefix_select_2",
		"prefix_select_3", "prefix_select_4", "prefix_select_5",
		"prefix_select_6", "prefix_select_7", "prefix_select_8", "prefix_select_9",
		"prefix_toggle_tiling", "prefix_workspace", "prefix_minimize",
		"prefix_window", "prefix_detach", "prefix_close_session", "prefix_selection",
		"toggle_help", "prefix_quit", "prefix_fullscreen", "open_settings", "prefix_keybinds", "nest",
		"split_horizontal", "split_vertical", "rotate_split",
		"equalize_splits", "prefix_layout",
		"prefix_scrollback", "prefix_screenshot", "command_palette", "prefix_session_switcher",
		"prefix_workspace_switcher", "choose_tree", "goto_picker", "new_worktree", "set_note",
		"prefix_toggle_sidebar", "toggle_spotlight", "prefix_explore",
		"prefix_jump_notif", "prefix_last_message", "prefix_mail", "prefix_inbox", "prefix_next_attention",
		"toggle_scratch", "toggle_calm", "paste_image", "paste_buffer", "choose_buffer", "prefix_transfers",
		config.ActionEditScrollback, config.ActionClearScrollback, config.ActionCopyLastOutput,
		"hints", "hints_all_panes", "display_panes", "pick_path", config.ActionCopyModeSearchForward, config.ActionCopyModeSearchBackward,
	}

	leader := cmp.Or(registry.GetConfig().Keybindings.LeaderKey, config.DefaultLeaderKey)
	for _, b := range generateCategoryBindings(registry, "Prefix Commands", prefixActions) {
		var chords []string
		for _, key := range b.Keys {
			if strings.HasPrefix(key, leader+" ") {
				chords = append(chords, key)
			}
		}
		if len(chords) > 0 {
			b.Keys = chords
			bindings = append(bindings, b)
		}
	}

	return bindings
}

func formatActionName(action string) string {
	action = strings.TrimPrefix(action, "prefix_")
	parts := strings.Split(action, "_")
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, " ")
}

var helpPaneNames = map[string][]string{
	"new_window":           {"New pane", "Open pane", "Open a pane"},
	"close_window":         {"Close pane", "Close a pane"},
	"prefix_rename_window": {"Rename pane"},
	"prefix_next_window":   {"Next pane", "Switch panes"},
	"prefix_prev_window":   {"Previous pane"},
	"prefix_fullscreen":    {"Zoom pane", "Zoom a pane"},
	"minimize_window":      {"Minimize pane"},
}

// SearchBindings ranks every binding whose description, keys or action name
// matches the query, best match first.
//
// The three fields are matched as one string. Searching them separately let a
// binding be appended twice when its keys and its action both matched, and
// gave no way to say which of three independent hits was the better one.
func SearchBindings(query string, categories []HelpCategory) []HelpBinding {
	if leader, rest, ok := strings.Cut(query, " "); ok && strings.Contains(leader, "+") {
		query = strings.ToLower(leader) + " " + rest
	}
	if query == "" {
		return []HelpBinding{}
	}

	var bindings []HelpBinding
	listed := make(map[string]bool)
	term := strings.ToLower(query)
	for _, category := range categories {
		for _, b := range category.Bindings {
			if b.Category == "Prefix Commands" && listed[b.Action] {
				continue
			}
			if b.Category != HelpCategorySidebar {
				for _, name := range helpPaneNames[b.Action] {
					if strings.Contains(strings.ToLower(name), term) {
						b.Description = name
						break
					}
				}
			}
			bindings = append(bindings, b)
			listed[b.Action] = true
		}
	}

	var m fuzzy.Matcher
	hits := m.FilterIndex(query, len(bindings), func(i int) string {
		b := bindings[i]
		return b.Description + " " + strings.Join(b.Keys, " ") + " " + b.Action
	})

	var exact, results []HelpBinding
	for _, h := range hits {
		b := bindings[h.Index]
		if slices.Contains(b.Keys, query) {
			b.Keys = []string{query}
			exact = append(exact, b)
			continue
		}
		results = append(results, b)
	}
	return append(exact, results...)
}

const (
	helpPanelInnerWidth = 74
	helpVisibleRows     = 14
	helpKeyColMax       = 30

	helpCategoryTagWidth = 48
)

var helpTabNames = map[string]string{
	"Window Management": "Windows",
	"Workspaces":        "Spaces",
	"Layout":            "Snap",
	"Tiling":            "Tiling",
	"BSP":               "BSP",
	"Mouse":             "Mouse",
	"Sidebar":           "Rail",
	"Agents":            "Agents",
	"Copy Mode":         "Copy",
	"Modes":             "Modes",
	"Debug":             "Debug",
	"Tape":              "Tape",
	"Prefix":            "Prefix",
	"Selection":         "Selection",
	"System":            "System",
	"Prefix Commands":   "Prefix",
}

func helpTabLabel(name string) string {
	if short, ok := helpTabNames[name]; ok {
		return short
	}
	return name
}

func (m *OS) helpTabKeys(query string) HelpCategory {
	rows := HelpCategory{Name: "Tabs"}
	word := "tab"
	if strings.Contains(query, "workspace") {
		word = "workspace"
	}
	keys := config.PressesByAction(m.KeybindRegistry)
	appendHelpBinding(&rows.Bindings, keys["prefix_workspace_switcher"], "Switch "+word+"s", rows.Name)
	add := func(ws int, label string) {
		if ws == 0 || m.newWorkspaceSlot(ws) != ws {
			return
		}
		var chords []string
		if len(keys["prefix_workspace"]) > 0 {
			chords = keys[fmt.Sprintf("workspace_prefix_switch_%d", ws)]
		}
		if len(chords) == 0 {
			chords = keys[fmt.Sprintf("switch_workspace_%d", ws)]
		}
		appendHelpBinding(&rows.Bindings, chords, fmt.Sprintf("%s %s %d", label, word, m.workspaceDisplayNumber(ws)), rows.Name)
	}
	tabs := m.occupiedWorkspaces()
	if i := slices.Index(tabs, m.dockWorkspace()); i >= 0 && len(tabs) > 1 {
		add(tabs[(i+1)%len(tabs)], "Next")
		add(tabs[(i+len(tabs)-1)%len(tabs)], "Previous")
	} else if query == "next "+word || query == "previous "+word {
		add(m.nextFreeWorkspace(), "No "+query+". Open")
		return rows
	}
	add(m.nextFreeWorkspace(), "New")
	return rows
}

func (m *OS) renderHelpPanel() (string, overlay.Geometry, []overlayRowHit) {
	content, geo := m.RenderHelpMenu()
	return content, geo, nil
}

func (m *OS) helpPaneActions(width int) string {
	var actions string
	for _, a := range []struct{ action, label string }{{"split_vertical", "Split"}, {"swap_left", "Swap left"}, {"resize_pane_left_5", "Resize left"}, {"prefix_detach", "Detach"}} {
		if a.action == "prefix_detach" && !m.IsDaemonSession {
			continue
		}
		key := m.afterPrefix(a.action)
		if key == "" {
			continue
		}
		leader := cmp.Or(m.KeybindRegistry.GetConfig().Keybindings.LeaderKey, config.DefaultLeaderKey)
		next := strings.TrimSpace(actions + "   " + a.label + "  " + leader + " " + key)
		if ui.Width(next) > width {
			break
		}
		actions = next
	}
	return actions
}

func (m *OS) helpSearchStart() []HelpBinding {
	leader := cmp.Or(m.KeybindRegistry.GetConfig().Keybindings.LeaderKey, config.DefaultLeaderKey)
	var bindings []HelpBinding
	for _, item := range []struct{ action, label string }{
		{"new_window", "Open a pane"},
		{"prefix_next_window", "Go to the next pane"},
		{"prefix_fullscreen", "Zoom a pane or restore its size"},
		{"close_window", "Close a pane"},
		{"prefix_detach", "Detach and keep programs running"},
	} {
		if item.action == "prefix_detach" && !m.IsDaemonSession {
			continue
		}
		if key := m.afterPrefix(item.action); key != "" {
			bindings = append(bindings, HelpBinding{
				Action: item.action, Keys: []string{leader + " " + key}, Description: item.label,
			})
		}
	}
	return bindings
}

// RenderHelpMenu renders the keybindings overlay on the kit panel.
func (m *OS) RenderHelpMenu() (string, overlay.Geometry) {
	categories := m.HelpCategories()
	if len(categories) == 0 {
		return "", overlay.Geometry{}
	}
	if m.HelpSearchMode && m.IsDaemonSession && m.agentsOn() && !m.Inbox.Unsupported {
		if key := m.pressFor("prefix_inbox", ""); key != "" {
			label := "Start an agent with the New agent button"
			if create := m.inboxKey(config.ActionInboxNewAgent); create != "" {
				key += " " + create
				label = "Start a new agent"
			}
			categories = append(categories, HelpCategory{Name: HelpCategoryAgents, Bindings: []HelpBinding{
				{Keys: []string{key}, Description: label, Category: HelpCategoryAgents},
			}})
		}
	}

	if m.HelpCategory < 0 {
		m.HelpCategory = 0
		if m.Mode == TerminalMode {
			for i, cat := range categories {
				if cat.Name == "Modes" {
					m.HelpCategory = i
					break
				}
			}
		}
	}
	if m.HelpCategory >= len(categories) {
		m.HelpCategory = len(categories) - 1
	}

	pal := m.overlayUI()
	inSearch := m.HelpSearchMode
	if inSearch && m.IsDaemonSession && m.Client == ClientLocal && m.AttachedHost == "" && serverscope.Name() == "" {
		categories = append(categories, HelpCategory{Name: "Shell", Bindings: []HelpBinding{
			{Keys: []string{"tuios attach NAME"}, Description: "Reattach to a session", Category: "Shell"},
			{Keys: []string{"tuios ls"}, Description: "List session names", Category: "Shell"},
		}})
	}

	var bindings []HelpBinding
	showCategoryTag := false
	var tabs []string
	subtitle := ""
	if inSearch && m.helpSearch.String() == "" {
		bindings = m.helpSearchStart()
	} else if inSearch {
		bindings = SearchBindings(m.helpSearch.String(), categories)
		showCategoryTag = true
	} else {
		bindings = categories[m.HelpCategory].Bindings
		tabs = make([]string, len(categories))
		for i, cat := range categories {
			tabs[i] = helpTabLabel(cat.Name)
		}
		subtitle = tmuxGlossary
	}
	if inSearch && !m.IsDaemonSession {
		var reason string
		switch strings.ToLower(strings.TrimSpace(m.HelpSearchQuery())) {
		case "detach", "reattach":
			reason = "You cannot detach in standalone mode."
		case "new session":
			reason = "New sessions need the daemon."
		}
		if reason != "" {
			bindings = []HelpBinding{
				{Description: reason},
				{Description: "Run tuios without --standalone to use sessions."},
			}
		}
	}

	width, rows, hints := m.listOverlayLayout(&listOverlay{
		Title: "Keybindings", Width: helpPanelInnerWidth, MaxVisible: helpVisibleRows,
		Search: inSearch, Hints: helpHints(inSearch, m.TourHere() != ""), Tabs: tabs, Subtitle: subtitle,
	})
	if width < helpCategoryTagWidth {
		showCategoryTag = false
	}

	m.HelpScrollOffset = max(0, min(m.HelpScrollOffset, max(len(bindings)-rows, 0)))
	start, end := m.HelpScrollOffset, min(m.HelpScrollOffset+rows, len(bindings))
	keyColW := 0
	for i := start; i < end; i++ {
		keyColW = max(keyColW, lipgloss.Width(helpKeysText(bindings[i].Keys)))
	}
	keyColW = min(keyColW, min(helpKeyColMax, max(width/2, 6)))

	lead := 0
	if subtitle != "" {
		lead = kitSubtitleRows
	}
	p := kitpanel.Panel{Title: "Keybindings", Width: width, Body: lead + rows, Hints: hints, Boxed: kitpanel.Boxed(pal), Tabs: tabs, Tab: m.HelpCategory}
	pos := ""
	if len(bindings) > rows {
		pos = fmt.Sprintf("%d-%d of %d", start+1, end, len(bindings))
	}
	if inSearch {
		before, at, after := m.helpSearch.Parts()
		p.Field = &kitpanel.Field{Before: before, At: at, After: after, Count: pos, Hint: "key or action"}
	} else {
		p.Note = pos
	}
	return m.drawKitPanel("help", p, pal, func(f *ui.Frame, r kcell.Rect) {
		if subtitle != "" {
			if r.W < len(subtitle) {
				subtitle = shortTmuxGlossary
			}
			f.TextCut(r.X, r.Y, subtitle, f.Style(kpMuted, 0), r.W)
			if m.HelpCategory == 0 && lead >= 2 {
				f.TextCut(r.X, r.Y+1, m.helpPaneActions(r.W), f.Style(kpMuted, 0), r.W)
			}
			r.Y += lead
		}
		if len(bindings) == 0 {
			msg := "No matching keybindings"
			if !inSearch {
				msg = "No keybindings in this section"
			}
			hint := kit.Hint{Key: "?", Label: "close"}
			if inSearch && m.helpSearch.String() == "" {
				msg = "Type a key or an action"
			} else if inSearch {
				hint = kit.Hint{Key: "ctrl+u", Label: "clear the search"}
			}
			kit.Empty{Title: msg, Hint: hint}.Draw(f, kcell.Rect{X: r.X, Y: r.Y, W: r.W, H: rows})
			return
		}
		for i := start; i < end; i++ {
			kitpanel.Text(f, r.X, r.Y+i-start, r.W, helpBindingRow(bindings[i], keyColW, showCategoryTag, pal, r.W), f.Style(kpSurface, 0))
		}
	})
}

func helpKeysText(keys []string) string {
	return strings.Join(keys, " "+keybindGlyphs().bullet+" ")
}

func helpBindingRow(b HelpBinding, keyColW int, showCategoryTag bool, pal *chromekit.Palette, width int) string {
	bg := pal.Surface
	keys := b.Keys
	text := helpKeysText(keys)
	for len(keys) > 1 && lipgloss.Width(text) > keyColW {
		keys = keys[:len(keys)-1]
		text = helpKeysText(keys)
	}
	text = overlay.Truncate(text, keyColW)
	key := spanSGR(chromekit.Readable(pal.AccentBright, bg), bg, true,
		chromekit.Fill(text, keyColW, bg))

	tag := ""
	tagW := 0
	if showCategoryTag && b.Category != "" {
		label := helpTabLabel(b.Category)
		tag = spanSGR(chromekit.Structure(bg), bg, false, label)
		tagW = lipgloss.Width(label) + kitColumnGap
	}

	room := max(width-keyColW-kitColumnGap-tagW, 1)
	desc := b.Description
	if b.Action == "toggle_pip" && lipgloss.Width(desc) > room {
		desc = "Toggle picture in picture"
	}
	desc = overlay.Truncate(desc, room)
	line := key + spanSGR(nil, bg, false, strings.Repeat(" ", kitColumnGap)) + spanSGR(pal.Fg, bg, false, desc)
	if tag != "" {
		if gap := width - lipgloss.Width(line) - lipgloss.Width(tag); gap >= kitColumnGap {
			line += spanSGR(nil, bg, false, strings.Repeat(" ", gap)) + tag
		}
	}
	return line
}

func helpHints(inSearch, tour bool) []overlay.Hint {
	if inSearch {
		return []overlay.Hint{
			{Key: "type", Label: "filter"},
			{Key: "↑↓", Label: "scroll"},
			{Key: "esc", Label: "back"},
			{Key: "?", Label: "close"},
		}
	}
	hints := []overlay.Hint{
		{Key: "/", Label: "search"},
		{Key: "←→", Label: "section"},
		{Key: "↑↓", Label: "scroll"},
	}
	if tour {
		hints = append(hints, overlay.Hint{Key: "t", Label: tourHint})
	}
	return append(hints, overlay.Hint{Key: "?", Label: "close"})
}

var agentHelpActions = map[string]bool{
	"agents_filter": true, "agents_sort": true, "mail": true,
	"prefix_mail": true, "prefix_inbox": true, "prefix_next_attention": true,
}

func withoutAgentHelp(cats []HelpCategory) []HelpCategory {
	out := make([]HelpCategory, 0, len(cats))
	for _, c := range cats {
		c.Bindings = sortx.DeleteFunc(slices.Clone(c.Bindings), func(b HelpBinding) bool { return agentHelpActions[b.Action] })
		for i := range c.Bindings {
			if c.Name == HelpCategorySidebar {
				if c.Bindings[i].Action == "section" {
					c.Bindings[i].Description = "Cycle the rail's sections"
				}
			}
		}
		if len(c.Bindings) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// HelpSearchQuery is the help search line's text.
func (m *OS) HelpSearchQuery() string { return m.helpSearch.String() }

// SetHelpSearchQuery replaces the help search line's text.
func (m *OS) SetHelpSearchQuery(q string) { m.helpSearch.Set(q) }

// HelpSearchKey applies one key press to the help search line (see lineKey).
// Left and right are not here: they change the section, as outside a search.
func (m *OS) HelpSearchKey(key, text string) (changed, consumed bool) {
	return lineKey(&m.helpSearch, key, text, cleanControl)
}

// HelpSearchPaste types a paste at the help search line's caret.
func (m *OS) HelpSearchPaste(s string) bool {
	return lineInsert(&m.helpSearch, s, cleanControl)
}
