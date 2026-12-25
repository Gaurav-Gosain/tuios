package session

func taskVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "attach-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbAttachTask},
		{name: "detach-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbDetachTask},
		{name: "get-task-attachment", scope: scopeRead, link: needList, handler: (*Daemon).verbGetTaskAttachment},
		{name: "add-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbAddTask},
		{name: "list-tasks", scope: scopeRead, link: needList, handler: (*Daemon).verbListTasks},
		{name: "get-task", scope: scopeRead, link: needList, rules: ruleSaves, handler: (*Daemon).verbGetTask},
		{name: "claim-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbClaimTask},
		{name: "finish-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbFinishTask},
		{name: "set-task-stage", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbSetTaskStage},
		{name: "block-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbBlockTask},
		{name: "release-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbReleaseTask},
		{name: "remove-task", scope: scopeTask, link: needWrite, rules: ruleSaves, handler: (*Daemon).verbRemoveTask},
	})
}
