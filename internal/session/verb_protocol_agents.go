package session

import (
	"slices"
)

var (
	reviewNoteActions    = []string{"add", "edit", "remove", "list", "clear"}
	reviewIndexModes     = []string{"unstaged", "staged"}
	reviewStageActions   = []string{"stage", "unstage", "undo"}
	reviewNoteSides      = []string{"new", "old"}
	markAttentionActions = []string{"snooze", "wake", "unread", "restore", "settle", "unsettle"}
	approvalKinds        = []string{AttentionApproval, AttentionPlan}
	activityEvents       = []string{ActivityPrompt, ActivityTool, ActivityToolDone, ActivityToolFailed, ActivityTurnEnd}
	reportActivityEvents = slices.Concat(activityEvents, []string{ActivitySubagentStart, ActivitySubagentStop, ActivitySessionStart, ActivitySubagentUpdate})
)

func agentWorkVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "agent-hook-event", scope: scopeSelf, link: needWrite, params: "*harness;event;payload;payload_json:object;env:object;explain:bool;forwarder:bool", returns: "stdout;?explain:object", handler: (*Daemon).verbAgentHookEvent},
		{name: "agent-statusline-event", scope: scopeSelf, link: needWrite, params: "*harness;payload;payload_json:object;env:object;turn_end:bool;explain:bool;forwarder:bool", returns: "sent:bool;skip;error;?explain:object", handler: (*Daemon).verbAgentStatusLineEvent},
		{name: "agent-transcript", scope: scopeDeny, link: needTranscripts, params: "session;*window;*human_nonce;after;before;limit:int=200;image", returns: "session;window;harness;cursor;reset:bool;more:bool;older;entries:[]object;media_type;data;untrusted:bool", render: "highlight", handler: (*Daemon).verbAgentTranscript},
		{name: "read-agent", scope: scopeRead, link: needList, params: "session;window;list:int=0;turn;answer_to;wait{answer|taken};timeout:int=300000", returns: "session;window;name;state;prompt:object;open_turn:object;later_turn:object;note;turns:[]object;untrusted:bool", handler: (*Daemon).verbReadAgent},
		{name: "review-diff", scope: scopeRead, link: needWrite, params: "session;window;base;against;uncommitted:bool=false;paths:[]string;context:int=3;index{unstaged|staged};highlight:bool=false;origins:bool=false;dir;paged:bool=false;page:object", returns: "session;window;repo_root;worktree;base;base_sha;index;classes:[]string;uncommitted:bool;tree_sha;against;against_tree;files:[]object;totals:object;truncated:bool;notes:[]object;authors:[]object;page:object;untrusted:bool", render: "highlight", handler: (*Daemon).verbReviewDiff},
		{name: "review-stage", scope: scopeDeny, link: needWrite, params: "*action{stage|unstage|undo};session;window;path;hunk;lines:[]int;context:int=3;undo:object;human_nonce", returns: "session;window;worktree;path;action;undo:object", handler: (*Daemon).verbReviewStage},
		{name: "review-revert", scope: scopeDeny, link: needWrite, params: "*action{revert|undo};session;window;path;hunk;sum;base;uncommitted:bool;context:int=3;id;human_nonce", returns: "session;window;worktree;path;action;id;lines:int", handler: (*Daemon).verbReviewRevert},
		{name: "review-note", scope: scopeWrite, link: needWrite, params: "*action{add|edit|remove|list|clear};session;window;path;line:int;side=new{new|old};quote;hunk;text;id;to;human_nonce", returns: "session;window;worktree;id;removed:int;kept:int;notes:[]object", handler: (*Daemon).verbReviewNote},
		{name: "send-review", scope: scopeWrite, link: needWrite, params: "session;window;ids:[]string;to;now:bool=false;human_nonce", returns: "notes:int;ids:[]string;queued_id;position:int;queued:int;delivering:bool;withheld:[]string;withheld_reason;messages:[]object", handler: (*Daemon).verbSendReview},
		{name: "compare-fan", scope: scopeRead, link: needList, params: "session;changes:bool=true;detail:bool=false", returns: "group;repo;repo_root;base;rows:[]object;prompt;verdict:object;total:int", handler: (*Daemon).verbCompareFan},
		{name: "verify-fan", scope: scopeLaunch, link: needOpen | needWrite, params: "session;*command;timeout_ms:int;env:object", returns: "group;command;sessions:[]string;skipped:[]object", handler: (*Daemon).verbVerifyFan},
		{name: "set-fan-verdict", scope: scopeLaunch, link: needWrite, params: "*session;*pick;*summary;reasons:[]string;notes:object", returns: "group;pick;by;attempts:[]string", handler: (*Daemon).verbSetFanVerdict},
		{name: "judge-fan", scope: scopeLaunch, link: needOpen | needWrite, params: "*session;agent;env:object;ready_timeout:int=120000", returns: "judge_session;group;window_id", handler: (*Daemon).verbJudgeFan},
		{name: "keep-fan", scope: scopeDeny, link: needWrite, params: "*session;stash:bool=false;force:bool=false;merge:bool=false;merge_mode=merge{merge|squash|ff-only};into;group;repo_root;fan_id;siblings:[]string;ignored:object", returns: "kept;branch;group;removed:[]object;left:int;merge:object", handler: (*Daemon).verbKeepFan},
		{name: "mark-attention", scope: scopeDeny, link: needWrite, params: "id;session;window;kind@attention_kinds;*action{snooze|wake|unread|restore|settle|unsettle};until:int;for_ms:int;until_change:bool=false;*human_nonce", returns: "id;action;window;snoozed_until:int", handler: (*Daemon).verbMarkAttention},
		{name: "agent-activity", scope: scopeRead, link: needList, params: "session;window;since:int;since_seq:int;limit:int=64;recap:bool=false", returns: "entries:[]object;window;last_seq:int;recap:object;untrusted:bool", handler: (*Daemon).verbAgentActivity},
		{name: "queue-prompt", scope: scopeWrite, link: needWrite, params: "session;window;text;parts:[]object;check_images:bool;human_nonce;from;client_id;host", returns: "images:bool;id;position:int;queued:int;delivering:bool;parts:int;duplicate:bool;saved:bool;warning", handler: (*Daemon).verbQueuePrompt},
		{name: "reply-history", scope: scopeDeny, link: needRespond, params: "*target;human_nonce", returns: "target;entries:[]object", handler: (*Daemon).verbReplyHistory},
		{name: "add-reply-history", scope: scopeDeny, link: needRespond, params: "*target;*parts:[]object;human_nonce", returns: "dropped:[]string", handler: (*Daemon).verbAddReplyHistory},
		{name: "list-queued", scope: scopeRead, link: needList, params: "session;window;host", returns: "session;entries:[]object", handler: (*Daemon).verbListQueued},
		{name: "cancel-queued", scope: scopeWrite, link: needWrite, params: "session;window;id;all:bool=false;human_nonce;host;if_no_question:bool=false", returns: "cancelled:[]string;queued:int", handler: (*Daemon).verbCancelQueued},
		{name: "get-approval", scope: scopeRead, link: needList, params: "*request_id;session", returns: "request_id;kind{approval|plan};session;window;summary;tool;target;options:[]string;always_scope:[]string;plan;plan_sha;edit:object;edit_sha;risk:[]object;deny_message:bool;untrusted:bool", handler: (*Daemon).verbGetApproval},
	})
}
