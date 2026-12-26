package session

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"golang.org/x/sys/unix"
)

const (
	memoryFilePrefix  = "/memfd:"
	memoryFileNameMax = 249
)

func (p *prevBinary) startable() (*prevBinary, error) {
	first := p.tryStart()
	if first == nil {
		return p, nil
	}
	inMemory, err := p.copyToMemory()
	if err != nil {
		return nil, errfmt.Errorf("the binary this daemon runs does not start again (%w), and a copy in memory could not be made: %w", first, err)
	}
	if err := inMemory.tryStart(); err != nil {
		_ = inMemory.open.Close()
		return nil, errfmt.Errorf("the binary this daemon runs does not start again (%w), and a copy of it in memory does not start: %w", first, err)
	}
	LogBasic("Live upgrade: the binary this daemon runs does not start again (%v), so a copy in memory is the fallback", first)
	return inMemory, nil
}

func (p *prevBinary) tryStart() error {
	//tuios:allow-exec starts the running binary once more and ends it at once, to know that a fallback can start
	cmd := exec.Command("/proc/self/fd/3", "daemon", "handoff-accepts")
	cmd.ExtraFiles = []*os.File{p.open}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return nil
}

func (p *prevBinary) copyToMemory() (*prevBinary, error) {
	info, err := p.open.Stat()
	if err != nil {
		return nil, err
	}
	name, err := runningPath()
	if err != nil {
		return nil, err
	}
	if len(name) > memoryFileNameMax {
		name = filepath.Base(name)
	}
	const flags = unix.MFD_CLOEXEC | unix.MFD_ALLOW_SEALING
	fd, err := unix.MemfdCreate(name, flags|unix.MFD_EXEC)
	if err == unix.EINVAL {
		fd, err = unix.MemfdCreate(name, flags)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	if _, err = io.Copy(f, io.NewSectionReader(p.open, 0, info.Size())); err == nil {
		_, err = unix.FcntlInt(f.Fd(), unix.F_ADD_SEALS, unix.F_SEAL_WRITE|unix.F_SEAL_GROW|unix.F_SEAL_SHRINK|unix.F_SEAL_SEAL)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &prevBinary{path: "/proc/self/fd/" + strconv.Itoa(fdNum(f)), open: f}, nil
}

func runningPath() (string, error) {
	exe, err := os.Executable()
	return strings.TrimPrefix(exe, memoryFilePrefix), err
}
