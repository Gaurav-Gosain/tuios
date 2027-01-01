//go:build !js

package session

import "errors"

var practiceStuck = "The session did not change. Restart the tour."

// Practice owns a private session manager and one pane. None of its sessions
// can be found through a daemon. They never save or remove session files.
type Practice struct {
	manager      *Manager
	work, review *Session
	pane         WindowState
	view         *PTY
}

// Close releases the practice sessions, even if the tour stopped halfway.
func (p *Practice) Close() {
	if p != nil && p.manager != nil {
		p.manager.Shutdown()
		p.manager = nil
		p.view = nil
	}
}

// Start creates a private source session and attaches its viewer to the pane.
func (p *Practice) Start() error {
	p.manager = NewManager()
	p.manager.practice = true
	var err error
	p.work, err = p.manager.CreateSession("work", nil, 60, 16)
	if err == nil {
		err = p.openPracticePane()
	}
	if err != nil {
		p.Close()
		return err
	}
	p.attach(p.work)
	return nil
}

func (p *Practice) openPracticePane() error {
	var err error
	p.pane, err = p.work.AddDaemonWindowWith(NewWindowOptions{Title: "build", Command: []string{"/bin/cat"}, Focus: true}, nil)
	return err
}

// Sessions returns only the private manager's rows and their viewer state.
func (p *Practice) Sessions() []SessionInfo {
	if p.manager == nil {
		return nil
	}
	rows := p.manager.ListSessions()
	for i := range rows {
		rows[i].Attached = p.view != nil && p.manager.GetSession(rows[i].Name).GetPTY(p.pane.PTYID) == p.view
	}
	return rows
}

// Do performs a session operation only inside this practice. The viewer is
// attached directly to the pane, with no network or daemon socket.
func (p *Practice) Do(action string) error {
	var err error
	switch action {
	case "create":
		p.review, err = p.manager.CreateSession("draft", nil, 60, 16)
	case "rename":
		_, err = p.manager.RenameSession("draft", "review")
	case "move":
		if p.review == nil {
			break
		}
		var transfer *paneTransfer
		transfer, err = p.work.releaseWindow(p.pane.ID, p.review.Name())
		if err == nil {
			if _, err = p.review.adoptWindow(transfer, 1, true); err != nil {
				p.work.returnWindow(transfer)
			} else {
				p.work.noteTUIClients(0)
				p.review.noteTUIClients(1)
			}
		}
	case "detach":
		if p.view != nil {
			p.view.Unsubscribe("practice")
			p.review.noteTUIClients(0)
			p.view = nil
		}
	case "restore":
		p.attach(p.review)
	case "close":
		err = p.manager.DeleteSession("review")
		if err == nil {
			p.Close()
		}
	}
	if err == nil && !p.Done(action) {
		return errors.New(practiceStuck)
	}
	return err
}

func (p *Practice) attach(s *Session) {
	if s != nil && p.view == nil {
		p.view = s.GetPTY(p.pane.PTYID)
		if p.view != nil {
			p.view.Subscribe("practice", 0)
			s.noteTUIClients(1)
		}
	}
}

// Done checks the result in the session manager and in the pane's subscriptions.
func (p *Practice) Done(action string) bool {
	if p.manager == nil {
		return action == "close" && p.review != nil
	}
	if p.review == nil {
		return false
	}
	switch action {
	case "create":
		return p.manager.GetSession("draft") == p.review
	case "rename":
		return p.manager.GetSession("review") == p.review
	case "move", "detach", "restore":
		pty := p.review.GetPTY(p.pane.PTYID)
		if pty == nil || pty.IsExited() || p.work.GetPTY(p.pane.PTYID) != nil {
			return false
		}
		return (pty.subscriberFor("practice") == nil) == (action == "detach")
	}
	return false
}
