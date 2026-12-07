package trpserver

import (
	"fmt"
	"os"
	"path/filepath"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// GetVerb is the verb that asks the server for a file. The server serves it
// itself: it is not a verb of the daemon. Its params are path, the file on
// the server, and transfer, the id of the transfer stream the server then
// opens for it.
const GetVerb = "trp.get"

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return home
}

func (cs *clientSession) receiveFile(lc *linkConn, _ uint64, st transport.Stream) {
	res, err := trplink.ReceiveFile(lc.ctx, st, func(o *msg.TransferOffer) (string, error) {
		return trplink.TargetPath(o.Path, o.Name, homeDir())
	}, nil)
	switch {
	case err != nil && trplink.Retry(err):
		cs.s.cfg.Logf("trp: a file from the client stopped at a lost link, kept for a resume: %v", err)
	case err != nil:
		cs.s.cfg.Logf("trp: a file from the client was not written: %v", err)
	case res.Held():
		cs.s.cfg.Logf("trp: %s holds the same bytes, nothing to write", res.Path)
	case res.Offset > 0:
		cs.s.cfg.Logf("trp: wrote %s from the client, resumed at byte %d", res.Path, res.Offset)
	default:
		cs.s.cfg.Logf("trp: wrote %s from the client", res.Path)
	}
}

func (cs *clientSession) sendFile(lc *linkConn, v *msg.Verb) *msg.VerbResult {
	var p struct {
		Path     string `json:"path"`
		Transfer uint64 `json:"transfer"`
	}
	if err := jsonx.Unmarshal(v.Params, &p); err != nil || p.Path == "" || p.Transfer == 0 {
		return &msg.VerbResult{Error: GetVerb + " needs path and transfer"}
	}
	src := p.Path
	if !filepath.IsAbs(src) {
		src = filepath.Join(homeDir(), src)
	}
	info, err := os.Stat(src)
	if err != nil {
		return &msg.VerbResult{Error: err.Error()}
	}
	if !info.Mode().IsRegular() {
		return &msg.VerbResult{Error: fmt.Sprintf("%s is not a regular file. TRP version 1 copies one file at a time", p.Path)}
	}
	go func() {
		st, err := session.OpenStream(lc.ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: p.Transfer}, lc.pacer)
		if err != nil {
			return
		}
		res, err := trplink.SendFile(lc.ctx, st, p.Transfer, src, "", nil)
		switch {
		case err != nil:
			cs.s.cfg.Logf("trp: %s was not sent: %v", src, err)
		case res.Held():
			cs.s.cfg.Logf("trp: the client holds the same bytes of %s, nothing to send", src)
		case res.Offset > 0:
			cs.s.cfg.Logf("trp: sent %s to the client, resumed at byte %d", src, res.Offset)
		default:
			cs.s.cfg.Logf("trp: sent %s to the client", src)
		}
	}()
	res, _ := jsonx.Marshal(map[string]any{"type": "trp_get", "size": info.Size(), "name": info.Name()})
	return &msg.VerbResult{Result: res}
}
