package session

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const clientPreflightTimeout = 15 * time.Second

// HandoverVersion is the version of the state a window hands to the build
// that takes its terminal over.
const HandoverVersion = 1

// LocalUpgrade is the binary a live upgrade gave the daemon of this machine.
type LocalUpgrade struct {
	Binary  string
	Version string
}

// ReadLocalUpgrade asks the daemon of this machine which live upgrade started
// it. It is nil when none did after since, and when this process works on a
// daemon it reached over a network. The answer comes from the local socket
// alone, never from a daemon on another machine.
func ReadLocalUpgrade(clientVersion string, since time.Time) *LocalUpgrade {
	if remoteDaemon.Load() != nil {
		return nil
	}
	socketPath, err := GetSocketPath()
	if err != nil {
		return nil
	}
	c, err := DialVerbClientAt(socketPath, clientVersion)
	if err != nil {
		return nil
	}
	defer func() { _ = c.Close() }()
	hs := c.Daemon()
	if hs == nil || hs.Upgrade == nil || hs.DaemonVersion == "" {
		return nil
	}
	u := hs.Upgrade
	if u.Fallback || u.Recovered || !filepath.IsAbs(u.Binary) || u.StoppedAt <= since.UnixNano() {
		return nil
	}
	return &LocalUpgrade{Binary: u.Binary, Version: hs.DaemonVersion}
}

// CheckClientBinary runs the binary a live upgrade named and reports whether
// it takes a window's terminal over without giving it back to the shell. An
// error means it does not run here.
func CheckClientBinary(path string) (seamless bool, err error) {
	if !filepath.IsAbs(path) {
		return false, errfmt.Errorf("%s is not an absolute path", path)
	}
	if err := CheckUpgradeBinary(path); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), clientPreflightTimeout)
	defer cancel()
	var out bytes.Buffer
	//tuios:allow-exec the binary the local daemon was upgraded to, run once before the window runs it
	cmd := exec.CommandContext(ctx, path, "daemon", "handoff-accepts")
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return false, errfmt.Errorf("%s does not start: %w", path, err)
	}
	var acc HandoffAccepts
	if err := jsonx.Unmarshal(json.RawMessage(bytes.TrimSpace(out.Bytes())), &acc); err != nil {
		return false, errfmt.Errorf("%s does not answer as tuios", path)
	}
	return acc.Handover[0] > 0 && acc.Handover[0] <= HandoverVersion && HandoverVersion <= acc.Handover[1], nil
}
