package trpserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

// GetVerb is the verb that asks the server for a file. The server serves it
// itself: it is not a verb of the daemon. Its params are path, the file on
// the server, and transfer, the id of the transfer stream the server then
// opens for it.
const GetVerb = "trp.get"

var errProtected = errors.New("This path is protected. Choose a file that is not a key, a shell start file or a tuios setting.")

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return home
}

func (cs *clientSession) receiveFile(lc *linkConn, _ uint64, st transport.Stream) {
	var dest, stage string
	var parent *os.Root
	defer func() {
		if parent != nil {
			_ = parent.Close()
		}
	}()
	resolve := func(o *msg.TransferOffer) (string, error) {
		if cs.token == nil {
			return trplink.TargetPath(o.Path, o.Name, homeDir())
		}
		if filepath.Base(o.Name) != o.Name || !filepath.IsLocal(o.Name) || o.Name == "." {
			return "", errors.New("choose a file name")
		}
		var err error
		parent, dest, err = cs.tokenFolder(o.Path, o.Name)
		if err != nil {
			return "", err
		}
		if tuiosession.DeniedPath(dest, true) {
			return "", errProtected
		}
		if _, err := parent.Lstat(filepath.Base(dest)); !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("this file exists or is unavailable. Choose another name")
		}
		stage, err = os.MkdirTemp(filepath.Dir(cs.s.tokens.Path), "incoming-")
		if err != nil {
			return "", err
		}
		return filepath.Join(stage, "data"), nil
	}
	commit := func(src, _ string) error {

		now, again, err := cs.tokenFolder(dest, "")
		if err != nil {
			return err
		}
		defer func() { _ = now.Close() }()
		a, err := parent.Stat(".")
		if err != nil {
			return err
		}
		b, err := now.Stat(".")
		if err != nil || again != dest || !os.SameFile(a, b) {
			return errors.New("the folder changed. Start the copy again")
		}
		root, err := os.OpenRoot(filepath.Dir(src))
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		return pathroot.PublishAcross(root, filepath.Base(src), now, filepath.Base(dest))
	}
	if cs.token == nil {
		commit = nil
	}
	res, err := trplink.ReceiveWithCommit(lc.ctx, st, resolve, nil, commit)
	if stage != "" {
		_ = os.RemoveAll(stage)
		res.Path = dest
	}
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
	var file *os.File
	if cs.token != nil {
		parent, target, err := cs.tokenFolder(p.Path, "")
		if err != nil {
			return &msg.VerbResult{Error: err.Error()}
		}
		defer func() { _ = parent.Close() }()
		src = target
		if tuiosession.DeniedPath(src, false) {
			return &msg.VerbResult{Error: errProtected.Error()}
		}
		base := filepath.Base(src)
		fi, err := parent.Lstat(base)
		if err != nil || !fi.Mode().IsRegular() {
			return &msg.VerbResult{Error: "Choose a regular file in a token folder."}
		}
		file, err = pathroot.OpenFileIn(parent, base, os.O_RDONLY, 0)
		if err != nil {
			return &msg.VerbResult{Error: err.Error()}
		}
	}
	var info os.FileInfo
	var err error
	if file == nil {
		info, err = os.Stat(src)
	} else {
		info, err = file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = file.Close()
		}
	}
	if err != nil {
		return &msg.VerbResult{Error: err.Error()}
	}
	if !info.Mode().IsRegular() {
		return &msg.VerbResult{Error: fmt.Sprintf("%s is not a regular file. TRP version 1 copies one file at a time", p.Path)}
	}
	go func() {
		if file != nil {
			defer func() { _ = file.Close() }()
		}
		st, err := session.OpenStream(lc.ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: p.Transfer}, lc.pacer)
		if err != nil {
			return
		}
		var res trplink.Result
		if file != nil {
			res, err = trplink.SendOpenFile(lc.ctx, st, p.Transfer, file)
		} else {
			res, err = trplink.SendFile(lc.ctx, st, p.Transfer, src, "", nil)
		}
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

func (cs *clientSession) tokenFolder(path, name string) (*os.Root, string, error) {
	rec, err := cs.s.tokens.Live(cs.token.id, time.Now())
	if err != nil || !rec.Has(trptoken.StreamTransfer) {
		return nil, "", errors.New("this token cannot transfer files. Select a live transfer token")
	}
	roots, err := trptoken.FileFolders(rec.FilesRoots)
	if err != nil {
		return nil, "", err
	}
	if path == "" && name != "" {
		path = roots[0] + "/"
	}
	folder := strings.HasSuffix(filepath.ToSlash(path), "/")
	path = pathroot.ExpandHome(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(homeDir(), path)
	}
	for _, dir := range roots {
		dir = pathroot.ExpandHome(dir)
		rel, ok := pathroot.Within(dir, path)
		if !ok || !filepath.IsAbs(dir) {
			continue
		}
		if name != "" && (folder || rel == ".") {
			rel = filepath.Join(rel, name)
		}
		if rel == "." {
			break
		}
		anchor := filepath.VolumeName(dir) + string(filepath.Separator)
		if under, ok := pathroot.Within(homeDir(), dir); ok && under != "." {
			anchor = homeDir()
		}
		root, err := os.OpenRoot(anchor)
		if err != nil {
			return nil, "", err
		}
		defer func() { _ = root.Close() }()
		prefix, ok := pathroot.Within(anchor, dir)
		if !ok {
			break
		}
		if name != "" && prefix != "." {
			if err := pathroot.MkdirAll(root, prefix, 0700); err != nil {
				return nil, "", err
			}
		}
		full := filepath.Join(prefix, rel)
		if name != "" && !folder {
			if fi, err := root.Lstat(full); err == nil && fi.IsDir() {
				full = filepath.Join(full, name)
			}
		}
		parent, _, err := pathroot.OpenParent(root, full)
		return parent, filepath.Join(anchor, full), err
	}
	return nil, "", errors.New("this path is outside the token folders. Choose " + roots[0])
}
