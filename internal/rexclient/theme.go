package rexclient

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// SetTheme sets a terminal block's default colours. Rex applies them at once
// when no client owns the block, and otherwise when this connection becomes
// its owner.
func (c *Control) SetTheme(b Block, colors any, wait time.Duration) error {
	_, err := c.CallWithin("com.superlogical.terminal.set_theme", blockArgs{b.SessionID, b.BlockID, colors}, wait)
	return err
}

// ClientInfo is one client connected to the Rex server.
type ClientInfo struct {
	ID   string `json:"client_id"`
	Info struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"info"`
}

// Clients lists the connected clients of the kinds, every client when kinds
// is empty.
func (c *Control) Clients(kinds []string, wait time.Duration) ([]ClientInfo, error) {
	raw, err := c.CallWithin("client.list", struct {
		Kinds []string `json:"kinds,omitempty"`
	}{kinds}, wait)
	if err != nil {
		return nil, err
	}
	var res struct {
		Clients []ClientInfo `json:"clients"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Clients, err
}

// Perform asks another client to run one of its actions, such as the Rex
// app's client.theme.import, and waits for its answer.
func (c *Control) Perform(clientID, action string, args any, wait time.Duration) error {
	_, err := c.CallWithin("client.perform", struct {
		ClientID  string `json:"client_id"`
		Action    string `json:"action"`
		Args      any    `json:"args,omitempty"`
		TimeoutMS int64  `json:"timeout_ms"`
	}{clientID, action, args, wait.Milliseconds()}, wait+time.Second)
	return err
}
