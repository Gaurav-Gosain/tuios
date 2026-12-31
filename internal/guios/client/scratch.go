package client

import (
	"cmp"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const scratchStoppedWait = 1500 * time.Millisecond

func (c *Client) openScratch(p proto.ScratchParams) error {
	name := cmp.Or(p.Name, config.DefaultScratchName)
	args := map[string]any{"session": c.st.nameOf(p.Session), "scratch": true, "scratch_name": name, "name": "",
		"width": p.Width, "height": p.Height, "wait": true, "timeout": int(scratchStoppedWait / time.Millisecond)}
	if len(p.Command) > 0 {
		args["command"] = p.Command
	}
	if p.Dir != "" {
		args["cwd"] = p.Dir
	}
	if p.From != "" {
		args["cwd_from"] = p.From
	}
	vc, err := c.dial()
	if err != nil {
		return scratchFailed(err)
	}
	defer func() { _ = vc.Close() }()
	raw, err := vc.CallWithTimeout("popup", args, scratchStoppedWait+5*time.Second)
	if session.VerbErrCode(err) == session.ErrVerbTimeout || err != nil && strings.Contains(err.Error(), session.ErrScratchExists.Error()) {
		return nil
	}
	if err != nil {
		return scratchFailed(err)
	}
	var res struct {
		Type     string `json:"type"`
		ExitCode int    `json:"exit_code"`
	}
	if jsonx.Unmarshal(raw, &res) == nil && res.Type == "popup_result" && res.ExitCode != 0 {
		return errfmt.Errorf("the command %s stopped with exit code %d", cmp.Or(p.Title, name), res.ExitCode)
	}
	return nil
}

func scratchFailed(err error) error {
	why := strings.TrimSpace(err.Error())
	if why == "" {
		return errfmt.Errorf("the scratch terminal did not open, try again")
	}
	return errfmt.Errorf("the scratch terminal did not open: %s", strings.TrimSuffix(why, "."))
}
