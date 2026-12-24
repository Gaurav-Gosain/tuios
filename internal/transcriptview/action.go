package transcriptview

// StepAction identifies the step a client draws. ToolAction still describes
// the underlying call for command results and turn counts.
func StepAction(e *Entry) Action {
	if e.Image != nil {
		return ActionPicture
	}
	switch e.Kind {
	case KindThinking:
		return ActionThinking
	case KindTodos:
		return ActionTodos
	case KindPlan:
		return ActionPlan
	case KindHelper:
		return ActionHelper
	case KindError:
		return ActionError
	case KindLimit:
		return ActionLimit
	case KindCompact:
		return ActionSummary
	}
	if len(e.Questions) > 0 {
		return ActionQuestion
	}
	for _, call := range e.Calls {
		switch call.Verb {
		case CallAskHuman:
			return ActionQuestion
		case CallRead, CallAsk, CallSend:
			return ActionMail
		case CallDelegate, CallStart:
			return ActionHelper
		}
	}
	action := ToolAction(e.Tool, e.Diff != nil)
	if e.Created && action == ActionEdit {
		return ActionCreate
	}
	return action
}
