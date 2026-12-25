package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// ClientThemePayload is the body of MsgClientTheme: the theme a client shows.
type ClientThemePayload struct {
	// Theme is the theme id, or "none" when no theme is in force and the
	// terminal's own colours show.
	Theme string
	// Background is the background panes are drawn on, as #rrggbb, or empty
	// when the client does not know it yet.
	Background string
	// Light says the background is light, by the rule the mode 2031 notice
	// uses. It means nothing when Background is empty. A plain bool, since
	// gob does not send a pointer to false.
	Light bool
	// Preview says the theme picker or the theme editor shows the theme on
	// the way to a pick. It is not in force until a report with Preview false.
	Preview bool
}

// ThemeEvent is the theme a theme event reports.
type ThemeEvent struct {
	ID         string `json:"id"`
	Background string `json:"background,omitempty"`
	Light      *bool  `json:"light,omitempty"`
	Preview    bool   `json:"preview"`
}

const maxClientThemeFrame = 1024

const maxThemeIDBytes = 128

func isHexColour(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (d *Daemon) handleClientTheme(cs *connState, msg *Message) error {
	var p ClientThemePayload
	if err := msg.ParsePayload(&p); err != nil {
		return errfmt.Errorf("invalid client theme payload: %w", err)
	}
	if p.Theme == "" || len(p.Theme) > maxThemeIDBytes {
		return errfmt.Errorf("client theme id must have 1 to %d bytes", maxThemeIDBytes)
	}
	if p.Background != "" && !isHexColour(p.Background) {
		return errfmt.Errorf("client theme background %q is not #rrggbb", p.Background)
	}
	cs.mu.Lock()
	sessionID, clientID, pid := cs.sessionID, cs.clientID, cs.peerPID
	cs.mu.Unlock()
	ev := streamEvent{
		Type:     EventTheme,
		ClientID: clientID,
		PID:      pid,
		Theme:    &ThemeEvent{ID: p.Theme, Background: p.Background, Preview: p.Preview},
	}
	if p.Background != "" {
		ev.Theme.Light = &p.Light
	}
	if sess := d.manager.GetSessionByID(sessionID); sess != nil {
		ev.Session = sess.Name()
	}
	d.events.publish(ev)
	return nil
}

// ReportTheme tells the daemon the theme this client shows. It sends nothing
// to a daemon whose welcome did not set ThemeEvents, which would refuse the
// type.
func (c *TUIClient) ReportTheme(p ClientThemePayload) error {
	if c == nil || !c.themeEvents {
		return nil
	}
	msg, err := NewMessage(MsgClientTheme, &p)
	if err != nil {
		return err
	}
	return c.send(msg)
}
