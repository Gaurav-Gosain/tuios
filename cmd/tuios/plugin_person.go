//go:build unix

package main

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/sockpath"
)

func liveDaemonSockets() ([]string, error) {
	var bases []string
	for _, b := range []string{sockpath.BaseDir(), sockpath.OtherDir()} {
		if b != "" && !slices.Contains(bases, filepath.Clean(b)) {
			bases = append(bases, filepath.Clean(b))
		}
	}
	uid := os.Getuid()
	var live []string
	for _, base := range bases {
		if !sockpath.PrivateDir(base, uid) {
			continue
		}
		cands := []string{filepath.Join(base, "tuios.sock")}
		if servers := filepath.Join(base, serverscope.SocketDirName); sockpath.PrivateDir(servers, uid) {
			named, _ := filepath.Glob(filepath.Join(servers, "*", "tuios.sock"))
			for _, sock := range named {
				if sockpath.PrivateDir(filepath.Dir(sock), uid) {
					cands = append(cands, sock)
				}
			}
		}
		for _, sock := range cands {
			if conn, err := daemonsock.Dial(sock); err == nil {
				_ = conn.Close()
				live = append(live, sock)
			} else if !daemonsock.Absent(err) {
				return nil, err
			}
		}
	}
	return live, nil
}
