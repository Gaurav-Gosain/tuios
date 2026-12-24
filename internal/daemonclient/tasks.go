package daemonclient

// Task is a card of a session's task board, as list-tasks and the task events
// give it.
type Task struct {
	ID      string      `json:"id"`
	Session string      `json:"session"`
	Title   string      `json:"title"`
	Preview string      `json:"preview"`
	Stage   string      `json:"stage"`
	StageAt int64       `json:"stage_at"`
	Holder  *TaskHolder `json:"holder"`
	By      string      `json:"by"`
	At      int64       `json:"at"`
	Blocked *TaskBlock  `json:"blocked"`
	// Project is the repository the card is for, empty for a card of its
	// session only. A pane of another session takes only a project's cards.
	Project string `json:"project,omitempty"`
	// Host is set on a card that another machine owns.
	Host        string      `json:"host,omitempty"`
	Harness     string      `json:"harness,omitempty"`
	AskFirst    bool        `json:"ask_first,omitempty"`
	Attempts    int         `json:"attempts,omitempty"`
	Note        string      `json:"note,omitempty"`
	Verify      *TaskVerify `json:"verify,omitempty"`
	Attachments int         `json:"attachment_count,omitempty"`
}

// TaskHolder is the pane that holds a card.
type TaskHolder struct {
	Window string `json:"window"`
	Host   string `json:"host,omitempty"`
	// Session is the session of the pane when it is not the card's.
	Session string `json:"session,omitempty"`
	Name    string `json:"name,omitempty"`
	Harness string `json:"harness,omitempty"`
	State   string `json:"state,omitempty"`
	HeldAt  int64  `json:"held_at"`
}

// TaskBlock is why a card waits.
type TaskBlock struct {
	Reason string `json:"reason"`
	By     string `json:"by"`
	At     int64  `json:"at"`
}

// TaskVerify is the last run of the check of a card's board.
type TaskVerify struct {
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
}

// The stages of a card, in order.
const (
	StageTodo    = "todo"
	StagePlan    = "plan"
	StageDoing   = "doing"
	StageVerify  = "verify"
	StageReview  = "review"
	StageShipped = "shipped"
	StageDone    = "done"
)
