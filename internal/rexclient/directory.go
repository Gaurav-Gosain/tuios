package rexclient

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// AttachAllScope is AttachAll with the event scope named: "session" for the
// structure of every session, "all" for the block events as well, such as a
// terminal's title or program status.
func (c *Control) AttachAllScope(scope string, wait time.Duration) ([]SessionRef, error) {
	raw, err := c.CallWithin("session.attach_all", struct {
		Scope string `json:"event_scope"`
	}{scope}, wait)
	if err != nil {
		return nil, err
	}
	var res struct {
		Sessions []SessionRef `json:"sessions"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Sessions, err
}

// BlockInfo is one block of a session as session.list_blocks gives it.
// Placement is "placed" for a block in a window and "detached" for one in
// none. Treat any other value as detached.
type BlockInfo struct {
	Host      string `json:"host"`
	BlockID   string `json:"block_id"`
	Label     string `json:"label"`
	Creator   string `json:"creator_name"`
	Flavor    string `json:"flavor"`
	Placement string `json:"placement"`
	WindowID  string `json:"window_id"`
}

// ListBlocks lists every block of a session, the detached ones too.
func (c *Control) ListBlocks(sessionID string, wait time.Duration) ([]BlockInfo, error) {
	raw, err := c.CallWithin("session.list_blocks", sessionRef{sessionID}, wait)
	if err != nil {
		return nil, err
	}
	var res struct {
		Blocks []BlockInfo `json:"blocks"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Blocks, err
}

// Title reads a terminal block's title, "" for a block with none.
func (c *Control) Title(b Block, wait time.Duration) (string, error) {
	raw, err := c.CallWithin("com.superlogical.terminal.title", blockArgs{b.SessionID, b.BlockID, struct{}{}}, wait)
	if err != nil {
		return "", err
	}
	var res struct {
		Title string `json:"title"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Title, err
}

// Foreground names the program in the foreground of a terminal block, as
// Rex advises: its script, else its argv0, else its name. Rex never gives
// the other arguments, because they can hold secrets.
func (c *Control) Foreground(b Block, wait time.Duration) (string, error) {
	raw, err := c.CallWithin("com.superlogical.terminal.process", blockArgs{b.SessionID, b.BlockID, struct{}{}}, wait)
	if err != nil {
		return "", err
	}
	var res struct {
		Foreground *struct {
			Script string `json:"script"`
			Argv0  string `json:"argv0"`
			Name   string `json:"name"`
		} `json:"foreground"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil || res.Foreground == nil {
		return "", err
	}
	f := res.Foreground
	for _, s := range []string{f.Script, f.Argv0, f.Name} {
		if s != "" {
			return s, nil
		}
	}
	return "", nil
}

// StatusRecord is one Program Status (OSC 7501) record of a terminal block.
// Title and Msg are the decoded texts.
type StatusRecord struct {
	Owner struct {
		PID  int
		Name string
	} `json:"owner"`
	ID        string    `json:"id,omitempty"`
	State     string    `json:"state"`
	Kind      string    `json:"kind,omitempty"`
	App       string    `json:"app,omitempty"`
	Effective string    `json:"effective_app,omitempty"`
	Title     string    `json:"title,omitempty"`
	Msg       string    `json:"msg,omitempty"`
	Progress  *int      `json:"progress,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ProgramStatus returns the status records the programs in a terminal block
// reported.
func (c *Control) ProgramStatus(b Block, wait time.Duration) ([]StatusRecord, error) {
	raw, err := c.CallWithin("com.superlogical.terminal.program_status", blockArgs{b.SessionID, b.BlockID, struct{}{}}, wait)
	if err != nil {
		return nil, err
	}
	var res struct {
		Records []StatusRecord `json:"records"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Records, err
}

// CloseBlock closes a block and ends its program.
func (c *Control) CloseBlock(b Block, wait time.Duration) error {
	_, err := c.CallWithin("block.close", b, wait)
	return err
}

// Host is one entry of a server's host list: another Rex server, by label.
type Host struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Endpoints []string `json:"endpoints"`
}

// Hosts reads the server's host list.
func (c *Control) Hosts(wait time.Duration) ([]Host, error) {
	raw, err := c.CallWithin("hosts.list", nil, wait)
	if err != nil {
		return nil, err
	}
	var res struct {
		Hosts []Host `json:"hosts"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Hosts, err
}
