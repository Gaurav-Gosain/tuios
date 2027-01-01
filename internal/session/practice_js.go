package session

import "errors"

// Practice is unavailable in the browser. The tour requires a local daemon.
type Practice struct{}

// Do rejects session operations in the browser.
func (*Practice) Do(string) error {
	return errors.New("Open tuios in a terminal to practice with sessions.")
}

// Done reports that the browser cannot perform session operations.
func (*Practice) Done(string) bool { return false }

// Close has no resources to release in the browser.
func (*Practice) Close() {}

// Start reports that the browser cannot run the practice session.
func (p *Practice) Start() error { return p.Do("") }

// Sessions returns no practice sessions in the browser.
func (*Practice) Sessions() []SessionInfo { return nil }
