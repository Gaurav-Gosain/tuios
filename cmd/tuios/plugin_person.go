//go:build unix

package main

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/sockpath"
)

func liveDaemonSockets() []string {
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
			if conn, err := net.DialTimeout("unix", sock, time.Second); err == nil {
				_ = conn.Close()
				live = append(live, sock)
			}
		}
	}
	return live
}
