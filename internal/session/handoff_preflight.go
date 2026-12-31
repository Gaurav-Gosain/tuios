package session

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"tuios.dev/vt"
)

// HandoffAccepts is what a tuios binary says about the handoffs it can take,
// as `tuios daemon handoff-accepts` prints it.
type HandoffAccepts struct {
	// Handoff is the manifest version range it reads, oldest first.
	Handoff [2]int `json:"handoff"`
	Backend string `json:"backend"`
	Version string `json:"version"`
	OS      string `json:"os"`
	// Handover is the range of window handover versions it reads. See
	// HandoverVersion.
	Handover      [2]int `json:"handover"`
	AgentNews     bool   `json:"agent_news,omitempty"`
	HistoryPages  bool   `json:"history_pages,omitempty"`
	QueueReceipts bool   `json:"queue_receipts,omitempty"`
	QueueWarnings bool   `json:"queue_warnings,omitempty"`
	LegacyQueue   bool   `json:"legacy_queue,omitempty"`
	ThingHolds    bool   `json:"thing_holds,omitempty"`
}

// LocalHandoffAccepts is what this binary takes.
func LocalHandoffAccepts(version string) HandoffAccepts {
	return HandoffAccepts{
		Handoff: [2]int{MinHandoffVersion, HandoffVersion},
		Backend: vt.Backend,
		Version: version,
		OS:      runtime.GOOS,

		Handover:      [2]int{HandoverVersion, HandoverVersion},
		AgentNews:     true,
		HistoryPages:  true,
		QueueReceipts: true,
		QueueWarnings: true,
		LegacyQueue:   true,
		ThingHolds:    true,
	}
}

const handoffPreflightTimeout = 30 * time.Second

type handoffBinary struct {
	path     string
	file     fileID
	open     *os.File
	copy     *binaryCopy
	script   bool
	accepts  HandoffAccepts
	duration time.Duration
}

type fileID struct {
	dev, ino     uint64
	size         int64
	mtime, ctime int64
}

func (f fileID) withoutChange() fileID {
	f.ctime = 0
	return f
}

type preflightOpts struct {
	afterCheck func()
	copy       bool
}

func preflightBinary(path string, opts preflightOpts) (handoffBinary, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return handoffBinary{}, err
	}
	bin, err := preflightOpen(abs, opts.copy || !execByDescriptor)
	if err != nil {
		return handoffBinary{}, err
	}
	ok := false
	defer func() {
		if !ok {
			bin.close()
		}
	}()
	before := bin.file
	if opts.afterCheck != nil {
		opts.afterCheck()
	}
	ctx, cancel := context.WithTimeout(context.Background(), handoffPreflightTimeout)
	defer cancel()
	var out, errOut bytes.Buffer
	//tuios:allow-exec the preflight runs the new binary once, before anything is paused
	cmd := exec.CommandContext(ctx, abs, "daemon", "handoff-accepts")
	if !bin.script {
		bin.runChecked(cmd)
	}
	cmd.Stdout, cmd.Stderr = &out, &errOut
	started := time.Now()
	if err := cmd.Run(); err != nil {
		why := err.Error()
		if detail := clip(bytes.TrimSpace(errOut.Bytes()), 200); len(detail) > 0 {
			why += " " + string(detail)
		}
		return handoffBinary{}, errfmt.Errorf("%s does not run as a tuios that can take this daemon's state: %s. Check that the path names a tuios binary that runs on this machine", abs, why)
	}
	took := time.Since(started)
	var acc HandoffAccepts
	if err := jsonx.Unmarshal(bytes.TrimSpace(out.Bytes()), &acc); err != nil {
		return handoffBinary{}, errfmt.Errorf("%s ran, but did not say which live upgrades it accepts (it printed %q), so it is not a tuios this daemon can upgrade to. Check the path names a tuios binary", abs, clip(bytes.TrimSpace(out.Bytes()), 200))
	}
	if acc.OS != runtime.GOOS {
		return handoffBinary{}, errfmt.Errorf("%s is built for %s, and this daemon runs on %s. Upgrade to a tuios built for %s", abs, acc.OS, runtime.GOOS, runtime.GOOS)
	}
	if HandoffVersion < acc.Handoff[0] || HandoffVersion > acc.Handoff[1] {
		return handoffBinary{}, errfmt.Errorf("%s (%s) cannot read this daemon's state. This daemon writes handoff v%d, and that binary reads v%d to v%d. Upgrade live to a tuios that reads v%d. %s",
			abs, acc.Version, HandoffVersion, acc.Handoff[0], acc.Handoff[1], HandoffVersion, restartAdvice())
	}
	after, err := bin.current()
	if err != nil || after != before {
		return handoffBinary{}, errfmt.Errorf("%s was replaced while it was being checked. Run the upgrade again when the install has finished", abs)
	}
	if err := bin.copy.verify(); err != nil {
		return handoffBinary{}, err
	}
	bin.file, bin.accepts, bin.duration = after, acc, took
	ok = true
	return bin, nil
}

func preflightOpen(abs string, copyRoute bool) (handoffBinary, error) {
	open := openBinary
	if copyRoute {
		open = openForCopy
	}
	f, err := open(abs)
	if err != nil {
		return handoffBinary{}, errfmt.Errorf("%s: %w", abs, err)
	}
	bin := handoffBinary{path: abs, open: f}
	var info os.FileInfo
	if f != nil {
		info, err = f.Stat()
	} else {
		info, err = os.Stat(abs)
	}
	if err == nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0) {
		err = errNotAnExecutable
	}
	if err != nil {
		bin.close()
		return handoffBinary{}, errfmt.Errorf("%s: %w", abs, err)
	}
	if err := checkBinaryInfo(abs, info); err != nil {
		bin.close()
		return handoffBinary{}, err
	}
	bin.file = fileIDOf(info)
	if copyRoute {
		if err := bin.makeCopy(info); err != nil {
			bin.close()
			return handoffBinary{}, err
		}
		return bin, nil
	}
	bin.script = bin.isScript()
	return bin, nil
}

func (b handoffBinary) current() (fileID, error) {
	if b.open == nil || b.script {
		return statFileID(b.path)
	}
	info, err := b.open.Stat()
	if err != nil {
		return fileID{}, err
	}
	return fileIDOf(info), nil
}

func (b handoffBinary) close() {
	if b.open != nil {
		_ = b.open.Close()
	}
	b.copy.remove()
}

func clip(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}

// CheckUpgradeBinary is the daemon's owner and mode check on the binary at
// path, for the command that runs it before it asks the daemon. A path it
// cannot stat passes, and is left to the run to report.
func CheckUpgradeBinary(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return checkBinaryInfo(path, info)
}

// UpgradeBinary is a binary that passed the owner and mode check, pinned by
// its file. The restart of daemon upgrade --or-restart runs it by path three
// times, and Unchanged before each run holds the path to the file it checked,
// as a confirmed upgrade's pin does for the live path. Where fileIDOf reads
// nothing (Windows) only the check holds.
type UpgradeBinary struct {
	path string
	file fileID
}

// PinUpgradeBinary makes the owner and mode check on the executable at path
// and pins its file.
func PinUpgradeBinary(path string) (UpgradeBinary, error) {
	info, err := os.Stat(path)
	if err != nil {
		return UpgradeBinary{}, err
	}
	if err := checkBinaryInfo(path, info); err != nil {
		return UpgradeBinary{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return UpgradeBinary{}, errfmt.Errorf("%s is %w", path, errNotAnExecutable)
	}
	return UpgradeBinary{path: path, file: fileIDOf(info)}, nil
}

// Unchanged fails when the path no longer names the pinned file, or the file
// no longer passes the check.
func (b UpgradeBinary) Unchanged() error {
	info, err := os.Stat(b.path)
	if err != nil {
		return err
	}
	if fileIDOf(info) != b.file {
		return errfmt.Errorf("%s was replaced or changed after it was checked", b.path)
	}
	return checkBinaryInfo(b.path, info)
}

func checkBinaryInfo(path string, info os.FileInfo) error {
	if uid, ok := fileUID(info); ok && uid != 0 && uid != os.Getuid() {
		return errfmt.Errorf("user %[2]d owns %[1]s. You or root must own it, so this daemon does not run it. Install it as yourself or as root", path, uid)
	}
	if perm := info.Mode().Perm(); perm&0o022 != 0 {
		return errfmt.Errorf("its group or other users can write %s (mode %04o), so this daemon does not run it. Let only its owner write it: chmod go-w %s", path, perm, path)
	}
	return nil
}

func (b handoffBinary) stillThere() bool {
	id, err := statFileID(b.path)
	return err == nil && id == b.file && b.copy.unchanged()
}

var errNotAnExecutable = errors.New("not a regular executable file")

func errBinaryReplaced(path string) error {
	return errfmt.Errorf("%s was changed after the upgrade to it was confirmed. Ask again to upgrade to the file there now", path)
}

func statFileID(path string) (fileID, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileID{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fileID{}, errNotAnExecutable
	}
	return fileIDOf(info), nil
}
