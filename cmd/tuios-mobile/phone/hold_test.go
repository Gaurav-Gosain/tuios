package phone_test

import (
	"testing"
)

// TestHoldAProject: a long press on the head of a card shows what a person can
// do with the project, and on a row what they can do with the agent.
func TestHoldAProject(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := projects(t, d)
			r.hold(mid(r.starts("Menu of web").Bounds))
			for _, want := range []string{"Open the terminal", "Start an agent", "Files", "End the project"} {
				r.sees(want)
			}
			r.tap("Rename the project")
			r.sees("Rename")
			r.tap("Cancel")
			r.hold(mid(r.starts("billing-split").Bounds))
			r.sees("Open the conversation")
			r.tap("Stop the work")
			r.until("the stop goes to the machine", func() bool { return r.did("send-keys") })
		})
	}
}

// TestHoldAnAgentThatIsDone: there is no work to stop.
func TestHoldAnAgentThatIsDone(t *testing.T) {
	r := projects(t, aPhone)
	r.hold(mid(r.starts("dark-mode").Bounds))
	r.sees("Open the conversation")
	r.hides("Stop the work")
}

// TestHoldAPaneTab: the tab of a pane renames, moves and closes it, also when
// the pane is not the one in use.
func TestHoldAPaneTab(t *testing.T) {
	r := terminal(t, aPhone)
	r.hold(mid(r.starts("shell").Bounds))
	r.sees("Rename the pane")
	r.sees("Move the pane")
	r.tap("Close the pane")
	r.until("the pane closes", func() bool { return r.did("close-window") })
}

// TestHoldAWorkspace: a long press on its tab gives a workspace a name.
func TestHoldAWorkspace(t *testing.T) {
	r := terminal(t, aTablet, five)
	r.hold(mid(r.starts("Workspace 2").Bounds))
	r.tap("Rename the workspace")
	r.sees("Rename")
	r.Type("review")
	r.tap("Rename")
	r.until("the name goes to the machine", func() bool { return r.did("set-workspace-name") })
}
