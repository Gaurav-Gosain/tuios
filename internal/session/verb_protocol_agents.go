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
		{name: "agent-hook-event", scope: scopeSelf, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbAgentHookEvent},
		{name: "agent-statusline-event", scope: scopeSelf, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbAgentStatusLineEvent},
		{name: "agent-transcript", scope: scopeDeny, link: needTranscripts, rules: ruleAgent, handler: (*Daemon).verbAgentTranscript},
		{name: "read-agent", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbReadAgent},
		{name: "review-diff", scope: scopeRead, link: needWrite, rules: ruleJudgeReads, handler: (*Daemon).verbReviewDiff},
		{name: "review-stage", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbReviewStage},
		{name: "review-revert", scope: scopeDeny, link: needWrite, handler: (*Daemon).verbReviewRevert},
		{name: "review-note", scope: scopeWrite, link: needWrite, handler: (*Daemon).verbReviewNote},
		{name: "send-review", scope: scopeWrite, link: needWrite, rules: ruleAgent | ruleTypes | ruleSaves, handler: (*Daemon).verbSendReview},
		{name: "compare-fan", scope: scopeRead, link: needList, rules: ruleAgent | ruleJudgeReads, handler: (*Daemon).verbCompareFan},
		{name: "verify-fan", scope: scopeLaunch, link: needOpen | needWrite, rules: ruleAgent, handler: (*Daemon).verbVerifyFan},
		{name: "set-fan-verdict", scope: scopeLaunch, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbSetFanVerdict,
			keeps: "it ends the reach of the judge that calls it, and it returns only the verdict of the caller"},
		{name: "judge-fan", scope: scopeLaunch, link: needOpen | needWrite, rules: ruleAgent, handler: (*Daemon).verbJudgeFan},
		{name: "keep-draft", scope: scopeDeny, link: needWrite, rules: ruleAgent | ruleTypes | ruleTypesNow, handler: (*Daemon).verbKeepDraft},
		{name: "keep-fan", scope: scopeDeny, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbKeepFan},
		{name: "mark-attention", scope: scopeDeny, link: needWrite, rules: ruleAgent, handler: (*Daemon).verbMarkAttention},
		{name: "agent-activity", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbAgentActivity},
		{name: "steer-agent", scope: scopeWrite, link: needWrite, rules: ruleAgent | ruleTypes | ruleTypesNow, handler: (*Daemon).verbSteerAgent},
		{name: "stop-turn", scope: scopeWrite, link: needWrite, rules: ruleAgent | ruleTypes | ruleTypesNow, handler: (*Daemon).verbStopTurn},
		{name: "queue-prompt", scope: scopeWrite, link: needWrite, rules: ruleAgent | ruleTypes | ruleSaves, handler: (*Daemon).verbQueuePrompt},
		{name: "reply-history", scope: scopeDeny, link: needRespond, rules: ruleAgent, handler: (*Daemon).verbReplyHistory},
		{name: "add-reply-history", scope: scopeDeny, link: needRespond, rules: ruleAgent, handler: (*Daemon).verbAddReplyHistory},
		{name: "list-queued", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbListQueued},
		{name: "cancel-queued", scope: scopeWrite, link: needWrite, rules: ruleAgent | ruleSaves, handler: (*Daemon).verbCancelQueued},
		{name: "get-approval", scope: scopeRead, link: needList, rules: ruleAgent, handler: (*Daemon).verbGetApproval},
	})
}
