package session

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/kittyshm"
	"tuios.dev/vt"
)

func releaseUnreadKittyMedium(cmd *vt.KittyCommand) {
	if cmd.Medium != vt.KittyMediumSharedMemory {
		return
	}
	if cmd.Action != vt.KittyActionTransmit && cmd.Action != vt.KittyActionTransmitPlace {
		return
	}
	name := strings.TrimPrefix(cmd.FilePath, "/")
	if name == "" || name == "." || name == ".." ||
		strings.ContainsRune(name, '/') || strings.ContainsRune(name, 0) {
		return
	}
	if kittyshm.Available() {
		kittyshm.ReleaseFrame(cmd)
		return
	}
	path := filepath.Join("/dev/shm", name)
	info, err := os.Lstat(path)
	if err != nil || !vt.KittyMediumIsFrame(cmd, info) {
		return
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		debugLog("[DEBUG] releaseUnreadKittyMedium: remove %s: %v", path, err)
	}
}

const (
	pngHeadBytes  = 24
	pngHeadBudget = 200 * time.Millisecond
)

func withFileSize(cmd *vt.KittyCommand) *vt.KittyCommand {
	if !cmd.Medium.IsFile() || cmd.Format != vt.KittyFormatPNG || cmd.Action != vt.KittyActionTransmitPlace ||
		cmd.CursorMove == 1 || cmd.Virtual || cmd.More || cmd.FilePath == "" ||
		cmd.Width > 0 && cmd.Height > 0 || cmd.Columns > 0 && cmd.Rows > 0 ||
		kittyLinkStuck.Load() >= kittyLinkMaxStuck {
		return cmd
	}
	got := make(chan [2]int, 1)
	kittyLinkBounded(pngHeadBudget, func() {
		m, _ := openKittyLinkMedium(cmd, nil)
		if m == nil {
			return
		}
		defer m.release(false)
		head := make([]byte, pngHeadBytes)
		if _, err := io.ReadFull(m.f, head); err != nil || string(head[1:4]) != "PNG" {
			return
		}
		got <- [2]int{int(binary.BigEndian.Uint32(head[16:])), int(binary.BigEndian.Uint32(head[20:]))}
	})
	select {
	case size := <-got:
		sized := *cmd
		sized.Width, sized.Height = size[0], size[1]
		return &sized
	default:
		return cmd
	}
}
